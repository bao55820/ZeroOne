package admin

import (
	"bytes"
	"net/http/httptest"
	"strings"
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

func TestDirectEmailAndMailSettingsRequirePassword(t *testing.T) {
	testDB := testutil.AdminDB(t)
	previous := db.DB
	db.DB = testDB
	t.Cleanup(func() { db.DB = previous })
	t.Setenv("JWT_SECRET", "direct-email-http-test")
	t.Setenv("SMTP_HOST", "")
	t.Setenv("MAIL_CONFIG_KEY", "")
	if err := util.InitJWTSecret(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	admin := model.Admin{Username: "admin", Status: 1, PasswordHash: utils.HashPassword("old-password")}
	if err := testDB.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	token, err := util.GenerateToken(admin.ID, admin.Username)
	if err != nil {
		t.Fatal(err)
	}
	email := service.NewEmailService(testDB)
	ctrl := NewMailSettingsController(service.NewMailSettingsService(testDB), email)
	r := gin.New()
	group := r.Group("/admin/api", middleware.JWT())
	group.PUT("/mail/settings", ctrl.Save)
	group.GET("/mail/settings", ctrl.Get)
	group.POST("/account/email/set", NewUserController(email).SetLoginEmail)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	body := `{"enabled":true,"host":"smtp.example.com","port":"465","mode":"tls","username":"sender@example.com","from":"sender@example.com","password":"smtp-auth-secret","current_password":"wrong"}`
	if rec := request("PUT", "/admin/api/mail/settings", body); rec.Code != 400 {
		t.Fatal("wrong password changed SMTP settings")
	}
	body = strings.Replace(body, `"current_password":"wrong"`, `"current_password":"old-password"`, 1)
	if rec := request("PUT", "/admin/api/mail/settings", body); rec.Code != 200 {
		t.Fatalf("SMTP save failed: %s", rec.Body.String())
	}
	rec := request("GET", "/admin/api/mail/settings", "")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "smtp-auth-secret") || !strings.Contains(rec.Body.String(), `"has_password":true`) {
		t.Fatal("SMTP read leaked secret or failed")
	}
	if rec := request("POST", "/admin/api/account/email/set", `{"email":"owner@example.com","confirm_email":"owner@example.com","current_password":"old-password"}`); rec.Code != 400 {
		t.Fatal("direct email setup bypassed configured SMTP")
	}
	if rec := request("PUT", "/admin/api/mail/settings", `{"enabled":false,"current_password":"old-password"}`); rec.Code != 200 {
		t.Fatal("disable SMTP failed")
	}
	if rec := request("POST", "/admin/api/account/email/set", `{"email":"owner@example.com","confirm_email":"owner@example.com","current_password":"wrong"}`); rec.Code != 400 {
		t.Fatal("direct email setup allowed wrong password")
	}
	if rec := request("POST", "/admin/api/account/email/set", `{"email":"owner@example.com","confirm_email":"owner@example.com","current_password":"old-password"}`); rec.Code != 200 {
		t.Fatalf("direct email setup failed: %s", rec.Body.String())
	}
	if rec := request("GET", "/admin/api/mail/settings", ""); rec.Code != 401 {
		t.Fatal("direct email setup did not revoke sessions")
	}
	testDB.First(&admin, admin.ID)
	if !admin.HasEmail() || admin.HasVerifiedEmail() {
		t.Fatal("direct email setup incorrectly verified mailbox")
	}
}
