package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"text/template/parse"
	"time"
	_default "zeroone/controller/default"
	"zeroone/db"
	middleware "zeroone/middware"
	"zeroone/model"
	logger "zeroone/pkg/logger"
	setting "zeroone/pkg/settings"
	"zeroone/pkg/util"
	"zeroone/router"
	"zeroone/service"
	"zeroone/utils"

	"github.com/gin-gonic/gin"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

const (
	defaultAdminUsername    = "admin"
	adminInitPasswordEnvKey = "ADMIN_INIT_PASSWORD"
)

var errAdminInitPasswordRequired = errors.New("管理员表为空：首次启动须设置非空 ADMIN_INIT_PASSWORD，或使用 ./start.sh 生成随机初始密码")

// Release builds set these via build.sh. Unpackaged source builds remain dev.
var releaseVersion = "dev"
var releaseDate = ""

func main() {
	if len(os.Args) > 1 {
		log.Fatal("程序不接受命令行参数，请直接启动；找回密码请使用绑定邮箱或数据库 SQL")
	}
	rootDir := resolveAppRoot()
	if err := logger.Setup(rootDir); err != nil {
		logger.Fatalf("日志初始化失败: %v", err)
	}

	if err := setting.Init(); err != nil {
		logger.Fatalf("配置加载失败: %v", err)
	}

	basePath := normalizeBasePath(setting.AppSetting.BasePath)
	staticURLPrefix := joinURLPath(basePath, "/static")

	r := gin.New()
	// 默认只信任本机Nginx，防止直接访问应用时伪造转发头绕过登录限制。
	trustedProxies := []string{"127.0.0.1", "::1"}
	if configured := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES")); configured != "" {
		trustedProxies = strings.Split(configured, ",")
		for i := range trustedProxies {
			trustedProxies[i] = strings.TrimSpace(trustedProxies[i])
		}
	}
	if err := r.SetTrustedProxies(trustedProxies); err != nil {
		logger.Fatalf("TRUSTED_PROXIES 配置无效: %v", err)
	}
	r.Use(middleware.AccessLogger(), middleware.ErrorLogger(), middleware.OperationLogger(), gin.RecoveryWithWriter(gin.DefaultErrorWriter))
	pages, err := loadPageTemplates(rootDir, basePath)
	if err != nil {
		logger.Fatalf("页面模板加载失败: %v", err)
	}
	loadInit(rootDir)
	r.SetHTMLTemplate(pages)
	r.Static(staticURLPrefix, filepath.Join(rootDir, "static"))
	r.Static(joinURLPath(basePath, "/upload"), filepath.Join(rootDir, "upload"))

	router.DefaultRouter(r)
	router.AdminRouter(r)

	addr := "0.0.0.0:8081"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}

	srv := &http.Server{Addr: addr, Handler: r}
	go func() {
		logger.Infof("启动成功，访问 http://127.0.0.1%s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Fatalf("服务启动失败: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Fatalf("服务优雅停机失败: %v", err)
	}
	log.Println("服务已安全退出")
}

