package model

import "time"

// Admin 定义了后台管理员的结构
type Admin struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	CreatedAt time.Time `gorm:"column:created_at;type:datetime" json:"created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at;type:datetime" json:"updated_at"`

	Username        string     `gorm:"column:username;type:varchar(50);unique" json:"username"`
	PasswordHash    string     `gorm:"column:password_hash;type:varchar(100)" json:"-"`
	Status          uint8      `gorm:"column:status;type:tinyint unsigned;default:1" json:"status"`
	SessionVersion  uint       `gorm:"column:session_version;not null;default:0" json:"-"`
	Email           *string    `gorm:"type:varchar(254);uniqueIndex" json:"-"`
	EmailVerifiedAt *time.Time `gorm:"type:datetime(3)" json:"-"`
}

func (Admin) TableName() string {
	return "admins"
}

func (a Admin) HasVerifiedEmail() bool {
	return a.HasEmail() && a.EmailVerifiedAt != nil
}

func (a Admin) HasEmail() bool { return a.Email != nil && *a.Email != "" }

func (a Admin) LoginAccount() string {
	if a.HasEmail() {
		return *a.Email
	}
	return a.Username
}

// EmailChallenge 每个管理员、用途仅保留最近一次验证码，不存储验证码明文。
type EmailChallenge struct {
	AdminID        uint   `gorm:"primaryKey;autoIncrement:false"`
	Purpose        string `gorm:"primaryKey;type:varchar(16)"`
	Email          string `gorm:"type:varchar(254);not null"`
	Nonce          string `gorm:"type:varchar(64);not null"`
	CodeHash       string `gorm:"type:varchar(64);not null"`
	SessionVersion uint
	Attempts       uint
	SentAt         time.Time  `gorm:"type:datetime(3)"`
	ExpiresAt      time.Time  `gorm:"type:datetime(3)"`
	ConsumedAt     *time.Time `gorm:"type:datetime(3)"`
	BlockedUntil   *time.Time `gorm:"type:datetime(3)"`
}

type EmailRateLimit struct {
	Key          string    `gorm:"primaryKey;type:varchar(64)"`
	WindowStart  time.Time `gorm:"type:datetime(3);index"`
	Count        uint
	BlockedUntil *time.Time `gorm:"type:datetime(3)"`
}

type LoginReq struct {
	Username string `json:"username" form:"username" binding:"required"`
	Password string `json:"password" form:"password" binding:"required"`
	Captcha  string `json:"captcha" form:"captcha" binding:"required"`
}
