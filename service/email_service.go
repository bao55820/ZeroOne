package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"strings"
	"time"
	"zeroone/model"
	logger "zeroone/pkg/logger"
	"zeroone/pkg/util"
	"zeroone/utils"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	emailPurposeBind  = "bind"
	emailPurposeReset = "reset"
	emailCodeTTL      = 10 * time.Minute
	emailSendInterval = time.Minute
	emailMaxAttempts  = 5
)

var ErrEmailRateLimited = errors.New("操作过于频繁，请稍后再试")
var ErrEmailCodeInvalid = errors.New("验证码无效或已过期，请重新获取")
var ErrEmailSendFailed = errors.New("邮件发送失败，请稍后重试")
var ErrRecoveryEmailInvalid = errors.New("该邮箱未绑定或未验证，无法找回密码，请输入已验证的登录邮箱")

type EmailService struct {
	db     *gorm.DB
	mailer CodeMailer
	secret []byte
	now    func() time.Time
}

func NewEmailService(db *gorm.DB) *EmailService {
	return NewEmailServiceWithMailer(db, NewMailSettingsService(db))
}

func NewEmailServiceWithMailer(db *gorm.DB, mailer CodeMailer) *EmailService {
	return &EmailService{db: db, mailer: mailer, secret: util.JWTKey(), now: time.Now}
}

func (s *EmailService) Ready() bool { return s.mailer != nil && s.mailer.Ready() && len(s.secret) > 0 }

func NormalizeEmail(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || len(value) > 254 || strings.ContainsAny(value, "\r\n") {
		return "", errors.New("请输入有效的邮箱地址")
	}
	for _, r := range value {
		if r > 127 {
			return "", errors.New("请输入有效的邮箱地址")
		}
	}
	return value, nil
}

func MaskEmail(email string) string {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 || len(parts[0]) == 0 {
		return ""
	}
	return parts[0][:1] + "***@" + parts[1]
}

func (s *EmailService) SendBindCode(ctx context.Context, admin *model.Admin, email, password, ip string) error {
	if err := s.bindRetry(admin.ID, ip, false); err != nil {
		return err
	}
	if !utils.CheckPassword(password, admin.PasswordHash) {
		if err := s.bindRetry(admin.ID, ip, true); err != nil {
			return err
		}
		return errors.New("当前密码错误")
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		if limitErr := s.bindRetry(admin.ID, ip, true); limitErr != nil {
			return limitErr
		}
		return err
	}
	if admin.HasVerifiedEmail() && email == *admin.Email {
		if err := s.bindRetry(admin.ID, ip, true); err != nil {
			return err
		}
		return errors.New("新邮箱不能与当前邮箱相同")
	}
	var count int64
	if err := s.db.Model(&model.Admin{}).Where("email = ? AND id <> ?", email, admin.ID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		if err := s.bindRetry(admin.ID, ip, true); err != nil {
			return err
		}
		return errors.New("该邮箱已被绑定")
	}
	if err := s.checkChallengeCooldown(admin.ID, emailPurposeBind); err != nil {
		return err
	}
	if err := s.takeSendInterval(ip, emailPurposeBind); err != nil {
		return err
	}
	if err := s.TakeRateLimit(ip, "bind-send", 10); err != nil {
		return err
	}
	return s.sendCode(ctx, admin, email, emailPurposeBind)
}

// 无发件服务时仅设置登录标识，不授予邮件找回权限。已验证账号禁止降级。
func (s *EmailService) SetLoginEmail(admin *model.Admin, email, confirm, password string) error {
	if !utils.CheckPassword(password, admin.PasswordHash) {
		return errors.New("当前密码错误")
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	confirm, err = NormalizeEmail(confirm)
	if err != nil || confirm != email {
		return errors.New("两次输入的邮箱不一致")
	}
	if admin.HasVerifiedEmail() {
		return errors.New("已验证邮箱只能通过邮件验证码更换")
	}
	if s.Ready() {
		return errors.New("邮件服务已配置，请通过验证码验证邮箱")
	}
	if admin.HasEmail() && *admin.Email == email {
		return errors.New("新邮箱不能与当前邮箱相同")
	}
	return NewAdminService(s.db).updateCredentials(admin, map[string]interface{}{"email": email, "email_verified_at": nil})
}

// 找回邮件只发送到已验证且启用的管理员邮箱。
func (s *EmailService) SendResetCode(ctx context.Context, email, ip string) error {
	if err := s.CheckRecoveryRetry(ip); err != nil {
		return err
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return s.RecoveryFailure(ip, err)
	}
	var admin model.Admin
	err = s.db.Where("email = ? AND email_verified_at IS NOT NULL AND status = 1", email).First(&admin).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return s.RecoveryFailure(ip, ErrRecoveryEmailInvalid)
	}
	if err != nil {
		return err
	}
	if err := s.checkChallengeCooldown(admin.ID, emailPurposeReset); err != nil {
		return err
	}
	if err := s.takeSendInterval(ip, emailPurposeReset); err != nil {
		return err
	}
	if err := s.TakeRateLimit(ip, "reset-send", 10); err != nil {
		return err
	}
	return s.sendCode(ctx, &admin, email, emailPurposeReset)
}

