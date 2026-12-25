package css

import (
	"math"
	"strconv"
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

func extractPercentageToken(arg, colorStr string) string {
	s := strings.TrimSpace(arg)
	colorStr = strings.TrimSpace(colorStr)
	if strings.HasPrefix(s, colorStr) {
		return strings.TrimSpace(s[len(colorStr):])
	}
	if strings.HasSuffix(s, colorStr) {
		return strings.TrimSpace(s[:len(s)-len(colorStr)])
	}
	fields := splitColorFields(s)
	for _, f := range fields {
		if strings.HasSuffix(f, "%") || strings.HasPrefix(strings.ToLower(f), "calc(") {
			return f
		}
	}
	return ""
}

func SpecifiedRelativeColorString(value string) (string, bool) {
	return specifiedRelativeColorString(value, false)
}

func SpecifiedRelativeColorStringPrecise(value string) (string, bool) {
	return specifiedRelativeColorString(value, true)
}

func specifiedRelativeColorString(value string, precise bool) (string, bool) {
	s := strings.TrimSpace(value)
	open := strings.IndexByte(s, '(')
	if open < 1 || !strings.HasSuffix(s, ")") {
		return "", false
	}
	fn := strings.ToLower(strings.TrimSpace(s[:open]))
	body := s[open+1 : len(s)-1]
	if fn == "rgba" {
		fn = "rgb"
	}
	if fn == "hsla" {
		fn = "hsl"
	}
	originStr, space, chanExprs, alphaExpr, hasAlpha, ok := relativeTargetSpace(fn, body)
	if !ok {
		return "", false
	}
	preserve := preserveDecimalsForSpace(space)
	if precise {
		preserve = true
	}
	origin, okO := specifiedColorComponentMode(originStr, preserve)
	if !okO {
		origin = strings.ToLower(originStr)
	}
	parts := []string{}
	if fn == "color" {
		parts = append(parts, space)
	}
	for _, expr := range chanExprs {
		parts = append(parts, specifiedChannelToken(expr))
	}
	out := fn + "(from " + origin + " " + strings.Join(parts, " ")
	if hasAlpha {
		out += " / " + specifiedChannelToken(alphaExpr)
	}
	return out + ")", true
}

func specifiedChannelToken(expr string) string {
	e := strings.TrimSpace(expr)
	lower := strings.ToLower(e)
	if lower == "none" {
		return "none"
	}
	if strings.HasPrefix(lower, "calc(") {
		return canonicalSpecifiedCalc(e)
	}
	if strings.Contains(e, "(") {
		return e
	}
	if strings.HasSuffix(e, "%") {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(e, "%"), 64); err == nil {
			return formatColorNumber(v) + "%"
		}
		return e
	}
	for _, unit := range []string{"deg", "grad", "rad", "turn"} {
		if strings.HasSuffix(lower, unit) {
			if v, err := strconv.ParseFloat(strings.TrimSuffix(lower, unit), 64); err == nil {
				return formatColorNumber(v) + unit
			}
			return e
		}
	}
	if v, err := strconv.ParseFloat(e, 64); err == nil {
		return formatColorNumber(v)
	}
	return lower
}

type calcNode struct {
	kind   string
	text   string
	val    float64
	suffix string
	kids   []*calcNode
	neg    bool
}

type calcCanonParser struct {
	tokens []string
	pos    int
}

func formatCalcNumber(v float64) string {
	return formatColorNumber(v)
}

func formatCalcReciprocal(v float64) string {
	r := math.Round((1.0/v)*1e6) / 1e6
	return formatColorNumber(r)
}

func parseCalcNumberToken(tok string) (float64, string, bool) {
	if v, err := strconv.ParseFloat(tok, 64); err == nil {
		return v, "", true
	}
	end := 0
	for end < len(tok) {
		c := tok[end]
		if (c >= '0' && c <= '9') || c == '.' || c == '+' || c == '-' {
			end++
			continue
		}
		break
	}
	if end == 0 || end >= len(tok) {
		return 0, "", false
	}
	v, err := strconv.ParseFloat(tok[:end], 64)
	if err != nil {
		return 0, "", false
	}
	return v, tok[end:], true
}

func (p *calcCanonParser) parseSum() (*calcNode, bool) {
	terms := &calcNode{kind: "sum"}
	neg := false
	if p.pos < len(p.tokens) && (p.tokens[p.pos] == "-" || p.tokens[p.pos] == "+") {
		neg = p.tokens[p.pos] == "-"
		p.pos++
	}
	for {
		term, ok := p.parseTerm()
		if !ok {
			return nil, false
		}
		term.neg = neg
		terms.kids = append(terms.kids, term)
		if p.pos >= len(p.tokens) || p.tokens[p.pos] == ")" {
			break
		}
		op := p.tokens[p.pos]
		if op != "+" && op != "-" {
			break
		}
		neg = op == "-"
		p.pos++
	}
	return terms, true
}

func (p *calcCanonParser) parseTerm() (*calcNode, bool) {
	left, ok := p.parseFactor()
	if !ok {
		return nil, false
	}
	prod := &calcNode{kind: "prod", kids: []*calcNode{left}}
	sawOp := false
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "*" && op != "/" {
			break
		}
		p.pos++
		right, ok := p.parseFactor()
		if !ok {
			return nil, false
		}
		sawOp = true
		if op == "*" {
			prod.kids = append(prod.kids, right)
		} else {
			prod = &calcNode{kind: "div", kids: []*calcNode{prod, right}}
		}
	}
	if !sawOp {
		return left, true
	}
	return prod, true
}

