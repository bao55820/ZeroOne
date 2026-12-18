package util

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const AppKeysFile = ".app_keys"

type appKeys struct {
	JWT  string `json:"jwt"`
	Mail string `json:"mail"`
}

var mailSecret []byte

// InitJWTSecret loads persistent application keys. Legacy values are imported
// only when the key file does not exist, never used to rotate an existing key.
func InitJWTSecret(root string) error {
	return InitAppKeys(root, nil)
}

// InitAppKeys checks canGenerate only when no persisted or legacy key is
// available. Existing credentials must never silently receive a random key.
func InitAppKeys(root string, canGenerate func() error) error {
	keys, err := loadAppKeys(root, canGenerate)
	if err != nil {
		return err
	}
	jwtSecret, mailSecret = []byte(keys.JWT), []byte(keys.Mail)
	return nil
}

func JWTKey() []byte  { return append([]byte(nil), jwtSecret...) }
func MailKey() []byte { return append([]byte(nil), mailSecret...) }

func readAppKeys(path string) (appKeys, error) {
	var keys appKeys
	data, err := os.ReadFile(path)
	if err != nil {
		return keys, err
	}
	if err = json.Unmarshal(data, &keys); err != nil || strings.TrimSpace(keys.JWT) == "" || strings.TrimSpace(keys.Mail) == "" {
		return keys, errors.New("应用密钥文件损坏或为空，请恢复备份；不会自动覆盖已有密钥")
	}
	if err = os.Chmod(path, 0600); err != nil {
		return keys, fmt.Errorf("设置应用密钥文件权限: %w", err)
	}
	return keys, nil
}

func loadAppKeys(root string, canGenerate func() error) (appKeys, error) {
	path := filepath.Join(root, AppKeysFile)
	keys, err := readAppKeys(path)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return keys, err
	}
	legacy, err := legacyKeyConfig(root)
	if err != nil {
		return keys, err
	}
	keys.Mail = strings.TrimSpace(os.Getenv("MAIL_CONFIG_KEY"))
	if keys.Mail == "" {
		keys.Mail = legacy["MAIL_CONFIG_KEY"]
	}
	keys.JWT = strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if keys.JWT == "" {
		keys.JWT = legacy["JWT_SECRET"]
	}
	if keys.JWT == "" {
		data, readErr := os.ReadFile(filepath.Join(root, ".jwt_secret"))
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return keys, readErr
		}
		keys.JWT = strings.TrimSpace(string(data))
	}
	if keys.JWT == "" {
		if keys.Mail == "" && canGenerate != nil {
			if err := canGenerate(); err != nil {
				return keys, err
			}
		}
		secret := make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return keys, err
		}
		keys.JWT = base64.StdEncoding.EncodeToString(secret)
	}
	if keys.Mail == "" {
		keys.Mail = keys.JWT
	}
	data, err := json.Marshal(keys)
	if err != nil {
		return keys, err
	}
	// Publish a fully written file without replacing keys created by another
	// process. Readers never observe a partially written key file.
	tmp, err := os.CreateTemp(root, ".app_keys.*")
	if err != nil {
		return keys, fmt.Errorf("创建应用密钥文件，请检查部署目录写权限: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return keys, err
	}
	if closeErr != nil {
		return keys, closeErr
	}
	if err = os.Link(tmp.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
		return keys, err
	}
	return readAppKeys(path)
}

// Read only the two legacy assignments; never execute a configuration file.
func legacyKeyConfig(root string) (map[string]string, error) {
	values := make(map[string]string)
	data, err := os.ReadFile(filepath.Join(root, ".service.env"))
	if errors.Is(err, os.ErrNotExist) {
		return values, nil
	}
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || (name != "JWT_SECRET" && name != "MAIL_CONFIG_KEY") {
			continue
		}
		decoded, err := decodeLegacyWord(value)
		if err != nil {
			return nil, fmt.Errorf("旧密钥配置 %s 无法解析，请保留原配置并修正格式: %w", name, err)
		}
		values[name] = strings.TrimSpace(decoded)
	}
	return values, nil
}

// Supports Bash printf %q, single quoted strings and literal double quotes.
// Unescaped shell expansions are rejected rather than evaluated.
func decodeLegacyWord(value string) (string, error) {
	if strings.HasPrefix(value, "$'") && strings.HasSuffix(value, "'") {
		body := value[2 : len(value)-1]
		body = strings.ReplaceAll(body, `\'`, `'`)
		body = strings.ReplaceAll(body, `"`, `\"`)
		return strconv.Unquote(`"` + body + `"`)
	}
	if strings.HasPrefix(value, "'") && strings.HasSuffix(value, "'") {
		body := value[1 : len(value)-1]
		if strings.Contains(body, "'") {
			return "", errors.New("不支持的引号格式")
		}
		return body, nil
	}
	quoted := strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)
	if quoted {
		value = value[1 : len(value)-1]
	}
	var out strings.Builder
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == '\\' {
			i++
			if i == len(value) {
				return "", errors.New("不完整的转义")
			}
			if quoted && !strings.ContainsRune("$`\"\\", rune(value[i])) {
				out.WriteByte('\\')
			}
			out.WriteByte(value[i])
		} else {
			if strings.ContainsRune("$`\"'", rune(c)) || (!quoted && (c == ' ' || c == '\t')) {
				return "", errors.New("不支持的表达式")
			}
			out.WriteByte(c)
		}
	}
	return out.String(), nil
}
