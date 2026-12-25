package css

import (
	"math"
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

func InterpolateColor(c1, c2 Color, t float64, space, hueMethod string) (Color, bool) {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	if space == "" {
		space = "srgb"
	}
	if !knownInterpolationSpace(space) {
		return Color{}, false
	}
	if hueMethod == "" {
		hueMethod = "shorter"
	}
	switch hueMethod {
	case "shorter", "longer", "increasing", "decreasing":
	default:
		return Color{}, false
	}
	return mixInColorSpace(space, hueMethod, c1, c2, 1-t, t, 1)
}

func mixInColorSpace(space, hueMethod string, c1, c2 Color, p1, p2, alphaScale float64) (Color, bool) {
	a1 := float64(c1.A) / 255.0
	a2 := float64(c2.A) / 255.0
	outA := a1*p1 + a2*p2
	if outA <= 1e-6 {
		return Color{R: 0, G: 0, B: 0, A: 0}, true
	}
	finalAlpha := clampByte(outA * alphaScale * 255.0)

	switch space {
	case "srgb":
		r1, g1, b1 := float64(c1.R)/255.0, float64(c1.G)/255.0, float64(c1.B)/255.0
		r2, g2, b2 := float64(c2.R)/255.0, float64(c2.G)/255.0, float64(c2.B)/255.0
		r := mixPremul(r1, a1, r2, a2, p1, p2, outA)
		g := mixPremul(g1, a1, g2, a2, p1, p2, outA)
		b := mixPremul(b1, a1, b2, a2, p1, p2, outA)
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(b * 255.0), A: finalAlpha}, true

	case "srgb-linear":
		lr1, lg1, lb1 := srgbDecode(float64(c1.R)/255.0), srgbDecode(float64(c1.G)/255.0), srgbDecode(float64(c1.B)/255.0)
		lr2, lg2, lb2 := srgbDecode(float64(c2.R)/255.0), srgbDecode(float64(c2.G)/255.0), srgbDecode(float64(c2.B)/255.0)
		lr := mixPremul(lr1, a1, lr2, a2, p1, p2, outA)
		lg := mixPremul(lg1, a1, lg2, a2, p1, p2, outA)
		lb := mixPremul(lb1, a1, lb2, a2, p1, p2, outA)
		r := clip01(srgbEncode(lr))
		g := clip01(srgbEncode(lg))
		b := clip01(srgbEncode(lb))
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(b * 255.0), A: finalAlpha}, true

	case "oklab":
		L1, a_1, b_1 := srgbToOklab(c1)
		L2, a_2, b_2 := srgbToOklab(c2)
		L := mixPremul(L1, a1, L2, a2, p1, p2, outA)
		a := mixPremul(a_1, a1, a_2, a2, p1, p2, outA)
		b := mixPremul(b_1, a1, b_2, a2, p1, p2, outA)
		r, g, bl := oklabToSRGB(L, a, b)
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(bl * 255.0), A: finalAlpha}, true

	case "oklch":
		L1, C1, h1 := srgbToOklch(c1)
		L2, C2, h2 := srgbToOklch(c2)
		L := mixPremul(L1, a1, L2, a2, p1, p2, outA)
		C := mixPremul(C1, a1, C2, a2, p1, p2, outA)
		h := interpolateHue(h1, h2, p1, p2, hueMethod)
		r, g, bl := oklchToSRGB(L, C, h)
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(bl * 255.0), A: finalAlpha}, true

	case "lab":
		L1, a_1, b_1 := srgbToLab(c1)
		L2, a_2, b_2 := srgbToLab(c2)
		L := mixPremul(L1, a1, L2, a2, p1, p2, outA)
		a := mixPremul(a_1, a1, a_2, a2, p1, p2, outA)
		b := mixPremul(b_1, a1, b_2, a2, p1, p2, outA)
		r, g, bl := labToSRGB(L, a, b)
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(bl * 255.0), A: finalAlpha}, true

	case "lch":
		L1, C1, h1 := srgbToLch(c1)
		L2, C2, h2 := srgbToLch(c2)
		L := mixPremul(L1, a1, L2, a2, p1, p2, outA)
		C := mixPremul(C1, a1, C2, a2, p1, p2, outA)
		h := interpolateHue(h1, h2, p1, p2, hueMethod)
		r, g, bl := lchToSRGB(L, C, h)
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(bl * 255.0), A: finalAlpha}, true

	case "hsl":
		h1, s1, l1 := rgbToHSL(c1.R, c1.G, c1.B)
		h2, s2, l2 := rgbToHSL(c2.R, c2.G, c2.B)
		s := mixPremul(s1, a1, s2, a2, p1, p2, outA)
		l := mixPremul(l1, a1, l2, a2, p1, p2, outA)
		h := interpolateHue(h1, h2, p1, p2, hueMethod)
		rr, gg, bb := hslToRGB(h, s, l)
		return Color{R: rr, G: gg, B: bb, A: finalAlpha}, true

	case "hwb":
		h1, w1, b1 := srgbToHWB(c1)
		h2, w2, b2 := srgbToHWB(c2)
		w := mixPremul(w1, a1, w2, a2, p1, p2, outA)
		b := mixPremul(b1, a1, b2, a2, p1, p2, outA)
		h := interpolateHue(h1, h2, p1, p2, hueMethod)
		rr, gg, bb := hwbToRGB(h, w, b)
		return Color{R: rr, G: gg, B: bb, A: finalAlpha}, true

	case "display-p3":
		p1r, p1g, p1b := srgbToDisplayP3(c1)
		p2r, p2g, p2b := srgbToDisplayP3(c2)
		p3r := mixPremul(p1r, a1, p2r, a2, p1, p2, outA)
		p3g := mixPremul(p1g, a1, p2g, a2, p1, p2, outA)
		p3b := mixPremul(p1b, a1, p2b, a2, p1, p2, outA)
		r, g, bl, ok := colorSpaceToSRGB("display-p3", p3r, p3g, p3b)
		if !ok {
			return Color{}, false
		}
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(bl * 255.0), A: finalAlpha}, true

	case "xyz", "xyz-d65":
		x1, y1, z1 := srgbToXYZD65(c1)
		x2, y2, z2 := srgbToXYZD65(c2)
		x := mixPremul(x1, a1, x2, a2, p1, p2, outA)
		y := mixPremul(y1, a1, y2, a2, p1, p2, outA)
		z := mixPremul(z1, a1, z2, a2, p1, p2, outA)
		r, g, bl, ok := colorSpaceToSRGB("xyz-d65", x, y, z)
		if !ok {
			return Color{}, false
		}
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(bl * 255.0), A: finalAlpha}, true

	case "xyz-d50":
		x1, y1, z1 := srgbToXYZD50(c1)
		x2, y2, z2 := srgbToXYZD50(c2)
		x := mixPremul(x1, a1, x2, a2, p1, p2, outA)
		y := mixPremul(y1, a1, y2, a2, p1, p2, outA)
		z := mixPremul(z1, a1, z2, a2, p1, p2, outA)
		r, g, bl, ok := colorSpaceToSRGB("xyz-d50", x, y, z)
		if !ok {
			return Color{}, false
		}
		return Color{R: clampByte(r * 255.0), G: clampByte(g * 255.0), B: clampByte(bl * 255.0), A: finalAlpha}, true

	default:
		fc1 := floatColor{space: "srgb", v: [3]float64{float64(c1.R) / 255, float64(c1.G) / 255, float64(c1.B) / 255}, a: a1}
		fc2 := floatColor{space: "srgb", v: [3]float64{float64(c2.R) / 255, float64(c2.G) / 255, float64(c2.B) / 255}, a: a2}
		conv1, ok1 := convertFloatColor(fc1, space)
		conv2, ok2 := convertFloatColor(fc2, space)
		if !ok1 || !ok2 {
			return Color{}, false
		}
		mixed := floatColor{space: space}
		for i := 0; i < 3; i++ {
			mixed.v[i] = mixPremul(conv1.v[i], a1, conv2.v[i], a2, p1, p2, outA)
		}
		srgb, ok3 := floatColorToSRGB(mixed)
		if !ok3 {
			return Color{}, false
		}
		return Color{R: clampByte(srgb[0] * 255), G: clampByte(srgb[1] * 255), B: clampByte(srgb[2] * 255), A: finalAlpha}, true
	}
}

