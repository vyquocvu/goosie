package style

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func parseFlexDirection(v string) FlexDirection {
	switch v {
	case "row-reverse":
		return FlexRowReverse
	case "column":
		return FlexColumn
	case "column-reverse":
		return FlexColumnReverse
	}
	return FlexRow
}

func parseFlexWrap(v string) FlexWrap {
	s := strings.ToLower(strings.TrimSpace(v))
	parts := strings.Fields(s)
	wrap := -1
	balance := false
	for _, p := range parts {
		switch p {
		case "nowrap":
			if wrap >= 0 || balance || len(parts) != 1 {
				return FlexNowrap
			}
			wrap = int(FlexNowrap)
		case "wrap":
			if wrap >= 0 {
				return FlexNowrap
			}
			wrap = int(FlexWrapValue)
		case "wrap-reverse":
			if wrap >= 0 {
				return FlexNowrap
			}
			wrap = int(FlexWrapReverse)
		case "balance":
			if balance {
				return FlexNowrap
			}
			balance = true
		default:
			return FlexNowrap
		}
	}
	if balance {
		if wrap == int(FlexWrapReverse) {
			return FlexWrapReverseBalance
		}
		if wrap < 0 || wrap == int(FlexWrapValue) {
			return FlexWrapBalance
		}
	}
	if wrap >= 0 {
		return FlexWrap(wrap)
	}
	return FlexNowrap
}

func parseFlexFlow(cs *ComputedStyle, v string) {
	parts := splitTopLevelSpace(v)
	if len(parts) == 0 {
		return
	}
	dir := FlexRow
	wrap := -1
	balance := false
	dirSet := false
	for _, part := range parts {
		switch lower := strings.ToLower(strings.TrimSpace(part)); lower {
		case "row", "row-reverse", "column", "column-reverse":
			if dirSet {
				return
			}
			dir = parseFlexDirection(lower)
			dirSet = true
		case "nowrap":
			if wrap >= 0 || balance {
				return
			}
			wrap = int(FlexNowrap)
		case "wrap":
			if wrap >= 0 {
				return
			}
			wrap = int(FlexWrapValue)
		case "wrap-reverse":
			if wrap >= 0 {
				return
			}
			wrap = int(FlexWrapReverse)
		case "balance":
			if balance {
				return
			}
			balance = true
		default:
			return
		}
	}
	cs.FlexDirection = dir
	if balance {
		if wrap == int(FlexWrapReverse) {
			cs.FlexWrap = FlexWrapReverseBalance
		} else {
			cs.FlexWrap = FlexWrapBalance
		}
		return
	}
	if wrap >= 0 {
		cs.FlexWrap = FlexWrap(wrap)
	} else {
		cs.FlexWrap = FlexNowrap
	}
}

func parseColorValue(v string) css.Color {
	return parseColorValueWithScheme(v, "")
}

func parseColorValueWithScheme(v, scheme string) css.Color {
	c, _ := css.ParseColorWithScheme(v, scheme)
	return c
}

func isCurrentColor(v string) bool {
	v = strings.TrimSpace(v)
	const want = "currentcolor"
	if len(v) != len(want) {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != want[i] {
			return false
		}
	}
	return true
}

func resolveCurrentColor(cs *ComputedStyle, matched []*indexedSelector, inline, hints []css.Declaration) {
	var bg bool
	visit := func(prop, value string) {
		if prop != "background-color" || bg {
			return
		}
		bg = true
		if isCurrentColor(value) {
			cs.BackgroundColor = cs.Color
		}
	}
	for i := len(hints) - 1; i >= 0; i-- {
		visit(hints[i].Property, hints[i].Value)
	}
	for i := len(inline) - 1; i >= 0; i-- {
		visit(inline[i].Property, inline[i].Value)
	}
	for i := len(matched) - 1; i >= 0; i-- {
		decls := matched[i].rule.Declarations
		for j := len(decls) - 1; j >= 0; j-- {
			visit(decls[j].Property, decls[j].Value)
		}
	}
	if strings.Contains(strings.ToLower(cs.BackgroundColorRaw), "currentcolor") {
		cur := "rgba(" + strconv.Itoa(int(cs.Color.R)) + "," + strconv.Itoa(int(cs.Color.G)) + "," + strconv.Itoa(int(cs.Color.B)) + "," + strconv.FormatFloat(float64(cs.Color.A)/255.0, 'f', -1, 64) + ")"
		resolved := strings.ReplaceAll(strings.ToLower(cs.BackgroundColorRaw), "currentcolor", cur)
		if c, ok := css.ParseColorWithScheme(resolved, cs.scheme()); ok {
			cs.BackgroundColor = c
		}
	}
	if cs.OutlineColorCurrent {
		cs.OutlineColor = cs.Color
	}
}

