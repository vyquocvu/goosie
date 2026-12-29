package css

import (
	"strconv"
	"strings"
)

func supportsConditionTrue(cond string) bool {
	cond = strings.TrimSpace(strings.ToLower(cond))
	if strings.HasPrefix(cond, "not") {
		return !supportsConditionTrue(strings.TrimSpace(strings.TrimPrefix(cond, "not")))
	}
	if groups := splitOutsideParens(cond, " or "); len(groups) > 1 {
		for _, g := range groups {
			if supportsConditionTrue(g) {
				return true
			}
		}
		return false
	}
	if groups := splitOutsideParens(cond, " and "); len(groups) > 1 {
		for _, g := range groups {
			if !supportsConditionTrue(g) {
				return false
			}
		}
		return true
	}
	return supportsFeatureTrue(cond)
}

func SupportsSelector(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	selectors, err := ParseSelectorListStrict(text)
	return err == nil && len(selectors) > 0
}

func supportsFeatureTrue(test string) bool {
	test = strings.TrimSpace(test)
	if strings.HasPrefix(test, "selector(") && strings.HasSuffix(test, ")") {
		return SupportsSelector(test[len("selector(") : len(test)-1])
	}
	if !strings.HasPrefix(test, "(") || !strings.HasSuffix(test, ")") {
		return false
	}
	inner := strings.TrimSpace(test[1 : len(test)-1])
	colon := strings.IndexByte(inner, ':')
	if colon < 0 {
		return false
	}
	prop := strings.TrimSpace(inner[:colon])
	value := strings.TrimSpace(inner[colon+1:])
	if prop == "color" {
		_, ok := ParseColor(value)
		return ok
	}
	if !SupportsProperty(prop) {
		return false
	}
	if value == "" {
		return false
	}
	switch prop {
	case "font-weight":
		_, ok := FontWeightValue(value, false, false)
		return ok
	case "font-stretch", "font-width":
		_, ok := FontStretchValue(value, false, false)
		return ok
	case "font-style":
		_, ok := FontStyleValue(value, false, false)
		return ok
	case "font-family":
		_, ok := FontFamilyList(value)
		return ok
	case "font":
		_, ok := FontShorthandValue(value)
		return ok
	}
	if prop == "display" {
		switch value {
		case "grid", "inline-grid", "flex", "inline-flex", "subgrid":
			return value != "subgrid"
		case "block", "inline-block", "table", "table-row", "table-cell", "table-row-group":
			return true
		}
	}
	return true
}

func SplitOutsideParens(s, sep string) []string {
	return splitOutsideParens(s, sep)
}

