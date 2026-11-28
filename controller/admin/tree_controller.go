package admin

import (
	"net/http"
	"zeroone/db"
	"zeroone/model"

	"github.com/gin-gonic/gin"
)

// TreeController 导航标签树：将顶部导航（第一层）/ 专栏（第二层）/ 标签（第三层）
// 三类资源聚合为同一棵树进行统一管理。仅做聚合读取，写操作复用既有的
// nav / category / tag 接口，不改变其行为。
type TreeController struct{}

func NewTreeController() *TreeController { return &TreeController{} }

// Index renders column management with classification tabs.
func (t *TreeController) Index(ctx *gin.Context) {
	if ctx.Query("create") == "classification" || ctx.Query("edit") == "classification" {
		ctx.Redirect(http.StatusFound, "/admin/classifications?"+ctx.Request.URL.RawQuery)
		return
	}
	ctx.HTML(http.StatusOK, "nav_tree.html", gin.H{"active": "nav_tree"})
}

func (t *TreeController) Classifications(ctx *gin.Context) {
	ctx.HTML(http.StatusOK, "nav_tree.html", gin.H{"classificationManagement": true})
}

// GetTree API: 一次性返回整棵导航标签树
//
// 返回结构：
//
//	{ code:200, data:{
//	    navs:[{id,name,sort,show,columns:[{id,name,sort,desc,nav_id,
//	        tags:[{id,name,sort,category_id}]}]}],
//	    unmountedColumns:[ ...同 column 结构 (nav_id=0)... ],
//	    globalTags:[{id,name,sort,category_id} (category_id=0)]
//	}}
func (t *TreeController) GetTree(ctx *gin.Context) {
	var navs []model.NavCategory
	if err := db.DB.Order("id asc").Find(&navs).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "分类加载失败"})
		return
	}

	var cols []model.Category
	if err := db.DB.Order("id asc").Find(&cols).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "专栏加载失败"})
		return
	}

	type articleCountRow struct {
		Cid   int
		Count int64
	}
	var articleCounts []articleCountRow
	if err := db.DB.Model(&model.Article{}).Select("cid, COUNT(*) AS count").Group("cid").Scan(&articleCounts).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "文章数量加载失败"})
		return
	}
	articleCountByCol := make(map[uint]int64, len(articleCounts))
	for _, row := range articleCounts {
		if row.Cid > 0 {
			articleCountByCol[uint(row.Cid)] = row.Count
		}
	}

	var tags []model.Tag
	if err := db.DB.Order("sort desc, id asc").Find(&tags).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 500, "msg": "标签加载失败"})
		return
	}
	validGroups := make(map[uint]bool, len(navs))
	for _, nav := range navs {
		validGroups[nav.ID] = true
	}

	// 标签按所属专栏分组（CategoryID -> []tag）
	tagsByCol := make(map[uint][]gin.H)
	globalTags := []gin.H{}
	for _, tg := range tags {
		node := gin.H{
			"id":          tg.ID,
			"name":        tg.Name,
			"sort":        tg.Sort,
			"category_id": tg.CategoryID,
		}
		if tg.CategoryID == 0 {
			globalTags = append(globalTags, node)
		} else {
			tagsByCol[tg.CategoryID] = append(tagsByCol[tg.CategoryID], node)
		}
	}

	// 把专栏组装为 column 节点（带上其下标签）
	buildColumn := func(c model.Category) gin.H {
		colTags := tagsByCol[c.ID]
		if colTags == nil {
			colTags = []gin.H{}
		}
		return gin.H{
			"id":                c.ID,
			"name":              c.Name,
			"sort":              c.Sort,
			"desc":              c.Desc,
			"nav_id":            c.NavID,
			"classification_id": c.NavID,
			"show":              !c.Hidden,
			"orphaned":          c.NavID != 0 && !validGroups[c.NavID],
			"article_count":     articleCountByCol[c.ID],
			"tags":              colTags,
		}
	}

	// 专栏按所属导航分组（NavID -> []column）
	colsByNav := make(map[uint][]gin.H)
	unmountedColumns := []gin.H{}
	for _, c := range cols {
		node := buildColumn(c)
		if c.NavID == 0 || !validGroups[c.NavID] {
			unmountedColumns = append(unmountedColumns, node)
		} else {
			colsByNav[c.NavID] = append(colsByNav[c.NavID], node)
		}
	}

	// 组装导航节点
	navNodes := []gin.H{}
	for _, nv := range navs {
		columns := colsByNav[nv.ID]
		if columns == nil {
			columns = []gin.H{}
		}
		navNodes = append(navNodes, gin.H{
			"id":      nv.ID,
			"name":    nv.Name,
			"sort":    nv.Sort,
			"show":    nv.Show,
			"columns": columns,
		})
	}

	ctx.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"navs":                navNodes,
			"categoryGroups":      navNodes,
			"unmountedColumns":    unmountedColumns,
			"unclassifiedColumns": unmountedColumns,
			"globalTags":          globalTags,
		},
	})
}
