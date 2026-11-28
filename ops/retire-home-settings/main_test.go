package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCleanupPreservesAnnouncementAndActiveSettings(t *testing.T) {
	raw := "公告第一行\n公告第二行\n<!-- BLOG_EXT_SETTINGS_START -->\n" +
		`{"logo_url":"/old.png","favicon_url":"/icon.png","show_read_count":false,"busuanzi_enabled":true,"page_size":7,"analytics_code":"<script>stats()</script>","meta_keywords":"Go,SQL","meta_description":"博客简介"}` +
		"\n<!-- BLOG_EXT_SETTINGS_END -->\n公告末尾"
	clean, err := cleanBrandConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(clean, "公告第一行\n公告第二行\n") || !strings.HasSuffix(clean, "\n公告末尾") {
		t.Fatal("announcement changed")
	}
	start := strings.Index(clean, "<!-- BLOG_EXT_SETTINGS_START -->") + len("<!-- BLOG_EXT_SETTINGS_START -->")
	end := strings.Index(clean, "<!-- BLOG_EXT_SETTINGS_END -->")
	var config map[string]interface{}
	if err := json.Unmarshal([]byte(clean[start:end]), &config); err != nil {
		t.Fatal(err)
	}
	if _, present := config["logo_url"]; present {
		t.Fatal("retired Logo config remains")
	}
	if config["favicon_url"] != "/icon.png" || config["show_read_count"] != false ||
		config["busuanzi_enabled"] != true || config["page_size"] != float64(7) ||
		config["analytics_code"] != "<script>stats()</script>" || config["meta_keywords"] != "Go,SQL" ||
		config["meta_description"] != "博客简介" {
		t.Fatalf("active configuration changed: %#v", config)
	}
	if again, err := cleanBrandConfig(clean); err != nil || again != clean {
		t.Fatal("cleanup is not idempotent")
	}
}

func TestCleanupRejectsMalformedSettings(t *testing.T) {
	for _, raw := range []string{
		"<!-- BLOG_EXT_SETTINGS_START -->broken<!-- BLOG_EXT_SETTINGS_END -->",
		"<!-- BLOG_EXT_SETTINGS_START -->{}",
	} {
		if _, err := cleanBrandConfig(raw); err == nil {
			t.Fatal("malformed settings accepted")
		}
	}
}
