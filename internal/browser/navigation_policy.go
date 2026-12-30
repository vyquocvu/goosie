package browser

import (
	"net/url"
	"strings"
)

func NavigationSchemeAllowed(source, target string) bool {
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

func SameDocumentURL(current, target string) bool {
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

func HistoryStateAt(seedIndex int, seedStates [][]byte, snapshotIndex int, snapshotStates [][]byte) []byte {
	if snapshotIndex >= 0 && snapshotIndex < len(snapshotStates) {
		return append([]byte(nil), snapshotStates[snapshotIndex]...)
	}
	if seedIndex >= 0 && seedIndex < len(seedStates) {
		return append([]byte(nil), seedStates[seedIndex]...)
	}
	return nil
}
