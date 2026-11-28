package service

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type bookmarkRoundTrip func(*http.Request) (*http.Response, error)

func (f bookmarkRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBookmarkHeadNamesAndRelativeIcon(t *testing.T) {
	base, _ := url.Parse("https://example.com/tools/")
	name, icon := parseBookmarkHead([]byte(`<html><head><title>Long title &amp; tools</title><meta property="og:site_name" content="工具集 &amp; 文档"/><link rel="shortcut icon" href="../assets/icon.png"/></head></html>`), "text/html; charset=utf-8", base)
	if name != "工具集 & 文档" || icon == nil || icon.String() != "https://example.com/assets/icon.png" {
		t.Fatalf("name=%q icon=%v", name, icon)
	}
	name, icon = parseBookmarkHead([]byte(`<title> 网站   名称 </title><link rel="icon" href="http://127.0.0.1/icon">`), "text/html", base)
	if name != "网站 名称" || icon != nil {
		t.Fatalf("name=%q icon=%v", name, icon)
	}
}

func TestBookmarkRejectsPrivateAndNonWebDestinations(t *testing.T) {
	for _, raw := range []string{"http://127.0.0.1", "http://[::1]", "http://169.254.169.254", "http://10.1.2.3", "http://100.64.0.1", "http://[::ffff:127.0.0.1]", "http://example.com:3306", "file:///etc/passwd", "https://user:pass@example.com"} {
		if _, err := bookmarkURL(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	for _, raw := range []string{"0.0.0.0", "192.168.1.1", "198.18.0.1", "2001:db8::1", "64:ff9b::7f00:1", "fd00::1"} {
		if publicBookmarkIP(netip.MustParseAddr(raw)) {
			t.Fatalf("accepted IP %q", raw)
		}
	}
	if !publicBookmarkIP(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("rejected public IP")
	}
	service := NewBookmarkService()
	redirect, _ := http.NewRequest("GET", "http://127.0.0.1/", nil)
	if err := service.client.CheckRedirect(redirect, nil); err == nil {
		t.Fatal("accepted private redirect")
	}
}

func TestBookmarkFetchCachesMetadataAndIcon(t *testing.T) {
	service := NewBookmarkService()
	var requests atomic.Int32
	service.client = &http.Client{Transport: bookmarkRoundTrip(func(req *http.Request) (*http.Response, error) {
		requests.Add(1)
		if req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			t.Fatal("forwarded credentials")
		}
		body, contentType := `<title>Example Tools</title><link rel="icon" href="/icon.svg"/>`, "text/html"
		if req.URL.Path == "/icon.svg" {
			body, contentType = `<svg xmlns="http://www.w3.org/2000/svg"><rect width="16" height="16"/></svg>`, "image/svg+xml"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for i := 0; i < 2; i++ {
		data, err := service.Get(ctx, "https://example.com/tools")
		if err != nil || data.Name != "Example Tools" || data.IconType != "image/svg+xml" || len(data.Icon) == 0 {
			t.Fatalf("data=%+v err=%v", data, err)
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("cache missed: %d requests", requests.Load())
	}
}
