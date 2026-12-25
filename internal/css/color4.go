package css

import (
	"math"
	"strings"
)

func parseColor4Like(fn, body string) (Color, bool) {
	vals, alpha, hasAlpha, ok := colorComponents(body)
	if !ok {
		return Color{}, false
	}
	a := alphaComponent(alpha, hasAlpha)
	var r, g, b float64
	switch strings.ToLower(fn) {
	case "hwb":
		if len(vals) != 3 {
			return Color{}, false
		}
		rr, gg, bb := hwbToRGB(parseHueAngle(vals[0]), parsePercent(vals[1]), parsePercent(vals[2]))
		r, g, b = float64(rr)/255, float64(gg)/255, float64(bb)/255
	case "lab":
		if len(vals) != 3 {
			return Color{}, false
		}
		l := parseLabLightness(vals[0])
		if l <= 0 {
			return Color{A: a}, true
		}
		if l >= 100 {
			return Color{R: 255, G: 255, B: 255, A: a}, true
		}
		r, g, b = labToSRGB(l, parseColor4Channel(vals[1], 125), parseColor4Channel(vals[2], 125))
	case "lch":
		if len(vals) != 3 {
			return Color{}, false
		}
		l := parseLabLightness(vals[0])
		if l <= 0 {
			return Color{A: a}, true
		}
		if l >= 100 {
			return Color{R: 255, G: 255, B: 255, A: a}, true
		}
		r, g, b = lchToSRGB(l, parseColor4Channel(vals[1], 150), parseHueAngle(vals[2]))
	case "oklab":
		if len(vals) != 3 {
			return Color{}, false
		}
		l := parseOKLightness(vals[0])
		if l <= 0 {
			return Color{A: a}, true
		}
		if l >= 1 {
			return Color{R: 255, G: 255, B: 255, A: a}, true
		}
		r, g, b = oklabToSRGB(l, parseColor4Channel(vals[1], 0.4), parseColor4Channel(vals[2], 0.4))
	case "oklch":
		if len(vals) != 3 {
			return Color{}, false
		}
		l := parseOKLightness(vals[0])
		if l <= 0 {
			return Color{A: a}, true
		}
		if l >= 1 {
			return Color{R: 255, G: 255, B: 255, A: a}, true
		}
		r, g, b = oklchToSRGB(l, parseColor4Channel(vals[1], 0.4), parseHueAngle(vals[2]))
	default:
		return Color{}, false
	}
	return Color{R: clampByte(r * 255), G: clampByte(g * 255), B: clampByte(b * 255), A: a}, true
}

func parseColor4Channel(s string, percentScale float64) float64 {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "none" {
		return 0
	}
	if strings.HasSuffix(s, "%") {
		return parseFloat(strings.TrimSuffix(s, "%")) * percentScale / 100
	}
	return parseFloat(s)
}

func parseColorFunc(body string) (Color, bool) {
	main, alpha, hasAlpha := splitColorAlpha(body)
	if hasDepth0Comma(main) {
		return Color{}, false
	}
	parts := splitColorFields(main)
	if hasAlpha && len(splitColorFields(alpha)) != 1 {
		return Color{}, false
	}
	if hasAlpha && !validAlphaToken(alpha) {
		return Color{}, false
	}
	if len(parts) != 4 {
		return Color{}, false
	}
	space, c1, c2, c3 := strings.ToLower(parts[0]), parts[1], parts[2], parts[3]
	a := alphaComponent(alpha, hasAlpha)
	num := func(s string) (float64, bool) {
		s = strings.TrimSpace(s)
		if strings.EqualFold(s, "none") {
			return 0, true
		}
		if v, ok := evalColorFuncToken(s); ok {
			if tokenIsPercent(s) {
				return v / 100, true
			}
			return v, true
		}
		if isColorFuncToken(s) {
			return 0, true
		}
		if strings.HasSuffix(s, "%") {
			f, ok := parseFloat64(strings.TrimSuffix(s, "%"))
			if !ok {
				return 0, false
			}
			return f / 100, true
		}
		return parseFloat64(s)
	}
	v1, ok1 := num(c1)
	v2, ok2 := num(c2)
	v3, ok3 := num(c3)
	if !ok1 || !ok2 || !ok3 {
		return Color{}, false
	}
	r, g, b, ok := colorSpaceToSRGB(space, v1, v2, v3)
	if !ok {
		return Color{}, false
	}
	return Color{R: clampByte(r * 255), G: clampByte(g * 255), B: clampByte(b * 255), A: a}, true
}

