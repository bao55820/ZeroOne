package model

import "gorm.io/gorm"

// NavCategory 顶部导航容器（第一层）
//
// 纯展示容器：只负责前台顶部导航栏的分组与排序，本身不直接关联文章。
// 点击某个顶部导航后展开其下挂载的「专栏（Category）」列表。
type NavCategory struct {
	gorm.Model
	Name string `gorm:"type:varchar(50);not null" json:"name"`
	Sort int    `gorm:"type:int;default:0" json:"sort"`
	// Show 是否在前台顶部导航栏展示
	Show bool `gorm:"column:show_in_nav;type:tinyint(1);not null;default:1" json:"show"`

	// Columns 该导航下挂载的专栏（运行时组装，非数据库字段）
	Columns []*Category `gorm:"-" json:"columns"`
}

func (NavCategory) TableName() string {
	return "nav_categories"
}
