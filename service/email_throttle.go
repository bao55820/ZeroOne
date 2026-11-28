package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"time"
	"zeroone/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const emailRetryWindow = 5 * time.Minute

var ErrGraphicCaptchaInvalid = errors.New("图形验证码错误或已过期，请刷新后重试")

// EmailThrottleError carries a server-calculated deadline to the client.
type EmailThrottleError struct {
	RetryAfter  int
	Scope       string
	InvalidCode bool
}

func (e *EmailThrottleError) Error() string {
	if e.InvalidCode {
		return fmt.Sprintf("验证码错误已达 5 次，当前验证码已失效，请在 %d 秒后重新获取", e.RetryAfter)
	}
	return fmt.Sprintf("操作过于频繁，请在 %d 秒后重试", e.RetryAfter)
}
func (e *EmailThrottleError) Is(target error) bool {
	return target == ErrEmailRateLimited || (e.InvalidCode && target == ErrEmailCodeInvalid)
}

func throttle(until, now time.Time, scope string) *EmailThrottleError {
	return &EmailThrottleError{RetryAfter: max(1, int(math.Ceil(until.Sub(now).Seconds()))), Scope: scope}
}

// Retry counters are persisted separately from send quotas. Rejected requests
// do not extend a block, and the fifth failure must commit before returning 429.
func (s *EmailService) retry(ip, purpose string, failure bool) error {
	now := s.now()
	hash := sha256.Sum256([]byte(ip + "|retry-" + purpose))
	rate := model.EmailRateLimit{Key: hex.EncodeToString(hash[:]), WindowStart: now}
	var limited error
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rate).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&rate, "`key` = ?", rate.Key).Error; err != nil {
			return err
		}
		if rate.BlockedUntil != nil && now.Before(*rate.BlockedUntil) {
			limited = throttle(*rate.BlockedUntil, now, "all")
			return nil
		}
		if now.Sub(rate.WindowStart) >= emailRetryWindow || rate.BlockedUntil != nil {
			rate.WindowStart, rate.Count, rate.BlockedUntil = now, 0, nil
		}
		if failure {
			rate.Count++
			if rate.Count >= emailMaxAttempts {
				until := now.Add(emailRetryWindow)
				rate.BlockedUntil = &until
				limited = throttle(until, now, "all")
			}
		}
		return tx.Save(&rate).Error
	})
	if err != nil {
		return err
	}
	return limited
}

func (s *EmailService) CheckRecoveryRetry(ip string) error { return s.retry(ip, "reset", false) }
func (s *EmailService) RecoveryFailure(ip string, original error) error {
	if err := s.retry(ip, "reset", true); err != nil {
		return err
	}
	return original
}

func (s *EmailService) bindRetry(adminID uint, ip string, failure bool) error {
	// Account and IP each have an independent counter.
	var limited error
	for _, key := range []string{fmt.Sprintf("admin:%d", adminID), "ip:" + ip} {
		if err := s.retry(key, "bind", failure); err != nil {
			if !errors.Is(err, ErrEmailRateLimited) {
				return err
			}
			limited = err
		}
	}
	return limited
}

func (s *EmailService) checkChallengeCooldown(adminID uint, purpose string) error {
	var challenges []model.EmailChallenge
	if err := s.db.Where("admin_id = ? AND purpose = ?", adminID, purpose).Find(&challenges).Error; err != nil {
		return err
	}
	now := s.now()
	for _, challenge := range challenges {
		if challenge.BlockedUntil != nil && now.Before(*challenge.BlockedUntil) {
			return throttle(*challenge.BlockedUntil, now, "all")
		}
		if now.Before(challenge.SentAt.Add(emailSendInterval)) {
			return throttle(challenge.SentAt.Add(emailSendInterval), now, "send")
		}
	}
	return nil
}

func (s *EmailService) checkVerificationBlock(adminID uint, purpose string) error {
	var challenges []model.EmailChallenge
	if err := s.db.Where("admin_id = ? AND purpose = ?", adminID, purpose).Find(&challenges).Error; err != nil {
		return err
	}
	for _, challenge := range challenges {
		if challenge.BlockedUntil != nil && s.now().Before(*challenge.BlockedUntil) {
			block := throttle(*challenge.BlockedUntil, s.now(), "all")
			block.InvalidCode = true
			return block
		}
	}
	return nil
}

func (s *EmailService) takeSendInterval(ip, purpose string) error {
	return s.takeRateLimit(ip, purpose+"-interval", 1, emailSendInterval, "send")
}

// Cooldown reports persisted deadlines without consuming any quota or revealing
// an address. Recovery supports the application's single administrator.
func (s *EmailService) Cooldown(ip, purpose string, adminID uint) (map[string]int, error) {
	now := s.now()
	result := map[string]int{"send_retry_after": 0, "verify_retry_after": 0}
	add := func(until time.Time, all bool) {
		if !now.Before(until) {
			return
		}
		seconds := throttle(until, now, "").RetryAfter
		result["send_retry_after"] = max(result["send_retry_after"], seconds)
		if all {
			result["verify_retry_after"] = max(result["verify_retry_after"], seconds)
		}
	}
	keys := []struct {
		identity, name string
		window         time.Duration
		limit          uint
		all            bool
	}{
		{ip, purpose + "-interval", emailSendInterval, 1, false},
		{ip, purpose + "-send", time.Hour, 10, false},
	}
	if purpose == emailPurposeReset {
		keys = append(keys, struct {
			identity, name string
			window         time.Duration
			limit          uint
			all            bool
		}{ip, "retry-reset", emailRetryWindow, 5, true})
	} else {
		for _, identity := range []string{fmt.Sprintf("admin:%d", adminID), "ip:" + ip} {
			keys = append(keys, struct {
				identity, name string
				window         time.Duration
				limit          uint
				all            bool
			}{identity, "retry-bind", emailRetryWindow, 5, true})
		}
	}
	for _, key := range keys {
		hash := sha256.Sum256([]byte(key.identity + "|" + key.name))
		var rates []model.EmailRateLimit
		if err := s.db.Where("`key` = ?", hex.EncodeToString(hash[:])).Find(&rates).Error; err != nil {
			return nil, err
		}
		for _, rate := range rates {
			if rate.BlockedUntil != nil {
				add(*rate.BlockedUntil, key.all)
			} else if rate.Count >= key.limit {
				add(rate.WindowStart.Add(key.window), key.all)
			}
		}
	}
	query := s.db.Where("purpose = ?", purpose)
	if purpose == emailPurposeBind {
		query = query.Where("admin_id = ?", adminID)
	}
	var challenges []model.EmailChallenge
	if err := query.Find(&challenges).Error; err != nil {
		return nil, err
	}
	for _, challenge := range challenges {
		add(challenge.SentAt.Add(emailSendInterval), false)
		if challenge.BlockedUntil != nil {
			add(*challenge.BlockedUntil, true)
		}
	}
	return result, nil
}
