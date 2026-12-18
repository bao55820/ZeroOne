package _default

import (
	"database/sql"
	"fmt"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
	"zeroone/db"
	"zeroone/model"

	"github.com/gin-gonic/gin"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"golang.org/x/net/html"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	setting "zeroone/pkg/settings"
)

func archiveTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	if err := setting.Init(); err != nil {
		t.Fatal(err)
	}
	cfg := mysqlDriver.NewConfig()
	cfg.User, cfg.Passwd = setting.MySQLSetting.User, setting.MySQLSetting.Password
	cfg.Net, cfg.Addr = "tcp", fmt.Sprintf("%s:%d", setting.MySQLSetting.Host, setting.MySQLSetting.Port)
	cfg.DBName, cfg.ParseTime = setting.MySQLSetting.DBName, true
	sqlDB, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	conn, err := sqlDB.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	database, err := gorm.Open(mysql.New(mysql.Config{Conn: conn, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	// Temporary tables shadow business tables on this dedicated connection only.
	for _, ddl := range []string{
		"CREATE TEMPORARY TABLE articles (id bigint unsigned PRIMARY KEY, deleted_at datetime, created_at datetime, updated_at datetime, published_at datetime, title varchar(100), slug varchar(100), cid int, `desc` varchar(200), content longtext, read_count int, status int, img varchar(2048), is_pinned boolean DEFAULT 0, home_pin_rank BIGINT NOT NULL DEFAULT 0, weight int DEFAULT 0)",
		"CREATE TEMPORARY TABLE categories (id bigint unsigned PRIMARY KEY, name varchar(50), deleted_at datetime)",
		"INSERT INTO categories (id, name) VALUES (1, 'Go + C++'), (2, 'Redis')",
	} {
		if err := database.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	for id := 1; id <= 45; id++ {
		month := 6
		if id <= 5 {
			month = 5
		}
		published := time.Date(2026, time.Month(month), 18, 12, 0, 0, 0, time.UTC)
		if err := database.Exec("INSERT INTO articles (id, created_at, published_at, title, slug, cid, `desc`, content, read_count, status) VALUES (?, ?, ?, ?, ?, 1, '摘要', ?, 1, 1)",
			id, published.AddDate(-1, 0, 0), published, fmt.Sprint(id), fmt.Sprintf("post-%d", id), strings.Repeat("正文", 1000)).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Exec("INSERT INTO articles (id, created_at, title, slug, cid, status) VALUES (46, '2026-07-01', 'legacy', 'legacy', 2, 1), (47, '2026-08-01', 'draft', 'draft', 1, 0), (48, '2026-08-01', 'deleted', 'deleted', 1, 1)").Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Exec("UPDATE articles SET deleted_at = '2026-08-02' WHERE id = 48").Error; err != nil {
		t.Fatal(err)
	}
	return database
}

func TestLatestHomeLimitAndPublicationOrder(t *testing.T) {
	database := archiveTestDB(t)
	if err := database.Exec("UPDATE articles SET updated_at = '2026-09-01 12:34:56' WHERE id IN (1, 47, 48)").Error; err != nil {
		t.Fatal(err)
	}
	articles, total, err := recentHomeArticles(database)
	if err != nil {
		t.Fatal(err)
	}
	if total != 46 || len(articles) != 5 || articles[0].ID != 46 || articles[1].ID != 45 {
		t.Fatalf("total=%d articles=%v", total, articles)
	}
	dates := makePublishedHomeDates(articles)
	if dates[45] != "2026-06-18" || dates[46] != "2026-07-01" {
		t.Fatalf("update date or publication fallback incorrect: %v", dates)
	}
	for _, article := range articles {
		if article.Content != "" || article.Category == nil {
			t.Fatal("previews should omit body but keep category")
		}
	}
}

func TestArchiveAllArticlesAndPagination(t *testing.T) {
	database := archiveTestDB(t)
	for _, tc := range []struct {
		query             string
		total             int64
		page, pages, size int
		first             uint
	}{
		{"", 46, 1, 3, 20, 46},
		{"year=&month=", 46, 1, 3, 20, 46},
		{"year=2026&month=", 46, 1, 3, 20, 46},
		{"year=&month=6", 46, 1, 3, 20, 46},
		{"category=Go+%2B+C%2B%2B", 46, 1, 3, 20, 46},
		{"year=2026&month=6&category=Go+%2B+C%2B%2B&page=2", 46, 2, 3, 20, 26},
		{"year=2026&month=5&page=999999999", 46, 3, 3, 6, 6},
		{"year=2025&month=6", 46, 1, 3, 20, 46},
		{"category=Redis&year=2026&month=7", 46, 1, 3, 20, 46},
		{"year=oops&month=13&page=-1", 46, 1, 3, 20, 46},
		{"year=&month=&page=3", 46, 3, 3, 6, 6},
	} {
		t.Run(tc.query, func(t *testing.T) {
			values, _ := url.ParseQuery(tc.query)
			got, err := loadArchiveListing(database, values)
			if err != nil {
				t.Fatal(err)
			}
			if got.Total != tc.total || got.Page != tc.page || got.TotalPages != tc.pages || len(got.Articles) != tc.size {
				t.Fatalf("unexpected listing: %+v", got)
			}
			if tc.size > 0 && got.Articles[0].ID != tc.first {
				t.Fatalf("first ID=%d want %d", got.Articles[0].ID, tc.first)
			}
			for _, article := range got.Articles {
				if article.Content != "" {
					t.Fatal("archive loaded article body")
				}
			}
		})
	}
}

func TestArchivePageNavigationBounded(t *testing.T) {
	if got := archivePageNumbers(50, 100); !reflect.DeepEqual(got, []int{1, 0, 48, 49, 50, 51, 52, 0, 100}) {
		t.Fatalf("unexpected page window: %v", got)
	}
	if got := archivePageNumbers(1, 0); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestArchiveDateJumpKeepsEntireDay(t *testing.T) {
	database := archiveTestDB(t)
	for _, tc := range []struct {
		date                string
		page, size, sameDay int
	}{
		{"2026-06-18", 1, 41, 40},
		{"2026-05-18", 3, 6, 5},
		{"2026-07-01", 1, 20, 1},
		{"2026-02-30", 1, 20, 0},
		{"2026-08-01", 1, 20, 0}, // Draft and deleted articles cannot be jump targets.
	} {
		got, err := loadArchiveListing(database, url.Values{"date": {tc.date}, "page": {"1"}})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, a := range got.Articles {
			if a.DisplayPublishedAt().Format("2006-01-02") == tc.date {
				count++
			}
		}
		if got.Page != tc.page || len(got.Articles) != tc.size || count != tc.sameDay {
			t.Fatalf("%s: page=%d size=%d matching=%d", tc.date, got.Page, len(got.Articles), count)
		}
		if (got.TargetDate != "") != (tc.sameDay > 0) {
			t.Fatalf("unexpected target %q", got.TargetDate)
		}
	}
}

func TestArchiveDateJumpRendersUniqueAnchorAndMatchingRows(t *testing.T) {
	homeTestDB(t)
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/archive", (&HomeController{}).Archive)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/archive?date=2026-06-18", nil))
	body := rec.Body.String()
	if rec.Code != 200 || strings.Count(body, `id="day-2026-06-18"`) != 1 ||
		strings.Count(body, `class="archive-day-selected"`) != 40 {
		t.Fatalf("date anchor or complete day highlighting incorrect: status=%d", rec.Code)
	}
}

func TestArchiveTemplateHasNoFiltersAndCleanPagination(t *testing.T) {
	data := presentationData("Go + C++", true)
	data["archiveYears"], data["archiveMonths"] = []int{2026}, []int{6}
	data["archiveYear"], data["archiveMonth"] = 2026, 6
	data["activeCategory"] = "Go + C++"
	data["totalPages"], data["page"], data["nextPage"], data["hasNext"] = 3, 1, 2, true
	data["pageNumbers"] = archivePageNumbers(1, 3)
	data["paginationQuery"] = "&category=Go+%2B+C%2B%2B&month=6&year=2026"
	data["readingPageURLs"] = map[int]string{1: "/archive?page=1", 2: "/archive?page=2", 3: "/archive?page=3"}
	doc := renderPublicPage(t, publicTemplates(t), "default/archive.html", data)
	next := false
	visitElements(doc, func(node *html.Node) {
		for _, attr := range node.Attr {
			if attr.Key != "href" || !strings.HasPrefix(attr.Val, "/archive?page=2") {
				continue
			}
			link, err := url.Parse(attr.Val)
			if err != nil {
				t.Fatal(err)
			}
			q := link.Query()
			if len(q) != 1 || q.Get("page") != "2" {
				t.Fatal(attr.Val)
			}
			next = true
		}
	})
	if !next {
		t.Fatal("next page link missing")
	}
	visitElements(doc, func(n *html.Node) {
		if n.Data == "form" || n.Data == "select" {
			t.Fatal("archive still exposes filters")
		}
	})
}

func TestArchivePageShowsAllMonthsAndPublishedDates(t *testing.T) {
	homeTestDB(t)
	if err := db.DB.Exec("UPDATE articles SET slug = 'Go/100% 入门' WHERE id = 46").Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.SetHTMLTemplate(publicTemplates(t))
	r.GET("/archive", (&HomeController{}).Archive)
	for _, route := range []string{"/archive", "/archive?year=2025&month=1&category=missing"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", route, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", route, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, want := range []string{`datetime="2026-07-01"`, `datetime="2026-06-18"`, "Go%2F100%25%20%E5%85%A5%E9%97%A8", `class="journal-sidebar"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s: missing %q", route, want)
			}
		}
		if strings.Count(body, `class="archive-entry"`) != 20 || strings.Contains(body, "<select") || strings.Contains(body, "<form") {
			t.Fatal("incorrect archive size or filters still exposed")
		}
		if strings.Contains(body, `class="archive-heading"`) || strings.Contains(body, "archive-entry-arrow") {
			t.Fatal("archive intro or row arrow is still visible")
		}
	}
}

func TestArchiveEmptyAndPublicationGrouping(t *testing.T) {
	database := archiveTestDB(t)
	if err := database.Exec("DELETE FROM articles").Error; err != nil {
		t.Fatal(err)
	}
	listing, err := loadArchiveListing(database, url.Values{"page": {"99"}})
	if err != nil || listing.Total != 0 || listing.Page != 1 || len(listing.Articles) != 0 {
		t.Fatalf("bad empty archive: %+v %v", listing, err)
	}
	data := presentationData("技术", false)
	tree := buildArchiveTree(data["articles"].([]model.Article))
	if len(tree) != 1 || tree[0].YearName != "2026" || tree[0].Months[0].MonthName != "10月" {
		t.Fatal("publication date grouping failed")
	}
}