func parseLabLightness(s string) float64 {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "none" {
		return 0
	}
	if strings.HasSuffix(s, "%") {
		return parseFloat(s[:len(s)-1])
	}
	return parseFloat(s)
}

func parseOKLightness(s string) float64 {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "none" {
		return 0
	}
	if strings.HasSuffix(s, "%") {
		return parseFloat(s[:len(s)-1]) / 100
	}
	return parseFloat(s)
}

func srgbEncode(linear float64) float64 {
	if linear <= 0.0031308 {
		return 12.92 * linear
	}
	return 1.055*math.Pow(linear, 1/2.4) - 0.055
}

func srgbDecode(encoded float64) float64 {
	if encoded <= 0.04045 {
		return encoded / 12.92
	}
	return math.Pow((encoded+0.055)/1.055, 2.4)
}

func xyzD65ToLinearSRGB(x, y, z float64) (float64, float64, float64) {
	return 3.2409699419045217*x - 1.5373831775700935*y - 0.49861076029300333*z,
		-0.9692436362808796*x + 1.8759675015077202*y + 0.04155505740717559*z,
		0.055630079696993656*x - 0.20397695888897652*y + 1.0569715142428786*z
}

func bradfordD50ToD65(x, y, z float64) (float64, float64, float64) {
	return 0.955473421488075*x - 0.0230984549487646*y + 0.06325924320057069*z,
		-0.02836970933386368*x + 1.009995398081304*y + 0.02104144119191732*z,
		0.01231401486448198*x - 0.02050764929889895*y + 1.330365926242124*z
}

func clip01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func hwbToRGB(hueDeg, w, b float64) (uint8, uint8, uint8) {
	r, g, bl := hslToRGBFloat(hueDeg, 1, 0.5)
	if w+b >= 1 {
		gray := w / (w + b)
		v := clampByte(gray*255 + 1e-4)
		return v, v, v
	}
	r = r*(1-w-b) + w
	g = g*(1-w-b) + w
	bl = bl*(1-w-b) + w
	return clampByte(r*255 + 1e-4), clampByte(g*255 + 1e-4), clampByte(bl*255 + 1e-4)
}

func labToSRGB(l, a, b float64) (float64, float64, float64) {
	fy := (l + 16) / 116
	fx := fy + a/500
	fz := fy - b/200
	const d50x, d50z = 0.9642956764295677, 0.8251046025104602
	x := d50x * labFInv(fx)
	y := labFInv(fy)
	z := d50z * labFInv(fz)
	x, y, z = bradfordD50ToD65(x, y, z)
	lr, lg, lb := xyzD65ToLinearSRGB(x, y, z)
	return clip01(srgbEncode(lr)), clip01(srgbEncode(lg)), clip01(srgbEncode(lb))
}

func labFInv(t float64) float64 {
	if t > 6.0/29.0 {
		return t * t * t
	}
	return 3 * 6.0 / 29.0 * 6.0 / 29.0 * (t - 4.0/29.0)
}

func lchToSRGB(l, c, hueDeg float64) (float64, float64, float64) {
	rad := hueDeg * math.Pi / 180
	return labToSRGB(l, c*math.Cos(rad), c*math.Sin(rad))
}

