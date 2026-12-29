package css

import (
	"math"
	"strconv"
	"strings"
)

func evalRelativeFloat(fn, body string) (floatColor, bool) {
	fn = strings.ToLower(fn)
	originStr, space, chanExprs, alphaExpr, hasAlpha, ok := relativeTargetSpace(fn, body)
	if !ok {
		return floatColor{}, false
	}
	full := chanExprs
	if fn == "color" {
		full = append([]string{space}, chanExprs...)
	}
	if !validateRelativeColorChannels(fn, full, alphaExpr, hasAlpha) {
		return floatColor{}, false
	}
	origin, ok := parseFloatColor(originStr)
	if !ok {
		if c, ok2 := ParseColor(originStr); ok2 {
			origin = floatColor{space: "srgb", v: [3]float64{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255}, a: float64(c.A) / 255}
		} else {
			return floatColor{}, false
		}
	}
	converted, ok := convertFloatColor(origin, space)
	if !ok {
		return floatColor{}, false
	}
	vars := relativeVars(converted)
	if fn == "color" && space == "srgb" {
		vars["r"] = converted.v[0]
		vars["g"] = converted.v[1]
		vars["b"] = converted.v[2]
	}
	out := floatColor{space: space, a: converted.a, aMissing: converted.aMissing}
	derived := make([]bool, 3)
	for i, expr := range chanExprs {
		if i > 2 {
			return floatColor{}, false
		}
		v, okv := evalChannelExprScaled(expr, vars, channelPercentScale(fn, space, i))
		if !okv {
			return floatColor{}, false
		}
		out.v[i] = scaleRelativePercent(expr, v, fn, space, i)
		out.missing[i] = channelExprMissing(expr, converted)
		derived[i] = isChannelKeywordExpr(expr)
	}
	if hasAlpha {
		if strings.EqualFold(strings.TrimSpace(alphaExpr), "none") {
			out.a = 0
			out.aMissing = true
		} else if strings.EqualFold(strings.TrimSpace(alphaExpr), "alpha") && converted.aMissing {
			out.a = 0
			out.aMissing = true
		} else {
			av, okA := evalChannelExprScaled(alphaExpr, vars, 0.01)
			if !okA {
				return floatColor{}, false
			}
			if tokenIsPercent(alphaExpr) && !strings.Contains(strings.ToLower(alphaExpr), "alpha") {
				if _, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(alphaExpr), "%"), 64); err == nil {
					av /= 100
				}
			}
			out.a = clampAlphaFraction(av)
			out.aMissing = false
		}
	}
	normalizeRelativeValues(&out, fn, space, derived)
	return out, true
}

func isChannelKeywordExpr(expr string) bool {
	switch strings.ToLower(strings.TrimSpace(expr)) {
	case "r", "g", "b", "h", "s", "l", "w", "c", "a", "x", "y", "z", "alpha":
		return true
	}
	return false
}

func normalizeRelativeValues(fc *floatColor, fn, space string, derived []bool) {
	if fn == "rgb" || fn == "rgba" {
		for i := 0; i < 3; i++ {
			if fc.missing[i] {
				fc.v[i] = 0
				continue
			}
			v := fc.v[i]
			if !derived[i] {
				v = clampRange(v, 0, 255)
			}
			fc.v[i] = v / 255
		}
		return
	}
	if fn == "color" {
		return
	}
	modHue := func() {
		if fc.missing[0] {
			fc.v[0] = 0
		} else {
			fc.v[0] = math.Mod(fc.v[0], 360)
			if fc.v[0] < 0 {
				fc.v[0] += 360
			}
		}
	}
	switch space {
	case "hsl", "hwb":
		for i := 1; i < 3; i++ {
			if fc.missing[i] {
				fc.v[i] = 0
			} else if derived[i] {
				fc.v[i] /= 100
			} else {
				fc.v[i] = clampRange(fc.v[i]/100, 0, 1)
			}
		}
		modHue()
	case "lab":
		if !fc.missing[0] {
			fc.v[0] = clampRange(fc.v[0], 0, 100)
		}
	case "lch":
		if !fc.missing[0] {
			fc.v[0] = clampRange(fc.v[0], 0, 100)
		}
		if !fc.missing[1] && !derived[1] && fc.v[1] < 0 {
			fc.v[1] = 0
		}
		if fc.missing[2] {
			fc.v[2] = 0
		} else {
			fc.v[2] = math.Mod(fc.v[2], 360)
			if fc.v[2] < 0 {
				fc.v[2] += 360
			}
		}
	case "oklab":
		if !fc.missing[0] {
			fc.v[0] = clampRange(fc.v[0], 0, 1)
		}
	case "oklch":
		if !fc.missing[0] {
			fc.v[0] = clampRange(fc.v[0], 0, 1)
		}
		if !fc.missing[1] && !derived[1] && fc.v[1] < 0 {
			fc.v[1] = 0
		}
		if fc.missing[2] {
			fc.v[2] = 0
		} else {
			fc.v[2] = math.Mod(fc.v[2], 360)
			if fc.v[2] < 0 {
				fc.v[2] += 360
			}
		}
	}
}