func mixPremul(v1, a1, v2, a2, p1, p2, outA float64) float64 {
	if a1 <= 1e-6 {
		return v2
	}
	if a2 <= 1e-6 {
		return v1
	}
	return (v1*a1*p1 + v2*a2*p2) / outA
}

func interpolateHue(h1, h2, p1, p2 float64, method string) float64 {
	if math.IsNaN(h1) && math.IsNaN(h2) {
		return math.NaN()
	}
	if math.IsNaN(h1) {
		h1 = h2
	}
	if math.IsNaN(h2) {
		h2 = h1
	}
	h1 = math.Mod(h1, 360)
	if h1 < 0 {
		h1 += 360
	}
	h2 = math.Mod(h2, 360)
	if h2 < 0 {
		h2 += 360
	}

	switch method {
	case "longer":
		diff := h2 - h1
		if 0 < diff && diff < 180 {
			h1 += 360
		} else if -180 < diff && diff <= 0 {
			h2 += 360
		}
	case "increasing":
		if h2 < h1 {
			h2 += 360
		}
	case "decreasing":
		if h1 < h2 {
			h1 += 360
		}
	default:
		diff := h2 - h1
		if diff > 180 {
			h1 += 360
		} else if diff < -180 {
			h2 += 360
		}
	}

	res := h1*p1 + h2*p2
	res = math.Mod(res, 360)
	if res < 0 {
		res += 360
	}
	return res
}

