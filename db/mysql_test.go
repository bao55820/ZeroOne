package db

import (
	"os"
	"testing"
	setting "zeroone/pkg/settings"
)

func TestMain(m *testing.M) {
	// 统一加载配置
	if err := setting.Init(); err != nil {
		panic(err)
	}
	// 运行测试
	os.Exit(m.Run())
}

func TestConnectDB(t *testing.T) {
	if err := ConnectDB(); err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}

	// 检查全局变量 DB 是否被赋值
	if DB == nil {
		t.Fatal("DB 实例初始化失败，仍然为 nil")
	}

	// 尝试一个简单的 Ping
	sqlDB, err := DB.DB()
	if err != nil {
		t.Fatalf("获取底层 sql.DB 失败: %v", err)
	}

	if err := sqlDB.Ping(); err != nil {
		t.Fatalf("数据库 Ping 失败: %v", err)
	}
}