func loadPageTemplates(rootDir, basePath string) (*template.Template, error) {
	funcs := template.FuncMap{
		"releaseVersion":       func() string { return releaseVersion },
		"releaseDate":          func() string { return releaseDate },
		"unescape":             func(s string) template.HTML { return template.HTML(s) },
		"safeHTML":             func(s string) template.HTML { return template.HTML(s) },
		"replace":              strings.ReplaceAll,
		"renderMarkdownInline": _default.RenderMarkdownInline,
		"pathEscape":           url.PathEscape,
		"add":                  func(a, b int) int { return a + b },
		"sub":                  func(a, b int) int { return a - b },
		"default": func(def, val interface{}) interface{} {
			if val == nil {
				return def
			}
			if s, ok := val.(string); ok && s == "" {
				return def
			}
			return val
		},
		"dict": func(values ...interface{}) (map[string]interface{}, error) {
			if len(values)%2 != 0 {
				return nil, errors.New("invalid dict call")
			}
			dict := make(map[string]interface{}, len(values)/2)
			for i := 0; i < len(values); i += 2 {
				key, ok := values[i].(string)
				if !ok {
					return nil, errors.New("dict keys must be strings")
				}
				dict[key] = values[i+1]
			}
			return dict, nil
		},
		"assetPath": func(resource string) string { return joinURLPath(basePath, resource) },
		"pagePath":  func(resource string) string { return joinURLPath(basePath, resource) },
	}

	// Only application templates are executable; design documents and generated
	// verification pages must not join the runtime template namespace.
	var templateFiles []string
	for _, group := range []string{"admin", "default"} {
		files, err := filepath.Glob(filepath.Join(rootDir, "templates", group, "*.html"))
		if err != nil {
			return nil, err
		}
		if len(files) == 0 {
			return nil, fmt.Errorf("找不到 %s 页面模板", group)
		}
		templateFiles = append(templateFiles, files...)
	}
	pages, err := template.New("").Funcs(funcs).ParseFiles(templateFiles...)
	if err != nil {
		return nil, err
	}
	for _, entry := range pages.Templates() {
		if entry.Tree != nil {
			if err := checkTemplateReferences(pages, entry.Tree.Root); err != nil {
				return nil, fmt.Errorf("%s: %w", entry.Name(), err)
			}
		}
	}
	// These templates are rendered directly by controllers, so they may
	// have no incoming template reference to validate above.
	for _, name := range []string{
		"default/404.html", "default/about.html", "default/archive.html", "default/article_list.html",
		"default/baobao.html", "default/detail.html", "default/feed.html", "default/home.html",
		"default/home_directory.html", "default/index.html", "admin/login.html", "index.html",
		"backup_list.html", "cat_add.html", "cat_edit.html", "cat_list.html", "nav_add.html",
		"nav_edit.html", "nav_list.html", "nav_tree.html", "password.html", "post_edit.html",
		"post_list.html", "post_new.html", "recycle_bin.html", "runtime_page.html", "setting.html",
		"setting_about.html",
	} {
		if entry := pages.Lookup(name); entry == nil || entry.Tree == nil || parse.IsEmptyTree(entry.Tree.Root) {
			return nil, fmt.Errorf("缺少页面模板 %q", name)
		}
	}
	return pages, nil
}

func checkTemplateReferences(pages *template.Template, list *parse.ListNode) error {
	if list == nil {
		return nil
	}
	for _, node := range list.Nodes {
		var branch *parse.BranchNode
		switch n := node.(type) {
		case *parse.TemplateNode:
			if target := pages.Lookup(n.Name); target == nil || target.Tree == nil {
				return fmt.Errorf("缺少被引用的模板 %q", n.Name)
			}
		case *parse.IfNode:
			branch = &n.BranchNode
		case *parse.RangeNode:
			branch = &n.BranchNode
		case *parse.WithNode:
			branch = &n.BranchNode
		}
		if branch != nil {
			if err := checkTemplateReferences(pages, branch.List); err != nil {
				return err
			}
			if err := checkTemplateReferences(pages, branch.ElseList); err != nil {
				return err
			}
		}
	}
	return nil
}

func loadInit(rootDir string) {
	if err := connectDBWithRetry(5, 2*time.Second); err != nil {
		logger.Fatalf("数据库连接失败: %v", err)
	}
	if err := util.InitAppKeys(rootDir, func() error { return checkMailKeyGeneration(db.DB) }); err != nil {
		logger.Fatalf("应用密钥初始化失败: %v", err)
	}
	initData()
}