func srgbToXYZD65(c Color) (float64, float64, float64) {
	lr := srgbDecode(float64(c.R) / 255.0)
	lg := srgbDecode(float64(c.G) / 255.0)
	lb := srgbDecode(float64(c.B) / 255.0)
	return linearSRGBToXYZD65(lr, lg, lb)
}

func linearSRGBToXYZD65(r, g, b float64) (float64, float64, float64) {
	return 0.41239079926595934*r + 0.357584339383878*g + 0.1804807884018343*b,
		0.21263900587151027*r + 0.715168678767756*g + 0.07219231536073371*b,
		0.01933081871559182*r + 0.1191947797946259*g + 0.9505321522496607*b
}

func srgbToXYZD50(c Color) (float64, float64, float64) {
	x, y, z := srgbToXYZD65(c)
	return bradfordD65ToD50(x, y, z)
}

func bradfordD65ToD50(x, y, z float64) (float64, float64, float64) {
	return 1.047929792544997*x + 0.02294687060160961*y - 0.05019226628920524*z,
		0.02962780877005578*x + 0.9904344267538802*y - 0.01707379906341881*z,
		-0.009243040646204513*x + 0.01505519149029814*y + 0.7518742814281371*z
}

func srgbToOklab(c Color) (float64, float64, float64) {
	lr := srgbDecode(float64(c.R) / 255.0)
	lg := srgbDecode(float64(c.G) / 255.0)
	lb := srgbDecode(float64(c.B) / 255.0)

	l := 0.4122214708*lr + 0.5363325363*lg + 0.0514459929*lb
	m := 0.2119034982*lr + 0.6806995451*lg + 0.1073969566*lb
	s := 0.0883024619*lr + 0.2817188376*lg + 0.6299787005*lb

	l_ := math.Cbrt(l)
	m_ := math.Cbrt(m)
	s_ := math.Cbrt(s)

	L := 0.21045426827458127*l_ + 0.7936177747300267*m_ - 0.0040720430046080345*s_
	a := 1.977998532388508*l_ - 2.428592241936286*m_ + 0.45059370954777794*s_
	b := 0.025904042487658187*l_ + 0.7827717124269178*m_ - 0.808675754914576*s_
	return L, a, b
}

func srgbToOklch(c Color) (float64, float64, float64) {
	L, a, b := srgbToOklab(c)
	C := math.Hypot(a, b)
	h := math.Atan2(b, a) * 180.0 / math.Pi
	if h < 0 {
		h += 360.0
	}
	if C < 1e-5 {
		h = math.NaN()
	}
	return L, C, h
}

