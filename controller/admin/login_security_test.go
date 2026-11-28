package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"zeroone/db"
	middleware "zeroone/middware"
	"zeroone/model"
	"zeroone/pkg/testutil"
	"zeroone/pkg/util"
	"zeroone/service"
	"zeroone/utils"

	"github.com/dchest/captcha"
	"github.com/gin-gonic/gin"
)

type failingNoticeMailer struct{}

func (failingNoticeMailer) Ready() bool                                            { return true }
func (failingNoticeMailer) SendCode(context.Context, string, string, string) error { return nil }
func (failingNoticeMailer) SendSecurityNotice(context.Context, string, string) error {
	return errors.New("unavailable transport")
}

func TestLoginProtectionAndAccountActionsHTTP(t *testing.T) {
	testDB := testutil.AdminDB(t)
	previous := db.DB
	db.DB = testDB
	t.Cleanup(func() { db.DB = previous })
	now, email := time.Now(), "owner@example.com"
	admin := model.Admin{Username: "admin", PasswordHash: utils.HashPassword("old-password"), Status: 1, Email: &email, EmailVerifiedAt: &now}
	if err := testDB.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	mailer := service.NewEmailServiceWithMailer(testDB, failingNoticeMailer{})
	auth, user := NewAuthController(service.NewAdminService(testDB), mailer), NewUserController(mailer)
	r := gin.New()
	r.POST("/admin/doLogin", auth.DoLogin)
	group := r.Group("/admin/api", middleware.JWT())
	group.GET("/account/login-activity", user.LoginActivity)
	group.POST("/account/logout-all", user.LogoutAll)
	group.POST("/change_password", user.ChangePassword)
	store := captcha.NewMemoryStore(100, time.Minute)
	captcha.SetCustomStore(store)
	t.Cleanup(func() { captcha.SetCustomStore(captcha.NewMemoryStore(100, 10*time.Minute)) })
	request := func(method, path, body, token, ip string, withCaptcha bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.RemoteAddr = ip + ":1234"
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if withCaptcha {
			store.Set("security-http-captcha", []byte{1, 2, 3, 4, 5})
			req.AddCookie(&http.Cookie{Name: adminCaptchaCookieName, Value: "security-http-captcha"})
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	for i := 0; i < 5; i++ {
		rec := request("POST", "/admin/doLogin", `{"username":"owner@example.com","password":"wrong","captcha":"12345"}`, "", "192.0.2.1", true)
		want := 401
		if i == 4 {
			want = 429
		}
		if rec.Code != want {
			t.Fatalf("failure %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	rec := request("POST", "/admin/doLogin", `{"username":"owner@example.com","password":"old-password","captcha":"12345"}`, "", "192.0.2.1", true)
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Fatal("blocked login did not include retry")
	}
	rec = request("POST", "/admin/doLogin", `{"username":"owner@example.com","password":"old-password","captcha":"12345"}`, "", "192.0.2.2", true)
	var result struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &result)
	if rec.Code != 200 || result.Token == "" {
		t.Fatalf("other IP blocked: %s", rec.Body.String())
	}
	token := result.Token
	rec = request("GET", "/admin/api/account/login-activity", "", token, "192.0.2.2", false)
	var activity struct {
		Data struct {
			Items []service.LoginEventView `json:"items"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &activity)
	if rec.Code != 200 || len(activity.Data.Items) != 6 || !activity.Data.Items[0].Current {
		t.Fatalf("activity: %s", rec.Body.String())
	}
	rec = request("POST", "/admin/api/change_password", `{"old_password":"old-password","new_password":"a longer password"}`, token, "192.0.2.2", false)
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte(`"notification":"failed"`)) {
		t.Fatalf("notice failure rolled back password: %s", rec.Body.String())
	}
	if rec := request("GET", "/admin/api/account/login-activity", "", token, "192.0.2.2", false); rec.Code != 401 {
		t.Fatal("password change did not invalidate token")
	}
	fresh, err := service.NewAdminService(testDB).Login(model.LoginReq{Username: email, Password: "a longer password"})
	if err != nil {
		t.Fatal(err)
	}
	rec = request("POST", "/admin/api/account/logout-all", `{}`, fresh, "192.0.2.2", false)
	if rec.Code != 200 || len(rec.Result().Cookies()) != 1 || rec.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("logout-all did not clear cookie")
	}
	if rec := request("GET", "/admin/api/account/login-activity", "", fresh, "192.0.2.2", false); rec.Code != 401 {
		t.Fatal("logout-all did not invalidate token")
	}
	if _, err := util.ParseToken(fresh); err != nil {
		t.Fatal(err)
	}
}
