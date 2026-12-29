package css

import (
	"math"
	"strconv"
	"strings"
)

func parseRelativeColor(fn, body, colorScheme string) (Color, bool) {
	trim := strings.TrimSpace(body)
	lower := strings.ToLower(trim)
	if !strings.HasPrefix(lower, "from ") && !strings.HasPrefix(lower, "from\t") {
		return Color{}, false
	}
	afterFrom := strings.TrimSpace(trim[4:])

	depth := 0
	originEnd := -1
	for i := 0; i < len(afterFrom); i++ {
		switch afterFrom[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ' ', '\t':
			if depth == 0 {
				originEnd = i
				break
			}
		}
		if originEnd > 0 {
			break
		}
	}
	if originEnd < 0 {
		return Color{}, false
	}
	originColorStr := strings.TrimSpace(afterFrom[:originEnd])
	channelsStr := strings.TrimSpace(afterFrom[originEnd+1:])

	originColor, ok := ParseColorWithScheme(originColorStr, colorScheme)
	if !ok {
		return Color{}, false
	}

	alphaExpr := ""
	hasAlpha := false
	depth = 0
	for i := 0; i < len(channelsStr); i++ {
		switch channelsStr[i] {
		case '(':
			depth++
		case ')':
			depth--
		case '/':
			if depth == 0 {
				alphaExpr = strings.TrimSpace(channelsStr[i+1:])
				channelsStr = strings.TrimSpace(channelsStr[:i])
				hasAlpha = true
				break
			}
		}
		if hasAlpha {
			break
		}
	}

	chanExprs := splitTokensOutsideParens(channelsStr)

	fn = strings.ToLower(fn)
	if !validateRelativeColorChannels(fn, chanExprs, alphaExpr, hasAlpha) {
		return Color{}, false
	}
	vars := make(map[string]float64)
	originAlpha := float64(originColor.A) / 255.0
	vars["alpha"] = originAlpha
	vars["a"] = originAlpha

	switch fn {
	case "rgb", "rgba":
		if len(chanExprs) != 3 {
			return Color{}, false
		}
		vars["r"] = float64(originColor.R)
		vars["g"] = float64(originColor.G)
		vars["b"] = float64(originColor.B)
		r, ok1 := evalChannelExpr(chanExprs[0], vars)
		g, ok2 := evalChannelExpr(chanExprs[1], vars)
		b, ok3 := evalChannelExpr(chanExprs[2], vars)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		a := originAlpha
		if hasAlpha {
			av, ok := evalChannelExpr(alphaExpr, vars)
			if !ok {
				return Color{}, false
			}
			a = av
		}
		return Color{R: clampByte(r), G: clampByte(g), B: clampByte(b), A: clampByte(a * 255.0)}, true

	case "hsl", "hsla":
		if len(chanExprs) != 3 {
			return Color{}, false
		}
		h, s, l := rgbToHSL(originColor.R, originColor.G, originColor.B)
		if math.IsNaN(h) {
			h = 0
		}
		vars["h"] = h
		vars["s"] = s * 100.0
		vars["l"] = l * 100.0
		hv, ok1 := evalChannelExpr(chanExprs[0], vars)
		sv, ok2 := evalChannelExpr(chanExprs[1], vars)
		lv, ok3 := evalChannelExpr(chanExprs[2], vars)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		a := originAlpha
		if hasAlpha {
			av, ok := evalChannelExpr(alphaExpr, vars)
			if !ok {
				return Color{}, false
			}
			a = av
		}
		rr, gg, bb := hslToRGB(hv, sv/100.0, lv/100.0)
		return Color{R: rr, G: gg, B: bb, A: clampByte(a * 255.0)}, true

	case "oklch":
		if len(chanExprs) != 3 {
			return Color{}, false
		}
		L, C, h := srgbToOklch(originColor)
		if math.IsNaN(h) {
			h = 0
		}
		vars["l"] = L
		vars["c"] = C
		vars["h"] = h
		lv, ok1 := evalChannelExpr(chanExprs[0], vars)
		cv, ok2 := evalChannelExpr(chanExprs[1], vars)
		hv, ok3 := evalChannelExpr(chanExprs[2], vars)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		a := originAlpha
		if hasAlpha {
			av, ok := evalChannelExpr(alphaExpr, vars)
			if !ok {
				return Color{}, false
			}
			a = av
		}
		r, g, b := oklchToSRGB(lv, cv, hv)
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(b * 255.0), A: clampByte(a * 255.0)}, true

	case "oklab":
		if len(chanExprs) != 3 {
			return Color{}, false
		}
		L, a_val, b_val := srgbToOklab(originColor)
		vars["l"] = L
		vars["a"] = a_val
		vars["b"] = b_val
		lv, ok1 := evalChannelExpr(chanExprs[0], vars)
		av, ok2 := evalChannelExpr(chanExprs[1], vars)
		bv, ok3 := evalChannelExpr(chanExprs[2], vars)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		a := originAlpha
		if hasAlpha {
			alv, ok := evalChannelExpr(alphaExpr, vars)
			if !ok {
				return Color{}, false
			}
			a = alv
		}
		r, g, b := oklabToSRGB(lv, av, bv)
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(b * 255.0), A: clampByte(a * 255.0)}, true

	case "lab":
		if len(chanExprs) != 3 {
			return Color{}, false
		}
		L, a_val, b_val := srgbToLab(originColor)
		vars["l"] = L
		vars["a"] = a_val
		vars["b"] = b_val
		lv, ok1 := evalChannelExpr(chanExprs[0], vars)
		av, ok2 := evalChannelExpr(chanExprs[1], vars)
		bv, ok3 := evalChannelExpr(chanExprs[2], vars)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		a := originAlpha
		if hasAlpha {
			alv, ok := evalChannelExpr(alphaExpr, vars)
			if !ok {
				return Color{}, false
			}
			a = alv
		}
		r, g, b := labToSRGB(lv, av, bv)
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(b * 255.0), A: clampByte(a * 255.0)}, true

	case "lch":
		if len(chanExprs) != 3 {
			return Color{}, false
		}
		L, C, h := srgbToLch(originColor)
		if math.IsNaN(h) {
			h = 0
		}
		vars["l"] = L
		vars["c"] = C
		vars["h"] = h
		lv, ok1 := evalChannelExpr(chanExprs[0], vars)
		cv, ok2 := evalChannelExpr(chanExprs[1], vars)
		hv, ok3 := evalChannelExpr(chanExprs[2], vars)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		a := originAlpha
		if hasAlpha {
			alv, ok := evalChannelExpr(alphaExpr, vars)
			if !ok {
				return Color{}, false
			}
			a = alv
		}
		r, g, b := lchToSRGB(lv, cv, hv)
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(b * 255.0), A: clampByte(a * 255.0)}, true

	case "hwb":
		if len(chanExprs) != 3 {
			return Color{}, false
		}
		h, w, b := srgbToHWB(originColor)
		if math.IsNaN(h) {
			h = 0
		}
		vars["h"] = h
		vars["w"] = w * 100.0
		vars["b"] = b * 100.0
		hv, ok1 := evalChannelExpr(chanExprs[0], vars)
		wv, ok2 := evalChannelExpr(chanExprs[1], vars)
		bv, ok3 := evalChannelExpr(chanExprs[2], vars)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		a := originAlpha
		if hasAlpha {
			alv, ok := evalChannelExpr(alphaExpr, vars)
			if !ok {
				return Color{}, false
			}
			a = alv
		}
		rr, gg, bb := hwbToRGB(hv, wv/100.0, bv/100.0)
		return Color{R: rr, G: gg, B: bb, A: clampByte(a * 255.0)}, true

	case "color":
		if len(chanExprs) != 4 {
			return Color{}, false
		}
		space := strings.ToLower(chanExprs[0])
		if fc, okF := parseFloatColor(originColorStr); okF {
			if conv, okC := convertFloatColor(fc, normalizeColorSpace(space)); okC {
				for k, v := range relativeVars(conv) {
					vars[k] = v
				}
				if normalizeColorSpace(space) == "srgb" {
					vars["r"] = conv.v[0]
					vars["g"] = conv.v[1]
					vars["b"] = conv.v[2]
				}
			}
		}
		if _, hasR := vars["r"]; !hasR {
			if _, hasX := vars["x"]; !hasX {
				p1, p2, p3 := srgbToDisplayP3(originColor)
				vars["r"] = p1
				vars["g"] = p2
				vars["b"] = p3
			}
		}
		v1, ok1 := evalChannelExpr(chanExprs[1], vars)
		v2, ok2 := evalChannelExpr(chanExprs[2], vars)
		v3, ok3 := evalChannelExpr(chanExprs[3], vars)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		a := originAlpha
		if hasAlpha {
			alv, ok := evalChannelExpr(alphaExpr, vars)
			if !ok {
				return Color{}, false
			}
			a = alv
		}
		r, g, b, ok := colorSpaceToSRGB(space, v1, v2, v3)
		if !ok {
			return Color{}, false
		}
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(b * 255.0), A: clampByte(a * 255.0)}, true

	default:
		return Color{}, false
	}
}