func (s *EmailService) TakeRateLimit(ip, purpose string, limit uint) error {
	if purpose == "reset-verify" {
		return s.takeRateLimit(ip, purpose, limit, time.Hour, "verify")
	}
	return s.takeRateLimit(ip, purpose, limit, time.Hour, "send")
}

func (s *EmailService) takeRateLimit(ip, purpose string, limit uint, window time.Duration, scope string) error {
	now := s.now()
	key := sha256.Sum256([]byte(ip + "|" + purpose))
	rate := model.EmailRateLimit{Key: hex.EncodeToString(key[:]), WindowStart: now}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rate).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&rate, "`key` = ?", rate.Key).Error; err != nil {
			return err
		}
		if now.Sub(rate.WindowStart) >= window {
			rate.WindowStart, rate.Count = now, 0
		}
		if rate.Count >= limit {
			return throttle(rate.WindowStart.Add(window), now, scope)
		}
		rate.Count++
		return tx.Save(&rate).Error
	})
}

func (s *EmailService) codeHash(challenge *model.EmailChallenge, code string) string {
	mac := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(mac, "%d|%s|%s|%s|%d|%s", challenge.AdminID, challenge.Purpose, challenge.Email, challenge.Nonce, challenge.SessionVersion, code)
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *EmailService) sendCode(ctx context.Context, admin *model.Admin, email, purpose string) error {
	if !s.Ready() {
		return ErrMailUnavailable
	}
	number, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%06d", number.Int64())
	nonce := make([]byte, 32)
	if _, err = rand.Read(nonce); err != nil {
		return err
	}
	now := s.now()
	challenge := model.EmailChallenge{AdminID: admin.ID, Purpose: purpose, Email: email,
		Nonce: hex.EncodeToString(nonce), SessionVersion: admin.SessionVersion, SentAt: now, ExpiresAt: now.Add(emailCodeTTL)}
	challenge.CodeHash = s.codeHash(&challenge, code)
	err = s.db.Transaction(func(tx *gorm.DB) error {
		// 先创建占位行，锁住同一个账号/用途，防止并发请求绕过冷却。
		placeholder := model.EmailChallenge{AdminID: admin.ID, Purpose: purpose, SentAt: now.Add(-time.Hour), ExpiresAt: now.Add(-time.Hour)}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&placeholder).Error; err != nil {
			return err
		}
		var previous model.EmailChallenge
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&previous, "admin_id = ? AND purpose = ?", admin.ID, purpose).Error; err != nil {
			return err
		}
		if !previous.SentAt.IsZero() && now.Sub(previous.SentAt) < emailSendInterval {
			return throttle(previous.SentAt.Add(emailSendInterval), now, "send")
		}
		if previous.BlockedUntil != nil && now.Before(*previous.BlockedUntil) {
			return throttle(*previous.BlockedUntil, now, "all")
		}
		var current model.Admin
		if err := tx.First(&current, admin.ID).Error; err != nil {
			return err
		}
		if current.Status != 1 || current.SessionVersion != admin.SessionVersion {
			return ErrAdminSessionExpired
		}
		return tx.Save(&challenge).Error
	})
	if err != nil {
		return err
	}
	if err = s.mailer.SendCode(ctx, email, purpose, code); err != nil {
		// 已失败的验证码不可验证；保留发送间隔，避免故障期间持续重试。
		_ = s.db.Model(&model.EmailChallenge{}).Where("admin_id = ? AND purpose = ? AND nonce = ?", admin.ID, purpose, challenge.Nonce).
			Update("consumed_at", s.now()).Error
		logger.Errorf("账号验证码邮件发送失败 purpose=%s err=%v", purpose, err)
		return ErrEmailSendFailed
	}
	return nil
}

