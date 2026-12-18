package model

import "gorm.io/gorm"

// HomePinState is a singleton row used to serialize changes to the shared order.
type HomePinState struct {
	ID uint `gorm:"primaryKey;autoIncrement:false"`
}

// HomePinOrder preserves the legacy weight/date order for rows yet to be ranked.
const HomePinOrder = `is_pinned DESC, CASE WHEN is_pinned AND home_pin_rank > 0 THEN 0 ELSE 1 END,
	CASE WHEN is_pinned THEN home_pin_rank ELSE 0 END ASC,
	CASE WHEN is_pinned THEN weight ELSE 0 END DESC, COALESCE(published_at, created_at) DESC, id DESC`

func HomePinnedArticles(db *gorm.DB) *gorm.DB {
	return db.Model(&Article{}).Where("status = ? AND is_pinned = ?", 1, true).Order(HomePinOrder)
}
