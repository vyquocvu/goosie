package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func canonicalContrastColor(value string) string {
	out := value
	pos := 0
	for pos < len(out) {
		rel := strings.Index(out[pos:], "calc(")
		if rel < 0 {
			break
		}
		idx := pos + rel
		depth := 0
		end := idx + len("calc(") - 1
		for end < len(out) {
			if out[end] == '(' {
				depth++
			} else if out[end] == ')' {
				depth--
				if depth == 0 {
					end++
					break
				}
			}
			end++
		}
		if depth != 0 {
			break
		}
		expr := out[idx:end]
		if swapped, ok := css.CanonicalContextCalc(expr); ok {
			out = out[:idx] + swapped + out[end:]
			pos = idx + len(swapped)
			continue
		}
		parsed := css.ParseValue(expr)
		if parsed.Type != css.ValueFunc {
			pos = end
			continue
		}
		v, ok := css.EvalCalc(parsed.Str, 16, 1440, 900)
		if !ok {
			pos = end
			continue
		}
		replacement := "calc(" + trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + ")"
		out = out[:idx] + replacement + out[end:]
		pos = idx + len(replacement)
	}
	out = strings.ReplaceAll(out, "/ .", "/ 0.")
	return out
}

func isRelativeCurrentColor(value string) bool {
	if !strings.Contains(value, "from currentcolor") || !strings.HasSuffix(strings.TrimSpace(value), ")") {
		return false
	}
	for _, prefix := range []string{"rgb(", "rgba(", "hsl(", "hsla(", "hwb(", "lab(", "oklab(", "lch(", "oklch(", "color("} {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

func legacyRGBMixedUnits(value string) bool {
	open := strings.IndexByte(value, '(')
	if open < 0 || !strings.HasSuffix(value, ")") {
		return false
	}
	inner := value[open+1 : len(value)-1]
	args := strings.Split(inner, ",")
	if len(args) < 3 {
		return false
	}
	percent, number := 0, 0
	for _, arg := range args[:3] {
		arg = strings.TrimSpace(arg)
		lowerArg := strings.ToLower(arg)
		if strings.HasPrefix(lowerArg, "calc(") || strings.HasPrefix(lowerArg, "min(") || strings.HasPrefix(lowerArg, "max(") || strings.HasPrefix(lowerArg, "clamp(") || strings.HasPrefix(lowerArg, "var(") {
			continue
		}
		if strings.HasSuffix(arg, "%") {
			percent++
		} else {
			number++
		}
	}
	return percent > 0 && number > 0
}

func legacyColorNumber(token string, allowPercent, allowAngle bool) bool {
	token = strings.TrimSpace(token)
	if token == "" || token == "none" {
		return false
	}
	lowerToken := strings.ToLower(token)
	if strings.HasPrefix(lowerToken, "calc(") || strings.HasPrefix(lowerToken, "min(") || strings.HasPrefix(lowerToken, "max(") || strings.HasPrefix(lowerToken, "clamp(") {
		return !legacyCalcTypeInvalid(token)
	}
	if strings.HasSuffix(token, "%") {
		if !allowPercent {
			return false
		}
		_, err := strconv.ParseFloat(token[:len(token)-1], 64)
		return err == nil
	}
	for _, unit := range []string{"deg", "grad", "rad", "turn"} {
		if strings.HasSuffix(token, unit) {
			if !allowAngle {
				return false
			}
			_, err := strconv.ParseFloat(token[:len(token)-len(unit)], 64)
			return err == nil
		}
	}
	_, err := strconv.ParseFloat(token, 64)
	return err == nil
}

func operandHasUnit(s string) bool {
	var b strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
			if depth == 1 {
				continue
			}
		case ')':
			if depth > 0 {
				depth--
			}
			if depth == 0 {
				continue
			}
		}
		if depth == 0 {
			b.WriteByte(s[i])
		}
	}
	flat := b.String()
	for _, unit := range []string{"deg", "grad", "rad", "turn", "px", "em", "rem", "vw", "vh", "%"} {
		if strings.Contains(flat, unit) {
			return true
		}
	}
	return false
}

