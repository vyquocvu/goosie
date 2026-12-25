package css

import (
	"math"
	"strconv"
	"strings"
)

func formatColorNumber(v float64) string {
	if math.IsNaN(v) {
		return "0"
	}
	if math.IsInf(v, 1) {
		return "calc(infinity)"
	}
	if math.IsInf(v, -1) {
		return "calc(-infinity)"
	}
	if r := math.Round(v); math.Abs(v-r) < 5e-6 && (r != 0 || v == 0) {
		v = r
	} else {
		v = math.Round(v*1e8) / 1e8
	}
	s := strconv.FormatFloat(float64(float32(v)), 'f', -1, 32)
	if s == "-0" {
		return "0"
	}
	if parsed, err := strconv.ParseFloat(s, 64); err == nil {
		if v6 := math.Round(parsed*1e6) / 1e6; math.Abs(parsed-v6) <= 5e-8*(1+math.Abs(parsed)) {
			s6 := strconv.FormatFloat(float64(float32(v6)), 'f', -1, 32)
			if s6 != "-0" {
				return s6
			}
			return "0"
		}
	}
	return s
}

func clampLightness(v, max, neg float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	if v < neg {
		return 0
	}
	if v > max {
		return max
	}
	return v
}

func formatPreciseColorNumber(v float64) string {
	if math.IsNaN(v) {
		return "0"
	}
	if math.IsInf(v, 1) {
		return "calc(infinity)"
	}
	if math.IsInf(v, -1) {
		return "calc(-infinity)"
	}
	if parsed, err := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 15, 64), 64); err == nil {
		v = parsed
	}
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if s == "-0" {
		return "0"
	}
	return s
}

func evalNumericToken(token string) (float64, bool) {
	token = strings.TrimSpace(token)
	if token == "none" {
		return 0, false
	}
	if v, ok := evalColorFuncToken(token); ok {
		if math.IsNaN(v) {
			return 0, true
		}
		return v, true
	}
	if isColorFuncToken(token) {
		return 0, true
	}
	lower := strings.ToLower(token)
	for _, unit := range []string{"grad", "turn", "deg", "rad"} {
		if strings.HasSuffix(lower, unit) {
			return parseFloat(token[:len(token)-len(unit)]), true
		}
	}
	if strings.HasSuffix(token, "%") {
		return parseFloat(strings.TrimSpace(token[:len(token)-1])), true
	}
	return parseFloat(token), true
}

func tokenIsPercent(token string) bool {
	return strings.Contains(token, "%")
}

func colorHueDegrees(token string) (float64, bool) {
	v, ok := evalNumericToken(token)
	if !ok {
		return 0, false
	}
	lower := strings.ToLower(strings.TrimSpace(token))
	if isColorFuncToken(token) {
		if strings.Contains(lower, "deg") && !strings.Contains(lower, "rad") {
			v = v * 180 / math.Pi
		}
	} else {
		for _, unit := range []string{"grad", "turn", "deg", "rad"} {
			if strings.HasSuffix(lower, unit) {
				switch unit {
				case "grad":
					v = v * 360 / 400
				case "turn":
					v = v * 360
				case "rad":
					v = v * 180 / math.Pi
				}
			}
		}
	}
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, true
	}
	v = math.Mod(v, 360)
	if v < 0 {
		v += 360
	}
	return v, true
}

func splitColorAlpha(body string) (string, string, bool) {
	depth := 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				return strings.TrimSpace(body[:i]), strings.TrimSpace(body[i+1:]), true
			}
		}
	}
	return strings.TrimSpace(body), "", false
}

func formatAlphaSuffix(alpha string, hasAlpha bool) (string, bool) {
	if !hasAlpha {
		return "", true
	}
	token := strings.TrimSpace(alpha)
	if token == "none" {
		return " / none", true
	}
	v, ok := evalNumericToken(token)
	if !ok {
		return "", false
	}
	if tokenIsPercent(token) {
		v = v / 100
	}
	if math.IsNaN(v) {
		v = 0
	}
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	if v == 1 {
		return "", true
	}
	return " / " + formatColorNumber(v), true
}

func hasDepth0Comma(s string) bool {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

func replaceAlphaKeyword(token string, originAlpha float64) string {
	lower := strings.ToLower(token)
	var b strings.Builder
	isWord := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_'
	}
	for i := 0; i < len(token); {
		if i+5 <= len(token) && lower[i:i+5] == "alpha" &&
			(i == 0 || !isWord(lower[i-1])) &&
			(i+5 == len(token) || !isWord(lower[i+5])) {
			b.WriteString(formatColorNumber(originAlpha))
			i += 5
			continue
		}
		b.WriteByte(token[i])
		i++
	}
	return b.String()
}

func validAlphaFractionToken(token string) bool {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" || len(splitColorFields(trimmed)) != 1 {
		return false
	}
	lower := strings.ToLower(trimmed)
	if lower == "none" || lower == "alpha" {
		return true
	}
	if isColorFuncToken(trimmed) {
		if _, ok := evalColorFuncToken(replaceAlphaKeyword(trimmed, 0)); ok {
			return true
		}
		return strings.Contains(trimmed, "/") || strings.Contains(lower, "nan")
	}
	num := strings.TrimSuffix(trimmed, "%")
	_, err := strconv.ParseFloat(num, 64)
	return err == nil
}

