package frame

import "math"

type Matrix3x2 struct {
	A, B, C, D, Tx, Ty float32
}

var MatrixIdentity = Matrix3x2{1, 0, 0, 1, 0, 0}

func MatrixTranslate(tx, ty float32) Matrix3x2 {
	return Matrix3x2{1, 0, 0, 1, tx, ty}
}

func MatrixRotate(angleRadians float32) Matrix3x2 {
	s := float32(math.Sin(float64(angleRadians)))
	c := float32(math.Cos(float64(angleRadians)))
	return Matrix3x2{c, s, -s, c, 0, 0}
}

func MatrixScale(sx, sy float32) Matrix3x2 {
	return Matrix3x2{sx, 0, 0, sy, 0, 0}
}

func MatrixSkew(ax, ay float32) Matrix3x2 {
	return Matrix3x2{1, float32(math.Tan(float64(ay))), float32(math.Tan(float64(ax))), 1, 0, 0}
}

func (m Matrix3x2) Multiply(n Matrix3x2) Matrix3x2 {
	return Matrix3x2{
		A:  m.A*n.A + m.C*n.B,
		B:  m.B*n.A + m.D*n.B,
		C:  m.A*n.C + m.C*n.D,
		D:  m.B*n.C + m.D*n.D,
		Tx: m.A*n.Tx + m.C*n.Ty + m.Tx,
		Ty: m.B*n.Tx + m.D*n.Ty + m.Ty,
	}
}

func (m Matrix3x2) TransformPoint(x, y float32) (float32, float32) {
	return m.A*x + m.C*y + m.Tx, m.B*x + m.D*y + m.Ty
}

func (m Matrix3x2) TransformRect(r RectF) RectF {
	x0, y0 := m.TransformPoint(r.X0, r.Y0)
	x1, y1 := m.TransformPoint(r.X1, r.Y0)
	x2, y2 := m.TransformPoint(r.X1, r.Y1)
	x3, y3 := m.TransformPoint(r.X0, r.Y1)

	minX := x0
	if x1 < minX {
		minX = x1
	}
	if x2 < minX {
		minX = x2
	}
	if x3 < minX {
		minX = x3
	}

	maxX := x0
	if x1 > maxX {
		maxX = x1
	}
	if x2 > maxX {
		maxX = x2
	}
	if x3 > maxX {
		maxX = x3
	}

	minY := y0
	if y1 < minY {
		minY = y1
	}
	if y2 < minY {
		minY = y2
	}
	if y3 < minY {
		minY = y3
	}

	maxY := y0
	if y1 > maxY {
		maxY = y1
	}
	if y2 > maxY {
		maxY = y2
	}
	if y3 > maxY {
		maxY = y3
	}

	return RectF{X0: minX, Y0: minY, X1: maxX, Y1: maxY}
}

func (m Matrix3x2) Inverse() Matrix3x2 {
	det := m.A*m.D - m.B*m.C
	if det == 0 {
		return MatrixIdentity
	}
	invDet := 1.0 / det
	return Matrix3x2{
		A:  m.D * invDet,
		B:  -m.B * invDet,
		C:  -m.C * invDet,
		D:  m.A * invDet,
		Tx: (m.C*m.Ty - m.D*m.Tx) * invDet,
		Ty: (m.B*m.Tx - m.A*m.Ty) * invDet,
	}
}

func (m Matrix3x2) IsIdentity() bool {
	const eps float32 = 1e-6
	return abs32(m.A-1) < eps && abs32(m.B) < eps &&
		abs32(m.C) < eps && abs32(m.D-1) < eps &&
		abs32(m.Tx) < eps && abs32(m.Ty) < eps
}

type Matrix4 struct {
	M [16]float64
}

var Matrix4Identity = Matrix4{M: [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}}

func Matrix4Translate(tx, ty, tz float32) Matrix4 {
	m := Matrix4Identity
	m.M[3] = float64(tx)
	m.M[7] = float64(ty)
	m.M[11] = float64(tz)
	return m
}

func (m Matrix4) Multiply(n Matrix4) Matrix4 {
	var r Matrix4
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			s := float64(0)
			for k := 0; k < 4; k++ {
				s += m.M[i*4+k] * n.M[k*4+j]
			}
			r.M[i*4+j] = s
		}
	}
	return r
}

func (m Matrix4) TransformPoint3(x, y, z float32) (float32, float32, float32, bool) {
	px := m.M[0]*float64(x) + m.M[1]*float64(y) + m.M[2]*float64(z) + m.M[3]
	py := m.M[4]*float64(x) + m.M[5]*float64(y) + m.M[6]*float64(z) + m.M[7]
	pz := m.M[8]*float64(x) + m.M[9]*float64(y) + m.M[10]*float64(z) + m.M[11]
	pw := m.M[12]*float64(x) + m.M[13]*float64(y) + m.M[14]*float64(z) + m.M[15]
	if pw == 0 {
		return 0, 0, 0, false
	}
	inv := 1 / pw
	return float32(px * inv), float32(py * inv), float32(pz * inv), true
}

func (m Matrix4) TransformRect(r RectF) RectF {
	ptsX := [4]float32{r.X0, r.X1, r.X1, r.X0}
	ptsY := [4]float32{r.Y0, r.Y0, r.Y1, r.Y1}
	minX, minY := float32(0), float32(0)
	maxX, maxY := float32(0), float32(0)
	found := false
	for i := 0; i < 4; i++ {
		x, y, _, ok := m.TransformPoint3(ptsX[i], ptsY[i], 0)
		if !ok {
			continue
		}
		if !found {
			minX, minY, maxX, maxY, found = x, y, x, y, true
			continue
		}
		if x < minX {
			minX = x
		}
		if y < minY {
			minY = y
		}
		if x > maxX {
			maxX = x
		}
		if y > maxY {
			maxY = y
		}
	}
	if !found {
		return r
	}
	return RectF{X0: minX, Y0: minY, X1: maxX, Y1: maxY}
}

func abs64(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func (m Matrix4) IsIdentity() bool {
	const eps float64 = 1e-9
	for i := 0; i < 16; i++ {
		want := float64(0)
		if i == 0 || i == 5 || i == 10 || i == 15 {
			want = 1
		}
		if abs64(m.M[i]-want) >= eps {
			return false
		}
	}
	return true
}

func (m Matrix4) ToMatrix3x2() (Matrix3x2, bool) {
	const eps float64 = 1e-9
	if abs64(m.M[12]) >= eps || abs64(m.M[13]) >= eps || abs64(m.M[14]) >= eps || abs64(m.M[15]-1) >= eps {
		return Matrix3x2{}, false
	}
	return Matrix3x2{A: float32(m.M[0]), B: float32(m.M[4]), C: float32(m.M[1]), D: float32(m.M[5]), Tx: float32(m.M[3]), Ty: float32(m.M[7])}, true
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}
