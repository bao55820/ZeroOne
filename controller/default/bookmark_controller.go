package _default

import (
	"net/http"
	"zeroone/model"
	"zeroone/service"

	"github.com/gin-gonic/gin"
)

// Public lookups are limited to visible, configured bookmarks.
func configuredBookmark(raw string) bool {
	setting, err := model.GetSetting()
	if err != nil {
		return false
	}
	for _, link := range model.ProfileContacts(setting) {
		if link.Type == "custom" && link.URL == raw {
			return true
		}
	}
	return false
}

func BookmarkMetadata(ctx *gin.Context) {
	raw := ctx.Query("url")
	if !configuredBookmark(raw) {
		ctx.AbortWithStatus(http.StatusNotFound)
		return
	}
	data, err := service.SiteBookmarks.Get(ctx.Request.Context(), raw)
	if err != nil {
		ctx.AbortWithStatus(http.StatusBadRequest)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"name": data.Name, "has_icon": len(data.Icon) > 0})
}

func BookmarkIcon(ctx *gin.Context) {
	raw := ctx.Query("url")
	if !configuredBookmark(raw) {
		ctx.AbortWithStatus(http.StatusNotFound)
		return
	}
	data, err := service.SiteBookmarks.Get(ctx.Request.Context(), raw)
	if err != nil || len(data.Icon) == 0 {
		ctx.AbortWithStatus(http.StatusNotFound)
		return
	}
	ctx.Header("Cache-Control", "public, max-age=86400")
	ctx.Header("X-Content-Type-Options", "nosniff")
	ctx.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	ctx.Data(http.StatusOK, data.IconType, data.Icon)
}
