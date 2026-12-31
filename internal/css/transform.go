package css

import (
	"math"
	"strconv"
	"strings"
)

type TransformFunc struct {
	Name string
	Args []float32
	PctX bool
	PctY bool
}

type TransformOrigin struct {
	X, Y, Z float32
	XIsPct  bool
	YIsPct  bool
}

func DefaultTransformOrigin() TransformOrigin {
	return TransformOrigin{X: 50, Y: 50, XIsPct: true, YIsPct: true}
}

func ParseTransform(value string) []TransformFunc {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "none") {
		return nil
	}

	var funcs []TransformFunc
	i := 0
	for i < len(value) {
		for i < len(value) && isTransformSpace(value[i]) {
			i++
		}
		if i >= len(value) {
			break
		}

		nameStart := i
		for i < len(value) && value[i] != '(' {
			i++
		}
		if i >= len(value) {
			break
		}
		name := strings.ToLower(strings.TrimSpace(value[nameStart:i]))

		i++
		depth := 1
		argsStart := i
		for i < len(value) && depth > 0 {
			switch value[i] {
			case '(':
				depth++
			case ')':
				depth--
			}
			if depth > 0 {
				i++
			}
		}
		argsStr := value[argsStart:i]
		if i < len(value) {
			i++
		}

		fn := parseOneTransformFunc(name, argsStr)
		if fn.Name != "" {
			funcs = append(funcs, fn)
		}
	}
	return funcs
}

func isTransformSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func parseOneTransformFunc(name, argsStr string) TransformFunc {
	args := splitTransformArgs(argsStr)

	switch name {
	case "translate":
		tx, px := parseTransformLength(args, 0)
		ty, py := parseTransformLength(args, 1)
		return TransformFunc{Name: "translate", Args: []float32{tx, ty}, PctX: px, PctY: py}
	case "translatex":
		tx, px := parseTransformLength(args, 0)
		return TransformFunc{Name: "translate", Args: []float32{tx, 0}, PctX: px}
	case "translatey":
		ty, py := parseTransformLength(args, 0)
		return TransformFunc{Name: "translate", Args: []float32{0, ty}, PctY: py}
	case "rotate":
		angle := parseTransformAngle(args, 0)
		return TransformFunc{Name: "rotate", Args: []float32{angle}}
	case "scale":
		sx := parseTransformNumber(args, 0)
		sy := sx
		if len(args) > 1 {
			sy = parseTransformNumber(args, 1)
		}
		return TransformFunc{Name: "scale", Args: []float32{sx, sy}}
	case "scalex":
		sx := parseTransformNumber(args, 0)
		return TransformFunc{Name: "scale", Args: []float32{sx, 1}}
	case "scaley":
		sy := parseTransformNumber(args, 0)
		return TransformFunc{Name: "scale", Args: []float32{1, sy}}
	case "skew":
		ax := parseTransformAngle(args, 0)
		ay := parseTransformAngle(args, 1)
		return TransformFunc{Name: "skew", Args: []float32{ax, ay}}
	case "skewx":
		ax := parseTransformAngle(args, 0)
		return TransformFunc{Name: "skew", Args: []float32{ax, 0}}
	case "skewy":
		ay := parseTransformAngle(args, 0)
		return TransformFunc{Name: "skew", Args: []float32{0, ay}}
	case "matrix":
		if len(args) < 6 {
			return TransformFunc{}
		}
		m := make([]float32, 6)
		for i := 0; i < 6; i++ {
			m[i] = float32(parseFloat(strings.TrimSpace(args[i])))
		}
		return TransformFunc{Name: "matrix", Args: m}
	case "translate3d":
		tx, px := parseTransformLength(args, 0)
		ty, py := parseTransformLength(args, 1)
		tz, _ := parseTransformLength(args, 2)
		return TransformFunc{Name: "translate3d", Args: []float32{tx, ty, tz}, PctX: px, PctY: py}
	case "translatez":
		tz, _ := parseTransformLength(args, 0)
		return TransformFunc{Name: "translatez", Args: []float32{tz}}
	case "scale3d":
		sx := parseTransformNumber(args, 0)
		sy := parseTransformNumber(args, 1)
		sz := parseTransformNumber(args, 2)
		if len(args) < 2 {
			sy = sx
		}
		if len(args) < 3 {
			sz = 1
		}
		return TransformFunc{Name: "scale3d", Args: []float32{sx, sy, sz}}
	case "scalez":
		return TransformFunc{Name: "scalez", Args: []float32{parseTransformNumber(args, 0)}}
	case "rotatex":
		return TransformFunc{Name: "rotatex", Args: []float32{parseTransformAngle(args, 0)}}
	case "rotatey":
		return TransformFunc{Name: "rotatey", Args: []float32{parseTransformAngle(args, 0)}}
	case "rotatez":
		return TransformFunc{Name: "rotatez", Args: []float32{parseTransformAngle(args, 0)}}
	case "rotate3d":
		if len(args) < 4 {
			return TransformFunc{}
		}
		return TransformFunc{Name: "rotate3d", Args: []float32{parseTransformNumber(args, 0), parseTransformNumber(args, 1), parseTransformNumber(args, 2), parseTransformAngle(args, 3)}}
	case "perspective":
		d, _ := parseTransformLength(args, 0)
		if d <= 0 {
			return TransformFunc{}
		}
		return TransformFunc{Name: "perspective", Args: []float32{d}}
	case "matrix3d":
		if len(args) < 16 {
			return TransformFunc{}
		}
		m := make([]float32, 16)
		for i := 0; i < 16; i++ {
			m[i] = float32(parseFloat(strings.TrimSpace(args[i])))
		}
		return TransformFunc{Name: "matrix3d", Args: m}
	}
	return TransformFunc{}
}

