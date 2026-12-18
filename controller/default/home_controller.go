package _default

import (
	"bytes"
	"encoding/json"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/logger"
	"zeroone/service"

	"github.com/gin-gonic/gin"
	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	ghtml "github.com/yuin/goldmark/renderer/html"
)

type HomeController struct {
	svc *service.ArticleService
}

func NewHomeController(svc *service.ArticleService) *HomeController {
	return &HomeController{svc: svc}
}

// 归档结构体
type ArchiveMonth struct {
	MonthName string
	Total     int
	Articles  []model.Article // 直接挂在月下，去掉 Week 层
}
type ArchiveYear struct {
	YearName string
	Total    int
	Months   []*ArchiveMonth
}

// 分类树结构体 (用于侧边栏和导航)
type CatTree struct {
	Parent   model.Category
	Children []model.Category
}

// SocialLink 关于页社交链接
type SocialLink = model.SocialLink

type BlogSettingExt struct {
	MetaDescription string `json:"meta_description"`
	MetaKeywords    string `json:"meta_keywords"`
	FaviconURL      string `json:"favicon_url"`
	AnalyticsCode   string `json:"analytics_code"`
	BusuanziEnabled bool   `json:"busuanzi_enabled"`
	PageSize        int    `json:"page_size"`
	ShowReadCount   bool   `json:"show_read_count"`
}

// getNavTree 手动构建导航树 (替代 Preload)
func getNavTree() []model.Category {
	var allCats []model.Category
	// 查出所有分类
	db.DB.Scopes(model.VisibleColumns).Order("id asc").Find(&allCats)

	// 1. 先把所有分类放入 Map，方便查找
	catMap := make(map[int]*model.Category)
	for i := range allCats {
		catMap[int(allCats[i].ID)] = &allCats[i]
	}

	// 2. 组装树结构
	var roots []model.Category
	for i := range allCats {
		cat := &allCats[i]
		// 顶级分类，或显式勾选“显示在顶部导航栏”的分类，都作为导航入口渲染。
		// 这样后台把二级分类（如“后端技术”）勾选为顶部导航时，仍能带上它自己的子分类并渲染为下拉菜单。
		if cat.ParentIDValue() == 0 || cat.ShowInTopNav {
			// 寻找属于它的子分类
			for j := range allCats {
				sub := allCats[j]
				if sub.ParentIDValue() == cat.ID {
					// 手动添加到 Children 切片
					cat.Children = append(cat.Children, &sub)
				}
			}
			roots = append(roots, *cat)
		}
	}
	return roots
}

// Index 首页
// getNavMenu 构建三层架构的顶部导航菜单：展示中的导航容器 + 其下挂载的专栏。
func getNavMenu() []model.NavCategory {
	// 查所有专栏的文章数（status=1）
	var colCountRows []struct {
		Cid   uint
		Count int
	}
	db.DB.Model(&model.Article{}).
		Select("cid, COUNT(*) as count").
		Where("status = 1").
		Group("cid").
		Scan(&colCountRows)
	colCountMap := make(map[uint]int)
	for _, row := range colCountRows {
		colCountMap[row.Cid] = row.Count
	}

	var navs []model.NavCategory
	db.DB.Where("show_in_nav = ?", true).Order("id asc").Find(&navs)
	for i := range navs {
		var cols []*model.Category
		db.DB.Scopes(model.VisibleColumns).Where("nav_id = ?", navs[i].ID).Order("id asc").Find(&cols)
		for _, col := range cols {
			col.ArticleCount = colCountMap[col.ID]
		}
		navs[i].Columns = cols
	}
	return navs
}

