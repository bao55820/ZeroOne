package admin

import (
	"net/http"
	"zeroone/service"

	"github.com/gin-gonic/gin"
)

func BookmarkMetadata(ctx *gin.Context) {
	data, err := service.SiteBookmarks.Get(ctx.Request.Context(), ctx.Query("url"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "暂时无法识别网站，请手动填写名称。"})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "name": data.Name, "has_icon": len(data.Icon) > 0})
}
