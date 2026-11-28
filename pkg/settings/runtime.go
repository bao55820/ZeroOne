package setting

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	mysql "github.com/go-sql-driver/mysql"
)

// RuntimeConfig stays outside the database so a saved connection can be read
// before connecting. A nil MySQL keeps the original YAML/environment settings.
type RuntimeConfig struct {
	MySQL             *MySQLConf         `json:"mysql,omitempty"`
	MySQLVerification *MySQLVerification `json:"mysql_verification,omitempty"`
	Nginx             *NginxConf         `json:"nginx,omitempty"`
}

type MySQLVerification struct {
	Fingerprint string    `json:"fingerprint"`
	VerifiedAt  time.Time `json:"verified_at"`
}

type NginxConf struct {
	Domain   string `json:"domain"`
	Port     int    `json:"port"`
	UploadMB int    `json:"upload_mb"`
}

const NginxConfigFilename = "zeroone.conf"

func ReadRuntime(path string) (RuntimeConfig, error) {
	var config RuntimeConfig
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return config, errors.New("无法读取 .runtime.json，请检查文件权限")
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return config, errors.New(".runtime.json 格式无效，请恢复配置后重新启动")
	}
	return config, nil
}

// WriteRuntime replaces a complete file atomically; failures leave the old file
// intact. The directory is the application's existing deployment directory.
func WriteRuntime(path string, config RuntimeConfig) error {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".runtime-*.tmp")
	if err != nil {
		return errors.New("无法写入运行环境配置，请检查部署目录的写入权限")
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(append(data, '\n'))
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return errors.New("运行环境配置保存失败，原配置未变更")
	}
	return nil
}

var hostPattern = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9.-]{0,251}[a-zA-Z0-9])?$`)

func ValidateMySQL(c MySQLConf) error {
	if net.ParseIP(c.Host) == nil && !hostPattern.MatchString(c.Host) {
		return errors.New("MySQL 主机应为 IP 或主机名，不包含协议和端口")
	}
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("MySQL 端口必须为 1–65535")
	}
	if strings.TrimSpace(c.User) == "" || len(c.User) > 128 || len(c.Password) > 4096 {
		return errors.New("请填写有效的数据库用户名和密码")
	}
	if strings.TrimSpace(c.DBName) == "" || len(c.DBName) > 64 || strings.ContainsAny(c.DBName, "\x00\r\n/\\") {
		return errors.New("请填写有效的数据库名（最多 64 字节）")
	}
	return nil
}

func MySQLDSN(c MySQLConf) string {
	conf := mysql.NewConfig()
	conf.User, conf.Passwd, conf.DBName = c.User, c.Password, c.DBName
	conf.Net, conf.Addr = "tcp", net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	conf.ParseTime, conf.Loc = true, time.Local
	conf.Timeout = 5 * time.Second
	conf.Params = map[string]string{"charset": "utf8mb4"}
	return conf.FormatDSN()
}

func GenerateNginx(c NginxConf) (string, error) {
	c.Domain = strings.ToLower(strings.TrimSpace(c.Domain))
	// Exactly one DNS name or IPv4 literal, never Nginx directives or wildcards.
	if !hostPattern.MatchString(c.Domain) || strings.Contains(c.Domain, "..") {
		return "", errors.New("请填写单个域名或 IPv4 地址，不包含协议、路径和端口")
	}
	for _, label := range strings.Split(c.Domain, ".") {
		if len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", errors.New("域名格式无效")
		}
	}
	if c.Port < 1 || c.Port > 65535 {
		return "", errors.New("应用端口必须为 1–65535")
	}
	if c.UploadMB < 1 || c.UploadMB > 1024 {
		return "", errors.New("请求体上限必须为 1–1024 MB")
	}
	// All files remain behind the application's own routes; no deployment-root
	// alias that could serve database credentials, keys or backup archives.
	return fmt.Sprintf(`# HTTP 站点配置；HTTPS 请由部署人员另行配置证书及 443 server。
# 建议安装路径：/etc/nginx/conf.d/`+NginxConfigFilename+`
# 部署前确认应用端口，执行 nginx -t，通过后重新加载 Nginx。
server {
    listen 80;
    server_name %s;
    client_max_body_size %dM;

    location / {
        proxy_pass http://127.0.0.1:%d;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_connect_timeout 5s;
        proxy_read_timeout 60s;
    }
}
`, c.Domain, c.UploadMB, c.Port), nil
}