func legacyCalcTypeInvalid(token string) bool {
	inner := token
	if strings.HasPrefix(strings.ToLower(inner), "calc(") && strings.HasSuffix(inner, ")") {
		inner = inner[len("calc(") : len(inner)-1]
	}
	isBinary := func(idx int) bool {
		for j := idx - 1; j >= 0; j-- {
			c := inner[j]
			if c == ' ' || c == '\t' {
				continue
			}
			return c != '(' && c != '*' && c != '/' && c != '+' && c != '-' && c != ','
		}
		return false
	}
	depth := 0
	lastBoundary := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '+', '-':
			if depth == 0 && i > 0 && isBinary(i) {
				lastBoundary = i + 1
			}
		case '*', '/':
			if depth != 0 {
				continue
			}
			left := inner[lastBoundary:i]
			rightEnd := len(inner)
			d2 := 0
			for j := i + 1; j < len(inner); j++ {
				switch inner[j] {
				case '(':
					d2++
				case ')':
					if d2 > 0 {
						d2--
					}
				case '+', '-':
					if d2 == 0 && isBinary(j) {
						rightEnd = j
					}
				case '*', '/':
					if d2 == 0 {
						rightEnd = j
					}
				}
				if rightEnd != len(inner) {
					break
				}
			}
			right := inner[i+1 : rightEnd]
			if inner[i] == '*' {
				if operandHasUnit(left) && operandHasUnit(right) {
					return true
				}
			} else {
				if operandHasUnit(right) {
					return true
				}
			}
			lastBoundary = i + 1
		}
	}
	return false
}

func invalidLegacyColorSyntax(value string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(css.StripComments(value)))
	open := strings.IndexByte(trimmed, '(')
	if open < 0 || !strings.HasSuffix(trimmed, ")") {
		return false
	}
	name := trimmed[:open]
	inner := trimmed[open+1 : len(trimmed)-1]
	if strings.HasPrefix(strings.TrimSpace(strings.ToLower(inner)), "from ") {
		return false
	}
	switch name {
	case "rgb", "rgba":
		return invalidLegacyRGB(inner, name == "rgba")
	case "hsl", "hsla":
		return invalidLegacyHSL(inner, name == "hsla")
	case "lab", "oklab", "lch", "oklch":
		return invalidLabFamily(inner, name)
	}
	return false
}

func splitLegacyColorArgs(inner string) ([]string, bool) {
	depth := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				return nil, false
			}
		}
	}
	parts := splitTopLevelComma(inner)
	for _, part := range parts {
		if len(splitTopLevelSpaceTokens(strings.TrimSpace(part))) != 1 {
			return nil, false
		}
	}
	return parts, true
}

func invalidLegacyRGB(inner string, alphaAllowed bool) bool {
	if !strings.Contains(inner, ",") {
		return false
	}
	parts, ok := splitLegacyColorArgs(inner)
	if !ok {
		return true
	}
	if len(parts) != 3 && len(parts) != 4 {
		return true
	}
	percentSet := false
	percent := false
	for i, part := range parts {
		trimmedPart := strings.TrimSpace(part)
		lowerPart := strings.ToLower(trimmedPart)
		isFunc := strings.HasPrefix(lowerPart, "calc(") || strings.HasPrefix(lowerPart, "min(") || strings.HasPrefix(lowerPart, "max(") || strings.HasPrefix(lowerPart, "clamp(")
		if i < 3 {
			if !legacyColorNumber(part, true, false) {
				return true
			}
			if isFunc {
				continue
			}
			isPercent := strings.HasSuffix(trimmedPart, "%")
			if !percentSet {
				percent = isPercent
				percentSet = true
			} else if isPercent != percent {
				return true
			}
		} else if !legacyColorNumber(part, true, false) {
			return true
		}
	}
	return false
}

func invalidLegacyHSL(inner string, alphaAllowed bool) bool {
	if !strings.Contains(inner, ",") {
		return false
	}
	parts, ok := splitLegacyColorArgs(inner)
	if !ok {
		return true
	}
	if len(parts) != 3 && len(parts) != 4 {
		return true
	}
	if !legacyColorNumber(parts[0], false, true) {
		return true
	}
	for i, part := range parts[1:] {
		if i < 2 {
			lowerPart := strings.ToLower(strings.TrimSpace(part))
			isFunc := strings.HasPrefix(lowerPart, "calc(") || strings.HasPrefix(lowerPart, "min(") || strings.HasPrefix(lowerPart, "max(") || strings.HasPrefix(lowerPart, "clamp(")
			if !legacyColorNumber(part, true, false) || (!isFunc && !strings.HasSuffix(strings.TrimSpace(part), "%")) {
				return true
			}
		} else if !legacyColorNumber(part, true, false) {
			return true
		}
	}
	return false
}

