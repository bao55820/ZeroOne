package service

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
	"zeroone/model"
	"zeroone/pkg/testutil"
)

func TestSMTPMailerSendsCodeToLocalTransport(t *testing.T) {
	for _, mode := range []string{"code", "draft-empty", "draft-saved"} {
		t.Run(mode, func(t *testing.T) { testSMTPTransport(t, mode) })
	}
}

func testSMTPTransport(t *testing.T, mode string) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	type result struct {
		message string
		err     error
	}
	received := make(chan result, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			received <- result{err: err}
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		reader := bufio.NewReader(conn)
		writer := bufio.NewWriter(conn)
		write := func(text string) error {
			if _, err := writer.WriteString(text + "\r\n"); err != nil {
				return err
			}
			return writer.Flush()
		}
		if err := write("220 localhost SMTP test"); err != nil {
			received <- result{err: err}
			return
		}
		var message strings.Builder
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				received <- result{err: err}
				return
			}
			line = strings.TrimSpace(line)
			var response string
			switch {
			case strings.HasPrefix(line, "EHLO"):
				response = "250 localhost"
			case strings.HasPrefix(line, "MAIL FROM:"):
				response = "250 OK"
			case strings.HasPrefix(line, "RCPT TO:"):
				response = "250 OK"
			case line == "DATA":
				if err := write("354 End with dot"); err != nil {
					received <- result{err: err}
					return
				}
				for {
					bodyLine, err := reader.ReadString('\n')
					if err != nil {
						received <- result{err: err}
						return
					}
					if strings.TrimSpace(bodyLine) == "." {
						break
					}
					message.WriteString(bodyLine)
				}
				response = "250 Accepted"
			case line == "QUIT":
				_ = write("221 Bye")
				received <- result{message: message.String()}
				return
			default:
				received <- result{err: errors.New("unexpected SMTP command")}
				return
			}
			if err := write(response); err != nil {
				received <- result{err: err}
				return
			}
		}
	}()
	addr := listener.Addr().(*net.TCPAddr)
	t.Setenv("SMTP_HOST", "127.0.0.1")
	t.Setenv("SMTP_PORT", strings.Split(addr.String(), ":")[1])
	t.Setenv("SMTP_FROM", "sender@example.com")
	t.Setenv("SMTP_USERNAME", "")
	t.Setenv("SMTP_PASSWORD", "")
	t.Setenv("SMTP_TLS", "none")
	mailer := NewSMTPMailer()
	if !mailer.Ready() {
		t.Fatal("local transport rejected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if mode == "code" {
		if err := mailer.SendCode(ctx, "owner@example.com", emailPurposeBind, "482703"); err != nil {
			t.Fatal(err)
		}
	} else {
		testDB := testutil.AdminDB(t)
		t.Setenv("JWT_SECRET", "draft-smtp-test-key")
		settings := NewMailSettingsService(testDB)
		var before model.MailSetting
		if mode == "draft-saved" {
			if err := settings.Save(MailSettingsInput{Enabled: true, Host: "smtp.saved.example.com", Port: "465", Mode: "tls", Username: "saved@example.com", From: "saved@example.com", Password: "saved-secret"}); err != nil {
				t.Fatal(err)
			}
			if err := testDB.First(&before, 1).Error; err != nil {
				t.Fatal(err)
			}
		}
		// 使用尚未保存的本地 SMTP，而非数据库中已有的远端主机。
		if err := settings.SendTestWithConfig(ctx, "owner@example.com", MailSettingsInput{Enabled: false, Host: mailer.host, Port: mailer.port, From: mailer.from, Mode: mailer.mode}); err != nil {
			t.Fatal(err)
		}
		var count int64
		testDB.Model(&model.MailSetting{}).Count(&count)
		if mode == "draft-empty" && count != 0 {
			t.Fatal("testing saved draft configuration")
		}
		if mode == "draft-saved" {
			var after model.MailSetting
			if err := testDB.First(&after, 1).Error; err != nil {
				t.Fatal(err)
			}
			if after.Host != before.Host || after.PasswordEncrypted != before.PasswordEncrypted || after.Enabled != before.Enabled {
				t.Fatal("testing changed stored config")
			}
		}
	}
	select {
	case outcome := <-received:
		if outcome.err != nil {
			t.Fatal(outcome.err)
		}
		if !strings.Contains(outcome.message, "To: owner@example.com") {
			t.Fatal("recipient missing")
		}
		parts := strings.SplitN(outcome.message, "\r\n\r\n", 2)
		if len(parts) != 2 {
			t.Fatal("message body missing")
		}
		body, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.TrimSpace(parts[1]), "\r\n", ""))
		if err != nil {
			t.Fatal(err)
		}
		if mode == "code" && (!strings.Contains(string(body), "482703") || !strings.Contains(string(body), "绑定登录邮箱") || !strings.Contains(string(body), "账号安全") || !strings.Contains(string(body), "10 分钟")) {
			t.Fatal("SMTP body does not contain the expected verification message")
		}
		if mode != "code" && (!strings.Contains(string(body), "测试本身不会保存或启用配置") || !strings.Contains(string(body), "owner@example.com") || !strings.Contains(string(body), "去验证")) {
			t.Fatal("test mail instructions missing")
		}
	case <-ctx.Done():
		t.Fatal("SMTP test did not complete")
	}
}

func TestVerificationMailExplainsOperation(t *testing.T) {
	for _, purpose := range []string{emailPurposeBind, emailPurposeReset} {
		subject, body := verificationMailContent("owner@example.com", purpose, "482703", time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC))
		if !strings.Contains(subject, "验证码") || !strings.Contains(body, "owner@example.com") || !strings.Contains(body, "2026-11-01") || !strings.Contains(body, "仅收到此邮件不会更改") {
			t.Fatal("verification context missing")
		}
		if purpose == emailPurposeReset && (!strings.Contains(body, "找回密码") || !strings.Contains(body, "新密码重新登录")) {
			t.Fatal("recovery steps missing")
		}
	}
}
