package service

import (
	"context"
	"errors"
	"testing"
	"time"
	"zeroone/model"
	"zeroone/pkg/testutil"
	"zeroone/utils"
)

func TestRecoveryMistakesShareWindowAndPersist(t *testing.T) {
	db := testutil.AdminDB(t)
	t.Setenv("JWT_SECRET", "throttle-test-secret")
	s := NewEmailServiceWithMailer(db, &testCodeMailer{})
	now := time.Now().Truncate(time.Millisecond)
	s.now = func() time.Time { return now }
	for i := 0; i < 4; i++ {
		if err := s.SendResetCode(context.Background(), "missing@example.com", "ip"); !errors.Is(err, ErrRecoveryEmailInvalid) {
			t.Fatal(err)
		}
	}
	err := s.RecoveryFailure("ip", ErrGraphicCaptchaInvalid)
	var block *EmailThrottleError
	if !errors.As(err, &block) || block.RetryAfter != 300 {
		t.Fatalf("fifth failure: %v", err)
	}
	now = now.Add(61 * time.Second)
	restarted := NewEmailServiceWithMailer(db, &testCodeMailer{})
	restarted.now = s.now
	err = restarted.SendResetCode(context.Background(), "different@example.com", "ip")
	if !errors.As(err, &block) || block.RetryAfter != 239 {
		t.Fatalf("restart or changing email bypassed lock: %v", err)
	}
	state, err := restarted.Cooldown("ip", "reset", 0)
	if err != nil || state["send_retry_after"] != 239 || state["verify_retry_after"] != 239 {
		t.Fatalf("cooldown: %v %v", state, err)
	}
	if err := restarted.SendResetCode(context.Background(), "missing@example.com", "other-ip"); !errors.Is(err, ErrRecoveryEmailInvalid) {
		t.Fatal("IP counters not independent", err)
	}
	now = now.Add(239 * time.Second)
	if err := restarted.SendResetCode(context.Background(), "missing@example.com", "ip"); !errors.Is(err, ErrRecoveryEmailInvalid) {
		t.Fatal("block did not expire", err)
	}
	// Errors outside the original five-minute window do not accumulate.
	now = now.Add(5 * time.Minute)
	for i := 0; i < 4; i++ {
		if err := restarted.RecoveryFailure("ip", ErrGraphicCaptchaInvalid); !errors.Is(err, ErrGraphicCaptchaInvalid) {
			t.Fatal(err)
		}
	}
}

func TestCodeExhaustionCannotBeBypassedByResendOrIP(t *testing.T) {
	db := testutil.AdminDB(t)
	t.Setenv("JWT_SECRET", "code-throttle-test-secret")
	now := time.Now().Truncate(time.Millisecond)
	email := "owner@example.com"
	admin := model.Admin{Username: "admin", PasswordHash: utils.HashPassword("old-password"), Status: 1, Email: &email, EmailVerifiedAt: &now}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	mailer := &testCodeMailer{}
	s := NewEmailServiceWithMailer(db, mailer)
	s.now = func() time.Time { return now }
	if err := s.SendResetCode(context.Background(), email, "send-ip"); err != nil {
		t.Fatal(err)
	}
	oldCode := mailer.code
	for i := 0; i < 5; i++ {
		err := s.ResetPassword(email, "bad", "new-password", "verify-ip-"+string(rune('a'+i)))
		if !errors.Is(err, ErrEmailCodeInvalid) {
			t.Fatal(err)
		}
		if i == 4 {
			var block *EmailThrottleError
			if !errors.As(err, &block) || !block.InvalidCode || block.RetryAfter != 300 {
				t.Fatalf("no fifth-attempt lock: %v", err)
			}
		}
	}
	var challenge model.EmailChallenge
	if err := db.First(&challenge, "admin_id = ? AND purpose = ?", admin.ID, "reset").Error; err != nil {
		t.Fatal(err)
	}
	if challenge.Attempts != 5 || challenge.ConsumedAt == nil || challenge.BlockedUntil == nil {
		t.Fatal("lock and invalidation were rolled back")
	}
	now = now.Add(299 * time.Second)
	for _, err := range []error{
		s.SendResetCode(context.Background(), email, "fresh-ip"),
		s.ResetPassword(email, oldCode, "new-password", "fresh-ip"),
	} {
		var block *EmailThrottleError
		if !errors.As(err, &block) || block.RetryAfter != 1 {
			t.Fatalf("block bypass: %v", err)
		}
	}
	if mailer.sends != 1 {
		t.Fatal("resend bypassed verification block")
	}
	now = now.Add(time.Second)
	if err := s.ResetPassword(email, oldCode, "new-password", "fresh-ip"); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatal("old code revived", err)
	}
	if err := s.SendResetCode(context.Background(), email, "fresh-ip"); err != nil {
		t.Fatal("cannot resend after expiry", err)
	}
	if err := s.ResetPassword(email, mailer.code, "new-password", "fresh-ip"); err != nil {
		t.Fatal(err)
	}
}

func TestSendCooldownDoesNotConsumeHourlyQuotaOnRejection(t *testing.T) {
	db := testutil.AdminDB(t)
	t.Setenv("JWT_SECRET", "send-throttle-test-secret")
	now := time.Now().Truncate(time.Millisecond)
	admin := model.Admin{Username: "admin", PasswordHash: utils.HashPassword("old-password"), Status: 1}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	mailer := &testCodeMailer{}
	s := NewEmailServiceWithMailer(db, mailer)
	s.now = func() time.Time { return now }
	if err := s.SendBindCode(context.Background(), &admin, "owner@example.com", "old-password", "ip"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Second)
	for i := 0; i < 15; i++ {
		err := s.SendBindCode(context.Background(), &admin, "next@example.com", "old-password", "ip")
		var block *EmailThrottleError
		if !errors.As(err, &block) || block.RetryAfter != 30 {
			t.Fatalf("send limit incorrect: %v", err)
		}
	}
	now = now.Add(30 * time.Second)
	if err := s.SendBindCode(context.Background(), &admin, "next@example.com", "old-password", "ip"); err != nil {
		t.Fatal("rejections consumed quota", err)
	}
	if mailer.sends != 2 {
		t.Fatal("incorrect mail count")
	}
}