func splitOutsideParens(s, sep string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); {
		switch s[i] {
		case '(':
			depth++
			i++
		case ')':
			if depth > 0 {
				depth--
			}
			i++
		default:
			if depth == 0 && i+len(sep) <= len(s) && s[i:i+len(sep)] == sep {
				out = append(out, strings.TrimSpace(s[start:i]))
				i += len(sep)
				start = i
				continue
			}
			i++
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

func MatchMediaWithOptions(cond string, opts MediaOptions) bool {
	cond = strings.TrimSpace(cond)
	if cond == "" || strings.EqualFold(cond, "all") {
		return true
	}
	vw := opts.ViewportWidth
	if vw <= 0 {
		vw = defaultMediaViewportWidth
	}
	p := &parser{
		mediaWidth:   vw,
		darkMode:     opts.DarkMode,
		highContrast: opts.HighContrast,
	}
	return p.mediaConditionTrue(cond)
}

func MatchMedia(cond string, viewportWidth float32) bool {
	return MatchMediaWithOptions(cond, MediaOptions{ViewportWidth: viewportWidth})
}

func (p *parser) mediaConditionTrue(cond string) bool {
	for _, group := range splitTopLevel(cond, ',') {
		if p.mediaGroupTrue(group) {
			return true
		}
	}
	return false
}

func (p *parser) mediaGroupTrue(group string) bool {
	group = strings.TrimSpace(strings.ToLower(group))
	if group == "" || group == "all" {
		return true
	}
	negate := false
	if strings.HasPrefix(group, "not") && !mediaIdentContinues(group, len("not")) && !mediaFunctionAt(group, len("not")) {
		negate = true
		group = strings.TrimSpace(group[len("not"):])
	}
	result := p.mediaPartsValue(group)
	if negate {
		result = mediaInvert(result)
	}
	return result == mediaTrue
}

type mediaTruth int

const (
	mediaFalse mediaTruth = iota
	mediaTrue
	mediaUnknown
)

func mediaInvert(v mediaTruth) mediaTruth {
	switch v {
	case mediaTrue:
		return mediaFalse
	case mediaFalse:
		return mediaTrue
	}
	return mediaUnknown
}

func mediaConjoin(a, b mediaTruth) mediaTruth {
	if a == mediaFalse || b == mediaFalse {
		return mediaFalse
	}
	if a == mediaUnknown || b == mediaUnknown {
		return mediaUnknown
	}
	return mediaTrue
}

func mediaDisjoin(a, b mediaTruth) mediaTruth {
	if a == mediaTrue || b == mediaTrue {
		return mediaTrue
	}
	if a == mediaUnknown || b == mediaUnknown {
		return mediaUnknown
	}
	return mediaFalse
}

func (p *parser) mediaPartsValue(group string) mediaTruth {
	value := mediaUnknown
	connected := false
	operator := byte(0)
	kind := byte(0)
	for _, part := range splitMediaParts(group) {
		switch part {
		case "and", "or":
			if !connected || operator != 0 {
				return mediaUnknown
			}
			operator = part[0]
			if kind != 0 && kind != operator {
				return mediaUnknown
			}
			kind = operator
			continue
		case "only":
			continue
		case "not":
			return mediaUnknown
		}
		next := p.mediaPartValue(part)
		if !connected {
			value = next
			connected = true
			continue
		}
		if operator == 0 {
			return mediaUnknown
		}
		if operator == 'o' {
			value = mediaDisjoin(value, next)
		} else {
			value = mediaConjoin(value, next)
		}
		operator = 0
	}
	if !connected || operator != 0 {
		return mediaUnknown
	}
	return value
}

func (p *parser) mediaPartValue(part string) mediaTruth {
	if holds, ok := p.mediaRangeHolds(part); ok {
		if holds {
			return mediaTrue
		}
		return mediaFalse
	}
	if part == "" {
		return mediaUnknown
	}
	if !strings.Contains(part, "(") {
		if part == "print" {
			return mediaFalse
		}
		return mediaTrue
	}
	name, val, ok := mediaFeature(part)
	if !ok {
		return mediaUnknown
	}
	switch name {
	case "all":
		if val == "" {
			return mediaTrue
		}
	case "min-width", "min-device-width":
		if px, isLen := cssPx(val); isLen {
			if p.mediaWidth < px {
				return mediaFalse
			}
			return mediaTrue
		}
		return mediaUnknown
	case "max-width", "max-device-width":
		if px, isLen := cssPx(val); isLen {
			if p.mediaWidth > px {
				return mediaFalse
			}
			return mediaTrue
		}
		return mediaUnknown
	case "orientation":
		if val == "portrait" {
			return mediaFalse
		}
	case "prefers-color-scheme":
		switch val {
		case "":
			return mediaTrue
		case "light":
			if p.darkMode {
				return mediaFalse
			}
			return mediaTrue
		case "dark":
			if !p.darkMode {
				return mediaFalse
			}
			return mediaTrue
		default:
			return mediaFalse
		}
	case "prefers-reduced-motion":
		switch val {
		case "no-preference":
			return mediaTrue
		default:
			return mediaFalse
		}
	case "prefers-contrast":
		if p.highContrast {
			switch val {
			case "", "more", "custom":
				return mediaTrue
			default:
				return mediaFalse
			}
		}
		switch val {
		case "no-preference":
			return mediaTrue
		default:
			return mediaFalse
		}
	case "forced-colors":
		switch val {
		case "none":
			return mediaTrue
		default:
			return mediaFalse
		}
	case "min-device-pixel-ratio", "-webkit-min-device-pixel-ratio":
		if f, err := strconv.ParseFloat(val, 32); err == nil && mediaDevicePixelRatio < float32(f) {
			return mediaFalse
		}
	case "pointer", "any-pointer":
		if val == "coarse" {
			return mediaFalse
		}
	case "hover", "any-hover":
		if val == "none" {
			return mediaFalse
		}
	case "-moz-touch-enabled":
		return mediaFalse
	}
	if mediaFeatureKnown(name) {
		return mediaTrue
	}
	return mediaUnknown
}

func mediaFeatureKnown(name string) bool {
	name = strings.TrimPrefix(strings.TrimPrefix(name, "min-"), "max-")
	switch name {
	case "width", "height", "device-width", "device-height", "aspect-ratio", "device-aspect-ratio",
		"orientation", "overflow-block", "overflow-inline", "display-mode",
		"color", "color-index", "monochrome", "color-gamut", "dynamic-range", "video-dynamic-range",
		"resolution", "scan", "grid", "update", "script", "forced-colors", "invert-colors",
		"prefers-color-scheme", "prefers-contrast", "prefers-reduced-motion", "prefers-reduced-transparency",
		"pointer", "hover", "any-pointer", "any-hover", "device-posture",
		"horizontal-viewport-segments", "vertical-viewport-segments", "nav-controls",
		"device-pixel-ratio", "-webkit-device-pixel-ratio", "-webkit-min-device-pixel-ratio",
		"-webkit-max-device-pixel-ratio", "-moz-touch-enabled":
		return true
	}
	return false
}

func splitMediaParts(group string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(group); {
		switch group[i] {
		case '(':
			depth++
			i++
		case ')':
			if depth > 0 {
				depth--
			}
			i++
		default:
			if depth > 0 {
				i++
				continue
			}
			if isMediaSpace(group[i]) {
				if i > start {
					parts = append(parts, group[start:i])
				}
				i++
				start = i
				continue
			}
			kw, n := mediaOperatorAt(group, i)
			if n == 0 {
				i++
				continue
			}
			if i > start {
				parts = append(parts, group[start:i])
			}
			parts = append(parts, kw)
			i += n
			start = i
		}
	}
	if start < len(group) {
		parts = append(parts, group[start:])
	}
	return parts
}

func mediaOperatorAt(s string, i int) (string, int) {
	for _, kw := range []string{"and", "or", "not", "only"} {
		if i+len(kw) > len(s) || !strings.EqualFold(s[i:i+len(kw)], kw) {
			continue
		}
		if i > 0 && isMediaIdentByte(s[i-1]) {
			continue
		}
		if mediaIdentContinues(s, i+len(kw)) || mediaFunctionAt(s, i+len(kw)) {
			continue
		}
		return kw, len(kw)
	}
	return "", 0
}

func mediaIdentContinues(s string, i int) bool {
	return i < len(s) && isMediaIdentByte(s[i])
}

func mediaFunctionAt(s string, i int) bool {
	return i < len(s) && s[i] == '('
}

func isMediaIdentByte(c byte) bool {
	return c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isMediaSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func cssPx(v string) (float32, bool) {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "calc(") && strings.HasSuffix(v, ")") {
		return calcPx(v[len("calc(") : len(v)-1])
	}
	if f, err := strconv.ParseFloat(v, 32); err == nil {
		return 0, f == 0
	}
	switch {
	case strings.HasSuffix(v, "px"):
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 32)
		return float32(f), err == nil
	case strings.HasSuffix(v, "rem"), strings.HasSuffix(v, "em"):
		unit := "rem"
		if strings.HasSuffix(v, "em") && !strings.HasSuffix(v, "rem") {
			unit = "em"
		}
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, unit), 32)
		return float32(f) * 16, err == nil
	}
	return 0, false
}

