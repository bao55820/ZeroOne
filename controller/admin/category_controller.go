package admin

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
	"zeroone/db"
	"zeroone/model"
	"zeroone/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func validateColumnFields(name, desc string, classificationID uint) error {
	if utf8.RuneCountInString(strings.TrimSpace(name)) > 50 || utf8.RuneCountInString(desc) > 200 {
		return fmt.Errorf("专栏名称最多 50 字，简介最多 200 字")
	}
	if classificationID != 0 {
		var classification model.NavCategory
		if err := db.DB.First(&classification, classificationID).Error; err != nil {
			return fmt.Errorf("所属分类不存在，请重新选择")
		}
	}
	return nil
}

// CategoryController 专栏（第二层）管理：文章的真正归属单元，挂载在某个顶部导航之下。
type CategoryController struct {
	catSvc *service.CategoryService
}

func NewCategoryController(s *service.CategoryService) *CategoryController {
	return &CategoryController{catSvc: s}
}

// Index 专栏列表（按所属导航分组展示）
func (c *CategoryController) Index(ctx *gin.Context) {
	var cols []model.Category
	db.DB.Order("id asc").Find(&cols)

	var navs []model.NavCategory
	db.DB.Order("id asc").Find(&navs)
	navMap := make(map[uint]string)
	for _, nv := range navs {
		navMap[nv.ID] = nv.Name
	}

	// 统计每个专栏下的标签数 / 文章数
	tagCounts := make(map[uint]int64)
	artCounts := make(map[uint]int64)
	for _, col := range cols {
		var tc, ac int64
		db.DB.Model(&model.Tag{}).Where("category_id = ?", col.ID).Count(&tc)
		db.DB.Model(&model.Article{}).Where("cid = ?", col.ID).Count(&ac)
		tagCounts[col.ID] = tc
		artCounts[col.ID] = ac
	}

	ctx.HTML(http.StatusOK, "cat_list.html", gin.H{
		"categories": cols,
		"navMap":     navMap,
		"tagCounts":  tagCounts,
		"artCounts":  artCounts,
		"active":     "cat_list",
	})
}

// AddPage 新增专栏页
func (c *CategoryController) AddPage(ctx *gin.Context) {
	var navs []model.NavCategory
	db.DB.Order("id asc").Find(&navs)
	ctx.HTML(http.StatusOK, "cat_add.html", gin.H{"active": "cat_add", "navs": navs})
}

// EditPage 编辑专栏页
func (c *CategoryController) EditPage(ctx *gin.Context) {
	id := ctx.Param("id")
	var category model.Category
	if err := db.DB.First(&category, id).Error; err != nil {
		ctx.Redirect(http.StatusFound, "/admin/cat/list")
		return
	}
	var navs []model.NavCategory
	db.DB.Order("id asc").Find(&navs)
	ctx.HTML(http.StatusOK, "cat_edit.html", gin.H{"active": "cat_list", "category": category, "navs": navs})
}

// GetCategories API: 获取所有专栏
func (c *CategoryController) GetCategories(ctx *gin.Context) {
	var list []model.Category
	db.DB.Order("id asc").Find(&list)
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "data": list})
}

// Create 创建专栏
func (c *CategoryController) Create(ctx *gin.Context) {
	var dto struct {
		Name             string `form:"name" json:"name"`
		Desc             string `form:"desc" json:"desc"`
		NavID            uint   `form:"nav_id" json:"nav_id"`
		ClassificationID *uint  `form:"classification_id" json:"classification_id"`
	}
	if err := ctx.ShouldBind(&dto); err != nil || strings.TrimSpace(dto.Name) == "" {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "参数错误：专栏名称必填"})
		return
	}
	if dto.ClassificationID != nil {
		dto.NavID = *dto.ClassificationID
	}
	if err := validateColumnFields(dto.Name, dto.Desc, dto.NavID); err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 400, "msg": err.Error()})
		return
	}
	cat := model.Category{Name: strings.TrimSpace(dto.Name), Desc: strings.TrimSpace(dto.Desc), NavID: dto.NavID}
	if err := db.DB.Create(&cat).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "创建失败: " + err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "msg": "创建成功"})
}

