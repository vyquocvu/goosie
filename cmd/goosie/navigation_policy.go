package main

import (
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/toolbar"
)

func navigationSchemeAllowed(source, target string) bool {
	targetURL, err := url.Parse(strings.TrimSpace(target))
	if err != nil {
		return false
	}
	if targetURL.Scheme == "" {
		sourceURL, sourceErr := url.Parse(strings.TrimSpace(source))
		if sourceErr != nil {
			return false
		}
		targetURL = sourceURL.ResolveReference(targetURL)
	}
	switch strings.ToLower(targetURL.Scheme) {
	case "http", "https":
		return true
	case "file":
		sourceURL, sourceErr := url.Parse(strings.TrimSpace(source))
		return sourceErr == nil && strings.EqualFold(sourceURL.Scheme, "file")
	default:
		return false
	}
}

func sameDocumentURL(current, target string) bool {
	a, errA := url.Parse(current)
	b, errB := url.Parse(target)
	if errA != nil || errB != nil || a == nil || b == nil {
		return false
	}
	if a.EscapedFragment() == b.EscapedFragment() {
		return false
	}
	a.Fragment, a.RawFragment = "", ""
	b.Fragment, b.RawFragment = "", ""
	return a.String() == b.String()
}

func historyStateAt(seed historySeed, h *toolbar.History) []byte {
	if h == nil {
		return nil
	}
	_, states, _, index := h.Snapshot()
	if index >= 0 && index < len(states) {
		return append([]byte(nil), states[index]...)
	}
	if seed.Index >= 0 && seed.Index < len(seed.States) {
		return append([]byte(nil), seed.States[seed.Index]...)
	}
	return nil
}
