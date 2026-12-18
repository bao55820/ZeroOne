package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"zeroone/db"
	"zeroone/pkg/testutil"

	"github.com/gin-gonic/gin"
)

func TestDashboardStatsDistinguishesCountsFromQueryFailure(t *testing.T) {
	database := testutil.AdminDB(t)
	for _, query := range []string{
		`CREATE TEMPORARY TABLE articles (status INT, read_count INT, deleted_at DATETIME NULL)`,
		`INSERT INTO articles VALUES (1, 5, NULL), (1, 2, NULL), (0, 0, NULL), (1, 99, NOW())`,
		`CREATE TEMPORARY TABLE categories (nav_id INT, deleted_at DATETIME NULL)`,
		`INSERT INTO categories VALUES (1, NULL), (0, NULL), (1, NOW())`,
	} {
		if err := database.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	previous := db.DB
	db.DB = database
	t.Cleanup(func() { db.DB = previous })
	router := gin.New()
	router.GET("/stats", NewDashboardController().Stats)
	request := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
		return rec
	}
	rec := request()
	var stats dashboardStats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	want := dashboardStats{TotalArticles: 2, TotalViews: 7, DraftArticles: 1, TotalColumns: 1}
	if rec.Code != http.StatusOK || stats != want {
		t.Fatalf("status=%d stats=%+v; want status=200 stats=%+v", rec.Code, stats, want)
	}

	if err := database.Exec("ALTER TABLE articles DROP COLUMN read_count").Error; err != nil {
		t.Fatal(err)
	}
	rec = request()
	var failure struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusServiceUnavailable || failure.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
