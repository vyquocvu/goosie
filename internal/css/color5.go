package css

import "math"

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
