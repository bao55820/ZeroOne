package service

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"zeroone/model"
	"zeroone/utils"

	"gorm.io/gorm"
)

// ArticleService 结构体
type ArticleService struct {
	db *gorm.DB
}

// NewArticleService 构造函数
func NewArticleService(db *gorm.DB) *ArticleService {
	return &ArticleService{db: db}
}

// GetArticles 通用查询 (前台+后台复用)
func (s *ArticleService) GetArticles(pageNum, pageSize int, categoryName, keyword string, status int) ([]model.Article, int64, error) {
	var articles []model.Article
	var total int64

	tx := s.db.Model(&model.Article{})

	if status >= 0 {
		tx = tx.Where("status = ?", status)
	}

	if keyword != "" {
		tx = tx.Where("title LIKE ? OR `desc` LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}

	if categoryName != "" {
		var category model.Category
		if err := s.db.Where("name = ?", categoryName).First(&category).Error; err != nil {
			tx = tx.Where("1 = 0")
		} else {
			ids := []int{int(category.ID)}
			if category.ParentIDValue() == 0 {
				var childIDs []int
				s.db.Model(&model.Category{}).Where("parent_id = ?", category.ID).Pluck("id", &childIDs)
				ids = append(ids, childIDs...)
			}
			tx = tx.Where("articles.cid IN ?", ids)
		}
	}

	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	err := tx.Preload("Category").
		Order("COALESCE(articles.updated_at, articles.created_at) desc, articles.id desc").
		Offset((pageNum - 1) * pageSize).
		Limit(pageSize).
		Find(&articles).Error

	return articles, total, err
}

// GetArticleDetail 详情
func (s *ArticleService) GetArticleDetail(id uint) (model.Article, error) {
	var article model.Article
	err := s.db.Preload("Category").Where("id = ? AND status = ?", id, 1).First(&article).Error
	return article, err
}

// GetArticleBySlug 按 slug 查询已发布文章详情
func (s *ArticleService) GetArticleBySlug(slug string) (model.Article, error) {
	var article model.Article
	err := s.db.Preload("Category").Where("slug = ? AND status = ?", slug, 1).First(&article).Error
	return article, err
}

// assignSlug 为文章生成并写入唯一 slug：
// 优先使用入参中已有（用户手动填写）的 slug，否则按标题自动生成；
// 若与其他文章冲突，则追加 "-{id}" 保证唯一。
func (s *ArticleService) assignSlug(tx *gorm.DB, article *model.Article) error {
	base := utils.SanitizeSlug(article.Slug)
	if base == "" {
		base = utils.GenerateSlug(article.Title, article.ID)
	}
	slug := base
	var cnt int64
	if err := tx.Model(&model.Article{}).Where("slug = ? AND id <> ?", slug, article.ID).Count(&cnt).Error; err != nil {
		return err
	}
	if cnt > 0 {
		slug = base + "-" + strconv.Itoa(int(article.ID))
	}
	article.Slug = slug
	return tx.Model(&model.Article{}).Where("id = ?", article.ID).Update("slug", slug).Error
}

// CreateArticle 在同一个事务内创建文章、slug 和标签关联。
func (s *ArticleService) CreateArticle(article *model.Article, tagNames []string) error {
	return homePinTransaction(s.db, func(tx *gorm.DB) error {
		article.HomePinRank = 0
		if article.Status == 1 && article.IsPinned {
			rank, err := nextHomePinRank(tx)
			if err != nil {
				return err
			}
			article.HomePinRank = rank
		}
		if article.Author == "" {
			article.Author = "管理员"
		}
		if article.Status == 1 && (article.PublishedAt == nil || article.PublishedAt.IsZero()) {
			now := time.Now()
			article.PublishedAt = &now
		}
		if err := tx.Create(article).Error; err != nil {
			return err
		}
		if err := s.assignSlug(tx, article); err != nil {
			return err
		}
		return upsertArticleTags(tx, article.ID, article.Cid, tagNames)
	})
}

// UpdateArticle 在同一个事务内更新文章并替换标签关联。
func (s *ArticleService) UpdateArticle(article *model.Article, tagNames []string) error {
	return homePinTransaction(s.db, func(tx *gorm.DB) error {
		var previous model.Article
		if err := tx.Select("id", "status", "is_pinned", "home_pin_rank").First(&previous, article.ID).Error; err != nil {
			return err
		}
		// Publishing and withdrawing are separate operations. A stale edit
		// must not undo either transition.
		if previous.Status != article.Status {
			return errors.New("文章发布状态已变化，请刷新后再编辑")
		}
		article.HomePinRank = 0
		if article.Status == 1 && article.IsPinned {
			article.HomePinRank = previous.HomePinRank
			if !previous.IsPinned || article.HomePinRank == 0 {
				rank, err := nextHomePinRank(tx)
				if err != nil {
					return err
				}
				article.HomePinRank = rank
			}
		}
		// 计算 slug：用户手动填写优先，留空则按标题自动生成，并保证唯一
		base := utils.SanitizeSlug(article.Slug)
		if base == "" {
			base = utils.GenerateSlug(article.Title, article.ID)
		}
		slug := base
		var cnt int64
		if err := tx.Model(&model.Article{}).Where("slug = ? AND id <> ?", slug, article.ID).Count(&cnt).Error; err != nil {
			return err
		}
		if cnt > 0 {
			slug = base + "-" + strconv.Itoa(int(article.ID))
		}
		article.Slug = slug
		if err := tx.Model(&model.Article{}).Where("id = ?", article.ID).Updates(map[string]interface{}{
			"title":         article.Title,
			"slug":          slug,
			"desc":          article.Desc,
			"content":       article.Content,
			"img":           article.Img,
			"is_pinned":     article.IsPinned,
			"home_pin_rank": article.HomePinRank,
			"cid":           article.Cid,
			"status":        article.Status,
			"author":        article.Author,
			"weight":        article.Weight,
		}).Error; err != nil {
			return err
		}
		return upsertArticleTags(tx, article.ID, article.Cid, tagNames)
	})
}

// upsertArticleTags 使用调用方的事务，任一步失败都会回滚文章和标签变更。
func upsertArticleTags(tx *gorm.DB, articleID uint, cid int, names []string) error {
	if err := tx.Exec("DELETE FROM article_tags WHERE article_id = ?", articleID).Error; err != nil {
		return fmt.Errorf("清理文章标签关联失败: %w", err)
	}
	for _, name := range names {
		var tag model.Tag
		// 当前专栏标签优先，其次复用全局标签。
		err := tx.Where("name = ? AND category_id IN ?", name, []int{cid, 0}).
			Order("category_id desc").First(&tag).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			tag = model.Tag{Name: name, CategoryID: uint(cid)}
			if err := tx.Create(&tag).Error; err != nil {
				return fmt.Errorf("创建标签失败: %w", err)
			}
		} else if err != nil {
			return fmt.Errorf("查询标签失败: %w", err)
		}
		// 只处理重复关联，其他数据库错误必须返回，不能被 INSERT IGNORE 吞掉。
		if err := tx.Exec(
			"INSERT INTO article_tags (article_id, tag_id) VALUES (?, ?) ON DUPLICATE KEY UPDATE tag_id = VALUES(tag_id)",
			articleID, tag.ID,
		).Error; err != nil {
			return fmt.Errorf("保存文章标签关联失败: %w", err)
		}
	}
	return nil
}

// DeleteArticle 软删除
func (s *ArticleService) DeleteArticle(id uint) error {
	return SoftDeleteArticles(s.db, []uint{id})
}

// IncrementView 文章访问量+1（兼容旧的阅读量展示，同时维护 view_count）
func (s *ArticleService) IncrementView(id uint) {
	s.db.Model(&model.Article{}).Where("id = ?", id).UpdateColumns(map[string]interface{}{
		"read_count": gorm.Expr("read_count + ?", 1),
		"view_count": gorm.Expr("view_count + ?", 1),
	})
}
