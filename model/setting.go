package model

import (
	"time"
	"zeroone/db"
)

type Setting struct {
	ID               uint       `gorm:"primary_key" json:"id"`
	CreatedAt        time.Time  `json:"created_at"`
	SiteTitle        string     `json:"site_title"`
	AboutContent     string     `json:"about_content"`
	ProfileIntro     string     `gorm:"type:text" json:"profile_intro"`
	AboutBody        string     `gorm:"type:longtext" json:"about_body"`
	ProfileUpdatedAt *time.Time `json:"profile_updated_at"`
	FooterInfo       string     `json:"footer_info"` // 新增
	Theme            string     `json:"theme"`

	Avatar         string `json:"avatar"`
	ProfileName    string `json:"profile_name"`
	HeroTitle      string `json:"hero_title"`
	HeroSubtitle   string `gorm:"type:text" json:"hero_subtitle"`
	HeroBackground string `gorm:"type:varchar(2048)" json:"hero_background"`
	HeroMotion     bool   `gorm:"not null;default:true" json:"hero_motion"`
	HeroColumnOne  uint   `json:"hero_column_one"`
	HeroColumnTwo  uint   `json:"hero_column_two"`
	Motto          string `json:"motto"`
	AboutTitle     string `json:"about_title"`
	AboutHeroStyle string `json:"about_hero_style"`
	Email          string `json:"email"`
	GithubUrl      string `json:"github_url"`
	BilibiliUrl    string `gorm:"type:text" json:"bilibili_url"`
}

// GetSetting 获取配置 (只取第一条)
func GetSetting() (Setting, error) {
	var setting Setting
	err := db.DB.First(&setting).Error
	return setting, err
}

// UpdateSetting 更新配置
func UpdateSetting(id int, updates map[string]interface{}) error {
	var setting Setting
	if err := db.DB.First(&setting, id).Error; err != nil {
		return err
	}
	for field, previous := range map[string]string{
		"about_body": setting.AboutBody, "profile_intro": setting.ProfileIntro,
		"profile_name": setting.ProfileName, "motto": setting.Motto,
		"about_title": setting.AboutTitle, "about_hero_style": setting.AboutHeroStyle,
		"email": setting.Email, "avatar": setting.Avatar,
		"bilibili_url": setting.BilibiliUrl, "github_url": setting.GithubUrl,
	} {
		if submitted, ok := updates[field].(string); ok && submitted != previous {
			updates["profile_updated_at"] = time.Now()
			break
		}
	}
	return db.DB.Model(&setting).Updates(updates).Error
}
