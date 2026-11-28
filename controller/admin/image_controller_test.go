package admin

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestGalleryFiltersAndPaginatesStillImages(t *testing.T) {
	t.Chdir(t.TempDir())
	items, err := readGallery("missing")
	if err != nil || len(items) != 0 {
		t.Fatalf("missing gallery: %v %v", items, err)
	}
	dir := "upload/images"
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"old.jpg", "new.PNG", "animated.gif", "notes.txt"} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		at := time.Unix(int64(i), 0)
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("old.jpg", filepath.Join(dir, "linked.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.webp"), 0755); err != nil {
		t.Fatal(err)
	}
	items, err = readGallery(dir)
	if err != nil || len(items) != 2 || items[0].Name != "new.PNG" || items[1].Name != "old.jpg" {
		t.Fatalf("incorrect gallery contents: %+v %v", items, err)
	}
	r := gin.New()
	r.GET("/images", ListImages)
	for _, query := range []string{"?page=99&page_size=1", "?page=-2&page_size=1", "?page=bad&page_size=500"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/images"+query, nil))
		var result struct {
			Code int
			Data struct {
				Items      []galleryImage
				Page       int
				Total      int
				TotalPages int `json:"total_pages"`
				PageSize   int `json:"page_size"`
			}
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Code != 200 || result.Data.Total != 2 || result.Data.Page < 1 || result.Data.Page > result.Data.TotalPages || len(result.Data.Items) == 0 || result.Data.PageSize > 48 {
			t.Fatalf("invalid pagination: %s", rec.Body.String())
		}
	}
}

func TestUploadImageValidationAndStorage(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("upload/images", 0770); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod("upload/images", 0770); err != nil {
		t.Fatal(err)
	}
	var valid bytes.Buffer
	if err := png.Encode(&valid, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.POST("/upload", UploadImage)
	for _, tc := range []struct {
		name string
		data []byte
		code int
	}{
		{"valid.PNG", valid.Bytes(), 200},
		{"at-limit.png", append(append([]byte(nil), valid.Bytes()...), make([]byte, maxImageSize-valid.Len())...), 200},
		{"fake.png", []byte("not an image"), 400},
		{"invalid.svg", []byte("<svg></svg>"), 400},
		{"empty.jpg", nil, 400},
		{"large.png", make([]byte, maxImageSize+1), 413},
		{"excessive.png", make([]byte, maxUploadBody+1), 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			part, err := writer.CreateFormFile("file", tc.name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = part.Write(tc.data); err != nil {
				t.Fatal(err)
			}
			if err = writer.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/upload", &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			var result struct {
				Code int    `json:"code"`
				URL  string `json:"url"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Code != tc.code {
				t.Fatalf("got %s, want code %d", rec.Body.String(), tc.code)
			}
			if tc.code == 200 {
				if !strings.HasPrefix(result.URL, "/upload/images/") {
					t.Fatalf("unexpected URL %q", result.URL)
				}
				stored, err := os.ReadFile(filepath.Join(".", result.URL))
				if err != nil || !bytes.Equal(stored, tc.data) {
					t.Fatalf("uploaded bytes not preserved: %v", err)
				}
			}
		})
	}
	files, err := os.ReadDir("upload/images")
	if err != nil || len(files) != 2 {
		t.Fatalf("invalid uploads wrote files: count=%d err=%v", len(files), err)
	}
	dir, err := os.Stat("upload/images")
	if err != nil || dir.Mode().Perm() != 0770 {
		t.Fatal("upload must not change the existing directory permissions", err)
	}
}
