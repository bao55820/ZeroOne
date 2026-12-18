package _default

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"zeroone/db"
	"zeroone/model"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/html"
)

func TestHomeWelcomeShowsEnabledCategoriesEvenWithOnlyDrafts(t *testing.T) {
	homeTestDB(t)
	for _, sql := range []string{
		"INSERT INTO nav_categories (id, name, show_in_nav) VALUES (2, '408笔记', true), (3, '关闭展示', false)",
		"INSERT INTO categories (id, name, nav_id, hidden) VALUES (5, '仅草稿', 2, false), (6, '隐藏分类下的专栏', 3, false), (7, '关闭展示的专栏', 2, true)",
		"INSERT INTO articles (id, title, cid, status) VALUES (49, '草稿', 5, 0), (50, '已删除专栏文章', 3, 1), (51, '隐藏分类文章', 6, 1), (52, '隐藏专栏文章', 7, 1)",
	} {
		if err := db.DB.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/", (&HomeController{}).Homepage)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 {
		t.Fatalf("homepage failed: %d %s", rec.Code, rec.Body.String())
	}
	doc, err := html.Parse(strings.NewReader(rec.Body.String()))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	scrollLinks := 0
	visitElements(doc, func(n *html.Node) {
		if n.Data != "a" {
			return
		}
		for _, attr := range n.Attr {
			if attr.Key == "href" && attr.Val == "#reading" {
				scrollLinks++
			}
		}
		if n.Parent == nil || n.Parent.Data != "nav" {
			return
		}
		for _, attr := range n.Parent.Attr {
			if attr.Key == "class" && attr.Val == "welcome-groups" {
				for _, linkAttr := range n.Attr {
					if linkAttr.Key == "href" {
						got = append(got, linkAttr.Val)
					}
				}
			}
		}
	})
	want := []string{"/nav/" + url.PathEscape("技术"), "/nav/" + url.PathEscape("408笔记")}
	if !reflect.DeepEqual(got, want) || scrollLinks != 1 || strings.Contains(rec.Body.String(), `class="welcome-all-topics"`) || strings.Contains(rec.Body.String(), `class="welcome-group-columns"`) || strings.Contains(rec.Body.String(), `welcome-motion-toggle`) {
		t.Fatalf("incorrect welcome navigation: %v, scroll links %d", got, scrollLinks)
	}
	if !strings.Contains(rec.Body.String(), "<strong>技术</strong>\n                <small>46 篇文章</small>") ||
		!strings.Contains(rec.Body.String(), "<strong>408笔记</strong>\n                <small>0 篇文章</small>") ||
		!strings.Contains(rec.Body.String(), "向下滑动进入首页") {
		t.Fatal("homepage is missing category counts or the scroll hint")
	}
}

func TestHomeHeroGroupsKeepsAllEnabledCategoriesAndUngroupedFallback(t *testing.T) {
	navs := []model.NavCategory{{Name: "技术"}, {Name: "考研"}, {Name: "生活"}, {Name: "随笔"}}
	columns := []model.Category{{ArticleCount: 1}, {NavID: 99, ArticleCount: 2}, {NavID: 5, ArticleCount: 8}}
	groups := homeHeroGroups(navs, columns, map[uint]string{5: "已隐藏分类"})
	if len(groups) != 5 || groups[3].Name != "随笔" || groups[4] != (homeHeroGroup{Name: "其他", URL: "/topics#categories", ArticleCount: 3}) {
		t.Fatalf("invalid category cards or ungrouped fallback: %+v", groups)
	}
}

func TestHomeCardsRenderWithoutPaginationMetadata(t *testing.T) {
	data := presentationData("技术", false)
	delete(data, "totalPages")
	data["homeColumns"], data["homeTags"] = []model.Category{}, []model.Tag{}
	data["announcementHTML"] = renderAnnouncement("**更新**\n\n1. 发布新版本\n2. [查看说明](https://example.com)\n\n<!-- BLOG_EXT_SETTINGS_START -->\n{\"page_size\":10}\n<!-- BLOG_EXT_SETTINGS_END -->")
	doc := renderPublicPage(t, publicTemplates(t), "default/home.html", data)
	sections := 0
	visitElements(doc, func(n *html.Node) {
		if n.Data == "img" {
			for _, a := range n.Attr {
				if a.Key == "class" && a.Val == "welcome-landscape" {
					t.Fatal("default welcome background must not request an image")
				}
			}
		}
		if n.Data != "section" {
			return
		}
		for _, a := range n.Attr {
			if a.Key == "class" && (a.Val == "author-panel" || a.Val == "latest-panel" || a.Val == "home-notice") {
				sections++
			}
		}
	})
	if sections != 3 {
		t.Fatalf("only %d sidebar cards rendered", sections)
	}
	for _, selector := range []string{"strong", "ol", "a"} {
		found := false
		visitElements(doc, func(n *html.Node) {
			if n.Data != selector {
				return
			}
			for p := n.Parent; p != nil; p = p.Parent {
				for _, a := range p.Attr {
					if a.Key == "class" && a.Val == "announcement-content" {
						found = true
					}
				}
			}
		})
		if !found {
			t.Errorf("announcement missing %s", selector)
		}
	}
}

