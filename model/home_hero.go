package model

import (
	"fmt"
	"net/url"
	"path"
	"strings"
)

func (s Setting) HomeBackgroundImage() string {
	return strings.TrimSpace(s.HeroBackground)
}

func (s Setting) HasCustomHomeBackground() bool {
	return strings.TrimSpace(s.HeroBackground) != ""
}

func (s Setting) HomeMotionEnabled() bool {
	return s.HeroMotion && !s.HasCustomHomeBackground()
}

func NormalizeHomeAppearance(updates map[string]interface{}) error {
	raw, submitted := updates["hero_background"].(string)
	if !submitted {
		return nil
	}
	raw = strings.TrimSpace(raw)
	if raw != "" {
		u, err := url.Parse(raw)
		valid := err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
		local := err == nil && u.Scheme == "" && u.Host == "" && u.RawQuery == "" && u.Fragment == "" &&
			strings.HasPrefix(raw, "/upload/images/") && path.Clean(raw) == raw && path.Dir(raw) == "/upload/images"
		ext := strings.ToLower(path.Ext(raw))
		local = local && (ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp")
		if len(raw) > 2048 || (!valid && !local) {
			return fmt.Errorf("请输入有效的图片地址，或从图库选择 JPG、PNG、WebP 图片")
		}
		updates["hero_motion"] = false
	}
	updates["hero_background"] = raw
	return nil
}