func checkMailKeyGeneration(database *gorm.DB) error {
	var setting model.MailSetting
	err := database.Select("id").Where("id = ? AND password_encrypted <> ''", 1).Take(&setting).Error
	var mysqlErr *mysqlDriver.MySQLError
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound), errors.As(err, &mysqlErr) && mysqlErr.Number == 1146:
		return nil
	case err != nil:
		return fmt.Errorf("检查已保存的邮件授权码失败: %w", err)
	case os.Getenv("ZEROONE_ALLOW_MAIL_KEY_RESET") == "1":
		logger.Errorf("未找到原应用密钥，已明确允许重新生成；请在后台重新保存邮件授权码")
		return nil
	default:
		return errors.New("数据库中有已保存的邮件授权码，但找不到原应用密钥。请从旧部署目录或升级备份恢复 .app_keys")
	}
}

func connectDBWithRetry(maxAttempts int, interval time.Duration) error {
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := db.ConnectDB(); err != nil {
			lastErr = err
			log.Printf("数据库连接失败（%d/%d）: %v", attempt, maxAttempts, err)
			time.Sleep(interval)
			continue
		}
		return nil
	}
	return fmt.Errorf("已重试 %d 次仍无法连接数据库: %w", maxAttempts, lastErr)
}

func initData() {
	prepareCategoryParentIDBeforeAutoMigrate()
	prepareArticleSlugBeforeAutoMigrate()
	prepareTagUniqueIndexBeforeAutoMigrate()
	if err := db.DB.AutoMigrate(&model.Admin{}, &model.LoginProtection{}, &model.LoginEvent{}, &model.MailSetting{}, &model.EmailChallenge{}, &model.EmailRateLimit{}, &model.Article{}, &model.HomePinState{}, &model.Category{}, &model.NavCategory{}, &model.Tag{}, &model.Setting{}, &model.SdkConfig{}, &model.Memo{}); err != nil {
		logger.Fatalf("数据库迁移失败: %v", err)
	}
	migrateCategoryParentID()
	migrateArticleViewCount()
	migrateArticleSlug()
	migrateToThreeLayerArchitecture()
	if err := service.InitHomePinOrder(db.DB); err != nil {
		logger.Fatalf("首页置顶顺序初始化失败: %v", err)
	}

	if err := initAdminData(); err != nil {
		logger.Fatalf("管理员初始化失败: %v", err)
	}
}

func initAdminData() error {
	var admin model.Admin
	err := db.DB.Order("id ASC").First(&admin).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		initPassword := strings.TrimSpace(os.Getenv(adminInitPasswordEnvKey))
		if initPassword == "" {
			return errAdminInitPasswordRequired
		}

		passwordHash := utils.HashPassword(initPassword)
		if passwordHash == "" {
			return errors.New("无法生成管理员密码哈希，请检查 ADMIN_INIT_PASSWORD 是否超过 72 字节")
		}
		if err := db.DB.Create(&model.Admin{Username: defaultAdminUsername, PasswordHash: passwordHash, Status: 1}).Error; err != nil {
			return fmt.Errorf("创建默认管理员失败: %w", err)
		}
		log.Println("管理员表为空，已完成初始化创建")
		return nil
	}
	if err != nil {
		return fmt.Errorf("查询管理员失败: %w", err)
	}
	return nil
}

func prepareCategoryParentIDBeforeAutoMigrate() {
	if !db.DB.Migrator().HasTable(&model.Category{}) {
		return
	}

	// 旧版本可能创建过与 parent_id 类型不兼容的自关联外键。
	// 先删除它们，避免 AutoMigrate 修改列类型时触发 MySQL 3780。
	dropCategoryForeignKeys()

	if !db.DB.Migrator().HasColumn(&model.Category{}, "parent_id") {
		if err := db.DB.Exec("ALTER TABLE categories ADD COLUMN parent_id bigint unsigned NULL").Error; err != nil {
			log.Printf("创建 categories.parent_id 列失败: %v", err)
		}
		return
	}

	if err := db.DB.Exec("ALTER TABLE categories MODIFY COLUMN parent_id bigint unsigned NULL").Error; err != nil {
		log.Printf("调整 categories.parent_id 列类型失败: %v", err)
	}
}

