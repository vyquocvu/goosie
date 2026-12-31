package js

import (
	"math"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

const (
	svgLenUnknown     = 0
	svgLenNumber      = 1
	svgLenPercentage  = 2
	svgLenEms         = 3
	svgLenExs         = 4
	svgLenPx          = 5
	svgLenCm          = 6
	svgLenMm          = 7
	svgLenIn          = 8
	svgLenPt          = 9
	svgLenPc          = 10
	svgAngUnknown     = 0
	svgAngUnspecified = 1
	svgAngDeg         = 2
	svgAngRad         = 3
	svgAngGrad        = 4
	svgAngTurn        = 5
)

func svgTrimWS(s string) string {
	return strings.Trim(s, " \t\n\r\f")
}

func svgScanNumber(s string) (float64, string, bool) {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	intDigits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		intDigits++
	}
	fracDigits := 0
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			fracDigits++
		}
	}
	if intDigits+fracDigits == 0 {
		return 0, s, false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		expDigits := 0
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
			expDigits++
		}
		if expDigits > 0 {
			i = j
		}
	}
	v, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0, s, false
	}
	return v, s[i:], true
}

func svgParseStrictNumber(s string) (float64, bool) {
	s = svgTrimWS(s)
	v, rest, ok := svgScanNumber(s)
	if !ok || rest != "" {
		return 0, false
	}
	return v, true
}

func svgParseStrictInteger(s string) (int64, bool) {
	s = svgTrimWS(s)
	if s == "" {
		return 0, false
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i++
	}
	if i >= len(s) {
		return 0, false
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		if s[0] == '-' {
			return -2147483648, true
		}
		return 2147483647, true
	}
	if v > 2147483647 {
		v = 2147483647
	}
	if v < -2147483648 {
		v = -2147483648
	}
	return v, true
}

func svgFormatFloat(v float64) string {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
	return strconv.FormatFloat(float64(float32(v)), 'g', -1, 32)
}

type svgLenVal struct {
	num    float64
	unit   int
	suffix string
}

func (v svgLenVal) unitSuffix() string {
	switch v.unit {
	case svgLenPercentage:
		return "%"
	case svgLenEms:
		return "em"
	case svgLenExs:
		return "ex"
	case svgLenPx:
		return "px"
	case svgLenCm:
		return "cm"
	case svgLenMm:
		return "mm"
	case svgLenIn:
		return "in"
	case svgLenPt:
		return "pt"
	case svgLenPc:
		return "pc"
	case svgLenNumber:
		return ""
	default:
		return v.suffix
	}
}

func (v svgLenVal) String() string {
	return svgFormatFloat(v.num) + v.unitSuffix()
}

var svgLenUnitBySuffix = map[string]int{
	"":   svgLenNumber,
	"%":  svgLenPercentage,
	"em": svgLenEms,
	"ex": svgLenExs,
	"px": svgLenPx,
	"cm": svgLenCm,
	"mm": svgLenMm,
	"in": svgLenIn,
	"pt": svgLenPt,
	"pc": svgLenPc,
}

var svgLenUnknownSuffixes = map[string]bool{
	"q": true, "vw": true, "vh": true, "vmin": true, "vmax": true,
	"rem": true, "ch": true, "svw": true, "svh": true, "lvw": true,
	"lvh": true, "dvw": true, "dvh": true,
}

func svgParseLength(s string) (svgLenVal, bool) {
	s = svgTrimWS(s)
	if s == "" {
		return svgLenVal{}, false
	}
	n, rest, ok := svgScanNumber(s)
	if !ok {
		return svgLenVal{}, false
	}
	if unit, known := svgLenUnitBySuffix[rest]; known {
		return svgLenVal{num: float64(float32(n)), unit: unit}, true
	}
	if svgLenUnknownSuffixes[rest] {
		return svgLenVal{num: float64(float32(n)), unit: svgLenUnknown, suffix: rest}, true
	}
	return svgLenVal{}, false
}

func svgLenAbsoluteFactor(unit int, suffix string) (float64, bool) {
	switch unit {
	case svgLenNumber, svgLenPx:
		return 1, true
	case svgLenCm:
		return 96.0 / 2.54, true
	case svgLenMm:
		return 96.0 / 25.4, true
	case svgLenIn:
		return 96, true
	case svgLenPt:
		return 96.0 / 72.0, true
	case svgLenPc:
		return 16, true
	case svgLenUnknown:
		switch suffix {
		case "q":
			return 96.0 / 2.54 / 40.0, true
		}
	}
	return 0, false
}

func (r *Runtime) svgLengthValue(v svgLenVal) float64 {
	if f, ok := svgLenAbsoluteFactor(v.unit, v.suffix); ok {
		return v.num * f
	}
	switch v.unit {
	case svgLenEms:
		return v.num * 16
	case svgLenExs:
		return v.num * 8
	case svgLenPercentage:
		return v.num
	case svgLenUnknown:
		w, h := r.ViewportSize()
		switch v.suffix {
		case "vw", "svw", "lvw", "dvw":
			return v.num * float64(w) / 100
		case "vh", "svh", "lvh", "dvh":
			return v.num * float64(h) / 100
		case "vmin":
			m := w
			if h < m {
				m = h
			}
			return v.num * float64(m) / 100
		case "vmax":
			m := w
			if h > m {
				m = h
			}
			return v.num * float64(m) / 100
		case "rem":
			return v.num * 16
		case "ch":
			return v.num * 8
		}
	}
	return v.num
}

