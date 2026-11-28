package model

import "time"

// MailSetting 与前台公开的站点配置独立，授权码仅以密文保存。
type MailSetting struct {
	ID                uint `gorm:"primaryKey"`
	Enabled           bool
	Host              string `gorm:"type:varchar(254)"`
	Port              string `gorm:"type:varchar(5)"`
	Username          string `gorm:"type:varchar(254)"`
	From              string `gorm:"type:varchar(254)"`
	Mode              string `gorm:"type:varchar(16)"`
	PasswordEncrypted string `gorm:"type:text" json:"-"`
	UpdatedAt         time.Time
}
