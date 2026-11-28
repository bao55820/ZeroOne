package testutil

import (
	"database/sql"
	"fmt"
	"testing"
	setting "zeroone/pkg/settings"
	"zeroone/pkg/util"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// AdminDB 使用单独连接的临时表，绝不写入真实管理员表。
func AdminDB(t *testing.T) *gorm.DB {
	t.Helper()
	if err := util.InitJWTSecret(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := setting.Init(); err != nil {
		t.Fatal(err)
	}
	cfg := mysqlDriver.NewConfig()
	cfg.User, cfg.Passwd = setting.MySQLSetting.User, setting.MySQLSetting.Password
	cfg.Net, cfg.Addr = "tcp", fmt.Sprintf("%s:%d", setting.MySQLSetting.Host, setting.MySQLSetting.Port)
	cfg.DBName, cfg.ParseTime = setting.MySQLSetting.DBName, true
	sqlDB, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	conn, err := sqlDB.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	testDB, err := gorm.Open(mysql.New(mysql.Config{Conn: conn, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := testDB.Exec(`CREATE TEMPORARY TABLE admins (
		id bigint unsigned AUTO_INCREMENT PRIMARY KEY,
		created_at datetime(3), updated_at datetime(3),
		username varchar(50) NOT NULL UNIQUE, password_hash varchar(100) NOT NULL,
		status tinyint unsigned NOT NULL DEFAULT 1,
		session_version bigint unsigned NOT NULL DEFAULT 0,
		email varchar(254) NULL UNIQUE, email_verified_at datetime(3)
	) ENGINE=InnoDB`).Error; err != nil {
		t.Fatal(err)
	}
	for _, ddl := range []string{
		"CREATE TEMPORARY TABLE login_protections (`key` varchar(64) PRIMARY KEY, failures bigint unsigned DEFAULT 0, last_failure datetime(3), blocked_until datetime(3)) ENGINE=InnoDB",
		`CREATE TEMPORARY TABLE login_events (
			id bigint unsigned AUTO_INCREMENT PRIMARY KEY, admin_id bigint unsigned,
			created_at datetime(3), ip varchar(64), browser varchar(120), success boolean,
			reason varchar(64), token_hash varchar(64), session_version bigint unsigned, expires_at datetime(3)
		) ENGINE=InnoDB`,
		`CREATE TEMPORARY TABLE mail_settings (
			id bigint unsigned PRIMARY KEY, enabled boolean, host varchar(254), port varchar(5),
			username varchar(254), ` + "`from`" + ` varchar(254), mode varchar(16), password_encrypted text, updated_at datetime(3)
		) ENGINE=InnoDB`,
		`CREATE TEMPORARY TABLE email_challenges (
			admin_id bigint unsigned NOT NULL, purpose varchar(16) NOT NULL, email varchar(254) NOT NULL,
			nonce varchar(64) NOT NULL, code_hash varchar(64) NOT NULL, session_version bigint unsigned DEFAULT 0,
			attempts bigint unsigned DEFAULT 0, sent_at datetime(3), expires_at datetime(3), consumed_at datetime(3), blocked_until datetime(3),
			PRIMARY KEY (admin_id, purpose)
		) ENGINE=InnoDB`,
		"CREATE TEMPORARY TABLE email_rate_limits (`key` varchar(64) PRIMARY KEY, window_start datetime(3), count bigint unsigned DEFAULT 0, blocked_until datetime(3)) ENGINE=InnoDB",
	} {
		if err := testDB.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	return testDB
}
