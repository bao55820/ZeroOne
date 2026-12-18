package admin

/*
回收站控制器：专门负责回收站列表显示、文章还原、彻底删除
*/
import (
	"math"
	"net/http"
	"strconv"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/webutil"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RecycleController struct{}

func NewRecycleController() *RecycleController {
	return &RecycleController{}
}

// RecycleBinList 回收站页面
func (r *RecycleController) RecycleBinList(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 {
		page = 1
	}
	limit := 10
	keyword := c.Query("q")

	// 包含已删除的专栏、导航，保留回收站中的原所属信息。
	var allCats []model.Category
	conn := db.DB.WithContext(c.Request.Context())
	if err := conn.Unscoped().Find(&allCats).Error; err != nil {
		c.String(http.StatusInternalServerError, "加载回收站失败")
		return
	}
	catMap := make(map[uint]model.Category)
	for _, cat := range allCats {
		catMap[cat.ID] = cat
	}
	var navs []model.NavCategory
	if err := conn.Unscoped().Find(&navs).Error; err != nil {
		c.String(http.StatusInternalServerError, "加载回收站失败")
		return
	}
	navMap := make(map[uint]string, len(navs))
	for _, nav := range navs {
		navMap[nav.ID] = nav.Name
	}

	// 2. 查询已软删除的文章 (DeletedAt IS NOT NULL)
	tx := recycledArticleQuery(conn)
	if keyword != "" {
		tx = tx.Where("title LIKE ?", "%"+keyword+"%")
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		c.String(http.StatusInternalServerError, "加载回收站失败")
		return
	}

	totalPages := int(math.Ceil(float64(total) / float64(limit)))
	page = min(page, max(totalPages, 1))
	var list []model.Article
	if err := tx.Order("deleted_at DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&list).Error; err != nil {
		c.String(http.StatusInternalServerError, "加载回收站失败")
		return
	}
	articleTagsMap, err := loadListArticleTags(conn, list)
	if err != nil {
		c.String(http.StatusInternalServerError, "加载文章标签失败")
		return
	}

	c.HTML(http.StatusOK, "recycle_bin.html", gin.H{
		"active":         "recycle_bin",
		"articles":       list,
		"CategoryMap":    catMap,
		"navMap":         navMap,
		"ArticleTagsMap": articleTagsMap,
		"q":              keyword,
		"page":           page,
		"totalPages":     totalPages,
		"pageNums":       webutil.BuildPageNumbers(page, totalPages, 2),
	})
}

// RestoreArticle API: 还原文章
func (r *RecycleController) RestoreArticle(c *gin.Context) {
	var req struct {
		IDs []uint `json:"ids" binding:"required,min=1"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数错误")
		return
	}
	result := recycledArticleQuery(db.DB.WithContext(c.Request.Context())).Where("id IN ?", req.IDs).
		Updates(map[string]any{"deleted_at": nil, "is_pinned": false, "home_pin_rank": 0})
	if result.Error != nil {
		webutil.Fail(c, 500, "还原失败")
		return
	}
	if result.RowsAffected == 0 {
		webutil.Fail(c, 404, "选中的文章已不在回收站，请刷新列表")
		return
	}
	webutil.SuccessMsg(c, "还原成功")
}

// HardDeleteArticle API: 彻底删除
func (r *RecycleController) HardDeleteArticle(c *gin.Context) {
	var req struct {
		IDs []uint `json:"ids" binding:"required,min=1"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数错误")
		return
	}

	if err := purgeRecycledArticles(db.DB.WithContext(c.Request.Context()), req.IDs); err != nil {
		webutil.Fail(c, 500, "彻底删除失败")
		return
	}

	webutil.SuccessMsg(c, "已彻底删除")
}

// ClearAllArticles API: 清空文章回收站（彻底删除全部软删除文章）
func (r *RecycleController) ClearAllArticles(c *gin.Context) {
	if err := purgeRecycledArticles(db.DB.WithContext(c.Request.Context()), nil); err != nil {
		webutil.Fail(c, 500, "清空失败")
		return
	}
	webutil.SuccessMsg(c, "文章回收站已清空")
}

func recycledArticleQuery(conn *gorm.DB) *gorm.DB {
	return conn.Unscoped().Model(&model.Article{}).Where("deleted_at IS NOT NULL")
}

// requestedIDs 为 nil 时清空回收站，其余情况只处理选中的软删除文章。
func purgeRecycledArticles(conn *gorm.DB, requestedIDs []uint) error {
	return conn.Transaction(func(tx *gorm.DB) error {
		// 锁住符合条件的文章，避免清理关联时被并发还原。
		query := recycledArticleQuery(tx).Clauses(clause.Locking{Strength: "UPDATE"})
		if requestedIDs != nil {
			query = query.Where("id IN ?", requestedIDs)
		}
		var ids []uint
		if err := query.Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}

		var tagIDs []uint
		if err := tx.Table("article_tags").
			Where("article_id IN ?", ids).
			Distinct().
			Pluck("tag_id", &tagIDs).Error; err != nil {
			return err
		}

		// 清理关联表
		if err := tx.Exec("DELETE FROM article_tags WHERE article_id IN (?)", ids).Error; err != nil {
			return err
		}
		// 物理删除
		if err := recycledArticleQuery(tx).Where("id IN ?", ids).Delete(&model.Article{}).Error; err != nil {
			return err
		}
		return deleteOrphanTags(tx, tagIDs)
	})
}

// deleteOrphanTags 仅在文章硬删除后调用：删除本次受影响、且已不再被任何文章引用的标签。
func deleteOrphanTags(tx *gorm.DB, tagIDs []uint) error {
	if len(tagIDs) == 0 {
		return nil
	}
	return tx.Exec(`
		DELETE FROM tags
		WHERE id IN (?)
		AND NOT EXISTS (
			SELECT 1 FROM article_tags WHERE article_tags.tag_id = tags.id
		)
	`, tagIDs).Error
}
