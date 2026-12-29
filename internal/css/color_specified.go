package css

import (
	"math"
	"strconv"
	"strings"
)

func SpecifiedColorComponent(value string) (string, bool) {
	return specifiedColorComponentMode(value, false)
}

func preserveDecimalsForSpace(space string) bool {
	switch space {
	case "lab", "lch", "oklab", "oklch":
		return true
	}
	return false
}

func specifiedColorComponentMode(value string, preserveDecimal bool) (string, bool) {
	s := strings.TrimSpace(value)
	if s == "" {
		return "", false
	}
	lower := strings.ToLower(s)
	if strings.Contains(lower, "var(") || strings.Contains(lower, "currentcolor") || strings.Contains(lower, "env(") {
		return lower, true
	}
	if strings.HasPrefix(lower, "color-mix(") {
		return SpecifiedColorMixString(s)
	}
	if strings.HasPrefix(lower, "alpha(") {
		return s, true
	}
	if strings.Contains(lower, "from ") {
		return SpecifiedRelativeColorString(s)
	}
	if isNamedColorToken(lower) {
		if lower == "transparent" {
			return "rgba(0, 0, 0, 0)", true
		}
		return lower, true
	}
	if strings.Contains(lower, "none") {
		if canon, ok := CanonicalComputedColor(s); ok {
			return canon, true
		}
	}
	if strings.HasPrefix(lower, "lab(") || strings.HasPrefix(lower, "lch(") || strings.HasPrefix(lower, "oklab(") || strings.HasPrefix(lower, "oklch(") || strings.HasPrefix(lower, "color(") {
		if preserveDecimal && !strings.Contains(lower, "calc(") {
			if fc, ok := parseFloatColor(s); ok {
				return serializePreciseFloatColor(fc), true
			}
		}
		if canon, ok := CanonicalSpecifiedColor(s); ok {
			return canon, true
		}
		return lower, true
	}
	fc, ok := parseFloatColor(s)
	if !ok {
		return "", false
	}
	if anyMissing(fc.missing) || fc.aMissing {
		if canon, ok := CanonicalComputedColor(s); ok {
			return canon, true
		}
		return serializeFloatColor(fc), true
	}
	if fc.a == 1 && ((fc.space == "hsl" && (fc.v[1] == 0 || fc.v[2] == 0 || fc.v[2] == 1)) || (fc.space == "hwb" && fc.v[1]+fc.v[2] >= 1)) {
		return serializeFloatColor(fc), true
	}
	if fc.space == "hsl" && !fc.missing[1] && fc.v[1] <= 0.00011 {
		return serializeFloatColor(fc), true
	}
	if fc.space == "hwb" && !fc.missing[1] && !fc.missing[2] && fc.v[1]+fc.v[2] >= 0.999 {
		return serializeFloatColor(fc), true
	}
	if fc.space == "hsl" && fc.v[1] > 0 {
		if srgb, okS := floatColorToSRGB(fc); okS && srgb[0] == srgb[1] && srgb[1] == srgb[2] {
			return serializeFloatColor(fc), true
		}
	}
	if fc.space == "hwb" && fc.v[1]+fc.v[2] >= 1 {
		return serializeFloatColor(fc), true
	}
	srgb, ok := floatColorToSRGB(fc)
	if !ok {
		return lower, true
	}
	nonInteger := false
	for i := 0; i < 3; i++ {
		v := srgb[i] * 255
		if math.Abs(v-math.Round(v)) > 0.001 {
			nonInteger = true
		}
	}
	if nonInteger && preserveDecimal {
		parts := make([]string, 3)
		for i := 0; i < 3; i++ {
			parts[i] = formatColorNumber(srgb[i] * 255)
		}
		if fc.a >= 1 && !fc.aMissing {
			return "rgb(" + strings.Join(parts, ", ") + ")", true
		}
		alpha := formatColorNumber(fc.a)
		if fc.aMissing {
			alpha = "none"
		}
		return "rgba(" + strings.Join(parts, ", ") + ", " + alpha + ")", true
	}
	c := Color{R: clampByte(srgb[0] * 255), G: clampByte(srgb[1] * 255), B: clampByte(srgb[2] * 255)}
	return legacyRGBString(c, fc.a), true
}

func isNamedColorToken(lower string) bool {
	if _, ok := namedColors[lower]; ok {
		return true
	}
	return lower == "transparent"
}

func legacyRGBString(c Color, a float64) string {
	if a >= 1 {
		return "rgb(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ")"
	}
	return "rgba(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ", " + formatColorNumber(a) + ")"
}

func SpecifiedColorMixString(value string) (string, bool) {
	return specifiedColorMixString(value, false)
}

func SpecifiedColorMixStringPrecise(value string) (string, bool) {
	return specifiedColorMixString(value, true)
}

