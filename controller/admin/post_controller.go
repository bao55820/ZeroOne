package admin

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/webutil"
	"zeroone/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type PostController struct {
	articleSvc *service.ArticleService
}

func NewPostController(arts *service.ArticleService) *PostController {
	return &PostController{articleSvc: arts}
}

// loadArticleTags 加载一篇文章关联的标签
func loadArticleTags(articleID uint) []model.Tag {
	tags, _ := loadArticleTagsByID(db.DB, []uint{articleID})
	return tags[articleID]
}

func loadArticleTagsByID(conn *gorm.DB, ids []uint) (map[uint][]model.Tag, error) {
	tagsByArticle := make(map[uint][]model.Tag, len(ids))
	if len(ids) == 0 {
		return tagsByArticle, nil
	}
	var rows []struct {
		model.Tag `gorm:"embedded"`
		ArticleID uint
	}
	err := conn.Raw(`SELECT t.*, at.article_id FROM tags t
		JOIN article_tags at ON at.tag_id = t.id WHERE at.article_id IN ?
		ORDER BY t.sort DESC, t.id ASC`, ids).Scan(&rows).Error
	for _, row := range rows {
		tagsByArticle[row.ArticleID] = append(tagsByArticle[row.ArticleID], row.Tag)
	}
	return tagsByArticle, err
}

func loadListArticleTags(conn *gorm.DB, articles []model.Article) (map[uint][]model.Tag, error) {
	ids := make([]uint, 0, len(articles))
	for _, article := range articles {
		ids = append(ids, article.ID)
	}
	return loadArticleTagsByID(conn, ids)
}

