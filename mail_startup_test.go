package main

import (
	"testing"

	"zeroone/model"
	"zeroone/pkg/testutil"
)

func TestMailCredentialsRequireOriginalKeyEvenWhenDisabled(t *testing.T) {
	database := testutil.AdminDB(t)
	t.Setenv("ZEROONE_ALLOW_MAIL_KEY_RESET", "")
	if err := checkMailKeyGeneration(database); err != nil {
		t.Fatalf("empty settings table should allow first startup: %v", err)
	}
	if err := database.Create(&model.MailSetting{ID: 1, PasswordEncrypted: "a stored credential"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := checkMailKeyGeneration(database); err == nil {
		t.Fatal("a saved credential must block an automatic key reset even with sending disabled")
	}
	t.Setenv("ZEROONE_ALLOW_MAIL_KEY_RESET", "1")
	if err := checkMailKeyGeneration(database); err != nil {
		t.Fatalf("a deliberate reset should allow startup: %v", err)
	}
}