// Update 更新专栏
func (c *CategoryController) Update(ctx *gin.Context) {
	id, _ := strconv.Atoi(ctx.Param("id"))
	var category model.Category
	if err := db.DB.First(&category, id).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "专栏不存在"})
		return
	}
	var dto struct {
		Name             string `form:"name" json:"name"`
		Desc             string `form:"desc" json:"desc"`
		NavID            uint   `form:"nav_id" json:"nav_id"`
		ClassificationID *uint  `form:"classification_id" json:"classification_id"`
	}
	if err := ctx.ShouldBind(&dto); err != nil || strings.TrimSpace(dto.Name) == "" {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "参数错误：专栏名称必填"})
		return
	}
	if dto.ClassificationID != nil {
		dto.NavID = *dto.ClassificationID
	}
	if err := validateColumnFields(dto.Name, dto.Desc, dto.NavID); err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 400, "msg": err.Error()})
		return
	}
	if err := db.DB.Model(&model.Category{}).Where("id = ?", id).Updates(map[string]interface{}{
		"name": strings.TrimSpace(dto.Name), "desc": strings.TrimSpace(dto.Desc), "nav_id": dto.NavID,
	}).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "更新失败: " + err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "msg": "更新成功"})
}

// UpdateVisibility updates only public display, preserving column membership and metadata.
func (c *CategoryController) UpdateVisibility(ctx *gin.Context) {
	var req struct {
		Show *bool `json:"show"`
	}
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || id == 0 || ctx.ShouldBindJSON(&req) != nil || req.Show == nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "展示参数错误"})
		return
	}
	var column model.Category
	if err := db.DB.First(&column, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			ctx.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "专栏不存在"})
		} else {
			ctx.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": "读取专栏失败"})
		}
		return
	}
	if err := db.DB.Model(&column).Update("hidden", !*req.Show).Error; err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": "更新展示设置失败"})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "msg": "前台展示设置已更新"})
}

// Delete 删除专栏（其下仍有文章时禁止删除；删除前将专栏标签降级为全局标签）
func (c *CategoryController) Delete(ctx *gin.Context) {
	id, _ := strconv.Atoi(ctx.Param("id"))
	var articleCount int64
	if err := db.DB.Model(&model.Article{}).Where("cid = ?", id).Count(&articleCount).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "关联文章检查失败"})
		return
	}
	if articleCount > 0 {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "删除失败：该专栏下仍有关联文章"})
		return
	}
	var category model.Category
	if err := db.DB.First(&category, id).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "专栏不存在"})
		return
	}
	if err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Tag{}).Where("category_id = ?", id).Update("category_id", 0).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Category{}, id).Error
	}); err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "删除失败: " + err.Error()})
		return
	}
	deleteLocalFile(category.IconUrl)
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "msg": "删除成功，专栏下标签已自动降级为全局标签"})
}

// BatchDelete 批量删除专栏（删除前将对应标签降级为全局标签）
func (c *CategoryController) BatchDelete(ctx *gin.Context) {
	var req struct {
		Ids []uint `json:"ids"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil || len(req.Ids) == 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "参数错误"})
		return
	}
	var categories []model.Category
	if len(req.Ids) > 0 {
		db.DB.Where("id IN ?", req.Ids).Find(&categories)
	}
	if err := db.DB.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.Article{}).Where("cid IN ?", req.Ids).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("所选专栏仍有 %d 篇关联文章，请先转移文章", count)
		}
		for _, id := range req.Ids {
			if err := tx.Model(&model.Tag{}).Where("category_id = ?", id).Update("category_id", 0).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&model.Category{}, req.Ids).Error
	}); err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "批量删除失败: " + err.Error()})
		return
	}
	for _, category := range categories {
		deleteLocalFile(category.IconUrl)
	}
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "msg": "批量删除成功，专栏下标签已自动降级为全局标签"})
}