func (h *HomeController) Index(ctx *gin.Context) {
	if ctx.Query("category") == "" && ctx.Query("q") == "" {
		h.Homepage(ctx)
		return
	}
	setting, _ := model.GetSetting()
	settingExt := parseBlogSettingExt(setting.AboutContent)
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", strconv.Itoa(settingExt.PageSize)))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 10
	}
	category := ctx.Query("category")
	keyword := ctx.Query("q")

	var articles, recentArticles []model.Article
	var total int64
	if category == "" && keyword == "" {
		var err error
		recentArticles, total, err = recentHomeArticles(db.DB)
		if err != nil {
			ctx.String(http.StatusInternalServerError, "文章加载失败，请稍后重试。")
			return
		}
	} else {
		articles, total, _ = h.svc.GetArticles(page, limit, category, keyword, 1)
	}

	// 使用手动组装的方法获取导航树
	navs := getNavTree()
	createdAtMap := makeHomeArticleTimeMap(articles)
	paginationQuery := ctx.Request.URL.Query()
	paginationQuery.Del("page")

	totalPages := int(math.Ceil(float64(total) / float64(limit)))

	data := buildDefaultTemplateData(setting)
	data["articles"] = articles
	data["CreatedAtMap"] = createdAtMap
	data["recentArticles"] = recentArticles
	data["recentArticleDates"] = makeRecentArticleTimeMap(recentArticles)
	data["categories"] = navs
	data["minimalHome"] = category == "" && keyword == ""

	// 首页文字导航只统计已发布、未软删除的文章。
	var colCountRows []struct {
		Cid   uint
		Count int
	}
	db.DB.Model(&model.Article{}).
		Select("cid, COUNT(*) as count").
		Where("status = ?", 1).
		Group("cid").
		Scan(&colCountRows)
	colCountMap := make(map[uint]int)
	for _, row := range colCountRows {
		colCountMap[row.Cid] = row.Count
	}

	// 只保留文章数 > 0 的专栏
	var allColumns []model.Category
	db.DB.Scopes(model.VisibleColumns).Where("nav_id <> 0").Order("id asc").Find(&allColumns)
	var landingColumns []model.Category
	for _, col := range allColumns {
		if colCountMap[col.ID] > 0 {
			landingColumns = append(landingColumns, col)
		}
	}

	data["landingColumns"] = landingColumns
	data["colCountMap"] = colCountMap
	data["activeColumn"] = ""
	data["activeCat"] = category
	data["activeNav"] = category
	data["activeTag"] = ""
	data["isNavPage"] = false
	data["listBasePath"] = "/"
	data["keyword"] = keyword
	data["total"] = total
	data["page"] = page
	data["totalPages"] = totalPages
	data["pageNumbers"] = archivePageNumbers(page, totalPages)
	data["paginationQuery"] = buildPaginationQuery(paginationQuery)
	data["hasPrev"] = page > 1
	data["prevPage"] = page - 1
	data["hasNext"] = page < totalPages
	data["nextPage"] = page + 1
	if err := populateReadingSidebar(data, setting); err != nil {
		ctx.String(http.StatusInternalServerError, "文章加载失败，请稍后重试。")
		return
	}
	ctx.HTML(http.StatusOK, "default/index.html", data)
}

func (h *HomeController) Nav(ctx *gin.Context) {
	h.readingList(ctx, "nav")
}

// Column 专栏页（第二层）：展示专栏介绍 + 文章列表 + 仅本专栏标签筛选
func (h *HomeController) Column(ctx *gin.Context) {
	h.readingList(ctx, "column")
}

// Archive 归档页
func (h *HomeController) Archive(ctx *gin.Context) {
	setting, _ := model.GetSetting()

	listing, err := loadArchiveListing(db.DB, ctx.Request.URL.Query())
	if err != nil {
		ctx.String(http.StatusInternalServerError, "归档加载失败，请稍后重试。")
		return
	}
	data := buildDefaultTemplateData(setting)
	data["ArchiveTree"] = buildArchiveTree(listing.Articles)
	data["archiveTargetDate"] = listing.TargetDate
	data["TotalCount"] = listing.Total
	data["total"] = listing.Total
	data["page"] = listing.Page
	data["totalPages"] = listing.TotalPages
	data["pageNumbers"] = archivePageNumbers(listing.Page, listing.TotalPages)
	data["hasPrev"] = listing.Page > 1
	data["hasNext"] = listing.Page < listing.TotalPages
	data["prevPage"] = listing.Page - 1
	data["nextPage"] = listing.Page + 1
	data["listBasePath"], data["paginationQuery"] = "/archive", ""
	if err := populateReadingSidebar(data, setting); err != nil {
		ctx.String(http.StatusInternalServerError, "归档加载失败，请稍后重试。")
		return
	}
	ctx.HTML(http.StatusOK, "default/archive.html", data)
}

