package browser

import (
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/js"
)

func BrowsingContextOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u == nil || u.Host == "" {
		return "null"
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" || scheme == "ws") && port == "80" {
		port = ""
	}
	if (scheme == "https" || scheme == "wss") && port == "443" {
		port = ""
	}
	if port != "" {
		host += ":" + port
	}
	switch scheme {
	case "http", "https", "ws", "wss":
		return scheme + "://" + host
	default:
		return "null"
	}
}

func AllowedWindowMessages(origin, opaqueKey string, messages []js.WindowMessage) []js.WindowMessage {
	if origin == "" {
		return nil
	}
	allowed := make([]js.WindowMessage, 0, len(messages))
	for _, message := range messages {
		ok := js.TargetOriginAllows(message.TargetOrigin, origin, message.Origin)
		if origin == "null" && message.TargetOrigin == "/" {
			ok = message.SourceKey == opaqueKey
		}
		if ok {
			allowed = append(allowed, message)
		}
	}
	return allowed
}

func RedirectWindowMessages(handle js.WindowHandle, messages []js.WindowMessage) {
	for i := range messages {
		messages[i].Target = handle
	}
}