func srgbToLab(c Color) (float64, float64, float64) {
	x, y, z := srgbToXYZD50(c)
	const d50x, d50z = 0.9642956764295677, 0.8251046025104602
	fx := labF(x / d50x)
	fy := labF(y)
	fz := labF(z / d50z)
	L := 116.0*fy - 16.0
	a := 500.0 * (fx - fy)
	b := 200.0 * (fy - fz)
	return L, a, b
}

func labF(t float64) float64 {
	const delta = 6.0 / 29.0
	if t > delta*delta*delta {
		return math.Cbrt(t)
	}
	return t/(3.0*delta*delta) + 4.0/29.0
}

func srgbToLch(c Color) (float64, float64, float64) {
	L, a, b := srgbToLab(c)
	C := math.Hypot(a, b)
	h := math.Atan2(b, a) * 180.0 / math.Pi
	if h < 0 {
		h += 360.0
	}
	if C < 1e-5 {
		h = math.NaN()
	}
	return L, C, h
}

func rgbToHSL(r8, g8, b8 uint8) (float64, float64, float64) {
	r := float64(r8) / 255.0
	g := float64(g8) / 255.0
	b := float64(b8) / 255.0
	max := math.Max(r, math.Max(g, b))
	min := math.Min(r, math.Min(g, b))
	l := (max + min) / 2.0
	if max == min {
		return math.NaN(), 0, l
	}
	d := max - min
	var s float64
	if l > 0.5 {
		s = d / (2.0 - max - min)
	} else {
		s = d / (max + min)
	}
	var h float64
	switch max {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6.0
		}
	case g:
		h = (b-r)/d + 2.0
	case b:
		h = (r-g)/d + 4.0
	}
	h *= 60.0
	return h, s, l
}

func srgbToHWB(c Color) (float64, float64, float64) {
	h, _, _ := rgbToHSL(c.R, c.G, c.B)
	w := math.Min(float64(c.R), math.Min(float64(c.G), float64(c.B))) / 255.0
	b := 1.0 - math.Max(float64(c.R), math.Max(float64(c.G), float64(c.B)))/255.0
	return h, w, b
}

func srgbToDisplayP3(c Color) (float64, float64, float64) {
	x, y, z := srgbToXYZD65(c)
	lr := 2.493496911941425*x - 0.9313836179191239*y - 0.40271078445071684*z
	lg := -0.8294889695615747*x + 1.7626640603183463*y + 0.02362468584294362*z
	lb := 0.03584583024378447*x - 0.07617238926804182*y + 0.9568845240076872*z
	return clip01(srgbEncode(lr)), clip01(srgbEncode(lg)), clip01(srgbEncode(lb))
}

func isRelativeColor(body string) bool {
	trim := strings.TrimSpace(body)
	lower := strings.ToLower(trim)
	return strings.HasPrefix(lower, "from ") || strings.HasPrefix(lower, "from\t")
}

type relativeTokenKind int

const (
	relativeNumber relativeTokenKind = iota
	relativePercent
	relativeAngle
)

func validateRelativeColorChannels(fn string, chanExprs []string, alphaExpr string, hasAlpha bool) bool {
	space := ""
	if fn == "color" {
		if len(chanExprs) != 4 {
			return false
		}
		space = strings.ToLower(strings.TrimSpace(chanExprs[0]))
		chanExprs = chanExprs[1:]
	} else if len(chanExprs) != 3 {
		return false
	}
	keywords, ok := relativeChannelKeywords(fn, space)
	if !ok {
		return false
	}
	for i, expr := range chanExprs {
		allowAngle := relativeChannelAllowsAngle(fn, i)
		allowPercent := !allowAngle
		if !validateRelativeChannelExpr(expr, keywords, allowPercent, allowAngle) {
			return false
		}
	}
	if hasAlpha {
		return validateRelativeChannelExpr(alphaExpr, keywords, true, false)
	}
	return true
}