func evalChannelExpr(expr string, vars map[string]float64) (float64, bool) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return 0, false
	}
	if strings.EqualFold(expr, "none") {
		return 0, true
	}
	if v, ok := vars[strings.ToLower(expr)]; ok {
		return v, true
	}
	if strings.HasSuffix(expr, "%") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(expr, "%"), 64)
		if err == nil {
			return f, true
		}
	}
	lowerPlain := strings.ToLower(expr)
	if strings.HasSuffix(lowerPlain, "deg") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(lowerPlain, "deg"), 64)
		if err == nil {
			return f, true
		}
	}
	if strings.HasSuffix(lowerPlain, "turn") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(lowerPlain, "turn"), 64)
		if err == nil {
			return f * 360, true
		}
	}
	if strings.HasSuffix(lowerPlain, "rad") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(lowerPlain, "rad"), 64)
		if err == nil {
			return f * 180 / math.Pi, true
		}
	}
	if strings.HasSuffix(lowerPlain, "grad") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(lowerPlain, "grad"), 64)
		if err == nil {
			return f * 0.9, true
		}
	}
	if f, err := strconv.ParseFloat(expr, 64); err == nil {
		return f, true
	}
	lowerExpr := strings.ToLower(expr)
	if lowerExpr == "sibling-index()" || lowerExpr == "sibling-count()" {
		return 1, true
	}

	if strings.HasPrefix(lowerExpr, "calc(") && strings.HasSuffix(expr, ")") {
		inner := strings.TrimSpace(expr[5 : len(expr)-1])
		return evalCalcExpr(inner, vars)
	}
	if isRelativeMathFuncExpr(lowerExpr) && strings.HasSuffix(expr, ")") {
		return evalCalcExpr(expr, vars)
	}

	return 0, false
}

