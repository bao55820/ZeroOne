package webutil

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Success 返回通用成功响应（带 data）
func Success(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, gin.H{"code": 200, "msg": "ok", "data": data})
}

// SuccessMsg 返回通用成功响应（仅 msg，不含 data）
func SuccessMsg(c *gin.Context, msg string) {
	c.JSON(http.StatusOK, gin.H{"code": 200, "msg": msg})
}

// Fail 返回通用失败响应
func Fail(c *gin.Context, code int, msg string) {
	c.JSON(code, gin.H{"code": code, "msg": msg})
}