func relativeChannelKeywords(fn, space string) (map[string]bool, bool) {
	switch fn {
	case "rgb", "rgba":
		return map[string]bool{"r": true, "g": true, "b": true, "alpha": true}, true
	case "hsl", "hsla":
		return map[string]bool{"h": true, "s": true, "l": true, "alpha": true}, true
	case "hwb":
		return map[string]bool{"h": true, "w": true, "b": true, "alpha": true}, true
	case "lab", "oklab":
		return map[string]bool{"l": true, "a": true, "b": true, "alpha": true}, true
	case "lch", "oklch":
		return map[string]bool{"l": true, "c": true, "h": true, "alpha": true}, true
	case "color":
		switch space {
		case "srgb", "srgb-linear", "display-p3", "display-p3-linear", "a98-rgb", "prophoto-rgb", "rec2020":
			return map[string]bool{"r": true, "g": true, "b": true, "alpha": true}, true
		case "xyz", "xyz-d50", "xyz-d65":
			return map[string]bool{"x": true, "y": true, "z": true, "alpha": true}, true
		}
	}
	return nil, false
}

func relativeChannelAllowsAngle(fn string, index int) bool {
	switch fn {
	case "hsl", "hsla", "hwb":
		return index == 0
	case "lch", "oklch":
		return index == 2
	}
	return false
}

func validateRelativeChannelExpr(expr string, keywords map[string]bool, allowPercent, allowAngle bool) bool {
	kind, ok := relativeTokenKindOf(expr, keywords)
	if !ok {
		return false
	}
	switch kind {
	case relativePercent:
		return allowPercent
	case relativeAngle:
		return allowAngle
	}
	return true
}

func relativeTokenKindOf(expr string, keywords map[string]bool) (relativeTokenKind, bool) {
	expr = strings.TrimSpace(expr)
	lower := strings.ToLower(expr)
	if lower == "none" || keywords[lower] {
		return relativeNumber, true
	}
	if lower == "sibling-index()" || lower == "sibling-count()" {
		return relativeNumber, true
	}
	if strings.HasSuffix(lower, "%") {
		if _, err := strconv.ParseFloat(strings.TrimSuffix(lower, "%"), 64); err == nil {
			return relativePercent, true
		}
		return relativeNumber, false
	}
	for _, unit := range []string{"deg", "grad", "rad", "turn"} {
		if strings.HasSuffix(lower, unit) {
			if _, err := strconv.ParseFloat(strings.TrimSuffix(lower, unit), 64); err == nil {
				return relativeAngle, true
			}
			return relativeNumber, false
		}
	}
	if _, err := strconv.ParseFloat(lower, 64); err == nil {
		return relativeNumber, true
	}
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(lower, ")") {
		return relativeCalcKind(lower[5:len(lower)-1], keywords)
	}
	if isRelativeMathFuncExpr(lower) {
		return relativeCalcKind(lower, keywords)
	}
	return relativeNumber, false
}

func isRelativeMathFuncExpr(lower string) bool {
	for _, fn := range []string{"pow(", "sqrt(", "hypot(", "log(", "exp(", "sin(", "cos(", "tan(", "asin(", "acos(", "atan(", "atan2(", "abs(", "sign(", "min(", "max(", "clamp("} {
		if strings.HasPrefix(lower, fn) {
			return true
		}
	}
	return false
}

type relativeKindParser struct {
	tokens   []string
	pos      int
	keywords map[string]bool
}

func relativeCalcKind(s string, keywords map[string]bool) (relativeTokenKind, bool) {
	tokens := tokenizeCalc(s)
	if len(tokens) == 0 {
		return relativeNumber, false
	}
	p := &relativeKindParser{tokens: tokens, keywords: keywords}
	kind, ok := p.parseExpr()
	if !ok || p.pos != len(p.tokens) {
		return relativeNumber, false
	}
	return kind, true
}

func (p *relativeKindParser) parseExpr() (relativeTokenKind, bool) {
	left, ok := p.parseTerm()
	if !ok {
		return relativeNumber, false
	}
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "+" && op != "-" {
			break
		}
		p.pos++
		right, ok := p.parseTerm()
		if !ok || left != right {
			return relativeNumber, false
		}
	}
	return left, true
}