func TestAnnouncementPreservesPlainTextAndHidesSettings(t *testing.T) {
	settings := "<!-- BLOG_EXT_SETTINGS_START -->\n{\"page_size\":10}\n<!-- BLOG_EXT_SETTINGS_END -->"
	if got := renderAnnouncement(settings); got != "" {
		t.Fatalf("settings-only announcement must be hidden, got %q", got)
	}
	got := string(renderAnnouncement("第一行\n第二行\n\n" + settings))
	if !strings.Contains(got, "第一行<br") || !strings.Contains(got, "第二行") || strings.Contains(got, "page_size") {
		t.Fatalf("legacy announcement rendering was not preserved: %q", got)
	}
}

func TestCustomHomeBackgroundRendersStaticDespiteLegacyMotion(t *testing.T) {
	data := presentationData("技术", false)
	data["setting"] = model.Setting{HeroBackground: "/upload/images/photo.png", HeroMotion: true}
	data["heroBackground"] = "/upload/images/photo.png"
	data["homeColumns"], data["homeTags"] = []model.Category{}, []model.Tag{}
	doc := renderPublicPage(t, publicTemplates(t), "default/home.html", data)
	found, image := false, false
	visitElements(doc, func(n *html.Node) {
		if n.Data == "img" {
			for _, a := range n.Attr {
				if a.Key == "src" && a.Val == "/upload/images/photo.png" {
					image = true
				}
			}
		}
		if n.Data != "section" {
			return
		}
		for _, a := range n.Attr {
			if a.Key == "class" && strings.Contains(a.Val, "welcome-custom") {
				found = true
				if strings.Contains(a.Val, "welcome-motion") {
					t.Fatal("custom background renders with motion")
				}
			}
		}
	})
	if !found || !image {
		t.Fatal("custom background marker or uploaded image missing")
	}
}