func specifiedColorMixString(value string, precise bool) (string, bool) {
	trimmed := strings.TrimSpace(value)
	openIdx := strings.IndexByte(trimmed, '(')
	if openIdx < 1 || !strings.HasSuffix(trimmed, ")") {
		return "", false
	}
	if strings.ToLower(strings.TrimSpace(trimmed[:openIdx])) != "color-mix" {
		return "", false
	}
	body := trimmed[openIdx+1 : len(trimmed)-1]
	parts := splitArgs(body)
	if len(parts) < 1 {
		return "", false
	}
	inMethod := strings.TrimSpace(parts[0])
	lowerIn := strings.ToLower(inMethod)
	hasIn := strings.HasPrefix(lowerIn, "in ") || strings.HasPrefix(lowerIn, "in\t")
	var specFields []string
	if hasIn {
		specFields = strings.Fields(strings.TrimSpace(inMethod[3:]))
		if len(specFields) == 0 {
			return "", false
		}
	} else {
		parts = append([]string{"in srgb"}, parts...)
		specFields = []string{"srgb"}
	}
	space := strings.ToLower(specFields[0])
	if space == "xyz" {
		space = "xyz-d65"
	}
	inStr := "in " + space
	if len(specFields) >= 2 {
		h := strings.ToLower(specFields[1])
		if h != "shorter" {
			inStr += " " + h
			if len(specFields) >= 3 {
				inStr += " hue"
			}
		}
	}
	if !hasIn {
		inStr = ""
	}
	if space == "oklab" && len(specFields) < 2 {
		inStr = ""
	}
	type mixArg struct {
		color   string
		pctText string
		pct     float64
		hasPct  bool
		calc    bool
	}
	args := make([]mixArg, 0, len(parts)-1)
	for _, p := range parts[1:] {
		colorStr, pct, hasPct, _ := splitColorPercentage(p)
		calc := false
		pctText := ""
		if hasPct {
			tok := extractPercentageToken(p, colorStr)
			if strings.HasPrefix(strings.ToLower(tok), "calc(") {
				calc = true
				pctText = canonicalSpecifiedCalc(tok)
			} else if strings.HasSuffix(tok, "%") {
				pctText = formatColorNumber(pct) + "%"
			} else {
				pctText = tok
			}
		}
		preserve := preserveDecimalsForSpace(space)
		if precise {
			preserve = true
		}
		comp, okC := specifiedColorComponentMode(colorStr, preserve)
		if !okC {
			comp = strings.ToLower(strings.TrimSpace(colorStr))
		}
		args = append(args, mixArg{color: comp, pctText: pctText, pct: pct, hasPct: hasPct, calc: calc})
	}
	eff := make([]float64, len(args))
	useEff := false
	if len(args) == 2 {
		if args[0].hasPct && args[1].hasPct && !args[0].calc && !args[1].calc {
			eff[0], eff[1] = args[0].pct, args[1].pct
			useEff = true
		} else if args[0].hasPct && !args[1].hasPct && !args[0].calc {
			eff[0] = args[0].pct
			eff[1] = 100 - args[0].pct
			useEff = true
		} else if !args[0].hasPct && args[1].hasPct && !args[1].calc {
			eff[1] = args[1].pct
			eff[0] = 100 - args[1].pct
			useEff = true
		} else if !args[0].hasPct && !args[1].hasPct {
			eff[0], eff[1] = 50, 50
			useEff = true
		}
	}
	if len(args) > 2 {
		hasCalc := false
		anyPct := false
		sum := 0.0
		unspecified := 0
		for _, a := range args {
			if a.calc {
				hasCalc = true
			}
			if a.hasPct {
				anyPct = true
				sum += a.pct
			} else {
				unspecified++
			}
		}
		if !hasCalc && anyPct {
			useEff = true
			for i, a := range args {
				if a.hasPct {
					eff[i] = a.pct
				} else if sum < 100 && unspecified > 0 {
					eff[i] = (100 - sum) / float64(unspecified)
				} else {
					eff[i] = 0
				}
			}
		}
	}
	omitBoth := useEff && len(args) == 2 && eff[0] == 50 && eff[1] == 50
	outParts := []string{}
	if inStr != "" {
		outParts = append(outParts, inStr)
	}
	for i, a := range args {
		part := a.color
		if a.calc {
			part += " " + a.pctText
		} else if len(args) == 1 && a.hasPct && a.pct == 100 {
		} else if useEff {
			if !omitBoth {
				part += " " + formatColorNumber(eff[i]) + "%"
			}
		} else if a.hasPct {
			part += " " + a.pctText
		}
		outParts = append(outParts, part)
	}
	return "color-mix(" + strings.Join(outParts, ", ") + ")", true
}
