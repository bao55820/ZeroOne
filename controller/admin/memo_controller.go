package admin

import (
	"net/http"
	"strings"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/webutil"

	"github.com/gin-gonic/gin"
)

type MemoController struct{}

func NewMemoController() *MemoController {
	return &MemoController{}
}

// Create POST /api/v1/admin/memos
func (m *MemoController) Create(c *gin.Context) {
	var req struct {
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数错误")
		return
	}

	content := strings.TrimSpace(req.Content)
	if content == "" {
		c.JSON(http.StatusOK, gin.H{"code": 400, "msg": "请输入便签内容"})
		return
	}

	memo := model.Memo{Content: content}
	if err := db.DB.Create(&memo).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "保存失败"})
		return
	}

	webutil.Success(c, memo)
}

// List GET /api/v1/admin/memos
func (m *MemoController) List(c *gin.Context) {
	var memos []model.Memo
	if err := db.DB.Order("created_at desc").Limit(20).Find(&memos).Error; err != nil {
		webutil.Fail(c, 500, "获取便签失败")
		return
	}

	webutil.Success(c, memos)
}

// Update PUT /api/v1/admin/memos/:id
func (m *MemoController) Update(c *gin.Context) {
	var req struct {
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		webutil.Fail(c, 400, "参数错误")
		return
	}

	content := strings.TrimSpace(req.Content)
	if content == "" {
		c.JSON(http.StatusOK, gin.H{"code": 400, "msg": "请输入便签内容"})
		return
	}

	res := db.DB.Model(&model.Memo{}).Where("id = ?", c.Param("id")).Update("content", content)
	if res.Error != nil {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "更新失败"})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "便签不存在"})
		return
	}

	webutil.SuccessMsg(c, "便签已更新")
}

// Delete DELETE /api/v1/admin/memos/:id
func (m *MemoController) Delete(c *gin.Context) {
	res := db.DB.Delete(&model.Memo{}, c.Param("id"))
	if res.Error != nil {
		c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "删除失败"})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "便签不存在"})
		return
	}

	webutil.SuccessMsg(c, "便签已删除")
}