func parseBackgroundColor(v string) css.Color {
	return parseBackgroundColorWithScheme(v, "")
}

func parseBackgroundColorWithScheme(v, scheme string) css.Color {
	if c, ok := css.ParseColorWithScheme(v, scheme); ok {
		return c
	}
	s := v
	for {
		urlIdx := strings.Index(strings.ToLower(s), "url(")
		if urlIdx < 0 {
			break
		}
		depth := 0
		end := urlIdx
		for end < len(s) {
			if s[end] == '(' {
				depth++
			} else if s[end] == ')' {
				depth--
				if depth == 0 {
					end++
					break
				}
			}
			end++
		}
		s = strings.TrimSpace(s[end:])
	}
	for _, tok := range splitOutsideParens(s) {
		if c, ok := css.ParseColorWithScheme(tok, scheme); ok {
			return c
		}
	}
	return css.Color{}
}

func extractBackgroundURL(v string) string {
	if target := extractImageSetURL(v); target != "" {
		return target
	}
	t, ok := css.ScanURL(v)
	if !ok {
		return ""
	}
	target := css.URLPayload(t)
	if target == "" || target == "none" {
		return ""
	}
	return target
}

func extractImageSetURL(v string) string {
	lower := strings.ToLower(v)
	start := -1
	for _, fn := range []string{"-webkit-image-set(", "image-set("} {
		if idx := strings.Index(lower, fn); idx >= 0 {
			start = idx + len(fn)
			break
		}
	}
	if start < 0 {
		return ""
	}
	depth := 1
	end := start
	for end < len(v) && depth > 0 {
		switch v[end] {
		case '(':
			depth++
		case ')':
			depth--
		}
		end++
	}
	if depth != 0 || end <= start {
		return ""
	}
	body := v[start : end-1]
	for _, cand := range splitTopLevelCommaCSS(body) {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			continue
		}
		if t, ok := css.ScanURL(cand); ok {
			if target := css.URLPayload(t); target != "" && target != "none" {
				return target
			}
		}
		if len(cand) >= 2 && (cand[0] == '"' || cand[0] == '\'') {
			q := cand[0]
			if closeIdx := strings.IndexByte(cand[1:], q); closeIdx >= 0 {
				if target := strings.TrimSpace(cand[1 : 1+closeIdx]); target != "" && target != "none" {
					return target
				}
			}
		}
	}
	return ""
}

func splitTopLevelCommaCSS(s string) []string {
	var parts []string
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func cssWideKeywordValue(v css.Value) (string, bool) {
	switch v.Type {
	case css.ValueInherit:
		return "inherit", true
	case css.ValueInitial:
		return "initial", true
	case css.ValueUnset:
		return "unset", true
	case css.ValueKeyword:
		switch strings.ToLower(strings.TrimSpace(v.Str)) {
		case "revert":
			return "revert", true
		case "revert-layer":
			return "revert-layer", true
		}
	}
	return "", false
}

func hasMixedCSSWideKeyword(v css.Value) bool {
	if v.Type != css.ValueList {
		return false
	}
	for _, part := range v.Parts {
		if _, ok := cssWideKeywordValue(part); ok {
			return true
		}
	}
	return false
}

func isBareCSSWideKeyword(tok string) bool {
	switch strings.ToLower(tok) {
	case "inherit", "initial", "unset":
		return true
	}
	return false
}

func cssWideKeyword(parts []string) (string, bool) {
	if len(parts) != 1 || !isBareCSSWideKeyword(parts[0]) {
		return "", false
	}
	return strings.ToLower(parts[0]), true
}

func cssWideKeywordAheadOfTheSize(parts []string, sizeIdx int) bool {
	for _, p := range parts[:sizeIdx] {
		if isBareCSSWideKeyword(p) {
			return true
		}
	}
	return false
}
