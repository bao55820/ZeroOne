package service

import (
	"context"
	"fmt"
	"time"
	"zeroone/model"
	logger "zeroone/pkg/logger"
)

type SecurityMailer interface {
	SendSecurityNotice(context.Context, string, string) error
}

// SMTP接受通知失败不会撤销已保存的账号变更，也不会返回原始SMTP错误。
func (s *EmailService) NotifyCredentialChange(ctx context.Context, before *model.Admin, action, newEmail string) string {
	recipients := []string{}
	if before != nil && before.HasVerifiedEmail() {
		recipients = append(recipients, *before.Email)
	}
	if newEmail != "" && (len(recipients) == 0 || recipients[0] != newEmail) {
		recipients = append(recipients, newEmail)
	}
	if len(recipients) == 0 {
		return "not_applicable"
	}
	mailer, ok := s.mailer.(SecurityMailer)
	if !s.Ready() || !ok {
		return "unavailable"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	status := "sent"
	for _, email := range recipients {
		if err := mailer.SendSecurityNotice(ctx, email, action); err != nil {
			logger.Operationf("账号变更通知发送失败 admin_id=%d action=%s", before.ID, action)
			status = "failed"
		}
	}
	return status
}

func (m *SMTPMailer) SendSecurityNotice(ctx context.Context, email, action string) error {
	body := fmt.Sprintf("你好！\n\n你的零一手记后台账号已完成「%s」。\n操作时间：%s\n\n此操作已使之前的全部登录失效。\n如非本人操作，请立即打开你常用的站点后台，通过当前已验证邮箱找回密码，并检查账号安全。\n更换邮箱后，原邮箱不再用于登录或找回；如无法通过当前邮箱找回，请联系站点的数据库管理员处理。\n\n这是一封操作完成通知，不包含密码或验证码。本站不会通过邮件索取密码或授权码。\n\n零一手记 · 账号安全\n此邮件由系统自动发送，请勿直接回复。", action, time.Now().Format("2006-01-02 15:04:05 -07:00"))
	return m.send(ctx, email, "零一手记 · 账号安全变更通知", body)
}

func (s *MailSettingsService) SendSecurityNotice(ctx context.Context, email, action string) error {
	m, stored, _, err := s.load()
	if err != nil || !stored.Enabled || !m.Ready() {
		return ErrMailUnavailable
	}
	return m.SendSecurityNotice(ctx, email, action)
}