// parseTagNames 从表单解析用户输入的标签名列表（Tag-on-the-fly）。
//
// 兼容两种提交方式：多值 tag_names，或单值内以英文/中文逗号、换行分隔。
// 会做去空白、去空、按名称大小写不敏感去重，并限制单个标签最长 50 字符。
func parseTagNames(c *gin.Context) []string {
	raw := c.PostFormArray("tag_names")
	seen := make(map[string]bool)
	names := make([]string, 0, len(raw))
	for _, item := range raw {
		for _, part := range strings.FieldsFunc(item, func(r rune) bool {
			return r == ',' || r == '，' || r == '\n' || r == '\r'
		}) {
			name := strings.TrimSpace(part)
			if name == "" {
				continue
			}
			if utf8.RuneCountInString(name) > 50 {
				name = string([]rune(name)[:50])
			}
			key := strings.ToLower(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			names = append(names, name)
		}
	}
	return names
}

// PostList 文章列表 (HTML)
func (p *PostController) PostList(ctx *gin.Context) {
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	if page <= 0 {
		page = 1
	}
	limit := 10

	var cols []model.Category
	db.DB.Unscoped().Order("id asc").Find(&cols)
	catMap := make(map[uint]model.Category)
	activeCols := make([]model.Category, 0, len(cols))
	for _, c := range cols {
		catMap[c.ID] = c
		if !c.DeletedAt.Valid {
			activeCols = append(activeCols, c)
		}
	}

	var navs []model.NavCategory
	db.DB.Order("id asc").Find(&navs)
	navMap := make(map[uint]string)
	for _, nv := range navs {
		navMap[nv.ID] = nv.Name
	}

	var tags []model.Tag
	db.DB.Order("sort desc, id asc").Find(&tags)

	cid, _ := strconv.Atoi(ctx.Query("cid"))
	navID, _ := strconv.Atoi(ctx.DefaultQuery("classification_id", ctx.Query("nav_id")))
	tagID, _ := strconv.Atoi(ctx.Query("tag_id"))
	statusFilter := ctx.DefaultQuery("status", "all")
	switch statusFilter {
	case "published", "draft", "all":
	default:
		statusFilter = "all"
	}

	tx := db.DB.Model(&model.Article{})
	switch statusFilter {
	case "published":
		tx = tx.Where("status = ?", 1)
	case "draft":
		tx = tx.Where("status = ?", 0)
	}
	if q := ctx.Query("q"); q != "" {
		tx = tx.Where("title LIKE ?", "%"+q+"%")
	}
	if cid > 0 {
		tx = tx.Where("cid = ?", cid)
	} else if navID > 0 {
		// 按导航筛选：找出该导航下的所有专栏，再以 cid IN (...) 过滤
		navColIDs := make([]uint, 0)
		for _, c := range activeCols {
			if int(c.NavID) == navID {
				navColIDs = append(navColIDs, c.ID)
			}
		}
		if len(navColIDs) == 0 {
			tx = tx.Where("1 = 0")
		} else {
			tx = tx.Where("cid IN ?", navColIDs)
		}
	}
	if tagID > 0 {
		tx = tx.Where("id IN (SELECT article_id FROM article_tags WHERE tag_id = ?)", tagID)
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		ctx.String(http.StatusInternalServerError, "加载文章列表失败")
		return
	}
	totalPages := int(math.Ceil(float64(total) / float64(limit)))
	page = min(page, max(totalPages, 1))
	var articles []model.Article
	if err := tx.Preload("Category").Order("weight desc, COALESCE(published_at, created_at) desc, id desc").Offset((page - 1) * limit).Limit(limit).Find(&articles).Error; err != nil {
		ctx.String(http.StatusInternalServerError, "加载文章列表失败")
		return
	}

	// 计算 Tabs 计数：忽略 status，其余筛选（q/nav/column/tag）保持一致
	baseTx := db.DB.Model(&model.Article{})
	if q := ctx.Query("q"); q != "" {
		baseTx = baseTx.Where("title LIKE ?", "%"+q+"%")
	}
	if cid > 0 {
		baseTx = baseTx.Where("cid = ?", cid)
	} else if navID > 0 {
		navColIDs := make([]uint, 0)
		for _, c := range activeCols {
			if int(c.NavID) == navID {
				navColIDs = append(navColIDs, c.ID)
			}
		}
		if len(navColIDs) == 0 {
			baseTx = baseTx.Where("1 = 0")
		} else {
			baseTx = baseTx.Where("cid IN ?", navColIDs)
		}
	}
	if tagID > 0 {
		baseTx = baseTx.Where("id IN (SELECT article_id FROM article_tags WHERE tag_id = ?)", tagID)
	}
	var totalAll, totalPublished, totalDraft int64
	baseTx.Session(&gorm.Session{}).Count(&totalAll)
	baseTx.Session(&gorm.Session{}).Where("status = ?", 1).Count(&totalPublished)
	baseTx.Session(&gorm.Session{}).Where("status = ?", 0).Count(&totalDraft)

	createdAtMap := makeArticleTimeMap(articles, func(article model.Article) time.Time { return article.DisplayPublishedAt() })
	updatedAtMap := makeArticleTimeMap(articles, func(article model.Article) time.Time { return article.UpdatedAt })
	artTagsMap, err := loadListArticleTags(db.DB.WithContext(ctx.Request.Context()), articles)
	if err != nil {
		ctx.String(http.StatusInternalServerError, "加载文章标签失败")
		return
	}

	ctx.HTML(http.StatusOK, "post_list.html", gin.H{
		"active":                  "post_list",
		"articles":                articles,
		"CategoryMap":             catMap,
		"navMap":                  navMap,
		"navs":                    navs,
		"CreatedAtMap":            createdAtMap,
		"UpdatedAtMap":            updatedAtMap,
		"ArticleTagsMap":          artTagsMap,
		"columns":                 activeCols,
		"tags":                    tags,
		"q":                       ctx.Query("q"),
		"curNavID":                uint(navID),
		"currentClassificationID": uint(navID),
		"curCid":                  uint(cid),
		"curTagID":                uint(tagID),
		"statusFilter":            statusFilter,
		"tabCounts": gin.H{
			"all":       totalAll,
			"published": totalPublished,
			"draft":     totalDraft,
		},
		"totalPages": totalPages,
		"pageNums":   webutil.BuildPageNumbers(page, totalPages, 2),
		"page":       page,
	})
}

// DraftList 已下线：草稿箱功能合并到「文章列表 - 草稿 Tab」。
// 保留占位方法说明历史迁移，避免误恢复。

// buildColumnsAndTags 组装专栏与标签数据（供发布/编辑页的级联选择使用）
func buildColumnsAndTags() ([]model.Category, []model.Tag) {
	var cols []model.Category
	db.DB.Order("id asc").Find(&cols)
	var tags []model.Tag
	db.DB.Order("sort desc, id asc").Find(&tags)
	return cols, tags
}

// PostNew 发布页
func (p *PostController) PostNew(c *gin.Context) {
	cols, tags := buildColumnsAndTags()
	var navs []model.NavCategory
	db.DB.Order("id asc").Find(&navs)
	c.HTML(http.StatusOK, "post_new.html", gin.H{
		"active":           "new_post",
		"columns":          cols,
		"navs":             navs,
		"tags":             tags,
		"selectedTagNames": []string{},
	})
}

// PostEdit 编辑页
func (p *PostController) PostEdit(c *gin.Context) {
	var article model.Article
	if err := db.DB.Preload("Category").First(&article, c.Param("id")).Error; err != nil {
		c.Redirect(http.StatusFound, "/admin/post/list")
		return
	}

	cols, tags := buildColumnsAndTags()
	var navs []model.NavCategory
	db.DB.Order("id asc").Find(&navs)

	curCid := uint(article.Cid)
	hasActiveColumn := false
	var curNavID uint
	for _, col := range cols {
		if col.ID == curCid {
			hasActiveColumn = true
			curNavID = col.NavID
			break
		}
	}
	hasDeletedCategory := false
	deletedCategoryName := ""
	if article.Cid > 0 && !hasActiveColumn {
		var deletedCategory model.Category
		if err := db.DB.Unscoped().First(&deletedCategory, article.Cid).Error; err == nil && deletedCategory.DeletedAt.Valid {
			hasDeletedCategory = true
			deletedCategoryName = deletedCategory.Name
		}
	}

	selectedTagNames := make([]string, 0)
	for _, t := range loadArticleTags(article.ID) {
		selectedTagNames = append(selectedTagNames, t.Name)
	}

	c.HTML(http.StatusOK, "post_edit.html", gin.H{
		"active":                  "post_list",
		"article":                 article,
		"columns":                 cols,
		"navs":                    navs,
		"curNavID":                curNavID,
		"currentClassificationID": curNavID,
		"tags":                    tags,
		"curCid":                  curCid,
		"selectedTagNames":        selectedTagNames,
		"hasDeletedCategory":      hasDeletedCategory,
		"deletedCategoryName":     deletedCategoryName,
	})
}

// CreateArticle API (新增文章)
func (p *PostController) CreateArticle(c *gin.Context) {
	var article model.Article
	article.Title = c.PostForm("title")
	article.Slug = c.PostForm("slug")
	article.Desc = c.PostForm("desc")
	cid, _ := strconv.Atoi(c.PostForm("cid"))

	if cid <= 0 {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "保存失败：请务必选择文章所属专栏"})
		return
	}
	if err := ensureActiveCategoryExists(cid); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "保存失败：所选专栏不存在或已删除，请重新选择"})
		return
	}
	article.Cid = cid

	article.Content = c.PostForm("content")

	status, _ := strconv.Atoi(c.PostForm("status"))
	article.Status = status
	weight, _ := strconv.Atoi(c.DefaultPostForm("weight", "0"))
	article.Weight = weight
	if err := applyPostPresentation(c, &article); err != nil {
		webutil.Fail(c, 400, err.Error())
		return
	}

	if err := p.articleSvc.CreateArticle(&article, parseTagNames(c)); err != nil {
		removeFailedCover(c, article.Img)
		webutil.Fail(c, 500, "保存失败: "+err.Error())
		return
	}
	webutil.SuccessMsg(c, "操作成功")
}