func evalAlphaFraction(token string, originAlpha float64) (float64, bool) {
	token = strings.TrimSpace(token)
	if !validAlphaFractionToken(token) {
		return 0, false
	}
	if strings.EqualFold(token, "none") {
		return 0, true
	}
	if strings.EqualFold(token, "alpha") {
		return originAlpha, true
	}
	substituted := replaceAlphaKeyword(token, originAlpha)
	v, ok := evalNumericToken(substituted)
	if !ok {
		return 0, false
	}
	if tokenIsPercent(substituted) && !strings.Contains(strings.ToLower(token), "alpha") {
		v = v / 100
	}
	return v, true
}

func clampAlphaFraction(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	if v < 0 || math.IsInf(v, -1) {
		return 0
	}
	if v > 1 || math.IsInf(v, 1) {
		return 1
	}
	return v
}

func originAlphaFraction(originStr string, originAlphaByte uint8) float64 {
	lower := strings.ToLower(strings.TrimSpace(originStr))
	if !strings.HasPrefix(lower, "alpha(") {
		return float64(originAlphaByte) / 255
	}
	body := strings.TrimSpace(originStr[len("alpha(") : len(originStr)-1])
	main, alphaToken, hasAlpha := splitColorAlpha(body)
	if !hasAlpha {
		return float64(originAlphaByte) / 255
	}
	innerOrigin := strings.TrimSpace(main)
	if len(innerOrigin) < 5 || !strings.EqualFold(innerOrigin[:5], "from ") {
		return float64(originAlphaByte) / 255
	}
	innerOrigin = strings.TrimSpace(innerOrigin[5:])
	innerColor, ok := ParseColor(innerOrigin)
	if !ok {
		return float64(originAlphaByte) / 255
	}
	innerFrac := originAlphaFraction(innerOrigin, innerColor.A)
	if strings.EqualFold(strings.TrimSpace(alphaToken), "none") {
		return 0
	}
	frac, ok := evalAlphaFraction(alphaToken, innerFrac)
	if !ok {
		return float64(originAlphaByte) / 255
	}
	return clampAlphaFraction(frac)
}

func parseAlphaColorFunc(body, colorScheme string) (Color, bool) {
	main, alphaToken, hasAlpha := splitColorAlpha(body)
	if !hasAlpha {
		return Color{}, false
	}
	originStr := strings.TrimSpace(main)
	if len(originStr) < 5 || !strings.EqualFold(originStr[:5], "from ") {
		return Color{}, false
	}
	originStr = strings.TrimSpace(originStr[5:])
	origin, ok := ParseColorWithScheme(originStr, colorScheme)
	if !ok {
		return Color{}, false
	}
	if strings.EqualFold(strings.TrimSpace(alphaToken), "none") {
		origin.A = 0
		return origin, true
	}
	frac, ok := evalAlphaFraction(alphaToken, float64(origin.A)/255)
	if !ok {
		return Color{}, false
	}
	origin.A = clampByte(clampAlphaFraction(frac)*255 + 1e-4)
	return origin, true
}