func TestHomeDirectorySharesSidebarAndPublishedTagCounts(t *testing.T) {
	homeTestDB(t)
	// Duplicate associations must not increase the visible article count.
	if err := db.DB.Exec("INSERT INTO article_tags VALUES (1,1)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.DB.Exec("UPDATE categories SET nav_id = 0 WHERE id = 2").Error; err != nil {
		t.Fatal(err)
	}
	counts, err := publishedHomeTagCounts(db.DB)
	if err != nil || !reflect.DeepEqual(counts, map[uint]int64{1: 2, 2: 1}) {
		t.Fatalf("incorrect published tag counts: %v, %v", counts, err)
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/topics", (&HomeController{}).HomeDirectory)
	r.GET("/tags", (&HomeController{}).HomeDirectory)
	r.GET("/column/:name", (&HomeController{}).Column)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/tags", nil))
	if rec.Code != 302 || rec.Header().Get("Location") != "/topics#tags" {
		t.Fatalf("unexpected tag index destination: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	for _, route := range []string{"/topics", "/tags?id=1"} {
		rec = serveReadingRequest(t, r, route)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", route, rec.Code, rec.Body.String())
		}
		doc, err := html.Parse(strings.NewReader(rec.Body.String()))
		if err != nil {
			t.Fatal(err)
		}
		articleTotal := ""
		sidebars := 0
		visitElements(doc, func(n *html.Node) {
			attrs := map[string]string{}
			for _, attr := range n.Attr {
				attrs[attr.Key] = attr.Val
			}
			if n.Data == "aside" && attrs["class"] == "journal-sidebar" {
				sidebars++
			}
			if n.Data == "a" && attrs["href"] == "/archive" && n.Parent != nil {
				for _, attr := range n.Parent.Attr {
					if attr.Key == "class" && attr.Val == "author-stats" && n.FirstChild != nil && n.FirstChild.FirstChild != nil {
						articleTotal = n.FirstChild.FirstChild.Data
					}
				}
			}
		})
		if sidebars != 1 || articleTotal != "46" {
			t.Fatalf("%s: sidebars=%d, site article total=%q", route, sidebars, articleTotal)
		}
		if route == "/topics" && (!strings.Contains(rec.Body.String(), `id="categories"`) || !strings.Contains(rec.Body.String(), `id="tags"`) || !strings.Contains(rec.Body.String(), `class="tag-scope"`)) {
			t.Fatal("combined directory or duplicate tag scopes missing")
		}
		if route == "/topics" && !strings.Contains(rec.Body.String(), "其他专栏") {
			t.Fatal("published unassigned column is missing")
		}
	}
}

func TestHomePageNumberAndLinks(t *testing.T) {
	for _, tc := range []struct {
		total       int
		raw         string
		page, pages int
	}{
		{0, "1", 1, 1}, {10, "2", 1, 1}, {11, "2", 2, 2},
		{20, "2", 2, 2}, {21, "3", 3, 3}, {46, "999", 5, 5},
		{46, "-1", 1, 5}, {46, "invalid", 1, 5},
		{46, "999999999999999999999999", 1, 5},
	} {
		page, pages := homePageNumber(tc.raw, tc.total)
		if page != tc.page || pages != tc.pages {
			t.Fatalf("%+v: page=%d pages=%d", tc, page, pages)
		}
	}
	if got := homePageLinks(5, 20); !reflect.DeepEqual(got, []int{1, 0, 3, 4, 5, 6, 7, 0, 20}) {
		t.Fatalf("unexpected page window: %v", got)
	}
}

func TestHomeFixedTenArticlePagesHTTP(t *testing.T) {
	homeTestDB(t)
	if err := db.DB.Exec("UPDATE articles SET is_pinned = 1, weight = 10 WHERE id = 1").Error; err != nil {
		t.Fatal(err)
	}
	ids, err := homeOrderedIDs(db.DB)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/", (&HomeController{}).Homepage)
	for _, tc := range []struct {
		query string
		page  int
	}{
		{"", 1}, {"?page=2", 2}, {"?page=3", 3}, {"?page=4", 4}, {"?page=5", 5},
		{"?page=999", 5}, {"?page=-1", 1}, {"?page=invalid", 1},
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/"+tc.query, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", tc.query, rec.Code, rec.Body.String())
		}
		doc, err := html.Parse(strings.NewReader(rec.Body.String()))
		if err != nil {
			t.Fatal(err)
		}
		var rendered []uint
		visitElements(doc, func(n *html.Node) {
			if n.Data != "article" {
				return
			}
			for _, a := range n.Attr {
				if a.Key == "data-article-id" {
					id, _ := strconv.ParseUint(a.Val, 10, 64)
					rendered = append(rendered, uint(id))
				}
			}
		})
		start := (tc.page - 1) * homePageSize
		expected := ids[start:min(start+homePageSize, len(ids))]
		if !reflect.DeepEqual(rendered, expected) {
			t.Fatalf("%s: got %v want %v", tc.query, rendered, expected)
		}
		if !strings.Contains(rec.Body.String(), fmt.Sprintf("第 %d / 5 页", tc.page)) {
			t.Fatalf("missing pagination for %s", tc.query)
		}
		if strings.Contains(rec.Body.String(), `id="load-more"`) {
			t.Fatal("infinite loading remains")
		}
	}
	for _, total := range []int{10, 0} {
		if err := db.DB.Exec("UPDATE articles SET status = CASE WHEN id <= ? THEN 1 ELSE 0 END", total).Error; err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		if rec.Code != 200 || strings.Contains(rec.Body.String(), `id="home-pagination"`) {
			t.Fatalf("unexpected pagination for %d articles: %d", total, rec.Code)
		}
	}
}

