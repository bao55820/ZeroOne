package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/logger"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type DashboardController struct{}

func NewDashboardController() *DashboardController {
	return &DashboardController{}
}

type dashboardStats struct {
	TotalArticles int64 `json:"total_articles"`
	TotalViews    int64 `json:"total_views"`
	DraftArticles int64 `json:"draft_articles"`
	TotalColumns  int64 `json:"total_columns"`
}

// Stats GET /admin/api/dashboard/stats
func (d *DashboardController) Stats(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()

	stats, err := queryDashboardStats(db.DB.WithContext(ctx))
	if err != nil {
		logger.Errorf("加载仪表盘统计失败: %v", err)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			c.JSON(http.StatusGatewayTimeout, gin.H{"code": 504, "msg": "数据统计查询超时"})
			return
		}
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": 503, "msg": "数据统计暂不可用"})
		return
	}
	c.JSON(http.StatusOK, stats)
}

func queryDashboardStats(database *gorm.DB) (dashboardStats, error) {
	var stats dashboardStats
	var counts []struct {
		Status int
		Total  int64
	}
	if err := database.Model(&model.Article{}).Select("status, COUNT(*) AS total").
		Where("status IN ?", []int{0, 1}).Group("status").Scan(&counts).Error; err != nil {
		return dashboardStats{}, fmt.Errorf("文章数量: %w", err)
	}
	for _, count := range counts {
		switch count.Status {
		case 0:
			stats.DraftArticles = count.Total
		case 1:
			stats.TotalArticles = count.Total
		}
	}
	var err error
	if stats.TotalViews, err = model.TotalArticleReads(database); err != nil {
		return dashboardStats{}, fmt.Errorf("全站阅读量: %w", err)
	}
	if err := database.Model(&model.Category{}).Where("nav_id <> ?", 0).Count(&stats.TotalColumns).Error; err != nil {
		return dashboardStats{}, fmt.Errorf("专栏数量: %w", err)
	}
	return stats, nil
}
