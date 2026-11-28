package model

import "gorm.io/gorm"

// Category 专栏（第二层）
//
// 专栏是文章真正的归属单元，挂载在某个顶部导航（NavID）之下。
// 兼容字段：ParentID / ShowInTopNav 为旧版自关联树结构的遗留字段，
// 三层架构下不再使用，仅为向后兼容保留，避免破坏历史数据。
type Category struct {
	gorm.Model
	Name    string `gorm:"type:varchar(50);not null" json:"name"`
	Desc    string `gorm:"type:varchar(200)" json:"desc"`
	IconUrl string `gorm:"column:icon_url;type:varchar(255)" json:"icon_url"`

	// NavID 所属顶部导航 ID，0 表示未挂载（不在任何顶部导航下展示）
	NavID uint `gorm:"column:nav_id;type:bigint unsigned;not null;default:0;index" json:"nav_id"`
	// Hidden removes the column from public navigation without unpublishing articles.
	Hidden bool `gorm:"not null;default:false" json:"hidden"`

	// ===== 以下为旧版树结构遗留字段，保留以向后兼容 =====
	ParentID     *uint     `gorm:"column:parent_id;type:bigint unsigned;index" json:"ParentID"`
	Parent       *Category `gorm:"foreignKey:ParentID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:SET NULL;" json:"parent,omitempty"`
	ShowInTopNav bool      `gorm:"column:show_in_top_nav;type:tinyint(1);not null;default:0" json:"show_in_top_nav"`

	Sort int `gorm:"type:int;default:0" json:"sort"`

	// 运行时字段
	Children     []*Category  `gorm:"-" json:"children"`
	Tags         []*Tag       `gorm:"-" json:"tags"`
	Nav          *NavCategory `gorm:"-" json:"nav,omitempty"`
	ArticleCount int          `gorm:"-" json:"article_count"`
}

func VisibleColumns(tx *gorm.DB) *gorm.DB {
	return tx.Where("hidden = ?", false)
}

func (c Category) ParentIDValue() uint {
	if c.ParentID == nil {
		return 0
	}
	return *c.ParentID
}
