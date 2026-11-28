package admin

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
	"zeroone/db"
	"zeroone/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NavController 一级分类管理。保留旧模型与 API 路径以兼容已有数据。
type NavController struct{}

func NewNavController() *NavController { return &NavController{} }

// Index 顶部导航列表
func (n *NavController) Index(ctx *gin.Context) {
	var navs []model.NavCategory
	db.DB.Order("id asc").Find(&navs)

	counts := make(map[uint]int64)
	for _, nv := range navs {
		var c int64
		db.DB.Model(&model.Category{}).Where("nav_id = ?", nv.ID).Count(&c)
		counts[nv.ID] = c
	}
	ctx.HTML(http.StatusOK, "nav_list.html", gin.H{"active": "nav_list", "navs": navs, "counts": counts})
}

// AddPage 新增页
func (n *NavController) AddPage(ctx *gin.Context) {
	ctx.HTML(http.StatusOK, "nav_add.html", gin.H{"active": "nav_add"})
}

// EditPage 编辑页
func (n *NavController) EditPage(ctx *gin.Context) {
	var nav model.NavCategory
	if err := db.DB.First(&nav, ctx.Param("id")).Error; err != nil {
		ctx.Redirect(http.StatusFound, "/admin/nav/list")
		return
	}
	ctx.HTML(http.StatusOK, "nav_edit.html", gin.H{"active": "nav_list", "nav": nav})
}

// GetNavs API: 获取所有顶部导航
func (n *NavController) GetNavs(ctx *gin.Context) {
	var navs []model.NavCategory
	db.DB.Order("id asc").Find(&navs)
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "data": navs})
}

// Create 创建顶部导航
func (n *NavController) Create(ctx *gin.Context) {
	var dto struct {
		Name string `form:"name" json:"name"`
		Show bool   `form:"show" json:"show"`
	}
	if err := ctx.ShouldBind(&dto); err != nil || strings.TrimSpace(dto.Name) == "" || utf8.RuneCountInString(dto.Name) > 50 {
		ctx.JSON(http.StatusOK, gin.H{"code": 400, "msg": "分类名称必填，最多 50 字"})
		return
	}
	nav := model.NavCategory{Name: strings.TrimSpace(dto.Name), Show: dto.Show}
	if err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&nav).Error; err != nil {
			return err
		}
		if !dto.Show {
			return tx.Model(&nav).Update("show_in_nav", false).Error
		}
		return nil
	}); err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "创建失败: " + err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "msg": "创建成功", "data": gin.H{"id": nav.ID}})
}

// Update 更新顶部导航
func (n *NavController) Update(ctx *gin.Context) {
	id := ctx.Param("id")
	var dto struct {
		Name string `form:"name" json:"name"`
		Show bool   `form:"show" json:"show"`
	}
	if err := ctx.ShouldBind(&dto); err != nil || strings.TrimSpace(dto.Name) == "" || utf8.RuneCountInString(dto.Name) > 50 {
		ctx.JSON(http.StatusOK, gin.H{"code": 400, "msg": "分类名称必填，最多 50 字"})
		return
	}
	var existing model.NavCategory
	if err := db.DB.First(&existing, id).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 400, "msg": "分类不存在"})
		return
	}
	if err := db.DB.Model(&model.NavCategory{}).Where("id = ?", id).Updates(map[string]interface{}{
		"name": strings.TrimSpace(dto.Name), "show_in_nav": dto.Show,
	}).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "更新失败: " + err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "msg": "更新成功"})
}

// Delete 删除空分类；有关联专栏的分类须先转移其下专栏。
func (n *NavController) Delete(ctx *gin.Context) {
	id, parseErr := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if parseErr != nil || id == 0 {
		ctx.JSON(http.StatusOK, gin.H{"code": 400, "msg": "请选择有效的分类"})
		return
	}
	if err := db.DB.Transaction(func(tx *gorm.DB) error {
		var classification model.NavCategory
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&classification, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("分类不存在或已删除，请刷新列表")
			}
			return errors.New("分类检查失败，请稍后重试")
		}
		var count int64
		if err := tx.Model(&model.Category{}).Where("nav_id = ?", id).Count(&count).Error; err != nil {
			return errors.New("关联专栏检查失败，请稍后重试")
		}
		if count > 0 {
			return fmt.Errorf("该分类下仍有 %d 个专栏，请先转移专栏后再删除", count)
		}
		return tx.Delete(&classification).Error
	}); err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "删除失败: " + err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "msg": "删除成功"})
}
