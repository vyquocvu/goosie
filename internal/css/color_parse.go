package css

import (
	"strconv"
	"strings"
)

func parseFloatColor(value string) (floatColor, bool) {
	s := strings.TrimSpace(value)
	lower := strings.ToLower(s)
	if lower == "transparent" {
		return floatColor{space: "srgb", a: 0}, true
	}
	if named, ok := namedColors[lower]; ok {
		return floatColor{space: "srgb", v: [3]float64{float64(named.R) / 255, float64(named.G) / 255, float64(named.B) / 255}, a: float64(named.A) / 255}, true
	}
	if strings.HasPrefix(s, "#") {
		c, ok := parseHex(s)
		if !ok {
			return floatColor{}, false
		}
		return floatColor{space: "srgb", v: [3]float64{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255}, a: float64(c.A) / 255}, true
	}
	open := strings.IndexByte(s, '(')
	if open < 1 || !strings.HasSuffix(s, ")") {
		if c, ok := ParseColor(s); ok {
			return floatColor{space: "srgb", v: [3]float64{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255}, a: float64(c.A) / 255}, true
		}
		return floatColor{}, false
	}
	name := strings.ToLower(strings.TrimSpace(s[:open]))
	body := s[open+1 : len(s)-1]
	if name == "light-dark" {
		args := splitArgs(body)
		if len(args) != 2 {
			return floatColor{}, false
		}
		return parseFloatColor(strings.TrimSpace(args[0]))
	}
	if name == "alpha" {
		return parseFloatAlpha(body)
	}
	if name == "color-mix" {
		return evalColorMixFloat(s)
	}
	if strings.Contains(strings.ToLower(body), "from ") {
		return evalRelativeFloat(name, body)
	}
	main, alphaTok, hasAlpha := splitColorAlpha(body)
	if hasDepth0Comma(main) && name != "rgb" && name != "rgba" && name != "hsl" && name != "hsla" {
		return floatColor{}, false
	}
	fields := splitColorFields(main)
	if hasDepth0Comma(main) && !hasAlpha && len(fields) == 4 {
		alphaTok = fields[3]
		hasAlpha = true
		fields = fields[:3]
	}
	if len(fields) != 3 && name != "color" {
		return floatColor{}, false
	}
	a := 1.0
	aMissing := false
	if hasAlpha {
		av, am, ok := alphaTokenValue(alphaTok)
		if !ok {
			return floatColor{}, false
		}
		a = av
		aMissing = am
	}
	fc := floatColor{space: "srgb", a: a, aMissing: aMissing}
	switch name {
	case "rgb", "rgba":
		if len(fields) != 3 {
			return floatColor{}, false
		}
		fc.space = "srgb"
		for i, f := range fields {
			var v float64
			var miss, ok bool
			if tokenIsPercent(strings.TrimSpace(f)) {
				v, miss, ok = channelTokenValue(f, 1)
			} else {
				vv, mm, ok2 := channelTokenValue(f, 1)
				v, miss, ok = vv/255, mm, ok2
			}
			if !ok {
				return floatColor{}, false
			}
			if !miss {
				v = clampRange(v, 0, 1)
			}
			fc.v[i] = v
			fc.missing[i] = miss
		}
	case "hsl", "hsla":
		if len(fields) != 3 {
			return floatColor{}, false
		}
		fc.space = "hsl"
		h, hm, ok1 := hueTokenValue(fields[0])
		sv, sm, ok2 := percentChannelValue(fields[1])
		lv, lm, ok3 := percentChannelValue(fields[2])
		if !ok1 || !ok2 || !ok3 {
			return floatColor{}, false
		}
		if !sm && !lm && !hm {
			sv = clampRange(sv, 0, 1)
			lv = clampRange(lv, 0, 1)
		}
		fc.v = [3]float64{h, sv, lv}
		fc.missing = [3]bool{hm, sm, lm}
	case "hwb":
		if len(fields) != 3 {
			return floatColor{}, false
		}
		fc.space = "hwb"
		h, hm, ok1 := hueTokenValue(fields[0])
		w, wm, ok2 := percentChannelValue(fields[1])
		b, bm, ok3 := percentChannelValue(fields[2])
		if !ok1 || !ok2 || !ok3 {
			return floatColor{}, false
		}
		if !wm && !bm && !hm {
			w = clampRange(w, 0, 1)
			b = clampRange(b, 0, 1)
		}
		fc.v = [3]float64{h, w, b}
		fc.missing = [3]bool{hm, wm, bm}
	case "lab":
		if len(fields) != 3 {
			return floatColor{}, false
		}
		fc.space = "lab"
		l, lm, ok1 := channelTokenValue(fields[0], 100)
		av, am, ok2 := channelTokenValue(fields[1], 125)
		bv, bm, ok3 := channelTokenValue(fields[2], 125)
		if !ok1 || !ok2 || !ok3 {
			return floatColor{}, false
		}
		if !lm {
			l = clampLightness(l, 100, -1)
		}
		fc.v = [3]float64{l, av, bv}
		fc.missing = [3]bool{lm, am, bm}
	case "lch":
		if len(fields) != 3 {
			return floatColor{}, false
		}
		fc.space = "lch"
		l, lm, ok1 := channelTokenValue(fields[0], 100)
		cv, cm, ok2 := channelTokenValue(fields[1], 150)
		h, hm, ok3 := hueTokenValue(fields[2])
		if !ok1 || !ok2 || !ok3 {
			return floatColor{}, false
		}
		if !lm {
			l = clampLightness(l, 100, -1)
		}
		if !cm && cv < 0 {
			cv = 0
		}
		fc.v = [3]float64{l, cv, h}
		fc.missing = [3]bool{lm, cm, hm}
	case "oklab":
		if len(fields) != 3 {
			return floatColor{}, false
		}
		fc.space = "oklab"
		l, lm, ok1 := channelTokenValue(fields[0], 1)
		av, am, ok2 := channelTokenValue(fields[1], 0.4)
		bv, bm, ok3 := channelTokenValue(fields[2], 0.4)
		if !ok1 || !ok2 || !ok3 {
			return floatColor{}, false
		}
		if !lm {
			l = clampLightness(l, 1, -0.1)
		}
		fc.v = [3]float64{l, av, bv}
		fc.missing = [3]bool{lm, am, bm}
	case "oklch":
		if len(fields) != 3 {
			return floatColor{}, false
		}
		fc.space = "oklch"
		l, lm, ok1 := channelTokenValue(fields[0], 1)
		cv, cm, ok2 := channelTokenValue(fields[1], 0.4)
		h, hm, ok3 := hueTokenValue(fields[2])
		if !ok1 || !ok2 || !ok3 {
			return floatColor{}, false
		}
		if !lm {
			l = clampLightness(l, 1, -0.1)
		}
		if !cm && cv < 0 {
			cv = 0
		}
		fc.v = [3]float64{l, cv, h}
		fc.missing = [3]bool{lm, cm, hm}
	case "color":
		if len(fields) != 4 {
			return floatColor{}, false
		}
		fc.space = normalizeColorSpace(fields[0])
		for i, f := range fields[1:] {
			v, miss, ok := channelTokenValue(f, 1)
			if !ok {
				return floatColor{}, false
			}
			fc.v[i] = v
			fc.missing[i] = miss
		}
	default:
		if c, ok := ParseColor(s); ok {
			return floatColor{space: "srgb", v: [3]float64{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255}, a: float64(c.A) / 255}, true
		}
		return floatColor{}, false
	}
	return fc, true
}

