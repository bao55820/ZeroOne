package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadPageTemplates(t *testing.T) {
	pages, err := loadPageTemplates(".", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"default/home.html", "default/about.html", "default/detail.html"} {
		if pages.Lookup(name) == nil {
			t.Errorf("production loader did not register %s", name)
		}
	}
	var menu bytes.Buffer
	if err := pages.ExecuteTemplate(&menu, "header_menu.html", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(menu.String(), "版本："+releaseVersion) ||
		(releaseDate != "" && !strings.Contains(menu.String(), "构建日期："+releaseDate)) {
		t.Fatal("administrator menu does not report the running build")
	}
}

func TestLoadPageTemplatesRejectsMissingPartial(t *testing.T) {
	root := t.TempDir()
	for group, source := range map[string]string{
		"admin":   `{{define "admin/index.html"}}后台{{end}}`,
		"default": `{{define "default/about.html"}}{{if .Contact}}联系{{else}}{{template "default/missing.html" .}}{{end}}{{end}}`,
	} {
		dir := filepath.Join(root, "templates", group)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, group+".html"), []byte(source), 0644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := loadPageTemplates(root, "")
	if err == nil || !strings.Contains(err.Error(), "default/missing.html") {
		t.Fatalf("expected startup error naming the missing partial, got %v", err)
	}
}

func TestLoadPageTemplatesRejectsMissingDirectPage(t *testing.T) {
	root := t.TempDir()
	for _, group := range []string{"admin", "default"} {
		source := filepath.Join("templates", group)
		destination := filepath.Join(root, source)
		if err := os.CopyFS(destination, os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(root, "templates", "default", "detail.html")); err != nil {
		t.Fatal(err)
	}
	_, err := loadPageTemplates(root, "")
	if err == nil || !strings.Contains(err.Error(), "default/detail.html") {
		t.Fatalf("expected startup error naming the missing page, got %v", err)
	}
}
