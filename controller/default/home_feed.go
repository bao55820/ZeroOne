package _default

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"zeroone/db"
	"zeroone/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const homeBatchSize = 8
const homePageSize = 10
const readingGridPageSize = 16

func readingListPageSize(query url.Values) int {
	size, err := strconv.Atoi(query.Get("limit"))
	if err != nil || size < 1 || size > 48 {
		return readingGridPageSize
	}
	return size
}

type homeSnapshot struct {
	IDs     []uint
	Expires time.Time
}

var homeSnapshots = struct {
	sync.Mutex
	Items map[string]homeSnapshot
}{Items: make(map[string]homeSnapshot)}

func homeOrderedIDs(database *gorm.DB) ([]uint, error) {
	var ids []uint
	err := database.Model(&model.Article{}).Where("status = ?", 1).
		Order("is_pinned desc, CASE WHEN is_pinned THEN weight ELSE 0 END desc, COALESCE(published_at, created_at) desc, id desc").
		Pluck("id", &ids).Error
	return ids, err
}

func saveHomeSnapshot(ids []uint) (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	key := hex.EncodeToString(random[:])
	homeSnapshots.Lock()
	defer homeSnapshots.Unlock()
	now := time.Now()
	for k, s := range homeSnapshots.Items {
		if s.Expires.Before(now) {
			delete(homeSnapshots.Items, k)
		}
	}
	// Bound memory without invalidating a fresh snapshot on every request.
	if len(homeSnapshots.Items) >= 256 {
		oldestKey := ""
		var oldest time.Time
		for k, s := range homeSnapshots.Items {
			if oldestKey == "" || s.Expires.Before(oldest) {
				oldestKey, oldest = k, s.Expires
			}
		}
		delete(homeSnapshots.Items, oldestKey)
	}
	homeSnapshots.Items[key] = homeSnapshot{IDs: ids, Expires: now.Add(30 * time.Minute)}
	return key, nil
}

func loadHomeBatch(database *gorm.DB, ids []uint, offset int) ([]model.Article, int, error) {
	return loadHomeArticles(database, ids, offset, homeBatchSize)
}

func loadHomeArticles(database *gorm.DB, ids []uint, offset, limit int) ([]model.Article, int, error) {
	end := min(offset+limit, len(ids))
	if offset >= end {
		return []model.Article{}, end, nil
	}
	var rows []model.Article
	err := database.Where("id IN ? AND status = ?", ids[offset:end], 1).
		Select("id", "title", "slug", "cid", "desc", "img", "is_pinned", "published_at", "created_at").
		Preload("Category").Preload("Tags", func(tx *gorm.DB) *gorm.DB { return tx.Order("sort desc, id asc") }).
		Find(&rows).Error
	if err != nil {
		return nil, offset, err
	}
	byID := make(map[uint]model.Article, len(rows))
	for _, a := range rows {
		byID[a.ID] = a
	}
	ordered := make([]model.Article, 0, len(rows))
	for _, id := range ids[offset:end] {
		if a, ok := byID[id]; ok {
			ordered = append(ordered, a)
		}
	}
	return ordered, end, nil
}

func homePageNumber(raw string, total int) (int, int) {
	pages := max(1, (total+homePageSize-1)/homePageSize)
	page, err := strconv.Atoi(raw)
	if err != nil {
		page = 1
	}
	return max(1, min(page, pages)), pages
}

// Zero marks a gap between the first/last page and the current page window.
func homePageLinks(page, pages int) []int {
	start, end := max(1, page-2), min(pages, page+2)
	links := []int{}
	if start > 1 {
		links = append(links, 1)
		if start > 2 {
			links = append(links, 0)
		}
	}
	for n := start; n <= end; n++ {
		links = append(links, n)
	}
	if end < pages {
		if end < pages-1 {
			links = append(links, 0)
		}
		links = append(links, pages)
	}
	return links
}

func homeNavNames() map[uint]string {
	var rows []model.NavCategory
	db.DB.Find(&rows)
	result := map[uint]string{}
	for _, n := range rows {
		result[n.ID] = n.Name
	}
	return result
}

func feedData(rows []model.Article, key string, next, total int) gin.H {
	return gin.H{"feedArticles": rows, "feedDates": makePublishedHomeDates(rows),
		"feedSnapshot": key, "feedNext": next, "feedHasMore": next < total, "homeNavNames": homeNavNames()}
}

func makePublishedHomeDates(rows []model.Article) map[uint]string {
	dates := map[uint]string{}
	for _, a := range rows {
		dates[a.ID] = a.DisplayPublishedAt().Format("2006-01-02")
	}
	return dates
}