func fcPowerlessHue(c floatColor, space string) bool {
	switch space {
	case "hsl":
		return c.v[1] == 0 && !c.missing[1]
	case "hwb":
		return c.v[1]+c.v[2] >= 1 && !c.missing[1] && !c.missing[2]
	case "lch":
		return c.v[1] <= 0.0015*1.000000001 && !c.missing[1]
	case "oklch":
		return c.v[1] <= 0.000004*1.000000001 && !c.missing[1]
	}
	return false
}

func anyMissing(m [3]bool) bool {
	return m[0] || m[1] || m[2]
}

func serializeFloatColor(fc floatColor) string {
	return serializeFloatColorFmt(fc, formatColorNumber)
}

func serializePreciseFloatColor(fc floatColor) string {
	return serializeFloatColorFmt(fc, formatPreciseColorNumber)
}

func serializeFloatColorFmt(fc floatColor, formatColorNumber func(float64) string) string {
	suffix := ""
	if fc.aMissing {
		suffix = " / none"
	} else if fc.a < 1 {
		suffix = " / " + formatColorNumber(fc.a)
	}
	comp := func(i int, format string) string {
		if fc.missing[i] {
			return "none"
		}
		return format
	}
	switch fc.space {
	case "srgb":
		parts := make([]string, 3)
		for i := 0; i < 3; i++ {
			parts[i] = comp(i, formatColorNumber(fc.v[i]))
		}
		return "color(srgb " + strings.Join(parts, " ") + suffix + ")"
	case "hsl":
		h := comp(0, formatColorNumber(fc.v[0]))
		s := comp(1, formatColorNumber(fc.v[1]*100)+"%")
		l := comp(2, formatColorNumber(fc.v[2]*100)+"%")
		return "hsl(" + h + " " + s + " " + l + suffix + ")"
	case "hwb":
		h := comp(0, formatColorNumber(fc.v[0]))
		w := comp(1, formatColorNumber(fc.v[1]*100)+"%")
		b := comp(2, formatColorNumber(fc.v[2]*100)+"%")
		return "hwb(" + h + " " + w + " " + b + suffix + ")"
	case "lab":
		l := comp(0, formatColorNumber(fc.v[0]))
		a := comp(1, formatColorNumber(fc.v[1]))
		b := comp(2, formatColorNumber(fc.v[2]))
		return "lab(" + l + " " + a + " " + b + suffix + ")"
	case "lch":
		l := comp(0, formatColorNumber(fc.v[0]))
		c := comp(1, formatColorNumber(fc.v[1]))
		h := comp(2, formatColorNumber(fc.v[2]))
		return "lch(" + l + " " + c + " " + h + suffix + ")"
	case "oklab":
		l := comp(0, formatColorNumber(fc.v[0]))
		a := comp(1, formatColorNumber(fc.v[1]))
		b := comp(2, formatColorNumber(fc.v[2]))
		return "oklab(" + l + " " + a + " " + b + suffix + ")"
	case "oklch":
		l := comp(0, formatColorNumber(fc.v[0]))
		c := comp(1, formatColorNumber(fc.v[1]))
		h := comp(2, formatColorNumber(fc.v[2]))
		return "oklch(" + l + " " + c + " " + h + suffix + ")"
	default:
		parts := make([]string, 3)
		for i := 0; i < 3; i++ {
			parts[i] = comp(i, formatColorNumber(fc.v[i]))
		}
		return "color(" + fc.space + " " + strings.Join(parts, " ") + suffix + ")"
	}
}

func serializeComputedFloatColor(fc floatColor) string {
	switch fc.space {
	case "hsl", "hwb":
		if anyMissing(fc.missing) || fc.aMissing {
			return serializeFloatColor(fc)
		}
		srgb, ok := floatColorToSRGB(fc)
		if !ok {
			return serializeFloatColor(fc)
		}
		return serializeFloatColor(floatColor{space: "srgb", v: srgb, a: fc.a, aMissing: fc.aMissing})
	case "srgb":
		return serializeFloatColor(fc)
	default:
		return serializeFloatColor(fc)
	}
}

func serializeAlphaFloatColor(fc floatColor) string {
	if fc.space == "hsl" && !anyMissing(fc.missing) && !fc.aMissing {
		if srgb, ok := floatColorToSRGB(fc); ok {
			return serializeFloatColor(floatColor{space: "srgb", v: srgb, a: fc.a, aMissing: fc.aMissing})
		}
	}
	return serializeFloatColor(fc)
}

func ComputedRelativeColorString(value string) (string, bool) {
	fc, ok := parseFloatColor(value)
	if !ok {
		return "", false
	}
	lower := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(lower, "alpha(") {
		return serializeAlphaFloatColor(fc), true
	}
	return serializeComputedFloatColor(fc), true
}
