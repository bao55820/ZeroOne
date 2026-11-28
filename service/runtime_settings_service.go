package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	setting "zeroone/pkg/settings"

	"gorm.io/gorm"
)

var runtimeStarted = time.Now()

type RuntimeSettingsService struct {
	mu             sync.Mutex
	path           string
	active         setting.MySQLConf
	source         string
	db             *gorm.DB
	testConnection func(context.Context, setting.MySQLConf) error
}

func NewRuntimeSettingsService(db *gorm.DB) *RuntimeSettingsService {
	return &RuntimeSettingsService{path: setting.RuntimePath, active: *setting.MySQLSetting,
		source: setting.MySQLSource, db: db, testConnection: testMySQLConnection}
}

type MySQLRuntimeView struct {
	setting.MySQLConf
	HasPassword bool `json:"has_password"`
}

func redactMySQL(c setting.MySQLConf) MySQLRuntimeView {
	view := MySQLRuntimeView{MySQLConf: c, HasPassword: c.Password != ""}
	view.Password = ""
	return view
}

type RuntimeSettingsView struct {
	Active          MySQLRuntimeView  `json:"active"`
	Saved           MySQLRuntimeView  `json:"saved"`
	Pending         bool              `json:"pending"`
	Source          string            `json:"source"`
	NextSource      string            `json:"next_source"`
	Path            string            `json:"path"`
	DatabaseOK      bool              `json:"database_ok"`
	AppPort         int               `json:"app_port"`
	Platform        string            `json:"platform"`
	GoVersion       string            `json:"go_version"`
	UptimeSeconds   int64             `json:"uptime_seconds"`
	Nginx           setting.NginxConf `json:"nginx"`
	MySQLVerifiedAt *time.Time        `json:"mysql_verified_at"`
}

// Includes the password so a manually edited credential cannot reuse an older
// success record. The digest stays in the private file, never in API responses.
func mysqlFingerprint(config setting.MySQLConf) string {
	data, _ := json.Marshal(config)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func verifiedMySQL(config setting.MySQLConf) *setting.MySQLVerification {
	return &setting.MySQLVerification{Fingerprint: mysqlFingerprint(config), VerifiedAt: time.Now().UTC()}
}

func (s *RuntimeSettingsService) View(ctx context.Context) (RuntimeSettingsView, error) {
	s.mu.Lock()
	config, err := setting.ReadRuntime(s.path)
	// Older versions tested during saving but did not keep a verification
	// record. Establish fresh evidence once before marking their config green.
	if err == nil && config.MySQL != nil && config.MySQLVerification == nil {
		if testErr := s.testConnection(ctx, *config.MySQL); testErr == nil {
			config.MySQLVerification = verifiedMySQL(*config.MySQL)
			err = setting.WriteRuntime(s.path, config)
		}
	}
	s.mu.Unlock()
	if err != nil {
		return RuntimeSettingsView{}, err
	}
	saved, nextSource := s.active, s.source
	var verifiedAt *time.Time
	if config.MySQL != nil {
		saved = *config.MySQL
		nextSource = ".runtime.json（优先于 MYSQL_* 环境变量）"
		if record := config.MySQLVerification; record != nil && !record.VerifiedAt.IsZero() && record.Fingerprint == mysqlFingerprint(saved) {
			verifiedAt = &record.VerifiedAt
		}
	}
	port := 8081
	if value, err := strconv.Atoi(os.Getenv("PORT")); err == nil && value > 0 && value <= 65535 {
		port = value
	}
	nginx := setting.NginxConf{Port: port, UploadMB: 20}
	if config.Nginx != nil {
		nginx = *config.Nginx
	}
	healthy := false
	if s.db != nil {
		if pool, err := s.db.DB(); err == nil {
			pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			healthy = pool.PingContext(pingCtx) == nil
			cancel()
		}
	}
	return RuntimeSettingsView{Active: redactMySQL(s.active), Saved: redactMySQL(saved),
		Pending: saved != s.active, Source: s.source, NextSource: nextSource, Path: s.path,
		DatabaseOK: healthy, AppPort: port, Platform: runtime.GOOS + "/" + runtime.GOARCH,
		GoVersion: runtime.Version(), UptimeSeconds: int64(time.Since(runtimeStarted).Seconds()), Nginx: nginx,
		MySQLVerifiedAt: verifiedAt}, nil
}

func (s *RuntimeSettingsService) prepare(input setting.MySQLConf) (setting.MySQLConf, error) {
	input.Host, input.User, input.DBName = strings.TrimSpace(input.Host), strings.TrimSpace(input.User), strings.TrimSpace(input.DBName)
	stored, err := setting.ReadRuntime(s.path)
	if err != nil {
		return input, err
	}
	if input.Password == "" {
		input.Password = s.active.Password
		if stored.MySQL != nil {
			input.Password = stored.MySQL.Password
		}
	}
	return input, setting.ValidateMySQL(input)
}

func testMySQLConnection(ctx context.Context, config setting.MySQLConf) error {
	pool, err := sql.Open("mysql", setting.MySQLDSN(config))
	if err != nil {
		return errors.New("MySQL 连接配置无效")
	}
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	testCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// Ping authenticates to the named database without creating tables or
	// migrating anything. Do not return driver text which may contain secrets.
	if err := pool.PingContext(testCtx); err != nil {
		return errors.New("MySQL 连接失败，请检查主机、端口、账号密码、数据库是否存在及网络访问权限")
	}
	return nil
}

func (s *RuntimeSettingsService) Test(ctx context.Context, input setting.MySQLConf) error {
	s.mu.Lock()
	config, err := s.prepare(input)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return s.testConnection(ctx, config)
}

func (s *RuntimeSettingsService) Save(ctx context.Context, input setting.MySQLConf) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	config, err := s.prepare(input)
	if err != nil {
		return err
	}
	// Test this exact version during saving; previous browser test results are
	// never trusted as proof that changed form data works.
	if err := s.testConnection(ctx, config); err != nil {
		return err
	}
	stored, err := setting.ReadRuntime(s.path)
	if err != nil {
		return err
	}
	stored.MySQL = &config
	stored.MySQLVerification = verifiedMySQL(config)
	return setting.WriteRuntime(s.path, stored)
}

func (s *RuntimeSettingsService) GenerateNginx(input setting.NginxConf) (string, error) {
	input.Domain = strings.ToLower(strings.TrimSpace(input.Domain))
	content, err := setting.GenerateNginx(input)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := setting.ReadRuntime(s.path)
	if err != nil {
		return "", err
	}
	stored.Nginx = &input
	if err := setting.WriteRuntime(s.path, stored); err != nil {
		return "", err
	}
	return content, nil
}
