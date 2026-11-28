package admin

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zeroone/db"
	middleware "zeroone/middware"
	"zeroone/model"
	setting "zeroone/pkg/settings"
	"zeroone/pkg/testutil"
	"zeroone/pkg/util"
	"zeroone/service"
	"zeroone/utils"

	"github.com/gin-gonic/gin"
)

func TestRuntimeSettingsAuthenticationAndSave(t *testing.T) {
	testDB := testutil.AdminDB(t)
	oldDB, oldPath := db.DB, setting.RuntimePath
	db.DB, setting.RuntimePath = testDB, filepath.Join(t.TempDir(), ".runtime.json")
	t.Cleanup(func() { db.DB, setting.RuntimePath = oldDB, oldPath })
	account := model.Admin{Username: "runtime-admin", Status: 1, PasswordHash: utils.HashPassword("current-secret")}
	if err := testDB.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	token, err := util.GenerateToken(account.ID, account.Username)
	if err != nil {
		t.Fatal(err)
	}
	ctrl := NewRuntimeSettingsController(service.NewRuntimeSettingsService(testDB), service.NewEmailService(testDB))
	engine := gin.New()
	group := engine.Group("/admin/api/runtime", middleware.JWT())
	group.GET("/settings", ctrl.Get)
	group.PUT("/mysql", ctrl.MySQL)
	group.POST("/mysql/test", ctrl.MySQL)
	group.POST("/nginx", ctrl.Nginx)
	request := func(method, path string, body any, authenticated bool) *httptest.ResponseRecorder {
		data, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/admin/api/runtime/"+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if authenticated {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}
	if rec := request("GET", "settings", nil, false); rec.Code != 401 {
		t.Fatal("runtime view is public")
	}
	config := *setting.MySQLSetting
	payload := map[string]any{"host": config.Host, "port": config.Port, "user": config.User,
		"dbname": config.DBName, "password": "", "current_password": "wrong"}
	if rec := request("PUT", "mysql", payload, true); rec.Code != 400 {
		t.Fatal("wrong password saved runtime config")
	}
	if _, err := os.Stat(setting.RuntimePath); !os.IsNotExist(err) {
		t.Fatal("authorization failure wrote config")
	}
	payload["current_password"] = "current-secret"
	if rec := request("POST", "mysql/test", payload, true); rec.Code != 200 {
		t.Fatal("connection-only test failed")
	}
	if _, err := os.Stat(setting.RuntimePath); !os.IsNotExist(err) {
		t.Fatal("test wrote config")
	}
	if rec := request("PUT", "mysql", payload, true); rec.Code != 200 {
		t.Fatal("tested runtime save failed")
	}
	stored, err := setting.ReadRuntime(setting.RuntimePath)
	if err != nil || stored.MySQL == nil || *stored.MySQL != config {
		t.Fatal("saved connection differed from tested connection")
	}
	if rec := request("GET", "settings", nil, true); rec.Code != 200 ||
		(config.Password != "" && strings.Contains(rec.Body.String(), config.Password)) {
		t.Fatal("view failed or exposed password")
	}
	nginx := map[string]any{"domain": "blog.example.com", "port": 8081, "upload_mb": 20}
	if rec := request("POST", "nginx", nginx, false); rec.Code != 401 {
		t.Fatal("Nginx generation allowed anonymous access")
	}
	nginx["domain"] = "example.com; include x;"
	if rec := request("POST", "nginx", nginx, true); rec.Code != 400 {
		t.Fatal("Nginx accepted directive injection")
	}
	nginx["domain"] = "blog.example.com"
	if rec := request("POST", "nginx", nginx, true); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"filename":"zeroone.conf"`) || !strings.Contains(rec.Body.String(), "/etc/nginx/conf.d/zeroone.conf") {
		t.Fatal("Nginx generation without a current password failed")
	}
	stored, err = setting.ReadRuntime(setting.RuntimePath)
	if err != nil || stored.Nginx == nil || *stored.MySQL != config {
		t.Fatal("Nginx generation lost MySQL configuration")
	}
}

func TestBackupUsesLiveMySQLAndCustomPort(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	previous := *setting.MySQLSetting
	t.Cleanup(func() { *setting.MySQLSetting = previous })
	*setting.MySQLSetting = setting.MySQLConf{Host: "live.example.com", Port: 3310, User: "live_user", Password: "", DBName: "live_db"}
	t.Setenv("MYSQL_HOST", "wrong.example.com")
	t.Setenv("MYSQL_DBNAME", "wrong_db")
	t.Setenv("MYSQL_PWD", "wrong-secret")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > args.txt\nprintf '%s' \"$MYSQL_PWD\" > password.txt\nprintf '%s\\n' '-- fixture SQL'\n"
	if err := os.WriteFile(filepath.Join(root, "mysqldump"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctrl := NewBackupController()
	engine := gin.New()
	engine.POST("/backup", ctrl.Create)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest("POST", "/backup", nil))
	if !strings.Contains(rec.Body.String(), `"code":200`) {
		t.Fatal("backup failed")
	}
	args, err := os.ReadFile("args.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "--port=3310") || !strings.Contains(string(args), "--host=live.example.com") ||
		!strings.Contains(string(args), "live_db") || strings.Contains(string(args), "wrong") {
		t.Fatal("backup used a stale connection or omitted port")
	}
	password, err := os.ReadFile("password.txt")
	if err != nil || len(password) != 0 {
		t.Fatal("backup inherited password instead of active empty password")
	}
}
