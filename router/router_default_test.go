package router

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestVisitorPagesRetired(t *testing.T) {
	r := gin.New()
	DefaultRouter(r)
	for _, path := range []string{"/user/login", "/user/register", "/api/v1/user/login", "/api/v1/user/register"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s %s returned %d", method, path, rec.Code)
			}
		}
	}
}

func TestEncodedNameReachesHandlerUnchanged(t *testing.T) {
	r := gin.New()
	DefaultRouter(r)
	r.GET("/encoding-probe/:name", func(c *gin.Context) { c.String(http.StatusOK, c.Param("name")) })
	for _, name := range []string{"Go 语言", "C++ & Go", "Go/HTTP", "100% ? #", "Go %2F 入门"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/encoding-probe/"+url.PathEscape(name), nil))
		if rec.Code != http.StatusOK || rec.Body.String() != name {
			t.Fatalf("name %q: status=%d received=%q", name, rec.Code, rec.Body.String())
		}
	}
}
