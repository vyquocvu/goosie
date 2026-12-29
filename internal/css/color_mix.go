package css

import "strings"

func splitColorPercentage(s string) (string, float64, bool, bool) {
	s = strings.TrimSpace(s)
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
		if p, ok := percentageTokenValue(tail); ok {
			return head, p, true, true
		}
		if strings.HasSuffix(tail, "%") || strings.HasPrefix(strings.ToLower(tail), "calc(") {
			return head, 0, true, false
		}
	}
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
		head := strings.TrimSpace(s[:firstSpace])
		tail := strings.TrimSpace(s[firstSpace+1:])
		if p, ok := percentageTokenValue(head); ok {
			return tail, p, true, true
		}
		if strings.HasSuffix(head, "%") || strings.HasPrefix(strings.ToLower(head), "calc(") {
			return tail, 0, true, false
		}
	}
	return s, 0, false, true
}

func evalColorMixFloat(value string) (floatColor, bool) {
	trimmed := strings.TrimSpace(value)
	openIdx := strings.IndexByte(trimmed, '(')
	if openIdx < 1 || !strings.HasSuffix(trimmed, ")") {
		return floatColor{}, false
	}
	body := trimmed[openIdx+1 : len(trimmed)-1]
	parts := splitArgs(body)
	if len(parts) == 0 {
		return floatColor{}, false
	}
	inMethod := strings.TrimSpace(parts[0])
	lowerIn := strings.ToLower(inMethod)
	space := "oklab"
	specFields := []string{}
	if strings.HasPrefix(lowerIn, "in ") || strings.HasPrefix(lowerIn, "in\t") {
		if len(parts) < 2 {
			return floatColor{}, false
		}
		specFields = strings.Fields(strings.TrimSpace(inMethod[3:]))
		if len(specFields) == 0 {
			return floatColor{}, false
		}
		space = normalizeColorSpace(specFields[0])
		parts = parts[1:]
	}
	hueMethod := "shorter"
	if len(specFields) >= 2 {
		h := strings.ToLower(specFields[1])
		switch h {
		case "shorter", "longer", "increasing", "decreasing":
			hueMethod = h
		}
	}
	type argInfo struct {
		fc     floatColor
		pct    float64
		hasPct bool
	}
	args := make([]argInfo, 0, len(parts))
	for _, a := range parts {
		colorStr, pct, hasPct, ok := splitColorPercentage(a)
		if !ok {
			pct = 50
		}
		fc, okF := parseFloatColor(colorStr)
		if !okF {
			return floatColor{}, false
		}
		args = append(args, argInfo{fc: fc, pct: pct, hasPct: hasPct})
	}
	if len(args) == 1 {
		conv, ok := convertFloatColor(args[0].fc, space)
		if !ok {
			return floatColor{}, false
		}
		if args[0].hasPct && args[0].pct < 100 {
			conv.a = clampAlphaFraction(conv.a * args[0].pct / 100)
		}
		return conv, true
	}
	eff := make([]float64, len(args))
	specifiedSum := 0.0
	unspecified := 0
	for _, a := range args {
		if a.hasPct {
			specifiedSum += a.pct
		} else {
			unspecified++
		}
	}
	alphaScale := 1.0
	if unspecified > 0 {
		share := 0.0
		if specifiedSum < 100 {
			share = (100 - specifiedSum) / float64(unspecified)
		}
		for i, a := range args {
			if a.hasPct {
				eff[i] = a.pct
			} else {
				eff[i] = share
			}
		}
	} else {
		for i, a := range args {
			eff[i] = a.pct
		}
	}
	total := 0.0
	for _, e := range eff {
		total += e
	}
	weights := make([]float64, len(args))
	if total > 0 {
		for i := range eff {
			weights[i] = eff[i] / total
		}
		if total < 100 {
			alphaScale = total / 100
		}
	} else {
		alphaScale = 0
		weights[0] = 0.5
		weights[1] = 0.5
		for i := 2; i < len(weights); i++ {
			for j := range weights[:i] {
				weights[j] /= 2
			}
			weights[i] = 0.5
		}
	}
	convs := make([]floatColor, len(args))
	for i, a := range args {
		c, okC := convertFloatColor(a.fc, space)
		if !okC {
			return floatColor{}, false
		}
		convs[i] = c
	}
	if hi := hueIndex(space); hi >= 0 {
		anyPowerful := false
		for _, c := range convs {
			if !c.missing[hi] && !fcPowerlessHue(c, space) {
				anyPowerful = true
			}
		}
		if anyPowerful {
			for i := range convs {
				if normalizeColorSpace(args[i].fc.space) == space {
					continue
				}
				if !convs[i].missing[hi] && fcPowerlessHue(convs[i], space) {
					convs[i].missing[hi] = true
				}
			}
		}
	}
	for comp := 0; comp < 3; comp++ {
		found := false
		var fv float64
		for _, c := range convs {
			if !c.missing[comp] {
				fv = c.v[comp]
				found = true
				break
			}
		}
		if found {
			for i := range convs {
				if convs[i].missing[comp] {
					convs[i].v[comp] = fv
					convs[i].missing[comp] = false
				}
			}
		}
	}
	aFound := false
	var fa float64
	for _, c := range convs {
		if !c.aMissing {
			fa = c.a
			aFound = true
			break
		}
	}
	if aFound {
		for i := range convs {
			if convs[i].aMissing {
				convs[i].a = fa
				convs[i].aMissing = false
			}
		}
	}
	hi := hueIndex(space)
	out := floatColor{space: space}
	outA := 0.0
	allAMissing := true
	for i, c := range convs {
		outA += weights[i] * c.a
		if !c.aMissing {
			allAMissing = false
		}
	}
	for comp := 0; comp < 3; comp++ {
		if comp == hi {
			continue
		}
		allMissing := true
		for _, c := range convs {
			if !c.missing[comp] {
				allMissing = false
			}
		}
		out.missing[comp] = allMissing
		if outA <= 1e-9 {
			if allAMissing {
				v := 0.0
				for i, c := range convs {
					v += weights[i] * c.v[comp]
				}
				out.v[comp] = v
			} else {
				out.v[comp] = 0
			}
		} else {
			v := 0.0
			for i, c := range convs {
				v += weights[i] * c.a * c.v[comp]
			}
			out.v[comp] = v / outA
		}
	}
	if hi >= 0 {
		allMissing := true
		for _, c := range convs {
			if !c.missing[hi] {
				allMissing = false
			}
		}
		if allMissing {
			out.missing[hi] = true
			out.v[hi] = 0
		} else {
			accH := convs[0].v[hi]
			accW := weights[0]
			for i := 1; i < len(convs); i++ {
				sumW := accW + weights[i]
				if sumW <= 0 {
					accH = interpolateHue(accH, convs[i].v[hi], 0.5, 0.5, hueMethod)
				} else {
					accH = interpolateHue(accH, convs[i].v[hi], accW/sumW, weights[i]/sumW, hueMethod)
				}
				accW = sumW
			}
			out.v[hi] = accH
		}
	}
	out.a = clampRange(outA*alphaScale, 0, 1)
	out.aMissing = allAMissing
	return out, true
}