func (s *EmailService) BindEmail(admin *model.Admin, email, password, code string, ips ...string) error {
	if err := s.checkVerificationBlock(admin.ID, emailPurposeBind); err != nil {
		return err
	}
	ip := ""
	if len(ips) > 0 {
		ip = ips[0]
	}
	if err := s.bindRetry(admin.ID, ip, false); err != nil {
		return err
	}
	if !utils.CheckPassword(password, admin.PasswordHash) {
		if err := s.bindRetry(admin.ID, ip, true); err != nil {
			return err
		}
		return errors.New("当前密码错误")
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		if limitErr := s.bindRetry(admin.ID, ip, true); limitErr != nil {
			return limitErr
		}
		return err
	}
	err = s.verifyAndUpdate(admin.ID, emailPurposeBind, email, code, admin.SessionVersion, func(tx *gorm.DB, current *model.Admin) error {
		now := s.now()
		return NewAdminService(tx).updateCredentials(current, map[string]interface{}{"email": email, "email_verified_at": now})
	})
	if errors.Is(err, ErrEmailCodeInvalid) && !errors.Is(err, ErrEmailRateLimited) {
		if limitErr := s.bindRetry(admin.ID, ip, true); limitErr != nil {
			return limitErr
		}
	}
	if errors.Is(err, ErrEmailCodeInvalid) && errors.Is(err, ErrEmailRateLimited) {
		_ = s.bindRetry(admin.ID, ip, true)
	}
	return err
}

func (s *EmailService) ResetPassword(email, code, password, ip string) error {
	if err := s.CheckRecoveryRetry(ip); err != nil {
		return err
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return s.RecoveryFailure(ip, err)
	}
	if err := s.TakeRateLimit(ip, "reset-verify", 30); err != nil {
		return err
	}
	if err := ValidateNewPassword(password); err != nil {
		return err
	}
	hash := utils.HashPassword(password)
	if hash == "" {
		return errors.New("密码更新失败")
	}
	var admin model.Admin
	if err := s.db.Where("email = ? AND email_verified_at IS NOT NULL AND status = 1", email).First(&admin).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return s.RecoveryFailure(ip, ErrEmailCodeInvalid)
		}
		return err
	}
	err = s.verifyAndUpdate(admin.ID, emailPurposeReset, email, code, admin.SessionVersion, func(tx *gorm.DB, current *model.Admin) error {
		if !current.HasVerifiedEmail() || *current.Email != email {
			return ErrEmailCodeInvalid
		}
		if utils.CheckPassword(password, current.PasswordHash) {
			return errors.New("新密码不能与当前密码相同")
		}
		return NewAdminService(tx).updateCredentials(current, map[string]interface{}{"password_hash": hash})
	})
	if errors.Is(err, ErrEmailCodeInvalid) && !errors.Is(err, ErrEmailRateLimited) {
		return s.RecoveryFailure(ip, err)
	}
	if errors.Is(err, ErrEmailCodeInvalid) && errors.Is(err, ErrEmailRateLimited) {
		_ = s.retry(ip, "reset", true)
	}
	return err
}

func (s *EmailService) verifyAndUpdate(id uint, purpose, email, code string, version uint, update func(*gorm.DB, *model.Admin) error) error {
	if len(s.secret) == 0 {
		return ErrMailUnavailable
	}
	var verificationErr error
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var challenge model.EmailChallenge
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&challenge, "admin_id = ? AND purpose = ?", id, purpose).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				verificationErr = ErrEmailCodeInvalid
				return nil
			}
			return err
		}
		now := s.now()
		if challenge.BlockedUntil != nil && now.Before(*challenge.BlockedUntil) {
			block := throttle(*challenge.BlockedUntil, now, "all")
			block.InvalidCode = true
			verificationErr = block
			return nil
		}
		if challenge.ConsumedAt != nil || !now.Before(challenge.ExpiresAt) || challenge.Attempts >= emailMaxAttempts || challenge.SessionVersion != version {
			verificationErr = ErrEmailCodeInvalid
			return nil
		}
		// 对邮箱不匹配、空验证码也计数，防止换邮箱绕过尝试限制。
		if challenge.Email != email || len(code) != 6 || !hmac.Equal([]byte(s.codeHash(&challenge, code)), []byte(challenge.CodeHash)) {
			verificationErr = ErrEmailCodeInvalid
			challenge.Attempts++
			if challenge.Attempts >= emailMaxAttempts {
				until := now.Add(emailRetryWindow)
				challenge.BlockedUntil, challenge.ConsumedAt = &until, &now
				block := throttle(until, now, "all")
				block.InvalidCode = true
				verificationErr = block
			}
			return tx.Save(&challenge).Error
		}
		var current model.Admin
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, id).Error; err != nil {
			return err
		}
		if current.Status != 1 || current.SessionVersion != version {
			verificationErr = ErrEmailCodeInvalid
			return nil
		}
		if err := update(tx, &current); err != nil {
			return err
		}
		return tx.Model(&challenge).Update("consumed_at", now).Error
	})
	if err != nil {
		var duplicate *mysqlDriver.MySQLError
		if errors.As(err, &duplicate) && duplicate.Number == 1062 {
			return errors.New("该邮箱已被绑定")
		}
		return err
	}
	return verificationErr
}
