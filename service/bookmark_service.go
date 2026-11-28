package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

type BookmarkMetadata struct {
	Name     string `json:"name"`
	Icon     []byte `json:"-"`
	IconType string `json:"-"`
}

type bookmarkCacheEntry struct {
	ready   chan struct{}
	expires time.Time
	data    BookmarkMetadata
}

type BookmarkService struct {
	client *http.Client
	mu     sync.Mutex
	cache  map[string]*bookmarkCacheEntry
}

var SiteBookmarks = NewBookmarkService()

func publicBookmarkIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, block := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16"} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return true
}

func bookmarkURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		(u.Port() != "" && u.Port() != "80" && u.Port() != "443") {
		return nil, fmt.Errorf("invalid website URL")
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !publicBookmarkIP(ip) {
		return nil, fmt.Errorf("private website address")
	}
	u.Fragment = ""
	return u, nil
}

func NewBookmarkService() *BookmarkService {
	transport := &http.Transport{
		Proxy: nil, MaxIdleConns: 16, MaxIdleConnsPerHost: 2, IdleConnTimeout: time.Minute,
		TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 3 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			if len(addresses) == 0 {
				return nil, fmt.Errorf("website has no address")
			}
			// Reject mixed public/private DNS results and dial the checked IP directly.
			for _, ip := range addresses {
				if !publicBookmarkIP(ip) {
					return nil, fmt.Errorf("private website address")
				}
			}
			dialer := net.Dialer{Timeout: 3 * time.Second}
			for _, ip := range addresses {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				err = dialErr
			}
			return nil, err
		},
	}
	return &BookmarkService{
		client: &http.Client{Transport: transport, Timeout: 4 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("too many website redirects")
			}
			_, err := bookmarkURL(req.URL.String())
			return err
		}},
		cache: map[string]*bookmarkCacheEntry{},
	}
}

func (s *BookmarkService) Get(ctx context.Context, raw string) (BookmarkMetadata, error) {
	u, err := bookmarkURL(raw)
	if err != nil {
		return BookmarkMetadata{}, err
	}
	key := u.String()
	s.mu.Lock()
	entry := s.cache[key]
	if entry == nil || time.Now().After(entry.expires) {
		if len(s.cache) >= 128 {
			for k, e := range s.cache {
				select {
				case <-e.ready:
					delete(s.cache, k)
				default:
				}
				if len(s.cache) < 128 {
					break
				}
			}
			if len(s.cache) >= 128 {
				s.mu.Unlock()
				return BookmarkMetadata{}, fmt.Errorf("website lookup busy")
			}
		}
		entry = &bookmarkCacheEntry{ready: make(chan struct{}), expires: time.Now().Add(24 * time.Hour)}
		s.cache[key] = entry
		go func() {
			fetchCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			entry.data = s.fetch(fetchCtx, u)
			s.mu.Lock()
			if len(entry.data.Icon) == 0 {
				entry.expires = time.Now().Add(5 * time.Minute)
			}
			close(entry.ready)
			s.mu.Unlock()
		}()
	}
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		return BookmarkMetadata{}, ctx.Err()
	case <-entry.ready:
		return entry.data, nil
	}
}

func (s *BookmarkService) read(ctx context.Context, u *url.URL, limit int64) ([]byte, *http.Response, error) {
	if _, err := bookmarkURL(u.String()); err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "GinBlog-Bookmark/1.0")
	response, err := s.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, response, fmt.Errorf("website status %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if int64(len(body)) > limit {
		return nil, response, fmt.Errorf("website response too large")
	}
	return body, response, err
}

func parseBookmarkHead(body []byte, contentType string, base *url.URL) (string, *url.URL) {
	reader, err := charset.NewReader(bytes.NewReader(body), contentType)
	if err != nil {
		return "", nil
	}
	tokens := html.NewTokenizer(reader)
	var title, siteName, iconHref string
	inTitle := false
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			name := siteName
			if name == "" {
				name = title
			}
			name = strings.Join(strings.Fields(name), " ")
			runes := []rune(name)
			if len(runes) > 80 {
				name = string(runes[:80])
			}
			var icon *url.URL
			if ref, err := url.Parse(iconHref); err == nil && iconHref != "" {
				candidate := base.ResolveReference(ref)
				if _, err := bookmarkURL(candidate.String()); err == nil {
					icon = candidate
				}
			}
			return name, icon
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			attrs := map[string]string{}
			for _, a := range token.Attr {
				attrs[strings.ToLower(a.Key)] = a.Val
			}
			switch token.Data {
			case "title":
				inTitle = true
			case "meta":
				if strings.EqualFold(attrs["property"], "og:site_name") || strings.EqualFold(attrs["name"], "application-name") {
					if siteName == "" {
						siteName = attrs["content"]
					}
				}
			case "link":
				for _, rel := range strings.Fields(strings.ToLower(attrs["rel"])) {
					if rel == "icon" || (rel == "apple-touch-icon" && iconHref == "") {
						iconHref = attrs["href"]
					}
				}
			}
		case html.TextToken:
			if inTitle {
				title += string(tokens.Text())
			}
		case html.EndTagToken:
			if tokens.Token().Data == "title" {
				inTitle = false
			}
		}
	}
}

func (s *BookmarkService) fetch(ctx context.Context, u *url.URL) BookmarkMetadata {
	result := BookmarkMetadata{Name: strings.TrimPrefix(u.Hostname(), "www.")}
	favicon := u.ResolveReference(&url.URL{Path: "/favicon.ico"})
	icon := favicon
	if body, response, err := s.read(ctx, u, 1024*1024); err == nil {
		if name, found := parseBookmarkHead(body, response.Header.Get("Content-Type"), response.Request.URL); name != "" || found != nil {
			if name != "" {
				result.Name = name
			}
			if found != nil {
				icon = found
			}
		}
	}
	for _, candidate := range []*url.URL{icon, favicon} {
		body, _, err := s.read(ctx, candidate, 256*1024)
		if err != nil || len(body) == 0 {
			continue
		}
		kind := http.DetectContentType(body)
		if bytes.HasPrefix(bytes.TrimSpace(body), []byte("<svg")) || (bytes.HasPrefix(bytes.TrimSpace(body), []byte("<?xml")) && bytes.Contains(body, []byte("<svg"))) {
			kind = "image/svg+xml"
		}
		switch kind {
		case "image/png", "image/jpeg", "image/gif", "image/webp", "image/x-icon", "image/vnd.microsoft.icon", "image/svg+xml":
			result.Icon, result.IconType = body, kind
			return result
		}
		if candidate.String() == favicon.String() {
			break
		}
	}
	return result
}
