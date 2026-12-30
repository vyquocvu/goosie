package browser

import (
	"net/url"
	"strings"
	"time"
)

func UnresponsiveScriptPolicy(rawURL string, retryBudget time.Duration) (target string, disabled bool, timeout time.Duration, ok bool) {
	u, err := url.Parse(rawURL)
	if err != nil || !strings.EqualFold(u.Scheme, "goosie") || !strings.EqualFold(u.Host, "unresponsive") {
		return "", false, 0, false
	}
	action := u.Query().Get("action")
	target = u.Query().Get("url")
	if !IsHTTPURL(target) {
		return "", false, 0, false
	}
	switch action {
	case "stop":
		return target, true, 0, true
	case "wait":
		return target, false, retryBudget, true
	}
	return "", false, 0, false
}