func invalidLabFamily(inner string, name string) bool {
	fields := strings.Fields(inner)
	if len(fields) == 0 {
		return false
	}
	for _, field := range fields {
		if strings.Contains(field, "/") {
			return false
		}
	}
	if len(fields) == 4 {
		return true
	}
	if len(fields) != 3 {
		return false
	}
	limit := 3
	if name == "lch" || name == "oklch" {
		limit = 2
	}
	for i := 1; i < limit; i++ {
		token := strings.ToLower(fields[i])
		for _, unit := range []string{"deg", "grad", "rad", "turn"} {
			if strings.HasSuffix(token, unit) {
				return true
			}
		}
	}
	return false
}

func isRelativeOpaqueAlpha(value string) bool {
	if !strings.Contains(value, "from currentcolor") {
		return false
	}
	trimmed := strings.TrimSpace(value)
	if !strings.HasSuffix(trimmed, "/ 1)") {
		return false
	}
	for _, prefix := range []string{"rgb(", "rgba(", "hsl(", "hsla(", "hwb(", "lab(", "oklab(", "lch(", "oklch(", "color("} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func validAlphaColor(value string) bool {
	trimmed := strings.TrimSpace(value)
	if !strings.HasPrefix(trimmed, "alpha(") || !strings.HasSuffix(trimmed, ")") {
		return false
	}
	inner := trimmed[len("alpha(") : len(trimmed)-1]
	depth := 0
	slash := -1
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				if slash >= 0 {
					return false
				}
				slash = i
			}
		}
	}
	if slash < 0 {
		return false
	}
	origin := strings.TrimSpace(inner[:slash])
	alpha := strings.TrimSpace(inner[slash+1:])
	if origin == "" || alpha == "" {
		return false
	}
	if strings.Contains(alpha, " ") && !strings.HasPrefix(alpha, "calc(") && !strings.HasPrefix(alpha, "min(") && !strings.HasPrefix(alpha, "max(") && !strings.HasPrefix(alpha, "clamp(") {
		return false
	}
	lowerOrigin := strings.ToLower(origin)
	if strings.HasPrefix(lowerOrigin, "from ") {
		lowerOrigin = strings.TrimSpace(lowerOrigin[len("from "):])
	} else {
		return false
	}
	if lowerOrigin == "" || lowerOrigin == "none" {
		return false
	}
	originOK := false
	if lowerOrigin == "currentcolor" {
		originOK = true
	} else if strings.HasPrefix(lowerOrigin, "alpha(") {
		originOK = validAlphaColor(lowerOrigin)
	} else if _, ok := css.ParseColor(lowerOrigin); ok {
		originOK = true
	} else {
		for _, prefix := range []string{"color-mix(", "light-dark(", "contrast-color(", "rgb(", "rgba(", "hsl(", "hsla(", "hwb(", "lab(", "oklab(", "lch(", "oklch(", "color(", "color-layers(", "palette-mix("} {
			if strings.HasPrefix(lowerOrigin, prefix) {
				originOK = true
				break
			}
		}
	}
	if !originOK {
		return false
	}
	if alpha == "none" || alpha == "alpha" {
		return true
	}
	parsed := css.ParseValue(alpha)
	switch parsed.Type {
	case css.ValueNumber:
		return true
	case css.ValuePercentage:
		return true
	case css.ValueFunc:
		if strings.HasPrefix(alpha, "calc(") || strings.HasPrefix(alpha, "min(") || strings.HasPrefix(alpha, "max(") || strings.HasPrefix(alpha, "clamp(") {
			return validAlphaCalc(alpha)
		}
		return false
	}
	return false
}

func isSystemColor(value string) bool {
	switch value {
	case "activetext", "buttonborder", "buttonface", "buttontext", "canvas", "canvastext",
		"field", "fieldtext", "graytext", "highlight", "highlighttext", "linktext",
		"mark", "marktext", "visitedtext", "selecteditem", "selecteditemtext",
		"accentcolor", "accentcolortext", "activeborder", "activecaption", "appworkspace",
		"background", "buttonhighlight", "buttonshadow", "captiontext", "inactiveborder",
		"inactivecaption", "inactivecaptiontext", "infobackground", "infotext", "menu",
		"menutext", "scrollbar", "threeddarkshadow", "threedface", "threedhighlight",
		"threedlightshadow", "threedshadow", "window", "windowframe", "windowtext":
		return true
	}
	return false
}

