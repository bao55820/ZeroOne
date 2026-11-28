package admin

/*
AuthController 处理登录、退出登录、获取用户信息等认证相关操作
*/
import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"zeroone/db"
	"zeroone/model"
	logger "zeroone/pkg/logger"
	"zeroone/pkg/webutil"
	"zeroone/service"

	"github.com/dchest/captcha"
	"github.com/gin-gonic/gin"
)

const (
	adminCaptchaCookieName = "admin_captcha_id"
	adminCaptchaMaxAge     = 5 * 60
	adminCaptchaLength     = 5
)

type AuthController struct {
	adminService *service.AdminService
	emailService *service.EmailService
}

func NewAuthController(as *service.AdminService, emailService *service.EmailService) *AuthController {
	return &AuthController{adminService: as, emailService: emailService}
}

// Login 登录页面
func (c *AuthController) Login(ctx *gin.Context) {
	ctx.HTML(http.StatusOK, "admin/login.html", gin.H{"recover": false, "emailLogin": c.adminService.EmailLoginEnabled()})
}

func (c *AuthController) Recover(ctx *gin.Context) {
	ctx.HTML(http.StatusOK, "admin/login.html", gin.H{"recover": true, "mailReady": c.emailService.Ready()})
}

func (c *AuthController) RecoveryCooldown(ctx *gin.Context) {
	ctx.Header("Cache-Control", "no-store")
	data, err := c.emailService.Cooldown(ctx.ClientIP(), "reset", 0)
	if err != nil {
		accountError(ctx, err)
		return
	}
	webutil.Success(ctx, data)
}

func (c *AuthController) SendRecoveryCode(ctx *gin.Context) {
	var req struct {
		Email   string `json:"email"`
		Captcha string `json:"captcha"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		webutil.Fail(ctx, 400, "参数格式错误")
		return
	}
	// 校验图形验证码后，再检查邮箱是否可用于找回。
	if err := c.emailService.CheckRecoveryRetry(ctx.ClientIP()); err != nil {
		accountError(ctx, err)
		return
	}
	if err := c.emailService.TakeRateLimit(ctx.ClientIP(), "reset-request", 30); err != nil {
		accountError(ctx, err)
		return
	}
	captchaID, err := ctx.Cookie(adminCaptchaCookieName)
	setAdminCaptchaCookie(ctx, "", -1)
	if err != nil || captchaID == "" || !captcha.VerifyString(captchaID, strings.TrimSpace(req.Captcha)) {
		accountError(ctx, c.emailService.RecoveryFailure(ctx.ClientIP(), service.ErrGraphicCaptchaInvalid))
		return
	}
	if err := c.emailService.SendResetCode(ctx.Request.Context(), req.Email, ctx.ClientIP()); err != nil {
		accountError(ctx, err)
		return
	}
	webutil.SuccessMsg(ctx, "验证码已发送至登录邮箱，请检查收件箱和垃圾邮件")
}

func (c *AuthController) ResetPassword(ctx *gin.Context) {
	var req struct {
		Email    string `json:"email"`
		Code     string `json:"code"`
		Password string `json:"new_password"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		webutil.Fail(ctx, 400, "参数格式错误")
		return
	}
	if err := c.emailService.ResetPassword(req.Email, req.Code, req.Password, ctx.ClientIP()); err != nil {
		accountError(ctx, err)
		return
	}
	setAdminTokenCookie(ctx, "", -1)
	var admin model.Admin
	_ = db.DB.Where("email = ?", strings.ToLower(strings.TrimSpace(req.Email))).First(&admin).Error
	status := c.emailService.NotifyCredentialChange(ctx.Request.Context(), &admin, "重置登录密码", "")
	ctx.JSON(200, gin.H{"code": 200, "msg": "密码已重置，请使用邮箱和新密码登录", "notification": status})
}

