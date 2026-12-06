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

func CanonicalComputedColor(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	open := strings.IndexByte(lower, '(')
	if open < 1 || !strings.HasSuffix(lower, ")") {
		return "", false
	}
	name := lower[:open]
	body := trimmed[open+1 : len(trimmed)-1]
	if strings.Contains(strings.ToLower(body), "from ") {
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
