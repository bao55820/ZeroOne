package model

import (
	"fmt"
	"strings"
)

var aboutHeroStyles = map[string]struct{}{"mist": {}, "forest": {}, "ocean": {}}

func (s Setting) AboutHeading() string {
	if title := strings.TrimSpace(s.AboutTitle); title != "" {
		return title
	}
	return "关于我"
}

func (s Setting) AboutHeroPreset() string {
	if _, ok := aboutHeroStyles[s.AboutHeroStyle]; ok {
		return s.AboutHeroStyle
	}
	return "mist"
}

func NormalizeAboutAppearance(updates map[string]interface{}) error {
	if title, ok := updates["about_title"].(string); ok {
		title = strings.TrimSpace(title)
		if len([]rune(title)) > 60 {
			return fmt.Errorf("关于页标题最多 60 个字")
		}
		updates["about_title"] = title
	}
	if style, ok := updates["about_hero_style"].(string); ok {
		if _, valid := aboutHeroStyles[style]; style != "" && !valid {
			return fmt.Errorf("请选择有效的关于页背景")
		}
	}
	return nil
}
