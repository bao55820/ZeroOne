package _default

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"zeroone/db"
	"zeroone/model"

	"github.com/gin-gonic/gin"
)

const maxReadingTags = 12
const maxReadingTagParams = 32

// Articles is the unscoped entry for global tags. All taxonomy entries use
// readingList for scope, filters, ordering, pagination and template data.
func (h *HomeController) Articles(ctx *gin.Context) {
	h.readingList(ctx, "all")
}

func (h *HomeController) readingList(ctx *gin.Context, scope string) {
	params := ctx.Request.URL.Query()
	rawIDs := params["tag_id"]
	if len(rawIDs)+len(params["tag"]) > maxReadingTagParams {
		rejectReadingTags(ctx)
		return
	}
	names := readingTagNames(params["tag"])
	ids := make([]uint, 0, len(rawIDs))
	for _, raw := range rawIDs {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 {
			RenderNotFound(ctx)
			return
		}
		ids = append(ids, uint(id))
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids)+len(names) > maxReadingTags {
		rejectReadingTags(ctx)
		return
	}
	canonicalIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		canonicalIDs = append(canonicalIDs, strconv.FormatUint(uint64(id), 10))
	}
	if !slices.Equal(rawIDs, canonicalIDs) {
		params["tag_id"] = canonicalIDs
		// Use an origin-relative redirect, without accepting a network-path reference.
		path := "/" + strings.TrimLeft(ctx.Request.URL.EscapedPath(), "/")
		ctx.Redirect(http.StatusPermanentRedirect, path+"?"+params.Encode())
		return
	}
	base, navName, columnName, desc := "/articles", "", "", ""
	var columns []model.Category
	var scopeIDs []uint
	query := db.DB.WithContext(ctx.Request.Context()).Model(&model.Article{}).Where("status = ?", 1)
	switch scope {
	case "column":
		var column model.Category
		if db.DB.Where("name = ?", strings.TrimSpace(ctx.Param("name"))).First(&column).Error != nil {
			RenderNotFound(ctx)
			return
		}
		columnName, desc = column.Name, column.Desc
		base = "/column/" + url.PathEscape(columnName)
		query = query.Where("cid = ?", column.ID)
		scopeIDs = []uint{column.ID}
		var nav model.NavCategory
		if column.NavID != 0 && db.DB.First(&nav, column.NavID).Error == nil {
			navName = nav.Name
			db.DB.Scopes(model.VisibleColumns).Where("nav_id = ?", nav.ID).Order("id asc").Find(&columns)
		} else {
			db.DB.Scopes(model.VisibleColumns).Where("nav_id = 0").Order("id asc").Find(&columns)
		}
	case "nav":
		var nav model.NavCategory
		if db.DB.Where("name = ?", strings.TrimSpace(ctx.Param("name"))).First(&nav).Error != nil {
			RenderNotFound(ctx)
			return
		}
		navName = nav.Name
		base = "/nav/" + url.PathEscape(navName)
		var members []model.Category
		db.DB.Where("nav_id = ?", nav.ID).Order("id asc").Find(&members)
		for _, column := range members {
			scopeIDs = append(scopeIDs, column.ID)
			if !column.Hidden {
				columns = append(columns, column)
			}
		}
		if len(scopeIDs) == 0 {
			query = query.Where("1 = 0")
		} else {
			query = query.Where("cid IN ?", scopeIDs)
		}
	default:
		db.DB.Scopes(model.VisibleColumns).Order("id asc").Find(&columns)
	}

	var tags []model.Tag
	// Scoped tags enter through their own column, even from the directory.
	tagQuery := db.DB.Where("category_id = 0")
	if len(scopeIDs) > 0 {
		tagQuery = db.DB.Where("category_id = 0 OR category_id IN ?", scopeIDs)
	}
	if tagQuery.Order("sort desc, id asc").Find(&tags).Error != nil {
		ctx.String(500, "标签加载失败，请稍后重试。")
		return
	}
	params.Del("page")
	params.Del("q")
	params.Del("tag")
	activeIDs := map[uint]bool{}
	knownIDs := make(map[uint]bool, len(tags))
	for _, tag := range tags {
		knownIDs[tag.ID] = true
	}
	for _, name := range names {
		found := false
		for _, tag := range tags {
			if tag.Name == name {
				activeIDs[tag.ID], found = true, true
			}
		}
		if !found {
			RenderNotFound(ctx)
			return
		}
		params.Add("tag", name)
	}
	exact := len(ids) > 0
	for _, id := range ids {
		if !knownIDs[id] {
			RenderNotFound(ctx)
			return
		}
		activeIDs[id] = true
	}
	selectedIDs, selectedNames := []uint{}, []string{}
	nameCounts := map[string]int{}
	for _, tag := range tags {
		nameCounts[tag.Name]++
		if activeIDs[tag.ID] {
			selectedIDs = append(selectedIDs, tag.ID)
			selectedNames = append(selectedNames, tag.Name)
		}
	}
	if !exact {
		selectedNames = names
	}
	if len(selectedIDs) > 0 {
		query = query.Where("id IN (SELECT article_id FROM article_tags WHERE tag_id IN ?)", selectedIDs)
	}
	keyword := ""
	// Retain the existing category keyword URL behavior.
	if scope == "nav" {
		keyword = ctx.Query("q")
		if keyword != "" {
			query = query.Where("title LIKE ?", "%"+keyword+"%")
			params.Set("q", keyword)
		}
	}
	var total int64
	limit := readingListPageSize(params)
	if query.Count(&total).Error != nil {
		ctx.String(500, "文章加载失败，请稍后重试。")
		return
	}
	pages := max(1, int((total+int64(limit)-1)/int64(limit)))
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	page = max(1, min(page, pages))
	var articles []model.Article
	if query.Select("id", "title", "slug", "cid", "desc", "img", "read_count", "published_at", "created_at").
		Preload("Category").Preload("Tags", "deleted_at IS NULL").
		Order("weight desc, COALESCE(published_at, created_at) desc, id desc").
		Offset((page-1)*limit).Limit(limit).Find(&articles).Error != nil {
		ctx.String(500, "文章加载失败，请稍后重试。")
		return
	}
	setting, _ := model.GetSetting()
	data := buildDefaultTemplateData(setting)
	links, clearURL := readingListTagURLs(base, params, names, selectedIDs, tags, exact)
	noFollow := make(map[uint]bool, len(links))
	for id, link := range links {
		href, err := url.Parse(link)
		if err != nil {
			continue
		}
		q := href.Query()
		count := len(q["tag_id"]) + len(q["tag"])
		if count > maxReadingTags {
			delete(links, id)
		} else if count > 1 {
			noFollow[id] = true
		}
	}
	if len(ids)+len(names) > 1 {
		ctx.Header("X-Robots-Tag", "noindex")
	}
	data["articles"], data["CreatedAtMap"] = articles, makeHomeArticleTimeMap(articles)
	data["activeNav"], data["activeColumn"] = navName, columnName
	data["activeCategory"] = navName
	data["activeCat"], data["columnName"], data["columnDesc"] = navName, columnName, desc
	if scope == "all" {
		data["columnName"] = "全部文章"
	}
	data["activeTagNames"], data["activeTagIDs"] = selectedNames, activeIDs
	data["columnTags"], data["tagNameCounts"] = tags, nameCounts
	data["tagToggleURLs"], data["tagClearURL"] = links, clearURL
	data["tagToggleNoFollow"], data["maxReadingTags"] = noFollow, maxReadingTags
	data["navSubColumns"], data["columnGroupURL"] = columns, "/articles"
	data["categoryColumns"] = columns
	if navName != "" {
		data["columnGroupURL"] = "/nav/" + url.PathEscape(navName)
	}
	data["unifiedReadingList"] = true
	data["listBasePath"], data["keyword"] = base, keyword
	data["total"], data["page"], data["listPageSize"] = total, page, limit
	data["totalPages"], data["pageNumbers"] = pages, archivePageNumbers(page, pages)
	data["paginationQuery"] = buildPaginationQuery(params)
	data["hasPrev"], data["prevPage"] = page > 1, page-1
	data["hasNext"], data["nextPage"] = page < pages, page+1
	if err := populateReadingSidebar(data, setting); err != nil {
		ctx.String(http.StatusInternalServerError, "文章加载失败，请稍后重试。")
		return
	}
	ctx.HTML(http.StatusOK, "default/article_list.html", data)
}