// UpdateArticle API (更新文章)
func (p *PostController) UpdateArticle(c *gin.Context) {
	var article model.Article
	if err := db.DB.First(&article, c.Param("id")).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"msg": "文章不存在"})
		return
	}

	article.Title = c.PostForm("title")
	article.Slug = c.PostForm("slug")
	article.Desc = c.PostForm("desc")
	article.Content = c.PostForm("content")

	cid, _ := strconv.Atoi(c.PostForm("cid"))
	if cid <= 0 {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "更新失败：请重新选择有效的所属专栏"})
		return
	}
	if err := ensureActiveCategoryExists(cid); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "更新失败：所选专栏不存在或已删除，请重新选择"})
		return
	}
	article.Cid = cid
	weight, _ := strconv.Atoi(c.DefaultPostForm("weight", "0"))
	article.Weight = weight
	if err := applyPostPresentation(c, &article); err != nil {
		webutil.Fail(c, 400, err.Error())
		return
	}

	if err := p.articleSvc.UpdateArticle(&article, parseTagNames(c)); err != nil {
		removeFailedCover(c, article.Img)
		webutil.Fail(c, 500, "更新失败: "+err.Error())
		return
	}
	webutil.SuccessMsg(c, "更新成功")
}

// GetArticleDetail API
func (p *PostController) GetArticleDetail(c *gin.Context) {
	var article model.Article
	if err := db.DB.First(&article, c.Param("id")).Error; err != nil {
		webutil.Fail(c, 404, "未找到")
		return
	}
	webutil.Success(c, article)
}