func homeTestDB(t *testing.T) {
	t.Helper()
	previous := db.DB
	db.DB = archiveTestDB(t)
	t.Cleanup(func() { db.DB = previous })
	for _, sql := range []string{
		"ALTER TABLE categories ADD COLUMN nav_id bigint unsigned DEFAULT 0, ADD COLUMN sort int DEFAULT 0, ADD COLUMN hidden boolean NOT NULL DEFAULT false",
		"CREATE TEMPORARY TABLE tags (id bigint unsigned PRIMARY KEY, name varchar(50), category_id bigint unsigned, sort int DEFAULT 0, deleted_at datetime)",
		"CREATE TEMPORARY TABLE article_tags (article_id bigint unsigned, tag_id bigint unsigned)",
		"CREATE TEMPORARY TABLE nav_categories (id bigint unsigned PRIMARY KEY, name varchar(50), sort int DEFAULT 0, show_in_nav boolean DEFAULT true, deleted_at datetime)",
		"INSERT INTO nav_categories (id, name) VALUES (1, '技术')",
		"UPDATE categories SET nav_id = 1",
		"INSERT INTO categories (id, name, nav_id, sort, deleted_at) VALUES (3, '已删除', 1, 0, '2026-09-01'), (4, '空专栏', 1, 0, NULL)",
		"INSERT INTO tags (id, name, category_id, deleted_at) VALUES (1, '同名', 1, NULL), (2, '同名', 2, NULL), (3, '草稿标签', 1, NULL), (4, '已删除', 1, '2026-09-01')",
		"INSERT INTO article_tags VALUES (1,1), (2,1), (46,2), (47,3), (48,3), (3,4)",
	} {
		if err := db.DB.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestHomeFeedStableOrderAndVisibility(t *testing.T) {
	homeTestDB(t)
	for _, sql := range []string{
		"UPDATE articles SET is_pinned = 1, weight = 10 WHERE id IN (1, 2, 47, 48)",
		"UPDATE articles SET weight = 20 WHERE id = 1",
		"UPDATE articles SET weight = 9999, updated_at = '2027-01-01' WHERE id = 3",
	} {
		if err := db.DB.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	ids, err := homeOrderedIDs(db.DB)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 46 || !reflect.DeepEqual(ids[:5], []uint{1, 2, 46, 45, 44}) {
		t.Fatalf("bad order: %v", ids)
	}
	first, offset, err := loadHomeBatch(db.DB, ids, 0)
	if err != nil || len(first) != 8 || offset != 8 {
		t.Fatalf("bad first batch: %v %d %v", first, offset, err)
	}
	if first[0].Category == nil || len(first[0].Tags) != 1 || first[0].Content != "" {
		t.Fatal("preview data missing or body loaded")
	}
	// Concurrent publication, pin changes and removals must not shift the snapshot.
	if err := db.DB.Exec("UPDATE articles SET is_pinned = 1, weight = 10000 WHERE id = 10").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.DB.Exec("INSERT INTO articles (id, title, slug, status, cid, created_at) VALUES (49, 'new', 'new', 1, 1, '2027-01-01')").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.DB.Exec("UPDATE articles SET status = 0 WHERE id = ?", ids[8]).Error; err != nil {
		t.Fatal(err)
	}
	seen := map[uint]bool{}
	for _, a := range first {
		seen[a.ID] = true
	}
	for offset < len(ids) {
		batch, next, err := loadHomeBatch(db.DB, ids, offset)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range batch {
			if seen[a.ID] || a.ID == 49 || a.ID == ids[8] {
				t.Fatalf("duplicate or invisible article %d", a.ID)
			}
			seen[a.ID] = true
		}
		if next <= offset {
			t.Fatal("cursor did not advance")
		}
		offset = next
	}
	if len(seen) != 45 {
		t.Fatalf("missing articles: %d", len(seen))
	}
	columns, tags := publishedHomeTaxonomy(db.DB)
	if len(columns) != 2 || len(tags) != 2 || tags[0].ID == tags[1].ID {
		t.Fatalf("incorrect counts: %v %v", columns, tags)
	}
}

func TestHomeFeedHTTPAndEscapedCards(t *testing.T) {
	homeTestDB(t)
	ids, err := homeOrderedIDs(db.DB)
	if err != nil {
		t.Fatal(err)
	}
	key, err := saveHomeSnapshot(ids)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/home/feed", (&HomeController{}).HomeFeed)
	for _, tc := range []struct {
		query  string
		status int
	}{
		{"snapshot=" + key + "&offset=8", 200},
		{"snapshot=" + key + "&offset=-8", 400},
		{"snapshot=" + key + "&offset=9", 400},
		{"snapshot=expired&offset=8", 410},
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/home/feed?"+tc.query, nil))
		if rec.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.query, rec.Code, rec.Body.String())
		}
		if tc.status == 200 && (!strings.Contains(rec.Body.String(), `data-next="16"`) || strings.Contains(rec.Body.String(), "<html")) {
			t.Fatal("invalid fragment response")
		}
	}
	if err := db.DB.Exec("UPDATE articles SET img = '/upload/real.png', title = '<script>alert(1)</script>', `desc` = '<b>摘要</b>', is_pinned = 1 WHERE id = 46").Error; err != nil {
		t.Fatal(err)
	}
	rows, next, err := loadHomeBatch(db.DB, ids, 0)
	if err != nil {
		t.Fatal(err)
	}
	doc := renderPublicPage(t, publicTemplates(t), "default/feed.html", feedData(rows, key, next, len(ids)))
	covers, scripts, pins := 0, 0, 0
	visitElements(doc, func(n *html.Node) {
		if n.Data == "script" {
			scripts++
		}
		if n.Data == "img" {
			covers++
		}
		for _, a := range n.Attr {
			if a.Key == "class" && a.Val == "journal-pin" {
				pins++
			}
		}
	})
	if covers != 1 || scripts != 0 || pins != 1 {
		t.Fatalf("covers=%d scripts=%d pins=%d", covers, scripts, pins)
	}
}
