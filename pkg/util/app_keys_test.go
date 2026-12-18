package util

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestAutomaticKeysSurviveRestart(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	t.Setenv("MAIL_CONFIG_KEY", "")
	root := t.TempDir()
	if err := InitJWTSecret(root); err != nil {
		t.Fatal(err)
	}
	key := JWTKey()
	random, err := base64.StdEncoding.DecodeString(string(key))
	if err != nil || len(random) != 32 {
		t.Fatal("expected 32 random bytes")
	}
	token, err := GenerateTokenWithVersion(3, "admin", 7)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JWT_SECRET", "must-not-rotate-existing-key")
	if err := InitJWTSecret(root); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(key, JWTKey()) {
		t.Fatal("key changed on restart")
	}
	claims, err := ParseToken(token)
	if err != nil || claims.UserID != 3 || claims.SessionVersion != 7 {
		t.Fatal("token invalid after restart", err)
	}
	copyKey := JWTKey()
	copyKey[0] ^= 1
	if !bytes.Equal(key, JWTKey()) {
		t.Fatal("accessor exposed mutable key")
	}
	info, err := os.Stat(filepath.Join(root, AppKeysFile))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("key file permissions", err)
	}
}

func TestLegacyKeysImportedWithoutExecutingConfig(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	t.Setenv("MAIL_CONFIG_KEY", "")
	root := t.TempDir()
	config := "JWT_SECRET=old\\ \\$key\\ \\`literal\\`\nMAIL_CONFIG_KEY='separate-mail-key'\n"
	config += "touch " + filepath.Join(root, "must-not-exist") + "\n"
	if err := os.WriteFile(filepath.Join(root, ".service.env"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err := InitJWTSecret(root); err != nil {
		t.Fatal(err)
	}
	if string(JWTKey()) != "old $key `literal`" || string(MailKey()) != "separate-mail-key" {
		t.Fatal("legacy keys changed")
	}
	if _, err := os.Stat(filepath.Join(root, "must-not-exist")); !os.IsNotExist(err) {
		t.Fatal("config executed")
	}
	if err := os.Remove(filepath.Join(root, ".service.env")); err != nil {
		t.Fatal(err)
	}
	if err := InitJWTSecret(root); err != nil {
		t.Fatal(err)
	}
	if string(MailKey()) != "separate-mail-key" {
		t.Fatal("mail key lost on restart")
	}
}

func TestLegacySecretFileAndInvalidKeys(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	t.Setenv("MAIL_CONFIG_KEY", "")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".jwt_secret"), []byte("original-key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := InitJWTSecret(root); err != nil {
		t.Fatal(err)
	}
	if string(JWTKey()) != "original-key" {
		t.Fatal("legacy file not imported")
	}
	path := filepath.Join(root, AppKeysFile)
	bad := []byte(`{"jwt":"","mail":""}`)
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if err := InitJWTSecret(root); err == nil {
		t.Fatal("corrupt file silently replaced")
	}
	data, _ := os.ReadFile(path)
	if !bytes.Equal(data, bad) {
		t.Fatal("corrupt file overwritten")
	}
}

func TestConcurrentFirstBootPublishesOneKey(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	t.Setenv("MAIL_CONFIG_KEY", "")
	root := t.TempDir()
	results := make(chan appKeys, 8)
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); k, err := loadAppKeys(root, nil); results <- k; errs <- err }()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var first string
	for k := range results {
		if first == "" {
			first = k.JWT
		}
		if first != k.JWT {
			t.Fatal("concurrent starters got different keys")
		}
	}
}

func TestExistingCredentialGuardDoesNotGenerateMissingKeys(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	t.Setenv("MAIL_CONFIG_KEY", "")
	root := t.TempDir()
	block := errors.New("restore the original key")
	guard := func() error { return block }
	if err := InitAppKeys(root, guard); !errors.Is(err, block) {
		t.Fatalf("expected the missing-key error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, AppKeysFile)); !os.IsNotExist(err) {
		t.Fatalf("unexpected key file after the guard rejected generation: %v", err)
	}
	t.Setenv("MAIL_CONFIG_KEY", "previous-mail-key")
	if err := InitAppKeys(root, guard); err != nil || string(MailKey()) != "previous-mail-key" {
		t.Fatalf("legacy mail key was not preserved: %v", err)
	}
}

func TestLegacyWordDecoding(t *testing.T) {
	for input, expected := range map[string]string{
		`abc\ def\$\%`: "abc def$%",
		`"a\$b"`:       "a$b",
		`$'a\nb\'c'`:   "a\nb'c",
		`''`:           "",
	} {
		actual, err := decodeLegacyWord(input)
		if err != nil || actual != expected {
			t.Fatalf("%q: %q, %v", input, actual, err)
		}
	}
	if _, err := decodeLegacyWord("$(id)"); err == nil {
		t.Fatal("shell expression accepted")
	}
}
