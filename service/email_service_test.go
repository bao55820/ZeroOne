package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"zeroone/model"
	"zeroone/pkg/testutil"
	"zeroone/pkg/util"
	"zeroone/utils"
)

type testCodeMailer struct {
	code, email, purpose string
	sends                int
	fail                 bool
}

func (m *testCodeMailer) Ready() bool { return true }
func (m *testCodeMailer) SendCode(_ context.Context, email, purpose, code string) error {
	m.code, m.email, m.purpose = code, email, purpose
	m.sends++
	if m.fail {
		return errors.New("simulated transport failure")
	}
	return nil
}

func TestEmailBindingLoginRecoveryAndReplacement(t *testing.T) {
	testDB := testutil.AdminDB(t)
	t.Setenv("JWT_SECRET", "email-service-test-secret")
	if err := util.InitJWTSecret(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	admin := model.Admin{Username: "admin", PasswordHash: utils.HashPassword("old-password"), Status: 1}
	if err := testDB.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	mailer := &testCodeMailer{}
	svc := NewEmailServiceWithMailer(testDB, mailer)
	now := time.Now().Truncate(time.Millisecond)
	svc.now = func() time.Time { return now }
	ctx := context.Background()
	loginSvc := NewAdminService(testDB)
	token, err := loginSvc.Login(model.LoginReq{Username: "admin", Password: "old-password"})
	if err != nil {
		t.Fatal(err)
	}
	oldClaims, err := util.ParseToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SendBindCode(ctx, &admin, "Owner@Example.com", "wrong", "bind-ip"); err == nil || mailer.sends != 0 {
		t.Fatal("wrong password sent mail")
	}
	if err := svc.SendBindCode(ctx, &admin, "Owner@Example.com", "old-password", "bind-ip"); err != nil {
		t.Fatal(err)
	}
	if len(mailer.code) != 6 || mailer.email != "owner@example.com" {
		t.Fatal("invalid mail data")
	}
	bindCode := mailer.code
	var challenge model.EmailChallenge
	if err := testDB.First(&challenge, "admin_id = ? AND purpose = ?", admin.ID, emailPurposeBind).Error; err != nil {
		t.Fatal(err)
	}
	if challenge.CodeHash == bindCode || len(challenge.CodeHash) != 64 {
		t.Fatal("code was not hashed")
	}
	if err := svc.SendBindCode(ctx, &admin, "owner@example.com", "old-password", "other-ip"); !errors.Is(err, ErrEmailRateLimited) {
		t.Fatalf("cooldown bypassed: %v", err)
	}
	if _, err := loginSvc.Login(model.LoginReq{Username: "admin", Password: "old-password"}); err != nil {
		t.Fatal("pending verification disabled original login")
	}
	if err := svc.BindEmail(&admin, "different@example.com", "old-password", bindCode); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatal("code accepted for different email")
	}
	if err := svc.BindEmail(&admin, "owner@example.com", "old-password", bindCode); err != nil {
		t.Fatal(err)
	}
	var current model.Admin
	if err := testDB.First(&current, admin.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !current.HasVerifiedEmail() || current.LoginAccount() != "owner@example.com" || current.ID != admin.ID || current.PasswordHash != admin.PasswordHash || current.SessionVersion != 1 {
		t.Fatal("binding changed identity or password")
	}
	if _, err := loginSvc.Login(model.LoginReq{Username: "admin", Password: "old-password"}); err == nil {
		t.Fatal("legacy username still logs in after binding")
	}
	token, err = loginSvc.Login(model.LoginReq{Username: "OWNER@EXAMPLE.COM", Password: "old-password"})
	if err != nil {
		t.Fatal("verified email login failed", err)
	}
	emailClaims, err := util.ParseToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loginSvc.ValidateSession(oldClaims); !errors.Is(err, ErrAdminSessionExpired) {
		t.Fatal("binding did not revoke sessions")
	}
	if err := svc.BindEmail(&admin, "owner@example.com", "old-password", bindCode); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatal("code replay accepted")
	}
	sends := mailer.sends
	if err := svc.SendResetCode(ctx, "missing@example.com", "unknown-ip"); !errors.Is(err, ErrRecoveryEmailInvalid) || mailer.sends != sends {
		t.Fatal("unknown recovery email not rejected")
	}
	if err := svc.SendResetCode(ctx, "owner@example.com", "reset-ip"); err != nil {
		t.Fatal(err)
	}
	resetCode := mailer.code
	if err := svc.SendResetCode(ctx, "owner@example.com", "reset-ip"); !errors.Is(err, ErrEmailRateLimited) || mailer.sends != sends+1 {
		t.Fatal("reset cooldown not enforced")
	}
	if err := svc.ResetPassword("owner@example.com", resetCode, "new-password", "reset-ip"); err != nil {
		t.Fatal(err)
	}
	if _, err := loginSvc.ValidateSession(emailClaims); !errors.Is(err, ErrAdminSessionExpired) {
		t.Fatal("reset did not revoke session")
	}
	if err := svc.ResetPassword("owner@example.com", resetCode, "another-password", "reset-ip"); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatal("reset replay accepted")
	}
	if _, err := loginSvc.Login(model.LoginReq{Username: "owner@example.com", Password: "old-password"}); err == nil {
		t.Fatal("old password accepted after reset")
	}
	if _, err := loginSvc.Login(model.LoginReq{Username: "owner@example.com", Password: "new-password"}); err != nil {
		t.Fatal(err)
	}
	if err := testDB.First(&current, admin.ID).Error; err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if err := svc.SendResetCode(ctx, "owner@example.com", "reset-ip"); err != nil {
		t.Fatal(err)
	}
	staleResetCode := mailer.code
	if err := svc.SendBindCode(ctx, &current, "next@example.com", "new-password", "bind-ip"); err != nil {
		t.Fatal(err)
	}
	if err := svc.BindEmail(&current, "next@example.com", "new-password", mailer.code); err != nil {
		t.Fatal(err)
	}
	if _, err := loginSvc.Login(model.LoginReq{Username: "owner@example.com", Password: "new-password"}); err == nil {
		t.Fatal("old email accepted after replacement")
	}
	if _, err := loginSvc.Login(model.LoginReq{Username: "next@example.com", Password: "new-password"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ResetPassword("owner@example.com", staleResetCode, "third-password", "reset-ip"); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatal("old mailbox can recover after replacement")
	}
	// 更换回原邮箱后，早先验证码仍因 session_version 不匹配而无效。
	if err := testDB.First(&current, admin.ID).Error; err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if err := svc.SendBindCode(ctx, &current, "owner@example.com", "new-password", "bind-ip"); err != nil {
		t.Fatal(err)
	}
	if err := svc.BindEmail(&current, "owner@example.com", "new-password", mailer.code); err != nil {
		t.Fatal(err)
	}
	if err := svc.ResetPassword("owner@example.com", staleResetCode, "third-password", "reset-ip"); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatal("old recovery code revived after replacing back")
	}
}

