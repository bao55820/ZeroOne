package db

import (
	"fmt"
	"time"
	logger "zeroone/pkg/logger"
	setting "zeroone/pkg/settings"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

var DB *gorm.DB

// ConnectDB 初始化 GORM 连接。连接失败时返回 error，由调用方决定重试或退出。
func ConnectDB() error {
	dsn := setting.MySQLDSN(*setting.MySQLSetting)

	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		NamingStrategy: schema.NamingStrategy{SingularTable: false},
	})
	if err != nil {
		return fmt.Errorf("打开数据库连接失败: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("获取底层数据库连接失败: %w", err)
	}
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)

	if err := sqlDB.Ping(); err != nil {
		return fmt.Errorf("数据库 Ping 失败: %w", err)
	}

	DB = db
	logger.Infof("✅ 数据库连接成功，连接池已就绪")
	return nil
}
