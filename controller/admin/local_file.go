package admin

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const imageUploadDir = "upload/images"

// Keep existing directory permissions; the application serves these files.
// Gin's SaveUploadedFile chmods the directory even when it already exists.
func storeUploadedImage(pattern string, src io.Reader) (string, error) {
	if err := os.MkdirAll(imageUploadDir, 0755); err != nil {
		return "", err
	}
	dest, err := os.CreateTemp(imageUploadDir, pattern)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(dest, src)
	if closeErr := dest.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(dest.Name())
		return "", err
	}
	return "/upload/images/" + filepath.Base(dest.Name()), nil
}

func deleteLocalFile(fileURL string) {
	if fileURL == "" {
		return
	}
	localPath := strings.TrimPrefix(fileURL, "/")
	if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
		log.Printf("删除文件失败: %s, err: %v", localPath, err)
	}
}
