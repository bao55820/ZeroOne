package admin

import (
	"bytes"
	"image"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"zeroone/model"

	"github.com/gin-gonic/gin"
)

func TestPostCoverValidationAndRollback(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("upload/images", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod("upload/images", 0755); err != nil {
		t.Fatal(err)
	}
	var valid bytes.Buffer
	if err := png.Encode(&valid, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		content []byte
		ok      bool
	}{
		{"cover.png", valid.Bytes(), true}, {"fake.png", []byte("invalid"), false},
		{"bad.svg", []byte("<svg/>"), false}, {"big.png", make([]byte, maxImageSize+1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			writer.WriteField("pin_present", "1")
			writer.WriteField("is_pinned", "1")
			part, err := writer.CreateFormFile("cover_file", tc.name)
			if err != nil {
				t.Fatal(err)
			}
			part.Write(tc.content)
			writer.Close()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("PUT", "/post", &body)
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			article := model.Article{Img: "/upload/original.png"}
			err = applyPostPresentation(c, &article)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected validation: %v", err)
			}
			if !tc.ok && article.Img != "/upload/original.png" {
				t.Fatal("invalid upload replaced original")
			}
			if tc.ok {
				stored, err := os.ReadFile("." + article.Img)
				if err != nil || !bytes.Equal(stored, tc.content) || !article.IsPinned {
					t.Fatal("cover or pin not saved")
				}
				removeFailedCover(c, article.Img)
				if _, err := os.Stat("." + article.Img); !os.IsNotExist(err) {
					t.Fatal("new file remained after failed save")
				}
			}
		})
	}
	info, err := os.Stat("upload/images")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0755 {
		t.Fatalf("cover upload changed directory permissions to %o", info.Mode().Perm())
	}
}

func TestPostCoverRemovalAndLegacyPreservation(t *testing.T) {
	for _, tc := range []struct {
		form   url.Values
		img    string
		pinned bool
	}{
		{url.Values{}, "/upload/original.png", true},
		{url.Values{"cover_remove": {"1"}, "pin_present": {"1"}}, "", false},
		{url.Values{"cover_remove": {"0"}, "pin_present": {"1"}, "is_pinned": {"1"}}, "/upload/original.png", true},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("PUT", "/post", strings.NewReader(tc.form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		article := model.Article{Img: "/upload/original.png", IsPinned: true}
		if err := applyPostPresentation(c, &article); err != nil {
			t.Fatal(err)
		}
		if article.Img != tc.img || article.IsPinned != tc.pinned {
			t.Fatalf("unexpected edit: %+v", article)
		}
	}
}
