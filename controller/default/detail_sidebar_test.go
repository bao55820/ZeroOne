package _default

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"zeroone/db"
	"zeroone/model"
	"zeroone/service"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/html"
)

func TestDetailHeroSeparatesPublicationAndUpdateDates(t *testing.T) {
	tmpl := publicTemplates(t)
	for _, updated := range []bool{false, true} {
		for _, reads := range []bool{false, true} {
			data := presentationData("Go/HTTP", reads)
			article := data["article"].(model.Article)
			published := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
			article.PublishedAt = &published
			article.Category.NavID = 9
			wantUpdate := "2026-11-20"
			if updated {
				article.UpdatedAt = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
				wantUpdate = "2026-11-25"
			}
			data["article"] = article
			menu := []model.NavCategory{{Name: "后端技术"}}
			menu[0].ID = 9
			data["navMenu"] = menu
			doc := renderPublicPage(t, tmpl, "default/detail.html", data)
			publishedText, updatedText, readCount, category := "", "", 0, false
			visitElements(doc, func(n *html.Node) {
				attrs := map[string]string{}
				for _, a := range n.Attr {
					attrs[a.Key] = a.Val
				}
				if n.Data == "time" && n.FirstChild != nil {
					if _, ok := attrs["data-article-published"]; ok {
						publishedText = n.FirstChild.Data
					}
					if _, ok := attrs["data-article-updated"]; ok {
						updatedText = n.FirstChild.Data
					}
				}
				if attrs["class"] == "js-read-count" {
					readCount++
				}
				if attrs["class"] == "article-hero-tags" {
					for child := n.FirstChild; child != nil; child = child.NextSibling {
						if child.Data == "a" || child.Data == "button" {
							t.Fatal("article hero tags must be display-only")
						}
					}
				}
				if attrs["href"] == "/nav/"+url.PathEscape("后端技术") {
					category = true
				}
			})
			if publishedText != "2026-11-20" || updatedText != wantUpdate || (readCount == 1) != reads || !category {
				t.Fatalf("published=%s updated=%s reads=%d category=%t", publishedText, updatedText, readCount, category)
			}
		}
	}
}

func TestDetailNeighborsHandleFirstAndLastArticles(t *testing.T) {
	tmpl := publicTemplates(t)
	for _, tc := range []struct{ prev, next bool }{{}, {true, false}, {false, true}, {true, true}} {
		data := presentationData("Go", false)
		if tc.prev {
			prev := model.Article{Title: "上一篇", Slug: "go/入门"}
			prev.ID = 8
			data["prevArticle"] = prev
		}
		if tc.next {
			next := model.Article{Title: "下一篇"}
			next.ID = 9
			data["nextArticle"] = next
		}
		doc := renderPublicPage(t, tmpl, "default/detail.html", data)
		links, single := 0, false
		visitElements(doc, func(n *html.Node) {
			attrs := map[string]string{}
			for _, a := range n.Attr {
				attrs[a.Key] = a.Val
			}
			if attrs["id"] == "backToTopBtn" || attrs["class"] == "article-end-links" {
				t.Fatal("removed article return controls were rendered")
			}
			if strings.HasPrefix(attrs["class"], "article-neighbors") {
				single = strings.Contains(attrs["class"], "is-single")
			}
			if n.Data == "a" && attrs["rel"] == "prev" {
				links++
				if attrs["href"] != "/post/"+url.PathEscape("go/入门") {
					t.Fatalf("previous slug was not escaped: %s", attrs["href"])
				}
			}
			if n.Data == "a" && attrs["rel"] == "next" {
				links++
				if attrs["href"] != "/post/9" {
					t.Fatal("next article ID link is missing")
				}
			}
		})
		want := 0
		if tc.prev {
			want++
		}
		if tc.next {
			want++
		}
		if links != want || single != (want == 1) {
			t.Fatalf("neighbors=%d single=%t want=%d", links, single, want)
		}
	}
}

func TestDetailUsesPublishedSidebarData(t *testing.T) {
	homeTestDB(t)
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/post/:slug", NewHomeController(service.NewArticleService(db.DB)).Detail)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/post/1", nil))
	if rec.Code == 301 {
		location := rec.Header().Get("Location")
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", location, nil))
	}
	if rec.Code != 200 {
		t.Fatalf("detail failed: HTTP %d", rec.Code)
	}
	doc, err := html.Parse(strings.NewReader(rec.Body.String()))
	if err != nil {
		t.Fatal(err)
	}
	latest, directory, progress, authorTotal := 0, 0, 0, ""
	visitElements(doc, func(n *html.Node) {
		attrs := map[string]string{}
		for _, a := range n.Attr {
			attrs[a.Key] = a.Val
		}
		if attrs["class"] == "latest-post" {
			latest++
		}
		if attrs["id"] == "articleToc" {
			directory++
		}
		if n.Data == "progress" {
			progress++
		}
		if attrs["href"] == "/archive" && n.FirstChild != nil && n.FirstChild.Data == "strong" {
			authorTotal = n.FirstChild.FirstChild.Data
		}
	})
	if latest != 5 || directory != 1 || progress != 2 || authorTotal != "46" {
		t.Fatalf("latest=%d directory=%d progress=%d siteTotal=%s", latest, directory, progress, authorTotal)
	}
	body := rec.Body.String()
	if strings.Index(body, `class="article-toc-card"`) > strings.Index(body, `class="author-panel"`) ||
		strings.Index(body, `class="author-panel"`) > strings.Index(body, `class="latest-panel"`) {
		t.Fatal("detail sidebar order is incorrect")
	}
}
