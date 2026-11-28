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

func TestLoginProtectionPersistsAndDoesNotLockOtherIPs(t *testing.T) {
	db := testutil.AdminDB(t)
	s := NewLoginSecurityService(db)
	now := time.Now().Truncate(time.Millisecond)
	s.now = func() time.Time { return now }
	for i := 0; i < 5; i++ {
		err := s.Failure("Admin", "192.0.2.1", "Firefox/123 Linux", "验证码错误")
		if i < 4 && err != nil {
			t.Fatal(err)
		}
		if i == 4 {
			var limited *LoginThrottleError
			if !errors.As(err, &limited) || limited.RetryAfter != 30 {
				t.Fatalf("fifth failure: %v", err)
			}
		}
	}
	restarted := NewLoginSecurityService(db)
	restarted.now = s.now
	var limited *LoginThrottleError
	if err := restarted.Check(" admin ", "192.0.2.1"); !errors.As(err, &limited) || limited.RetryAfter != 30 {
		t.Fatalf("restart/normalization bypassed limit: %v", err)
	}
	if err := restarted.Check("admin", "192.0.2.2"); err != nil {
		t.Fatalf("another IP was locked: %v", err)
	}
	now = now.Add(31 * time.Second)
	if err := restarted.Check("admin", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Failure("admin", "192.0.2.1", "", "账号或密码错误"); !errors.As(err, &limited) || limited.RetryAfter != 60 {
		t.Fatalf("wait did not escalate: %v", err)
	}
	for i := 0; i < 8; i++ {
		now = now.Add(time.Duration(limited.RetryAfter+1) * time.Second)
		if err := restarted.Failure("admin", "192.0.2.1", "", "账号或密码错误"); !errors.As(err, &limited) {
			t.Fatal(err)
		}
		if limited.RetryAfter > 900 {
			t.Fatal("wait exceeded cap")
		}
	}
	now = now.Add(time.Hour + time.Second)
	if err := restarted.Failure("admin", "192.0.2.1", "", "账号或密码错误"); err != nil {
		t.Fatalf("quiet hour did not reset counter: %v", err)
	}
}

func TestLoginIPBudgetAndCurrentSessionRecords(t *testing.T) {
	db := testutil.AdminDB(t)
	s := NewLoginSecurityService(db)
	for i := 0; i < 19; i++ {
		if err := s.Failure(string(rune('a'+i)), "192.0.2.9", "", "账号或密码错误"); err != nil {
			t.Fatal(err)
		}
	}
	var limited *LoginThrottleError
	if err := s.Failure("another", "192.0.2.9", "", "账号或密码错误"); !errors.As(err, &limited) {
		t.Fatal("rotating accounts bypassed IP budget")
	}
	admin := model.Admin{Username: "admin", PasswordHash: utils.HashPassword("old-password"), Status: 1}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	a, err := util.GenerateTokenWithVersion(admin.ID, admin.Username, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := util.GenerateTokenWithVersion(admin.ID, admin.Username, 0)
	if err != nil || a == b {
		t.Fatal("distinct logins share token")
	}
	_ = s.Failure("admin", "192.0.2.3", "", "验证码错误")
	if err := s.Success("admin", "192.0.2.3", "Mozilla/5.0 Macintosh Chrome/123 Safari/537", a); err != nil {
		t.Fatal(err)
	}
	if err := s.Success("admin", "192.0.2.4", "Firefox/123 Linux", b); err != nil {
		t.Fatal(err)
	}
	rows, _, err := s.Recent(&admin, b, 0)
	if err != nil || len(rows) != 3 || !rows[0].Current || rows[1].Current || rows[2].Success {
		t.Fatalf("current and failed records incorrect: %+v, %v", rows, err)
	}
	var counters []model.LoginProtection
	_ = db.Where("`key` IN ?", loginKeys("admin", "192.0.2.3")).Find(&counters).Error
	if len(counters) != 1 || counters[0].Key != loginKeys("admin", "192.0.2.3")[0] {
		t.Fatal("success did not preserve IP budget and clear account count")
	}
	other := model.Admin{ID: admin.ID + 1}
	rows, _, err = s.Recent(&other, b, 0)
	if err != nil || len(rows) != 0 {
		t.Fatal("another admin sees login history")
	}
	if err := NewAdminService(db).LogoutAll(&admin); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{a, b} {
		claims, _ := util.ParseToken(token)
		if _, err := NewAdminService(db).ValidateSession(claims); !errors.Is(err, ErrAdminSessionExpired) {
			t.Fatal("logout-all left a session valid")
		}
	}
	var fresh model.Admin
	_ = db.First(&fresh, admin.ID).Error
	rows, _, _ = s.Recent(&fresh, b, 0)
	for _, row := range rows {
		if row.Current {
			t.Fatal("expired session marked current")
		}
	}
}

type noticeMailer struct {
	testCodeMailer
	recipients []string
}

func (m *noticeMailer) SendSecurityNotice(_ context.Context, email, action string) error {
	m.recipients = append(m.recipients, email)
	if m.fail {
		return errors.New("transport unavailable")
	}
	return nil
}

func TestSecurityNoticesAndPasswordByteLimits(t *testing.T) {
	db := testutil.AdminDB(t)
	m := &noticeMailer{}
	s := NewEmailServiceWithMailer(db, m)
	now, oldEmail := time.Now(), "old@example.com"
	admin := model.Admin{ID: 1, Email: &oldEmail, EmailVerifiedAt: &now}
	if status := s.NotifyCredentialChange(context.Background(), &admin, "更换登录邮箱", "new@example.com"); status != "sent" ||
		len(m.recipients) != 2 || m.recipients[0] != oldEmail || m.recipients[1] != "new@example.com" {
		t.Fatal("did not notify both mailboxes")
	}
	m.fail = true
	if status := s.NotifyCredentialChange(context.Background(), &admin, "修改登录密码", ""); status != "failed" {
		t.Fatal(status)
	}
	admin.EmailVerifiedAt = nil
	if status := s.NotifyCredentialChange(context.Background(), &admin, "修改登录密码", ""); status != "not_applicable" {
		t.Fatal("unverified address notified")
	}
	for _, password := range []string{"abcde778899", strings.Repeat(" ", 12), strings.Repeat("界", 25), strings.Repeat("😀", 19)} {
		if ValidateNewPassword(password) == nil {
			t.Fatal("invalid password accepted")
		}
	}
	for _, password := range []string{"long password phrase", strings.Repeat("界", 24), strings.Repeat("😀", 12)} {
		if err := ValidateNewPassword(password); err != nil {
			t.Fatal(err)
		}
	}
}