func splitTransformArgs(s string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	return parts
}

func parseTransformLength(args []string, idx int) (float32, bool) {
	if idx >= len(args) {
		return 0, false
	}
	s := strings.TrimSpace(args[idx])
	if s == "" {
		return 0, false
	}
	if strings.HasSuffix(strings.ToLower(s), "%") {
		return parseTransformLengthValue(s), true
	}
	return parseTransformLengthValue(s), false
}

func parseTransformLengthValue(s string) float32 {
	lower := strings.ToLower(s)
	if strings.HasSuffix(lower, "px") {
		return float32(parseFloat(s[:len(s)-2]))
	}
	if strings.HasSuffix(lower, "em") || strings.HasSuffix(lower, "rem") {
		return float32(parseFloat(s[:len(s)-2])) * 16
	}
	if strings.HasSuffix(lower, "%") {
		return float32(parseFloat(s[:len(s)-1])) / 100
	}
	return float32(parseFloat(s))
}

func parseTransformAngle(args []string, idx int) float32 {
	if idx >= len(args) {
		return 0
	}
	s := strings.TrimSpace(args[idx])
	if s == "" {
		return 0
	}
	return parseAngleValue(s)
}

func parseAngleValue(s string) float32 {
	lower := strings.ToLower(s)
	if fn, ok := lengthFuncName(s); ok {
		inner := s[strings.IndexByte(s, '(')+1 : len(s)-1]
		if v, ok := EvalFunc(fn, inner, 16, 1440, 900); ok {
			return v
		}
	}
	if strings.HasSuffix(lower, "grad") {
		return float32(parseFloat(s[:len(s)-4])) * math.Pi / 200
	}
	if strings.HasSuffix(lower, "turn") {
		return float32(parseFloat(s[:len(s)-4])) * 2 * math.Pi
	}
	if strings.HasSuffix(lower, "deg") {
		return float32(parseFloat(s[:len(s)-3])) * math.Pi / 180
	}
	if strings.HasSuffix(lower, "rad") {
		return float32(parseFloat(s[:len(s)-3]))
	}
	return float32(parseFloat(s)) * math.Pi / 180
}

func parseTransformNumber(args []string, idx int) float32 {
	if idx >= len(args) {
		return 1
	}
	s := strings.TrimSpace(args[idx])
	if s == "" {
		return 1
	}
	return float32(parseFloat(s))
}

func InterpolateTransform(from, to []TransformFunc, t float64) ([]TransformFunc, bool) {
	if len(from) == 0 || len(from) != len(to) {
		return nil, false
	}
	out := make([]TransformFunc, len(from))
	for i := range from {
		a, b := from[i], to[i]
		if a.Name != b.Name || a.PctX != b.PctX || a.PctY != b.PctY || len(a.Args) != len(b.Args) {
			return nil, false
		}
		args := make([]float32, len(a.Args))
		for j := range args {
			args[j] = a.Args[j] + (b.Args[j]-a.Args[j])*float32(t)
		}
		out[i] = TransformFunc{Name: a.Name, Args: args, PctX: a.PctX, PctY: a.PctY}
	}
	return out, true
}

