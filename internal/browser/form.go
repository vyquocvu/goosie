package browser

import "strings"

type FormMethodKind uint8

const (
	FormMethodGet FormMethodKind = iota
	FormMethodPost
	FormMethodOther
)

func FormMethodKindFor(method string) FormMethodKind {
	switch strings.ToUpper(method) {
	case "", "GET":
		return FormMethodGet
	case "POST":
		return FormMethodPost
	default:
		return FormMethodOther
	}
}

func FormTargetContext(target string) (needsContext bool, name string) {
	target = strings.TrimSpace(target)
	if target == "" || strings.EqualFold(target, "_self") || strings.EqualFold(target, "_parent") || strings.EqualFold(target, "_top") {
		return false, ""
	}
	return true, ScriptPopupName(target)
}

func AppendFormQuery(targetURL, encoded string) string {
	if encoded == "" {
		return targetURL
	}
	if strings.Contains(targetURL, "?") {
		return targetURL + "&" + encoded
	}
	return targetURL + "?" + encoded
}

func FormContentType(enctype string) string {
	if enctype == "" {
		return "application/x-www-form-urlencoded"
	}
	return enctype
}