func (p *relativeKindParser) parseTerm() (relativeTokenKind, bool) {
	left, ok := p.parseFactor()
	if !ok {
		return relativeNumber, false
	}
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "*" && op != "/" {
			break
		}
		p.pos++
		right, ok := p.parseFactor()
		if !ok {
			return relativeNumber, false
		}
		if op == "*" {
			switch {
			case left == relativeNumber:
				left = right
			case right == relativeNumber:
			default:
				return relativeNumber, false
			}
		} else {
			switch {
			case right == relativeNumber:
			case left == right:
				left = relativeNumber
			default:
				return relativeNumber, false
			}
		}
	}
	return left, true
}

func (p *relativeKindParser) parseFactor() (relativeTokenKind, bool) {
	if p.pos >= len(p.tokens) {
		return relativeNumber, false
	}
	tok := p.tokens[p.pos]
	p.pos++
	if tok == "(" {
		kind, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return relativeNumber, false
		}
		p.pos++
		return kind, true
	}
	if tok == "-" || tok == "+" {
		return p.parseFactor()
	}
	lower := strings.ToLower(tok)
	if p.keywords[lower] {
		return relativeNumber, true
	}
	if lower == "pi" || lower == "e" || lower == "infinity" || lower == "nan" {
		return relativeNumber, true
	}
	if lower == "calc" && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		kind, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return relativeNumber, false
		}
		p.pos++
		return kind, true
	}
	if (lower == "clamp" || lower == "min" || lower == "max") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		for {
			if _, ok := p.parseExpr(); !ok {
				return relativeNumber, false
			}
			if p.pos < len(p.tokens) && p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return relativeNumber, false
		}
		p.pos++
		return relativeNumber, true
	}
	if (lower == "pow" || lower == "hypot" || lower == "atan2" || lower == "sqrt" || lower == "exp" || lower == "log") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		firstKind := relativeNumber
		first := true
		for {
			kind, ok := p.parseExpr()
			if !ok {
				return relativeNumber, false
			}
			if first {
				firstKind = kind
				first = false
			}
			if p.pos < len(p.tokens) && p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return relativeNumber, false
		}
		p.pos++
		if lower == "pow" {
			return firstKind, true
		}
		return relativeNumber, true
	}
	if (lower == "sin" || lower == "cos" || lower == "tan" || lower == "asin" || lower == "acos" || lower == "atan" || lower == "sign" || lower == "abs" || lower == "sinh" || lower == "cosh" || lower == "tanh") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		if _, ok := p.parseExpr(); !ok {
			return relativeNumber, false
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return relativeNumber, false
		}
		p.pos++
		return relativeNumber, true
	}
	if lower == "sibling-index" || lower == "sibling-count" {
		if p.pos+1 < len(p.tokens) && p.tokens[p.pos] == "(" && p.tokens[p.pos+1] == ")" {
			p.pos += 2
			return relativeNumber, true
		}
		return relativeNumber, false
	}
	if strings.HasSuffix(lower, "%") {
		if _, err := strconv.ParseFloat(strings.TrimSuffix(lower, "%"), 64); err == nil {
			return relativePercent, true
		}
		return relativeNumber, false
	}
	for _, unit := range []string{"deg", "grad", "rad", "turn"} {
		if strings.HasSuffix(lower, unit) {
			if _, err := strconv.ParseFloat(strings.TrimSuffix(lower, unit), 64); err == nil {
				return relativeAngle, true
			}
			return relativeNumber, false
		}
	}
	if _, err := strconv.ParseFloat(lower, 64); err == nil {
		return relativeNumber, true
	}
	return relativeNumber, false
}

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

type calcParser struct {
	tokens   []string
	pos      int
	vars     map[string]float64
	pctScale float64
}

func (p *calcParser) parseExpr() (float64, bool) {
	v, ok := p.parseTerm()
	if !ok {
		return 0, false
	}
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "+" && op != "-" {
			break
		}
		p.pos++
		rhs, ok := p.parseTerm()
		if !ok {
			return 0, false
		}
		if op == "+" {
			v += rhs
		} else {
			v -= rhs
		}
	}
	return v, true
}