func (r *Runtime) svgLengthSpecifiedFromValue(value float64, unit int, suffix string) float64 {
	if f, ok := svgLenAbsoluteFactor(unit, suffix); ok && f != 0 {
		return value / f
	}
	switch unit {
	case svgLenEms:
		return value / 16
	case svgLenExs:
		return value / 8
	case svgLenUnknown:
		w, h := r.ViewportSize()
		switch suffix {
		case "vw", "svw", "lvw", "dvw":
			if w != 0 {
				return value * 100 / float64(w)
			}
		case "vh", "svh", "lvh", "dvh":
			if h != 0 {
				return value * 100 / float64(h)
			}
		case "vmin":
			m := w
			if h < m {
				m = h
			}
			if m != 0 {
				return value * 100 / float64(m)
			}
		case "vmax":
			m := w
			if h > m {
				m = h
			}
			if m != 0 {
				return value * 100 / float64(m)
			}
		case "rem":
			return value / 16
		case "ch":
			return value / 8
		case "q":
			return value * 2.54 * 40 / 96
		}
	}
	return value
}

type svgAngVal struct {
	num  float64
	unit int
}

var svgAngUnitBySuffix = map[string]int{
	"":     svgAngUnspecified,
	"deg":  svgAngDeg,
	"rad":  svgAngRad,
	"grad": svgAngGrad,
	"turn": svgAngTurn,
}

func svgParseAngle(s string) (svgAngVal, bool) {
	s = svgTrimWS(s)
	if s == "" {
		return svgAngVal{}, false
	}
	n, rest, ok := svgScanNumber(s)
	if !ok {
		return svgAngVal{}, false
	}
	unit, known := svgAngUnitBySuffix[rest]
	if !known {
		return svgAngVal{}, false
	}
	return svgAngVal{num: float64(float32(n)), unit: unit}, true
}

func svgAngleToDeg(v svgAngVal) float64 {
	switch v.unit {
	case svgAngRad:
		return v.num * 180 / math.Pi
	case svgAngGrad:
		return v.num * 360 / 400
	case svgAngTurn:
		return v.num * 360
	default:
		return v.num
	}
}

func svgAngleFromDeg(deg float64, unit int) float64 {
	switch unit {
	case svgAngRad:
		return deg * math.Pi / 180
	case svgAngGrad:
		return deg * 400 / 360
	case svgAngTurn:
		return deg / 360
	default:
		return deg
	}
}

func (v svgAngVal) String() string {
	suffix := ""
	switch v.unit {
	case svgAngDeg:
		suffix = "deg"
	case svgAngRad:
		suffix = "rad"
	case svgAngGrad:
		suffix = "grad"
	case svgAngTurn:
		suffix = "turn"
	}
	return svgFormatFloat(v.num) + suffix
}

type svgLenSource interface {
	get() svgLenVal
	set(svgLenVal)
}

type svgAngSource interface {
	get() svgAngVal
	set(svgAngVal)
}

type svgStoredLenSource struct{ v *svgLenVal }

func (s svgStoredLenSource) get() svgLenVal  { return *s.v }
func (s svgStoredLenSource) set(v svgLenVal) { *s.v = v }

type svgStoredAngSource struct{ v *svgAngVal }

func (s svgStoredAngSource) get() svgAngVal  { return *s.v }
func (s svgStoredAngSource) set(v svgAngVal) { *s.v = v }

type svgAttachedLenSource struct {
	r    *Runtime
	node *dom.Node
	attr string
	def  svgLenVal
}

func (s svgAttachedLenSource) get() svgLenVal {
	raw, present := s.r.svgGetAttr(s.node, s.attr)
	if !present {
		return s.def
	}
	v, ok := svgParseLength(raw)
	if !ok {
		return s.def
	}
	return v
}

func (s svgAttachedLenSource) set(v svgLenVal) {
	s.r.svgSetAttr(s.node, s.attr, v.String())
}

type svgLenFallbackSource struct {
	r            *Runtime
	node         *dom.Node
	attr         string
	def          svgLenVal
	fallbackAttr string
}

func (s svgLenFallbackSource) get() svgLenVal {
	if raw, present := s.r.svgGetAttr(s.node, s.attr); present {
		if v, ok := svgParseLength(raw); ok {
			return v
		}
	}
	if raw, present := s.r.svgGetAttr(s.node, s.fallbackAttr); present {
		if v, ok := svgParseLength(raw); ok {
			return v
		}
	}
	return s.def
}

func (s svgLenFallbackSource) set(v svgLenVal) {
	s.r.svgSetAttr(s.node, s.attr, v.String())
}

type svgAttachedAngSource struct {
	r    *Runtime
	node *dom.Node
	attr string
	def  svgAngVal
}

func (s svgAttachedAngSource) get() svgAngVal {
	raw, present := s.r.svgGetAttr(s.node, s.attr)
	if !present {
		return s.def
	}
	v, ok := svgParseAngle(raw)
	if !ok {
		return s.def
	}
	return v
}