// prepareTagUniqueIndexBeforeAutoMigrate 在给 tags 表创建 (category_id, name) 唯一索引前，
// 先清理会破坏唯一约束的历史脏数据，确保随后的 AutoMigrate 不会因重复而失败：
//  1. 物理删除软删除标签（含其 article_tags 关联），避免 deleted_at 行与在用行同名冲突；
//  2. 合并同一专栏下的同名标签：保留最小 id，把文章关联改指到它，再删除多余标签。
//
// 该函数幂等，可安全重复执行。
func prepareTagUniqueIndexBeforeAutoMigrate() {
	if !db.DB.Migrator().HasTable(&model.Tag{}) {
		return
	}

	// 1. 清理软删除标签及其关联
	var softDeletedIDs []uint
	db.DB.Raw("SELECT id FROM tags WHERE deleted_at IS NOT NULL").Scan(&softDeletedIDs)
	for _, id := range softDeletedIDs {
		db.DB.Exec("DELETE FROM article_tags WHERE tag_id = ?", id)
		db.DB.Exec("DELETE FROM tags WHERE id = ?", id)
	}

	// 2. 合并同专栏同名标签
	type dupGroup struct {
		CategoryID uint
		Name       string
	}
	var dups []dupGroup
	db.DB.Raw("SELECT category_id, name FROM tags GROUP BY category_id, name HAVING COUNT(*) > 1").Scan(&dups)
	for _, d := range dups {
		var ids []uint
		db.DB.Raw("SELECT id FROM tags WHERE category_id = ? AND name = ? ORDER BY id ASC", d.CategoryID, d.Name).Scan(&ids)
		if len(ids) < 2 {
			continue
		}
		keep := ids[0]
		for _, extra := range ids[1:] {
			// 把多余标签上的文章关联改指到保留标签（IGNORE 避免与已有关联主键冲突）
			db.DB.Exec("UPDATE IGNORE article_tags SET tag_id = ? WHERE tag_id = ?", keep, extra)
			db.DB.Exec("DELETE FROM article_tags WHERE tag_id = ?", extra)
			db.DB.Exec("DELETE FROM tags WHERE id = ?", extra)
		}
	}
}

func migrateToThreeLayerArchitecture() {
	// 一次性幂等迁移：把旧版「分类自关联树」转换为「顶部导航 / 专栏 / 标签」三层结构。
	// 仅当 nav_categories 表为空时执行，避免重复迁移。
	var navCount int64
	db.DB.Model(&model.NavCategory{}).Count(&navCount)
	if navCount > 0 {
		return
	}

	var topCats []model.Category
	if err := db.DB.Where("parent_id IS NULL OR parent_id = 0").Find(&topCats).Error; err != nil {
		log.Printf("三层架构迁移：读取顶级分类失败: %v", err)
		return
	}
	if len(topCats) == 0 {
		return
	}

	for _, col := range topCats {
		// 1. 为每个顶级分类创建一个顶部导航容器（默认展示，避免迁移后导航全部隐藏）
		nav := model.NavCategory{Name: col.Name, Sort: col.Sort, Show: true}
		if err := db.DB.Create(&nav).Error; err != nil {
			log.Printf("三层架构迁移：创建导航 %q 失败: %v", col.Name, err)
			continue
		}
		// 2. 把该专栏挂载到导航
		if err := db.DB.Model(&model.Category{}).Where("id = ?", col.ID).Update("nav_id", nav.ID).Error; err != nil {
			log.Printf("三层架构迁移：挂载专栏 %q 到导航失败: %v", col.Name, err)
		}

		// 3. 把子分类转换为该专栏下的标签；原挂在子分类上的文章迁移到父专栏并打上对应标签
		var children []model.Category
		db.DB.Where("parent_id = ?", col.ID).Find(&children)
		for _, ch := range children {
			tag := model.Tag{Name: ch.Name, CategoryID: col.ID, Sort: ch.Sort}
			if err := db.DB.Create(&tag).Error; err != nil {
				log.Printf("三层架构迁移：创建标签 %q 失败: %v", ch.Name, err)
				continue
			}
			var arts []model.Article
			db.DB.Where("cid = ?", ch.ID).Find(&arts)
			for _, a := range arts {
				db.DB.Model(&model.Article{}).Where("id = ?", a.ID).Update("cid", col.ID)
				db.DB.Exec("INSERT IGNORE INTO article_tags (article_id, tag_id) VALUES (?, ?)", a.ID, tag.ID)
			}
			// 软删除原子分类（不再作为专栏出现）
			if err := db.DB.Delete(&model.Category{}, ch.ID).Error; err != nil {
				log.Printf("三层架构迁移：软删除旧子分类 %q 失败: %v", ch.Name, err)
			}
		}
	}
	log.Println("✅ 已完成「顶部导航 / 专栏 / 标签」三层架构数据迁移")
}

