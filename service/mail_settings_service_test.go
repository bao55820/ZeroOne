package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"zeroone/model"
	"zeroone/pkg/testutil"
	"zeroone/pkg/util"
	"zeroone/utils"
)

func TestMailSettingsReadsAuthorizationSavedBeforeRename(t *testing.T) {
	testDB := testutil.AdminDB(t)
	const appKey = "legacy-mail-fixture-key"
	const password = "legacy-smtp-authorization"
	t.Setenv("MAIL_CONFIG_KEY", appKey)
	oldRoot := t.TempDir()
	if err := util.InitJWTSecret(oldRoot); err != nil {
		t.Fatal(err)
	}
	// Reproduce the format written by the old release, independently of the reader.
	digest := sha256.Sum256([]byte("gin-blog/mail-settings/v1|" + appKey))
	block, err := aes.NewCipher(digest[:])
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	encrypted := base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(password), []byte("smtp-password")))
	row := model.MailSetting{ID: 1, Enabled: true, Host: "smtp.example.com", Port: "465", Mode: "tls",
		Username: "sender@example.com", From: "sender@example.com", PasswordEncrypted: encrypted}
	if err := testDB.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	settings := NewMailSettingsService(testDB)
	mailer, _, _, err := settings.load()
	if err != nil || mailer.password != password || !NewEmailService(testDB).Ready() {
		t.Fatal("old authorization did not restore password recovery readiness", err)
	}
	var stored model.MailSetting
	if err := testDB.First(&stored, 1).Error; err != nil || stored.PasswordEncrypted != encrypted {
		t.Fatal("reading the old authorization must not rewrite the database", err)
	}
	t.Setenv("MAIL_CONFIG_KEY", "different-mail-key")
	if err := util.InitJWTSecret(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if settings.Ready() {
		t.Fatal("old authorization accepted with the wrong application key")
	}
	view, err := settings.View()
	if err != nil || !view.PasswordUnreadable || view.HasPassword || !view.Enabled {
		t.Fatalf("wrong key should report unreadable ciphertext without changing enablement: %+v (%v)", view, err)
	}
	if err := util.InitJWTSecret(oldRoot); err != nil {
		t.Fatal(err)
	}
	view, err = settings.View()
	if err != nil || view.PasswordUnreadable || !view.HasPassword || !view.Ready || view.Password != "" {
		t.Fatalf("restored original key should make the saved authorization reusable: %+v (%v)", view, err)
	}
	if err := settings.Save(view.MailSettingsInput); err != nil {
		t.Fatalf("saving with a blank authorization should reuse the stored value: %v", err)
	}
	if err := testDB.First(&stored, 1).Error; err != nil || stored.PasswordEncrypted != encrypted {
		t.Fatal("blank authorization did not preserve the original ciphertext", err)
	}
}

