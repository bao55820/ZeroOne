package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"zeroone/model"
	"zeroone/pkg/util"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type LoginSecurityService struct {
	db  *gorm.DB
	now func() time.Time
}

func NewLoginSecurityService(db *gorm.DB) *LoginSecurityService {
	return &LoginSecurityService{db: db, now: time.Now}
}

type LoginThrottleError struct{ RetryAfter int }

func (e *LoginThrottleError) Error() string {
	return fmt.Sprintf("登录尝试过于频繁，请在 %d 秒后重试", e.RetryAfter)
}

func loginDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func loginKeys(account, ip string) []string {
	// 同一 IP 总量 + 同一 IP/账号失败次数，避免远程攻击直接锁住本人账号。
	return []string{loginDigest("ip\n" + ip), loginDigest("account-ip\n" + strings.ToLower(strings.TrimSpace(account)) + "\n" + ip)}
}

func (s *LoginSecurityService) Check(account, ip string) error {
	var rows []model.LoginProtection
	if err := s.db.Where("`key` IN ?", loginKeys(account, ip)).Find(&rows).Error; err != nil {
		return errors.New("登录保护暂不可用，请稍后重试")
	}
	return loginWait(rows, s.now())
}

func loginWait(rows []model.LoginProtection, now time.Time) error {
	wait := 0
	for _, row := range rows {
		if row.BlockedUntil != nil {
			if seconds := int(math.Ceil(row.BlockedUntil.Sub(now).Seconds())); seconds > wait {
				wait = seconds
			}
		}
	}
	if wait > 0 {
		return &LoginThrottleError{RetryAfter: wait}
	}
	return nil
}

func (s *LoginSecurityService) Failure(account, ip, userAgent, reason string) error {
	now := s.now()
	keys := loginKeys(account, ip)
	var rows []model.LoginProtection
	err := s.db.Transaction(func(tx *gorm.DB) error {
		for i, key := range keys {
			row := model.LoginProtection{Key: key, LastFailure: now}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "`key` = ?", key).Error; err != nil {
				return err
			}
			if now.Sub(row.LastFailure) >= time.Hour {
				row.Failures, row.BlockedUntil = 0, nil
			}
			row.Failures++
			row.LastFailure = now
			threshold := uint(5)
			if i == 0 {
				threshold = 20
			}
			if row.Failures >= threshold {
				step := row.Failures - threshold
				if step > 5 {
					step = 5
				}
				seconds := 30 << step
				if seconds > 900 {
					seconds = 900
				}
				until := now.Add(time.Duration(seconds) * time.Second)
				row.BlockedUntil = &until
			}
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
			rows = append(rows, row)
		}
		event := model.LoginEvent{AdminID: s.adminID(tx, account), CreatedAt: now,
			IP: clipped(ip, 64), Browser: loginBrowser(userAgent), Reason: reason}
		return tx.Create(&event).Error
	})
	if err != nil {
		return errors.New("登录保护暂不可用，请稍后重试")
	}
	s.prune()
	return loginWait(rows, now)
}

func (s *LoginSecurityService) adminID(tx *gorm.DB, account string) uint {
	var admin model.Admin
	account = strings.TrimSpace(account)
	query := tx.Where("username = ? AND (email IS NULL OR email = '')", account)
	if strings.Contains(account, "@") {
		query = tx.Where("email = ?", strings.ToLower(account))
	}
	_ = query.Select("id").First(&admin).Error
	return admin.ID
}

func (s *LoginSecurityService) Success(account, ip, userAgent, token string) error {
	claims, err := util.ParseToken(token)
	if err != nil {
		return err
	}
	expires := claims.ExpiresAt.Time
	event := model.LoginEvent{AdminID: claims.UserID, CreatedAt: s.now(), IP: clipped(ip, 64),
		Browser: loginBrowser(userAgent), Success: true, TokenHash: loginDigest(token),
		SessionVersion: claims.SessionVersion, ExpiresAt: &expires}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		// 成功登录仅清除本账号/IP计数，保留IP总量以防跨账号绕过。
		if err := tx.Where("`key` = ?", loginKeys(account, ip)[1]).Delete(&model.LoginProtection{}).Error; err != nil {
			return err
		}
		return tx.Create(&event).Error
	})
	if err == nil {
		s.prune()
	}
	return err
}

func (s *LoginSecurityService) prune() {
	// 仅保留90天记录，失败保护一小时后自然重置；清理只针对过期数据。
	_ = s.db.Where("created_at < ?", s.now().AddDate(0, 0, -90)).Delete(&model.LoginEvent{}).Error
	_ = s.db.Where("last_failure < ?", s.now().Add(-24*time.Hour)).Delete(&model.LoginProtection{}).Error
}

type LoginEventView struct {
	ID        uint      `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	IP        string    `json:"ip"`
	Browser   string    `json:"browser"`
	Success   bool      `json:"success"`
	Reason    string    `json:"reason"`
	Current   bool      `json:"current"`
}

func (s *LoginSecurityService) Recent(admin *model.Admin, token string, offset int) ([]LoginEventView, bool, error) {
	var rows []model.LoginEvent
	err := s.db.Where("admin_id = ? AND created_at >= ?", admin.ID, s.now().AddDate(0, 0, -90)).
		Order("created_at DESC, id DESC").Offset(offset).Limit(21).Find(&rows).Error
	if err != nil {
		return nil, false, err
	}
	more := len(rows) > 20
	if more {
		rows = rows[:20]
	}
	result := make([]LoginEventView, 0, len(rows))
	for _, row := range rows {
		result = append(result, LoginEventView{ID: row.ID, CreatedAt: row.CreatedAt, IP: row.IP,
			Browser: row.Browser, Success: row.Success, Reason: row.Reason,
			Current: row.Success && row.TokenHash == loginDigest(token) && row.SessionVersion == admin.SessionVersion &&
				row.ExpiresAt != nil && row.ExpiresAt.After(s.now())})
	}
	return result, more, nil
}

func clipped(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		runes = runes[:limit]
	}
	return string(runes)
}

func loginBrowser(ua string) string {
	browser := "其他浏览器"
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	os := "未知系统"
	switch {
	case strings.Contains(ua, "Android"):
		os = "Android"
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPad"):
		os = "iOS"
	case strings.Contains(ua, "Windows"):
		os = "Windows"
	case strings.Contains(ua, "Macintosh"):
		os = "macOS"
	case strings.Contains(ua, "Linux"):
		os = "Linux"
	}
	return browser + " · " + os
}
