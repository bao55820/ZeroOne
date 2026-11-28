package middleware

import (
	"strings"
	"time"
	applog "zeroone/pkg/logger"

	"github.com/gin-gonic/gin"
)

func AccessLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		query := c.Request.URL.RawQuery

		c.Next()

		if query != "" {
			path += "?" + query
		}

		applog.Accessf("status=%d method=%s path=%s ip=%s latency=%s ua=%q", c.Writer.Status(), c.Request.Method, path, c.ClientIP(), time.Since(start), c.Request.UserAgent())
	}
}

func ErrorLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		if len(c.Errors) == 0 && c.Writer.Status() < 500 {
			return
		}

		username := usernameFromContext(c)
		errorMessages := make([]string, 0, len(c.Errors))
		for _, err := range c.Errors {
			errorMessages = append(errorMessages, err.Error())
		}
		joinedErrors := strings.Join(errorMessages, " | ")
		if joinedErrors == "" {
			joinedErrors = "无显式错误消息"
		}

		applog.Errorf("status=%d method=%s path=%s ip=%s user=%s latency=%s errors=%s", c.Writer.Status(), c.Request.Method, c.Request.URL.RequestURI(), c.ClientIP(), username, time.Since(start), joinedErrors)
	}
}

func OperationLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		if !shouldLogOperation(c.Request.Method, c.Request.URL.Path) {
			return
		}

		username := usernameFromContext(c)
		applog.Operationf("status=%d method=%s path=%s ip=%s user=%s latency=%s", c.Writer.Status(), c.Request.Method, c.Request.URL.RequestURI(), c.ClientIP(), username, time.Since(start))
	}
}

func shouldLogOperation(method, path string) bool {
	if strings.HasPrefix(path, "/admin") {
		return true
	}

	switch method {
	case "POST", "PUT", "PATCH", "DELETE":
		return true
	default:
		return false
	}
}

func usernameFromContext(c *gin.Context) string {
	if username, exists := c.Get("username"); exists {
		if s, ok := username.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return "anonymous"
}
