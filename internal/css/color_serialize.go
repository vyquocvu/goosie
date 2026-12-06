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
	if r := math.Round(v); math.Abs(v-r) < 5e-6 {
		v = r
	} else if v6 := math.Round(v*1e6) / 1e6; math.Abs(v-v6) < 1e-6 {
		v = v6
	} else {
		v = math.Round(v*1e8) / 1e8
	}
	s := strconv.FormatFloat(float64(float32(v)), 'f', -1, 32)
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

func CanonicalComputedColor(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	open := strings.IndexByte(lower, '(')
	if open < 1 || !strings.HasSuffix(lower, ")") {
		return "", false
	}
	name := lower[:open]
	body := trimmed[open+1 : len(trimmed)-1]
	if name != "alpha" && strings.Contains(strings.ToLower(body), "from ") {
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
			v = min
		}
		if v > max {
			v = max
		}
		return formatColorNumber(v), true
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
		l, ok1 := clamped(fields[0], 0, 100, 100)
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
		l, ok1 := clamped(fields[0], 0, 100, 100)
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
		l, ok1 := clamped(fields[0], 0, 1, 1)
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
		l, ok1 := clamped(fields[0], 0, 1, 1)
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
		w, ok2 := clamped(fields[1], 0, 100, 100)
		b, ok3 := clamped(fields[2], 0, 100, 100)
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
		s, ok2 := clamped(fields[1], 0, 100, 100)
		l, ok3 := clamped(fields[2], 0, 100, 100)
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
