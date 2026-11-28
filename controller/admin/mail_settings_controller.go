package admin

import (
	"zeroone/pkg/webutil"
	"zeroone/service"
	"zeroone/utils"

	"github.com/gin-gonic/gin"
)

type MailSettingsController struct {
	settings *service.MailSettingsService
	email    *service.EmailService
}

func NewMailSettingsController(settings *service.MailSettingsService, email *service.EmailService) *MailSettingsController {
	return &MailSettingsController{settings: settings, email: email}
}
func (m *MailSettingsController) Get(c *gin.Context) {
	view, err := m.settings.View()
	if err != nil {
		webutil.Fail(c, 500, "邮件配置读取失败")
		return
	}
	webutil.Success(c, view)
}
func (m *MailSettingsController) Save(c *gin.Context) {
	var req struct {
		service.MailSettingsInput
		CurrentPassword string `json:"current_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数格式错误")
		return
	}
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	if !utils.CheckPassword(req.CurrentPassword, admin.PasswordHash) {
		webutil.Fail(c, 400, "当前密码错误")
		return
	}
	if err := m.settings.Save(req.MailSettingsInput); err != nil {
		webutil.Fail(c, 400, "邮件配置保存失败："+err.Error())
		return
	}
	webutil.SuccessMsg(c, "邮件配置已保存，立即生效")
}
func (m *MailSettingsController) Test(c *gin.Context) {
	var req struct {
		Email           string                     `json:"email"`
		CurrentPassword string                     `json:"current_password"`
		Config          *service.MailSettingsInput `json:"config"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数格式错误")
		return
	}
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	if !utils.CheckPassword(req.CurrentPassword, admin.PasswordHash) {
		webutil.Fail(c, 400, "当前密码错误")
		return
	}
	if err := m.email.TakeRateLimit(c.ClientIP(), "smtp-test", 10); err != nil {
		accountError(c, err)
		return
	}
	var err error
	if req.Config != nil {
		err = m.settings.SendTestWithConfig(c.Request.Context(), req.Email, *req.Config)
	} else {
		err = m.settings.SendTest(c.Request.Context(), req.Email)
	}
	if err != nil {
		accountError(c, err)
		return
	}
	webutil.SuccessMsg(c, "测试邮件已发送；测试不会保存配置，请检查收件箱")
}