func swapSignProductCalc(token string) string {
	lower := strings.ToLower(token)
	for _, fname := range []string{"sign(", "sibling-index(", "sibling-count("} {
		idx := strings.Index(lower, fname)
		if idx < 0 {
			continue
		}
		depth := 0
		end := idx + len(fname) - 1
		for end < len(token) {
			if token[end] == '(' {
				depth++
			} else if token[end] == ')' {
				depth--
				if depth == 0 {
					end++
					break
				}
			}
			end++
		}
		if depth != 0 || end > len(token) {
			continue
		}
		rest := token[end:]
		trimmed := strings.TrimLeft(rest, " ")
		if !strings.HasPrefix(trimmed, "*") {
			continue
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
			continue
		}
		factor := strings.TrimSpace(after[:factorEnd])
		tail := strings.TrimSpace(after[factorEnd:])
		left := strings.TrimSpace(token[:idx])
		right := strings.TrimSpace(tail)
		replacement := factor + " * " + token[idx:end]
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
	return token
}

func hasContextCalcUnit(token string) bool {
	lower := strings.ToLower(token)
	if strings.Contains(lower, "sibling-") {
		return true
	}
	for _, unit := range []string{"em", "rem", "vw", "vh", "vmin", "vmax", "svw", "svh", "dvw", "dvh", "lvw", "lvh", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax", "ch", "ex"} {
		if strings.Contains(lower, unit) {
			return true
		}
	}
	return false
}

func CanonicalContextCalc(token string) (string, bool) {
	if !hasContextCalcUnit(token) {
		return "", false
	}
	return swapSignProductCalc(token), true
}

func canonicalSpecifiedCalcToken(token string) string {
	if hasContextCalcUnit(token) {
		return swapSignProductCalc(token)
	}
	v, ok := evalColorFuncToken(token)
	if !ok {
		if strings.Contains(token, "/") {
			return "calc(NaN)"
		}
		return token
	}
	if math.IsNaN(v) {
		return "calc(NaN)"
	}
	if math.IsInf(v, 1) {
		return "calc(infinity)"
	}
	if math.IsInf(v, -1) {
		return "calc(-infinity)"
	}
	suffix := ""
	if strings.Contains(token, "%") {
		suffix = "%"
	}
	lowerToken := strings.ToLower(token)
	if strings.Contains(lowerToken, "deg") && !strings.Contains(lowerToken, "rad") {
		v = v * 180 / math.Pi
		suffix = "deg"
	} else if strings.Contains(lowerToken, "turn") || strings.Contains(lowerToken, "grad") {
		v = v * 180 / math.Pi
		suffix = "deg"
	} else if strings.Contains(lowerToken, "rad") {
		suffix = "rad"
	}
	return "calc(" + formatColorNumber(v) + suffix + ")"
}

func CanonicalSpecifiedColor(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	open := strings.IndexByte(trimmed, '(')
	if open < 1 || !strings.HasSuffix(trimmed, ")") {
		return "", false
	}
	name := strings.ToLower(trimmed[:open])
	body := trimmed[open+1 : len(trimmed)-1]
	if name == "alpha" || name == "hwb" {
		return "", false
	}
	if strings.Contains(strings.ToLower(body), "from ") {
		return "", false
	}
	main, alpha, hasAlpha := splitColorAlpha(body)
	legacyCommas := hasDepth0Comma(main)
	isLegacyRGBHSL := name == "rgb" || name == "rgba" || name == "hsl" || name == "hsla"
	if legacyCommas && !isLegacyRGBHSL {
		return "", false
	}
	fields := splitColorFields(main)
	if legacyCommas && !hasAlpha && len(fields) == 4 {
		alpha = fields[3]
		hasAlpha = true
		fields = fields[:3]
	}
	isNone := func(token string) bool {
		return strings.EqualFold(strings.TrimSpace(token), "none")
	}
	anyFunc := hasAlpha && isColorFuncToken(alpha)
	for _, f := range fields {
		if isColorFuncToken(f) {
			anyFunc = true
		}
	}
	if isLegacyRGBHSL {
		if !anyFunc {
			return "", false
		}
		anyContext := hasAlpha && isColorFuncToken(alpha) && hasContextCalcUnit(alpha)
		for _, f := range fields {
			if isColorFuncToken(f) && hasContextCalcUnit(f) {
				anyContext = true
			}
		}
		if !anyContext {
			return "", false
		}
	}
	specAlpha := func() (string, bool) {
		if !hasAlpha {
			return "", true
		}
		token := strings.TrimSpace(alpha)
		if strings.EqualFold(token, "none") {
			return " / none", true
		}
		if isColorFuncToken(token) {
			return " / " + canonicalSpecifiedCalcToken(token), true
		}
		v, ok := evalNumericToken(token)
		if !ok {
			return "", false
		}
		if tokenIsPercent(token) {
			v = v / 100
		}
		v = clampAlphaFraction(v)
		if v == 1 {
			return "", true
		}
		return " / " + formatColorNumber(v), true
	}
	suffix, ok := specAlpha()
	if !ok {
		return "", false
	}
	plain := func(token string, percentScale, min, max float64, clamp bool) (string, bool) {
		if isNone(token) {
			return "none", true
		}
		v, ok := evalNumericToken(token)
		if !ok {
			return "", false
		}
		if tokenIsPercent(token) {
			v = v * percentScale / 100
		}
		if clamp {
			if math.IsNaN(v) {
				v = 0
			}
			if v < min {
				v = 0
			}
			if v > max {
				v = max
			}
		}
		return formatColorNumber(v), true
	}
	spec := func(token string, percentScale, min, max float64, clamp bool) (string, bool) {
		if isColorFuncToken(token) {
			return canonicalSpecifiedCalcToken(token), true
		}
		return plain(token, percentScale, min, max, clamp)
	}
	specHue := func(token string) (string, bool) {
		if isNone(token) {
			return "none", true
		}
		if isColorFuncToken(token) {
			return canonicalSpecifiedCalcToken(token), true
		}
		v, ok := colorHueDegrees(token)
		if !ok {
			return "", false
		}
		return formatColorNumber(v), true
	}
	switch name {
	case "lab":
		if len(fields) != 3 {
			return "", false
		}
		l, ok1 := spec(fields[0], 100, -1, 100, true)
		a, ok2 := spec(fields[1], 125, 0, 0, false)
		b, ok3 := spec(fields[2], 125, 0, 0, false)
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		return "lab(" + l + " " + a + " " + b + suffix + ")", true
	case "lch":
		if len(fields) != 3 {
			return "", false
		}
		l, ok1 := spec(fields[0], 100, -1, 100, true)
		c, ok2 := spec(fields[1], 150, 0, math.MaxFloat64, true)
		h, ok3 := specHue(fields[2])
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		return "lch(" + l + " " + c + " " + h + suffix + ")", true
	case "oklab":
		if len(fields) != 3 {
			return "", false
		}
		l, ok1 := spec(fields[0], 1, -0.1, 1, true)
		a, ok2 := spec(fields[1], 0.4, 0, 0, false)
		b, ok3 := spec(fields[2], 0.4, 0, 0, false)
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		return "oklab(" + l + " " + a + " " + b + suffix + ")", true
	case "oklch":
		if len(fields) != 3 {
			return "", false
		}
		l, ok1 := spec(fields[0], 1, -0.1, 1, true)
		c, ok2 := spec(fields[1], 0.4, 0, math.MaxFloat64, true)
		h, ok3 := specHue(fields[2])
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		return "oklch(" + l + " " + c + " " + h + suffix + ")", true
	case "rgb", "rgba":
		if len(fields) != 3 {
			return "", false
		}
		parts := make([]string, 3)
		for i, f := range fields {
			if isColorFuncToken(f) {
				parts[i] = canonicalSpecifiedCalcToken(f)
				continue
			}
			if isNone(f) {
				parts[i] = "none"
				continue
			}
			v, ok := evalNumericToken(f)
			if !ok {
				return "", false
			}
			if tokenIsPercent(f) {
				if math.IsNaN(v) {
					v = 0
				}
				v = v * 255 / 100
				if v < 0 {
					v = 0
				}
				if v > 255 {
					v = 255
				}
				parts[i] = formatColorNumber(v)
			} else {
				if math.IsNaN(v) {
					v = 0
				}
				if v < 0 {
					v = 0
				}
				if v > 255 {
					v = 255
				}
				parts[i] = formatColorNumber(v)
			}
		}
		return "rgb(" + parts[0] + " " + parts[1] + " " + parts[2] + suffix + ")", true
	case "hsl", "hsla":
		if len(fields) != 3 {
			return "", false
		}
		h, ok1 := specHue(fields[0])
		if !ok1 {
			return "", false
		}
		parts := make([]string, 2)
		for i, f := range fields[1:] {
			if isColorFuncToken(f) {
				parts[i] = canonicalSpecifiedCalcToken(f)
				continue
			}
			if isNone(f) {
				parts[i] = "none"
				continue
			}
			v, ok := evalNumericToken(f)
			if !ok {
				return "", false
			}
			if math.IsNaN(v) {
				v = 0
			}
			if v < 0 {
				v = 0
			}
			if tokenIsPercent(f) {
				parts[i] = formatColorNumber(v)
			} else {
				parts[i] = formatColorNumber(v)
			}
		}
		return "hsl(" + h + " " + parts[0] + " " + parts[1] + suffix + ")", true
	case "color":
		if len(fields) != 4 {
			return "", false
		}
		parts := make([]string, 3)
		for i, f := range fields[1:] {
			if isColorFuncToken(f) {
				parts[i] = canonicalSpecifiedCalcToken(f)
				continue
			}
			if isNone(f) {
				parts[i] = "none"
				continue
			}
			v, ok := evalNumericToken(f)
			if !ok {
				return "", false
			}
			if tokenIsPercent(f) {
				v = v / 100
			}
			parts[i] = formatColorNumber(v)
		}
		space := strings.ToLower(fields[0])
		if space == "xyz" {
			space = "xyz-d65"
		}
		return "color(" + space + " " + parts[0] + " " + parts[1] + " " + parts[2] + suffix + ")", true
	}
	return "", false
}

func resolveColorArgToSRGBA(arg string, _ bool) (float64, float64, float64, float64, bool) {
	col, _, _, ok := parseColorPercentage(arg)
	if !ok {
		return 0, 0, 0, 0, false
	}
	s := strings.TrimSpace(arg)
	// if this is a nested color-mix, compute in float for better precision
	// extract the actual color token (strip percentage)
	colorStr := s
	// try to find the color part by removing percentage
	lastSpace := -1
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ' ', '\t':
			if depth == 0 {
				lastSpace = i
			}
		}
	}
	if lastSpace > 0 {
		tail := strings.TrimSpace(s[lastSpace+1:])
		head := strings.TrimSpace(s[:lastSpace])
		if strings.HasSuffix(tail, "%") {
			colorStr = head
		} else {
			firstSpace := -1
			depth = 0
			for i := 0; i < len(s); i++ {
				switch s[i] {
				case '(':
					depth++
				case ')':
					depth--
				case ' ', '\t':
					if depth == 0 && firstSpace < 0 {
						firstSpace = i
					}
				}
			}
			if firstSpace > 0 {
				head2 := strings.TrimSpace(s[:firstSpace])
				tail2 := strings.TrimSpace(s[firstSpace+1:])
				if strings.HasSuffix(head2, "%") {
					colorStr = tail2
				}
			}
		}
	}
	lower := strings.ToLower(strings.TrimSpace(colorStr))
	if strings.HasPrefix(lower, "color-mix(") {
		if r, g, b, a, ok2 := colorMixToSRGBA(colorStr); ok2 {
			return r, g, b, a, true
		}
	}
	return float64(col.R) / 255.0, float64(col.G) / 255.0, float64(col.B) / 255.0, float64(col.A) / 255.0, true
}

