package _default

import (
	"bytes"
	"fmt"
	"html/template"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zeroone/model"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/html"
	"gorm.io/gorm"
)

func publicTemplates(t *testing.T) *template.Template {
	t.Helper()
	funcs := template.FuncMap{
		"assetPath":            func(s string) string { return s },
		"pagePath":             func(s string) string { return s },
		"pathEscape":           url.PathEscape,
		"renderMarkdownInline": RenderMarkdownInline,
		"add":                  func(a, b int) int { return a + b },
		"sub":                  func(a, b int) int { return a - b },
		"dict": func(values ...any) (map[string]any, error) {
			if len(values)%2 != 0 {
				return nil, fmt.Errorf("invalid dict")
			}
			result := map[string]any{}
			for i := 0; i < len(values); i += 2 {
				result[values[i].(string)] = values[i+1]
			}
			return result, nil
		},
	}
	tmpl, err := template.New("").Funcs(funcs).ParseGlob(filepath.Join("..", "..", "templates", "default", "*.html"))
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

func presentationData(name string, showReads bool) gin.H {
	category := &model.Category{Model: gorm.Model{ID: 1}, Name: name}
	article := model.Article{
		Model: gorm.Model{ID: 7, CreatedAt: time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)},
		Title: "示例文章", Slug: "sample", Category: category, ReadCount: 37,
		Tags: []*model.Tag{{Name: "C++ & Go"}},
	}
	return gin.H{
		"SiteName": "测试博客", "setting": model.Setting{},
		"settingExt": BlogSettingExt{ShowReadCount: showReads},
		"article":    article, "articles": []model.Article{article},
		"recentArticles": []model.Article{article}, "recentArticleDates": map[uint]string{7: "2026-10-30"},
		"content":     template.HTML("<p>正文</p>"),
		"prevArticle": model.Article{}, "nextArticle": model.Article{},
		"CreatedAtMap":   map[uint]string{7: "2026-10-30"},
		"navMenu":        []model.NavCategory{{Name: name, Columns: []*model.Category{category}}},
		"navSubColumns":  []model.Category{*category},
		"landingColumns": []model.Category{*category}, "colCountMap": map[uint]int{1: 1},
		"listBasePath": "/column/" + url.PathEscape(name), "keyword": "Go + C++",
		"totalPages": 1, "total": 1,
		"ArchiveTree": []*ArchiveYear{{YearName: "2026", Total: 1, Months: []*ArchiveMonth{
			{MonthName: "10月", Total: 1, Articles: []model.Article{article}},
		}}},
		"CategoryTree": []CatTree{{Parent: *category}}, "activeCategory": "",
		"archiveDateQuery": "", "paginationQuery": "",
		"archiveYear": 0, "archiveMonth": 0,
	}
}