func (s svgAttachedAngSource) set(v svgAngVal) {
	s.r.svgSetAttr(s.node, s.attr, v.String())
}

func (r *Runtime) svgFloatStrict(v goja.Value, ctx string) float64 {
	if _, isObj := v.(*goja.Object); isObj {
		panic(r.vm.NewTypeError("Failed to convert value: parameter is not of type 'float' for '" + ctx + "'."))
	}
	f := v.ToFloat()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		panic(r.vm.NewTypeError("Failed to convert value: The provided value is not finite for '" + ctx + "'."))
	}
	return f
}

func (r *Runtime) svgDefineAccessor(obj *goja.Object, name string, get func(goja.FunctionCall) goja.Value, set func(goja.FunctionCall) goja.Value) {
	var sv goja.Value = goja.Undefined()
	if set != nil {
		sv = r.vm.ToValue(set)
	}
	_ = obj.DefineAccessorProperty(name, r.vm.ToValue(get), sv, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) svgIfaceProtoOf(name string) *goja.Object {
	if r.svgIfaceProtos != nil {
		if p := r.svgIfaceProtos[name]; p != nil {
			return p
		}
	}
	return r.vm.GlobalObject().Get("Object").ToObject(r.vm).Get("prototype").ToObject(r.vm)
}

func (r *Runtime) svgNewValueObject(iface string) *goja.Object {
	obj := r.vm.NewObject()
	_ = obj.SetPrototype(r.svgIfaceProtoOf(iface))
	return obj
}

func svgLengthObject(r *Runtime, src svgLenSource) *goja.Object {
	obj := r.svgNewValueObject("SVGLength")
	if r.svgLenSources == nil {
		r.svgLenSources = make(map[*goja.Object]svgLenSource)
	}
	r.svgLenSources[obj] = src
	r.svgDefineAccessor(obj, "value", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(r.svgLengthValue(src.get()))
	}, func(call goja.FunctionCall) goja.Value {
		v := src.get()
		nv := r.svgFloatStrict(call.Argument(0), "SVGLength.value")
		v.num = float64(float32(r.svgLengthSpecifiedFromValue(nv, v.unit, v.suffix)))
		src.set(v)
		return goja.Undefined()
	})
	r.svgDefineAccessor(obj, "valueInSpecifiedUnits", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(src.get().num)
	}, func(call goja.FunctionCall) goja.Value {
		v := src.get()
		v.num = float64(float32(r.svgFloatStrict(call.Argument(0), "SVGLength.valueInSpecifiedUnits")))
		src.set(v)
		return goja.Undefined()
	})
	r.svgDefineAccessor(obj, "unitType", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(src.get().unit)
	}, nil)
	r.svgDefineAccessor(obj, "valueAsString", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(src.get().String())
	}, func(call goja.FunctionCall) goja.Value {
		s := call.Argument(0).String()
		v, ok := svgParseLength(s)
		if !ok {
			panic(r.newDOMExceptionValue("SyntaxError", "Failed to set the 'valueAsString' property on 'SVGLength': '"+s+"' is not a valid length."))
		}
		src.set(v)
		return goja.Undefined()
	})
	_ = obj.Set("convertToSpecifiedUnits", func(call goja.FunctionCall) goja.Value {
		target := int(call.Argument(0).ToInteger())
		v := src.get()
		relative := func(u int) bool { return u == svgLenPercentage || u == svgLenEms || u == svgLenExs }
		if relative(v.unit) || relative(target) {
			panic(r.newDOMExceptionValue("NotSupportedError", "Failed to execute 'convertToSpecifiedUnits' on 'SVGLength': Relative units are not supported."))
		}
		if target == svgLenUnknown {
			src.set(svgLenVal{num: v.num, unit: svgLenUnknown, suffix: v.suffix})
			return goja.Undefined()
		}
		user := r.svgLengthValue(v)
		nv := svgLenVal{num: float64(float32(r.svgLengthSpecifiedFromValue(user, target, ""))), unit: target}
		src.set(nv)
		return goja.Undefined()
	})
	_ = obj.Set("newValueSpecifiedUnits", func(call goja.FunctionCall) goja.Value {
		unit := int(call.Argument(0).ToInteger())
		v := svgLenVal{num: float64(float32(call.Argument(1).ToFloat())), unit: unit}
		if unit == svgLenPx {
			v.suffix = ""
		}
		src.set(v)
		return goja.Undefined()
	})
	return obj
}

