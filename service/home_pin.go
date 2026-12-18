package service

import (
	"errors"
	"slices"
	"zeroone/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrHomePinConflict = errors.New("置顶列表已变化，请按最新顺序重试")
var ErrHomePinDraft = errors.New("文章发布后才能置顶")

type HomePinItem struct {
	ID    uint   `json:"id"`
	Title string `json:"title"`
}

func homePinTransaction(db *gorm.DB, fn func(*gorm.DB) error) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var state model.HomePinState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&state, 1).Error; err != nil {
			return err
		}
		return fn(tx)
	})
}

func InitHomePinOrder(db *gorm.DB) error {
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.HomePinState{ID: 1}).Error; err != nil {
		return err
	}
	return homePinTransaction(db, func(tx *gorm.DB) error {
		var ids []uint
		if err := model.HomePinnedArticles(tx).Where("home_pin_rank = 0").Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
			return err
		}
		rank, err := nextHomePinRank(tx)
		if err != nil {
			return err
		}
		for i, id := range ids {
			if err := writeHomePinRank(tx, id, rank+int64(i)); err != nil {
				return err
			}
		}
		return nil
	})
}

func nextHomePinRank(tx *gorm.DB) (int64, error) {
	var max int64
	err := tx.Model(&model.Article{}).Where("status = ? AND is_pinned = ?", 1, true).
		Select("COALESCE(MAX(home_pin_rank), 0)").Scan(&max).Error
	return max + 1, err
}

func writeHomePinRank(tx *gorm.DB, id uint, rank int64) error {
	return tx.Model(&model.Article{}).Where("id = ?", id).UpdateColumn("home_pin_rank", rank).Error
}

func ListHomePins(db *gorm.DB) ([]HomePinItem, error) {
	items := []HomePinItem{}
	err := model.HomePinnedArticles(db).Select("id", "title").Scan(&items).Error
	return items, err
}

func MoveHomePin(db *gorm.DB, id, neighbor uint, offset int) ([]HomePinItem, error) {
	var items []HomePinItem
	err := homePinTransaction(db, func(tx *gorm.DB) error {
		var err error
		items, err = ListHomePins(tx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(items, func(item HomePinItem) bool { return item.ID == id })
		j := i + offset
		if i < 0 || (offset != -1 && offset != 1) || j < 0 || j >= len(items) || items[j].ID != neighbor {
			return ErrHomePinConflict
		}
		items[i], items[j] = items[j], items[i]
		// Normalize ranks after a move, including rows imported from an older backup.
		for i, item := range items {
			if err := writeHomePinRank(tx, item.ID, int64(i)+1); err != nil {
				return err
			}
		}
		return nil
	})
	return items, err
}

func SetHomePin(db *gorm.DB, id uint, pinned bool) error {
	return homePinTransaction(db, func(tx *gorm.DB) error {
		var article model.Article
		if err := tx.Select("id", "status", "is_pinned").First(&article, id).Error; err != nil {
			return err
		}
		if article.Status != 1 {
			return ErrHomePinDraft
		}
		if article.IsPinned == pinned {
			return nil
		}
		var rank int64
		if pinned {
			var err error
			rank, err = nextHomePinRank(tx)
			if err != nil {
				return err
			}
		}
		return tx.Model(&article).UpdateColumns(map[string]any{"is_pinned": pinned, "home_pin_rank": rank}).Error
	})
}

func SetArticlePublication(db *gorm.DB, ids []int, published bool) (int64, error) {
	var affected int64
	err := homePinTransaction(db, func(tx *gorm.DB) error {
		articles := tx.Model(&model.Article{}).Where("id IN ?", ids)
		if !published {
			result := articles.Where("status = ?", 1).
				Updates(map[string]any{"status": 0, "is_pinned": false, "home_pin_rank": 0})
			affected = result.RowsAffected
			return result.Error
		}
		var pinned []uint
		if err := articles.Session(&gorm.Session{}).Where("status = ? AND is_pinned = ?", 0, true).
			Order("id ASC").Pluck("id", &pinned).Error; err != nil {
			return err
		}
		if len(pinned) != 0 {
			rank, err := nextHomePinRank(tx)
			if err != nil {
				return err
			}
			for i, id := range pinned {
				if err := writeHomePinRank(tx, id, rank+int64(i)); err != nil {
					return err
				}
			}
		}
		result := articles.Where("status = ?", 0).Updates(map[string]any{
			"status": 1, "published_at": gorm.Expr("COALESCE(published_at, NOW())"),
		})
		affected = result.RowsAffected
		return result.Error
	})
	return affected, err
}

func SoftDeleteArticles(db *gorm.DB, ids []uint) error {
	return homePinTransaction(db, func(tx *gorm.DB) error {
		return tx.Delete(&model.Article{}, ids).Error
	})
}