func evalChannelExprScaled(expr string, vars map[string]float64, pctScale float64) (float64, bool) {
	trimmed := strings.TrimSpace(expr)
	lowerExpr := strings.ToLower(trimmed)
	if strings.HasPrefix(lowerExpr, "calc(") && strings.HasSuffix(trimmed, ")") {
		inner := strings.TrimSpace(trimmed[5 : len(trimmed)-1])
		return evalCalcExprScaled(inner, vars, pctScale)
	}
	if isRelativeMathFuncExpr(lowerExpr) && strings.HasSuffix(trimmed, ")") {
		return evalCalcExprScaled(trimmed, vars, pctScale)
	}
	return evalChannelExpr(expr, vars)
}

func evalCalcExpr(s string, vars map[string]float64) (float64, bool) {
	return evalCalcExprScaled(s, vars, 1)
}

func evalCalcExprScaled(s string, vars map[string]float64, pctScale float64) (float64, bool) {
	tokens := tokenizeCalc(s)
	if len(tokens) == 0 {
		return 0, false
	}
	p := &calcParser{tokens: tokens, pos: 0, vars: vars, pctScale: pctScale}
	val, ok := p.parseExpr()
	if !ok || p.pos < len(tokens) {
		return 0, false
	}
	if len(vars) > 0 {
		keywords := make(map[string]bool, len(vars))
		for k := range vars {
			keywords[k] = true
		}
		if kind, okKind := relativeCalcKind(s, keywords); okKind && kind == relativeAngle {
			val = val * 180 / math.Pi
		}
	}
	return val, true
}

func isCalcIdentChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

func tokenizeCalc(s string) []string {
	var tokens []string
	i := 0
	for i < len(s) {
		ch := s[i]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			i++
			continue
		}
		if ch == '-' && i > 0 && i+1 < len(s) && isCalcIdentChar(s[i-1]) && isCalcIdentChar(s[i+1]) {
		} else if ch == '(' || ch == ')' || ch == '+' || ch == '-' || ch == '*' || ch == '/' || ch == ',' {
			tokens = append(tokens, string(ch))
			i++
			continue
		}
		start := i
		for i < len(s) {
			c := s[i]
			if c == '-' && i > start && i+1 < len(s) && isCalcIdentChar(s[i-1]) && isCalcIdentChar(s[i+1]) {
				i++
				continue
			}
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '(' || c == ')' || c == '+' || c == '-' || c == '*' || c == '/' || c == ',' {
				break
			}
			i++
		}
		tokens = append(tokens, s[start:i])
	}
	return tokens
}
