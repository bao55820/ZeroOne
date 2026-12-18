package _default

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"zeroone/db"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/html"
)

func serveReadingRequest(t *testing.T, r *gin.Engine, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	if rec.Code == http.StatusFound && strings.HasPrefix(path, "/tags?") {
		location := rec.Header().Get("Location")
		u, err := url.Parse(location)
		if err != nil || u.Query().Get("tag_id") == "" || u.Path == "/tags" {
			t.Fatalf("tag entry did not resolve to a unified list: %q", location)
		}
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", location, nil))
	}
	return rec
}

func TestHiddenColumnRemovesPublicEntryWithoutUnpublishing(t *testing.T) {
	homeTestDB(t)
	if err := db.DB.Exec("UPDATE categories SET hidden = true WHERE id = 1").Error; err != nil {
		t.Fatal(err)
	}
	menu := getNavMenu()
	if len(menu) != 1 || len(menu[0].Columns) != 2 || menu[0].Columns[0].ID != 2 {
		t.Fatal("public navigation did not filter the hidden column", menu)
	}
	columns, tags := publishedHomeTaxonomy(db.DB)
	if len(columns) != 1 || columns[0].ID != 2 || len(tags) != 1 || tags[0].ID != 2 {
		t.Fatal("directory did not filter the hidden column and its tags", columns, tags)
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	h := &HomeController{}
	r.GET("/nav/:name", h.Nav)
	r.GET("/column/:name", h.Column)
	r.GET("/articles", h.Articles)
	column := "/column/" + url.PathEscape("Go + C++")
	for _, path := range []string{"/nav/" + url.PathEscape("技术"), "/articles", column} {
		rec := serveReadingRequest(t, r, path)
		body := rec.Body.String()
		if rec.Code != 200 || !strings.Contains(body, `href="/post/post-45"`) {
			t.Fatalf("%s: published article missing (HTTP %d)", path, rec.Code)
		}
		if strings.Contains(body, `href="`+column+`"`) {
			t.Fatalf("%s: hidden column still has a public entry", path)
		}
	}
}

func TestReadingListsKeepScopeAndSharedSidebar(t *testing.T) {
	homeTestDB(t)
	if err := db.DB.Exec("UPDATE articles SET title = 'needle' WHERE id = 1").Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	h := &HomeController{}
	r.GET("/nav/:name", h.Nav)
	r.GET("/column/:name", h.Column)
	r.GET("/tags", h.HomeDirectory)
	r.GET("/articles", h.Articles)
	column := "/column/" + url.PathEscape("Go + C++")
	for _, tc := range []struct {
		path string
		ids  []string
	}{
		{"/nav/" + url.PathEscape("技术") + "?q=needle", []string{"1"}},
		{column + "?tag=" + url.QueryEscape("同名"), []string{"2", "1"}},
		{column + "?tag=" + url.QueryEscape("同名") + "&limit=1&page=2", []string{"1"}},
		{column + "?tag=" + url.QueryEscape("同名") + "&q=missing", []string{"2", "1"}},
		{"/tags?id=1", []string{"2", "1"}},
		{"/tags?id=1&q=missing", []string{"2", "1"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := serveReadingRequest(t, r, tc.path)
			if rec.Code != 200 {
				t.Fatalf("%d: %s", rec.Code, rec.Body.String())
			}
			doc, err := html.Parse(strings.NewReader(rec.Body.String()))
			if err != nil {
				t.Fatal(err)
			}
			ids, total, panels := []string{}, "", 0
			inputs := map[string]string{}
			paginationKeepsTag := false
			visitElements(doc, func(n *html.Node) {
				attrs := map[string]string{}
				for _, a := range n.Attr {
					attrs[a.Key] = a.Val
				}
				if attrs["class"] == "reading-article" {
					ids = append(ids, attrs["data-article-id"])
				}
				if strings.Contains(attrs["class"], "article-list-panel") {
					panels++
				}
				if n.Data == "input" {
					inputs[attrs["name"]] = attrs["value"]
				}
				if n.Data == "a" {
					link, err := url.Parse(attrs["href"])
					if err == nil && link.Query().Get("page") == "1" && link.Query().Get("tag") == "同名" && link.Query().Get("limit") == "1" {
						paginationKeepsTag = true
					}
				}
				if attrs["href"] == "/archive" && n.FirstChild != nil && n.FirstChild.Data == "strong" {
					total = n.FirstChild.FirstChild.Data
				}
			})
			if !reflect.DeepEqual(ids, tc.ids) || total != "46" || panels != 1 {
				t.Fatalf("ids=%v want=%v siteTotal=%q panels=%d", ids, tc.ids, total, panels)
			}
			query, _ := url.Parse(tc.path)
			isTagPage := strings.HasPrefix(tc.path, "/tags")
			isColumnPage := strings.HasPrefix(tc.path, "/column/")
			isCategoryPage := strings.HasPrefix(tc.path, "/nav/")
			for _, key := range []string{"tag", "q", "id"} {
				if isTagPage || isColumnPage || isCategoryPage {
					continue
				}
				if want := query.Query().Get(key); want != "" && inputs[key] != want {
					t.Fatalf("search lost %s: got %q want %q", key, inputs[key], want)
				}
			}
			if (isTagPage || isColumnPage || isCategoryPage) && strings.Contains(rec.Body.String(), `class="reading-search"`) {
				t.Fatal("tag, column or category page still exposes search")
			}
			if strings.HasPrefix(tc.path, "/tags") && (!strings.Contains(rec.Body.String(), `data-filter-kind="categories"`) || !strings.Contains(rec.Body.String(), `data-filter-kind="columns"`) || !strings.Contains(rec.Body.String(), `data-filter-kind="tags"`) || !strings.Contains(rec.Body.String(), `class="reading-path-parent"`)) {
				t.Fatal("tag entry lost the unified filters or column path")
			}
			if query.Query().Get("page") != "" && !paginationKeepsTag {
				t.Fatal("pagination lost the tag or page size")
			}
		})
	}
}

func TestColumnMultipleTagsUseUnionAndKeepPaginationScope(t *testing.T) {
	homeTestDB(t)
	for _, sql := range []string{
		"INSERT INTO tags (id, name, category_id) VALUES (5, '并发', 1), (6, '其他专栏', 2)",
		"INSERT INTO article_tags VALUES (1,5), (3,5)",
	} {
		if err := db.DB.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/column/:name", (&HomeController{}).Column)
	base := "/column/" + url.PathEscape("Go + C++")
	multi := "tag=" + url.QueryEscape("同名") + "&tag=" + url.QueryEscape("并发")
	for _, tc := range []struct {
		query    string
		status   int
		cards    int
		selected int
	}{
		{multi + "&limit=9", 200, 3, 2},
		{multi + "&limit=1&page=2", 200, 1, 2},
		{"tag=" + url.QueryEscape(" 同名 ") + "&tag=" + url.QueryEscape("同名") + "&tag=", 200, 2, 1},
		{multi + "&tag=" + url.QueryEscape("其他专栏"), 404, 0, 0},
		{"tag=" + url.QueryEscape("已删除"), 404, 0, 0},
	} {
		t.Run(tc.query, func(t *testing.T) {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest("GET", base+"?"+tc.query, nil))
			if rec.Code != tc.status {
				t.Fatalf("HTTP %d want %d", rec.Code, tc.status)
			}
			if tc.status != 200 {
				return
			}
			doc, err := html.Parse(strings.NewReader(rec.Body.String()))
			if err != nil {
				t.Fatal(err)
			}
			cards, selected, pathTags := 0, 0, 0
			visitElements(doc, func(n *html.Node) {
				attrs := map[string]string{}
				for _, a := range n.Attr {
					attrs[a.Key] = a.Val
				}
				if attrs["class"] == "reading-article" {
					cards++
				}
				if attrs["data-selected"] == "true" {
					selected++
					u, _ := url.Parse(attrs["href"])
					if len(u.Query()["tag"]) != tc.selected-1 || u.Query().Get("page") != "" {
						t.Fatalf("selected tag does not toggle off: %s", attrs["href"])
					}
				}
				if attrs["class"] == "reading-path-tag" {
					pathTags++
				}
				if n.Data == "a" && (attrs["rel"] == "prev" || attrs["rel"] == "next") {
					u, _ := url.Parse(attrs["href"])
					if !reflect.DeepEqual(u.Query()["tag"], []string{"同名", "并发"}) {
						t.Fatalf("pagination lost multiple tags: %s", attrs["href"])
					}
				}
			})
			if cards != tc.cards || selected != tc.selected || pathTags != tc.selected {
				t.Fatalf("cards=%d selected=%d pathTags=%d", cards, selected, pathTags)
			}
			if tc.cards == 3 {
				for _, id := range []string{"1", "2", "3"} {
					if !strings.Contains(rec.Body.String(), `class="reading-article" data-article-id="`+id+`"`) {
						t.Fatalf("union is missing article %s", id)
					}
				}
			}
		})
	}
}

func TestColumnSwitcherKeepsSizeAndResetsColumnFilters(t *testing.T) {
	homeTestDB(t)
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/column/:name", (&HomeController{}).Column)
	rec := httptest.NewRecorder()
	path := "/column/" + url.PathEscape("Go + C++") + "?tag=" + url.QueryEscape("同名") + "&limit=9&page=2"
	r.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	if rec.Code != 200 {
		t.Fatalf("column page: HTTP %d", rec.Code)
	}
	doc, err := html.Parse(strings.NewReader(rec.Body.String()))
	if err != nil {
		t.Fatal(err)
	}
	links := map[string]bool{}
	current := ""
	visitElements(doc, func(n *html.Node) {
		if n.Data != "nav" {
			return
		}
		isSwitcher := false
		for _, attr := range n.Attr {
			if attr.Key == "aria-label" && attr.Val == "选择专栏" {
				isSwitcher = true
			}
		}
		if !isSwitcher {
			return
		}
		for a := n.FirstChild; a != nil; a = a.NextSibling {
			if a.Data != "a" {
				continue
			}
			href, selected := "", false
			for _, attr := range a.Attr {
				if attr.Key == "href" {
					href = attr.Val
				}
				if attr.Key == "aria-current" {
					selected = true
				}
			}
			u, err := url.Parse(href)
			if err != nil {
				t.Fatal(err)
			}
			if u.Query().Get("limit") != "9" || u.Query().Get("tag") != "" || u.Query().Get("page") != "" {
				t.Fatalf("invalid column switch URL %s", href)
			}
			links[u.Path] = true
			if selected {
				if current != "" {
					t.Fatal("multiple selected columns")
				}
				current = u.Path
			}
		}
	})
	want := map[string]bool{"/nav/技术": true, "/column/Go + C++": true, "/column/Redis": true, "/column/空专栏": true}
	if !reflect.DeepEqual(links, want) || current != "/column/Go + C++" {
		t.Fatalf("links=%v current=%q", links, current)
	}
}

func TestReadingGridPaginationPreservesScopeAndCoversArticles(t *testing.T) {
	homeTestDB(t)
	if err := db.DB.Exec("INSERT INTO article_tags SELECT id, 1 FROM articles WHERE id BETWEEN 3 AND 45").Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	h := &HomeController{}
	r.GET("/nav/:name", h.Nav)
	r.GET("/column/:name", h.Column)
	r.GET("/tags", h.HomeDirectory)
	for _, tc := range []struct {
		base  string
		total int
		scope string
		value string
	}{
		{"/nav/" + url.PathEscape("技术"), 46, "", ""},
		{"/column/" + url.PathEscape("Go + C++") + "?tag=" + url.QueryEscape("同名"), 45, "tag", "同名"},
		{"/tags?id=1", 45, "tag_id", "1"},
	} {
		t.Run(tc.base, func(t *testing.T) {
			for _, size := range []int{16, 9} {
				start, _ := url.Parse(tc.base)
				if size == 9 {
					q := start.Query()
					q.Set("limit", "9")
					start.RawQuery = q.Encode()
				}
				next := start.String()
				seen := map[string]bool{}
				for next != "" {
					rec := serveReadingRequest(t, r, next)
					if rec.Code != 200 {
						t.Fatalf("%s: HTTP %d", next, rec.Code)
					}
					doc, err := html.Parse(strings.NewReader(rec.Body.String()))
					if err != nil {
						t.Fatal(err)
					}
					next = ""
					count, choices := 0, 0
					visitElements(doc, func(n *html.Node) {
						attrs := map[string]string{}
						for _, a := range n.Attr {
							attrs[a.Key] = a.Val
						}
						if attrs["class"] == "reading-article" {
							id := attrs["data-article-id"]
							if seen[id] {
								t.Fatalf("duplicate article %s across pages", id)
							}
							seen[id] = true
							count++
						}
						if n.Data != "a" {
							return
						}
						link, err := url.Parse(attrs["href"])
						if err != nil {
							t.Fatal(err)
						}
						parent := n.Parent
						if parent != nil && parent.Data == "div" && parent.Parent != nil && parent.Parent.Data == "nav" {
							parent = parent.Parent
						}
						if parent != nil {
							for _, a := range parent.Attr {
								if a.Key == "class" && a.Val == "reading-size-options" {
									choices++
									if link.Query().Get("page") != "" || (tc.scope != "" && link.Query().Get(tc.scope) != tc.value) {
										t.Fatal("page size choice lost scope or did not reset page")
									}
								}
								if a.Key == "class" && a.Val == "site-pagination" && attrs["rel"] == "next" {
									next = attrs["href"]
									if tc.scope != "" && link.Query().Get(tc.scope) != tc.value {
										t.Fatal("next page lost scope")
									}
								}
							}
						}
					})
					if count > size || count == 0 || choices != 2 {
						t.Fatalf("size=%d cards=%d choices=%d", size, count, choices)
					}
				}
				if len(seen) != tc.total {
					t.Fatalf("size=%d got %d articles want %d", size, len(seen), tc.total)
				}
			}
		})
	}
}

func TestUnifiedTagEntriesKeepExactScopeAndSharedFilters(t *testing.T) {
	homeTestDB(t)
	for _, sql := range []string{
		"INSERT INTO tags (id, name, category_id) VALUES (5, '同名', 0), (6, '并发', 1)",
		"INSERT INTO article_tags VALUES (3,5), (46,5), (3,6), (47,5), (48,5)",
	} {
		if err := db.DB.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	h := &HomeController{}
	r.GET("/tags", h.HomeDirectory)
	r.GET("/articles", h.Articles)
	r.GET("/nav/:name", h.Nav)
	r.GET("/column/:name", h.Column)
	r.GET("/topics", h.HomeDirectory)
	column := "/column/" + url.PathEscape("Go + C++")
	for _, tc := range []struct {
		path string
		want []string
	}{
		{"/tags?id=1", []string{"2", "1"}},
		{"/tags?id=2", []string{"46"}},
		{"/tags?id=5", []string{"46", "3"}},
		{column + "?tag_id=1&tag_id=6", []string{"3", "2", "1"}},
		{column + "?tag_id=5", []string{"3"}},
		{"/nav/" + url.PathEscape("技术") + "?tag_id=1&tag_id=2", []string{"46", "2", "1"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := serveReadingRequest(t, r, tc.path)
			if rec.Code != 200 {
				t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String())
			}
			doc, _ := html.Parse(strings.NewReader(rec.Body.String()))
			got := []string{}
			filters := map[string]bool{}
			selected, pathTags := 0, 0
			visitElements(doc, func(n *html.Node) {
				attrs := map[string]string{}
				for _, a := range n.Attr {
					attrs[a.Key] = a.Val
				}
				if attrs["class"] == "reading-article" {
					got = append(got, attrs["data-article-id"])
				}
				if attrs["data-filter-kind"] != "" {
					filters[attrs["data-filter-kind"]] = true
				}
				if attrs["class"] == "reading-path-tag" {
					pathTags++
				}
				if attrs["data-selected"] == "true" {
					selected++
					u, _ := url.Parse(attrs["href"])
					seen := map[string]bool{}
					for _, id := range u.Query()["tag_id"] {
						if seen[id] {
							t.Fatal("toggle URL duplicates tag IDs")
						}
						seen[id] = true
					}
					if u.Query().Get("page") != "" {
						t.Fatal("toggle did not reset pagination")
					}
				}
			})
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
			if !filters["categories"] || !filters["columns"] || !filters["tags"] || selected != pathTags || selected == 0 {
				t.Fatalf("missing shared filters/path: filters=%v selected=%d pathTags=%d", filters, selected, pathTags)
			}
			if strings.Contains(rec.Body.String(), `class="reading-search"`) || strings.Contains(rec.Body.String(), "tag-list-panel") {
				t.Fatal("tag entry still uses a separate presentation")
			}
		})
	}
	for _, path := range []string{
		"/articles?tag_id=1", column + "?tag_id=2", column + "?tag_id=4",
		"/articles?tag_id=999", "/tags?id=4", "/tags?id=invalid",
	} {
		rec := serveReadingRequest(t, r, path)
		if rec.Code != 404 {
			t.Fatalf("%s: got HTTP %d want 404", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/tags?id=1&limit=9&page=2&q=ignored", nil))
	u, _ := url.Parse(rec.Header().Get("Location"))
	if u.Path != "/column/Go + C++" || u.Query().Get("tag_id") != "1" || u.Query().Get("limit") != "9" || u.Query().Get("page") != "2" || u.Query().Get("q") != "" {
		t.Fatalf("legacy redirect lost scope/pagination: %s", u)
	}
	rec = serveReadingRequest(t, r, "/topics")
	doc, _ := html.Parse(strings.NewReader(rec.Body.String()))
	directoryLinks := 0
	visitElements(doc, func(n *html.Node) {
		if n.Data != "a" {
			return
		}
		for _, a := range n.Attr {
			if a.Key == "href" && strings.Contains(a.Val, "tag_id=") {
				directoryLinks++
				if strings.HasPrefix(a.Val, "/tags") {
					t.Fatal("directory still links to separate tag page")
				}
			}
		}
	})
	if directoryLinks != 4 {
		t.Fatalf("unexpected canonical tag links: %d", directoryLinks)
	}
}

func TestReadingTagCrawlerControls(t *testing.T) {
	homeTestDB(t)
	if err := db.DB.Exec("INSERT INTO tags (id, name, category_id) VALUES (6, '并发', 1)").Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/column/:name", (&HomeController{}).Column)
	base := "/column/" + url.PathEscape("Go + C++")
	request := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", base+query, nil))
		return w
	}
	w := request("?tag_id=6&tag_id=01&tag_id=6&limit=9&page=2")
	if w.Code != http.StatusPermanentRedirect || w.Header().Get("Location") != base+"?limit=9&page=2&tag_id=1&tag_id=6" {
		t.Fatalf("unexpected canonical redirect: %d %q", w.Code, w.Header().Get("Location"))
	}
	for _, tc := range []struct {
		query, robots string
	}{
		{"", ""},
		{"?tag_id=1", ""},
		{"?tag_id=1&tag_id=6", "noindex"},
	} {
		w = request(tc.query)
		if w.Code != http.StatusOK || w.Header().Get("X-Robots-Tag") != tc.robots {
			t.Fatalf("%s: status=%d robots=%q", tc.query, w.Code, w.Header().Get("X-Robots-Tag"))
		}
		if tc.query == "?tag_id=1" && !strings.Contains(w.Body.String(), "tag_id=1&amp;tag_id=6\" rel=\"nofollow\"") {
			t.Fatal("link to the multi-tag combination is missing nofollow")
		}
	}
	values := url.Values{}
	for id := 1; id <= 13; id++ {
		values.Add("tag_id", strconv.Itoa(id))
	}
	if w = request("?" + values.Encode()); w.Code != http.StatusBadRequest {
		t.Fatalf("over-limit filter returned %d", w.Code)
	}
	if w = request("?tag_id=1" + strings.Repeat("&tag_id=1", 32)); w.Code != http.StatusBadRequest {
		t.Fatalf("over-limit repeated parameters returned %d", w.Code)
	}
}
