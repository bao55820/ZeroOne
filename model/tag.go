package model

import "gorm.io/gorm"

// Tag 标签（第三层）
//
// 归属于某个专栏（CategoryID），用于专栏内的细分筛选。
// CategoryID = 0 表示全局标签（不绑定任何专栏，所有专栏可用）。
type Tag struct {
	gorm.Model
	Name string `gorm:"type:varchar(50);not null;uniqueIndex:uk_tag_category_name,priority:2" json:"name"`
	// CategoryID 所属专栏 ID，0 表示全局标签
	CategoryID uint `gorm:"column:category_id;type:bigint unsigned;not null;default:0;index;uniqueIndex:uk_tag_category_name,priority:1" json:"category_id"`
	Sort       int  `gorm:"type:int;default:0" json:"sort"`
}

func (Tag) TableName() string {
	return "tags"
}