func svgAngleObject(r *Runtime, src svgAngSource) *goja.Object {
	obj := r.svgNewValueObject("SVGAngle")
	if r.svgAngSources == nil {
		r.svgAngSources = make(map[*goja.Object]svgAngSource)
	}
	r.svgAngSources[obj] = src
	r.svgDefineAccessor(obj, "value", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(float64(float32(svgAngleToDeg(src.get()))))
	}, func(call goja.FunctionCall) goja.Value {
		v := src.get()
		deg := r.svgFloatStrict(call.Argument(0), "SVGAngle.value")
		v.num = float64(float32(svgAngleFromDeg(deg, v.unit)))
		src.set(v)
		return goja.Undefined()
	})
	r.svgDefineAccessor(obj, "valueInSpecifiedUnits", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(src.get().num)
	}, func(call goja.FunctionCall) goja.Value {
		v := src.get()
		v.num = float64(float32(r.svgFloatStrict(call.Argument(0), "SVGAngle.valueInSpecifiedUnits")))
		src.set(v)
		return goja.Undefined()
	})
	r.svgDefineAccessor(obj, "unitType", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(src.get().unit)
	}, nil)
	r.svgDefineAccessor(obj, "valueAsString", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(src.get().String())
	}, func(call goja.FunctionCall) goja.Value {
		s := call.Argument(0).String()
		v, ok := svgParseAngle(s)
		if !ok || v.unit == svgAngTurn {
			panic(r.newDOMExceptionValue("SyntaxError", "Failed to set the 'valueAsString' property on 'SVGAngle': '"+s+"' is not a valid angle."))
		}
		src.set(v)
		return goja.Undefined()
	})
	_ = obj.Set("convertToSpecifiedUnits", func(call goja.FunctionCall) goja.Value {
		target := int(call.Argument(0).ToInteger())
		if target < 0 || target > svgAngGrad {
			panic(r.newDOMExceptionValue("NotSupportedError", "Failed to execute 'convertToSpecifiedUnits' on 'SVGAngle': The provided unit type is not supported."))
		}
		v := src.get()
		if target == svgAngUnknown {
			src.set(svgAngVal{num: v.num, unit: svgAngUnknown})
			return goja.Undefined()
		}
		src.set(svgAngVal{num: float64(float32(svgAngleFromDeg(svgAngleToDeg(v), target))), unit: target})
		return goja.Undefined()
	})
	_ = obj.Set("newValueSpecifiedUnits", func(call goja.FunctionCall) goja.Value {
		unit := int(call.Argument(0).ToInteger())
		if unit < 0 || unit > svgAngGrad {
			panic(r.newDOMExceptionValue("NotSupportedError", "Failed to execute 'newValueSpecifiedUnits' on 'SVGAngle': The provided unit type is not supported."))
		}
		src.set(svgAngVal{num: float64(float32(call.Argument(1).ToFloat())), unit: unit})
		return goja.Undefined()
	})
	return obj
}

func svgNumberObject(r *Runtime, get func() float64, set func(float64)) *goja.Object {
	obj := r.svgNewValueObject("SVGNumber")
	if r.svgNumSources == nil {
		r.svgNumSources = make(map[*goja.Object]svgNumSource)
	}
	r.svgNumSources[obj] = svgNumSource{get: get, set: set}
	r.svgDefineAccessor(obj, "value", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(get())
	}, func(call goja.FunctionCall) goja.Value {
		set(r.svgFloatStrict(call.Argument(0), "SVGNumber.value"))
		return goja.Undefined()
	})
	return obj
}

type svgMatrixVal struct {
	a, b, c, d, e, f float64
}

func svgIdentityMatrix() svgMatrixVal {
	return svgMatrixVal{a: 1, d: 1}
}

func svgMatrixMultiply(m1, m2 svgMatrixVal) svgMatrixVal {
	return svgMatrixVal{
		a: m1.a*m2.a + m1.c*m2.b,
		b: m1.b*m2.a + m1.d*m2.b,
		c: m1.a*m2.c + m1.c*m2.d,
		d: m1.b*m2.c + m1.d*m2.d,
		e: m1.a*m2.e + m1.c*m2.f + m1.e,
		f: m1.b*m2.e + m1.d*m2.f + m1.f,
	}
}

