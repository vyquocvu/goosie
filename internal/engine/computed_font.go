package engine

import (
	"sort"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/style"
)

func validFontSizeAdjust(value string) bool {
	fields := splitTopLevelSpaceTokens(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 || len(fields) > 2 {
		return false
	}
	if len(fields) == 1 {
		switch fields[0] {
		case "none", "from-font":
			return true
		}
		if strings.HasPrefix(fields[0], "calc(") {
			return true
		}
		n, err := strconv.ParseFloat(fields[0], 64)
		return err == nil && n >= 0
	}
	switch fields[0] {
	case "ex-height", "cap-height", "ch-width", "ic-width", "ic-height":
	default:
		return false
	}
	second := fields[1]
	switch second {
	case "none":
		return false
	case "from-font":
		return true
	}
	if strings.HasPrefix(second, "calc(") {
		return true
	}
	n, err := strconv.ParseFloat(second, 64)
	return err == nil && n >= 0
}

func computedFontPalette(value string) string {
	if value == "" {
		return "normal"
	}
	if canonical, ok := css.FontPaletteValue(value, true); ok {
		return canonical
	}
	return value
}

func canonicalFontWeight(value string) string {
	raw := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(raw, "calc(") {
		return value
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(raw, "calc("), ")")
	if strings.Contains(inner, "sign(") {
		return "calc(" + swapSignMultiplication(inner) + ")"
	}
	if v, ok := css.EvalCalc(inner, 16, 1440, 900); ok {
		return "calc(" + trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + ")"
	}
	return value
}

func computedFontSizeAdjustValue(value string, fontSize float32, metrics style.FontSizeAdjustMetrics) string {
	fields := splitTopLevelSpaceTokens(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 || len(fields) > 2 {
		return fontInitial(value, "none")
	}
	basis := "ex-height"
	item := fields[0]
	if len(fields) == 2 {
		basis = fields[0]
		item = fields[1]
	}
	format := func(n float32) string {
		if n < 0 {
			n = 0
		}
		text := formatCSSNumber(float64(n))
		if basis == "ex-height" {
			return text
		}
		return basis + " " + text
	}
	switch item {
	case "none":
		return "none"
	case "from-font":
		switch basis {
		case "cap-height":
			if metrics.CapHeight > 0 {
				return format(metrics.CapHeight)
			}
			return format(0.7)
		case "ch-width":
			if metrics.ChWidth > 0 {
				return format(metrics.ChWidth)
			}
			return format(0.5)
		case "ic-width":
			if metrics.IcWidth > 0 {
				return format(metrics.IcWidth)
			}
			return format(1)
		case "ic-height":
			if metrics.IcHeight > 0 {
				return format(metrics.IcHeight)
			}
			return format(1)
		default:
			if metrics.ExHeight > 0 {
				return format(metrics.ExHeight)
			}
			return format(0.5)
		}
	}
	if strings.HasPrefix(item, "calc(") {
		em := fontSize
		if em <= 0 {
			em = 16
		}
		if v, ok := css.EvalCalc(item, em, 1440, 900); ok {
			return format(v)
		}
		return canonicalFontSizeAdjust(value)
	}
	if n, err := strconv.ParseFloat(item, 32); err == nil {
		return format(float32(n))
	}
	return canonicalFontSizeAdjust(value)
}

func canonicalFontSizeAdjust(value string) string {
	fields := splitTopLevelSpaceTokens(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 {
		return value
	}
	basis := "ex-height"
	item := fields[0]
	if len(fields) == 2 {
		basis = fields[0]
		item = fields[1]
	}
	if item == "none" || item == "from-font" {
		if basis == "ex-height" {
			return item
		}
		return basis + " " + item
	}
	if strings.HasPrefix(item, "calc(") {
		inner := strings.TrimSuffix(strings.TrimPrefix(item, "calc("), ")")
		if strings.Contains(inner, "sign(") {
			item = "calc(" + swapSignMultiplication(inner) + ")"
		} else if v, ok := css.EvalCalc(inner, 16, 1440, 900); ok {
			item = "calc(" + trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + ")"
		}
	}
	if basis == "ex-height" {
		return item
	}
	return basis + " " + item
}

func canonicalSpecifiedFontStyle(value string) string {
	raw := strings.ToLower(strings.Join(strings.Fields(value), " "))
	if strings.HasPrefix(raw, "oblique") {
		angle := strings.TrimSpace(strings.TrimPrefix(raw, "oblique"))
		if angle == "" {
			return "oblique"
		}
		if angle == "0deg" {
			return "normal"
		}
		if strings.HasPrefix(angle, "calc(") {
			inner := angle[len("calc("):]
			inner = strings.TrimSuffix(inner, ")")
			if strings.Contains(inner, "sign(") {
				return "oblique calc(" + swapSignMultiplication(inner) + ")"
			}
			if v, ok := css.EvalCalc(angle, 16, 1440, 900); ok {
				if strings.Contains(angle, "deg") {
					v *= 57.29577951308232
				}
				return "oblique calc(" + trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + "deg)"
			}
		}
		return raw
	}
	return raw
}

func swapSignMultiplication(expr string) string {
	idx := strings.Index(expr, "sign(")
	if idx < 0 {
		return expr
	}
	depth := 0
	end := idx + len("sign(") - 1
	for end < len(expr) {
		if expr[end] == '(' {
			depth++
		} else if expr[end] == ')' {
			depth--
			if depth == 0 {
				end++
				break
			}
		}
		end++
	}
	rest := expr[end:]
	trimmed := strings.TrimLeft(rest, " ")
	if !strings.HasPrefix(trimmed, "*") {
		return expr
	}
	after := strings.TrimSpace(strings.TrimPrefix(trimmed, "*"))
	factorEnd := 0
	for factorEnd < len(after) && (after[factorEnd] == '.' || after[factorEnd] == '-' || after[factorEnd] == '+' || after[factorEnd] == '%' || after[factorEnd] >= '0' && after[factorEnd] <= '9') {
		factorEnd++
	}
	for factorEnd < len(after) && after[factorEnd] >= 'a' && after[factorEnd] <= 'z' {
		factorEnd++
	}
	if factorEnd == 0 {
		return expr
	}
	factor := strings.TrimSpace(after[:factorEnd])
	tail := strings.TrimSpace(after[factorEnd:])
	left := strings.TrimSpace(expr[:idx])
	right := strings.TrimSpace(tail)
	replacement := factor + " * " + expr[idx:end]
	if left != "" {
		if strings.HasSuffix(left, "(") {
			replacement = left + replacement
		} else {
			replacement = left + " " + replacement
		}
	}
	if right != "" {
		if strings.HasPrefix(right, ")") {
			replacement += right
		} else {
			replacement += " " + right
		}
	}
	return replacement
}

func escapeFontTag(tag string) string {
	decoded := css.DecodeEscapes(tag)
	var b strings.Builder
	for _, r := range decoded {
		if r == '"' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isMathFunctionValue(value string) bool {
	s := strings.ToLower(strings.TrimSpace(value))
	open := strings.IndexByte(s, '(')
	if open < 1 || !strings.HasSuffix(s, ")") {
		return false
	}
	name := s[:open]
	for _, known := range []string{"sign", "abs", "round", "mod", "rem", "sin", "cos", "tan", "asin", "acos", "atan", "atan2", "pow", "sqrt", "hypot", "log", "exp", "sibling-index", "sibling-count"} {
		if name == known {
			return true
		}
	}
	return false
}

func hasRelativeUnit(value string) bool {
	lower := strings.ToLower(value)
	for _, unit := range []string{"em", "rem", "vw", "vh", "vmin", "vmax", "cqw", "cqh", "cqi", "cqb", "%"} {
		if strings.Contains(lower, unit) {
			return true
		}
	}
	return false
}

func canonicalFontSettingsSpecified(value string, variation bool) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "normal" {
		return "normal"
	}
	parts := splitTopLevelComma(value)
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var tag, rest string
		if part[0] == '"' || part[0] == '\'' {
			quote := part[0]
			end := strings.IndexByte(part[1:], quote)
			if end < 0 {
				continue
			}
			tag = part[1 : 1+end]
			rest = strings.TrimSpace(part[end+2:])
		} else {
			continue
		}
		canonicalTag := "\"" + escapeFontTag(tag) + "\""
		if variation {
			if n, err := strconv.ParseFloat(rest, 64); err == nil {
				canonicalTag += " " + strconv.FormatFloat(n, 'f', -1, 64)
			} else if isMathFunctionValue(rest) && !hasRelativeUnit(rest) && !strings.Contains(strings.ToLower(rest), "sibling-") {
				parsed := css.ParseValue(rest)
				if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, 0, 16, 1440, 900); ok {
					canonicalTag += " calc(" + strconv.FormatFloat(float64(v), 'f', -1, 32) + ")"
				} else {
					canonicalTag += " " + rest
				}
			} else {
				canonicalTag += " " + rest
			}
			out = append(out, canonicalTag)
			continue
		}
		lowerRest := strings.ToLower(rest)
		switch lowerRest {
		case "", "on", "1":
		case "off":
			canonicalTag += " 0"
		default:
			if strings.HasPrefix(lowerRest, "calc(") || strings.HasPrefix(lowerRest, "min(") || strings.HasPrefix(lowerRest, "max(") || strings.HasPrefix(lowerRest, "clamp(") {
				canonicalTag += " " + rest
				break
			}
			if n, err := strconv.ParseFloat(rest, 64); err == nil && n != 1 {
				canonicalTag += " " + strconv.FormatFloat(n, 'f', -1, 64)
			}
		}
		out = append(out, canonicalTag)
	}
	return strings.Join(out, ", ")
}

func validFontLanguageOverride(value string) bool {
	value = strings.TrimSpace(value)
	if value == "normal" {
		return true
	}
	if len(value) < 3 || value[0] != '"' || value[len(value)-1] != '"' {
		return false
	}
	content := value[1 : len(value)-1]
	if len(content) < 1 || len(content) > 4 || strings.TrimSpace(content) == "" {
		return false
	}
	for i := 0; i < len(content); i++ {
		if content[i] < 0x20 || content[i] > 0x7e {
			return false
		}
	}
	return true
}

func validFontSynthesis(value string) bool {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return false
	}
	allowed := map[string]int{"weight": 0, "style": 1, "oblique-only": 1, "small-caps": 2, "position": 3}
	seen := map[string]bool{}
	for _, field := range fields {
		if field == "none" {
			return len(fields) == 1
		}
		if _, ok := allowed[field]; !ok {
			return false
		}
		if seen[field] {
			return false
		}
		seen[field] = true
	}
	if seen["style"] && seen["oblique-only"] {
		return false
	}
	return true
}

func canonicalFontSynthesis(value string) string {
	fields := strings.Fields(strings.ToLower(value))
	if len(fields) <= 1 {
		return strings.Join(fields, " ")
	}
	order := map[string]int{"weight": 0, "style": 1, "oblique-only": 1, "small-caps": 2, "position": 3}
	sort.SliceStable(fields, func(i, j int) bool { return order[fields[i]] < order[fields[j]] })
	return strings.Join(fields, " ")
}

func canonicalFontVariantEastAsian(value string) string {
	fields := strings.Fields(strings.ToLower(value))
	if len(fields) <= 1 {
		return strings.Join(fields, " ")
	}
	order := func(field string) int {
		switch field {
		case "jis78", "jis83", "jis90", "jis04", "simplified", "traditional":
			return 0
		case "full-width", "proportional-width":
			return 1
		case "ruby":
			return 2
		}
		return 3
	}
	sort.SliceStable(fields, func(i, j int) bool { return order(fields[i]) < order(fields[j]) })
	return strings.Join(fields, " ")
}

func canonicalFontVariantSpecified(value string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) <= 1 {
		return strings.Join(fields, " ")
	}
	category := func(field string) int {
		name := field
		if idx := strings.IndexByte(name, '('); idx >= 0 {
			name = name[:idx]
		}
		switch name {
		case "common-ligatures", "no-common-ligatures", "discretionary-ligatures", "no-discretionary-ligatures",
			"historical-ligatures", "no-historical-ligatures", "contextual", "no-contextual":
			return 0
		case "small-caps", "all-small-caps", "petite-caps", "all-petite-caps", "unicase", "titling-caps":
			return 1
		case "stylistic", "historical-forms", "styleset", "character-variant", "swash", "ornaments", "annotation":
			return 2
		case "lining-nums", "oldstyle-nums", "proportional-nums", "tabular-nums", "diagonal-fractions", "stacked-fractions", "ordinal", "slashed-zero":
			return 3
		case "jis78", "jis83", "jis90", "jis04", "simplified", "traditional", "full-width", "proportional-width", "ruby":
			return 4
		case "sub", "super":
			return 5
		case "text", "emoji", "unicode":
			return 6
		}
		return 7
	}
	subOrder := func(field string) int {
		name := field
		if idx := strings.IndexByte(name, '('); idx >= 0 {
			name = name[:idx]
		}
		maps := []map[string]int{
			{"common-ligatures": 0, "no-common-ligatures": 0, "discretionary-ligatures": 1, "no-discretionary-ligatures": 1, "historical-ligatures": 2, "no-historical-ligatures": 2, "contextual": 3, "no-contextual": 3},
			{"stylistic": 0, "historical-forms": 1, "styleset": 2, "character-variant": 3, "swash": 4, "ornaments": 5, "annotation": 6},
			{"lining-nums": 0, "oldstyle-nums": 0, "proportional-nums": 1, "tabular-nums": 1, "diagonal-fractions": 2, "stacked-fractions": 2, "ordinal": 3, "slashed-zero": 4},
			{"jis78": 0, "jis83": 0, "jis90": 0, "jis04": 0, "simplified": 0, "traditional": 0, "full-width": 1, "proportional-width": 1, "ruby": 2},
		}
		categoryIndex := map[int]int{0: 0, 2: 1, 3: 2, 4: 3}
		if idx, ok := categoryIndex[category(field)]; ok {
			return maps[idx][name]
		}
		return 0
	}
	sort.SliceStable(fields, func(i, j int) bool {
		ci, cj := category(fields[i]), category(fields[j])
		if ci != cj {
			return ci < cj
		}
		return subOrder(fields[i]) < subOrder(fields[j])
	})
	return strings.Join(fields, " ")
}

