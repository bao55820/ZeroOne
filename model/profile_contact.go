package model

import (
	"encoding/json"
	"fmt"
	"net/mail"
	"net/url"
	"path"
	"strings"
)

// SocialLink keeps the existing name/url JSON compatible with typed contacts.
type SocialLink struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Type   string `json:"type,omitempty"`
	QRCode string `json:"qr_code,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
}

var contactNames = map[string]string{
	"email": "邮箱", "wechat": "微信", "xiaohongshu": "小红书",
	"bilibili": "B站", "github": "GitHub", "custom": "链接",
	"douyin": "抖音", "weibo": "微博", "zhihu": "知乎", "juejin": "掘金",
	"csdn": "CSDN", "qq": "QQ", "telegram": "Telegram", "x": "X",
}

func ParseSocialLinks(raw string) ([]SocialLink, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []SocialLink{}, nil
	}
	var links []SocialLink
	if err := json.Unmarshal([]byte(raw), &links); err != nil {
		// The original field stored one Bilibili URL before it stored JSON.
		if !validContactURL(raw) {
			return nil, fmt.Errorf("联系方式格式异常，请检查后保存")
		}
		links = []SocialLink{{Type: "bilibili", Name: "B站", URL: raw}}
	}
	if links == nil {
		links = []SocialLink{}
	}
	for i := range links {
		links[i] = normalizeContact(links[i])
	}
	return links, nil
}

func normalizeContact(link SocialLink) SocialLink {
	link.Name = strings.TrimSpace(link.Name)
	link.URL = strings.TrimSpace(link.URL)
	link.QRCode = strings.TrimSpace(link.QRCode)
	link.Type = strings.ToLower(strings.TrimSpace(link.Type))
	if link.Type == "" {
		u, _ := url.Parse(link.URL)
		host := ""
		if u != nil {
			host = strings.ToLower(u.Hostname())
		}
		switch {
		case strings.HasPrefix(strings.ToLower(link.URL), "mailto:"):
			link.Type = "email"
		case host == "github.com" || strings.HasSuffix(host, ".github.com"):
			link.Type = "github"
		case host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com") || host == "b23.tv":
			link.Type = "bilibili"
		case host == "xiaohongshu.com" || strings.HasSuffix(host, ".xiaohongshu.com") || host == "xhslink.com":
			link.Type = "xiaohongshu"
		default:
			link.Type = "custom"
		}
	}
	if link.Name == "" {
		link.Name = contactNames[link.Type]
	}
	if link.Type == "email" && strings.HasPrefix(strings.ToLower(link.URL), "mailto:") {
		link.URL = link.URL[7:]
	}
	return link
}

func validContactURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") &&
		u.Hostname() != "" && u.User == nil
}

func validQRCode(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if !validContactURL(raw) &&
		(u.Scheme != "" || u.Host != "" || !strings.HasPrefix(u.Path, "/upload/images/") || path.Clean(u.Path) != u.Path) {
		return false
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

func validContactEmail(raw string) bool {
	address, err := mail.ParseAddress(raw)
	return err == nil && address.Address == raw && !strings.ContainsAny(raw, "\r\n")
}

func contactValid(link SocialLink) bool {
	if _, ok := contactNames[link.Type]; !ok {
		return false
	}
	switch link.Type {
	case "email":
		return validContactEmail(link.URL)
	case "wechat":
		return validQRCode(link.QRCode)
	case "custom":
		return validContactURL(link.URL)
	default:
		return link.URL == "" || validContactURL(link.URL)
	}
}

// ValidateSocialLinks validates visible destinations while allowing hidden drafts.
func ValidateSocialLinks(raw string) (string, error) {
	links, err := ParseSocialLinks(raw)
	if err != nil {
		return "", err
	}
	if len(links) > 32 {
		return "", fmt.Errorf("最多添加 32 个联系方式")
	}
	for i, link := range links {
		if _, ok := contactNames[link.Type]; !ok {
			return "", fmt.Errorf("第 %d 项的平台类型无效", i+1)
		}
		if len([]rune(link.Name)) > 80 || len(link.URL) > 2048 || len(link.QRCode) > 2048 {
			return "", fmt.Errorf("第 %d 项的名称或链接过长", i+1)
		}
		if link.Hidden {
			continue
		}
		if !contactValid(link) {
			if link.Type == "wechat" {
				return "", fmt.Errorf("请为第 %d 项上传微信二维码图片", i+1)
			}
			return "", fmt.Errorf("第 %d 项需要有效的%s", i+1, map[bool]string{true: "邮箱地址", false: "HTTP / HTTPS 链接"}[link.Type == "email"])
		}
	}
	encoded, err := json.Marshal(links)
	return string(encoded), err
}

func ProfileContacts(setting Setting) []SocialLink {
	links, _ := ParseSocialLinks(setting.BilibiliUrl)
	contacts := make([]SocialLink, 0, len(links)+2)
	if email := strings.TrimSpace(setting.Email); validContactEmail(email) {
		contacts = append(contacts, SocialLink{Type: "email", Name: "邮箱", URL: email})
	}
	contacts = append(contacts, links...)
	if setting.GithubUrl != "" {
		contacts = append(contacts, SocialLink{Type: "github", Name: "GitHub", URL: setting.GithubUrl})
	}
	visible := make([]SocialLink, 0, len(contacts))
	seen := map[string]bool{}
	for _, link := range contacts {
		link = normalizeContact(link)
		if link.Hidden || !contactValid(link) {
			continue
		}
		destination := link.URL
		if link.Type == "wechat" {
			destination = link.QRCode
		} else if destination == "" {
			destination = link.Name
		}
		key := link.Type + ":" + destination
		if !seen[key] {
			visible = append(visible, link)
			seen[key] = true
		}
	}
	return visible
}
