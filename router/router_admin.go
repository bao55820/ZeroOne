package router

import (
	"net/http"
	"strings"
	"zeroone/controller/admin"
	defaultCtrl "zeroone/controller/default"
	"zeroone/db"
	middleware "zeroone/middware"
	"zeroone/service"

	"github.com/gin-gonic/gin"
)

func AdminRouter(r *gin.Engine) {
	// 1. 初始化 Service
	articleSvc := service.NewArticleService(db.DB)
	adminSvc := service.NewAdminService(db.DB)
	emailSvc := service.NewEmailService(db.DB)
	mailCtrl := admin.NewMailSettingsController(service.NewMailSettingsService(db.DB), emailSvc)
	runtimeCtrl := admin.NewRuntimeSettingsController(service.NewRuntimeSettingsService(db.DB), emailSvc)
	catSvc := service.NewCategoryService(db.DB)

	// 2. 初始化 Controller
	backupCtrl := admin.NewBackupController()
	categoryCtrl := admin.NewCategoryController(catSvc)
	navCtrl := admin.NewNavController()
	treeCtrl := admin.NewTreeController()
	settingCtrl := admin.NewSettingController()
	authCtrl := admin.NewAuthController(adminSvc, emailSvc)
	sysCtrl := admin.NewSystemController()
	userCtrl := admin.NewUserController(emailSvc)
	postCtrl := admin.NewPostController(articleSvc)
	recycleCtrl := admin.NewRecycleController()

	dashboardCtrl := admin.NewDashboardController()
	memoCtrl := admin.NewMemoController()

	// 3. 公开路由
	public := r.Group("/admin")
	{
		public.GET("/login", authCtrl.Login)
		public.GET("/captcha", authCtrl.Captcha)
		public.POST("/doLogin", authCtrl.DoLogin)
		public.GET("/recover", authCtrl.Recover)
		public.POST("/api/account/recovery/code", authCtrl.SendRecoveryCode)
		public.POST("/api/account/recovery/reset", authCtrl.ResetPassword)
		public.GET("/api/account/recovery/cooldown", authCtrl.RecoveryCooldown)
	}

	// 4. 需要登录的路由
	adminGroup := r.Group("/admin")
	adminGroup.Use(middleware.JWT())
	{
		// 首页重定向
		adminGroup.GET("", func(c *gin.Context) {
			c.Redirect(http.StatusFound, "/admin/index")
		})

		// 页面渲染路由
		adminGroup.GET("/index", sysCtrl.Index)
		adminGroup.GET("/post/new", postCtrl.PostNew)
		adminGroup.GET("/post/list", postCtrl.PostList)
		adminGroup.GET("/post/edit/:id", postCtrl.PostEdit)
		adminGroup.GET("/recycle/list", recycleCtrl.RecycleBinList)
		adminGroup.GET("/password", userCtrl.PasswordPage)
		adminGroup.GET("/account/security", userCtrl.PasswordPage)

		adminGroup.GET("/cat/list", func(c *gin.Context) { c.Redirect(302, "/admin/tree") })
		adminGroup.GET("/cat/add", func(c *gin.Context) { c.Redirect(302, "/admin/tree?create=column") })
		adminGroup.GET("/cat/edit/:id", func(c *gin.Context) { c.Redirect(302, "/admin/tree?edit=column&id="+c.Param("id")) })

		// 顶部导航管理（第一层）
		adminGroup.GET("/nav/list", func(c *gin.Context) { c.Redirect(302, "/admin/classifications") })
		adminGroup.GET("/nav/add", func(c *gin.Context) { c.Redirect(302, "/admin/classifications?create=classification") })
		adminGroup.GET("/nav/edit/:id", func(c *gin.Context) { c.Redirect(302, "/admin/classifications?edit=classification&id="+c.Param("id")) })

		// 导航标签树（合并：顶部导航 / 专栏 / 标签）
		adminGroup.GET("/tree", treeCtrl.Index)
		adminGroup.GET("/classifications", treeCtrl.Classifications)

		adminGroup.GET("/system/backups", backupCtrl.Index)

		// 设置相关页面路由
		adminGroup.GET("/system/basic", settingCtrl.BasicPage)
		adminGroup.GET("/system/runtime", runtimeCtrl.Page)
		adminGroup.GET("/system/about", settingCtrl.AboutPage)

		// API 接口路由
		authApi := adminGroup.Group("/api")
		{
			authApi.GET("/info", authCtrl.GetInfo)
			authApi.GET("/logout", authCtrl.Logout)
			authApi.POST("/cache/clear", authCtrl.ClearCache)
			authApi.POST("/change_password", userCtrl.ChangePassword)
			authApi.POST("/account/email/code", userCtrl.SendEmailCode)
			authApi.POST("/account/email/bind", userCtrl.BindEmail)
			authApi.POST("/account/email/set", userCtrl.SetLoginEmail)
			authApi.GET("/account/email/cooldown", userCtrl.EmailCooldown)
			authApi.GET("/account/login-activity", userCtrl.LoginActivity)
			authApi.POST("/account/logout-all", userCtrl.LogoutAll)
			authApi.GET("/mail/settings", mailCtrl.Get)
			authApi.PUT("/mail/settings", mailCtrl.Save)
			authApi.POST("/mail/test", mailCtrl.Test)
			authApi.GET("/runtime/settings", runtimeCtrl.Get)
			authApi.PUT("/runtime/mysql", runtimeCtrl.MySQL)
			authApi.POST("/runtime/mysql/test", runtimeCtrl.MySQL)
			authApi.POST("/runtime/nginx", runtimeCtrl.Nginx)

			// 文章与草稿 API
			authApi.GET("/articles", postCtrl.GetArticles)
			authApi.POST("/article/create", postCtrl.CreateArticle)
			authApi.GET("/article/:id", postCtrl.GetArticleDetail)
			authApi.PUT("/article/:id", postCtrl.UpdateArticle)
			authApi.DELETE("/article/delete/:id", postCtrl.DeleteArticle)
			authApi.POST("/article/publish/:id", postCtrl.PublishDraft)
			authApi.POST("/article/unpublish/:id", postCtrl.UnpublishArticle)
			authApi.POST("/article/batch-delete", postCtrl.BatchDeleteArticle)
			authApi.POST("/article/batch-publish", postCtrl.BatchPublishArticle)
			authApi.POST("/article/batch-unpublish", postCtrl.BatchUnpublishArticle)
			authApi.POST("/article/move", postCtrl.MoveArticle)
			authApi.POST("/article/pin/:id", postCtrl.TogglePin)
			authApi.GET("/articles/home-pins", postCtrl.HomePins)
			authApi.POST("/articles/home-pins/move", postCtrl.MoveHomePin)

			// 回收站 API
			authApi.POST("/article/restore", recycleCtrl.RestoreArticle)
			authApi.POST("/article/hard-delete", recycleCtrl.HardDeleteArticle)
			authApi.POST("/article/clear-all", recycleCtrl.ClearAllArticles)

			// 分类 API
			authApi.GET("/categories", categoryCtrl.GetCategories)
			authApi.POST("/category", categoryCtrl.Create)        // 兼容旧版前端
			authApi.POST("/category/create", categoryCtrl.Create) // 新版创建接口
			authApi.DELETE("/category/:id", categoryCtrl.Delete)
			authApi.PUT("/category/:id", categoryCtrl.Update)
			authApi.PUT("/category/:id/visibility", categoryCtrl.UpdateVisibility)

			// 专栏（分类）批量删除
			authApi.POST("/category/batch-delete", categoryCtrl.BatchDelete)

			// 顶部导航 API（第一层）
			authApi.GET("/navs", navCtrl.GetNavs)
			authApi.GET("/tree", treeCtrl.GetTree)
			authApi.POST("/nav/create", navCtrl.Create)
			authApi.PUT("/nav/:id", navCtrl.Update)
			authApi.DELETE("/nav/:id", navCtrl.Delete)

			// 设置 API
			authApi.PUT("/settings", settingCtrl.Update)
			authApi.GET("/bookmarks/metadata", admin.BookmarkMetadata)

			authApi.POST("/images/upload", admin.UploadImage)
			authApi.GET("/images", admin.ListImages)
			authApi.POST("/upload", admin.UploadImage) // 兼容旧版编辑器上传接口

			authApi.POST("/backup/create", backupCtrl.Create) // 创建备份
			authApi.GET("/dashboard/stats", dashboardCtrl.Stats)

			authApi.GET("/backup/download/:name", backupCtrl.Download) // 下载备份
			authApi.DELETE("/backup/:name", backupCtrl.Delete)         // 删除备份
			authApi.DELETE("/backup/delete/:name", backupCtrl.Delete)  // 兼容旧删除路径
		}
	}

	// 5. v1 管理 API：需要登录鉴权
	apiV1Admin := r.Group("/api/v1/admin")
	apiV1Admin.Use(middleware.JWT())
	{
		apiV1Admin.POST("/memos", memoCtrl.Create)
		apiV1Admin.GET("/memos", memoCtrl.List)
		apiV1Admin.PUT("/memos/:id", memoCtrl.Update)
		apiV1Admin.DELETE("/memos/:id", memoCtrl.Delete)
	}

	// 404 处理
	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/admin/api/") || strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "接口不存在，请确认应用已更新并重启"})
			return
		}
		if strings.HasPrefix(c.Request.URL.Path, "/admin") {
			c.String(http.StatusNotFound, `<script>alert("页面不存在");location.href="/admin/index";</script>`)
			return
		}
		defaultCtrl.RenderNotFound(c)
	})
}