// Captcha 生成图形验证码
func (c *AuthController) Captcha(ctx *gin.Context) {
	captchaID := captcha.NewLen(adminCaptchaLength)
	setAdminCaptchaCookie(ctx, captchaID, adminCaptchaMaxAge)

	ctx.Header("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	ctx.Header("Pragma", "no-cache")
	ctx.Header("Expires", "0")
	ctx.Header("Content-Type", "image/png")

	if err := captcha.WriteImage(ctx.Writer, captchaID, 160, 50); err != nil {
		ctx.Status(http.StatusInternalServerError)
	}
}

// DoLogin 执行登录
func (c *AuthController) DoLogin(ctx *gin.Context) {
	var req model.LoginReq
	if err := ctx.ShouldBind(&req); err != nil {
		logger.Operationf("后台登录请求参数错误 ip=%s err=%v", ctx.ClientIP(), err)
		ctx.JSON(400, gin.H{"msg": "数据格式不正确"})
		return
	}
	if len(req.Username) > 254 || len(req.Password) > 72 {
		ctx.JSON(400, gin.H{"msg": "账号或密码格式不正确"})
		return
	}
	security := service.NewLoginSecurityService(db.DB)
	if err := security.Check(req.Username, ctx.ClientIP()); err != nil {
		loginProtectionError(ctx, err)
		return
	}
	fail := func(reason, message string, status int) {
		if err := security.Failure(req.Username, ctx.ClientIP(), ctx.Request.UserAgent(), reason); err != nil {
			loginProtectionError(ctx, err)
			return
		}
		ctx.JSON(status, gin.H{"msg": message})
	}

	captchaID, err := ctx.Cookie(adminCaptchaCookieName)
	if err != nil || captchaID == "" {
		logger.Operationf("后台登录验证码过期 username=%s ip=%s", req.Username, ctx.ClientIP())
		fail("验证码已过期", "验证码已过期，请刷新后重试", 400)
		return
	}

	if !captcha.VerifyString(captchaID, strings.TrimSpace(req.Captcha)) {
		logger.Operationf("后台登录验证码错误 username=%s ip=%s", req.Username, ctx.ClientIP())
		setAdminCaptchaCookie(ctx, "", -1)
		fail("验证码错误", "验证码错误，请重新输入", 400)
		return
	}

	setAdminCaptchaCookie(ctx, "", -1)
	token, err := c.adminService.Login(req)
	if err != nil {
		logger.Operationf("后台登录失败 username=%s ip=%s err=%v", req.Username, ctx.ClientIP(), err)
		fail("账号或密码错误", "账号或密码错误", 401)
		return
	}
	if err := security.Success(req.Username, ctx.ClientIP(), ctx.Request.UserAgent(), token); err != nil {
		ctx.JSON(503, gin.H{"msg": "登录记录暂不可用，请稍后重试"})
		return
	}

	setAdminTokenCookie(ctx, token, 86400)
	logger.Operationf("后台登录成功 username=%s ip=%s", req.Username, ctx.ClientIP())
	ctx.JSON(200, gin.H{"code": 200, "token": token, "msg": "登录成功"})
}

func loginProtectionError(ctx *gin.Context, err error) {
	var limited *service.LoginThrottleError
	if errors.As(err, &limited) {
		ctx.Header("Retry-After", strconv.Itoa(limited.RetryAfter))
		ctx.JSON(429, gin.H{"code": 429, "msg": err.Error(), "retry_after": limited.RetryAfter})
		return
	}
	ctx.JSON(503, gin.H{"code": 503, "msg": err.Error()})
}

// ClearCache only clears browser caches; storage, cookies and server-side
// verification limits must survive this action.
func (c *AuthController) ClearCache(ctx *gin.Context) {
	ctx.Header("Clear-Site-Data", `"cache"`)
	ctx.Header("Cache-Control", "no-store")
	username, _ := ctx.Get("username")
	logger.Operationf("后台清理浏览器缓存 username=%v ip=%s", username, ctx.ClientIP())
	webutil.SuccessMsg(ctx, "缓存清理请求已完成")
}

// Logout 退出登录
func (c *AuthController) Logout(ctx *gin.Context) {
	username, _ := ctx.Get("username")
	setAdminTokenCookie(ctx, "", -1)
	logger.Operationf("后台退出登录 username=%v ip=%s", username, ctx.ClientIP())
	ctx.JSON(200, gin.H{"code": 200, "msg": "退出成功"})
}

// GetInfo 获取当前登录用户信息
func (c *AuthController) GetInfo(ctx *gin.Context) {
	username, _ := ctx.Get("username")
	ctx.JSON(200, gin.H{"code": 200, "data": gin.H{"username": username}})
}

func setAdminTokenCookie(ctx *gin.Context, value string, maxAge int) {
	http.SetCookie(ctx.Writer, &http.Cookie{
		Name:     "admin_token",
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   ctx.Request.TLS != nil,
		SameSite: http.SameSiteLaxMode,
	})
}

func setAdminCaptchaCookie(ctx *gin.Context, value string, maxAge int) {
	expiresAt := time.Now().Add(time.Duration(maxAge) * time.Second)
	if maxAge < 0 {
		expiresAt = time.Unix(0, 0)
	}

	http.SetCookie(ctx.Writer, &http.Cookie{
		Name:     adminCaptchaCookieName,
		Value:    value,
		Path:     "/admin",
		MaxAge:   maxAge,
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   ctx.Request.TLS != nil,
		SameSite: http.SameSiteLaxMode,
	})
}
