package browser

import "strings"

func HasFocusObservingRule(hasRule func(string) bool, includeActive bool) bool {
	if hasRule("focus") {
		return true
	}
	if hasRule("focus-within") {
		return true
	}
	if hasRule("focus-visible") {
		return true
	}
	return includeActive && hasRule("active")
}

func ShouldBlurAddressBar(contentFocused bool, addressBarFocused bool) bool {
	return contentFocused && addressBarFocused
}

type IMEAction uint8

const (
	IMEActionMarked IMEAction = iota
	IMEActionCommit
)

type IMEPlan struct {
	Handled bool
	Reflow  bool
	Repaint bool
}

func PlanIMEAction(action IMEAction, changed bool) IMEPlan {
	switch action {
	case IMEActionMarked:
		return IMEPlan{Handled: true, Reflow: changed, Repaint: changed}
	case IMEActionCommit:
		return IMEPlan{Handled: true, Reflow: changed, Repaint: true}
	}
	return IMEPlan{}
}

func NoOpenerRel(rel string) bool {
	for _, token := range strings.Fields(strings.ToLower(rel)) {
		if token == "noopener" || token == "noreferrer" {
			return true
		}
	}
	return false
}

type LinkDisposition uint8

const (
	LinkDispositionSameTab LinkDisposition = iota
	LinkDispositionNewTab
	LinkDispositionIgnore
)

func ClassifyLinkTarget(target string, rel string) (LinkDisposition, string) {
	if strings.EqualFold(target, "_blank") || (target != "" && !strings.HasPrefix(target, "_")) {
		name := target
		if strings.EqualFold(name, "_blank") || NoOpenerRel(rel) {
			name = ""
		}
		return LinkDispositionNewTab, name
	}
	if target == "" || strings.EqualFold(target, "_self") || strings.EqualFold(target, "_parent") || strings.EqualFold(target, "_top") {
		return LinkDispositionSameTab, ""
	}
	return LinkDispositionIgnore, ""
}

type FindSignature struct {
	StyleResolves uint64
	LayoutBuilds  uint64
}

func FindNamedTabIndex(names []string, name string) int {
	if name == "" {
		return -1
	}
	for i, n := range names {
		if n == name {
			return i
		}
	}
	return -1
}
