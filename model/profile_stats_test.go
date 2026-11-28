package model_test

import (
	"testing"
	"time"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/testutil"
	"zeroone/service"
)

func TestProfileUpdateDateIgnoresViewsAndUnchangedSettings(t *testing.T) {
	database := testutil.AdminDB(t)
	previous := db.DB
	db.DB = database
	t.Cleanup(func() { db.DB = previous })
	for _, sql := range []string{
		`CREATE TEMPORARY TABLE settings (id bigint unsigned PRIMARY KEY, created_at datetime(6), profile_updated_at datetime(6), about_body text, theme text, about_title text, about_hero_style text)`,
		`INSERT INTO settings (id, created_at, about_body, theme) VALUES (1, '2026-01-01', '原正文', 'paper')`,
		`CREATE TEMPORARY TABLE articles (id bigint unsigned PRIMARY KEY, created_at datetime(6), updated_at datetime(6), deleted_at datetime(6), status int, read_count int, view_count int)`,
		`INSERT INTO articles VALUES (1, '2026-02-01', '2026-02-02', NULL, 1, 0, 0), (2, '2026-12-01', '2026-12-01', NULL, 0, 0, 0)`,
	} {
		if err := database.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	setting, _ := model.GetSetting()
	if got := model.LatestContentUpdate(setting).Format("2006-01-02"); got != "2026-02-02" {
		t.Fatalf("draft or wrong date shown: %s", got)
	}
	service.NewArticleService(database).IncrementView(1)
	if got := model.LatestContentUpdate(setting).Format("2006-01-02"); got != "2026-02-02" {
		t.Fatalf("view changed content date: %s", got)
	}
	if err := model.UpdateSetting(1, map[string]interface{}{"about_body": "新正文"}); err != nil {
		t.Fatal(err)
	}
	saved, _ := model.GetSetting()
	if saved.ProfileUpdatedAt == nil || time.Since(*saved.ProfileUpdatedAt) > time.Minute {
		t.Fatal("content update was not recorded")
	}
	for _, updates := range []map[string]interface{}{
		{"theme": "dark"}, {"about_body": "新正文"},
	} {
		if err := model.UpdateSetting(1, updates); err != nil {
			t.Fatal(err)
		}
		unchanged, _ := model.GetSetting()
		if !unchanged.ProfileUpdatedAt.Equal(*saved.ProfileUpdatedAt) {
			t.Fatal("theme or unchanged save changed update date")
		}
	}
	if err := model.UpdateSetting(1, map[string]interface{}{"about_title": "认识一下", "about_hero_style": "forest"}); err != nil {
		t.Fatal(err)
	}
	appearance, _ := model.GetSetting()
	if appearance.AboutTitle != "认识一下" || appearance.AboutHeroStyle != "forest" || appearance.ProfileUpdatedAt == nil {
		t.Fatal("about appearance was not persisted")
	}
	if err := model.UpdateSetting(1, map[string]interface{}{"about_title": "", "about_hero_style": ""}); err != nil {
		t.Fatal(err)
	}
	cleared, _ := model.GetSetting()
	if cleared.AboutHeading() != "关于我" || cleared.AboutHeroPreset() != "mist" {
		t.Fatal("clearing appearance must restore defaults")
	}
}
