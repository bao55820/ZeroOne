package router

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"zeroone/pkg/logger"

	"github.com/gin-gonic/gin"
)

func TestAdminRoutesKeepLoginProtectionWithoutActivation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	if err := logger.Setup(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	AdminRouter(r)
	for _, route := range r.Routes() {
		switch route.Path {
		case "/admin/system/activate", "/api/system/activate", "/api/system/machine-id":
			t.Fatalf("activation route still registered: %s", route.Path)
		}
	}
	for _, path := range []string{"/admin/api/info", "/api/v1/admin/memos", "/admin/api/runtime/settings", "/admin/system/runtime", "/admin/tree", "/admin/classifications", "/admin/api/articles/home-pins"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 401 {
			t.Fatalf("%s: expected login rejection, got %d", path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/admin/api/articles/home-pins/move", nil))
	if w.Code != 401 {
		t.Fatalf("home pin move: expected login rejection, got %d", w.Code)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/admin/api/runtime/missing", nil))
	var response struct {
		Code int `json:"code"`
	}
	if w.Code != 404 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Code != 404 {
		t.Fatal("missing API route returned a page instead of JSON")
	}
}