func buildArchiveTree(articles []model.Article) []*ArchiveYear {
	var years []*ArchiveYear
	yearMap := make(map[string]*ArchiveYear)
	monthMap := make(map[string]*ArchiveMonth)

	for _, art := range articles {
		published := art.DisplayPublishedAt()
		y := published.Format("2006")
		m := published.Format("01月")
		mKey := y + "-" + m

		if _, ok := yearMap[y]; !ok {
			newYear := &ArchiveYear{YearName: y, Months: []*ArchiveMonth{}}
			yearMap[y] = newYear
			years = append(years, newYear)
		}
		yearMap[y].Total++

		if _, ok := monthMap[mKey]; !ok {
			newMonth := &ArchiveMonth{MonthName: m, Articles: []model.Article{}}
			monthMap[mKey] = newMonth
			yearMap[y].Months = append(yearMap[y].Months, newMonth)
		}
		monthMap[mKey].Total++
		monthMap[mKey].Articles = append(monthMap[mKey].Articles, art)
	}
	return years
}

// Detail 文章详情
//
// 路由参数 :slug 同时兼容两种访问方式：
//   - 纯数字（旧链接 /post/123）：按 id 查询文章，并 301 永久重定向到其 slug 链接，保持向后兼容与 SEO；
//   - 非纯数字（新链接 /post/golang-1-1-hello-world）：直接按 slug 查询文章。
func (h *HomeController) Detail(ctx *gin.Context) {
	param := strings.TrimSpace(ctx.Param("slug"))

	var article model.Article
	var err error
	// 纯数字 -> 旧的 id 访问方式
	if id, convErr := strconv.Atoi(param); convErr == nil && param != "" {
		article, err = h.svc.GetArticleDetail(uint(id))
		if err != nil {
			RenderNotFound(ctx)
			return
		}
		// 若该文章已有 slug，则 301 重定向到语义化链接
		if strings.TrimSpace(article.Slug) != "" {
			ctx.Redirect(http.StatusMovedPermanently, "/post/"+article.Slug)
			return
		}
	} else {
		// 按 slug 查询
		article, err = h.svc.GetArticleBySlug(param)
		if err != nil {
			RenderNotFound(ctx)
			return
		}
	}

	if assocErr := db.DB.Model(&article).Association("Tags").Find(&article.Tags); assocErr != nil {
		article.Tags = nil
	}

	// 仅在文章存在且已发布时累加浏览量，避免无效 ID / 草稿被计数
	h.svc.IncrementView(article.ID)
	article.ReadCount++
	article.ViewCount++
	htmlContent := renderSafeMarkdown(article.Content)

	// 查上一篇（ID < 当前，取最大的）
	var prevArticle, nextArticle model.Article
	db.DB.Select("id, title, slug").Where("id < ? AND status = 1", article.ID).Order("id desc").First(&prevArticle)
	db.DB.Select("id, title, slug").Where("id > ? AND status = 1", article.ID).Order("id asc").First(&nextArticle)

	// 使用通用方法获取导航
	navs := getNavTree()

	setting, _ := model.GetSetting()
	data := buildDefaultTemplateData(setting)
	data["article"] = article
	data["content"] = htmlContent
	data["categories"] = navs
	data["prevArticle"] = prevArticle
	data["nextArticle"] = nextArticle
	data["articleReading"] = true
	if err := populateReadingSidebar(data, setting); err != nil {
		ctx.String(http.StatusInternalServerError, "文章加载失败，请稍后重试。")
		return
	}
	ctx.HTML(http.StatusOK, "default/detail.html", data)
}