func FormatTransform(funcs []TransformFunc) string {
	var b strings.Builder
	for i, fn := range funcs {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(fn.Name)
		b.WriteByte('(')
		switch fn.Name {
		case "translate":
			b.WriteString(formatTransformLength(fn.Args, 0, fn.PctX))
			b.WriteString(", ")
			b.WriteString(formatTransformLength(fn.Args, 1, fn.PctY))
		case "rotate", "skew", "rotatex", "rotatey", "rotatez":
			for j := range fn.Args {
				if j > 0 {
					b.WriteString(", ")
				}
				b.WriteString(formatTransformNumber(fn.Args[j]))
				b.WriteString("rad")
			}
		case "rotate3d":
			for j := range fn.Args {
				if j > 0 {
					b.WriteString(", ")
				}
				b.WriteString(formatTransformNumber(fn.Args[j]))
				if j == len(fn.Args)-1 {
					b.WriteString("rad")
				}
			}
		case "translate3d":
			for j := range fn.Args {
				if j > 0 {
					b.WriteString(", ")
				}
				pct := (j == 0 && fn.PctX) || (j == 1 && fn.PctY)
				b.WriteString(formatTransformLength(fn.Args, j, pct))
			}
		case "translatez", "perspective":
			b.WriteString(formatTransformLength(fn.Args, 0, false))
		default:
			for j := range fn.Args {
				if j > 0 {
					b.WriteString(", ")
				}
				b.WriteString(formatTransformNumber(fn.Args[j]))
			}
		}
		b.WriteByte(')')
	}
	return b.String()
}

func formatTransformLength(args []float32, idx int, pct bool) string {
	if idx >= len(args) {
		return "0px"
	}
	if pct {
		return formatTransformNumber(args[idx]*100) + "%"
	}
	return formatTransformNumber(args[idx]) + "px"
}

func formatTransformNumber(v float32) string {
	return strconv.FormatFloat(float64(v), 'f', -1, 32)
}

func ParseTransformOrigin(value string) TransformOrigin {
	value = strings.TrimSpace(value)
	if value == "" {
		return DefaultTransformOrigin()
	}

	parts := strings.Fields(value)
	origin := DefaultTransformOrigin()

	parseX := func(s string) {
		lower := strings.ToLower(s)
		switch lower {
		case "left":
			origin.X = 0
			origin.XIsPct = true
		case "center":
			origin.X = 50
			origin.XIsPct = true
		case "right":
			origin.X = 100
			origin.XIsPct = true
		default:
			if strings.HasSuffix(lower, "%") {
				origin.X = float32(parseFloat(s[:len(s)-1]))
				origin.XIsPct = true
			} else {
				origin.X = parseTransformLengthValue(s)
				origin.XIsPct = false
			}
		}
	}

	parseY := func(s string) {
		lower := strings.ToLower(s)
		switch lower {
		case "top":
			origin.Y = 0
			origin.YIsPct = true
		case "center":
			origin.Y = 50
			origin.YIsPct = true
		case "bottom":
			origin.Y = 100
			origin.YIsPct = true
		default:
			if strings.HasSuffix(lower, "%") {
				origin.Y = float32(parseFloat(s[:len(s)-1]))
				origin.YIsPct = true
			} else {
				origin.Y = parseTransformLengthValue(s)
				origin.YIsPct = false
			}
		}
	}

	if len(parts) >= 1 {
		parseX(parts[0])
	}
	if len(parts) >= 2 {
		parseY(parts[1])
	} else {
		lower := strings.ToLower(parts[0])
		switch lower {
		case "top", "bottom":
			origin.X = 50
			origin.XIsPct = true
		default:
			origin.Y = 50
			origin.YIsPct = true
		}
	}

	return origin
}

func (o TransformOrigin) ResolveOrigin(elementWidth, elementHeight float32) (float32, float32) {
	ox := o.X
	if o.XIsPct {
		ox = o.X / 100 * elementWidth
	}
	oy := o.Y
	if o.YIsPct {
		oy = o.Y / 100 * elementHeight
	}
	return ox, oy
}