func canonicalHWBSignCalc(value string) string {
	inner := strings.TrimSpace(value[len("hwb(") : len(value)-1])
	fields := splitTopLevelSpaceTokens(inner)
	alphaIdx := -1
	for i, field := range fields {
		if field == "/" {
			alphaIdx = i
		}
	}
	limit := len(fields)
	if alphaIdx >= 0 {
		limit = alphaIdx
	}
	for i := 0; i < limit; i++ {
		field := fields[i]
		lowerField := strings.ToLower(field)
		if strings.HasPrefix(lowerField, "calc(") && strings.HasSuffix(field, ")") {
			fields[i] = "calc(" + swapSignMultiplication(field[len("calc("):len(field)-1]) + ")"
			continue
		}
		if i == 1 || i == 2 {
			fields[i] = strings.TrimSuffix(field, "%")
		} else if i == 0 {
			fields[i] = strings.TrimSuffix(field, "deg")
		}
	}
	if alphaIdx >= 0 && alphaIdx+1 < len(fields) {
		alpha := fields[alphaIdx+1]
		lowerAlpha := strings.ToLower(alpha)
		if strings.HasPrefix(lowerAlpha, "calc(") && strings.HasSuffix(alpha, ")") {
			fields[alphaIdx+1] = "calc(" + swapSignMultiplication(alpha[len("calc("):len(alpha)-1]) + ")"
		} else if strings.HasSuffix(alpha, "%") {
			if n, err := strconv.ParseFloat(strings.TrimSuffix(alpha, "%"), 64); err == nil {
				fields[alphaIdx+1] = strconv.FormatFloat(n/100, 'f', -1, 64)
			}
		}
	}
	return "hwb(" + strings.Join(fields, " ") + ")"
}

func canonicalHWBWithNone(value string) string {
	inner := strings.TrimSpace(value[len("hwb(") : len(value)-1])
	singleQuote := strings.ToLower(inner)
	alphaIdx := -1
	fields := splitTopLevelSpaceTokens(inner)
	for i, field := range fields {
		if field == "/" {
			alphaIdx = i
		}
	}
	_ = singleQuote
	limit := len(fields)
	if alphaIdx >= 0 {
		limit = alphaIdx
	}
	for i := 1; i < limit && i < 3; i++ {
		token := fields[i]
		if token == "none" || strings.HasSuffix(token, "%") {
			continue
		}
		if parsed := css.ParseValue(token); parsed.Type == css.ValueNumber {
			fields[i] = token + "%"
		}
	}
	return "hwb(" + strings.Join(fields, " ") + ")"
}

func hasContextDependentCalc(value string) bool {
	lower := strings.ToLower(value)
	if !strings.Contains(lower, "calc(") && !strings.Contains(lower, "sign(") && !strings.Contains(lower, "min(") && !strings.Contains(lower, "max(") && !strings.Contains(lower, "clamp(") {
		return false
	}
	for _, unit := range []string{"em", "rem", "vw", "vh", "vmin", "vmax", "svw", "svh", "svmin", "svmax", "dvw", "dvh", "dvmin", "dvmax", "lvw", "lvh", "lvmin", "lvmax", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax", "ch", "ex"} {
		if strings.Contains(lower, unit) {
			return true
		}
	}
	return false
}

func canonicalOpaqueColor(value string) string {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "var(") {
		return value
	}
	if strings.HasPrefix(lower, "color-mix(") && !strings.Contains(lower, "var(") {
		if s, ok := css.SpecifiedColorMixStringPrecise(trimmed); ok {
			return s
		}
		return value
	}
	if strings.Contains(lower, "from ") {
		if s, ok := css.SpecifiedRelativeColorStringPrecise(trimmed); ok {
			return s
		}
		return value
	}
	if strings.HasPrefix(lower, "hwb(") {
		if strings.Contains(lower, "sign(") {
			return canonicalHWBSignCalc(trimmed)
		}
		if strings.Contains(lower, "none") {
			return canonicalHWBWithNone(trimmed)
		}
		if color, ok := css.ParseColor(trimmed); ok {
			return cssColor(color)
		}
		return value
	}
	if !strings.HasPrefix(lower, "alpha(") {
		if canon, canonOK := css.CanonicalSpecifiedColor(trimmed); canonOK {
			return canon
		}
	}
	if hasContextDependentCalc(trimmed) {
		return value
	}
	if !strings.HasPrefix(lower, "alpha(") {
		if canon, canonOK := css.CanonicalComputedColor(trimmed); canonOK {
			return canon
		}
	}
	if !strings.HasPrefix(lower, "rgb(") && !strings.HasPrefix(lower, "rgba(") && !strings.HasPrefix(lower, "hsl(") && !strings.HasPrefix(lower, "hsla(") && !strings.HasPrefix(trimmed, "#") {
		return value
	}
	if color, ok := css.ParseColor(trimmed); ok {
		return cssColor(color)
	}
	return value
}
