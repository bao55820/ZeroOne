package router

import (
	defaultCtrl "zeroone/controller/default"
	"zeroone/db"
	middleware "zeroone/middware"
	"zeroone/service"

	"github.com/gin-gonic/gin"
)

func DefaultRouter(r *gin.Engine) {
	// 保留编码后的路径段，让名称中的斜线等字符不会被误识别为路由分隔符。
	r.UseRawPath = true
	r.UnescapePathValues = true
	// 1. 初始化 Service
	articleSvc := service.NewArticleService(db.DB)

	// 2. 初始化 Controller
	homeCtrl := defaultCtrl.NewHomeController(articleSvc)

	defaultGroup := r.Group("/")
	defaultGroup.Use(middleware.SiteVisit())
	{
		defaultGroup.GET("/", homeCtrl.Index)
		defaultGroup.GET("/home/feed", homeCtrl.HomeFeed)
		defaultGroup.GET("/topics", homeCtrl.HomeDirectory)
		defaultGroup.GET("/tags", homeCtrl.HomeDirectory)
		defaultGroup.GET("/articles", homeCtrl.Articles)
		defaultGroup.GET("/archive", homeCtrl.Archive)
		defaultGroup.GET("/about", homeCtrl.About)
		defaultGroup.GET("/site/stats", homeCtrl.SiteStats)
		defaultGroup.GET("/site/bookmark", defaultCtrl.BookmarkMetadata)
		defaultGroup.GET("/site/bookmark/icon", defaultCtrl.BookmarkIcon)
		// /post/:slug 同时兼容旧的纯数字 ID 访问：
		// 纯数字时按 id 查询并 301 永久重定向到对应 slug 链接，否则按 slug 查询。
		defaultGroup.GET("/post/:slug", homeCtrl.Detail)
		defaultGroup.GET("/nav/:name", homeCtrl.Nav)
		defaultGroup.GET("/column/:name", homeCtrl.Column)
		defaultGroup.GET("/category/:name", homeCtrl.Category)
	}
}
