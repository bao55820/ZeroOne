package admin

import (
	"net/http"
	"zeroone/model"
	setting "zeroone/pkg/settings"
	"zeroone/pkg/webutil"
	"zeroone/service"
	"zeroone/utils"

	"github.com/gin-gonic/gin"
)

type RuntimeSettingsController struct {
	settings *service.RuntimeSettingsService
	email    *service.EmailService
}

func NewRuntimeSettingsController(settings *service.RuntimeSettingsService, email *service.EmailService) *RuntimeSettingsController {
	return &RuntimeSettingsController{settings: settings, email: email}
}

func (r *RuntimeSettingsController) Page(c *gin.Context) {
	if _, ok := currentAdmin(c); !ok {
		return
	}
	siteSetting, _ := model.GetSetting()
	c.HTML(http.StatusOK, "runtime_page.html", gin.H{"setting": siteSetting, "active": "sys_runtime"})
}

func (r *RuntimeSettingsController) Get(c *gin.Context) {
	view, err := r.settings.View(c.Request.Context())
	if err != nil {
		webutil.Fail(c, 500, err.Error())
		return
	}
	webutil.Success(c, view)
}

func (r *RuntimeSettingsController) authorize(c *gin.Context, password string) bool {
	admin, ok := currentAdmin(c)
	if !ok {
		return false
	}
	if !utils.CheckPassword(password, admin.PasswordHash) {
		webutil.Fail(c, 400, "当前登录密码错误")
		return false
	}
	if err := r.email.TakeRateLimit(c.ClientIP(), "runtime-settings", 10); err != nil {
		accountError(c, err)
		return false
	}
	return true
}

func (r *RuntimeSettingsController) MySQL(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var req struct {
		setting.MySQLConf
		CurrentPassword string `json:"current_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数格式错误")
		return
	}
	if !r.authorize(c, req.CurrentPassword) {
		return
	}
	var err error
	if c.Request.Method == "PUT" {
		err = r.settings.Save(c.Request.Context(), req.MySQLConf)
	} else {
		err = r.settings.Test(c.Request.Context(), req.MySQLConf)
	}
	if err != nil {
		webutil.Fail(c, 400, err.Error())
		return
	}
	if c.Request.Method == "PUT" {
		webutil.SuccessMsg(c, "MySQL 配置已保存，重启应用后生效；当前连接保持不变")
	} else {
		webutil.SuccessMsg(c, "MySQL 连接测试通过，尚未保存配置")
	}
}

func (r *RuntimeSettingsController) Nginx(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var req struct {
		setting.NginxConf
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数格式错误")
		return
	}
	if _, ok := currentAdmin(c); !ok {
		return
	}
	if err := r.email.TakeRateLimit(c.ClientIP(), "runtime-nginx", 10); err != nil {
		accountError(c, err)
		return
	}
	content, err := r.settings.GenerateNginx(req.NginxConf)
	if err != nil {
		webutil.Fail(c, 400, err.Error())
		return
	}
	webutil.Success(c, gin.H{"content": content, "filename": setting.NginxConfigFilename})
}
