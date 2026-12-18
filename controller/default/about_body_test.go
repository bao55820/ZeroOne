package _default

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
	"zeroone/db"
	"zeroone/model"

	"github.com/gin-gonic/gin"
)

func TestAboutBodyPersistenceRenderingAndIndependence(t *testing.T) {
	homeTestDB(t)
	if err := db.DB.Exec("UPDATE articles SET read_count = CASE WHEN id = 1 THEN 14000 WHEN id = 2 THEN 400 ELSE 0 END").Error; err != nil {
		t.Fatal(err)
	}
	// Shadow settings on the test's dedicated connection, never editing real data.
	if err := db.DB.Exec("CREATE TEMPORARY TABLE settings (id bigint unsigned PRIMARY KEY, created_at datetime, profile_updated_at datetime, site_title text, profile_name text, profile_intro text, about_body longtext, about_goal_title text, about_goal_target bigint unsigned, about_content text, avatar text, motto text, email text, bilibili_url text)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.DB.Exec("INSERT INTO settings (id, site_title, profile_intro, about_content) VALUES (1, '测试博客', '简短名片介绍', '站点公告')").Error; err != nil {
		t.Fatal(err)
	}
	markdown := "## 技术方向\n\n**独立正文**\n\n- Go\n- MySQL\n\n[我的项目](https://example.com)\n\n| 方向 | 记录 |\n| --- | --- |\n| Go | 笔记 |\n\n<script>alert(1)</script>\n\n[危险](javascript:alert(1))"
	if err := model.UpdateSetting(1, map[string]interface{}{"about_body": markdown}); err != nil {
		t.Fatal(err)
	}
	saved, err := model.GetSetting()
	if err != nil || saved.AboutBody != markdown || saved.ProfileIntro != "简短名片介绍" || saved.AboutContent != "站点公告" {
		t.Fatalf("independent body persistence failed: %v", err)
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/about", (&HomeController{}).About)
	render := func() string {
		t.Helper()
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/about", nil))
		if rec.Code != 200 {
			t.Fatalf("about status=%d", rec.Code)
		}
		return rec.Body.String()
	}
	body := render()
	if !strings.Contains(body, "<span>全站阅读量</span><span><strong>14400</strong> 次</span>") || strings.Contains(body, "累计访问") {
		t.Fatal("about page must show the shared article read total rather than site visits")
	}
	for _, want := range []string{`class="about-body"`, "<h2", "<strong>独立正文</strong>", "<li>Go</li>", "<table>", `href="https://example.com"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing rendered Markdown %q", want)
		}
	}
	if strings.Contains(body, "<script>alert") || strings.Contains(body, `href="javascript:`) || strings.Contains(body, `class="about-intro"`) {
		t.Fatal("unsafe content or duplicated fallback intro")
	}
	for _, want := range []string{`class="journal-sidebar"`, `class="author-panel"`, `class="latest-panel"`, `class="home-notice"`, `class="about-hero"`, `id="about-reading-progress"`, `id="about-toc-links"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing about page feature %q", want)
		}
	}
	if strings.Index(body, `class="about-toc"`) > strings.Index(body, `class="author-panel"`) {
		t.Fatal("directory should appear above the author card")
	}
	if strings.Contains(body, "about-goal") || strings.Contains(body, "记录目标") {
		t.Fatal("publishing goal still appears")
	}
	data := presentationData("技术", false)
	data["setting"], data["profileName"] = saved, "测试博主"
	var sidebar bytes.Buffer
	if err := publicTemplates(t).ExecuteTemplate(&sidebar, "default/home_sidebar.html", data); err != nil {
		t.Fatal(err)
	}
	if text := sidebar.String(); !strings.Contains(text, "简短名片介绍") || strings.Contains(text, "独立正文") {
		t.Fatal("about body leaked into sidebar")
	}
	for _, empty := range []string{"", " \n\t"} {
		if err := model.UpdateSetting(1, map[string]interface{}{"about_body": empty}); err != nil {
			t.Fatal(err)
		}
		body = render()
		if strings.Contains(body, `class="about-body"`) || strings.Contains(body, `class="about-toc"`) || !strings.Contains(body, "简短名片介绍") {
			t.Fatal("cleared body did not restore the existing intro")
		}
	}
}