func (h *HomeController) Homepage(c *gin.Context) {
	ids, err := homeOrderedIDs(db.DB)
	if err != nil {
		c.String(500, "文章加载失败，请稍后重试。")
		return
	}
	page, pages := homePageNumber(c.DefaultQuery("page", "1"), len(ids))
	rows, next, err := loadHomeArticles(db.DB, ids, (page-1)*homePageSize, homePageSize)
	if err != nil {
		c.String(500, "文章加载失败，请稍后重试。")
		return
	}
	setting, _ := model.GetSetting()
	data := buildDefaultTemplateData(setting)
	for k, v := range feedData(rows, "", next, len(ids)) {
		data[k] = v
	}
	data["total"], data["page"], data["nextPage"] = len(ids), page, page+1
	data["totalPages"], data["homePages"] = pages, homePageLinks(page, pages)
	homePageURLs := make(map[int]string, pages)
	for n := 1; n <= pages; n++ {
		homePageURLs[n] = "/?page=" + strconv.Itoa(n) + "#reading"
	}
	data["homePageURLs"] = homePageURLs
	data["homeColumns"], data["homeTags"] = publishedHomeTaxonomy(db.DB)
	data["profileName"] = setting.ProfileName
	if setting.ProfileName == "" {
		data["profileName"] = data["SiteName"]
	}
	data["heroTitle"] = setting.HeroTitle
	if setting.HeroTitle == "" {
		data["heroTitle"] = data["SiteName"]
	}
	data["heroSubtitle"] = setting.HeroSubtitle
	data["heroBackground"] = setting.HomeBackgroundImage()
	columns := data["homeColumns"].([]model.Category)
	data["heroGroups"] = homeHeroGroups(data["navMenu"].([]model.NavCategory), columns, data["homeNavNames"].(map[uint]string))
	latest, _, _ := recentHomeArticles(db.DB)
	data["latestArticles"], data["latestDates"] = latest, makePublishedHomeDates(latest)
	c.HTML(http.StatusOK, "default/home.html", data)
}

type homeHeroGroup struct {
	Name         string
	URL          string
	ArticleCount int
}

// The public category switch controls the welcome cards even before articles
// have been published. The menu already filters hidden columns and counts posts.
func homeHeroGroups(navs []model.NavCategory, columns []model.Category, names map[uint]string) []homeHeroGroup {
	groups := make([]homeHeroGroup, 0, len(navs)+1)
	for _, nav := range navs {
		group := homeHeroGroup{Name: nav.Name, URL: "/nav/" + url.PathEscape(nav.Name)}
		for _, column := range nav.Columns {
			group.ArticleCount += column.ArticleCount
		}
		groups = append(groups, group)
	}
	other := homeHeroGroup{Name: "其他", URL: "/topics#categories"}
	for _, column := range columns {
		if _, hasCategory := names[column.NavID]; column.NavID == 0 || !hasCategory {
			other.ArticleCount += column.ArticleCount
		}
	}
	if other.ArticleCount > 0 {
		groups = append(groups, other)
	}
	return groups
}

