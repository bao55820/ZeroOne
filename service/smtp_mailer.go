package service

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"
)

var ErrMailUnavailable = errors.New("邮件服务尚未配置或配置无效，请联系站点管理员")

type CodeMailer interface {
	Ready() bool
	SendCode(context.Context, string, string, string) error
}

type SMTPMailer struct {
	host, port, username, password, from, mode string
}

func NewSMTPMailer() *SMTPMailer {
	m := &SMTPMailer{
		host: strings.TrimSpace(os.Getenv("SMTP_HOST")), port: strings.TrimSpace(os.Getenv("SMTP_PORT")),
		username: strings.TrimSpace(os.Getenv("SMTP_USERNAME")), password: os.Getenv("SMTP_PASSWORD"),
		from: strings.TrimSpace(os.Getenv("SMTP_FROM")), mode: strings.ToLower(strings.TrimSpace(os.Getenv("SMTP_TLS"))),
	}
	if m.from == "" {
		m.from = m.username
	}
	if m.port == "" {
		m.port = "587"
	}
	if m.mode == "" {
		m.mode = "starttls"
		if m.port == "465" {
			m.mode = "tls"
		}
	}
	return m
}

func (m *SMTPMailer) Ready() bool {
	port, err := strconv.Atoi(m.port)
	from, mailErr := mail.ParseAddress(m.from)
	if m.host == "" || err != nil || port < 1 || port > 65535 || mailErr != nil || from.Address != m.from {
		return false
	}
	if strings.ContainsAny(m.host+m.username+m.from, "\r\n") {
		return false
	}
	loopback := m.host == "localhost" || (net.ParseIP(m.host) != nil && net.ParseIP(m.host).IsLoopback())
	if m.mode != "tls" && m.mode != "starttls" && !(m.mode == "none" && loopback) {
		return false
	}
	return (m.username != "" && m.password != "") || loopback
}

func (m *SMTPMailer) SendCode(ctx context.Context, email, purpose, code string) error {
	subject, body := verificationMailContent(email, purpose, code, time.Now())
	return m.send(ctx, email, subject, body)
}

func verificationMailContent(email, purpose, code string, now time.Time) (string, string) {
	action := "绑定登录邮箱"
	instructions := "请返回「账号安全」页面，将此验证码填写到「邮件验证码」中，完成邮箱验证。\n验证成功后，该邮箱将用于后台登录和密码找回；已有登录会话将失效，请使用邮箱和当前密码重新登录。"
	if purpose == emailPurposeReset {
		action = "重置登录密码"
		instructions = "请返回「找回密码」页面，填写此验证码并设置新密码。\n重置成功后，所有已有登录会话将失效，请使用邮箱和新密码重新登录。"
	}
	body := fmt.Sprintf("你好！\n\n零一手记收到了一次「%s」请求。\n操作邮箱：%s\n请求时间：%s\n\n验证码：%s\n\n%s\n\n验证码有效期为 10 分钟，仅可使用一次。如重新获取验证码，请使用最新一封邮件中的验证码。\n请勿将验证码转发或透露给他人，本站不会通过邮件索取你的密码或 SMTP 授权码。\n\n如果不是你本人发起，请忽略此邮件，不要将验证码提供给他人；仅收到此邮件不会更改你的账号或密码。如反复收到非本人发起的请求，请检查账号安全。\n\n零一手记 · 账号安全\n此邮件由系统自动发送，请勿直接回复。", action, email, now.Format("2006-01-02 15:04:05 -07:00"), code, instructions)
	return "零一手记 · " + action + "验证码", body
}

func (m *SMTPMailer) SendTest(ctx context.Context, email string) error {
	body := fmt.Sprintf("你好！\n\n这是一封由零一手记「邮件服务」发送的测试邮件，用于检查当前填写的 SMTP 配置是否可以投递邮件。\n\n发件邮箱：%s\n收件邮箱：%s\n发送时间：%s\n\n收到此邮件，说明本次测试已完成发送并投递至该邮箱。其他收件邮箱的投递结果仍可能受到垃圾邮件过滤或邮件服务限制影响。\n\n接下来可以：\n1. 返回「全局设置 → 邮件服务」，保存你确认可用的配置；测试本身不会保存或启用配置。\n2. 前往「账号安全」，点击「去验证」并使用实际收到的邮件验证码完成邮箱验证。\n3. 验证后的登录邮箱可用于密码找回。\n\n这封测试邮件不包含验证码，不会验证登录邮箱，也不会修改账号、密码或邮箱状态。\n如果不是你本人发起测试，请忽略此邮件。\n\n零一手记 · 邮件服务\n此邮件由系统自动发送，请勿直接回复。", m.from, email, time.Now().Format("2006-01-02 15:04:05 -07:00"))
	return m.send(ctx, email, "零一手记 · 邮件服务测试", body)
}

func (m *SMTPMailer) send(ctx context.Context, email, subject, body string) error {
	if !m.Ready() {
		return ErrMailUnavailable
	}
	// 即使 SMTP 服务不响应，发送请求也会在 15 秒内结束。
	deadline := time.Now().Add(15 * time.Second)
	if requestDeadline, ok := ctx.Deadline(); ok && requestDeadline.Before(deadline) {
		deadline = requestDeadline
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(m.host, m.port))
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = conn.SetDeadline(deadline); err != nil {
		return err
	}
	tlsConfig := &tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}
	if m.mode == "tls" {
		tlsConn := tls.Client(conn, tlsConfig)
		if err = tlsConn.HandshakeContext(ctx); err != nil {
			return err
		}
		conn = tlsConn
	}
	client, err := smtp.NewClient(conn, m.host)
	if err != nil {
		return err
	}
	defer client.Close()
	if m.mode == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("SMTP 服务未支持 STARTTLS")
		}
		if err = client.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if m.username != "" {
		if err = client.Auth(smtp.PlainAuth("", m.username, m.password, m.host)); err != nil {
			return err
		}
	}
	if err = client.Mail(m.from); err != nil {
		return err
	}
	if err = client.Rcpt(email); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	var lines []string
	for len(encoded) > 76 {
		lines = append(lines, encoded[:76])
		encoded = encoded[76:]
	}
	lines = append(lines, encoded)
	message := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n",
		m.from, email, mime.BEncoding.Encode("UTF-8", subject), strings.Join(lines, "\r\n"))
	if _, err = writer.Write([]byte(message)); err != nil {
		_ = writer.Close()
		return err
	}
	if err = writer.Close(); err != nil {
		return err
	}
	// DATA 已被服务器接受，QUIT 失败不代表邮件发送失败。
	_ = client.Quit()
	return nil
}
