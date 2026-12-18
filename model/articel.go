package model

import (
	"time"

	"gorm.io/gorm"
)

type Article struct {
	gorm.Model
	Title string `gorm:"type:varchar(100);not null" json:"title"`
	Slug  string `gorm:"type:varchar(100);uniqueIndex;default:''" json:"slug"`

	// 外键 ID
	Cid int `gorm:"type:int;not null" json:"cid"`

	Desc         string     `gorm:"type:varchar(200)" json:"desc"`
	Content      string     `gorm:"type:longtext" json:"content"`
	Img          string     `gorm:"type:varchar(2048)" json:"img"`
	IsPinned     bool       `gorm:"not null;default:false" json:"is_pinned"`
	HomePinRank  int64      `gorm:"not null;default:0" json:"-"`
	CommentCount int        `gorm:"type:int;not null;default:0" json:"comment_count"`
	ReadCount    int        `gorm:"type:int;not null;default:0" json:"read_count"`
	ViewCount    int        `gorm:"type:int;not null;default:0" json:"view_count"`
	Status       int        `gorm:"type:int;default:0" json:"status"`
	Weight       int        `gorm:"default:0" json:"weight"`
	PublishedAt  *time.Time `gorm:"column:published_at;type:datetime" json:"published_at"`

	Author string `gorm:"type:varchar(100)" json:"author"`

	// Cid 指向所属专栏（Category），即第二层归属单元
	Category *Category `gorm:"foreignKey:Cid" json:"category"`

	// Tags 文章关联的标签（第三层），多对多，通过 article_tags 关联表
	Tags []*Tag `gorm:"many2many:article_tags;" json:"tags"`
}

func (Article) TableName() string {
	return "articles"
}

func (a Article) DisplayPublishedAt() time.Time {
	if a.PublishedAt != nil && !a.PublishedAt.IsZero() {
		return *a.PublishedAt
	}
	return a.CreatedAt
}