func colorMixToSRGBA(value string) (float64, float64, float64, float64, bool) {
	trimmed := strings.TrimSpace(value)
	openIdx := strings.IndexByte(trimmed, '(')
	if openIdx < 1 || !strings.HasSuffix(trimmed, ")") {
		return 0, 0, 0, 0, false
	}
	name := strings.ToLower(strings.TrimSpace(trimmed[:openIdx]))
	if name != "color-mix" {
		return 0, 0, 0, 0, false
	}
	body := trimmed[openIdx+1 : len(trimmed)-1]
	parts := splitArgs(body)
	if len(parts) != 3 {
		return 0, 0, 0, 0, false
	}
	inMethod := strings.TrimSpace(parts[0])
	lowerIn := strings.ToLower(inMethod)
	if !strings.HasPrefix(lowerIn, "in ") && !strings.HasPrefix(lowerIn, "in\t") {
		return 0, 0, 0, 0, false
	}
	specFields := strings.Fields(strings.TrimSpace(inMethod[3:]))
	if len(specFields) == 0 {
		return 0, 0, 0, 0, false
	}
	space := strings.ToLower(specFields[0])
	hueMethod := "shorter"
	if len(specFields) >= 2 {
		h := strings.ToLower(specFields[1])
		switch h {
		case "shorter", "longer", "increasing", "decreasing":
			hueMethod = h
		}
	}
	_, p1, hasP1, ok1 := parseColorPercentage(parts[1])
	_, p2, hasP2, ok2 := parseColorPercentage(parts[2])
	if !ok1 || !ok2 {
		return 0, 0, 0, 0, false
	}
	normP1, normP2, alphaScale, ok := normalizePercentages(p1, p2, hasP1, hasP2)
	if !ok {
		return 0, 0, 0, 0, false
	}
	r1, g1, b1, a1, okA := resolveColorArgToSRGBA(parts[1], hasP1)
	r2, g2, b2, a2, okB := resolveColorArgToSRGBA(parts[2], hasP2)
	if !okA || !okB {
		return 0, 0, 0, 0, false
	}
	m1 := colorArgMissingAlpha(parts[1])
	m2 := colorArgMissingAlpha(parts[2])
	if m1 && !m2 {
		a1 = a2
	} else if m2 && !m1 {
		a2 = a1
	} else if m1 && m2 {
		a1, a2 = 0, 0
	}
	outA := a1*normP1 + a2*normP2
	finalA := outA * alphaScale
	switch space {
	case "srgb":
		r := mixPremul(r1, a1, r2, a2, normP1, normP2, outA)
		g := mixPremul(g1, a1, g2, a2, normP1, normP2, outA)
		b := mixPremul(b1, a1, b2, a2, normP1, normP2, outA)
		return clip01(r), clip01(g), clip01(b), finalA, true
	case "hsl":
		h1, s1, l1 := rgbToHSL(clampByte(r1*255), clampByte(g1*255), clampByte(b1*255))
		h2, s2, l2 := rgbToHSL(clampByte(r2*255), clampByte(g2*255), clampByte(b2*255))
		ss := mixPremul(s1, a1, s2, a2, normP1, normP2, outA)
		ll := mixPremul(l1, a1, l2, a2, normP1, normP2, outA)
		hh := interpolateHue(h1, h2, normP1, normP2, hueMethod)
		rr, gg, bb := hslToRGBFloat(hh, ss, ll)
		return clip01(rr), clip01(gg), clip01(bb), finalA, true
	case "hwb":
		c1c := Color{R: clampByte(r1 * 255), G: clampByte(g1 * 255), B: clampByte(b1 * 255), A: clampByte(a1 * 255)}
		c2c := Color{R: clampByte(r2 * 255), G: clampByte(g2 * 255), B: clampByte(b2 * 255), A: clampByte(a2 * 255)}
		h1v, w1, b1v := srgbToHWB(c1c)
		h2v, w2, b2v := srgbToHWB(c2c)
		ww := mixPremul(w1, a1, w2, a2, normP1, normP2, outA)
		bb := mixPremul(b1v, a1, b2v, a2, normP1, normP2, outA)
		hh := interpolateHue(h1v, h2v, normP1, normP2, hueMethod)
		rr, gg, bb2 := hslToRGBFloat(hh, 1, 0.5)
		if ww+bb >= 1 {
			gray := ww / (ww + bb)
			return clip01(gray), clip01(gray), clip01(gray), finalA, true
		}
		rr = rr*(1-ww-bb) + ww
		gg = gg*(1-ww-bb) + ww
		bb2 = bb2*(1-ww-bb) + ww
		return clip01(rr), clip01(gg), clip01(bb2), finalA, true
	default:
		c, ok := mixInColorSpace(space, hueMethod, Color{R: clampByte(r1 * 255), G: clampByte(g1 * 255), B: clampByte(b1 * 255), A: clampByte(a1 * 255)}, Color{R: clampByte(r2 * 255), G: clampByte(g2 * 255), B: clampByte(b2 * 255), A: clampByte(a2 * 255)}, normP1, normP2, alphaScale)
		if !ok {
			return 0, 0, 0, 0, false
		}
		return float64(c.R) / 255.0, float64(c.G) / 255.0, float64(c.B) / 255.0, float64(c.A) / 255.0, true
	}
}