func mediaFeature(part string) (name, value string, ok bool) {
	if !strings.HasPrefix(part, "(") || !strings.HasSuffix(part, ")") {
		return "", "", false
	}
	inner := part[1 : len(part)-1]
	if colon := strings.Index(inner, ":"); colon >= 0 {
		return strings.TrimSpace(inner[:colon]), strings.TrimSpace(inner[colon+1:]), true
	}
	return strings.TrimSpace(inner), "", true
}

func calcPx(expr string) (float32, bool) {
	return EvalCalc(expr, 16, 0, 0)
}

func splitRange(inner string) (operands, ops []string) {
	start, depth := 0, 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			depth--
		case '<', '>':
			if depth != 0 {
				continue
			}
			operands = append(operands, inner[start:i])
			k := i
			for k < len(inner) && (inner[k] == '<' || inner[k] == '>' || inner[k] == '=') {
				k++
			}
			ops = append(ops, inner[i:k])
			start = k
			i = k - 1
		}
	}
	return append(operands, inner[start:]), ops
}

func (p *parser) mediaRangeHolds(part string) (holds bool, ok bool) {
	if !strings.HasPrefix(part, "(") || !strings.HasSuffix(part, ")") {
		return false, false
	}
	operands, ops := splitRange(part[1 : len(part)-1])
	for i := range operands {
		operands[i] = strings.TrimSpace(operands[i])
	}
	switch len(operands) {
	case 2:
		if operands[0] == "width" {
			px, isLen := cssPx(operands[1])
			return isLen && p.widthSatisfies(ops[0], px), isLen
		}
		if operands[1] == "width" {
			px, isLen := cssPx(operands[0])
			return isLen && p.widthSatisfies(flipOp(ops[0]), px), isLen
		}
	case 3:
		if operands[1] != "width" {
			return false, false
		}
		lo, okLo := cssPx(operands[0])
		hi, okHi := cssPx(operands[2])
		if !okLo || !okHi {
			return false, false
		}
		return p.widthSatisfies(flipOp(ops[0]), lo) && p.widthSatisfies(ops[1], hi), true
	}
	return false, false
}

func (p *parser) widthSatisfies(op string, px float32) bool {
	switch op {
	case "<":
		return p.mediaWidth < px
	case "<=":
		return p.mediaWidth <= px
	case ">":
		return p.mediaWidth > px
	case ">=":
		return p.mediaWidth >= px
	case "=":
		return p.mediaWidth == px
	}
	return false
}

func flipOp(op string) string {
	switch op {
	case "<":
		return ">"
	case "<=":
		return ">="
	case ">":
		return "<"
	case ">=":
		return "<="
	}
	return op
}