func svgMatrixFromValue(v goja.Value) (svgMatrixVal, bool) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return svgMatrixVal{}, false
	}
	obj, ok := v.(*goja.Object)
	if !ok {
		return svgMatrixVal{}, false
	}
	get := func(name string) (float64, bool) {
		fv := obj.Get(name)
		if fv == nil || goja.IsUndefined(fv) || goja.IsNull(fv) {
			return 0, false
		}
		f := fv.ToFloat()
		if math.IsNaN(f) {
			return 0, false
		}
		return f, true
	}
	a, okA := get("a")
	b, okB := get("b")
	c, okC := get("c")
	d, okD := get("d")
	e, okE := get("e")
	f, okF := get("f")
	if !okA || !okB || !okC || !okD || !okE || !okF {
		return svgMatrixVal{}, false
	}
	return svgMatrixVal{a: a, b: b, c: c, d: d, e: e, f: f}, true
}
func svgMatrixObject(r *Runtime, get func() svgMatrixVal, set func(svgMatrixVal)) *goja.Object {
	obj := r.svgNewValueObject("SVGMatrix")
	for _, field := range []string{"a", "b", "c", "d", "e", "f"} {
		field := field
		r.svgDefineAccessor(obj, field, func(goja.FunctionCall) goja.Value {
			m := get()
			switch field {
			case "a":
				return r.vm.ToValue(m.a)
			case "b":
				return r.vm.ToValue(m.b)
			case "c":
				return r.vm.ToValue(m.c)
			case "d":
				return r.vm.ToValue(m.d)
			case "e":
				return r.vm.ToValue(m.e)
			default:
				return r.vm.ToValue(m.f)
			}
		}, func(call goja.FunctionCall) goja.Value {
			m := get()
			x := float64(float32(r.svgFloatStrict(call.Argument(0), "SVGMatrix."+field)))
			switch field {
			case "a":
				m.a = x
			case "b":
				m.b = x
			case "c":
				m.c = x
			case "d":
				m.d = x
			case "e":
				m.e = x
			default:
				m.f = x
			}
			set(m)
			return goja.Undefined()
		})
	}
	self := func() svgMatrixVal { return get() }
	_ = obj.Set("multiply", func(call goja.FunctionCall) goja.Value {
		other, ok := svgMatrixFromValue(call.Argument(0))
		if !ok {
			panic(r.vm.NewTypeError("Failed to execute 'multiply' on 'SVGMatrix': parameter 1 is not of type 'SVGMatrix'."))
		}
		res := svgMatrixMultiply(self(), other)
		return svgMatrixObject(r, func() svgMatrixVal { return res }, func(m svgMatrixVal) { res = m })
	})
	_ = obj.Set("inverse", func(goja.FunctionCall) goja.Value {
		m := self()
		det := m.a*m.d - m.b*m.c
		if det == 0 {
			panic(r.newDOMExceptionValue("SVGMatrix", "Failed to execute 'inverse' on 'SVGMatrix': The matrix cannot be inverted because it is singular."))
		}
		res := svgMatrixVal{
			a: m.d / det,
			b: -m.b / det,
			c: -m.c / det,
			d: m.a / det,
			e: (m.c*m.f - m.d*m.e) / det,
			f: (m.b*m.e - m.a*m.f) / det,
		}
		return svgMatrixObject(r, func() svgMatrixVal { return res }, func(m svgMatrixVal) { res = m })
	})
	_ = obj.Set("translate", func(call goja.FunctionCall) goja.Value {
		m := self()
		res := svgMatrixMultiply(m, svgMatrixVal{a: 1, d: 1, e: r.svgFloatStrict(call.Argument(0), "SVGMatrix.translate"), f: r.svgFloatStrict(call.Argument(1), "SVGMatrix.translate")})
		return svgMatrixObject(r, func() svgMatrixVal { return res }, func(m svgMatrixVal) { res = m })
	})
	_ = obj.Set("scale", func(call goja.FunctionCall) goja.Value {
		m := self()
		s := r.svgFloatStrict(call.Argument(0), "SVGMatrix.scale")
		res := svgMatrixMultiply(m, svgMatrixVal{a: s, d: s})
		return svgMatrixObject(r, func() svgMatrixVal { return res }, func(m svgMatrixVal) { res = m })
	})
	_ = obj.Set("scaleNonUniform", func(call goja.FunctionCall) goja.Value {
		m := self()
		res := svgMatrixMultiply(m, svgMatrixVal{a: r.svgFloatStrict(call.Argument(0), "SVGMatrix.scaleNonUniform"), d: r.svgFloatStrict(call.Argument(1), "SVGMatrix.scaleNonUniform")})
		return svgMatrixObject(r, func() svgMatrixVal { return res }, func(m svgMatrixVal) { res = m })
	})
	_ = obj.Set("rotate", func(call goja.FunctionCall) goja.Value {
		m := self()
		rad := r.svgFloatStrict(call.Argument(0), "SVGMatrix.rotate") * math.Pi / 180
		cos, sin := math.Cos(rad), math.Sin(rad)
		res := svgMatrixMultiply(m, svgMatrixVal{a: cos, b: sin, c: -sin, d: cos})
		return svgMatrixObject(r, func() svgMatrixVal { return res }, func(m svgMatrixVal) { res = m })
	})
	return obj
}

func svgStandaloneMatrixObject(r *Runtime, m svgMatrixVal) *goja.Object {
	state := m
	return svgMatrixObject(r, func() svgMatrixVal { return state }, func(v svgMatrixVal) { state = v })
}

type svgPointState struct{ x, y float64 }

func svgPointObject(r *Runtime, st *svgPointState) *goja.Object {
	return svgPointObjectTracked(r, st, nil)
}

func svgPointObjectTracked(r *Runtime, st *svgPointState, onChange func()) *goja.Object {
	obj := r.svgNewValueObject("SVGPoint")
	r.svgDefineAccessor(obj, "x", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(st.x)
	}, func(call goja.FunctionCall) goja.Value {
		st.x = r.svgFloatStrict(call.Argument(0), "SVGPoint.x")
		if onChange != nil {
			onChange()
		}
		return goja.Undefined()
	})
	r.svgDefineAccessor(obj, "y", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(st.y)
	}, func(call goja.FunctionCall) goja.Value {
		st.y = r.svgFloatStrict(call.Argument(0), "SVGPoint.y")
		if onChange != nil {
			onChange()
		}
		return goja.Undefined()
	})
	_ = obj.Set("matrixTransform", func(call goja.FunctionCall) goja.Value {
		m, ok := svgMatrixFromValue(call.Argument(0))
		if !ok {
			panic(r.vm.NewTypeError("Failed to execute 'matrixTransform' on 'SVGPoint': parameter 1 is not of type 'SVGMatrix'."))
		}
		return svgPointObject(r, &svgPointState{
			x: m.a*st.x + m.c*st.y + m.e,
			y: m.b*st.x + m.d*st.y + m.f,
		})
	})
	return obj
}