func oklabToSRGB(l, a, b float64) (float64, float64, float64) {
	l_ := l + 0.3963377774*a + 0.2158037573*b
	m_ := l - 0.1055613458*a - 0.0638541728*b
	s_ := l - 0.0894841775*a - 1.2914855480*b
	l, m, s := l_*l_*l_, m_*m_*m_, s_*s_*s_
	lr := 4.0767416621*l - 3.3077115913*m + 0.2309699292*s
	lg := -1.2684380046*l + 2.6097574011*m - 0.3413193965*s
	lb := -0.0041960863*l - 0.7034186147*m + 1.7076147010*s
	return clip01(srgbEncode(lr)), clip01(srgbEncode(lg)), clip01(srgbEncode(lb))
}

func oklchToSRGB(l, c, hueDeg float64) (float64, float64, float64) {
	rad := hueDeg * math.Pi / 180
	return oklabToSRGB(l, c*math.Cos(rad), c*math.Sin(rad))
}

func colorSpaceToSRGB(space string, c1, c2, c3 float64) (float64, float64, float64, bool) {
	var x, y, z float64
	switch space {
	case "srgb":
		return clip01(c1), clip01(c2), clip01(c3), true
	case "srgb-linear":
		return clip01(srgbEncode(c1)), clip01(srgbEncode(c2)), clip01(srgbEncode(c3)), true
	case "display-p3":
		r, g, b := srgbDecode(clip01(c1)), srgbDecode(clip01(c2)), srgbDecode(clip01(c3))
		x = 0.4865709486482161*r + 0.26566769316909306*g + 0.19821728523436247*b
		y = 0.22897456406974875*r + 0.6917385218365063*g + 0.07928691409374498*b
		z = 0.0000000*r + 0.04511338185890263*g + 1.0439443689009757*b
	case "display-p3-linear":
		x = 0.4865709486482161*c1 + 0.26566769316909306*c2 + 0.19821728523436247*c3
		y = 0.22897456406974875*c1 + 0.6917385218365063*c2 + 0.07928691409374498*c3
		z = 0.0000000*c1 + 0.04511338185890263*c2 + 1.0439443689009757*c3
	case "a98-rgb":
		r, g, b := math.Pow(clip01(c1), 563.0/256.0), math.Pow(clip01(c2), 563.0/256.0), math.Pow(clip01(c3), 563.0/256.0)
		x = 0.5766690*r + 0.1855580*g + 0.1882289*b
		y = 0.2973450*r + 0.6273636*g + 0.0752913*b
		z = 0.0270313*r + 0.0706892*g + 0.9911085*b
	case "prophoto-rgb":
		r, g, b := prophotoDecode(c1), prophotoDecode(c2), prophotoDecode(c3)
		x = 0.7976749*r + 0.1351917*g + 0.0313534*b
		y = 0.2880402*r + 0.7118741*g + 0.0000857*b
		z = 0.0000000*r + 0.0000000*g + 0.8252100*b
		x, y, z = bradfordD50ToD65(x, y, z)
	case "rec2020":
		r, g, b := rec2020Decode(c1), rec2020Decode(c2), rec2020Decode(c3)
		x = 0.6369580*r + 0.1446170*g + 0.1688809*b
		y = 0.2627000*r + 0.6779980*g + 0.0593020*b
		z = 0.0000000*r + 0.0280730*g + 1.0609850*b
	case "xyz", "xyz-d65":
		x, y, z = c1, c2, c3
	case "xyz-d50":
		x, y, z = bradfordD50ToD65(c1, c2, c3)
	default:
		return 0, 0, 0, false
	}
	lr, lg, lb := xyzD65ToLinearSRGB(x, y, z)
	return clip01(srgbEncode(lr)), clip01(srgbEncode(lg)), clip01(srgbEncode(lb)), true
}

func prophotoDecode(v float64) float64 {
	v = clip01(v)
	if v < 16.0/512.0 {
		return v / 16
	}
	return math.Pow(v, 1.8)
}

func rec2020Decode(v float64) float64 {
	v = clip01(v)
	if v < 0.08145 {
		return v / 4.5
	}
	return math.Pow((v+0.099296)/1.099296, 1/0.45)
}
