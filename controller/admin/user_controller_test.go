package admin

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"zeroone/db"
	middleware "zeroone/middware"
	"zeroone/model"
	"zeroone/pkg/testutil"
	"zeroone/pkg/util"
	"zeroone/service"
	"zeroone/utils"

	"github.com/gin-gonic/gin"
)

func TestAccountAPIInvalidatesHeaderAndCookieSessions(t *testing.T) {
	testDB := testutil.AdminDB(t)
	originalDB := db.DB
	db.DB = testDB
	t.Cleanup(func() { db.DB = originalDB })
	t.Setenv("JWT_SECRET", "account-controller-test-secret")
	if err := util.InitJWTSecret(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	admin := model.Admin{Username: "admin", PasswordHash: utils.HashPassword("old-password"), Status: 1}
	if err := testDB.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	token, err := util.GenerateToken(admin.ID, admin.Username)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	group := r.Group("/admin/api", middleware.JWT())
	ctrl := NewUserController(service.NewEmailService(testDB))
	group.POST("/change_password", ctrl.ChangePassword)
	request := func(path, body, token string, cookie bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie {
			req.AddCookie(&http.Cookie{Name: "admin_token", Value: token})
		} else {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	bad := request("/admin/api/change_password", `{"old_password":"wrong","new_password":"new-password"}`, token, false)
	if bad.Code != 400 {
		t.Fatalf("wrong password status: %d", bad.Code)
	}
	success := request("/admin/api/change_password", `{"old_password":"old-password","new_password":"new-password"}`, token, true)
	if success.Code != 200 || len(success.Result().Cookies()) != 1 || success.Result().Cookies()[0].MaxAge != -1 {
		t.Fatalf("password update did not clear cookie: %d", success.Code)
	}
	for _, cookie := range []bool{false, true} {
		rec := request("/admin/api/change_password", `{"old_password":"old-password","new_password":"new-password"}`, token, cookie)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("old credential accepted: %d", rec.Code)
		}
	}
	fresh, err := util.GenerateTokenWithVersion(admin.ID, "admin", 1)
	if err != nil {
		t.Fatal(err)
	}
	if rec := request("/admin/api/change_password", `{"old_password":"new-password","new_password":"third-password"}`, fresh, false); rec.Code != 200 {
		t.Fatalf("password change failed: %d", rec.Code)
	}
	if rec := request("/admin/api/change_password", `{"old_password":"third-password","new_password":"fourth-password"}`, fresh, true); rec.Code != 401 {
		t.Fatalf("password change did not invalidate cookie: %d", rec.Code)
	}
}
