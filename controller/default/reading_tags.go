package _default

import (
	"net/url"
	"strings"
	"zeroone/model"
)

func readingTagNames(values []string) []string {
	names := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		name := strings.TrimSpace(value)
		if name != "" && !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	return names
}

// Each link toggles one tag, keeps page size and resets pagination.
func readingTagURLs(base string, query url.Values, selected []string, tags []model.Tag) (map[string]string, string) {
	q := url.Values{}
	for key, values := range query {
		q[key] = append([]string(nil), values...)
	}
	q.Del("page")
	q.Del("q")
	q.Del("tag")
	makeURL := func() string {
		if encoded := q.Encode(); encoded != "" {
			return base + "?" + encoded
		}
		return base
	}
	clearURL := makeURL()
	links := map[string]string{}
	for _, tag := range tags {
		q.Del("tag")
		found := false
		for _, name := range selected {
			if name == tag.Name {
				found = true
			} else {
				q.Add("tag", name)
			}
		}
		if !found {
			q.Add("tag", tag.Name)
		}
		links[tag.Name] = makeURL()
	}
	return links, clearURL
}