// PublishDraft API
func (p *PostController) PublishDraft(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	affected, err := service.SetArticlePublication(db.DB.WithContext(c.Request.Context()), []int{id}, true)
	if err != nil {
		webutil.Fail(c, 500, "发布失败")
		return
	}
	if affected == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "发布失败：草稿不存在或已发布"})
		return
	}
	webutil.SuccessMsg(c, "发布成功")
}

// UnpublishArticle API: 撤回/下架已发布文章
func (p *PostController) UnpublishArticle(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	affected, err := service.SetArticlePublication(db.DB.WithContext(c.Request.Context()), []int{id}, false)
	if err != nil {
		webutil.Fail(c, 500, "撤回失败")
		return
	}
	if affected == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "撤回失败：文章不存在或未发布"})
		return
	}
	webutil.SuccessMsg(c, "撤回成功")
}

// DeleteArticle 真正的软删除
func (p *PostController) DeleteArticle(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if err := p.articleSvc.DeleteArticle(uint(id)); err != nil {
		webutil.Fail(c, 500, "删除失败")
		return
	}
	webutil.SuccessMsg(c, "已移入回收站")
}

func (p *PostController) BatchDeleteArticle(c *gin.Context) {
	var req struct {
		Ids []uint `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"msg": "参数错误"})
		return
	}
	if len(req.Ids) == 0 {
		webutil.Fail(c, 400, "请选择要删除的文章")
		return
	}
	if err := service.SoftDeleteArticles(db.DB.WithContext(c.Request.Context()), req.Ids); err != nil {
		webutil.Fail(c, 500, "批量删除失败")
		return
	}
	webutil.SuccessMsg(c, "批量删除成功")
}

// BatchPublishArticle 批量发布（仅将草稿状态的文章置为已发布）
//
// 只影响 status = 0 的文章（草稿）。首次发布时同步补写 published_at；
// 若曾经发布过则保留原发布时间。返回本次实际影响的行数。
func (p *PostController) BatchPublishArticle(c *gin.Context) {
	var req struct {
		Ids []int `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数错误")
		return
	}
	if len(req.Ids) == 0 {
		webutil.Fail(c, 400, "请选择要发布的文章")
		return
	}
	affected, err := service.SetArticlePublication(db.DB.WithContext(c.Request.Context()), req.Ids, true)
	if err != nil {
		webutil.Fail(c, 500, "批量发布失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"msg":  "批量发布成功",
		"data": gin.H{"affected": affected},
	})
}

