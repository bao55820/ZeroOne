package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/webutil"
	"zeroone/service"

	"github.com/gin-gonic/gin"
)

type UserController struct{ emailService *service.EmailService }

func NewUserController(emailService *service.EmailService) *UserController {
	return &UserController{emailService: emailService}
}

func (u *UserController) PasswordPage(c *gin.Context) {
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	email := ""
	if admin.HasEmail() {
		email = service.MaskEmail(*admin.Email)
	}
	c.HTML(http.StatusOK, "password.html", gin.H{
		"active": "sys_basic", "username": admin.LoginAccount(),
		"email": email, "bound": admin.HasEmail(), "verified": admin.HasVerifiedEmail(),
		"emailValue": admin.Email, "mailReady": u.emailService.Ready(),
	})
}

type bindEmailRequest struct {
	Email        string `json:"email"`
	Password     string `json:"current_password"`
	Code         string `json:"code"`
	ConfirmEmail string `json:"confirm_email"`
}

func (u *UserController) SetLoginEmail(c *gin.Context) {
	var req bindEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数格式错误")
		return
	}
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	finishCredentialChange(c, u.emailService.SetLoginEmail(admin, req.Email, req.ConfirmEmail, req.Password))
}

func (u *UserController) SendEmailCode(c *gin.Context) {
	var req bindEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数格式错误")
		return
	}
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	err := u.emailService.SendBindCode(c.Request.Context(), admin, req.Email, req.Password, c.ClientIP())
	if err != nil {
		accountError(c, err)
		return
	}
	webutil.SuccessMsg(c, "验证码已发送，10 分钟内有效")
}

func (u *UserController) EmailCooldown(c *gin.Context) {
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	data, err := u.emailService.Cooldown(c.ClientIP(), "bind", admin.ID)
	if err != nil {
		accountError(c, err)
		return
	}
	webutil.Success(c, data)
}

func (u *UserController) BindEmail(c *gin.Context) {
	var req bindEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数格式错误")
		return
	}
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	err := u.emailService.BindEmail(admin, req.Email, req.Password, req.Code, c.ClientIP())
	if err != nil {
		accountError(c, err)
		return
	}
	action := "验证登录邮箱"
	if admin.HasVerifiedEmail() {
		action = "更换登录邮箱"
	}
	status := u.emailService.NotifyCredentialChange(c.Request.Context(), admin, action, strings.ToLower(strings.TrimSpace(req.Email)))
	finishCredentialChange(c, nil, status)
}

func (u *UserController) ChangePassword(c *gin.Context) {
	var req struct {
		Old string `json:"old_password"`
		New string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数格式错误")
		return
	}
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	if err := service.NewAdminService(db.DB).ChangePassword(admin, req.Old, req.New); err != nil {
		accountError(c, err)
		return
	}
	status := u.emailService.NotifyCredentialChange(c.Request.Context(), admin, "修改登录密码", "")
	finishCredentialChange(c, nil, status)
}

func (u *UserController) LoginActivity(c *gin.Context) {
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err != nil || offset < 0 || offset > 10000 {
		webutil.Fail(c, 400, "分页参数无效")
		return
	}
	token := strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
	if token == "" {
		token, _ = c.Cookie("admin_token")
	}
	rows, more, err := service.NewLoginSecurityService(db.DB).Recent(admin, token, offset)
	if err != nil {
		webutil.Fail(c, 503, "登录记录暂不可用，请稍后重试")
		return
	}
	c.Header("Cache-Control", "no-store")
	webutil.Success(c, gin.H{"items": rows, "has_more": more})
}

func (u *UserController) LogoutAll(c *gin.Context) {
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	// 已登录状态与明确确认即可执行，不要求再次输入密码。
	finishCredentialChange(c, service.NewAdminService(db.DB).LogoutAll(admin))
}

func currentAdmin(c *gin.Context) (*model.Admin, bool) {
	value, _ := c.Get("admin")
	admin, ok := value.(*model.Admin)
	if !ok || admin == nil {
		webutil.Fail(c, http.StatusUnauthorized, "请重新登录")
		return nil, false
	}
	return admin, true
}

func finishCredentialChange(c *gin.Context, err error, notification ...string) {
	if err != nil {
		accountError(c, err)
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: "admin_token", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: c.Request.TLS != nil, SameSite: http.SameSiteLaxMode})
	status := "not_applicable"
	if len(notification) > 0 {
		status = notification[0]
	}
	c.JSON(200, gin.H{"code": 200, "msg": "修改成功，请重新登录", "notification": status})
}

func accountError(c *gin.Context, err error) {
	var limited *service.EmailThrottleError
	if errors.As(err, &limited) {
		c.Header("Retry-After", strconv.Itoa(limited.RetryAfter))
		c.JSON(http.StatusTooManyRequests, gin.H{"code": 429, "msg": err.Error(), "retry_after": limited.RetryAfter, "retry_scope": limited.Scope, "code_invalid": limited.InvalidCode})
		return
	}
	code := http.StatusBadRequest
	if errors.Is(err, service.ErrAdminSessionExpired) {
		code = http.StatusUnauthorized
	}
	if errors.Is(err, service.ErrEmailRateLimited) {
		code = http.StatusTooManyRequests
	}
	if errors.Is(err, service.ErrMailUnavailable) || errors.Is(err, service.ErrEmailSendFailed) {
		code = http.StatusServiceUnavailable
	}
	if errors.Is(err, service.ErrEmailSendFailed) {
		c.Header("Retry-After", "60")
		c.JSON(code, gin.H{"code": code, "msg": err.Error(), "retry_after": 60, "retry_scope": "send"})
		return
	}
	webutil.Fail(c, code, err.Error())
}
