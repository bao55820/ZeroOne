package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

type accountTestMailer struct {
	code  string
	sends int
}

func (m *accountTestMailer) Ready() bool { return true }
func (m *accountTestMailer) SendCode(_ context.Context, _, _, code string) error {
	m.code = code
	m.sends++
	return nil
}

func TestEmailAccountHTTPFlow(t *testing.T) {
	testDB := testutil.AdminDB(t)
	oldDB := db.DB
	db.DB = testDB
	t.Cleanup(func() { db.DB = oldDB })
	t.Setenv("JWT_SECRET", "email-http-test-secret")
	if err := util.InitJWTSecret(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	store := captcha.NewMemoryStore(100, 5*time.Minute)
	captcha.SetCustomStore(store)
	t.Cleanup(func() { captcha.SetCustomStore(captcha.NewMemoryStore(100, 10*time.Minute)) })
	admin := model.Admin{Username: "admin", PasswordHash: utils.HashPassword("old-password"), Status: 1}
	if err := testDB.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	token, err := util.GenerateToken(admin.ID, admin.Username)
	if err != nil {
		t.Fatal(err)
	}
	mailer := &accountTestMailer{}
	emailSvc := service.NewEmailServiceWithMailer(testDB, mailer)
	auth := NewAuthController(service.NewAdminService(testDB), emailSvc)
	user := NewUserController(emailSvc)
	r := gin.New()
	r.POST("/admin/api/account/recovery/code", auth.SendRecoveryCode)
	r.POST("/admin/api/account/recovery/reset", auth.ResetPassword)
	r.GET("/admin/api/account/recovery/cooldown", auth.RecoveryCooldown)
	r.POST("/admin/doLogin", auth.DoLogin)
	group := r.Group("/admin/api", middleware.JWT())
	group.POST("/account/email/code", user.SendEmailCode)
	group.POST("/account/email/bind", user.BindEmail)
	group.GET("/account/email/cooldown", user.EmailCooldown)
	group.GET("/info", auth.GetInfo)
	group.POST("/cache/clear", auth.ClearCache)
	request := func(method, path, body, token, captchaAnswer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if captchaAnswer != "" {
			store.Set("http-test-captcha", []byte{1, 2, 3, 4, 5})
			req.AddCookie(&http.Cookie{Name: adminCaptchaCookieName, Value: "http-test-captcha"})
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	if rec := request("POST", "/admin/api/cache/clear", "", "", ""); rec.Code != 401 || rec.Header().Get("Clear-Site-Data") != "" {
		t.Fatal("anonymous request can clear caches")
	}
	cleared := request("POST", "/admin/api/cache/clear", "", token, "")
	if cleared.Code != 200 || cleared.Header().Get("Clear-Site-Data") != `"cache"` || cleared.Header().Get("Cache-Control") != "no-store" || len(cleared.Result().Cookies()) != 0 {
		t.Fatal("cache clearing affects account storage or failed", cleared.Body)
	}
	if rec := request("GET", "/admin/api/info", "", token, ""); rec.Code != 200 {
		t.Fatal("clearing caches revoked the login")
	}
	rec := request("POST", "/admin/api/account/email/code", `{"email":"owner@example.com","current_password":"old-password"}`, token, "")
	if rec.Code != 200 || mailer.sends != 1 {
		t.Fatalf("send bind code failed: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), mailer.code) {
		t.Fatal("code leaked through response")
	}
	cooldown := request("GET", "/admin/api/account/email/cooldown", "", token, "")
	if cooldown.Code != 200 || !strings.Contains(cooldown.Body.String(), "send_retry_after") {
		t.Fatal("bind cooldown endpoint unavailable")
	}
	limited := request("POST", "/admin/api/account/email/code", `{"email":"other@example.com","current_password":"old-password"}`, token, "")
	if limited.Code != 429 || limited.Header().Get("Retry-After") == "" || !strings.Contains(limited.Body.String(), `"retry_scope":"send"`) {
		t.Fatal("send cooldown metadata missing")
	}
	rec = request("POST", "/admin/api/account/email/bind", `{"email":"owner@example.com","current_password":"old-password","code":"`+mailer.code+`"}`, token, "")
	if rec.Code != 200 || rec.Result().Cookies()[0].MaxAge != -1 {
		t.Fatalf("binding failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := request("GET", "/admin/api/info", "", token, ""); rec.Code != 401 {
		t.Fatal("binding did not revoke old JWT")
	}
	if rec := request("POST", "/admin/doLogin", `{"username":"admin","password":"old-password","captcha":"12345"}`, "", "12345"); rec.Code != 401 {
		t.Fatal("legacy username accepted")
	}
	rec = request("POST", "/admin/doLogin", `{"username":"owner@example.com","password":"old-password","captcha":"12345"}`, "", "12345")
	if rec.Code != 200 {
		t.Fatalf("email login failed: %s", rec.Body.String())
	}
	var login struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil {
		t.Fatal(err)
	}
	rec = request("GET", "/admin/api/info", "", login.Token, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "owner@example.com") {
		t.Fatal("current account display is wrong")
	}
	if rec := request("POST", "/admin/api/account/recovery/code", `{"email":"owner@example.com","captcha":"bad"}`, "", "bad"); rec.Code != 400 {
		t.Fatal("invalid captcha accepted")
	}
	unknown := request("POST", "/admin/api/account/recovery/code", `{"email":"missing@example.com","captcha":"12345"}`, "", "12345")
	sends := mailer.sends
	known := request("POST", "/admin/api/account/recovery/code", `{"email":"owner@example.com","captcha":"12345"}`, "", "12345")
	if unknown.Code != 400 || !strings.Contains(unknown.Body.String(), "未绑定或未验证") || known.Code != 200 || mailer.sends != sends+1 {
		t.Fatal("recovery did not reject unknown email or send to verified email")
	}
	reset := request("POST", "/admin/api/account/recovery/reset", `{"email":"owner@example.com","code":"`+mailer.code+`","new_password":"new-password"}`, "", "")
	if reset.Code != 200 {
		t.Fatalf("recovery failed: %s", reset.Body.String())
	}
	if rec := request("GET", "/admin/api/info", "", login.Token, ""); rec.Code != 401 {
		t.Fatal("reset did not revoke JWT")
	}
	if rec := request("POST", "/admin/doLogin", `{"username":"owner@example.com","password":"new-password","captcha":"12345"}`, "", "12345"); rec.Code != 200 {
		t.Fatal("reset password login failed")
	}
}

func TestRecoveryCaptchaAndUnknownEmailShareHTTPRetryBlock(t *testing.T) {
	db := testutil.AdminDB(t)
	t.Setenv("JWT_SECRET", "http-retry-secret")
	store := captcha.NewMemoryStore(100, 5*time.Minute)
	captcha.SetCustomStore(store)
	t.Cleanup(func() { captcha.SetCustomStore(captcha.NewMemoryStore(100, 10*time.Minute)) })
	mailer := &accountTestMailer{}
	auth := NewAuthController(service.NewAdminService(db), service.NewEmailServiceWithMailer(db, mailer))
	r := gin.New()
	r.POST("/code", auth.SendRecoveryCode)
	r.GET("/cooldown", auth.RecoveryCooldown)
	for i := 0; i < 6; i++ {
		body := `{"email":"missing@example.com","captcha":"bad"}`
		if i%2 == 1 {
			body = `{"email":"missing@example.com","captcha":"12345"}`
		}
		req := httptest.NewRequest("POST", "/code", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		store.Set("retry-http", []byte{1, 2, 3, 4, 5})
		req.AddCookie(&http.Cookie{Name: adminCaptchaCookieName, Value: "retry-http"})
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if i < 4 && rec.Code != 400 {
			t.Fatalf("early block: %d %s", rec.Code, rec.Body)
		}
		if i >= 4 && (rec.Code != 429 || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), `"retry_after":300`)) {
			t.Fatalf("missing retry block: %d %s", rec.Code, rec.Body)
		}
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/cooldown", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"send_retry_after":300`) || strings.Contains(rec.Body.String(), "missing@example.com") {
		t.Fatal("persisted countdown unavailable or leaks email", rec.Body)
	}
	if mailer.sends != 0 {
		t.Fatal("invalid email sent external mail")
	}
}

func TestAccountTemplatesExposeBindingAndRecoveryStates(t *testing.T) {
	root := filepath.Join("..", "..", "templates", "admin")
	loginSource, err := os.ReadFile(filepath.Join(root, "admin_login.html"))
	if err != nil {
		t.Fatal(err)
	}
	funcs := template.FuncMap{
		"assetPath": func(value string) string { return value },
		"dict": func(values ...any) map[string]any {
			result := map[string]any{}
			for i := 0; i < len(values); i += 2 {
				result[values[i].(string)] = values[i+1]
			}
			return result
		},
	}
	login := template.Must(template.New("root").Funcs(funcs).Parse(string(loginSource)))
	for _, tc := range []struct {
		recover, ready   bool
		contains, absent string
	}{
		{false, false, "忘记密码？", `id="recoveryForm"`},
		{true, true, `id="recoveryForm"`, `id="loginForm"`},
		{true, false, "邮件服务暂不可用", `id="recoveryForm"`},
	} {
		var output bytes.Buffer
		if err := login.ExecuteTemplate(&output, "admin/login.html", map[string]any{"recover": tc.recover, "mailReady": tc.ready}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), tc.contains) || strings.Contains(output.String(), tc.absent) {
			t.Fatal("wrong login/recovery template state")
		}
	}
	securitySource, err := os.ReadFile(filepath.Join(root, "password.html"))
	if err != nil {
		t.Fatal(err)
	}
	security := template.Must(template.New("root").Funcs(funcs).Parse(`{{define "header.html"}}{{end}}{{define "footer.html"}}{{end}}` + string(securitySource)))
	for _, ready := range []bool{false, true} {
		var output bytes.Buffer
		if err := security.ExecuteTemplate(&output, "password.html", map[string]any{"mailReady": ready, "bound": false, "username": "admin"}); err != nil {
			t.Fatal(err)
		}
		html := output.String()
		start := strings.Index(html, `data-open="emailPanel"`)
		if start < 0 {
			t.Fatal("binding action absent")
		}
		buttonAttrs := html[start : start+strings.Index(html[start:], ">")]
		if strings.Contains(buttonAttrs, "disabled") {
			t.Fatal("binding action is disabled without mail configuration")
		}
		if !strings.Contains(html, `id="emailPanel" hidden`) {
			t.Fatal("binding form should initially be collapsed")
		}
	}
	for _, tc := range []struct {
		ready, verified bool
		action, badge   string
	}{
		{false, false, "更换", "未验证"},
		{true, false, "去验证", "未验证"},
		{true, true, "更换", "已验证"},
		{false, true, "配置邮件服务", "已验证"},
	} {
		var output bytes.Buffer
		if err := security.ExecuteTemplate(&output, "password.html", map[string]any{"mailReady": tc.ready, "bound": true, "verified": tc.verified, "email": "o***@example.com", "emailValue": "owner@example.com"}); err != nil {
			t.Fatal(err)
		}
		html := output.String()
		if !strings.Contains(html, ">"+tc.action+"</") || !strings.Contains(html, ">"+tc.badge+"</span>") {
			t.Fatalf("missing email state action=%s badge=%s", tc.action, tc.badge)
		}
		if !tc.ready && !tc.verified && (!strings.Contains(html, `id="bindConfirmEmail"`) || !strings.Contains(html, `id="bindSend" hidden`)) {
			t.Fatal("direct email setup flow missing")
		}
	}
}
