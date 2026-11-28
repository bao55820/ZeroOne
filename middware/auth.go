package middleware

import (
	"errors"
	"net/http"
	"strings"
	"zeroone/db"
	logger "zeroone/pkg/logger"
	"zeroone/pkg/util"
	"zeroone/service"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func JWT() gin.HandlerFunc {
	return func(c *gin.Context) {
		var token string

		// 1. 优先从 Header 获取并裁剪 "Bearer " 前缀
		authHeader := c.GetHeader("Authorization")
		if authHeader != "" && strings.HasPrefix(authHeader, "Bearer ") {
			token = authHeader[7:] // 截取 "Bearer " 后的真正 Token
		}

		// 2. 如果 Header 为空，尝试从名为 "admin_token" 的 Cookie 获取
		if token == "" {
			if cookieToken, err := c.Cookie("admin_token"); err == nil {
				token = cookieToken
			}
		}

		if token == "" {
			handleUnauthorized(c, "请先登录")
			return
		}

		// 3. 解析 Token
		claims, err := util.ParseToken(token)
		if err != nil {
			if errors.Is(err, jwt.ErrTokenExpired) {
				handleUnauthorized(c, "登录已过期，请重新登录")
			} else {
				handleUnauthorized(c, "无效的登录凭证")
			}
			return
		}

		admin, err := service.NewAdminService(db.DB).ValidateSession(claims)
		if err != nil {
			handleUnauthorized(c, "登录已失效，请重新登录")
			return
		}
		c.Set("admin", admin)
		c.Set("admin_id", admin.ID)
		c.Set("username", admin.LoginAccount())
		c.Next()
	}
}

func handleUnauthorized(c *gin.Context, msg string) {
	// 如果是 API 请求，返回 JSON；如果是页面跳转，返回 JS 脚本重定向
	logger.Operationf("鉴权失败 path=%s ip=%s msg=%s", c.Request.URL.RequestURI(), c.ClientIP(), msg)
	if strings.Contains(c.Request.URL.Path, "/api/") {
		c.JSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": msg})
	} else {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.String(http.StatusUnauthorized, `<script>alert("`+msg+`");window.location.href="/admin/login";</script>`)
	}
	c.Abort()
}
