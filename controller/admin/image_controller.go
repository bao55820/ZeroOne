package admin

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"zeroone/pkg/webutil"

	"github.com/gin-gonic/gin"
)

const (
	maxImageSize  = 5 << 20
	maxUploadBody = maxImageSize + (64 << 10) // multipart headers and boundary
)

var allowedImageTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png",
	".gif": "image/gif", ".webp": "image/webp",
}

type galleryImage struct {
	Name       string    `json:"name"`
	URL        string    `json:"url"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

func readGallery(dir string) ([]galleryImage, error) {
	items := []galleryImage{}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		items = append(items, galleryImage{entry.Name(), "/upload/images/" + url.PathEscape(entry.Name()), info.Size(), info.ModTime()})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ModifiedAt.Equal(items[j].ModifiedAt) {
			return items[i].Name > items[j].Name
		}
		return items[i].ModifiedAt.After(items[j].ModifiedAt)
	})
	return items, nil
}

// ListImages lists uploaded still images for the authenticated background picker.
func ListImages(c *gin.Context) {
	items, err := readGallery(imageUploadDir)
	if err != nil {
		webutil.Fail(c, 500, "图库加载失败，请重试")
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("page_size"))
	if size < 1 || size > 48 {
		size = 12
	}
	pages := max(1, (len(items)+size-1)/size)
	page = max(1, min(page, pages))
	start := (page - 1) * size
	c.JSON(200, gin.H{"code": 200, "data": gin.H{
		"items": items[start:min(start+size, len(items))], "total": len(items),
		"page": page, "page_size": size, "total_pages": pages,
	}})
}

// UploadImage serves article body images and site branding.
func UploadImage(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadBody)
	file, err := c.FormFile("file")
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			webutil.Fail(c, 413, "图片不能超过 5 MB")
		} else {
			webutil.Fail(c, 400, "未收到有效的图片文件")
		}
		return
	}
	if file.Size > maxImageSize {
		webutil.Fail(c, 413, "图片不能超过 5 MB")
		return
	}
	if file.Size <= 0 {
		webutil.Fail(c, 400, "图片文件为空")
		return
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	expectedMIME, ok := allowedImageTypes[ext]
	if !ok {
		webutil.Fail(c, 400, "仅支持 jpg、jpeg、png、gif、webp 图片")
		return
	}
	opened, err := file.Open()
	if err != nil {
		webutil.Fail(c, 400, "读取文件失败")
		return
	}
	defer opened.Close()
	buf := make([]byte, 512)
	n, err := opened.Read(buf)
	if err != nil && err != io.EOF {
		webutil.Fail(c, 400, "检测文件类型失败")
		return
	}
	if http.DetectContentType(buf[:n]) != expectedMIME {
		webutil.Fail(c, 400, "文件内容类型与扩展名不匹配")
		return
	}
	imageURL, err := storeUploadedImage("image-*"+ext, io.MultiReader(bytes.NewReader(buf[:n]), opened))
	if err != nil {
		_ = c.Error(err)
		webutil.Fail(c, 500, "图片保存失败，请检查服务账号权限及剩余空间")
		return
	}
	c.JSON(200, gin.H{"code": 200, "msg": "上传成功", "url": imageURL})
}