func renderPublicPage(t *testing.T, tmpl *template.Template, page string, data gin.H) *html.Node {
	t.Helper()
	var output bytes.Buffer
	if err := tmpl.ExecuteTemplate(&output, page, data); err != nil {
		t.Fatal(err)
	}
	doc, err := html.Parse(&output)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func visitElements(node *html.Node, visit func(*html.Node)) {
	if node.Type == html.ElementNode {
		visit(node)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		visitElements(child, visit)
	}
}

func TestArticleListCategorySwitcher(t *testing.T) {
	data := presentationData("Go + C++", false)
	data["activeColumn"], data["activeNav"], data["activeTag"] = "Go + C++", "技术", "同名"
	data["navMenu"] = []model.NavCategory{{Name: "技术"}, {Name: "考研"}}
	data["listPageSize"], data["page"] = 9, 1
	data["pageNumbers"] = []int{1}
	data["readingPageURLs"] = map[int]string{1: "/column/Go"}
	data["readingSizeURLs"] = map[int]string{9: "/column/Go?limit=9", 16: "/column/Go?limit=16"}
	doc := renderPublicPage(t, publicTemplates(t), "default/article_list.html", data)
	links := map[string]string{}
	current := ""
	visitElements(doc, func(n *html.Node) {
		if n.Data != "nav" {
			return
		}
		isSwitcher := false
		for _, a := range n.Attr {
			if a.Key == "data-filter-kind" && a.Val == "categories" {
				isSwitcher = true
			}
		}
		if !isSwitcher {
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if child.Data != "a" {
				continue
			}
			href, selected := "", false
			for _, a := range child.Attr {
				if a.Key == "href" {
					href = a.Val
				}
				if a.Key == "aria-current" {
					selected = true
				}
			}
			u, err := url.Parse(href)
			if err != nil {
				t.Fatal(err)
			}
			links[u.Path] = u.RawQuery
			if selected {
				if current != "" {
					t.Fatal("multiple selected categories")
				}
				current = u.Path
			}
		}
	})
	if len(links) != 2 || links["/nav/技术"] != "limit=9" || links["/nav/考研"] != "limit=9" || current != "/nav/技术" {
		t.Fatalf("category links=%v selected=%q", links, current)
	}
}

func TestReadCountSettingAcrossPublicPages(t *testing.T) {
	tmpl := publicTemplates(t)
	for _, page := range []string{"default/index.html", "default/detail.html", "default/archive.html"} {
		for _, show := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/show=%t", page, show), func(t *testing.T) {
				doc := renderPublicPage(t, tmpl, page, presentationData("Go 语言", show))
				count := 0
				visitElements(doc, func(node *html.Node) {
					for _, attr := range node.Attr {
						if attr.Key == "class" && strings.Contains(" "+attr.Val+" ", " js-read-count ") {
							count++
						}
					}
				})
				want := 0
				if show && page != "default/archive.html" {
					want = 1
				}
				if count != want {
					t.Fatalf("read count elements: got %d want %d", count, want)
				}
			})
		}
	}
}

func TestHomeRecentArticlesHaveTitleAndReadMoreLinks(t *testing.T) {
	tmpl := publicTemplates(t)
	for _, show := range []bool{false, true} {
		data := presentationData("Go/HTTP", show)
		data["minimalHome"] = true
		doc := renderPublicPage(t, tmpl, "default/index.html", data)
		posts, reads, detailLinks := 0, 0, 0
		visitElements(doc, func(node *html.Node) {
			for _, attr := range node.Attr {
				if attr.Key == "class" && strings.Contains(" "+attr.Val+" ", " home-recent-post ") {
					posts++
				}
				if attr.Key == "class" && strings.Contains(" "+attr.Val+" ", " js-read-count ") {
					reads++
				}
				if attr.Key == "href" && attr.Val == "/post/sample" {
					detailLinks++
				}
			}
		})
		if posts != 1 || detailLinks != 2 || reads != 0 {
			t.Fatalf("posts=%d, detail links=%d, reads=%d", posts, detailLinks, reads)
		}
	}
}

func TestRenderedNamesAndQueriesRoundTrip(t *testing.T) {
	tmpl := publicTemplates(t)
	for _, name := range []string{"Go 语言", "C++ & Go", "Go/HTTP", "100% ? #", "Go %2F 入门"} {
		for _, page := range []string{"default/index.html", "default/detail.html"} {
			t.Run(page+"/"+name, func(t *testing.T) {
				data := presentationData(name, true)
				for _, home := range []bool{false, true} {
					data["minimalHome"] = home
					doc := renderPublicPage(t, tmpl, page, data)
					checked := 0
					visitElements(doc, func(node *html.Node) {
						for _, attr := range node.Attr {
							if attr.Key != "href" {
								continue
							}
							u, err := url.Parse(attr.Val)
							if err != nil {
								t.Fatal(err)
							}
							for _, prefix := range []string{"/column/", "/nav/"} {
								if !strings.HasPrefix(u.EscapedPath(), prefix) {
									continue
								}
								decoded, err := url.PathUnescape(strings.TrimPrefix(u.EscapedPath(), prefix))
								if err != nil || decoded != name {
									t.Fatalf("link %q decoded as %q: %v", attr.Val, decoded, err)
								}
								checked++
							}
							if tag := u.Query().Get("tag"); tag != "" && tag != "C++ & Go" {
								t.Fatalf("tag changed: %q", tag)
							}
							if q := u.Query().Get("q"); q != "" && q != "Go + C++" {
								t.Fatalf("query changed: %q", q)
							}
							if category := u.Query().Get("category"); category != "" {
								if category != name {
									t.Fatalf("category changed: %q", category)
								}
								checked++
							}
						}
					})
					if checked == 0 {
						t.Fatal("no named category links or filters were rendered")
					}
				}
			})
		}
	}
}

