package model_test

import (
	"testing"
	"zeroone/model"
)

func TestProfileContactsPreserveLegacyNamesAndInferIcons(t *testing.T) {
	setting := model.Setting{
		Email: "hello@example.com", GithubUrl: "https://github.com/example",
		BilibiliUrl: `[{"Name":"我的代码","URL":"https://github.com/example"},
			{"name":"收藏工具","url":"https://tools.example.com"},
			{"type":"wechat","qr_code":"/upload/images/card.png"},
			{"type":"bilibili","url":"https://space.bilibili.com/123","hidden":true},
			{"url":"javascript:alert(1)"}]`,
	}
	contacts := model.ProfileContacts(setting)
	if len(contacts) != 4 {
		t.Fatalf("unexpected visible contacts: %+v", contacts)
	}
	for i, expected := range []string{"email", "github", "custom", "wechat"} {
		if contacts[i].Type != expected {
			t.Fatalf("contact %d: %+v", i, contacts[i])
		}
	}
	if contacts[1].Name != "我的代码" || contacts[2].Name != "收藏工具" {
		t.Fatal("custom names were replaced")
	}
	legacy := model.ProfileContacts(model.Setting{BilibiliUrl: "https://space.bilibili.com/123"})
	if len(legacy) != 1 || legacy[0].Type != "bilibili" {
		t.Fatalf("single legacy URL lost: %+v", legacy)
	}
}

func TestContactValidationRejectsBadDestinationsAndAllowsHiddenDrafts(t *testing.T) {
	for _, raw := range []string{
		`[{"url":"javascript:alert(1)"}]`,
		`[{"type":"email","url":"bad email"}]`,
		`[{"type":"wechat","qr_code":"javascript:/upload/images/card.png"}]`,
		`[{"type":"wechat","qr_code":"/upload/images/../card.png"}]`,
		`[{"type":"wechat","qr_code":"/upload/images/card.svg"}]`,
		`[{"type":"wechat"}]`, `[{"type":"unknown","url":"https://example.com"}]`,
		`[{"type":"custom","name":"收藏"}]`,
		`[{"type":"qq","name":"QQ","url":"javascript:alert(1)"}]`,
	} {
		if _, err := model.ValidateSocialLinks(raw); err == nil {
			t.Fatalf("accepted invalid contact: %s", raw)
		}
	}
	for _, raw := range []string{
		`[]`, `null`,
		`[{"type":"wechat","qr_code":"/upload/images/card.png"}]`,
		`[{"type":"email","url":"MAILTO:hello@example.com"}]`,
		`[{"type":"wechat","hidden":true}]`,
	} {
		if _, err := model.ValidateSocialLinks(raw); err != nil {
			t.Fatalf("rejected valid contact: %s: %v", raw, err)
		}
	}
}

func TestPlatformContactsCanKeepNamesWithoutLinks(t *testing.T) {
	saved, err := model.ValidateSocialLinks(`[{"type":"qq","name":"账号甲"},{"type":"qq","name":"账号乙"},{"type":"qq","name":"账号甲"},{"type":"qq","name":"隐藏","hidden":true},{"type":"github","name":"原有地址","url":"https://github.com/example"}]`)
	if err != nil {
		t.Fatal(err)
	}
	contacts := model.ProfileContacts(model.Setting{BilibiliUrl: saved})
	if len(contacts) != 3 || contacts[0].Name != "账号甲" || contacts[0].URL != "" ||
		contacts[1].Name != "账号乙" || contacts[2].URL != "https://github.com/example" {
		t.Fatalf("unexpected contacts: %+v", contacts)
	}
}
