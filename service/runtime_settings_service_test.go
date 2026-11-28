package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	setting "zeroone/pkg/settings"
)

func TestRuntimeSaveTestsPreservesSecretsAndKeepsActiveConnection(t *testing.T) {
	active := setting.MySQLConf{Host: "127.0.0.1", Port: 3306, User: "blog", Password: "active-secret", DBName: "old_db"}
	s := &RuntimeSettingsService{path: filepath.Join(t.TempDir(), ".runtime.json"), active: active, source: "yaml"}
	input := active
	input.DBName, input.Password = "new_db", "new-secret"
	tested := 0
	s.testConnection = func(_ context.Context, c setting.MySQLConf) error {
		tested++
		if c != input {
			t.Fatal("save tested a different configuration")
		}
		return errors.New("connection failed")
	}
	if err := s.Save(t.Context(), input); err == nil {
		t.Fatal("saved untested config")
	}
	if _, err := os.Stat(s.path); !os.IsNotExist(err) {
		t.Fatal("failed test wrote a file")
	}
	s.testConnection = func(_ context.Context, c setting.MySQLConf) error {
		tested++
		if c != input {
			t.Fatal("test/save did not preserve requested password")
		}
		return nil
	}
	if err := s.Test(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path); !os.IsNotExist(err) {
		t.Fatal("test mutated config")
	}
	if err := s.Save(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	if tested != 3 {
		t.Fatal("save did not retest")
	}
	if s.active != active {
		t.Fatal("save changed active connection")
	}
	initial, err := setting.ReadRuntime(s.path)
	if err != nil || initial.MySQLVerification == nil || initial.MySQLVerification.VerifiedAt.IsZero() {
		t.Fatal("successful save did not persist verification")
	}
	if _, err := s.GenerateNginx(setting.NginxConf{Domain: "blog.example.com", Port: 8081, UploadMB: 20}); err != nil {
		t.Fatal(err)
	}
	afterNginx, err := setting.ReadRuntime(s.path)
	if err != nil || *afterNginx.MySQLVerification != *initial.MySQLVerification {
		t.Fatal("Nginx generation changed MySQL verification")
	}
	blank := input
	blank.Password = ""
	if err := s.Save(t.Context(), blank); err != nil {
		t.Fatal(err)
	}
	stored, err := setting.ReadRuntime(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if *stored.MySQL != input || stored.Nginx == nil {
		t.Fatal("save lost password or unrelated Nginx settings")
	}
	view, err := s.View(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(view)
	if !view.Pending || !view.Saved.HasPassword || strings.Contains(string(body), "active-secret") || strings.Contains(string(body), "new-secret") {
		t.Fatal("view lost pending state or leaked passwords")
	}
	if view.Active.DBName != "old_db" || view.Saved.DBName != "new_db" {
		t.Fatal("active and saved values conflated")
	}
	if view.MySQLVerifiedAt == nil || !view.MySQLVerifiedAt.Equal(stored.MySQLVerification.VerifiedAt) ||
		strings.Contains(string(body), stored.MySQLVerification.Fingerprint) {
		t.Fatal("view lost verification time or exposed the private digest")
	}
	info, _ := os.Stat(s.path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("config file permissions are not private")
	}
	before, _ := os.ReadFile(s.path)
	s.testConnection = func(context.Context, setting.MySQLConf) error { return errors.New("unreachable") }
	if err := s.Save(t.Context(), input); err == nil {
		t.Fatal("failed save reported success")
	}
	after, _ := os.ReadFile(s.path)
	if string(before) != string(after) {
		t.Fatal("failed save damaged previous config")
	}
	// The restarted process must report no pending change for the same config.
	s.active = input
	view, err = s.View(t.Context())
	if err != nil || view.Pending {
		t.Fatal("pending state persisted after simulated restart")
	}
	restarted := &RuntimeSettingsService{path: s.path, active: input,
		testConnection: func(context.Context, setting.MySQLConf) error {
			t.Fatal("persisted verification unexpectedly retested")
			return nil
		}}
	view, err = restarted.View(t.Context())
	if err != nil || view.MySQLVerifiedAt == nil || !view.MySQLVerifiedAt.Equal(stored.MySQLVerification.VerifiedAt) {
		t.Fatal("verification disappeared after service restart")
	}
	// Changing any saved parameter, including a secret, invalidates the proof.
	stored.MySQL.Password = "manually-changed-secret"
	if err := setting.WriteRuntime(s.path, stored); err != nil {
		t.Fatal(err)
	}
	view, err = restarted.View(t.Context())
	if err != nil || view.MySQLVerifiedAt != nil {
		t.Fatal("edited password reused stale verification")
	}
}

func TestLegacyRuntimeVerificationIsRecordedOnlyAfterConnectionSuccess(t *testing.T) {
	config := setting.MySQLConf{Host: "localhost", Port: 3306, User: "blog", DBName: "gin_blog"}
	path := filepath.Join(t.TempDir(), ".runtime.json")
	if err := setting.WriteRuntime(path, setting.RuntimeConfig{MySQL: &config}); err != nil {
		t.Fatal(err)
	}
	tests := 0
	s := &RuntimeSettingsService{path: path, active: config, testConnection: func(context.Context, setting.MySQLConf) error {
		tests++
		return errors.New("unreachable")
	}}
	original, _ := os.ReadFile(path)
	view, err := s.View(t.Context())
	if err != nil || view.MySQLVerifiedAt != nil {
		t.Fatal("legacy connection was marked verified without evidence")
	}
	after, _ := os.ReadFile(path)
	if string(original) != string(after) {
		t.Fatal("failed legacy test wrote a record")
	}
	s.testConnection = func(context.Context, setting.MySQLConf) error { tests++; return nil }
	view, err = s.View(t.Context())
	if err != nil || view.MySQLVerifiedAt == nil {
		t.Fatal("legacy successful verification was not recorded")
	}
	time := *view.MySQLVerifiedAt
	view, err = s.View(t.Context())
	if err != nil || view.MySQLVerifiedAt == nil || *view.MySQLVerifiedAt != time || tests != 2 {
		t.Fatal("persisted legacy verification was lost or repeatedly tested")
	}
}

func TestRuntimeFirstSavePreservesActivePasswordAndWriteFailure(t *testing.T) {
	active := setting.MySQLConf{Host: "localhost", Port: 3306, User: "blog", Password: "active-secret", DBName: "gin_blog"}
	s := &RuntimeSettingsService{path: filepath.Join(t.TempDir(), ".runtime.json"), active: active}
	s.testConnection = func(_ context.Context, c setting.MySQLConf) error {
		if c.Password != active.Password {
			t.Fatal("blank password did not preserve active secret")
		}
		return nil
	}
	input := active
	input.Password = ""
	if err := s.Save(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	s.path = filepath.Join(t.TempDir(), "missing", ".runtime.json")
	if err := s.Save(t.Context(), input); err == nil {
		t.Fatal("write failure reported success")
	}
}

func TestRealMySQLConnectionTest(t *testing.T) {
	// Connection-only integration check; no table creation or migration.
	if err := setting.Init(); err != nil {
		t.Fatal(err)
	}
	if err := testMySQLConnection(t.Context(), *setting.MySQLSetting); err != nil {
		t.Fatal(err)
	}
}
