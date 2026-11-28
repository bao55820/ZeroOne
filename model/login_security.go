package model

import "time"

// LoginProtection 持久保存失败次数；key 是 IP / IP与账号组合的摘要。
type LoginProtection struct {
	Key          string `gorm:"primaryKey;type:varchar(64)"`
	Failures     uint
	LastFailure  time.Time  `gorm:"type:datetime(3);index"`
	BlockedUntil *time.Time `gorm:"type:datetime(3)"`
}

// LoginEvent 不保存密码、验证码或原始登录凭证。
type LoginEvent struct {
	ID             uint       `gorm:"primaryKey"`
	AdminID        uint       `gorm:"index:idx_login_admin_time,priority:1"`
	CreatedAt      time.Time  `gorm:"type:datetime(3);index:idx_login_admin_time,priority:2;index"`
	IP             string     `gorm:"type:varchar(64)" json:"ip"`
	Browser        string     `gorm:"type:varchar(120)" json:"browser"`
	Success        bool       `json:"success"`
	Reason         string     `gorm:"type:varchar(64)" json:"reason"`
	TokenHash      string     `gorm:"type:varchar(64);index" json:"-"`
	SessionVersion uint       `json:"-"`
	ExpiresAt      *time.Time `gorm:"type:datetime(3)" json:"-"`
}
