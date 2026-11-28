package admin

import (
	"context"
	"net/http"
	"sync"
	"time"
	"zeroone/db"
	"zeroone/model"

	"github.com/gin-gonic/gin"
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

	var stats dashboardStats
	var wg sync.WaitGroup
	wg.Add(4)

	go func() {
		defer wg.Done()
		db.DB.WithContext(ctx).Model(&model.Article{}).Where("status = ?", 1).Count(&stats.TotalArticles)
	}()

	go func() {
		defer wg.Done()
		db.DB.WithContext(ctx).Model(&model.Article{}).Select("COALESCE(SUM(read_count), 0)").Scan(&stats.TotalViews)
	}()

	go func() {
		defer wg.Done()
		db.DB.WithContext(ctx).Model(&model.Article{}).Where("status = ?", 0).Count(&stats.DraftArticles)
	}()

	go func() {
		defer wg.Done()
		db.DB.WithContext(ctx).Model(&model.Category{}).Where("nav_id <> ?", 0).Count(&stats.TotalColumns)
	}()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		c.JSON(http.StatusOK, stats)
	case <-ctx.Done():
		c.JSON(http.StatusGatewayTimeout, gin.H{"code": 504, "msg": "数据统计查询超时"})
	}
}