func parseFloatAlpha(body string) (floatColor, bool) {
	originStr, alphaTok, hasAlpha := splitAlphaOrigin(body)
	if !hasAlpha {
		return floatColor{}, false
	}
	origin, ok := parseFloatColor(originStr)
	if !ok {
		return floatColor{}, false
	}
	if strings.EqualFold(strings.TrimSpace(alphaTok), "none") {
		origin.a = 0
		origin.aMissing = true
		return origin, true
	}
	frac, ok := evalAlphaFraction(alphaTok, origin.a)
	if !ok {
		return floatColor{}, false
	}
	origin.a = clampAlphaFraction(frac)
	origin.aMissing = false
	return origin, true
}

func splitAlphaOrigin(body string) (string, string, bool) {
	main, alpha, hasAlpha := splitColorAlpha(body)
	originStr := strings.TrimSpace(main)
	if len(originStr) < 5 || !strings.EqualFold(originStr[:5], "from ") {
		return "", "", false
	}
	return strings.TrimSpace(originStr[5:]), alpha, hasAlpha
}

func splitRelativeOrigin(body string) (string, string, bool) {
	trim := strings.TrimSpace(body)
	lower := strings.ToLower(trim)
	if !strings.HasPrefix(lower, "from ") && !strings.HasPrefix(lower, "from\t") {
		return "", "", false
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
			}
		}
		if originEnd >= 0 {
			break
		}
	}
	if originEnd < 0 {
		return "", "", false
	}
	return strings.TrimSpace(afterFrom[:originEnd]), strings.TrimSpace(afterFrom[originEnd+1:]), true
}