// Category 分类筛选
func (h *HomeController) Category(c *gin.Context) {
	// 兼容旧链接：分类即专栏，统一重定向到专栏页
	name := c.Param("name")
	c.Redirect(http.StatusFound, "/column/"+url.PathEscape(name))
}

// About 关于页面
func (h *HomeController) About(ctx *gin.Context) {
	setting, _ := model.GetSetting()

	displayAvatar, displayMotto := resolveProfileDisplay(setting)

	// 使用通用方法获取导航
	navs := getNavTree()

	data := buildDefaultTemplateData(setting)
	data["categories"] = navs
	data["email"] = setting.Email
	data["displayAvatar"] = displayAvatar
	data["displayMotto"] = displayMotto
	data["aboutBody"] = renderSafeMarkdown(setting.AboutBody)
	data["hasAboutBody"] = strings.TrimSpace(setting.AboutBody) != ""
	if total, err := model.TotalArticleReads(db.DB.WithContext(ctx.Request.Context())); err == nil {
		data["totalArticleReads"] = strconv.FormatInt(total, 10)
	}
	if err := populateReadingSidebar(data, setting); err != nil {
		ctx.String(http.StatusInternalServerError, "关于页加载失败，请稍后重试。")
		return
	}
	data["aboutReading"] = data["hasAboutBody"]
	ctx.HTML(http.StatusOK, "default/about.html", data)
}

func RenderNotFound(c *gin.Context) {
	setting, _ := model.GetSetting()
	data := buildDefaultTemplateData(setting)
	data["categories"] = getNavTree()
	c.HTML(http.StatusNotFound, "default/404.html", data)
}

func parseBlogSettingExt(raw string) BlogSettingExt {
	visible := raw
	config := BlogSettingExt{PageSize: 10}

	const startMarker = "<!-- BLOG_EXT_SETTINGS_START -->"
	const endMarker = "<!-- BLOG_EXT_SETTINGS_END -->"
	start := strings.Index(raw, startMarker)
	end := strings.Index(raw, endMarker)
	if start != -1 && end != -1 && end > start {
		visible = raw[start+len(startMarker) : end]
	}

	if err := json.Unmarshal([]byte(strings.TrimSpace(visible)), &config); err != nil {
		config.PageSize = 10
	}
	if config.PageSize <= 0 {
		config.PageSize = 10
	}
	return config
}

func buildPaginationQuery(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	encoded := values.Encode()
	if encoded == "" {
		return ""
	}
	return "&" + encoded
}

func buildDefaultTemplateData(setting model.Setting) gin.H {
	settingExt := parseBlogSettingExt(setting.AboutContent)
	siteName := setting.SiteTitle
	if siteName == "" {
		siteName = "Gopher 航站"
	}
	faviconURL := strings.TrimSpace(settingExt.FaviconURL)
	if faviconURL == "" {
		faviconURL = "/static/favicon.ico"
	}
	updated := model.LatestContentUpdate(setting)
	lastUpdated := ""
	if !updated.IsZero() {
		lastUpdated = updated.Format("2006-01-02")
	}
	categoryGroups := getNavMenu()
	return gin.H{
		"setting":            setting,
		"settingExt":         settingExt,
		"SiteName":           siteName,
		"FaviconURL":         faviconURL,
		"PageTitle":          "", // Default empty
		"announcementHTML":   renderAnnouncement(setting.AboutContent),
		"analyticsCode":      template.HTML(settingExt.AnalyticsCode),
		"profileUpdatedDate": lastUpdated,
		"profileUpdatedTime": updated.Format(time.RFC3339),
		"profileContacts":    model.ProfileContacts(setting),
		"navMenu":            categoryGroups,
		"categoryGroups":     categoryGroups,
		"activeColumn":       "",
	}
}

func (h *HomeController) SiteStats(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	visits, err := model.LegacySiteVisits(db.DB.WithContext(c.Request.Context()))
	if err != nil {
		logger.Errorf("读取旧版站点统计失败: %v", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"msg": "站点统计暂不可用"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"visits": visits})
}