func (h *HomeController) HomeFeed(c *gin.Context) {
	key := c.Query("snapshot")
	offset, err := strconv.Atoi(c.Query("offset"))
	homeSnapshots.Lock()
	snapshot, ok := homeSnapshots.Items[key]
	homeSnapshots.Unlock()
	if !ok || time.Now().After(snapshot.Expires) {
		c.String(http.StatusGone, "阅读列表已过期，请刷新首页继续。")
		return
	}
	if err != nil || offset < 0 || offset > len(snapshot.IDs) || offset%homeBatchSize != 0 {
		c.String(http.StatusBadRequest, "无效的加载位置。")
		return
	}
	rows, next, err := loadHomeBatch(db.DB, snapshot.IDs, offset)
	if err != nil {
		c.String(500, "文章加载失败，请重试。")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.HTML(http.StatusOK, "default/feed.html", feedData(rows, key, next, len(snapshot.IDs)))
}

func publishedHomeTaxonomy(database *gorm.DB) ([]model.Category, []model.Tag) {
	var columns []model.Category
	var columnCounts []struct {
		CID          uint `gorm:"column:cid"`
		ArticleCount int
	}
	database.Scopes(model.VisibleColumns).Where("id IN (SELECT cid FROM articles WHERE status = 1 AND deleted_at IS NULL)").
		Order("id asc").Find(&columns)
	database.Model(&model.Article{}).Select("cid, COUNT(*) AS article_count").
		Where("status = ?", 1).Group("cid").Scan(&columnCounts)
	counts := make(map[uint]int, len(columnCounts))
	for _, row := range columnCounts {
		counts[row.CID] = row.ArticleCount
	}
	for i := range columns {
		columns[i].ArticleCount = counts[columns[i].ID]
	}
	var tags []model.Tag
	hiddenColumns := database.Model(&model.Category{}).Where("hidden = ?", true).Select("id")
	database.Where("id IN (SELECT at.tag_id FROM article_tags at JOIN articles a ON a.id = at.article_id WHERE a.status = 1 AND a.deleted_at IS NULL)").
		Where("category_id NOT IN (?)", hiddenColumns).
		Order("sort desc, id asc").Find(&tags)
	return columns, tags
}

func publishedHomeTagCounts(database *gorm.DB) (map[uint]int64, error) {
	var rows []struct {
		TagID        uint
		ArticleCount int64
	}
	err := database.Table("article_tags AS at").
		Select("at.tag_id, COUNT(DISTINCT a.id) AS article_count").
		Joins("JOIN articles a ON a.id = at.article_id").
		Joins("JOIN tags t ON t.id = at.tag_id").
		Where("a.status = ? AND a.deleted_at IS NULL AND t.deleted_at IS NULL", 1).
		Group("at.tag_id").Scan(&rows).Error
	counts := make(map[uint]int64, len(rows))
	for _, row := range rows {
		counts[row.TagID] = row.ArticleCount
	}
	return counts, err
}

func populateReadingSidebar(data gin.H, setting model.Setting) error {
	latest, total, err := recentHomeArticles(db.DB)
	if err != nil {
		return err
	}
	data["sharedSidebar"] = true
	data["siteArticleTotal"] = total
	data["homeColumns"], data["homeTags"] = publishedHomeTaxonomy(db.DB)
	data["latestArticles"], data["latestDates"] = latest, makePublishedHomeDates(latest)
	data["profileName"] = setting.ProfileName
	if setting.ProfileName == "" {
		data["profileName"] = data["SiteName"]
	}
	if _, paginated := data["listBasePath"]; paginated {
		populateReadingPageURLs(data)
	}
	return nil
}

func populateReadingPageURLs(data gin.H) {
	query, _ := url.ParseQuery(strings.TrimPrefix(data["paginationQuery"].(string), "&"))
	pages := data["totalPages"].(int)
	base := data["listBasePath"].(string)
	links := make(map[int]string, pages)
	for page := 1; page <= pages; page++ {
		query.Set("page", strconv.Itoa(page))
		links[page] = base + "?" + query.Encode()
	}
	data["readingPageURLs"] = links
	if size, ok := data["listPageSize"].(int); ok {
		sizeLinks := make(map[int]string, 2)
		query.Del("page")
		for _, choice := range []int{9, 16} {
			query.Set("limit", strconv.Itoa(choice))
			sizeLinks[choice] = base + "?" + query.Encode()
		}
		data["readingSizeURLs"] = sizeLinks
		total := data["total"].(int64)
		page := data["page"].(int)
		first := (page-1)*size + 1
		if total == 0 {
			first = 0
		}
		data["listFirst"] = first
		data["listLast"] = min(int64(page*size), total)
	}
}

func (h *HomeController) HomeDirectory(c *gin.Context) {
	if c.Request.URL.Path == "/tags" {
		if c.Query("id") == "" {
			c.Redirect(http.StatusFound, "/topics#tags")
		} else {
			h.redirectReadingTag(c)
		}
		return
	}
	setting, _ := model.GetSetting()
	data := buildDefaultTemplateData(setting)
	data["homeColumns"], data["homeTags"] = publishedHomeTaxonomy(db.DB)
	tagURLs := map[uint]string{}
	for _, tag := range data["homeTags"].([]model.Tag) {
		base := "/articles"
		for _, column := range data["homeColumns"].([]model.Category) {
			if column.ID == tag.CategoryID {
				base = "/column/" + url.PathEscape(column.Name)
				break
			}
		}
		tagURLs[tag.ID] = base + "?tag_id=" + strconv.FormatUint(uint64(tag.ID), 10)
	}
	data["homeTagURLs"] = tagURLs
	data["homeNavNames"] = homeNavNames()
	latest, siteTotal, err := recentHomeArticles(db.DB)
	if err != nil {
		c.String(http.StatusInternalServerError, "文章加载失败，请稍后重试。")
		return
	}
	tagCounts, err := publishedHomeTagCounts(db.DB)
	if err != nil {
		c.String(http.StatusInternalServerError, "标签加载失败，请稍后重试。")
		return
	}
	data["homeTagCounts"] = tagCounts
	nameCounts := map[string]int{}
	duplicateNames := map[string]bool{}
	for _, tag := range data["homeTags"].([]model.Tag) {
		nameCounts[tag.Name]++
		duplicateNames[tag.Name] = nameCounts[tag.Name] > 1
	}
	data["duplicateTagNames"] = duplicateNames
	data["total"], data["siteArticleTotal"] = siteTotal, siteTotal
	data["sharedSidebar"] = true
	data["latestArticles"], data["latestDates"] = latest, makePublishedHomeDates(latest)
	data["profileName"] = setting.ProfileName
	if setting.ProfileName == "" {
		data["profileName"] = data["SiteName"]
	}
	c.HTML(200, "default/home_directory.html", data)
}
