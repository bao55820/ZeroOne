package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAboutAppearanceDefaultsAndValidation(t *testing.T) {
	if (Setting{}).AboutHeading() != "关于我" || (Setting{AboutHeroStyle: "unknown"}).AboutHeroPreset() != "mist" {
		t.Fatal("legacy settings must have usable defaults")
	}
	for _, style := range []string{"mist", "forest", "ocean"} {
		updates := map[string]interface{}{"about_title": "  关于这位作者  ", "about_hero_style": style}
		if err := NormalizeAboutAppearance(updates); err != nil || updates["about_title"] != "关于这位作者" {
			t.Fatalf("valid appearance rejected: %v", err)
		}
		if got := (Setting{AboutHeroStyle: style}).AboutHeroPreset(); got != style {
			t.Fatalf("expected background style %q, got %q", style, got)
		}
	}
	for _, updates := range []map[string]interface{}{
		{"about_title": strings.Repeat("字", 61)}, {"about_hero_style": "../unknown"},
	} {
		if NormalizeAboutAppearance(updates) == nil {
			t.Fatal("invalid appearance accepted")
		}
	}
}

func TestExpandedContactPlatformsRoundTrip(t *testing.T) {
	var links []SocialLink
	for _, platform := range []string{"douyin", "weibo", "zhihu", "juejin", "csdn", "qq", "telegram", "x"} {
		links = append(links, SocialLink{Type: platform, URL: "https://example.com/" + platform})
	}
	raw, _ := json.Marshal(links)
	saved, err := ValidateSocialLinks(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	visible := ProfileContacts(Setting{BilibiliUrl: saved})
	if len(visible) != len(links) {
		t.Fatal("platforms disappeared after saving")
	}
	for i, contact := range visible {
		if contact.Type != links[i].Type || contact.Name != contactNames[links[i].Type] {
			t.Fatalf("platform identity lost: %#v", contact)
		}
	}
	legacy, _ := ParseSocialLinks(`[{"name":"我的收藏","url":"https://zhihu.com"}]`)
	if legacy[0].Type != "custom" {
		t.Fatal("legacy bookmarks must stay in bookmarks")
	}
}