func rejectReadingTags(ctx *gin.Context) {
	ctx.String(http.StatusBadRequest, "筛选参数过多，最多可选择 %d 个标签。", maxReadingTags)
}

func readingListTagURLs(base string, params url.Values, names []string, ids []uint, tags []model.Tag, exact bool) (map[uint]string, string) {
	links := map[uint]string{}
	// Old name-based column URLs remain usable and keep their pagination state.
	if !exact && len(names) > 0 {
		byName, clear := readingTagURLs(base, params, names, tags)
		for _, tag := range tags {
			links[tag.ID] = byName[tag.Name]
		}
		return links, clear
	}
	q := url.Values{}
	for key, values := range params {
		q[key] = append([]string(nil), values...)
	}
	q.Del("page")
	q.Del("q")
	q.Del("tag")
	q.Del("tag_id")
	makeURL := func() string {
		if q.Encode() != "" {
			return base + "?" + q.Encode()
		}
		return base
	}
	clear := makeURL()
	slices.Sort(ids)
	for _, tag := range tags {
		q.Del("tag_id")
		selected := false
		nextIDs := make([]uint, 0, len(ids)+1)
		for _, id := range ids {
			if id == tag.ID {
				selected = true
			} else {
				nextIDs = append(nextIDs, id)
			}
		}
		if !selected {
			nextIDs = append(nextIDs, tag.ID)
		}
		slices.Sort(nextIDs)
		for _, id := range nextIDs {
			q.Add("tag_id", strconv.FormatUint(uint64(id), 10))
		}
		links[tag.ID] = makeURL()
	}
	return links, clear
}

// Legacy tag links resolve to a normal list, preserving the tag's exact ID.
func (h *HomeController) redirectReadingTag(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Query("id"), 10, 32)
	var tag model.Tag
	if err != nil || db.DB.First(&tag, id).Error != nil {
		RenderNotFound(ctx)
		return
	}
	base := "/articles"
	if tag.CategoryID != 0 {
		var column model.Category
		if db.DB.First(&column, tag.CategoryID).Error != nil {
			RenderNotFound(ctx)
			return
		}
		base = "/column/" + url.PathEscape(column.Name)
	}
	q := url.Values{"tag_id": {strconv.FormatUint(id, 10)}}
	for _, key := range []string{"limit", "page"} {
		if value := ctx.Query(key); value != "" {
			q.Set(key, value)
		}
	}
	ctx.Redirect(http.StatusFound, base+"?"+q.Encode())
}