func (p *calcParser) parseTerm() (float64, bool) {
	v, ok := p.parseFactor()
	if !ok {
		return 0, false
	}
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "*" && op != "/" {
			break
		}
		p.pos++
		rhs, ok := p.parseFactor()
		if !ok {
			return 0, false
		}
		if op == "*" {
			v *= rhs
		} else {
			if rhs == 0 {
				return 0, false
			}
			v /= rhs
		}
	}
	return v, true
}

func (p *calcParser) parseFactor() (float64, bool) {
	if p.pos >= len(p.tokens) {
		return 0, false
	}
	tok := p.tokens[p.pos]
	p.pos++

	if tok == "(" {
		v, ok := p.parseExpr()
		if !ok {
			return 0, false
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		return v, true
	}
	if tok == "-" {
		v, ok := p.parseFactor()
		return -v, ok
	}
	if tok == "+" {
		return p.parseFactor()
	}

	lower := strings.ToLower(tok)
	if v, ok := p.vars[lower]; ok {
		return v, true
	}
	if lower == "pi" {
		return math.Pi, true
	}
	if lower == "e" {
		return math.E, true
	}
	if (lower == "clamp" || lower == "min" || lower == "max") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		var vals []float64
		for {
			v, ok := p.parseExpr()
			if !ok {
				return 0, false
			}
			vals = append(vals, v)
			if p.pos < len(p.tokens) && p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		switch lower {
		case "clamp":
			if len(vals) != 3 {
				return 0, false
			}
			return math.Max(vals[0], math.Min(vals[1], vals[2])), true
		case "min":
			m := vals[0]
			for _, v := range vals[1:] {
				m = math.Min(m, v)
			}
			return m, true
		default:
			m := vals[0]
			for _, v := range vals[1:] {
				m = math.Max(m, v)
			}
			return m, true
		}
	}
	if (lower == "sin" || lower == "cos" || lower == "tan" || lower == "asin" || lower == "acos" || lower == "atan") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		v, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		switch lower {
		case "sin":
			return math.Sin(v), true
		case "cos":
			return math.Cos(v), true
		case "tan":
			return math.Tan(v), true
		case "asin":
			return math.Asin(v), true
		case "acos":
			return math.Acos(v), true
		default:
			return math.Atan(v), true
		}
	}
	if lower == "calc" && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		v, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		return v, true
	}
	if (lower == "pow" || lower == "hypot" || lower == "atan2") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		var vals []float64
		for {
			v, ok := p.parseExpr()
			if !ok {
				return 0, false
			}
			vals = append(vals, v)
			if p.pos < len(p.tokens) && p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		switch lower {
		case "pow":
			if len(vals) != 2 {
				return 0, false
			}
			return math.Pow(vals[0], vals[1]), true
		case "hypot":
			sum := 0.0
			for _, v := range vals {
				sum += v * v
			}
			return math.Sqrt(sum), true
		default:
			if len(vals) != 2 {
				return 0, false
			}
			return math.Atan2(vals[0], vals[1]), true
		}
	}
	if (lower == "sqrt" || lower == "exp" || lower == "log") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		var vals []float64
		for {
			v, ok := p.parseExpr()
			if !ok {
				return 0, false
			}
			vals = append(vals, v)
			if p.pos < len(p.tokens) && p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		switch lower {
		case "sqrt":
			if len(vals) != 1 {
				return 0, false
			}
			return math.Sqrt(vals[0]), true
		case "exp":
			if len(vals) != 1 {
				return 0, false
			}
			return math.Exp(vals[0]), true
		default:
			if len(vals) == 1 {
				return math.Log(vals[0]), true
			}
			if len(vals) == 2 {
				return math.Log(vals[0]) / math.Log(vals[1]), true
			}
			return 0, false
		}
	}
	if lower == "abs" && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		v, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		return math.Abs(v), true
	}
	if lower == "sign" && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		v, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		if v > 0 {
			return 1, true
		}
		if v < 0 {
			return -1, true
		}
		return 0, true
	}
	if lower == "sibling-index" || lower == "sibling-count" {
		if p.pos+1 < len(p.tokens) && p.tokens[p.pos] == "(" && p.tokens[p.pos+1] == ")" {
			p.pos += 2
			return 1, true
		}
		return 0, false
	}

	clean := tok
	pctScale := 1.0
	if p.pctScale != 0 {
		pctScale = p.pctScale
	}
	if strings.HasSuffix(clean, "%") {
		clean = strings.TrimSuffix(clean, "%")
		f, err := strconv.ParseFloat(clean, 64)
		if err == nil {
			return f * pctScale, true
		}
		return 0, false
	}
	lowerClean := strings.ToLower(clean)
	for _, unit := range []string{"turn", "grad", "rad", "deg"} {
		if strings.HasSuffix(lowerClean, unit) {
			fu, erru := strconv.ParseFloat(strings.TrimSuffix(lowerClean, unit), 64)
			if erru != nil {
				return 0, false
			}
			switch unit {
			case "turn":
				return fu * 2 * math.Pi, true
			case "rad":
				return fu, true
			case "grad":
				return fu * math.Pi / 200, true
			default:
				return fu * math.Pi / 180, true
			}
		}
	}
	f, err := strconv.ParseFloat(clean, 64)
	if err == nil {
		return f, true
	}
	end := len(clean)
	for end > 0 {
		c := clean[end-1]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			end--
			continue
		}
		break
	}
	if end < len(clean) && end > 0 {
		if f, err := strconv.ParseFloat(clean[:end], 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

func splitTokensOutsideParens(s string) []string {
	var tokens []string
	depth := 0
	start := -1
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case '(':
			depth++
			if start == -1 {
				start = i
			}
		case ')':
			depth--
		case ' ', '\t':
			if depth == 0 && start != -1 {
				tokens = append(tokens, strings.TrimSpace(s[start:i]))
				start = -1
			}
		default:
			if start == -1 {
				start = i
			}
		}
	}
	if start != -1 {
		tokens = append(tokens, strings.TrimSpace(s[start:]))
	}
	return tokens
}

