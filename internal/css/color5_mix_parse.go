package css

import (
	"strconv"
	"strings"
)

func colorArgMissingAlpha(arg string) bool {
	s := strings.TrimSpace(arg)
	// strip leading percentage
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
	colorStr := s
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
	// find alpha after /
	idx := strings.LastIndex(lower, "/")
	if idx < 0 {
		return false
	}
	alpha := strings.TrimSpace(lower[idx+1:])
	alpha = strings.TrimSuffix(alpha, ")")
	alpha = strings.TrimSpace(alpha)
	return alpha == "none"
}

func parseColorMix(body string) (Color, bool) {
	parts := splitArgs(body)
	if len(parts) == 0 {
		return Color{}, false
	}
	first := strings.TrimSpace(parts[0])
	lowerFirst := strings.ToLower(first)
	hasIn := strings.HasPrefix(lowerFirst, "in ") || strings.HasPrefix(lowerFirst, "in\t")
	singleArg := hasIn && len(parts) == 2
	if !hasIn {
		parts = append([]string{"in oklab"}, parts...)
	}
	if len(parts) < 2 {
		return Color{}, false
	}

	inMethod := strings.TrimSpace(parts[0])
	lowerIn := strings.ToLower(inMethod)
	if !strings.HasPrefix(lowerIn, "in ") && !strings.HasPrefix(lowerIn, "in\t") {
		return Color{}, false
	}
	specFields := strings.Fields(strings.TrimSpace(inMethod[3:]))
	if len(specFields) == 0 || len(specFields) > 3 {
		return Color{}, false
	}
	space := strings.ToLower(specFields[0])
	if !knownInterpolationSpace(space) {
		return Color{}, false
	}
	hueMethod := "shorter"
	if len(specFields) >= 2 {
		h := strings.ToLower(specFields[1])
		switch h {
		case "shorter", "longer", "increasing", "decreasing":
			if len(specFields) != 3 || !strings.EqualFold(specFields[2], "hue") {
				return Color{}, false
			}
			if !polarInterpolationSpace(space) {
				return Color{}, false
			}
			hueMethod = h
		default:
			return Color{}, false
		}
	}

	if singleArg {
		c1, p1, hasP1, ok1 := parseColorPercentage(parts[1])
		if !ok1 || (hasP1 && (p1 < 0 || p1 > 100)) {
			return Color{}, false
		}
		alphaScale := 1.0
		if hasP1 {
			alphaScale = p1 / 100
		}
		return mixInColorSpace(space, hueMethod, c1, c1, 1, 0, alphaScale)
	}

	type mixPart struct {
		col     Color
		pct     float64
		hasPct  bool
		missA   bool
		rawPart string
	}
	mixParts := make([]mixPart, 0, len(parts)-1)
	for _, part := range parts[1:] {
		c, pct, hasPct, okP := parseColorPercentage(part)
		if !okP {
			return Color{}, false
		}
		if hasPct && (pct < 0 || pct > 100) {
			return Color{}, false
		}
		mixParts = append(mixParts, mixPart{col: c, pct: pct, hasPct: hasPct, missA: colorArgMissingAlpha(part), rawPart: part})
	}
	if len(mixParts) == 0 {
		return Color{}, false
	}
	acc := mixParts[0]
	accPct := acc.pct
	accHas := acc.hasPct
	for _, next := range mixParts[1:] {
		c1, c2 := acc.col, next.col
		if acc.missA && !next.missA {
			c1.A = c2.A
		} else if next.missA && !acc.missA {
			c2.A = c1.A
		} else if acc.missA && next.missA {
			c1.A = 0
			c2.A = 0
		}
		normP1, normP2, alphaScale, ok := normalizePercentages(accPct, next.pct, accHas, next.hasPct)
		if !ok {
			return Color{}, false
		}
		merged, okM := mixInColorSpace(space, hueMethod, c1, c2, normP1, normP2, alphaScale)
		if !okM {
			return Color{}, false
		}
		accPct += next.pct
		if next.hasPct {
			accHas = true
		}
		accMiss := acc.missA && next.missA
		acc = mixPart{col: merged, pct: accPct, hasPct: accHas, missA: accMiss}
	}
	return acc.col, true
}

func knownInterpolationSpace(space string) bool {
	switch space {
	case "srgb", "srgb-linear", "display-p3", "display-p3-linear", "a98-rgb", "prophoto-rgb", "rec2020",
		"lab", "oklab", "lch", "oklch", "hsl", "hwb", "xyz", "xyz-d50", "xyz-d65":
		return true
	}
	return false
}

func polarInterpolationSpace(space string) bool {
	switch space {
	case "hsl", "hwb", "lch", "oklch":
		return true
	}
	return false
}

func parseColorPercentage(s string) (col Color, pct float64, hasPct bool, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Color{}, 0, false, false
	}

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
		if p, okPct := percentageTokenValue(tail); okPct {
			c, ok := ParseColor(head)
			if ok {
				return c, p, true, true
			}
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
		if p, okPct := percentageTokenValue(head); okPct {
			c, ok := ParseColor(tail)
			if ok {
				return c, p, true, true
			}
		}
	}

	c, ok := ParseColor(s)
	if ok {
		return c, 0, false, true
	}
	return Color{}, 0, false, false
}

func percentageTokenValue(token string) (float64, bool) {
	token = strings.TrimSpace(token)
	if strings.HasSuffix(token, "%") {
		p, err := strconv.ParseFloat(strings.TrimSuffix(token, "%"), 64)
		if err == nil {
			return p, true
		}
		return 0, false
	}
	lower := strings.ToLower(token)
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(token, ")") {
		inner := strings.TrimSpace(token[5 : len(token)-1])
		v, ok := evalCalcExpr(inner, nil)
		if !ok {
			return 0, false
		}
		return v, true
	}
	return 0, false
}

func normalizePercentages(p1, p2 float64, has1, has2 bool) (float64, float64, float64, bool) {
	if !has1 && !has2 {
		return 0.5, 0.5, 1.0, true
	}
	if has1 && !has2 {
		norm1 := p1 / 100.0
		norm2 := 1.0 - norm1
		return norm1, norm2, 1.0, true
	}
	if !has1 && has2 {
		norm2 := p2 / 100.0
		norm1 := 1.0 - norm2
		return norm1, norm2, 1.0, true
	}

	sum := p1 + p2
	if sum <= 0 {
		return 0.5, 0.5, 0, true
	}
	norm1 := p1 / sum
	norm2 := p2 / sum
	alphaScale := 1.0
	if sum < 100.0 {
		alphaScale = sum / 100.0
	}
	return norm1, norm2, alphaScale, true
}
