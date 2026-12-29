package browser

import (
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/viewsource"
)

func unwrapViewSourceNavigation(rawURL string) string {
	for {
		target, ok := viewsource.IsViewSourceURL(strings.TrimSpace(rawURL))
		if !ok {
			return strings.TrimSpace(rawURL)
		}
		rawURL = target
	}
}

func IsInternalNavigationURL(rawURL string) bool {
	target := unwrapViewSourceNavigation(rawURL)
	if strings.HasPrefix(strings.ToLower(target), "goosie://") {
		return true
	}
	u, err := url.Parse(target)
	return err == nil && strings.EqualFold(u.Scheme, "goosie")
}

func ValidScriptPopupURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u == nil {
		return false
	}
	if IsAboutBlankURL(raw) {
		return true
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	return u.Hostname() != ""
}

func IsAboutBlankURL(rawURL string) bool {
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	if !strings.HasPrefix(lower, "about:") {
		return false
	}
	rest := lower[len("about:"):]
	if index := strings.IndexAny(rest, "?#"); index >= 0 {
		rest = rest[:index]
	}
	return rest == "blank"
}