type svgRectVal struct{ x, y, width, height float64 }

func svgRectObject(r *Runtime, get func() svgRectVal, set func(svgRectVal)) *goja.Object {
	obj := r.svgNewValueObject("SVGRect")
	for _, field := range []string{"x", "y", "width", "height"} {
		field := field
		r.svgDefineAccessor(obj, field, func(goja.FunctionCall) goja.Value {
			rect := get()
			switch field {
			case "x":
				return r.vm.ToValue(rect.x)
			case "y":
				return r.vm.ToValue(rect.y)
			case "width":
				return r.vm.ToValue(rect.width)
			default:
				return r.vm.ToValue(rect.height)
			}
		}, func(call goja.FunctionCall) goja.Value {
			rect := get()
			x := r.svgFloatStrict(call.Argument(0), "SVGRect."+field)
			switch field {
			case "x":
				rect.x = x
			case "y":
				rect.y = x
			case "width":
				rect.width = x
			default:
				rect.height = x
			}
			set(rect)
			return goja.Undefined()
		})
	}
	return obj
}

const (
	svgTransformUnknown   = 0
	svgTransformMatrix    = 1
	svgTransformTranslate = 2
	svgTransformScale     = 3
	svgTransformRotate    = 4
	svgTransformSkewX     = 5
	svgTransformSkewY     = 6
)

type svgTransformState struct {
	typ      int
	angle    float64
	matrix   svgMatrixVal
	onChange func()
}

func (t *svgTransformState) setMatrix(m svgMatrixVal) {
	t.typ = svgTransformMatrix
	t.angle = 0
	t.matrix = m
	t.changed()
}

func (t *svgTransformState) setTranslate(tx, ty float64) {
	t.typ = svgTransformTranslate
	t.angle = 0
	t.matrix = svgMatrixVal{a: 1, d: 1, e: tx, f: ty}
	t.changed()
}

func (t *svgTransformState) setScale(sx, sy float64) {
	t.typ = svgTransformScale
	t.angle = 0
	t.matrix = svgMatrixVal{a: sx, d: sy}
	t.changed()
}

func (t *svgTransformState) setRotate(angle float64) {
	t.typ = svgTransformRotate
	t.angle = angle
	rad := angle * math.Pi / 180
	t.matrix = svgMatrixVal{a: math.Cos(rad), b: math.Sin(rad), c: -math.Sin(rad), d: math.Cos(rad)}
	t.changed()
}

func (t *svgTransformState) setSkewX(angle float64) {
	t.typ = svgTransformSkewX
	t.angle = angle
	t.matrix = svgMatrixVal{a: 1, c: math.Tan(angle * math.Pi / 180), d: 1}
	t.changed()
}

func (t *svgTransformState) setSkewY(angle float64) {
	t.typ = svgTransformSkewY
	t.angle = angle
	t.matrix = svgMatrixVal{a: 1, b: math.Tan(angle * math.Pi / 180), d: 1}
	t.changed()
}

func (t *svgTransformState) changed() {
	if t.onChange != nil {
		t.onChange()
	}
}

func svgTransformObject(r *Runtime, st *svgTransformState) *goja.Object {
	obj := r.svgNewValueObject("SVGTransform")
	if r.svgTransformSources == nil {
		r.svgTransformSources = make(map[*goja.Object]*svgTransformState)
	}
	r.svgTransformSources[obj] = st
	r.svgDefineAccessor(obj, "type", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(st.typ)
	}, nil)
	r.svgDefineAccessor(obj, "angle", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(st.angle)
	}, nil)
	r.svgDefineAccessor(obj, "matrix", func(goja.FunctionCall) goja.Value {
		return svgMatrixObject(r, func() svgMatrixVal { return st.matrix }, func(m svgMatrixVal) {
			st.matrix = m
			st.typ = svgTransformMatrix
			st.angle = 0
			st.changed()
		})
	}, nil)
	_ = obj.Set("setMatrix", func(call goja.FunctionCall) goja.Value {
		m, ok := svgMatrixFromValue(call.Argument(0))
		if !ok {
			panic(r.vm.NewTypeError("Failed to execute 'setMatrix' on 'SVGTransform': parameter 1 is not of type 'SVGMatrix'."))
		}
		st.setMatrix(m)
		return goja.Undefined()
	})
	_ = obj.Set("setTranslate", func(call goja.FunctionCall) goja.Value {
		st.setTranslate(r.svgFloatStrict(call.Argument(0), "SVGTransform.setTranslate"), r.svgFloatStrict(call.Argument(1), "SVGTransform.setTranslate"))
		return goja.Undefined()
	})
	_ = obj.Set("setScale", func(call goja.FunctionCall) goja.Value {
		st.setScale(r.svgFloatStrict(call.Argument(0), "SVGTransform.setScale"), r.svgFloatStrict(call.Argument(1), "SVGTransform.setScale"))
		return goja.Undefined()
	})
	_ = obj.Set("setRotate", func(call goja.FunctionCall) goja.Value {
		st.setRotate(r.svgFloatStrict(call.Argument(0), "SVGTransform.setRotate"))
		return goja.Undefined()
	})
	_ = obj.Set("setSkewX", func(call goja.FunctionCall) goja.Value {
		st.setSkewX(r.svgFloatStrict(call.Argument(0), "SVGTransform.setSkewX"))
		return goja.Undefined()
	})
	_ = obj.Set("setSkewY", func(call goja.FunctionCall) goja.Value {
		st.setSkewY(r.svgFloatStrict(call.Argument(0), "SVGTransform.setSkewY"))
		return goja.Undefined()
	})
	return obj
}