func validFontVariantShorthand(value string) bool {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return false
	}
	if len(fields) == 1 && (fields[0] == "normal" || fields[0] == "none") {
		return true
	}
	groupOf := func(field string) int {
		if idx := strings.IndexByte(field, '('); idx >= 0 {
			field = field[:idx]
		}
		switch field {
		case "common-ligatures", "no-common-ligatures":
			return 1
		case "discretionary-ligatures", "no-discretionary-ligatures":
			return 2
		case "historical-ligatures", "no-historical-ligatures":
			return 3
		case "contextual", "no-contextual":
			return 4
		case "small-caps", "all-small-caps", "petite-caps", "all-petite-caps", "unicase", "titling-caps":
			return 5
		case "lining-nums", "oldstyle-nums":
			return 6
		case "proportional-nums", "tabular-nums":
			return 7
		case "diagonal-fractions", "stacked-fractions":
			return 8
		case "ordinal":
			return 9
		case "slashed-zero":
			return 10
		case "jis78", "jis83", "jis90", "jis04", "simplified", "traditional":
			return 11
		case "full-width", "proportional-width":
			return 12
		case "ruby":
			return 13
		case "sub", "super":
			return 14
		case "text", "emoji", "unicode":
			return 15
		case "stylistic":
			return 20
		case "historical-forms":
			return 21
		case "styleset":
			return 22
		case "character-variant":
			return 23
		case "swash":
			return 24
		case "ornaments":
			return 25
		case "annotation":
			return 26
		}
		return 0
	}
	seen := map[int]bool{}
	for _, field := range fields {
		if field == "normal" || field == "none" {
			return false
		}
		group := groupOf(field)
		if group == 0 || seen[group] {
			return false
		}
		seen[group] = true
	}
	return true
}

