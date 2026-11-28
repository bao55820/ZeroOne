// Package toolutil manages disposable output from manual verification tools.
package toolutil

import (
	"os"
	"path/filepath"
)

// FixturePath creates the selected fixture directory before returning a path.
// GIN_BLOG_TEMP_DIR can redirect all verification output outside the workspace.
func FixturePath(name string) string {
	root := os.Getenv("GIN_BLOG_TEMP_DIR")
	if root == "" {
		root = "temp"
	}
	dir := filepath.Join(root, "fixtures")
	if err := os.MkdirAll(dir, 0700); err != nil {
		panic(err)
	}
	return filepath.Join(dir, name)
}
