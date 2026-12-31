package paint

import (
	"math"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/frame"
)

func ResolveTransform(funcs []css.TransformFunc, origin css.TransformOrigin, elementWidth, elementHeight float32) frame.Matrix3x2 {
	return ResolveTransformAt(funcs, origin, 0, 0, elementWidth, elementHeight)
}

func ResolveTransformAt(funcs []css.TransformFunc, origin css.TransformOrigin, x, y, elementWidth, elementHeight float32) frame.Matrix3x2 {
	if len(funcs) == 0 {
		return frame.MatrixIdentity
	}
	m4 := ResolveTransform4At(funcs, origin, x, y, elementWidth, elementHeight)
	if m2, ok := m4.ToMatrix3x2(); ok {
		return m2
	}
	if elementWidth <= 0 || elementHeight <= 0 {
		return frame.MatrixIdentity
	}
	ox0, oy0, _, ok0 := m4.TransformPoint3(x, y, 0)
	ox1, oy1, _, ok1 := m4.TransformPoint3(x+elementWidth, y, 0)
	ox2, oy2, _, ok2 := m4.TransformPoint3(x, y+elementHeight, 0)
	if !ok0 || !ok1 || !ok2 {
		return frame.MatrixIdentity
	}
	a := (ox1 - ox0) / elementWidth
	b := (oy1 - oy0) / elementWidth
	c := (ox2 - ox0) / elementHeight
	d := (oy2 - oy0) / elementHeight
	return frame.Matrix3x2{
		A:  a,
		B:  b,
		C:  c,
		D:  d,
		Tx: ox0 - a*x - c*y,
		Ty: oy0 - b*x - d*y,
	}
}

func ResolveTransform4At(funcs []css.TransformFunc, origin css.TransformOrigin, x, y, elementWidth, elementHeight float32) frame.Matrix4 {
	if len(funcs) == 0 {
		return frame.Matrix4Identity
	}
	ox, oy := origin.ResolveOrigin(elementWidth, elementHeight)
	ox += x
	oy += y
	result := frame.Matrix4Translate(ox, oy, 0)
	for _, fn := range funcs {
		result = result.Multiply(resolveOneFunc4(fn, elementWidth, elementHeight))
	}
	result = result.Multiply(frame.Matrix4Translate(-ox, -oy, 0))
	return result
}

func argOr(fn css.TransformFunc, idx int, def float32) float32 {
	if idx < 0 || idx >= len(fn.Args) {
		return def
	}
	return fn.Args[idx]
}

func resolveOneFunc4(fn css.TransformFunc, elementWidth, elementHeight float32) frame.Matrix4 {
	switch fn.Name {
	case "translate":
		tx, ty := argOr(fn, 0, 0), argOr(fn, 1, 0)
		if fn.PctX {
			tx *= elementWidth
		}
		if fn.PctY {
			ty *= elementHeight
		}
		return frame.Matrix4Translate(tx, ty, 0)
	case "translate3d":
		tx, ty, tz := argOr(fn, 0, 0), argOr(fn, 1, 0), argOr(fn, 2, 0)
		if fn.PctX {
			tx *= elementWidth
		}
		if fn.PctY {
			ty *= elementHeight
		}
		return frame.Matrix4Translate(tx, ty, tz)
	case "translatez":
		return frame.Matrix4Translate(0, 0, argOr(fn, 0, 0))
	case "rotate", "rotatez":
		return matrix4RotateZ(argOr(fn, 0, 0))
	case "rotatex":
		return matrix4RotateX(argOr(fn, 0, 0))
	case "rotatey":
		return matrix4RotateY(argOr(fn, 0, 0))
	case "rotate3d":
		return matrix4Rotate3D(argOr(fn, 0, 0), argOr(fn, 1, 0), argOr(fn, 2, 0), argOr(fn, 3, 0))
	case "scale":
		return matrix4Scale(argOr(fn, 0, 1), argOr(fn, 1, 1), 1)
	case "scale3d":
		return matrix4Scale(argOr(fn, 0, 1), argOr(fn, 1, 1), argOr(fn, 2, 1))
	case "scalez":
		return matrix4Scale(1, 1, argOr(fn, 0, 1))
	case "skew":
		m := frame.Matrix4Identity
		m.M[1] = math.Tan(float64(argOr(fn, 0, 0)))
		m.M[4] = math.Tan(float64(argOr(fn, 1, 0)))
		return m
	case "perspective":
		d := argOr(fn, 0, 0)
		if d == 0 {
			return frame.Matrix4Identity
		}
		m := frame.Matrix4Identity
		m.M[14] = -1 / float64(d)
		return m
	case "matrix":
		m := frame.Matrix4Identity
		m.M[0] = float64(argOr(fn, 0, 1))
		m.M[4] = float64(argOr(fn, 1, 0))
		m.M[1] = float64(argOr(fn, 2, 0))
		m.M[5] = float64(argOr(fn, 3, 1))
		m.M[3] = float64(argOr(fn, 4, 0))
		m.M[7] = float64(argOr(fn, 5, 0))
		return m
	case "matrix3d":
		if len(fn.Args) < 16 {
			return frame.Matrix4Identity
		}
		var m frame.Matrix4
		for row := 0; row < 4; row++ {
			for col := 0; col < 4; col++ {
				m.M[row*4+col] = float64(fn.Args[col*4+row])
			}
		}
		return m
	}
	return frame.Matrix4Identity
}

func matrix4Scale(sx, sy, sz float32) frame.Matrix4 {
	m := frame.Matrix4Identity
	m.M[0] = float64(sx)
	m.M[5] = float64(sy)
	m.M[10] = float64(sz)
	return m
}

func matrix4RotateX(angle float32) frame.Matrix4 {
	s, c := sinCos(angle)
	m := frame.Matrix4Identity
	m.M[5] = c
	m.M[6] = -s
	m.M[9] = s
	m.M[10] = c
	return m
}

func matrix4RotateY(angle float32) frame.Matrix4 {
	s, c := sinCos(angle)
	m := frame.Matrix4Identity
	m.M[0] = c
	m.M[2] = s
	m.M[8] = -s
	m.M[10] = c
	return m
}

func snapTrig(v float64) float64 {
	for _, exact := range []float64{-1, 0, 1} {
		if math.Abs(v-exact) < 1e-6 {
			return exact
		}
	}
	return v
}

func sinCos(angle float32) (float64, float64) {
	return snapTrig(math.Sin(float64(angle))), snapTrig(math.Cos(float64(angle)))
}

func matrix4RotateZ(angle float32) frame.Matrix4 {
	s, c := sinCos(angle)
	m := frame.Matrix4Identity
	m.M[0] = c
	m.M[1] = -s
	m.M[4] = s
	m.M[5] = c
	return m
}

func matrix4Rotate3D(xArg, yArg, zArg, angle float32) frame.Matrix4 {
	x := float64(xArg)
	y := float64(yArg)
	z := float64(zArg)
	length := math.Sqrt(x*x + y*y + z*z)
	if length == 0 {
		return frame.Matrix4Identity
	}
	x /= length
	y /= length
	z /= length
	s, c := sinCos(angle)
	t := 1 - c
	m := frame.Matrix4Identity
	m.M[0] = t*x*x + c
	m.M[1] = t*x*y - s*z
	m.M[2] = t*x*z + s*y
	m.M[4] = t*x*y + s*z
	m.M[5] = t*y*y + c
	m.M[6] = t*y*z - s*x
	m.M[8] = t*x*z - s*y
	m.M[9] = t*y*z + s*x
	m.M[10] = t*z*z + c
	return m
}
