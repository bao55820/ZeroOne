package model

import (
	"errors"
	"time"
	"zeroone/db"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

// LegacySiteVisits reads the frozen counter for old /site/stats clients.
// New installations do not create this table.
func LegacySiteVisits(database *gorm.DB) (uint64, error) {
	var counter struct{ Visits uint64 }
	err := database.Table("site_statistics").Select("visits").Where("id = ?", 1).Take(&counter).Error
	var mysqlErr *mysqlDriver.MySQLError
	if errors.Is(err, gorm.ErrRecordNotFound) || (errors.As(err, &mysqlErr) && mysqlErr.Number == 1146) {
		return 0, nil
	}
	return counter.Visits, err
}

// TotalArticleReads sums the same article records used by the dashboard.
func TotalArticleReads(database *gorm.DB) (int64, error) {
	var total int64
	err := database.Model(&Article{}).Select("COALESCE(SUM(read_count), 0)").Scan(&total).Error
	return total, err
}

func LatestContentUpdate(setting Setting) time.Time {
	latest := setting.CreatedAt
	if setting.ProfileUpdatedAt != nil && setting.ProfileUpdatedAt.After(latest) {
		latest = *setting.ProfileUpdatedAt
	}
	var article Article
	if db.DB != nil {
		db.DB.Select("created_at", "updated_at").Where("status = ?", 1).
			Order("COALESCE(updated_at, created_at) desc").Limit(1).Find(&article)
	}
	updated := article.UpdatedAt
	if updated.IsZero() {
		updated = article.CreatedAt
	}
	if updated.After(latest) {
		latest = updated
	}
	return latest
}