func svgTransformString(t *svgTransformState) string {
	nums := func(vals ...float64) string {
		parts := make([]string, len(vals))
		for i, v := range vals {
			parts[i] = svgFormatFloat(v)
		}
		return strings.Join(parts, " ")
	}
	switch t.typ {
	case svgTransformMatrix:
		return "matrix(" + nums(t.matrix.a, t.matrix.b, t.matrix.c, t.matrix.d, t.matrix.e, t.matrix.f) + ")"
	case svgTransformTranslate:
		return "translate(" + nums(t.matrix.e, t.matrix.f) + ")"
	case svgTransformScale:
		return "scale(" + nums(t.matrix.a, t.matrix.d) + ")"
	case svgTransformRotate:
		return "rotate(" + svgFormatFloat(t.angle) + ")"
	case svgTransformSkewX:
		return "skewX(" + svgFormatFloat(t.angle) + ")"
	case svgTransformSkewY:
		return "skewY(" + svgFormatFloat(t.angle) + ")"
	}
	return ""
}

func svgParseTransformList(s string) []*svgTransformState {
	var out []*svgTransformState
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '\f' || s[i] == ',') {
			i++
		}
		if i >= len(s) {
			break
		}
		start := i
		for i < len(s) && ((s[i] >= 'a' && s[i] <= 'z') || (s[i] >= 'A' && s[i] <= 'Z')) {
			i++
		}
		name := s[start:i]
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '\f') {
			i++
		}
		if i >= len(s) || s[i] != '(' {
			break
		}
		i++
		argStart := i
		depth := 1
		for i < len(s) && depth > 0 {
			if s[i] == '(' {
				depth++
			} else if s[i] == ')' {
				depth--
				if depth == 0 {
					break
				}
			}
			i++
		}
		if depth != 0 {
			break
		}
		argsStr := s[argStart:i]
		i++
		var args []float64
		valid := true
		for _, tok := range svgSplitListTokens(argsStr) {
			v, ok := svgParseStrictNumber(tok)
			if !ok {
				valid = false
				break
			}
			args = append(args, v)
		}
		if !valid {
			continue
		}
		st := &svgTransformState{}
		switch name {
		case "matrix":
			if len(args) == 6 {
				st.setMatrix(svgMatrixVal{a: args[0], b: args[1], c: args[2], d: args[3], e: args[4], f: args[5]})
			}
		case "translate":
			if len(args) >= 1 {
				ty := 0.0
				if len(args) > 1 {
					ty = args[1]
				}
				st.setTranslate(args[0], ty)
			}
		case "scale":
			if len(args) >= 1 {
				sy := args[0]
				if len(args) > 1 {
					sy = args[1]
				}
				st.setScale(args[0], sy)
			}
		case "rotate":
			if len(args) >= 1 {
				angle := args[0]
				st.setRotate(angle)
				if len(args) >= 3 {
					m := svgMatrixMultiply(svgMatrixVal{a: 1, d: 1, e: args[1], f: args[2]}, st.matrix)
					m = svgMatrixMultiply(m, svgMatrixVal{a: 1, d: 1, e: -args[1], f: -args[2]})
					st.matrix = m
					st.typ = svgTransformRotate
				}
			}
		case "skewX":
			if len(args) >= 1 {
				st.setSkewX(args[0])
			}
		case "skewY":
			if len(args) >= 1 {
				st.setSkewY(args[0])
			}
		default:
			continue
		}
		out = append(out, st)
	}
	return out
}

func svgSplitListTokens(s string) []string {
	var out []string
	cur := strings.Builder{}
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, ch := range s {
		switch ch {
		case ' ', '\t', '\n', '\r', '\f', ',':
			flush()
		default:
			cur.WriteRune(ch)
		}
	}
	flush()
	return out
}

type svgPARVal struct {
	align       string
	meetOrSlice string
}

var svgPARAligns = []string{"none", "xMinYMin", "xMidYMin", "xMaxYMin", "xMinYMid", "xMidYMid", "xMaxYMid", "xMinYMax", "xMidYMax", "xMaxYMax"}

const (
	svgPARUnknown     = 0
	svgPARNONE        = 1
	svgPARXMinYMin    = 2
	svgPARXMidYMin    = 3
	svgPARXMaxYMin    = 4
	svgPARXMinYMid    = 5
	svgPARXMidYMid    = 6
	svgPARXMaxYMid    = 7
	svgPARXMinYMax    = 8
	svgPARXMidYMax    = 9
	svgPARXMaxYMax    = 10
	svgPARMeetUnknown = 0
	svgPARMeet        = 1
	svgPARSlice       = 2
)