func ComputedColorMixString(value string) (string, bool) {
	if fc, ok := evalColorMixFloat(value); ok {
		return serializeComputedFloatColor(fc), true
	}
	trimmed := strings.TrimSpace(value)
	openIdx := strings.IndexByte(trimmed, '(')
	if openIdx < 1 || !strings.HasSuffix(trimmed, ")") {
		return "", false
	}
	name := strings.ToLower(strings.TrimSpace(trimmed[:openIdx]))
	if name != "color-mix" {
		return "", false
	}
	body := trimmed[openIdx+1 : len(trimmed)-1]
	parts := splitArgs(body)
	if len(parts) != 3 {
		return "", false
	}
	inMethod := strings.TrimSpace(parts[0])
	lowerIn := strings.ToLower(inMethod)
	if !strings.HasPrefix(lowerIn, "in ") && !strings.HasPrefix(lowerIn, "in\t") {
		return "", false
	}
	specFields := strings.Fields(strings.TrimSpace(inMethod[3:]))
	if len(specFields) == 0 {
		return "", false
	}
	space := strings.ToLower(specFields[0])
	hueMethod := "shorter"
	if len(specFields) >= 2 {
		h := strings.ToLower(specFields[1])
		switch h {
		case "shorter", "longer", "increasing", "decreasing":
			hueMethod = h
		}
	}
	c1, p1, hasP1, ok1 := parseColorPercentage(parts[1])
	c2, p2, hasP2, ok2 := parseColorPercentage(parts[2])
	if !ok1 || !ok2 {
		return "", false
	}
	m1 := colorArgMissingAlpha(parts[1])
	m2 := colorArgMissingAlpha(parts[2])
	if m1 && !m2 {
		c1.A = c2.A
	} else if m2 && !m1 {
		c2.A = c1.A
	} else if m1 && m2 {
		c1.A = 0
		c2.A = 0
	}
	normP1, normP2, alphaScale, ok := normalizePercentages(p1, p2, hasP1, hasP2)
	if !ok {
		return "", false
	}
	a1 := float64(c1.A) / 255.0
	a2 := float64(c2.A) / 255.0
	outA := a1*normP1 + a2*normP2
	finalAlpha := clampByte(outA * alphaScale * 255.0)
	alphaSuffix := ""
	if finalAlpha != 255 {
		alphaSuffix = " / " + formatColorNumber(float64(finalAlpha)/255.0)
	}
	formatSRGBFromFloats := func(r, g, b, a float64) (string, bool) {
		s := "color(srgb " + formatColorNumber(clip01(r)) + " " + formatColorNumber(clip01(g)) + " " + formatColorNumber(clip01(b))
		if a < 1.0 {
			s += " / " + formatColorNumber(a)
		}
		s += ")"
		return s, true
	}
	switch space {
	case "srgb":
		r1, g1, b1, aa1, okA := resolveColorArgToSRGBA(parts[1], hasP1)
		r2, g2, b2, aa2, okB := resolveColorArgToSRGBA(parts[2], hasP2)
		if !okA || !okB {
			r1, g1, b1, aa1 = float64(c1.R)/255.0, float64(c1.G)/255.0, float64(c1.B)/255.0, a1
			r2, g2, b2, aa2 = float64(c2.R)/255.0, float64(c2.G)/255.0, float64(c2.B)/255.0, a2
		}
		if m1 && !m2 {
			aa1 = aa2
		} else if m2 && !m1 {
			aa2 = aa1
		} else if m1 && m2 {
			aa1, aa2 = 0, 0
		}
		outA2 := aa1*normP1 + aa2*normP2
		r := mixPremul(r1, aa1, r2, aa2, normP1, normP2, outA2)
		g := mixPremul(g1, aa1, g2, aa2, normP1, normP2, outA2)
		b := mixPremul(b1, aa1, b2, aa2, normP1, normP2, outA2)
		return formatSRGBFromFloats(r, g, b, outA2*alphaScale)
	case "hsl":
		h1, s1, l1 := rgbToHSL(c1.R, c1.G, c1.B)
		h2, s2, l2 := rgbToHSL(c2.R, c2.G, c2.B)
		ss := mixPremul(s1, a1, s2, a2, normP1, normP2, outA)
		ll := mixPremul(l1, a1, l2, a2, normP1, normP2, outA)
		hh := interpolateHue(h1, h2, normP1, normP2, hueMethod)
		rr, gg, bb := hslToRGBFloat(hh, ss, ll)
		return formatSRGBFromFloats(rr, gg, bb, outA*alphaScale)
	case "hwb":
		h1, w1, b1v := srgbToHWB(c1)
		h2, w2, b2v := srgbToHWB(c2)
		ww := mixPremul(w1, a1, w2, a2, normP1, normP2, outA)
		bb := mixPremul(b1v, a1, b2v, a2, normP1, normP2, outA)
		hh := interpolateHue(h1, h2, normP1, normP2, hueMethod)
		r, g, b := hslToRGBFloat(hh, 1, 0.5)
		if ww+bb >= 1 {
			gray := ww / (ww + bb)
			return formatSRGBFromFloats(gray, gray, gray, outA*alphaScale)
		}
		r = r*(1-ww-bb) + ww
		g = g*(1-ww-bb) + ww
		b = b*(1-ww-bb) + ww
		return formatSRGBFromFloats(r, g, b, outA*alphaScale)
	case "srgb-linear":
		lr1, lg1, lb1 := srgbDecode(float64(c1.R)/255.0), srgbDecode(float64(c1.G)/255.0), srgbDecode(float64(c1.B)/255.0)
		lr2, lg2, lb2 := srgbDecode(float64(c2.R)/255.0), srgbDecode(float64(c2.G)/255.0), srgbDecode(float64(c2.B)/255.0)
		lr := mixPremul(lr1, a1, lr2, a2, normP1, normP2, outA)
		lg := mixPremul(lg1, a1, lg2, a2, normP1, normP2, outA)
		lb := mixPremul(lb1, a1, lb2, a2, normP1, normP2, outA)
		s := "color(srgb-linear " + formatColorNumber(lr) + " " + formatColorNumber(lg) + " " + formatColorNumber(lb)
		if finalAlpha != 255 {
			s += " / " + formatColorNumber(float64(finalAlpha)/255.0)
		}
		s += ")"
		return s, true
	case "lab":
		L1, a1v, b1v := srgbToLab(c1)
		L2, a2v, b2v := srgbToLab(c2)
		L := mixPremul(L1, a1, L2, a2, normP1, normP2, outA)
		av := mixPremul(a1v, a1, a2v, a2, normP1, normP2, outA)
		bv := mixPremul(b1v, a1, b2v, a2, normP1, normP2, outA)
		return "lab(" + formatColorNumber(L) + " " + formatColorNumber(av) + " " + formatColorNumber(bv) + alphaSuffix + ")", true
	case "oklab":
		L1, a1v, b1v := srgbToOklab(c1)
		L2, a2v, b2v := srgbToOklab(c2)
		L := mixPremul(L1, a1, L2, a2, normP1, normP2, outA)
		av := mixPremul(a1v, a1, a2v, a2, normP1, normP2, outA)
		bv := mixPremul(b1v, a1, b2v, a2, normP1, normP2, outA)
		return "oklab(" + formatColorNumber(L) + " " + formatColorNumber(av) + " " + formatColorNumber(bv) + alphaSuffix + ")", true
	case "lch":
		L1, C1, h1 := srgbToLch(c1)
		L2, C2, h2 := srgbToLch(c2)
		L := mixPremul(L1, a1, L2, a2, normP1, normP2, outA)
		C := mixPremul(C1, a1, C2, a2, normP1, normP2, outA)
		h := interpolateHue(h1, h2, normP1, normP2, hueMethod)
		hStr := formatColorNumber(h)
		if C <= 0.00001 {
			hStr = "none"
			C = 0
		}
		return "lch(" + formatColorNumber(L) + " " + formatColorNumber(C) + " " + hStr + alphaSuffix + ")", true
	case "oklch":
		L1, C1, h1 := srgbToOklch(c1)
		L2, C2, h2 := srgbToOklch(c2)
		L := mixPremul(L1, a1, L2, a2, normP1, normP2, outA)
		C := mixPremul(C1, a1, C2, a2, normP1, normP2, outA)
		h := interpolateHue(h1, h2, normP1, normP2, hueMethod)
		hStr := formatColorNumber(h)
		if C <= 0.000001 {
			hStr = "none"
			C = 0
		}
		return "oklch(" + formatColorNumber(L) + " " + formatColorNumber(C) + " " + hStr + alphaSuffix + ")", true
	default:
		c, ok := mixInColorSpace(space, hueMethod, c1, c2, normP1, normP2, alphaScale)
		if !ok {
			return "", false
		}
		r := float64(c.R) / 255.0
		g := float64(c.G) / 255.0
		b := float64(c.B) / 255.0
		sOut := "color(srgb " + formatColorNumber(r) + " " + formatColorNumber(g) + " " + formatColorNumber(b)
		if c.A != 255 {
			sOut += " / " + formatColorNumber(float64(c.A)/255.0)
		}
		sOut += ")"
		return sOut, true
	}
}