// BatchUnpublishArticle API: 批量撤回（将已发布文章改为草稿）
// 只影响 status = 1 的文章（已发布），草稿自动跳过。返回实际影响行数。
func (p *PostController) BatchUnpublishArticle(c *gin.Context) {
	var req struct {
		Ids []int `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数错误")
		return
	}
	if len(req.Ids) == 0 {
		webutil.Fail(c, 400, "请选择要撤回的文章")
		return
	}
	affected, err := service.SetArticlePublication(db.DB.WithContext(c.Request.Context()), req.Ids, false)
	if err != nil {
		webutil.Fail(c, 500, "批量撤回失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"msg":  "批量撤回成功",
		"data": gin.H{"affected": affected},
	})
}

// MoveArticle API: 将文章移动到另一个专栏
//
// 移动后会重新计算文章的标签：仅保留「全局标签」（CategoryID = 0）以及
// 归属于「目标专栏」的标签，丢弃仅属于旧专栏（或其他专栏）的标签关联。
// 全部操作在单个事务内完成，任一步骤失败则整体回滚。
func (p *PostController) MoveArticle(c *gin.Context) {
	var req struct {
		ArticleID uint `json:"article_id"`
		Cid       int  `json:"cid"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数错误")
		return
	}
	if req.ArticleID == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "移动失败：请选择要移动的文章"})
		return
	}
	if req.Cid < 0 {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "移动失败：目标专栏参数非法"})
		return
	}

	var article model.Article
	if err := db.DB.First(&article, req.ArticleID).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "移动失败：文章不存在"})
		return
	}
	// cid > 0 时校验目标专栏有效；cid == 0 表示「暂不挂载专栏」，无需校验
	if req.Cid > 0 {
		if err := ensureActiveCategoryExists(req.Cid); err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "移动失败：目标专栏不存在或已删除，请重新选择"})
			return
		}
	}
	if article.Cid == req.Cid {
		msg := "移动失败：文章已在该专栏下"
		if req.Cid == 0 {
			msg = "移动失败：文章当前已是「暂不挂载专栏」状态"
		}
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": msg})
		return
	}

	if err := db.DB.Transaction(func(tx *gorm.DB) error {
		// 1. 更新文章所属专栏（cid）
		if err := tx.Model(&model.Article{}).Where("id = ?", article.ID).Update("cid", req.Cid).Error; err != nil {
			return err
		}
		// 2. 清理在新专栏下不再有效的标签关联：
		//    删除那些「绑定了具体专栏、且该专栏不是目标专栏」的标签关联，
		//    从而仅保留全局标签（category_id = 0）与目标专栏（category_id = ?）下的标签。
		if err := tx.Exec(
			"DELETE FROM article_tags WHERE article_id = ? AND tag_id IN (SELECT id FROM tags WHERE category_id <> 0 AND category_id <> ?)",
			article.ID, req.Cid,
		).Error; err != nil {
			return err
		}
		return nil
	}); err != nil {
		webutil.Fail(c, 500, "移动失败："+err.Error())
		return
	}

	webutil.SuccessMsg(c, "移动成功")
}

func (p *PostController) GetArticles(c *gin.Context) {
	var list []model.Article
	db.DB.Find(&list)
	webutil.Success(c, list)
}

func makeArticleTimeMap(articles []model.Article, pick func(model.Article) time.Time) map[uint]string {
	result := make(map[uint]string, len(articles))
	for _, article := range articles {
		selected := pick(article)
		if selected.IsZero() {
			selected = article.DisplayPublishedAt()
		}
		if selected.IsZero() && !article.UpdatedAt.IsZero() {
			selected = article.UpdatedAt
		}
		if selected.IsZero() {
			result[article.ID] = "--"
			continue
		}
		result[article.ID] = selected.Format("2006-01-02 15:04")
	}
	return result
}

func ensureActiveCategoryExists(cid int) error {
	var category model.Category
	return db.DB.First(&category, cid).Error
}

