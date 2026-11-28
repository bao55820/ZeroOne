package admin

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/webutil"
	"zeroone/service"

	"github.com/gin-gonic/gin"
)

type SettingController struct{}

func NewSettingController() *SettingController {
	return &SettingController{}
}

// BasicPage 渲染基础设置页面
// 对应路由: GET /admin/system/basic
func (s *SettingController) BasicPage(c *gin.Context) {
	admin, ok := currentAdmin(c)
	if !ok {
		return
	}
	setting, _ := model.GetSetting()
	email := ""
	if admin.HasEmail() {
		email = service.MaskEmail(*admin.Email)
	}
	c.HTML(http.StatusOK, "setting.html", gin.H{
		"setting":  setting,
		"active":   "sys_basic",
		"embedded": true,
		"username": admin.LoginAccount(), "email": email,
		"bound": admin.HasEmail(), "verified": admin.HasVerifiedEmail(),
		"emailValue": admin.Email, "mailReady": service.NewEmailService(db.DB).Ready(),
		"backups": listBackups(),
	})
}

// AboutPage 渲染关于页设置
// 对应路由: GET /admin/system/about
func (s *SettingController) AboutPage(c *gin.Context) {
	setting, _ := model.GetSetting()
	c.HTML(http.StatusOK, "setting_about.html", gin.H{
		"setting": setting,
		"active":  "sys_about",
	})
}

// Update 更新接口
func (s *SettingController) Update(c *gin.Context) {
	id, _ := strconv.Atoi(c.PostForm("id"))
	// Only update submitted, active fields so global/about settings stay independent.
	updates := collectSettingUpdates(c)
	if err := model.NormalizeHomeAppearance(updates); err != nil {
		webutil.Fail(c, 400, err.Error())
		return
	}
	if err := model.NormalizeAboutAppearance(updates); err != nil {
		webutil.Fail(c, 400, err.Error())
		return
	}
	if raw, submitted := updates["bilibili_url"].(string); submitted {
		normalized, err := model.ValidateSocialLinks(raw)
		if err != nil {
			webutil.Fail(c, 400, err.Error())
			return
		}
		updates["bilibili_url"] = normalized
	}
	if email, submitted := updates["email"].(string); submitted && strings.TrimSpace(email) != "" {
		if len(model.ProfileContacts(model.Setting{Email: email})) == 0 {
			webutil.Fail(c, 400, "请输入有效的联系邮箱")
			return
		}
		updates["email"] = strings.TrimSpace(email)
	}

	avatar, ok := saveProfileAvatar(c)
	if !ok {
		return
	}
	if avatar != "" {
		updates["avatar"] = avatar
	}

	if err := model.UpdateSetting(id, updates); err != nil {
		deleteLocalFile(avatar)
		_ = c.Error(err)
		webutil.Fail(c, 500, "更新失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 200, "msg": "更新成功", "data": gin.H{"avatar": updates["avatar"]}})
}

func saveProfileAvatar(c *gin.Context) (string, bool) {
	if c.ContentType() != "multipart/form-data" {
		return "", true
	}
	file, err := c.FormFile("avatar_file")
	if err == http.ErrMissingFile {
		return "", true
	}
	if err != nil {
		webutil.Fail(c, 400, "无法读取头像文件")
		return "", false
	}
	const maxAvatarSize = 2 << 20
	if file.Size <= 0 || file.Size > maxAvatarSize {
		webutil.Fail(c, 400, "头像大小必须在 0 到 2MB 之间")
		return "", false
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif":
	default:
		webutil.Fail(c, 400, "头像仅支持 jpg、jpeg、png、gif 格式")
		return "", false
	}
	src, err := file.Open()
	if err != nil {
		_ = c.Error(err)
		webutil.Fail(c, 500, "头像读取失败")
		return "", false
	}
	defer src.Close()
	avatar, err := storeUploadedImage("avatar-*"+ext, src)
	if err != nil {
		_ = c.Error(err)
		webutil.Fail(c, 500, "头像保存失败，请检查服务账号权限及剩余空间")
		return "", false
	}
	return avatar, true
}

func collectSettingUpdates(c *gin.Context) map[string]interface{} {
	updates := map[string]interface{}{}
	for _, field := range []string{
		"site_title", "footer_info", "about_content", "profile_intro", "about_body", "theme",
		"motto", "email", "github_url", "bilibili_url", "profile_name",
		"hero_title", "hero_subtitle", "hero_background",
		"about_title", "about_hero_style",
	} {
		if value, submitted := c.GetPostForm(field); submitted {
			updates[field] = value
		}
	}
	if _, submitted := c.GetPostForm("hero_motion_present"); submitted {
		updates["hero_motion"] = c.PostForm("hero_motion") == "1"
	}
	return updates
}
