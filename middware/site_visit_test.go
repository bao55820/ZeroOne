package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/testutil"

	"github.com/gin-gonic/gin"
)

func TestVisitsCountOnlySuccessfulPublicPagesAndSurviveInitialization(t *testing.T) {
	database := testutil.AdminDB(t)
	previous := db.DB
	db.DB = database
	t.Cleanup(func() { db.DB = previous })
	if err := database.Exec("CREATE TEMPORARY TABLE site_statistics (id bigint unsigned PRIMARY KEY, visits bigint unsigned NOT NULL DEFAULT 0, started_at datetime(6))").Error; err != nil {
		t.Fatal(err)
	}
	if err := model.InitSiteStatistics(database); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	public := r.Group("/", SiteVisit())
	public.GET("/about", func(c *gin.Context) { c.Data(200, "text/html; charset=utf-8", []byte("<html>about</html>")) })
	public.GET("/home/feed", func(c *gin.Context) { c.Data(200, "text/html", []byte("<article>fragment</article>")) })
	public.GET("/site/stats", func(c *gin.Context) { c.JSON(200, gin.H{}) })
	public.GET("/failed", func(c *gin.Context) { c.Data(500, "text/html", []byte("error")) })
	public.GET("/redirect", func(c *gin.Context) { c.Redirect(302, "/about") })
	r.GET("/admin", func(c *gin.Context) { c.Data(200, "text/html", []byte("admin")) })
	for _, tc := range []struct{ path, agent, purpose string }{
		{"/about", "Mozilla/5.0", ""}, {"/about", "Mozilla/5.0", ""},
		{"/about", "Googlebot", ""}, {"/about", "Mozilla/5.0", "prefetch"},
		{"/home/feed", "", ""}, {"/site/stats", "", ""}, {"/failed", "", ""},
		{"/redirect", "", ""}, {"/admin", "", ""}, {"/missing", "", ""},
	} {
		request := httptest.NewRequest(http.MethodGet, tc.path, nil)
		request.Header.Set("User-Agent", tc.agent)
		request.Header.Set("Sec-Purpose", tc.purpose)
		r.ServeHTTP(httptest.NewRecorder(), request)
	}
	before := model.GetSiteStatistics()
	if before.Visits != 2 {
		t.Fatalf("counted assets, bot, prefetch, redirect or error: %+v", before)
	}
	if err := model.InitSiteStatistics(database); err != nil {
		t.Fatal(err)
	}
	after := model.GetSiteStatistics()
	if after.Visits != before.Visits || !after.StartedAt.Equal(before.StartedAt) {
		t.Fatal("initialization reset existing statistics")
	}
}