func migrateArticleViewCount() {
	migrator := db.DB.Migrator()
	if !migrator.HasTable(&model.Article{}) || !migrator.HasColumn(&model.Article{}, "view_count") || !migrator.HasColumn(&model.Article{}, "read_count") {
		return
	}
	if err := db.DB.Exec("UPDATE articles SET view_count = read_count WHERE (view_count IS NULL OR view_count = 0) AND read_count > 0").Error; err != nil {
		log.Printf("迁移文章 view_count 数据失败: %v", err)
	}
}

// prepareArticleSlugBeforeAutoMigrate 在 AutoMigrate 前确保 slug 列存在且存量数据已填充。
//
// 必要性：model.Article 的 slug 字段带唯一索引，若直接 AutoMigrate，存量文章会全部使用默认空串 ”，
// 导致创建唯一索引时报 Duplicate entry。这里先以「无索引」方式补齐 slug 列并回填唯一值，
// 再交给 AutoMigrate 安全地建立唯一索引。
func prepareArticleSlugBeforeAutoMigrate() {
	if !db.DB.Migrator().HasTable(&model.Article{}) {
		return
	}
	if !db.DB.Migrator().HasColumn(&model.Article{}, "slug") {
		if err := db.DB.Exec("ALTER TABLE articles ADD COLUMN slug varchar(100) NULL DEFAULT ''").Error; err != nil {
			log.Printf("创建 articles.slug 列失败: %v", err)
			return
		}
	}
	// 回填空 slug，保证后续唯一索引创建成功
	migrateArticleSlug()
}

// migrateArticleSlug 在 AutoMigrate 后为所有 slug 为空的存量文章批量生成语义化 slug。
// 幂等：仅处理 slug 为空（NULL 或空串）的文章；生成的 slug 若与已有冲突则追加 "-{id}" 保证唯一。
func migrateArticleSlug() {
	migrator := db.DB.Migrator()
	if !migrator.HasTable(&model.Article{}) || !migrator.HasColumn(&model.Article{}, "slug") {
		return
	}

	var articles []model.Article
	if err := db.DB.Where("slug IS NULL OR slug = ''").Find(&articles).Error; err != nil {
		log.Printf("批量生成 slug：读取文章失败: %v", err)
		return
	}
	if len(articles) == 0 {
		return
	}

	// 预加载已有 slug，避免冲突
	used := make(map[string]bool)
	var existing []string
	db.DB.Model(&model.Article{}).Where("slug IS NOT NULL AND slug <> ''").Pluck("slug", &existing)
	for _, s := range existing {
		used[s] = true
	}

	count := 0
	for _, a := range articles {
		base := utils.GenerateSlug(a.Title, a.ID)
		slug := base
		if used[slug] {
			slug = base + "-" + fmt.Sprintf("%d", a.ID)
		}
		if err := db.DB.Model(&model.Article{}).Where("id = ?", a.ID).Update("slug", slug).Error; err != nil {
			log.Printf("批量生成 slug：更新文章 #%d 失败: %v", a.ID, err)
			continue
		}
		used[slug] = true
		count++
	}
	if count > 0 {
		log.Printf("✅ 已为 %d 篇存量文章批量生成 slug", count)
	}
}