func TestQuickNavigationAndArchiveHaveSeparateActiveStates(t *testing.T) {
	tmpl := publicTemplates(t)
	for _, tc := range []struct{ active, destination string }{
		{"home", "/"}, {"categories", "/topics"}, {"tags", "/topics"}, {"archive", "/archive"}, {"about", "/about"},
	} {
		data := presentationData("后端技术", false)
		data["active"] = tc.active
		doc := renderPublicPage(t, tmpl, "default/nav.html", data)
		current := []string{}
		destinations := map[string]bool{}
		visitElements(doc, func(node *html.Node) {
			if node.Data == "details" {
				t.Fatal("navigation still requires opening an index menu")
			}
			if node.Data != "a" || node.Parent == nil || node.Parent.Data != "nav" {
				return
			}
			attrs := map[string]string{}
			for _, attr := range node.Attr {
				attrs[attr.Key] = attr.Val
			}
			destinations[attrs["href"]] = true
			if attrs["aria-current"] == "page" {
				current = append(current, attrs["href"])
			}
		})
		if !destinations["/topics"] || !destinations["/archive"] || len(current) != 1 || current[0] != tc.destination {
			t.Fatalf("%s: destinations=%v current=%v", tc.active, destinations, current)
		}
	}
}

func TestCategoryDirectoryPreservesGroupsAndColumns(t *testing.T) {
	goColumn := model.Category{Model: gorm.Model{ID: 1}, Name: "Go/HTTP", NavID: 1, ArticleCount: 2}
	otherColumn := model.Category{Model: gorm.Model{ID: 2}, Name: "随笔", NavID: 0, ArticleCount: 1}
	draftColumn := model.Category{Model: gorm.Model{ID: 3}, Name: "空专栏", NavID: 2}
	data := presentationData("后端技术", false)
	data["homeColumns"] = []model.Category{goColumn, otherColumn}
	data["navMenu"] = []model.NavCategory{
		{Name: "后端技术", Columns: []*model.Category{&goColumn}},
		{Name: "空分类", Columns: []*model.Category{&draftColumn}},
	}
	doc := renderPublicPage(t, publicTemplates(t), "default/home_directory.html", data)
	links := map[string]bool{}
	groups := 0
	visitElements(doc, func(node *html.Node) {
		for _, attr := range node.Attr {
			if node.Data == "a" && attr.Key == "href" {
				links[attr.Val] = true
			}
			if node.Data == "section" && attr.Key == "class" && attr.Val == "directory-group" {
				groups++
			}
		}
	})
	for _, path := range []string{"/nav/" + url.PathEscape("后端技术"), "/column/" + url.PathEscape("Go/HTTP"), "/column/" + url.PathEscape("随笔")} {
		if !links[path] {
			t.Fatalf("missing category or column entry: %s", path)
		}
	}
	if groups != 2 || links["/nav/"+url.PathEscape("空分类")] || links["/column/"+url.PathEscape("空专栏")] {
		t.Fatalf("unexpected directory visibility: groups=%d, links=%v", groups, links)
	}
}