func parseLightDark(body, colorScheme string) (Color, bool) {
	parts := splitArgs(body)
	if len(parts) != 2 {
		return Color{}, false
	}
	choice := strings.TrimSpace(parts[0])
	if strings.EqualFold(strings.TrimSpace(colorScheme), "dark") {
		choice = strings.TrimSpace(parts[1])
	}
	return ParseColorWithScheme(choice, colorScheme)
}

func ParseColorLayers(s string, current Color, colorScheme string) (Color, bool) {
	body, ok := colorFunctionArgs(strings.TrimSpace(s), "color-layers")
	if !ok {
		return Color{}, false
	}
	args := splitArgs(body)
	if len(args) == 0 {
		return Color{}, false
	}
	start := 0
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "normal":
		start = 1
	case "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn",
		"hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity":
		return Color{}, false
	}
	if start >= len(args) {
		return Color{}, false
	}
	layers := make([]Color, 0, len(args)-start)
	for _, arg := range args[start:] {
		layer := strings.TrimSpace(arg)
		if layer == "" {
			return Color{}, false
		}
		var c Color
		var ok bool
		if strings.EqualFold(layer, "currentcolor") {
			c, ok = current, true
		} else {
			c, ok = ParseColorWithScheme(layer, colorScheme)
		}
		if !ok {
			return Color{}, false
		}
		layers = append(layers, c)
	}
	out := layers[len(layers)-1]
	for i := len(layers) - 2; i >= 0; i-- {
		out = compositeColorOver(layers[i], out)
	}
	return out, true
}

func compositeColorOver(src, dst Color) Color {
	sa := float64(src.A) / 255
	da := float64(dst.A) / 255
	oa := sa + da*(1-sa)
	if oa <= 0 {
		return Color{}
	}
	channel := func(s, d uint8) uint8 {
		return clampByte((float64(s)*sa + float64(d)*da*(1-sa)) / oa)
	}
	return Color{
		R: channel(src.R, dst.R),
		G: channel(src.G, dst.G),
		B: channel(src.B, dst.B),
		A: clampByte(oa * 255),
	}
}
