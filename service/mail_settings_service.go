package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"zeroone/model"
	"zeroone/pkg/util"

	"gorm.io/gorm"
)

type MailSettingsService struct{ db *gorm.DB }

func NewMailSettingsService(db *gorm.DB) *MailSettingsService { return &MailSettingsService{db: db} }

type MailSettingsInput struct {
	Enabled  bool   `json:"enabled"`
	Host     string `json:"host"`
	Port     string `json:"port"`
	Username string `json:"username"`
	From     string `json:"from"`
	Mode     string `json:"mode"`
	Password string `json:"password"`
}

type MailSettingsView struct {
	MailSettingsInput
	HasPassword        bool   `json:"has_password"`
	PasswordUnreadable bool   `json:"password_unreadable"`
	Ready              bool   `json:"ready"`
	Source             string `json:"source"`
}

const (
	mailSettingsKeyDomain       = "zeroone/mail-settings/v1|"
	legacyMailSettingsKeyDomain = "gin-blog/mail-settings/v1|"
)

func mailCipher(domain string) (cipher.AEAD, error) {
	secret := string(util.MailKey())
	if secret == "" {
		return nil, ErrMailUnavailable
	}
	key := sha256.Sum256([]byte(domain + secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func encryptMailPassword(password string) (string, error) {
	gcm, err := mailCipher(mailSettingsKeyDomain)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(password), []byte("smtp-password"))), nil
}
func decryptMailPassword(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return "", ErrMailUnavailable
	}
	// A project rename must not make previously saved SMTP credentials unreadable.
	// Both formats still require the original application key and valid GCM authentication.
	for _, domain := range []string{mailSettingsKeyDomain, legacyMailSettingsKeyDomain} {
		gcm, err := mailCipher(domain)
		if err != nil || len(data) < gcm.NonceSize()+gcm.Overhead() {
			return "", ErrMailUnavailable
		}
		nonce, ciphertext := data[:gcm.NonceSize()], data[gcm.NonceSize():]
		if password, err := gcm.Open(nil, nonce, ciphertext, []byte("smtp-password")); err == nil {
			return string(password), nil
		}
	}
	return "", ErrMailUnavailable
}

func (s *MailSettingsService) load() (*SMTPMailer, model.MailSetting, string, error) {
	var setting model.MailSetting
	err := s.db.First(&setting, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		m := NewSMTPMailer()
		return m, model.MailSetting{Enabled: m.Ready()}, "environment", nil
	}
	if err != nil {
		return nil, setting, "database", err
	}
	password, err := decryptMailPassword(setting.PasswordEncrypted)
	m := &SMTPMailer{host: setting.Host, port: setting.Port, username: setting.Username, password: password, from: setting.From, mode: setting.Mode}
	return m, setting, "database", err
}

func (s *MailSettingsService) View() (MailSettingsView, error) {
	m, stored, source, err := s.load()
	if m == nil {
		return MailSettingsView{}, err
	}
	// 密钥变更导致解密失败时，仍显示可编辑配置，允许重新输入授权码。
	return MailSettingsView{MailSettingsInput: MailSettingsInput{Enabled: stored.Enabled, Host: m.host, Port: m.port, Username: m.username, From: m.from, Mode: m.mode},
		HasPassword: m.password != "", PasswordUnreadable: stored.PasswordEncrypted != "" && err != nil,
		Ready: stored.Enabled && err == nil && m.Ready(), Source: source}, nil
}

func (s *MailSettingsService) Save(input MailSettingsInput) error {
	m, ciphertext, err := s.prepare(input)
	if err != nil {
		return err
	}
	if input.Password != "" || (ciphertext == "" && m.password != "") {
		ciphertext, err = encryptMailPassword(m.password)
		if err != nil {
			return errors.New("授权码加密失败，无法保存")
		}
	}
	setting := model.MailSetting{ID: 1, Enabled: input.Enabled, Host: m.host, Port: m.port, Username: m.username, From: m.from, Mode: m.mode, PasswordEncrypted: ciphertext}
	return s.db.Save(&setting).Error
}

// prepare 与保存共用校验、授权码复用逻辑，测试配置时不写入数据库。
func (s *MailSettingsService) prepare(input MailSettingsInput) (*SMTPMailer, string, error) {
	var previous model.MailSetting
	err := s.db.First(&previous, 1).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, "", err
	}
	password := input.Password
	ciphertext := previous.PasswordEncrypted
	if password == "" {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			password = NewSMTPMailer().password
		} else if input.Enabled {
			password, err = decryptMailPassword(ciphertext)
			if err != nil {
				return nil, "", errors.New("无法解密已保存的授权码。请先恢复原应用密钥；无法恢复时再输入新授权码")
			}
		}
	}
	m := &SMTPMailer{host: strings.TrimSpace(input.Host), port: strings.TrimSpace(input.Port), username: strings.TrimSpace(input.Username),
		from: strings.TrimSpace(input.From), mode: strings.ToLower(strings.TrimSpace(input.Mode)), password: password}
	if m.from == "" {
		m.from = m.username
	}
	if m.port == "" {
		m.port = "587"
	}
	if m.mode == "" {
		m.mode = "starttls"
		if m.port == "465" {
			m.mode = "tls"
		}
	}
	if input.Enabled && !m.Ready() {
		return nil, "", errors.New("请填写有效的 SMTP 主机、端口、加密方式、发件邮箱和授权码")
	}
	return m, ciphertext, nil
}

// 每次发送读取最新配置，保存后无需重启，数据库配置优先于环境变量。
func (s *MailSettingsService) Ready() bool {
	m, stored, _, err := s.load()
	return err == nil && stored.Enabled && m.Ready()
}
func (s *MailSettingsService) SendCode(ctx context.Context, email, purpose, code string) error {
	m, stored, _, err := s.load()
	if err != nil || !stored.Enabled || !m.Ready() {
		return ErrMailUnavailable
	}
	return m.SendCode(ctx, email, purpose, code)
}
func (s *MailSettingsService) SendTest(ctx context.Context, email string) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	m, stored, _, err := s.load()
	if err != nil || !stored.Enabled || !m.Ready() {
		return ErrMailUnavailable
	}
	if err := m.SendTest(ctx, email); err != nil {
		return errors.New("测试邮件发送失败，请检查主机、端口、授权码及发件权限")
	}
	return nil
}

func (s *MailSettingsService) SendTestWithConfig(ctx context.Context, email string, input MailSettingsInput) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	// 可以测试未启用的配置，测试不改变启用状态。
	input.Enabled = true
	m, _, err := s.prepare(input)
	if err != nil {
		return err
	}
	if err := m.SendTest(ctx, email); err != nil {
		return errors.New("测试邮件发送失败，请检查主机、端口、授权码及发件权限")
	}
	return nil
}