func migrateCategoryParentID() {
	migrator := db.DB.Migrator()

	// 兼容旧版本 pid 字段：pid=0 表示顶级分类，对应新的 parent_id=NULL。
	if migrator.HasColumn(&model.Category{}, "pid") {
		if err := db.DB.Exec("UPDATE categories SET parent_id = NULL WHERE pid IS NULL OR pid = 0").Error; err != nil {
			log.Printf("迁移顶级分类 parent_id 数据失败: %v", err)
		}
		if err := db.DB.Exec("UPDATE categories SET parent_id = pid WHERE pid IS NOT NULL AND pid > 0").Error; err != nil {
			log.Printf("迁移子分类 parent_id 数据失败: %v", err)
		}
		if err := migrator.DropColumn(&model.Category{}, "pid"); err != nil {
			log.Printf("删除分类旧字段 pid 失败，请确认数据库权限后手动清理: %v", err)
		}
	}

	// 清理遗留的 0 或无效父级，保证外键可以正常创建。
	if migrator.HasColumn(&model.Category{}, "parent_id") {
		if err := db.DB.Exec("UPDATE categories SET parent_id = NULL WHERE parent_id = 0").Error; err != nil {
			log.Printf("清理 parent_id=0 数据失败: %v", err)
		}
		if err := db.DB.Exec("UPDATE categories c LEFT JOIN categories p ON c.parent_id = p.id SET c.parent_id = NULL WHERE c.parent_id IS NOT NULL AND p.id IS NULL").Error; err != nil {
			log.Printf("清理无效 parent_id 数据失败: %v", err)
		}
	}
}

func dropCategoryForeignKeys() {
	for _, constraint := range []string{"fk_categories_children", "fk_categories_parent"} {
		var count int64
		if err := db.DB.Raw(`
			SELECT COUNT(*)
			FROM information_schema.TABLE_CONSTRAINTS
			WHERE CONSTRAINT_SCHEMA = DATABASE()
			  AND TABLE_NAME = 'categories'
			  AND CONSTRAINT_NAME = ?
			  AND CONSTRAINT_TYPE = 'FOREIGN KEY'
		`, constraint).Scan(&count).Error; err != nil {
			log.Printf("查询分类外键 %s 失败: %v", constraint, err)
			continue
		}
		if count == 0 {
			continue
		}
		if err := db.DB.Exec("ALTER TABLE categories DROP FOREIGN KEY " + constraint).Error; err != nil {
			log.Printf("删除分类外键 %s 失败: %v", constraint, err)
		}
	}
}

func normalizeBasePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "/" {
		return ""
	}
	trimmed = "/" + strings.Trim(trimmed, "/")
	return trimmed
}

func joinURLPath(basePath, resource string) string {
	cleanResource := resource
	if cleanResource == "" {
		cleanResource = "/"
	}
	if !strings.HasPrefix(cleanResource, "/") {
		cleanResource = "/" + cleanResource
	}
	if basePath == "" {
		return cleanResource
	}
	joined := path.Join(basePath, cleanResource)
	if !strings.HasPrefix(joined, "/") {
		joined = "/" + joined
	}
	return joined
}

func resolveAppRoot() string {
	if wd, err := os.Getwd(); err == nil {
		if pathExists(filepath.Join(wd, "templates")) && pathExists(filepath.Join(wd, "static")) {
			return wd
		}
	}

	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		if pathExists(filepath.Join(exeDir, "templates")) && pathExists(filepath.Join(exeDir, "static")) {
			return exeDir
		}
	}

	return "."
}

func pathExists(target string) bool {
	_, err := os.Stat(target)
	return err == nil
}