func validFontVariantAlternates(value string) bool {
	if value == "normal" {
		return true
	}
	fields := splitTopLevelSpaceTokens(value)
	if len(fields) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, field := range fields {
		if field == "historical-forms" {
			if seen[field] {
				return false
			}
			seen[field] = true
			continue
		}
		open := strings.IndexByte(field, '(')
		if open <= 0 || !strings.HasSuffix(field, ")") {
			return false
		}
		name := field[:open]
		args := field[open+1 : len(field)-1]
		multi := name == "styleset" || name == "character-variant"
		switch name {
		case "stylistic", "ornaments", "annotation", "swash", "styleset", "character-variant":
		default:
			return false
		}
		if seen[name] {
			return false
		}
		seen[name] = true
		if strings.TrimSpace(args) == "" {
			return false
		}
		parts := strings.Split(args, ",")
		if !multi && len(parts) != 1 {
			return false
		}
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" || strings.ContainsAny(part, " \t()") {
				return false
			}
		}
	}
	return true
}

func validFontVariantNumeric(value string) bool {
	fields := strings.Fields(value)
	if len(fields) == 1 && fields[0] == "normal" {
		return true
	}
	groups := map[int]int{}
	groupOf := func(field string) int {
		switch field {
		case "lining-nums", "oldstyle-nums":
			return 1
		case "proportional-nums", "tabular-nums":
			return 2
		case "diagonal-fractions", "stacked-fractions":
			return 3
		case "ordinal":
			return 4
		case "slashed-zero":
			return 5
		}
		return 0
	}
	for _, field := range fields {
		group := groupOf(field)
		if group == 0 {
			return false
		}
		if groups[group] > 0 {
			return false
		}
		groups[group] = 1
	}
	return len(fields) > 0
}

func validFontVariantEastAsian(value string) bool {
	fields := strings.Fields(value)
	if len(fields) == 1 && fields[0] == "normal" {
		return true
	}
	variant, width, ruby := 0, 0, 0
	for _, field := range fields {
		switch field {
		case "jis78", "jis83", "jis90", "jis04", "simplified", "traditional":
			variant++
			if variant > 1 {
				return false
			}
		case "full-width", "proportional-width":
			width++
			if width > 1 {
				return false
			}
		case "ruby":
			ruby++
			if ruby > 1 {
				return false
			}
		default:
			return false
		}
	}
	return len(fields) > 0
}