func stripBlogExtConfig(raw string) string {
	const startMarker = "<!-- BLOG_EXT_SETTINGS_START -->"
	const endMarker = "<!-- BLOG_EXT_SETTINGS_END -->"

	start := strings.Index(raw, startMarker)
	end := strings.Index(raw, endMarker)
	if start == -1 || end == -1 || end < start {
		return strings.TrimSpace(raw)
	}

	visible := raw[:start] + raw[end+len(endMarker):]
	return strings.TrimSpace(visible)
}

func renderAnnouncement(raw string) template.HTML {
	text := stripBlogExtConfig(raw)
	if text == "" {
		return ""
	}
	parser := goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithRendererOptions(ghtml.WithHardWraps()))
	var out bytes.Buffer
	if err := parser.Convert([]byte(text), &out); err != nil {
		return ""
	}
	return template.HTML(announcementPolicy.SanitizeBytes(out.Bytes()))
}

var announcementPolicy = bluemonday.UGCPolicy()

func staticAssetExists(webPath string) bool {
	if webPath == "" || !strings.HasPrefix(webPath, "/") {
		return false
	}
	localPath := "." + webPath
	_, err := os.Stat(localPath)
	return err == nil
}

func renderSafeMarkdown(markdown string) template.HTML {
	markdownParser := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
		),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
		),
		goldmark.WithRendererOptions(
			ghtml.WithUnsafe(),
		),
	)

	var buf bytes.Buffer
	if err := markdownParser.Convert([]byte(markdown), &buf); err != nil {
		return template.HTML(bluemonday.UGCPolicy().SanitizeBytes([]byte(markdown)))
	}

	policy := bluemonday.UGCPolicy()
	policy.AllowElements("table", "thead", "tbody", "tfoot", "tr", "th", "td")
	policy.AllowAttrs("align").OnElements("th", "td")
	policy.AllowAttrs("colspan", "rowspan").OnElements("th", "td")

	return template.HTML(policy.SanitizeBytes(buf.Bytes()))
}

// RenderMarkdownInline 将短文本 Markdown 渲染为安全 HTML（去除外层 <p> 标签）
func RenderMarkdownInline(raw string) template.HTML {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(ghtml.WithUnsafe()),
	)
	var buf bytes.Buffer
	if err := md.Convert([]byte(raw), &buf); err != nil {
		return template.HTML(template.HTMLEscapeString(raw))
	}
	safe := bluemonday.UGCPolicy().SanitizeBytes(buf.Bytes())
	result := strings.TrimSpace(string(safe))
	result = strings.TrimPrefix(result, "<p>")
	result = strings.TrimSuffix(result, "</p>")
	return template.HTML(result)
}

func makeHomeArticleTimeMap(articles []model.Article) map[uint]string {
	result := make(map[uint]string, len(articles))
	for _, article := range articles {
		selected := article.DisplayPublishedAt()
		if selected.IsZero() {
			result[article.ID] = "--"
			continue
		}
		result[article.ID] = selected.Format("2006-01-02")
	}
	return result
}

func makeRecentArticleTimeMap(articles []model.Article) map[uint]string {
	result := make(map[uint]string, len(articles))
	for _, article := range articles {
		selected := article.UpdatedAt
		if selected.IsZero() {
			selected = article.DisplayPublishedAt()
		}
		result[article.ID] = "--"
		if !selected.IsZero() {
			result[article.ID] = selected.Format("2006-01-02 15:04")
		}
	}
	return result
}

func resolveProfileDisplay(setting model.Setting) (string, string) {
	displayAvatar := setting.Avatar
	if displayAvatar == "" || !staticAssetExists(displayAvatar) {
		displayAvatar = "https://api.dicebear.com/7.x/miniavs/svg?seed=Gopher"
	}

	displayMotto := strings.TrimSpace(setting.Motto)
	if displayMotto == "" {
		displayMotto = "保持热爱，奔赴下一站。"
	}
	return displayAvatar, displayMotto
}
