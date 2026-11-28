package admin

import (
	"bytes"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestProfileAvatarUploadPreservesDirectoryAndServesImage(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("upload/images", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod("upload/images", 0755); err != nil {
		t.Fatal(err)
	}
	var avatar, body bytes.Buffer
	if err := png.Encode(&avatar, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("avatar_file", "avatar.PNG")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(avatar.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPut, "/admin/api/settings", &body)
	c.Request.Header.Set("Content-Type", form.FormDataContentType())
	imageURL, ok := saveProfileAvatar(c)
	if !ok || !strings.HasPrefix(imageURL, "/upload/images/") {
		t.Fatalf("avatar upload failed: URL=%q, response=%s", imageURL, rec.Body.String())
	}
	info, err := os.Stat("upload/images")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0755 {
		t.Fatalf("avatar upload changed directory permissions to %o", info.Mode().Perm())
	}
	router := gin.New()
	router.Static("/upload", "upload")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, imageURL, nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), avatar.Bytes()) {
		t.Fatalf("avatar could not be read through the application: %d, %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestSettingUpdatesOnlySubmittedActiveFields(t *testing.T) {
	for _, tc := range []struct {
		name string
		form url.Values
		want map[string]interface{}
	}{
		{
			"global settings",
			url.Values{"site_title": {"Blog"}, "footer_info": {""}, "about_content": {"公告"},
				"welcome_title": {"old"}, "hero_card_tags": {"old"}},
			map[string]interface{}{"site_title": "Blog", "footer_info": "", "about_content": "公告"},
		},
		{
			"homepage settings",
			url.Values{"hero_title": {"Welcome"}, "hero_subtitle": {""}, "hero_background": {""}, "hero_motion_present": {"1"}, "profile_name": {"Author"}},
			map[string]interface{}{"hero_title": "Welcome", "hero_subtitle": "", "hero_background": "", "hero_motion": false, "profile_name": "Author"},
		},
		{
			"about settings",
			url.Values{"motto": {"Keep it simple"}, "profile_intro": {""}, "about_body": {"## 关于我\n\n**独立正文**"}},
			map[string]interface{}{"motto": "Keep it simple", "profile_intro": "", "about_body": "## 关于我\n\n**独立正文**"},
		},
		{
			"about appearance",
			url.Values{"about_title": {"认识一下"}, "about_hero_style": {"forest"}},
			map[string]interface{}{"about_title": "认识一下", "about_hero_style": "forest"},
		},
		{
			"clear about body",
			url.Values{"about_body": {""}},
			map[string]interface{}{"about_body": ""},
		},
		{
			"retired publishing goal ignored",
			url.Values{"about_goal_title": {"记录技术"}, "about_goal_target": {"50"}},
			map[string]interface{}{},
		},
		{
			"retired homepage preferences ignored",
			url.Values{"hero_column_one": {"2"}, "hero_column_two": {"1"}},
			map[string]interface{}{},
		},
		{
			"invalid goal",
			url.Values{"about_goal_target": {"0"}},
			map[string]interface{}{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("PUT", "/admin/api/settings", strings.NewReader(tc.form.Encode()))
			c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if got := collectSettingUpdates(c); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v want %#v", got, tc.want)
			}
		})
	}
}
