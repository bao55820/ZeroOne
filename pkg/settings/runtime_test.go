package setting

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	mysql "github.com/go-sql-driver/mysql"
)

func TestRuntimeStartupOverridesEnvironment(t *testing.T) {
	oldMySQL, oldRedis, oldApp := *MySQLSetting, *RedisSetting, *AppSetting
	oldPath, oldSource := RuntimePath, MySQLSource
	t.Cleanup(func() {
		*MySQLSetting, *RedisSetting, *AppSetting = oldMySQL, oldRedis, oldApp
		RuntimePath, MySQLSource = oldPath, oldSource
	})
	root := t.TempDir()
	t.Chdir(root)
	if err := os.Mkdir(filepath.Join(root, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config/config.yaml"),
		[]byte("mysql:\n  host: yaml.example.com\n  port: 3306\n  user: yaml\n  password: yaml-secret\n  dbname: yaml_db\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MYSQL_HOST", "env.example.com")
	t.Setenv("MYSQL_PORT", "3307")
	if err := Init(); err != nil {
		t.Fatal(err)
	}
	if MySQLSetting.Host != "env.example.com" || MySQLSetting.Port != 3307 {
		t.Fatal("environment fallback lost")
	}
	expected := MySQLConf{Host: "stored.example.com", Port: 3310, User: "stored", Password: "stored-secret", DBName: "stored_db"}
	path := filepath.Join(root, ".runtime.json")
	if err := WriteRuntime(path, RuntimeConfig{MySQL: &expected}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("runtime file must be private")
	}
	if err := Init(); err != nil {
		t.Fatal(err)
	}
	if *MySQLSetting != expected || RuntimePath != path || !strings.Contains(MySQLSource, ".runtime.json") {
		t.Fatal("saved configuration did not win over environment")
	}
	if err := os.WriteFile(path, []byte(`{broken`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Init(); err == nil {
		t.Fatal("corrupt runtime configuration silently fell back")
	}
}

func TestMySQLDSNPreservesSpecialPasswordAndIPv6(t *testing.T) {
	c := MySQLConf{Host: "::1", Port: 3307, User: "blog", Password: "p@ss:/?#&%';", DBName: "gin_blog"}
	parsed, err := mysql.ParseDSN(MySQLDSN(c))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Passwd != c.Password || parsed.DBName != c.DBName || parsed.Addr != "[::1]:3307" {
		t.Fatal("DSN altered password or IPv6 address")
	}
}

func TestNginxRejectsDirectiveInjection(t *testing.T) {
	for _, domain := range []string{"example.com;\ninclude /etc/passwd;", "https://example.com", "*.example.com", "example.com other.com", "example..com", "-invalid.com", "x." + strings.Repeat("a", 64)} {
		if _, err := GenerateNginx(NginxConf{Domain: domain, Port: 8081, UploadMB: 20}); err == nil {
			t.Fatalf("accepted unsafe domain %q", domain)
		}
	}
	for _, config := range []NginxConf{{Domain: "blog.example.com", Port: 0, UploadMB: 20}, {Domain: "blog.example.com", Port: 8081, UploadMB: 0}} {
		if _, err := GenerateNginx(config); err == nil {
			t.Fatal("accepted invalid limits")
		}
	}
	content, err := GenerateNginx(NginxConf{Domain: "blog.example.com", Port: 9090, UploadMB: 32})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, "127.0.0.1:9090") || !strings.Contains(content, "client_max_body_size 32M") ||
		strings.Contains(content, "alias ") || strings.Contains(content, "root ") {
		t.Fatal("unsafe or incorrect proxy configuration")
	}
}