func TestEmailCodeLimitsExpiryFailureAndUniqueness(t *testing.T) {
	testDB := testutil.AdminDB(t)
	t.Setenv("JWT_SECRET", "email-limits-test-secret")
	admin := model.Admin{Username: "admin", PasswordHash: utils.HashPassword("old-password"), Status: 1}
	if err := testDB.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	mailer := &testCodeMailer{}
	svc := NewEmailServiceWithMailer(testDB, mailer)
	now := time.Now().Truncate(time.Millisecond)
	svc.now = func() time.Time { return now }
	ctx := context.Background()
	if err := svc.SendBindCode(ctx, &admin, "owner@example.com", "old-password", "ip"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < emailMaxAttempts; i++ {
		if err := svc.BindEmail(&admin, "owner@example.com", "old-password", "bad"); !errors.Is(err, ErrEmailCodeInvalid) {
			t.Fatal("bad code accepted")
		}
	}
	if err := svc.BindEmail(&admin, "owner@example.com", "old-password", mailer.code); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatal("attempt cap bypassed")
	}
	now = now.Add(5 * time.Minute)
	if err := svc.SendBindCode(ctx, &admin, "owner@example.com", "old-password", "ip"); err != nil {
		t.Fatal(err)
	}
	expired := mailer.code
	now = now.Add(emailCodeTTL)
	if err := svc.BindEmail(&admin, "owner@example.com", "old-password", expired); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatal("expired code accepted")
	}
	mailer.fail = true
	if err := svc.SendBindCode(ctx, &admin, "owner@example.com", "old-password", "ip"); !errors.Is(err, ErrEmailSendFailed) {
		t.Fatal("transport failure hidden on binding")
	}
	if err := svc.BindEmail(&admin, "owner@example.com", "old-password", mailer.code); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatal("failed mail code accepted")
	}
	mailer.fail = false
	now = now.Add(2 * time.Minute)
	if err := svc.SendBindCode(ctx, &admin, "owner@example.com", "old-password", "ip"); err != nil {
		t.Fatal(err)
	}
	previousCode := mailer.code
	now = now.Add(2 * time.Minute)
	if err := svc.SendBindCode(ctx, &admin, "other@example.com", "old-password", "ip"); err != nil {
		t.Fatal(err)
	}
	if err := svc.BindEmail(&admin, "owner@example.com", "old-password", previousCode); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatal("superseded code accepted")
	}
	code := mailer.code
	otherEmail := "other@example.com"
	other := model.Admin{Username: "other", PasswordHash: admin.PasswordHash, Status: 1, Email: &otherEmail, EmailVerifiedAt: &now}
	if err := testDB.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	mailer.fail = true
	if err := svc.SendResetCode(ctx, otherEmail, "failure-ip"); !errors.Is(err, ErrEmailSendFailed) {
		t.Fatal("reset mail failure reported as success")
	}
	mailer.fail = false
	if err := testDB.Model(&other).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	sendsBefore := mailer.sends
	if err := svc.SendResetCode(ctx, otherEmail, "disabled-ip"); !errors.Is(err, ErrRecoveryEmailInvalid) || mailer.sends != sendsBefore {
		t.Fatal("disabled recovery email not rejected")
	}
	if err := svc.BindEmail(&admin, otherEmail, "old-password", code); err == nil || !strings.Contains(err.Error(), "已被绑定") {
		t.Fatal("duplicate email accepted")
	}
	var stored model.Admin
	if err := testDB.First(&stored, admin.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Email != nil || stored.SessionVersion != 0 {
		t.Fatal("failed binding changed account")
	}
	for i := 0; i < 2; i++ {
		if err := svc.TakeRateLimit("limited-ip", "test", 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.TakeRateLimit("limited-ip", "test", 2); !errors.Is(err, ErrEmailRateLimited) {
		t.Fatal("IP cap bypassed")
	}
	now = now.Add(time.Hour)
	if err := svc.TakeRateLimit("limited-ip", "test", 2); err != nil {
		t.Fatal("hourly rate window did not reset")
	}
	// 新的 service 实例仍能使用数据库保存的验证码。
	now = now.Add(2 * time.Minute)
	if err := svc.SendBindCode(ctx, &admin, "restart@example.com", "old-password", "ip"); err != nil {
		t.Fatal(err)
	}
	restarted := NewEmailServiceWithMailer(testDB, mailer)
	restarted.now = svc.now
	if err := restarted.BindEmail(&admin, "restart@example.com", "old-password", mailer.code); err != nil {
		t.Fatal("code lost across service restart", err)
	}
}

func TestEmailValidationAndMailConfiguration(t *testing.T) {
	for _, value := range []string{"x", "Owner <owner@example.com>", "owner@example.com\r\nBcc: x@y.com", "中文@example.com"} {
		if _, err := NormalizeEmail(value); err == nil {
			t.Fatalf("invalid address accepted: %q", value)
		}
	}
	if value, err := NormalizeEmail(" Owner@Example.com "); err != nil || value != "owner@example.com" {
		t.Fatal("normalization failed")
	}
	t.Setenv("SMTP_HOST", "")
	if NewSMTPMailer().Ready() {
		t.Fatal("missing mail config accepted")
	}
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_USERNAME", "sender@example.com")
	t.Setenv("SMTP_PASSWORD", "test-password")
	t.Setenv("SMTP_FROM", "sender@example.com")
	t.Setenv("SMTP_TLS", "starttls")
	t.Setenv("SMTP_PORT", "587")
	if !NewSMTPMailer().Ready() {
		t.Fatal("valid config rejected")
	}
	t.Setenv("SMTP_TLS", "none")
	if NewSMTPMailer().Ready() {
		t.Fatal("unencrypted remote SMTP accepted")
	}
}
