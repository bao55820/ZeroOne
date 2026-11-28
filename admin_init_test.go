package main

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/testutil"
	"zeroone/utils"
)

func TestAdminInitializationRejectsBlankPasswordWithoutCreatingAccount(t *testing.T) {
	testDB := testutil.AdminDB(t)
	originalDB := db.DB
	db.DB = testDB
	t.Cleanup(func() { db.DB = originalDB })

	for _, password := range []string{"", " \t\n"} {
		t.Setenv(adminInitPasswordEnvKey, password)
		if err := initAdminData(); !errors.Is(err, errAdminInitPasswordRequired) {
			t.Fatalf("expected initialization to require a password, got %v", err)
		}
	}

	var count int64
	if err := testDB.Model(&model.Admin{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("blank password must not create an account: count=%d, err=%v", count, err)
	}
}

func TestAdminInitializationPreservesRenamedAccountAndBoundEmail(t *testing.T) {
	testDB := testutil.AdminDB(t)
	originalDB := db.DB
	db.DB = testDB
	t.Cleanup(func() { db.DB = originalDB })
	initialize := func() {
		t.Helper()
		if err := initAdminData(); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(adminInitPasswordEnvKey, "initial-test-password")
	initialize()
	var admin model.Admin
	if err := testDB.First(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if admin.Username != "admin" || !utils.CheckPassword("initial-test-password", admin.PasswordHash) {
		t.Fatal("initial account was not created")
	}
	if err := testDB.Model(&admin).Update("username", "renamed-admin").Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv(adminInitPasswordEnvKey, "")
	initialize()
	var count int64
	testDB.Model(&model.Admin{}).Count(&count)
	var stored model.Admin
	testDB.First(&stored, admin.ID)
	if count != 1 || stored.Username != "renamed-admin" || stored.PasswordHash != admin.PasswordHash {
		t.Fatal("restart recreated admin or changed existing credentials")
	}
	email := "owner@example.com"
	now := stored.CreatedAt
	if err := testDB.Model(&stored).Updates(map[string]interface{}{"email": email, "email_verified_at": now}).Error; err != nil {
		t.Fatal(err)
	}
	initialize()
	testDB.First(&stored, admin.ID)
	if !stored.HasVerifiedEmail() || *stored.Email != email {
		t.Fatal("restart lost bound email")
	}
	// Old reset environment variables must no longer alter existing accounts.
	t.Setenv("ADMIN_RESET_PASSWORD", "must-not-change-password")
	t.Setenv(adminInitPasswordEnvKey, "different-init-password")
	initialize()
	testDB.First(&stored, admin.ID)
	if stored.Username != "renamed-admin" || stored.ID != admin.ID ||
		!utils.CheckPassword("initial-test-password", stored.PasswordHash) || stored.SessionVersion != 0 {
		t.Fatal("startup environment changed the existing account or credentials")
	}
}

func TestDocumentedDatabaseRecoveryWithHtpasswd(t *testing.T) {
	tool, err := exec.LookPath("htpasswd")
	if err != nil {
		t.Skip("htpasswd is not installed")
	}
	// A test-only password verifies the documented Apache bcrypt format.
	out, err := exec.Command(tool, "-nbBC", "10", "", "database-test-password").Output()
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.TrimPrefix(strings.TrimSpace(string(out)), ":")
	testDB := testutil.AdminDB(t)
	admin := model.Admin{Username: "renamed-admin", PasswordHash: utils.HashPassword("old-password"), Status: 1}
	email := "owner@example.com"
	admin.Email = &email
	if err := testDB.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	result := testDB.Exec(`UPDATE admins SET password_hash = ?,
		session_version = COALESCE(session_version, 0) + 1, updated_at = NOW()
		WHERE id = ?`, hash, admin.ID)
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("documented recovery update failed", result.Error)
	}
	var stored model.Admin
	if err := testDB.First(&stored, admin.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !utils.CheckPassword("database-test-password", stored.PasswordHash) ||
		utils.CheckPassword("old-password", stored.PasswordHash) ||
		stored.SessionVersion != 1 || stored.LoginAccount() != email {
		t.Fatal("SQL recovery did not preserve account or invalidate old credentials")
	}
	if err := testDB.Exec("DELETE FROM email_challenges WHERE admin_id = ?", admin.ID).Error; err != nil {
		t.Fatal(err)
	}
}