func relativeTargetSpace(fn, body string) (string, string, []string, string, bool, bool) {
	originStr, channelsStr, ok := splitRelativeOrigin(body)
	if !ok {
		return "", "", nil, "", false, false
	}
	alphaExpr := ""
	hasAlpha := false
	depth := 0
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
			}
		}
		if hasAlpha {
			break
		}
	}
	chanExprs := splitTokensOutsideParens(channelsStr)
	space := ""
	switch fn {
	case "rgb", "rgba":
		space = "srgb"
	case "hsl", "hsla":
		space = "hsl"
	case "hwb":
		space = "hwb"
	case "lab":
		space = "lab"
	case "lch":
		space = "lch"
	case "oklab":
		space = "oklab"
	case "oklch":
		space = "oklch"
	case "color":
		if len(chanExprs) < 1 {
			return "", "", nil, "", false, false
		}
		space = normalizeColorSpace(chanExprs[0])
		chanExprs = chanExprs[1:]
	default:
		return "", "", nil, "", false, false
	}
	return originStr, space, chanExprs, alphaExpr, hasAlpha, true
}

func relativeVars(converted floatColor) map[string]float64 {
	vars := make(map[string]float64)
	vars["alpha"] = converted.a
	switch converted.space {
	case "srgb":
		vars["r"] = converted.v[0] * 255
		vars["g"] = converted.v[1] * 255
		vars["b"] = converted.v[2] * 255
	case "srgb-linear", "display-p3", "display-p3-linear", "a98-rgb", "prophoto-rgb", "rec2020":
		vars["r"] = converted.v[0]
		vars["g"] = converted.v[1]
		vars["b"] = converted.v[2]
	case "hsl":
		vars["h"] = converted.v[0]
		vars["s"] = converted.v[1] * 100
		vars["l"] = converted.v[2] * 100
	case "hwb":
		vars["h"] = converted.v[0]
		vars["w"] = converted.v[1] * 100
		vars["b"] = converted.v[2] * 100
	case "lab", "oklab":
		vars["l"] = converted.v[0]
		vars["a"] = converted.v[1]
		vars["b"] = converted.v[2]
	case "lch", "oklch":
		vars["l"] = converted.v[0]
		vars["c"] = converted.v[1]
		vars["h"] = converted.v[2]
	case "xyz-d65", "xyz-d50":
		vars["x"] = converted.v[0]
		vars["y"] = converted.v[1]
		vars["z"] = converted.v[2]
	}
	return vars
}

func channelExprMissing(expr string, converted floatColor) bool {
	e := strings.TrimSpace(expr)
	if strings.EqualFold(e, "none") {
		return true
	}
	lower := strings.ToLower(e)
	keywords := map[string]int{}
	switch converted.space {
	case "srgb", "srgb-linear", "display-p3", "display-p3-linear", "a98-rgb", "prophoto-rgb", "rec2020":
		keywords = map[string]int{"r": 0, "g": 1, "b": 2}
	case "hsl":
		keywords = map[string]int{"h": 0, "s": 1, "l": 2}
	case "hwb":
		keywords = map[string]int{"h": 0, "w": 1, "b": 2}
	case "lab", "oklab":
		keywords = map[string]int{"l": 0, "a": 1, "b": 2}
	case "lch", "oklch":
		keywords = map[string]int{"l": 0, "c": 1, "h": 2}
	case "xyz-d65", "xyz-d50":
		keywords = map[string]int{"x": 0, "y": 1, "z": 2}
	}
	if idx, ok := keywords[lower]; ok {
		return converted.missing[idx]
	}
	return false
}

func channelPercentScale(fn, space string, idx int) float64 {
	switch {
	case fn == "rgb" || fn == "rgba":
		return 2.55
	case fn == "color":
		return 0.01
	case space == "oklab" || space == "oklch":
		if idx == 0 {
			return 0.01
		}
		return 0.004
	case space == "lab":
		if idx > 0 {
			return 1.25
		}
	case space == "lch":
		if idx == 1 {
			return 1.5
		}
	}
	return 1
}

func scaleRelativePercent(expr string, v float64, fn, space string, idx int) float64 {
	e := strings.TrimSpace(expr)
	if !strings.HasSuffix(e, "%") {
		return v
	}
	if _, err := strconv.ParseFloat(strings.TrimSuffix(e, "%"), 64); err != nil {
		return v
	}
	switch {
	case fn == "rgb" || fn == "rgba":
		return v * 255 / 100
	case fn == "color":
		return v / 100
	case space == "oklab" || space == "oklch":
		if idx == 0 {
			return v / 100
		}
		return v * 0.4 / 100
	case space == "lab":
		if idx > 0 {
			return v * 125 / 100
		}
	case space == "lch":
		if idx == 1 {
			return v * 150 / 100
		}
	}
	return v
}