// A selected cover is persisted with the article save, leaving the previous
// cover untouched when editing is cancelled or a save fails.
func applyPostPresentation(c *gin.Context, article *model.Article) error {
	article.Weight = min(9999, max(0, article.Weight))
	if _, present := c.GetPostForm("pin_present"); present {
		article.IsPinned = c.PostForm("is_pinned") == "1"
	}
	if c.PostForm("cover_remove") == "1" {
		article.Img = ""
	}
	if !strings.HasPrefix(c.ContentType(), "multipart/form-data") {
		return nil
	}
	file, err := c.FormFile("cover_file")
	if err == http.ErrMissingFile {
		return nil
	}
	if err != nil {
		return fmt.Errorf("无法读取封面文件")
	}
	if file.Size <= 0 || file.Size > maxImageSize {
		return fmt.Errorf("封面请使用 5MB 以内的 JPG、PNG 或 WebP 图片")
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	mime := map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp"}[ext]
	if mime == "" {
		return fmt.Errorf("封面仅支持 JPG、PNG 和 WebP")
	}
	reader, err := file.Open()
	if err != nil {
		return fmt.Errorf("无法读取封面文件")
	}
	defer reader.Close()
	buf := make([]byte, 512)
	n, err := reader.Read(buf)
	if err != nil && err != io.EOF {
		return fmt.Errorf("封面文件读取失败")
	}
	if http.DetectContentType(buf[:n]) != mime {
		return fmt.Errorf("封面内容与文件类型不匹配")
	}
	imageURL, err := storeUploadedImage("cover-*"+ext, io.MultiReader(bytes.NewReader(buf[:n]), reader))
	if err != nil {
		_ = c.Error(err)
		return fmt.Errorf("保存封面失败")
	}
	article.Img = imageURL
	c.Set("newCoverPath", article.Img)
	return nil
}

func removeFailedCover(c *gin.Context, imageURL string) {
	if path, ok := c.Get("newCoverPath"); ok && path == imageURL {
		_ = os.Remove("." + imageURL)
	}
}

func (p *PostController) TogglePin(c *gin.Context) {
	var request struct {
		Pinned *bool `json:"pinned" binding:"required"`
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, strconv.IntSize)
	if err != nil || id == 0 || c.ShouldBindJSON(&request) != nil {
		webutil.Fail(c, 400, "参数错误")
		return
	}
	err = service.SetHomePin(db.DB.WithContext(c.Request.Context()), uint(id), *request.Pinned)
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		webutil.Fail(c, 404, "文章不存在")
	case errors.Is(err, service.ErrHomePinDraft):
		webutil.Fail(c, 400, err.Error())
	case err != nil:
		webutil.Fail(c, 500, "置顶设置失败")
	default:
		webutil.SuccessMsg(c, "置顶设置已更新")
	}
}

func (p *PostController) HomePins(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	items, err := service.ListHomePins(db.DB.WithContext(c.Request.Context()))
	if err != nil {
		webutil.Fail(c, 500, "读取置顶列表失败")
		return
	}
	webutil.Success(c, items)
}

func (p *PostController) MoveHomePin(c *gin.Context) {
	var input struct {
		ID        uint   `json:"id" binding:"required"`
		Neighbor  uint   `json:"neighbor_id" binding:"required"`
		Direction string `json:"direction" binding:"oneof=up down"`
	}
	if c.ShouldBindJSON(&input) != nil {
		webutil.Fail(c, 400, "无效的置顶排序操作")
		return
	}
	offset := 1
	if input.Direction == "up" {
		offset = -1
	}
	items, err := service.MoveHomePin(db.DB.WithContext(c.Request.Context()), input.ID, input.Neighbor, offset)
	switch {
	case errors.Is(err, service.ErrHomePinConflict):
		webutil.Fail(c, 409, err.Error())
	case err != nil:
		webutil.Fail(c, 500, "保存排序失败，请稍后重试")
	default:
		webutil.Success(c, items)
	}
}