func svgPARDefault() svgPARVal {
	return svgPARVal{align: "xMidYMid", meetOrSlice: "meet"}
}

func svgParsePreserveAspectRatio(s string) svgPARVal {
	s = svgTrimWS(s)
	if s == "" {
		return svgPARDefault()
	}
	align := ""
	rest := ""
	for _, cand := range svgPARAligns {
		if strings.HasPrefix(s, cand) {
			align = cand
			rest = s[len(cand):]
			break
		}
	}
	if align == "" {
		return svgPARDefault()
	}
	rest = svgTrimWS(rest)
	meetOrSlice := "meet"
	if rest != "" {
		if strings.HasPrefix(rest, "meet") {
			meetOrSlice = "meet"
			rest = svgTrimWS(rest[len("meet"):])
		} else if strings.HasPrefix(rest, "slice") {
			meetOrSlice = "slice"
			rest = svgTrimWS(rest[len("slice"):])
		} else {
			return svgPARDefault()
		}
		if rest != "" {
			return svgPARDefault()
		}
	}
	if align == "none" {
		meetOrSlice = "meet"
	}
	return svgPARVal{align: align, meetOrSlice: meetOrSlice}
}

func (v svgPARVal) String() string {
	if v.align == "none" {
		return "none"
	}
	return v.align + " " + v.meetOrSlice
}

func svgPARAlignValue(align string) int {
	switch align {
	case "none":
		return svgPARNONE
	case "xMinYMin":
		return svgPARXMinYMin
	case "xMidYMin":
		return svgPARXMidYMin
	case "xMaxYMin":
		return svgPARXMaxYMin
	case "xMinYMid":
		return svgPARXMinYMid
	case "xMidYMid":
		return svgPARXMidYMid
	case "xMaxYMid":
		return svgPARXMaxYMid
	case "xMinYMax":
		return svgPARXMinYMax
	case "xMidYMax":
		return svgPARXMidYMax
	case "xMaxYMax":
		return svgPARXMaxYMax
	}
	return svgPARUnknown
}

func svgPARMeetValue(m string) int {
	switch m {
	case "meet":
		return svgPARMeet
	case "slice":
		return svgPARSlice
	}
	return svgPARMeetUnknown
}

func svgPARObject(r *Runtime, get func() svgPARVal, set func(svgPARVal)) *goja.Object {
	obj := r.svgNewValueObject("SVGPreserveAspectRatio")
	conv := func(arg goja.Value, ctx string) int64 {
		if arg == nil || goja.IsUndefined(arg) || goja.IsNull(arg) {
			panic(r.vm.NewTypeError("Failed to set the '" + ctx + "' property on 'SVGPreserveAspectRatio': The provided value is not of type 'unsigned short'."))
		}
		if _, isObj := arg.(*goja.Object); isObj {
			panic(r.vm.NewTypeError("Failed to set the '" + ctx + "' property on 'SVGPreserveAspectRatio': The provided value is not of type 'unsigned short'."))
		}
		f := arg.ToFloat()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			panic(r.vm.NewTypeError("Failed to set the '" + ctx + "' property on 'SVGPreserveAspectRatio': The provided value is not of type 'unsigned short'."))
		}
		return int64(f)
	}
	r.svgDefineAccessor(obj, "align", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(svgPARAlignValue(get().align))
	}, func(call goja.FunctionCall) goja.Value {
		v := get()
		switch conv(call.Argument(0), "align") {
		case svgPARNONE:
			v.align = "none"
		case svgPARXMinYMin:
			v.align = "xMinYMin"
		case svgPARXMidYMin:
			v.align = "xMidYMin"
		case svgPARXMaxYMin:
			v.align = "xMaxYMin"
		case svgPARXMinYMid:
			v.align = "xMinYMid"
		case svgPARXMidYMid:
			v.align = "xMidYMid"
		case svgPARXMaxYMid:
			v.align = "xMaxYMid"
		case svgPARXMinYMax:
			v.align = "xMinYMax"
		case svgPARXMidYMax:
			v.align = "xMidYMax"
		case svgPARXMaxYMax:
			v.align = "xMaxYMax"
		default:
			panic(r.vm.NewTypeError("Failed to set the 'align' property on 'SVGPreserveAspectRatio': The provided value is outside the range of the enumeration."))
		}
		set(v)
		return goja.Undefined()
	})
	r.svgDefineAccessor(obj, "meetOrSlice", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(svgPARMeetValue(get().meetOrSlice))
	}, func(call goja.FunctionCall) goja.Value {
		v := get()
		switch conv(call.Argument(0), "meetOrSlice") {
		case svgPARMeet:
			v.meetOrSlice = "meet"
		case svgPARSlice:
			v.meetOrSlice = "slice"
		default:
			panic(r.vm.NewTypeError("Failed to set the 'meetOrSlice' property on 'SVGPreserveAspectRatio': The provided value is outside the range of the enumeration."))
		}
		set(v)
		return goja.Undefined()
	})
	return obj
}
