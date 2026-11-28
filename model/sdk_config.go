package model

import "time"

// SdkConfig 第三方 AI 服务集成配置
// 表名：sdk_configs (GORM 复数命名策略)
type SdkConfig struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Name      string    `gorm:"column:name;size:100" json:"name"`                            // 名称，如「百宝箱AI助手」
	SdkType   string    `gorm:"column:sdk_type;size:50" json:"sdk_type"`                     // SDK 类型，如 tbox_chat
	AppID     string    `gorm:"column:app_id;size:200" json:"app_id"`                        // 应用 ID
	ApiKey    string    `gorm:"column:api_key;size:500" json:"api_key"`                      // API 密钥 (Bearer Token，明文存储)
	ApiURL    string    `gorm:"column:api_url;size:500" json:"api_url"`                      // API 地址
	IsActive  int       `gorm:"column:is_active;type:tinyint(1);default:1" json:"is_active"` // 是否启用
	CreatedAt time.Time `gorm:"column:created_at" json:"created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updated_at"`
}

// TableName 指定表名
func (SdkConfig) TableName() string {
	return "sdk_configs"
}
