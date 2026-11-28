package model

import (
	"time"
	"zeroone/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SiteStatistic struct {
	ID        uint      `gorm:"primaryKey"`
	Visits    uint64    `gorm:"not null;default:0"`
	StartedAt time.Time `gorm:"not null"`
}

func (SiteStatistic) TableName() string { return "site_statistics" }

func InitSiteStatistics(database *gorm.DB) error {
	return database.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&SiteStatistic{ID: 1, StartedAt: time.Now()}).Error
}

func IncrementSiteVisit(database *gorm.DB) error {
	return database.Model(&SiteStatistic{}).Where("id = ?", 1).
		UpdateColumn("visits", gorm.Expr("visits + 1")).Error
}

func GetSiteStatistics() SiteStatistic {
	var statistics SiteStatistic
	if db.DB != nil {
		db.DB.Where("id = ?", 1).Find(&statistics)
	}
	return statistics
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