func CanonicalComputedColor(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	open := strings.IndexByte(trimmed, '(')
	if open < 1 || !strings.HasSuffix(trimmed, ")") {
		return "", false
	}
	name := strings.ToLower(trimmed[:open])
	body := trimmed[open+1 : len(trimmed)-1]
	if name == "color-mix" {
		if fc, ok := evalColorMixFloat(trimmed); ok {
			return serializeComputedFloatColor(fc), true
		}
		return "", false
	}
	if name != "alpha" && strings.Contains(strings.ToLower(body), "from ") {
		if s, ok := ComputedRelativeColorString(trimmed); ok {
			return s, true
		}
		return "", false
	}
	main, alpha, hasAlpha := splitColorAlpha(body)
	if hasDepth0Comma(main) {
		return "", false
	}
	fields := splitColorFields(main)
	isNone := func(token string) bool {
		return strings.EqualFold(strings.TrimSpace(token), "none")
	}
	anyNone := false
	for _, f := range fields {
		if isNone(f) {
			anyNone = true
		}
	}
	if isNone(strings.TrimSpace(alpha)) {
		anyNone = true
	}
	channel := func(token string, percentScale float64) (string, bool) {
		if isNone(token) {
			return "none", true
		}
		v, ok := evalNumericToken(token)
		if !ok {
			return "", false
		}
		if tokenIsPercent(token) {
			v = v * percentScale / 100
		}
		return formatColorNumber(v), true
	}
	clamped := func(token string, min, max float64, percentScale float64) (string, bool) {
		if isNone(token) {
			return "none", true
		}
		v, ok := evalNumericToken(token)
		if !ok {
			return "", false
		}
		if tokenIsPercent(token) {
			v = v * percentScale / 100
		}
		if math.IsNaN(v) {
			v = 0
		}
		if math.IsInf(v, 1) && max == math.MaxFloat64 {
			return "calc(infinity)", true
		}
		if v < min || math.IsInf(v, -1) {
			v = 0
		}
		if v > max {
			v = max
		}
		return formatColorNumber(v), true
	}
	compMissing := false
	for _, f := range fields {
		if isNone(f) {
			compMissing = true
		}
	}
	chanOrClamped := func(token string, scale float64, keep bool) (string, bool) {
		if keep && compMissing {
			return channel(token, scale)
		}
		return clamped(token, 0, 100, scale)
	}
	hue := func(token string) (string, bool) {
		if isNone(token) {
			return "none", true
		}
		v, ok := colorHueDegrees(token)
		if !ok {
			return "", false
		}
		return formatColorNumber(v), true
	}
	suffix, ok := formatAlphaSuffix(alpha, hasAlpha)
	if !ok {
		return "", false
	}
	switch name {
	case "alpha":
		if fc, ok := parseFloatColor(trimmed); ok {
			return serializeAlphaFloatColor(fc), true
		}
		main, alphaToken, hasAlpha := splitColorAlpha(body)
		if !hasAlpha {
			return "", false
		}
		originStr := strings.TrimSpace(main)
		if len(originStr) < 5 || !strings.EqualFold(originStr[:5], "from ") {
			return "", false
		}
		originStr = strings.TrimSpace(originStr[5:])
		originColor, ok := ParseColor(originStr)
		if !ok {
			return "", false
		}
		alphaSuffix := ""
		if strings.EqualFold(strings.TrimSpace(alphaToken), "none") {
			alphaSuffix = " / none"
		} else {
			frac, ok := evalAlphaFraction(alphaToken, originAlphaFraction(originStr, originColor.A))
			if !ok {
				return "", false
			}
			frac = clampAlphaFraction(frac)
			if frac != 1 {
				alphaSuffix = " / " + formatColorNumber(frac)
			}
		}
		base := ""
		if canonOrigin, canonOK := CanonicalComputedColor(originStr); canonOK && strings.HasPrefix(canonOrigin, "color(") {
			inner := canonOrigin[len("color(") : len(canonOrigin)-1]
			mainPart, _, _ := splitColorAlpha(inner)
			base = "color(" + mainPart
		} else {
			base = "color(srgb " + formatColorNumber(float64(originColor.R)/255) + " " + formatColorNumber(float64(originColor.G)/255) + " " + formatColorNumber(float64(originColor.B)/255)
		}
		return base + alphaSuffix + ")", true
	case "lab":
		if len(fields) != 3 {
			return "", false
		}
		l, ok1 := clamped(fields[0], -1, 100, 100)
		a, ok2 := channel(fields[1], 125)
		b, ok3 := channel(fields[2], 125)
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		return "lab(" + l + " " + a + " " + b + suffix + ")", true
	case "lch":
		if len(fields) != 3 {
			return "", false
		}
		l, ok1 := clamped(fields[0], -1, 100, 100)
		c, ok2 := clamped(fields[1], 0, math.MaxFloat64, 150)
		h, ok3 := hue(fields[2])
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		return "lch(" + l + " " + c + " " + h + suffix + ")", true
	case "oklab":
		if len(fields) != 3 {
			return "", false
		}
		l, ok1 := clamped(fields[0], -0.1, 1, 1)
		a, ok2 := channel(fields[1], 0.4)
		b, ok3 := channel(fields[2], 0.4)
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		return "oklab(" + l + " " + a + " " + b + suffix + ")", true
	case "oklch":
		if len(fields) != 3 {
			return "", false
		}
		l, ok1 := clamped(fields[0], -0.1, 1, 1)
		c, ok2 := clamped(fields[1], 0, math.MaxFloat64, 0.4)
		h, ok3 := hue(fields[2])
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		return "oklch(" + l + " " + c + " " + h + suffix + ")", true
	case "hwb":
		if len(fields) != 3 || !anyNone {
			return "", false
		}
		h, ok1 := hue(fields[0])
		w, ok2 := chanOrClamped(fields[1], 100, anyNone)
		b, ok3 := chanOrClamped(fields[2], 100, anyNone)
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		if w != "none" {
			w += "%"
		}
		if b != "none" {
			b += "%"
		}
		return "hwb(" + h + " " + w + " " + b + suffix + ")", true
	case "rgb", "rgba":
		if len(fields) != 3 || !anyNone {
			return "", false
		}
		parts := make([]string, 3)
		for i, f := range fields {
			if isNone(f) {
				parts[i] = "none"
				continue
			}
			v, ok := evalNumericToken(f)
			if !ok {
				return "", false
			}
			if tokenIsPercent(f) {
				v = v / 100
			} else {
				v = v / 255
			}
			if math.IsNaN(v) {
				v = 0
			}
			if v < 0 {
				v = 0
			}
			if v > 1 {
				v = 1
			}
			parts[i] = formatColorNumber(v)
		}
		return "color(srgb " + parts[0] + " " + parts[1] + " " + parts[2] + suffix + ")", true
	case "hsl", "hsla":
		if len(fields) != 3 || !anyNone {
			return "", false
		}
		h, ok1 := hue(fields[0])
		s, ok2 := chanOrClamped(fields[1], 100, anyNone)
		l, ok3 := chanOrClamped(fields[2], 100, anyNone)
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		if s != "none" {
			s += "%"
		}
		if l != "none" {
			l += "%"
		}
		return "hsl(" + h + " " + s + " " + l + suffix + ")", true
	case "color":
		if len(fields) != 4 {
			return "", false
		}
		parts := make([]string, 3)
		for i, f := range fields[1:] {
			if isNone(f) {
				parts[i] = "none"
				continue
			}
			v, ok := evalNumericToken(f)
			if !ok {
				return "", false
			}
			if tokenIsPercent(f) {
				v = v / 100
			}
			parts[i] = formatColorNumber(v)
		}
		space := strings.ToLower(fields[0])
		if space == "xyz" {
			space = "xyz-d65"
		}
		return "color(" + space + " " + parts[0] + " " + parts[1] + " " + parts[2] + suffix + ")", true
	}
	return "", false
}