func (p *calcCanonParser) parseFactor() (*calcNode, bool) {
	if p.pos >= len(p.tokens) {
		return nil, false
	}
	tok := p.tokens[p.pos]
	p.pos++
	if tok == "(" {
		inner, ok := p.parseSum()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return nil, false
		}
		p.pos++
		return &calcNode{kind: "paren", kids: []*calcNode{inner}}, true
	}
	if tok == "-" || tok == "+" {
		inner, ok := p.parseFactor()
		if !ok {
			return nil, false
		}
		if tok == "-" {
			if inner.kind == "num" {
				inner.val = -inner.val
				inner.neg = false
			} else {
				inner.neg = !inner.neg
			}
		}
		return inner, true
	}
	lower := strings.ToLower(tok)
	if p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		if p.pos < len(p.tokens) && p.tokens[p.pos] == ")" {
			p.pos++
			return &calcNode{kind: "func", text: lower}, true
		}
		inner, ok := p.parseSum()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return nil, false
		}
		p.pos++
		return &calcNode{kind: "func", text: lower, kids: []*calcNode{inner}}, true
	}
	if v, suffix, ok := parseCalcNumberToken(tok); ok {
		return &calcNode{kind: "num", val: v, suffix: suffix}, true
	}
	if lower != "" && lower[0] >= 'a' && lower[0] <= 'z' {
		return &calcNode{kind: "kw", text: lower}, true
	}
	return nil, false
}

func serializeCalcNode(n *calcNode) string {
	switch n.kind {
	case "num":
		if n.neg {
			return "-" + formatCalcNumber(-n.val) + n.suffix
		}
		return formatCalcNumber(n.val) + n.suffix
	case "kw":
		if n.neg {
			return "-" + n.text
		}
		return n.text
	case "paren":
		s := "(" + serializeCalcNode(n.kids[0]) + ")"
		if n.neg {
			return "-" + s
		}
		return s
	case "func":
		s := n.text + "("
		if len(n.kids) > 0 {
			s += serializeCalcNode(n.kids[0])
		}
		s += ")"
		if n.neg {
			return "-" + s
		}
		return s
	case "prod":
		return serializeCalcProd(n)
	case "div":
		a, b := n.kids[0], n.kids[1]
		if b.kind == "num" && b.suffix == "" && !b.neg && b.val != 0 && a.kind != "num" {
			s := formatCalcReciprocal(b.val) + " * " + serializeCalcNode(a)
			if n.neg {
				return "-" + s
			}
			return s
		}
		s := serializeCalcNode(a) + " / " + serializeCalcNode(b)
		if n.neg {
			return "-" + s
		}
		return s
	case "sum":
		return serializeCalcSum(n)
	}
	return ""
}

func serializeCalcProd(n *calcNode) string {
	var numVal float64
	numSuffix := ""
	hasNum := false
	var others []*calcNode
	foldOK := true
	for _, k := range n.kids {
		if k.kind == "num" && !k.neg {
			if !hasNum {
				numVal = k.val
				numSuffix = k.suffix
				hasNum = true
			} else if k.suffix == numSuffix {
				numVal *= k.val
			} else {
				foldOK = false
				others = append(others, k)
			}
		} else {
			others = append(others, k)
		}
	}
	parts := []string{}
	if hasNum && foldOK {
		parts = append(parts, formatCalcNumber(numVal)+numSuffix)
	} else if hasNum {
		parts = append(parts, formatCalcNumber(numVal)+numSuffix)
	}
	for _, k := range others {
		parts = append(parts, serializeCalcNode(k))
	}
	s := strings.Join(parts, " * ")
	if n.neg {
		return "-" + s
	}
	return s
}

func serializeCalcSum(n *calcNode) string {
	kids := make([]*calcNode, len(n.kids))
	copy(kids, n.kids)
	for i, k := range kids {
		if k.neg && k.kind == "num" && k.suffix == "" {
			kids = append([]*calcNode{k}, append(kids[:i], kids[i+1:]...)...)
			break
		}
	}
	var b strings.Builder
	for i, k := range kids {
		term := serializeCalcNode(k)
		if len(kids) > 1 && (k.kind == "prod" || k.kind == "div") {
			term = "(" + strings.TrimPrefix(term, "-") + ")"
			if k.neg {
				term = "-" + term
			}
			if i == 0 {
				b.WriteString(term)
			} else if k.neg {
				b.WriteString(" - " + strings.TrimPrefix(term, "-"))
			} else {
				b.WriteString(" + " + term)
			}
			continue
		}
		if i == 0 {
			if k.neg {
				if k.kind == "num" {
					b.WriteString("-" + formatCalcNumber(k.val) + k.suffix)
				} else if k.kind == "prod" || k.kind == "div" {
					b.WriteString("-" + term)
				} else {
					b.WriteString("-" + term)
				}
			} else {
				b.WriteString(term)
			}
		} else if k.neg {
			unsigned := term
			if k.kind == "num" {
				unsigned = formatCalcNumber(k.val) + k.suffix
			} else {
				unsigned = strings.TrimPrefix(unsigned, "-")
			}
			b.WriteString(" - " + unsigned)
		} else {
			b.WriteString(" + " + term)
		}
	}
	return b.String()
}

func canonicalSpecifiedCalc(expr string) string {
	trimmed := strings.TrimSpace(expr)
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "var(") || strings.Contains(lower, "env(") {
		return trimmed
	}
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(trimmed, ")") {
		return trimmed
	}
	inner := strings.TrimSpace(trimmed[5 : len(trimmed)-1])
	tokens := tokenizeCalc(inner)
	p := &calcCanonParser{tokens: tokens}
	node, ok := p.parseSum()
	if !ok || p.pos != len(tokens) {
		return trimmed
	}
	return "calc(" + serializeCalcNode(node) + ")"
}
