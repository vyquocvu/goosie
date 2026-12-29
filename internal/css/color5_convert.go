package css

import "math"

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
