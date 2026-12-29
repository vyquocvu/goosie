package css

import (
	"math"
	"strings"
)

type floatColor struct {
	space    string
	v        [3]float64
	a        float64
	missing  [3]bool
	aMissing bool
}

func normalizeColorSpace(space string) string {
	space = strings.ToLower(strings.TrimSpace(space))
	if space == "xyz" {
		return "xyz-d65"
	}
	return space
}

func isRGBColorSpace(space string) bool {
	switch space {
	case "srgb", "srgb-linear", "display-p3", "display-p3-linear", "a98-rgb", "prophoto-rgb", "rec2020":
		return true
	}
	return false
}

func isPolarColorSpace(space string) bool {
	switch space {
	case "hsl", "hwb", "lch", "oklch":
		return true
	}
	return false
}

func hueIndex(space string) int {
	switch space {
	case "hsl", "hwb":
		return 0
	case "lch", "oklch":
		return 2
	}
	return -1
}

func signedPow(v, p float64) float64 {
	if v >= 0 {
		return math.Pow(v, p)
	}
	return -math.Pow(-v, p)
}

func srgbDecodeU(v float64) float64 {
	if v < 0 {
		return -srgbDecodeU(-v)
	}
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func srgbEncodeU(linear float64) float64 {
	if linear < 0 {
		return -srgbEncodeU(-linear)
	}
	if linear <= 0.0031308 {
		return 12.92 * linear
	}
	return 1.055*math.Pow(linear, 1/2.4) - 0.055
}

func labToSRGBU(l, a, b float64) (float64, float64, float64) {
	fy := (l + 16) / 116
	fx := fy + a/500
	fz := fy - b/200
	const d50x, d50z = 0.9642956764295677, 0.8251046025104602
	x := d50x * labFInv(fx)
	y := labFInv(fy)
	z := d50z * labFInv(fz)
	x, y, z = bradfordD50ToD65(x, y, z)
	lr, lg, lb := xyzD65ToLinearSRGB(x, y, z)
	return srgbEncodeU(lr), srgbEncodeU(lg), srgbEncodeU(lb)
}

func oklabToSRGBU(l, a, b float64) (float64, float64, float64) {
	l_ := l + 0.3963377774*a + 0.2158037573*b
	m_ := l - 0.1055613458*a - 0.0638541728*b
	s_ := l - 0.0894841775*a - 1.2914855480*b
	l, m, s := l_*l_*l_, m_*m_*m_, s_*s_*s_
	lr := 4.0767416621*l - 3.3077115913*m + 0.2309699292*s
	lg := -1.2684380046*l + 2.6097574011*m - 0.3413193965*s
	lb := -0.0041960863*l - 0.7034186147*m + 1.7076147010*s
	return srgbEncodeU(lr), srgbEncodeU(lg), srgbEncodeU(lb)
}

func prophotoDecodeU(v float64) float64 {
	if v < 16.0/512.0 {
		return v / 16
	}
	return signedPow(v, 1.8)
}

func rec2020DecodeU(v float64) float64 {
	return signedPow(v, 2.4)
}

func predefinedToSRGBU(space string, c1, c2, c3 float64) (float64, float64, float64, bool) {
	var x, y, z float64
	switch space {
	case "srgb":
		return c1, c2, c3, true
	case "srgb-linear":
		return srgbEncodeU(c1), srgbEncodeU(c2), srgbEncodeU(c3), true
	case "display-p3":
		r, g, b := srgbDecodeU(c1), srgbDecodeU(c2), srgbDecodeU(c3)
		x = 0.4865709486482161*r + 0.26566769316909306*g + 0.19821728523436247*b
		y = 0.22897456406974875*r + 0.6917385218365063*g + 0.07928691409374498*b
		z = 0.0000000*r + 0.04511338185890263*g + 1.0439443689009757*b
	case "display-p3-linear":
		x = 0.4865709486482161*c1 + 0.26566769316909306*c2 + 0.19821728523436247*c3
		y = 0.22897456406974875*c1 + 0.6917385218365063*c2 + 0.07928691409374498*c3
		z = 0.0000000*c1 + 0.04511338185890263*c2 + 1.0439443689009757*c3
	case "a98-rgb":
		r, g, b := signedPow(c1, 563.0/256.0), signedPow(c2, 563.0/256.0), signedPow(c3, 563.0/256.0)
		x = 0.5766690*r + 0.1855580*g + 0.1882289*b
		y = 0.2973450*r + 0.6273636*g + 0.0752913*b
		z = 0.0270313*r + 0.0706892*g + 0.9911085*b
	case "prophoto-rgb":
		r, g, b := prophotoDecodeU(c1), prophotoDecodeU(c2), prophotoDecodeU(c3)
		x = 0.7976749*r + 0.1351917*g + 0.0313534*b
		y = 0.2880402*r + 0.7118741*g + 0.0000857*b
		z = 0.0000000*r + 0.0000000*g + 0.8252100*b
		x, y, z = bradfordD50ToD65(x, y, z)
	case "rec2020":
		r, g, b := rec2020DecodeU(c1), rec2020DecodeU(c2), rec2020DecodeU(c3)
		x = 0.6369580*r + 0.1446170*g + 0.1688809*b
		y = 0.2627000*r + 0.6779980*g + 0.0593020*b
		z = 0.0000000*r + 0.0280730*g + 1.0609850*b
	case "xyz-d65":
		x, y, z = c1, c2, c3
	case "xyz-d50":
		x, y, z = bradfordD50ToD65(c1, c2, c3)
	default:
		return 0, 0, 0, false
	}
	lr, lg, lb := xyzD65ToLinearSRGB(x, y, z)
	return srgbEncodeU(lr), srgbEncodeU(lg), srgbEncodeU(lb), true
}

func srgbToXYZd65U(r, g, b float64) (float64, float64, float64) {
	return linearSRGBToXYZD65(srgbDecodeU(r), srgbDecodeU(g), srgbDecodeU(b))
}

func xyzd65ToPredefinedU(space string, x, y, z float64) (float64, float64, float64, bool) {
	switch space {
	case "srgb":
		lr, lg, lb := xyzD65ToLinearSRGB(x, y, z)
		return srgbEncodeU(lr), srgbEncodeU(lg), srgbEncodeU(lb), true
	case "srgb-linear":
		lr, lg, lb := xyzD65ToLinearSRGB(x, y, z)
		return lr, lg, lb, true
	case "xyz-d65":
		return x, y, z, true
	case "xyz-d50":
		a1, a2, a3 := bradfordD65ToD50(x, y, z)
		return a1, a2, a3, true
	case "display-p3", "display-p3-linear":
		lr := 2.493496911941425*x - 0.9313836179191239*y - 0.40271078445071684*z
		lg := -0.8294889695615747*x + 1.7626640603183463*y + 0.02362468584294362*z
		lb := 0.03584583024378447*x - 0.07617238926804182*y + 0.9568845240076872*z
		if space == "display-p3-linear" {
			return lr, lg, lb, true
		}
		return srgbEncodeU(lr), srgbEncodeU(lg), srgbEncodeU(lb), true
	case "a98-rgb":
		lr := 2.041586392698668*x - 0.5649964284684881*y - 0.34481214252313325*z
		lg := -0.9692433766256783*x + 1.8759657802576128*y + 0.04156529003981612*z
		lb := 0.013447876435337182*x - 0.11839060231743165*y + 1.0154110305455992*z
		return signedPow(lr, 256.0/563.0), signedPow(lg, 256.0/563.0), signedPow(lb, 256.0/563.0), true
	case "prophoto-rgb":
		dx, dy, dz := bradfordD65ToD50(x, y, z)
		lr := 1.3459433669363314*dx - 0.2556075180707466*dy - 0.05111183237794368*dz
		lg := -0.5445988224617447*dx + 1.5081673018116568*dy + 0.020535105951705396*dz
		lb := 0.0000000*dx + 0.0000000*dy + 1.2118127506937628*dz
		enc := func(v float64) float64 {
			if v < 1.0/512.0 {
				return v * 16
			}
			return signedPow(v, 1.0/1.8)
		}
		return enc(lr), enc(lg), enc(lb), true
	case "rec2020":
		lr := 1.7166512*x - 0.3556708*y - 0.2533665*z
		lg := -0.6666844*x + 1.6164812*y + 0.0157686*z
		lb := 0.0176399*x - 0.0427700*y + 0.9421031*z
		enc := func(v float64) float64 {
			return signedPow(v, 1.0/2.4)
		}
		return enc(lr), enc(lg), enc(lb), true
	}
	return 0, 0, 0, false
}

func hslFromSRGBU(r, g, b float64) (h, s, l float64) {
	max := math.Max(r, math.Max(g, b))
	min := math.Min(r, math.Min(g, b))
	l = (max + min) / 2
	if max == min {
		return 0, 0, l
	}
	d := max - min
	if d < 1e-7 {
		return 0, 0, l
	}
	if l > 0.5 {
		s = d / (2 - max - min)
	} else {
		s = d / (max + min)
	}
	switch max {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if s < 0 {
		s = -s
		h += 180
		if h >= 360 {
			h -= 360
		}
	}
	return h, s, l
}

func hueFromSRGBU(r, g, b float64) float64 {
	max := math.Max(r, math.Max(g, b))
	min := math.Min(r, math.Min(g, b))
	d := max - min
	if d == 0 {
		return 0
	}
	var h float64
	switch max {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60
}

func floatColorToSRGB(fc floatColor) ([3]float64, bool) {
	switch fc.space {
	case "srgb":
		return fc.v, true
	case "srgb-linear":
		return [3]float64{srgbEncodeU(fc.v[0]), srgbEncodeU(fc.v[1]), srgbEncodeU(fc.v[2])}, true
	case "hsl":
		r, g, b := hslToRGBFloat(fc.v[0], fc.v[1], fc.v[2])
		return [3]float64{r, g, b}, true
	case "hwb":
		h, w, b := fc.v[0], fc.v[1], fc.v[2]
		if w+b >= 1 {
			gray := 0.0
			if w+b != 0 {
				gray = w / (w + b)
			}
			return [3]float64{gray, gray, gray}, true
		}
		r, g, bl := hslToRGBFloat(h, 1, 0.5)
		f := 1 - w - b
		return [3]float64{r*f + w, g*f + w, bl*f + w}, true
	case "lab":
		r, g, b := labToSRGBU(fc.v[0], fc.v[1], fc.v[2])
		return [3]float64{r, g, b}, true
	case "lch":
		rad := fc.v[2] * math.Pi / 180
		r, g, b := labToSRGBU(fc.v[0], fc.v[1]*math.Cos(rad), fc.v[1]*math.Sin(rad))
		return [3]float64{r, g, b}, true
	case "oklab":
		r, g, b := oklabToSRGBU(fc.v[0], fc.v[1], fc.v[2])
		return [3]float64{r, g, b}, true
	case "oklch":
		rad := fc.v[2] * math.Pi / 180
		r, g, b := oklabToSRGBU(fc.v[0], fc.v[1]*math.Cos(rad), fc.v[1]*math.Sin(rad))
		return [3]float64{r, g, b}, true
	default:
		r, g, b, ok := predefinedToSRGBU(fc.space, fc.v[0], fc.v[1], fc.v[2])
		return [3]float64{r, g, b}, ok
	}
}

func srgbFloatToLabU(r, g, b float64) (float64, float64, float64) {
	x, y, z := srgbToXYZd65U(r, g, b)
	x, y, z = bradfordD65ToD50(x, y, z)
	const d50x, d50z = 0.9642956764295677, 0.8251046025104602
	fx := labF(x / d50x)
	fy := labF(y)
	fz := labF(z / d50z)
	return 116*fy - 16, 500 * (fx - fy), 200 * (fy - fz)
}

func srgbFloatToOklabU(r, g, b float64) (float64, float64, float64) {
	lr, lg, lb := srgbDecodeU(r), srgbDecodeU(g), srgbDecodeU(b)
	l := 0.4122214708*lr + 0.5363325363*lg + 0.0514459929*lb
	m := 0.2119034982*lr + 0.6806995451*lg + 0.1073969566*lb
	s := 0.0883024619*lr + 0.2817188376*lg + 0.6299787005*lb
	l_ := math.Cbrt(l)
	m_ := math.Cbrt(m)
	s_ := math.Cbrt(s)
	return 0.21045426827458127*l_ + 0.7936177747300267*m_ - 0.0040720430046080345*s_,
		1.977998532388508*l_ - 2.428592241936286*m_ + 0.45059370954777794*s_,
		0.025904042487658187*l_ + 0.7827717124269178*m_ - 0.808675754914576*s_
}

func polarFromRect(L, a, b float64) (float64, float64, float64) {
	C := math.Hypot(a, b)
	h := math.Atan2(b, a) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return L, C, h
}

func srgbToFloatSpace(srgb [3]float64, target string) ([3]float64, bool) {
	r, g, b := srgb[0], srgb[1], srgb[2]
	switch target {
	case "srgb":
		return srgb, true
	case "hsl":
		h, s, l := hslFromSRGBU(r, g, b)
		return [3]float64{h, s, l}, true
	case "hwb":
		h := hueFromSRGBU(r, g, b)
		w := math.Min(r, math.Min(g, b))
		bl := 1 - math.Max(r, math.Max(g, b))
		return [3]float64{h, w, bl}, true
	case "lab":
		L, a, bv := srgbFloatToLabU(r, g, b)
		return [3]float64{L, a, bv}, true
	case "lch":
		L, a, bv := srgbFloatToLabU(r, g, b)
		L2, C, h := polarFromRect(L, a, bv)
		return [3]float64{L2, C, h}, true
	case "oklab":
		L, a, bv := srgbFloatToOklabU(r, g, b)
		return [3]float64{L, a, bv}, true
	case "oklch":
		L, a, bv := srgbFloatToOklabU(r, g, b)
		L2, C, h := polarFromRect(L, a, bv)
		return [3]float64{L2, C, h}, true
	default:
		x, y, z := srgbToXYZd65U(r, g, b)
		a1, a2, a3, ok := xyzd65ToPredefinedU(target, x, y, z)
		return [3]float64{a1, a2, a3}, ok
	}
}

func allMissing(m [3]bool) bool {
	return m[0] && m[1] && m[2]
}

func convertMissing(src floatColor, target string, vals [3]float64) [3]bool {
	var out [3]bool
	if allMissing(src.missing) {
		return [3]bool{true, true, true}
	}
	s := src.space
	m := src.missing
	switch {
	case s == target:
		out = m
	case (s == "lab" && target == "lch") || (s == "oklab" && target == "oklch"):
		out = [3]bool{m[0], m[1] && m[2], m[1] && m[2]}
	case (s == "lch" && target == "lab") || (s == "oklch" && target == "oklab"):
		both := m[1] && m[2]
		out = [3]bool{m[0], both, both}
	case (s == "lch" && target == "oklch") || (s == "oklch" && target == "lch"):
		out = [3]bool{m[0], m[1], m[2] || m[1]}
	case (s == "lab" && target == "oklab") || (s == "oklab" && target == "lab"):
		out = m
	case s == "hsl" && target == "hwb":
		out = [3]bool{m[0] || m[1] || m[2], m[1] && m[2], m[1] && m[2]}
	case s == "hwb" && target == "hsl":
		out = [3]bool{m[0], m[1] && m[2], m[1] && m[2]}
	case target == "hsl":
		switch s {
		case "lab", "oklab":
			out = [3]bool{m[1] && m[2], m[1] && m[2], m[0]}
		case "lch", "oklch":
			out = [3]bool{m[1] || m[2], m[1], m[0]}
		case "hwb":
			out = [3]bool{m[0], m[1] && m[2], m[1] && m[2]}
		}
	case target == "hwb":
		switch s {
		case "lab", "oklab":
			out = [3]bool{m[1] && m[2], false, false}
		case "lch", "oklch":
			out = [3]bool{m[1] || m[2], m[0] && m[1], m[0] && m[1]}
		case "hsl":
			out = [3]bool{m[0] || m[1] || m[2], m[1] && m[2], m[1] && m[2]}
		}
	case target == "lab" || target == "oklab":
		switch s {
		case "lab", "oklab":
			out = m
		case "lch", "oklch":
			both := m[1] && m[2]
			out = [3]bool{m[0], both, both}
		case "hsl":
			out = [3]bool{m[2], m[1], m[1]}
		case "hwb":
			wb := m[1] && m[2]
			out = [3]bool{wb, wb, wb}
		}
	case target == "lch" || target == "oklch":
		switch s {
		case "lab", "oklab":
			out = [3]bool{m[0], m[1] && m[2], m[1] && m[2]}
		case "lch", "oklch":
			out = [3]bool{m[0], m[1], m[2] || m[1]}
		case "hsl":
			out = [3]bool{m[2], m[1], m[0] || m[1]}
		case "hwb":
			wb := m[1] && m[2]
			out = [3]bool{wb, wb, m[0]}
		}
	case isRGBColorSpace(target) || target == "xyz-d65" || target == "xyz-d50":
		if isRGBColorSpace(s) || s == "xyz-d65" || s == "xyz-d50" {
			out = m
		} else {
			out = [3]bool{}
		}
	default:
		out = m
	}
	applyPowerlessMissing(src, target, vals, &out)
	return out
}

func applyPowerlessMissing(src floatColor, target string, vals [3]float64, out *[3]bool) {
	hueIdx := hueIndex(target)
	if hueIdx < 0 {
		return
	}
	srcPowerless := false
	switch src.space {
	case "hsl":
		srcPowerless = !src.missing[1] && src.v[1] <= 1e-5*1.000000001
	case "hwb":
		srcPowerless = !src.missing[1] && !src.missing[2] && src.v[1]+src.v[2] >= 0.99999*0.999999999
	case "lch":
		srcPowerless = !src.missing[1] && src.v[1] <= 0.0015*1.000000001
	case "oklch":
		srcPowerless = !src.missing[1] && src.v[1] <= 0.000004*1.000000001
	case "lab":
		srcPowerless = !src.missing[1] && !src.missing[2] && math.Hypot(src.v[1], src.v[2]) <= 0.0015*1.000000001
	case "oklab":
		srcPowerless = !src.missing[1] && !src.missing[2] && math.Hypot(src.v[1], src.v[2]) <= 0.000004*1.000000001
	}
	targetPowerless := false
	switch target {
	case "hsl":
		targetPowerless = !out[1] && vals[1] <= 1e-5*1.000000001
	case "hwb":
		targetPowerless = !out[1] && !out[2] && vals[1]+vals[2] >= 0.99999*0.999999999
	case "lch":
		targetPowerless = !out[1] && vals[1] <= 0.0015*1.000000001
	case "oklch":
		targetPowerless = !out[1] && vals[1] <= 0.000004*1.000000001
	}
	if srcPowerless || targetPowerless {
		out[hueIdx] = true
	}
}

func labToXYZ50U(l, a, b float64) (float64, float64, float64) {
	fy := (l + 16) / 116
	fx := fy + a/500
	fz := fy - b/200
	const d50x, d50z = 0.9642956764295677, 0.8251046025104602
	return d50x * labFInv(fx), labFInv(fy), d50z * labFInv(fz)
}

func xyz50ToLabU(x, y, z float64) (float64, float64, float64) {
	const d50x, d50z = 0.9642956764295677, 0.8251046025104602
	fx := labF(x / d50x)
	fy := labF(y)
	fz := labF(z / d50z)
	return 116*fy - 16, 500 * (fx - fy), 200 * (fy - fz)
}

func oklabToLinearSRGBU(l, a, b float64) (float64, float64, float64) {
	l_ := l + 0.3963377774*a + 0.2158037573*b
	m_ := l - 0.1055613458*a - 0.0638541728*b
	s_ := l - 0.0894841775*a - 1.2914855480*b
	l, m, s := l_*l_*l_, m_*m_*m_, s_*s_*s_
	return 4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s
}

func linearSRGBToOklabU(lr, lg, lb float64) (float64, float64, float64) {
	l := 0.4122214708*lr + 0.5363325363*lg + 0.0514459929*lb
	m := 0.2119034982*lr + 0.6806995451*lg + 0.1073969566*lb
	s := 0.0883024619*lr + 0.2817188376*lg + 0.6299787005*lb
	l_ := math.Cbrt(l)
	m_ := math.Cbrt(m)
	s_ := math.Cbrt(s)
	return 0.21045426827458127*l_ + 0.7936177747300267*m_ - 0.0040720430046080345*s_,
		1.977998532388508*l_ - 2.428592241936286*m_ + 0.45059370954777794*s_,
		0.025904042487658187*l_ + 0.7827717124269178*m_ - 0.808675754914576*s_
}

func floatColorToXYZ65(fc floatColor) ([3]float64, bool) {
	switch fc.space {
	case "lab":
		x, y, z := labToXYZ50U(fc.v[0], fc.v[1], fc.v[2])
		a, b, c := bradfordD50ToD65(x, y, z)
		return [3]float64{a, b, c}, true
	case "lch":
		rad := fc.v[2] * math.Pi / 180
		x, y, z := labToXYZ50U(fc.v[0], fc.v[1]*math.Cos(rad), fc.v[1]*math.Sin(rad))
		a, b, c := bradfordD50ToD65(x, y, z)
		return [3]float64{a, b, c}, true
	case "oklab":
		r, g, b := oklabToLinearSRGBU(fc.v[0], fc.v[1], fc.v[2])
		x, y, z := linearSRGBToXYZD65(r, g, b)
		return [3]float64{x, y, z}, true
	case "oklch":
		rad := fc.v[2] * math.Pi / 180
		r, g, b := oklabToLinearSRGBU(fc.v[0], fc.v[1]*math.Cos(rad), fc.v[1]*math.Sin(rad))
		x, y, z := linearSRGBToXYZD65(r, g, b)
		return [3]float64{x, y, z}, true
	case "xyz-d65":
		return fc.v, true
	case "xyz-d50":
		a, b, c := bradfordD50ToD65(fc.v[0], fc.v[1], fc.v[2])
		return [3]float64{a, b, c}, true
	case "srgb":
		x, y, z := srgbToXYZd65U(fc.v[0], fc.v[1], fc.v[2])
		return [3]float64{x, y, z}, true
	case "srgb-linear":
		x, y, z := linearSRGBToXYZD65(fc.v[0], fc.v[1], fc.v[2])
		return [3]float64{x, y, z}, true
	}
	var x, y, z float64
	c1, c2, c3 := fc.v[0], fc.v[1], fc.v[2]
	switch fc.space {
	case "display-p3":
		r, g, b := srgbDecodeU(c1), srgbDecodeU(c2), srgbDecodeU(c3)
		x = 0.4865709486482161*r + 0.26566769316909306*g + 0.19821728523436247*b
		y = 0.22897456406974875*r + 0.6917385218365063*g + 0.07928691409374498*b
		z = 0.04511338185890263*g + 1.0439443689009757*b
	case "display-p3-linear":
		x = 0.4865709486482161*c1 + 0.26566769316909306*c2 + 0.19821728523436247*c3
		y = 0.22897456406974875*c1 + 0.6917385218365063*c2 + 0.07928691409374498*c3
		z = 0.04511338185890263*c2 + 1.0439443689009757*c3
	case "a98-rgb":
		r, g, b := signedPow(c1, 563.0/256.0), signedPow(c2, 563.0/256.0), signedPow(c3, 563.0/256.0)
		x = 0.5766690*r + 0.1855580*g + 0.1882289*b
		y = 0.2973450*r + 0.6273636*g + 0.0752913*b
		z = 0.0270313*r + 0.0706892*g + 0.9911085*b
	case "prophoto-rgb":
		r, g, b := prophotoDecodeU(c1), prophotoDecodeU(c2), prophotoDecodeU(c3)
		x = 0.7976749*r + 0.1351917*g + 0.0313534*b
		y = 0.2880402*r + 0.7118741*g + 0.0000857*b
		z = 0.8252100 * b
		x, y, z = bradfordD50ToD65(x, y, z)
	case "rec2020":
		r, g, b := rec2020DecodeU(c1), rec2020DecodeU(c2), rec2020DecodeU(c3)
		x = 0.6369580*r + 0.1446170*g + 0.1688809*b
		y = 0.2627000*r + 0.6779980*g + 0.0593020*b
		z = 0.0280730*g + 1.0609850*b
	default:
		return [3]float64{}, false
	}
	return [3]float64{x, y, z}, true
}

func xyz65ToFloatColor(xyz [3]float64, target string) ([3]float64, bool) {
	switch target {
	case "xyz-d65":
		return xyz, true
	case "xyz-d50":
		a, b, c := bradfordD65ToD50(xyz[0], xyz[1], xyz[2])
		return [3]float64{a, b, c}, true
	case "lab":
		x, y, z := bradfordD65ToD50(xyz[0], xyz[1], xyz[2])
		l, a, b := xyz50ToLabU(x, y, z)
		return [3]float64{l, a, b}, true
	case "lch":
		x, y, z := bradfordD65ToD50(xyz[0], xyz[1], xyz[2])
		l, a, b := xyz50ToLabU(x, y, z)
		l2, c, h := polarFromRect(l, a, b)
		return [3]float64{l2, c, h}, true
	case "oklab":
		r, g, b := xyzD65ToLinearSRGB(xyz[0], xyz[1], xyz[2])
		l, a, bv := linearSRGBToOklabU(r, g, b)
		return [3]float64{l, a, bv}, true
	case "oklch":
		r, g, b := xyzD65ToLinearSRGB(xyz[0], xyz[1], xyz[2])
		l, a, bv := linearSRGBToOklabU(r, g, b)
		l2, c, h := polarFromRect(l, a, bv)
		return [3]float64{l2, c, h}, true
	}
	a1, a2, a3, ok := xyzd65ToPredefinedU(target, xyz[0], xyz[1], xyz[2])
	return [3]float64{a1, a2, a3}, ok
}

func snapTargetValues(vals [3]float64, target string, missing [3]bool) [3]float64 {
	switch target {
	case "hsl":
		if !missing[1] && vals[1] <= 1e-5*1.000000001 {
			vals[1] = 0
		}
	case "hwb":
		if sum := vals[1] + vals[2]; !missing[1] && !missing[2] && sum >= 0.99999*0.999999999 && sum > 0 && sum < 1 {
			vals[1] /= sum
			vals[2] /= sum
		}
	case "lch":
		if !missing[1] && vals[1] <= 0.0015*1.000000001 {
			vals[1] = 0
		}
	case "oklch":
		if !missing[1] && vals[1] <= 0.000004*1.000000001 {
			vals[1] = 0
		}
	}
	return vals
}

func convertFloatColor(fc floatColor, target string) (floatColor, bool) {
	target = normalizeColorSpace(target)
	if fc.space == target {
		return fc, true
	}
	adj := fc
	switch fc.space {
	case "hsl":
		if !fc.missing[1] && fc.v[1] <= 1e-5*1.000000001 {
			adj.v[1] = 0
		}
	case "hwb":
		if sum := fc.v[1] + fc.v[2]; !fc.missing[1] && !fc.missing[2] && sum >= 0.99999*0.999999999 && sum < 1 {
			adj.v[1] /= sum
			adj.v[2] /= sum
		}
	case "lch":
		if !fc.missing[1] && fc.v[1] <= 0.0015*1.000000001 {
			adj.v[1] = 0
		}
	case "oklch":
		if !fc.missing[1] && fc.v[1] <= 0.000004*1.000000001 {
			adj.v[1] = 0
		}
	case "lab":
		if !fc.missing[1] && !fc.missing[2] && math.Hypot(fc.v[1], fc.v[2]) <= 0.0015*1.000000001 {
			adj.v[1] = 0
			adj.v[2] = 0
		}
	case "oklab":
		if !fc.missing[1] && !fc.missing[2] && math.Hypot(fc.v[1], fc.v[2]) <= 0.000004*1.000000001 {
			adj.v[1] = 0
			adj.v[2] = 0
		}
	}
	if (fc.space == "lab" && target == "lch") || (fc.space == "lch" && target == "lab") || (fc.space == "oklab" && target == "oklch") || (fc.space == "oklch" && target == "oklab") {
		var vals [3]float64
		if fc.space == "lab" || fc.space == "oklab" {
			l, c, h := polarFromRect(adj.v[0], adj.v[1], adj.v[2])
			vals = [3]float64{l, c, h}
		} else {
			rad := adj.v[2] * math.Pi / 180
			vals = [3]float64{adj.v[0], adj.v[1] * math.Cos(rad), adj.v[1] * math.Sin(rad)}
		}
		missing := convertMissing(fc, target, vals)
		vals = snapTargetValues(vals, target, missing)
		return floatColor{space: target, v: vals, a: fc.a, missing: missing, aMissing: fc.aMissing}, true
	}
	isGammaSpace := func(s string) bool {
		return s == "srgb" || s == "hsl" || s == "hwb"
	}
	if !isGammaSpace(fc.space) && !isGammaSpace(target) {
		xyz, ok := floatColorToXYZ65(adj)
		if !ok {
			return floatColor{}, false
		}
		vals, ok := xyz65ToFloatColor(xyz, target)
		if !ok {
			return floatColor{}, false
		}
		missing := convertMissing(fc, target, vals)
		vals = snapTargetValues(vals, target, missing)
		return floatColor{space: target, v: vals, a: fc.a, missing: missing, aMissing: fc.aMissing}, true
	}
	srgb, ok := floatColorToSRGB(adj)
	if !ok {
		return floatColor{}, false
	}
	vals, ok := srgbToFloatSpace(srgb, target)
	if !ok {
		return floatColor{}, false
	}
	missing := convertMissing(fc, target, vals)
	vals = snapTargetValues(vals, target, missing)
	adjustAchromaticOklabWhite(fc, target, srgb, &vals, &missing)
	return floatColor{space: target, v: vals, a: fc.a, missing: missing, aMissing: fc.aMissing}, true
}

func adjustAchromaticOklabWhite(src floatColor, target string, srgb [3]float64, vals *[3]float64, missing *[3]bool) {
	if target != "hsl" && target != "hwb" {
		return
	}
	achromatic := false
	switch src.space {
	case "oklab":
		achromatic = !src.missing[1] && !src.missing[2] && src.v[1] == 0 && src.v[2] == 0
	case "oklch":
		achromatic = !src.missing[1] && src.v[1] == 0
	}
	if !achromatic {
		return
	}
	max := math.Max(srgb[0], math.Max(srgb[1], srgb[2]))
	min := math.Min(srgb[0], math.Min(srgb[1], srgb[2]))
	if (max+min)/2 <= 1-1e-7 {
		return
	}
	vals[0] = 180
	missing[0] = false
	if target == "hsl" {
		vals[1] = 0.5
	} else {
		vals[1] = min
		vals[2] = 0
	}
}

func channelTokenValue(token string, percentScale float64) (float64, bool, bool) {
	token = strings.TrimSpace(token)
	if strings.EqualFold(token, "none") {
		return 0, true, true
	}
	v, ok := evalNumericToken(token)
	if !ok {
		if isColorFuncToken(token) {
			return 0, false, true
		}
		return 0, false, false
	}
	if tokenIsPercent(token) {
		v = v * percentScale / 100
	}
	if math.IsNaN(v) {
		v = 0
	}
	return v, false, true
}

func percentChannelValue(token string) (float64, bool, bool) {
	v, miss, ok := channelTokenValue(token, 1)
	if !ok || miss {
		return v, miss, ok
	}
	if !tokenIsPercent(strings.TrimSpace(token)) {
		v /= 100
	}
	return v, miss, ok
}

func hueTokenValue(token string) (float64, bool, bool) {
	token = strings.TrimSpace(token)
	if strings.EqualFold(token, "none") {
		return 0, true, true
	}
	v, ok := colorHueDegrees(token)
	if !ok {
		if isColorFuncToken(token) {
			return 0, false, true
		}
		return 0, false, false
	}
	return v, false, true
}

func alphaTokenValue(token string) (float64, bool, bool) {
	token = strings.TrimSpace(token)
	if strings.EqualFold(token, "none") {
		return 0, true, true
	}
	v, ok := evalNumericToken(token)
	if !ok {
		if isColorFuncToken(token) {
			return 0, false, true
		}
		return 0, false, false
	}
	if tokenIsPercent(token) {
		v /= 100
	}
	if math.IsNaN(v) {
		v = 0
	}
	return clampAlphaFraction(v), false, true
}

func clampRange(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
