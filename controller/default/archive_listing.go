package _default

import (
	"net/url"
	"strconv"
	"time"

	"gorm.io/gorm"
	"zeroone/model"
)

const homeRecentCount = 5
const archivePageSize = 20

func recentHomeArticles(database *gorm.DB) ([]model.Article, int64, error) {
	var articles []model.Article
	var total int64
	query := database.Model(&model.Article{}).Where("status = ?", 1)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Select("id", "title", "slug", "img", "cid", "desc", "read_count", "published_at", "created_at", "updated_at").
		Preload("Category").Order("COALESCE(published_at, created_at) desc, id desc").
		Limit(homeRecentCount).Find(&articles).Error
	return articles, total, err
}

type archiveListing struct {
	Articles   []model.Article
	Total      int64
	Page       int
	TotalPages int
	TargetDate string
}

func loadArchiveListing(database *gorm.DB, values url.Values) (archiveListing, error) {
	result := archiveListing{Page: 1}
	query := func() *gorm.DB {
		return database.Model(&model.Article{}).Where("status = ?", 1).
			Where("COALESCE(published_at, created_at) IS NOT NULL")
	}
	if err := query().Count(&result.Total).Error; err != nil {
		return result, err
	}
	result.TotalPages = int((result.Total + archivePageSize - 1) / archivePageSize)
	if result.TotalPages > 0 {
		page, err := strconv.Atoi(values.Get("page"))
		if err == nil && page > 1 {
			result.Page = min(page, result.TotalPages)
		}
	}
	limit := archivePageSize
	// Locate the day within the full timeline, keeping every article from that
	// day together even when it crosses the normal page boundary.
	if day, err := time.Parse("2006-01-02", values.Get("date")); err == nil {
		start, end := day.Format("2006-01-02"), day.AddDate(0, 0, 1).Format("2006-01-02")
		var newer, sameDay int64
		if err := query().Where("COALESCE(published_at, created_at) >= ? AND COALESCE(published_at, created_at) < ?", start, end).Count(&sameDay).Error; err != nil {
			return result, err
		}
		if sameDay > 0 {
			if err := query().Where("COALESCE(published_at, created_at) >= ?", end).Count(&newer).Error; err != nil {
				return result, err
			}
			result.Page = int(newer)/archivePageSize + 1
			result.TargetDate = start
			limit = max(limit, int(newer+sameDay)-(result.Page-1)*archivePageSize)
		}
	}
	err := query().Select("id", "title", "slug", "published_at", "created_at").
		Order("COALESCE(published_at, created_at) desc, id desc").
		Offset((result.Page - 1) * archivePageSize).Limit(limit).Find(&result.Articles).Error
	return result, err
}

// Zero is a gap marker, keeping the navigation bounded even with many pages.
func archivePageNumbers(page, total int) []int {
	pages := []int{}
	if total < 1 {
		return pages
	}
	candidates := []int{1}
	for n := max(2, page-2); n <= min(total-1, page+2); n++ {
		candidates = append(candidates, n)
	}
	if total > 1 {
		candidates = append(candidates, total)
	}
	previous := 0
	for _, n := range candidates {
		if previous != 0 && n > previous+1 {
			pages = append(pages, 0)
		}
		pages = append(pages, n)
		previous = n
	}
	return pages
}
