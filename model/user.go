package model

import "time"

// User 定义了用户的结构
type User struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	CreatedAt time.Time `gorm:"column:created_at;type:datetime" json:"created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at;type:datetime" json:"updated_at"`

	Username     string `gorm:"column:username;type:varchar(50);unique" json:"username"`
	PasswordHash string `gorm:"column:password_hash;type:varchar(100)" json:"-"`
	Status       uint8  `gorm:"column:status;type:tinyint unsigned;default:1" json:"status"`
}

func (User) TableName() string {
	return "users"
}