func TestUnverifiedLoginEmailCannotRecoverOrDowngradeVerifiedEmail(t *testing.T) {
	testDB := testutil.AdminDB(t)
	t.Setenv("JWT_SECRET", "unverified-email-test")
	t.Setenv("SMTP_HOST", "")
	if err := util.InitJWTSecret(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	admin := model.Admin{Username: "admin", PasswordHash: utils.HashPassword("old-password"), Status: 1}
	if err := testDB.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewEmailService(testDB)
	if err := svc.SetLoginEmail(&admin, "owner@example.com", "other@example.com", "old-password"); err == nil {
		t.Fatal("mismatched email accepted")
	}
	if err := svc.SetLoginEmail(&admin, "owner@example.com", "owner@example.com", "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
	if err := svc.SetLoginEmail(&admin, "Owner@Example.com", "owner@example.com", "old-password"); err != nil {
		t.Fatal(err)
	}
	var current model.Admin
	if err := testDB.First(&current, admin.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !current.HasEmail() || current.HasVerifiedEmail() || current.LoginAccount() != "owner@example.com" || current.SessionVersion != 1 {
		t.Fatal("wrong unverified state")
	}
	login := NewAdminService(testDB)
	if _, err := login.Login(model.LoginReq{Username: "owner@example.com", Password: "old-password"}); err != nil {
		t.Fatal("unverified email cannot log in", err)
	}
	if _, err := login.Login(model.LoginReq{Username: "admin", Password: "old-password"}); err == nil {
		t.Fatal("legacy username still accepted")
	}
	if err := svc.ResetPassword("owner@example.com", "482703", "new-password", "ip"); err != ErrEmailCodeInvalid {
		t.Fatalf("unverified email can recover: %v", err)
	}
	if err := svc.SendResetCode(context.Background(), "owner@example.com", "ip"); err != ErrRecoveryEmailInvalid {
		t.Fatalf("unverified recovery email not rejected: %v", err)
	}
	if err := svc.SetLoginEmail(&admin, "stale@example.com", "stale@example.com", "old-password"); err != ErrAdminSessionExpired {
		t.Fatal("stale update accepted")
	}
	now := time.Now()
	if err := testDB.Model(&current).Update("email_verified_at", now).Error; err != nil {
		t.Fatal(err)
	}
	testDB.First(&current, admin.ID)
	if err := svc.SetLoginEmail(&current, "new@example.com", "new@example.com", "old-password"); err == nil {
		t.Fatal("verified email downgraded without SMTP")
	}
}

func TestMailSettingsEncryptionAndLiveConfiguration(t *testing.T) {
	testDB := testutil.AdminDB(t)
	t.Setenv("JWT_SECRET", "mail-setting-test-secret")
	t.Setenv("MAIL_CONFIG_KEY", "")
	t.Setenv("SMTP_HOST", "")
	settings := NewMailSettingsService(testDB)
	emailSvc := NewEmailService(testDB)
	if emailSvc.Ready() {
		t.Fatal("unexpected initial config")
	}
	input := MailSettingsInput{Enabled: true, Host: "smtp.example.com", Port: "465", Mode: "tls", Username: "sender@example.com", From: "sender@example.com", Password: "authorization-secret"}
	if err := settings.Save(input); err != nil {
		t.Fatal(err)
	}
	if !emailSvc.Ready() {
		t.Fatal("configuration did not take effect in existing service")
	}
	var row model.MailSetting
	if err := testDB.First(&row, 1).Error; err != nil {
		t.Fatal(err)
	}
	if row.PasswordEncrypted == input.Password || strings.Contains(row.PasswordEncrypted, input.Password) {
		t.Fatal("SMTP password saved in plaintext")
	}
	view, err := settings.View()
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), input.Password) || view.Password != "" || !view.HasPassword || !view.Ready {
		t.Fatal("SMTP password exposed")
	}
	input.Password = ""
	input.Host = "smtp.next.example.com"
	if err := settings.Save(input); err != nil {
		t.Fatal(err)
	}
	testDB.First(&row, 1)
	password, err := decryptMailPassword(row.PasswordEncrypted)
	if err != nil || password != "authorization-secret" {
		t.Fatal("blank password did not preserve original secret")
	}
	admin := model.Admin{Username: "admin", Status: 1, PasswordHash: utils.HashPassword("old-password")}
	if err := testDB.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := emailSvc.SetLoginEmail(&admin, "owner@example.com", "owner@example.com", "old-password"); err == nil {
		t.Fatal("direct set allowed with SMTP configured")
	}
	input.Enabled = false
	if err := settings.Save(input); err != nil {
		t.Fatal(err)
	}
	if emailSvc.Ready() {
		t.Fatal("disabled mail settings did not take effect")
	}
	t.Setenv("SMTP_HOST", "smtp.env.example.com")
	t.Setenv("SMTP_USERNAME", "env@example.com")
	t.Setenv("SMTP_PASSWORD", "env-secret")
	if emailSvc.Ready() {
		t.Fatal("disabled database configuration fell back to environment")
	}
	t.Setenv("JWT_SECRET", "rotated-secret")
	if err := util.InitJWTSecret(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	input.Enabled = true
	if err := settings.Save(input); err == nil {
		t.Fatal("encrypted secret accepted after key change")
	}
	input.Password = "new-authorization-secret"
	if err := settings.Save(input); err != nil {
		t.Fatal("could not replace secret after key rotation", err)
	}
	if !emailSvc.Ready() {
		t.Fatal("updated secret not usable")
	}
}

func TestMailPasswordSurvivesAutomaticKeyRestart(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	t.Setenv("MAIL_CONFIG_KEY", "")
	root := t.TempDir()
	if err := util.InitJWTSecret(root); err != nil {
		t.Fatal(err)
	}
	encrypted, err := encryptMailPassword("smtp-authorization")
	if err != nil {
		t.Fatal(err)
	}
	if err := util.InitJWTSecret(root); err != nil {
		t.Fatal(err)
	}
	password, err := decryptMailPassword(encrypted)
	if err != nil || password != "smtp-authorization" {
		t.Fatal("saved SMTP authorization unusable after restart", err)
	}
}
