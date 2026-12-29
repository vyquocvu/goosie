package js

import (
	"math"
	"sync"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
)

type canvasGradientData struct {
	mu    sync.Mutex
	kind  string
	args  []float64
	stops []gradientStop
}

type gradientStop struct {
	offset float64
	color  string
}

func (r *Runtime) newCanvasGradient(kind string, args []float64) *goja.Object {
	gData := &canvasGradientData{kind: kind, args: args}
	obj := r.vm.NewObject()
	_ = obj.Set("__is_gradient__", true)
	_ = obj.Set("__kind__", kind)
	_ = obj.Set("__gradient_snapshot__", func() []float64 {
		gData.mu.Lock()
		defer gData.mu.Unlock()
		type stopData struct {
			offset float64
			color  [4]float64
		}
		stops := make([]stopData, 0, len(gData.stops))
		for _, stop := range gData.stops {
			if !canvasFinite(stop.offset) {
				continue
			}
			parsed, ok := css.ParseColor(stop.color)
			if !ok {
				continue
			}
			offset := math.Max(0, math.Min(1, stop.offset))
			stops = append(stops, stopData{offset: offset, color: [4]float64{float64(parsed.R), float64(parsed.G), float64(parsed.B), float64(parsed.A)}})
		}
		padded := make([]float64, len(gData.args))
		copy(padded, gData.args)
		switch gData.kind {
		case "radial":
			for len(padded) < 6 {
				padded = append(padded, 0)
			}
			enc := []float64{2, padded[0], padded[1], padded[2], padded[3], padded[4], padded[5], float64(len(stops))}
			for _, stop := range stops {
				enc = append(enc, stop.offset, stop.color[0], stop.color[1], stop.color[2], stop.color[3])
			}
			return enc
		case "conic":
			for len(padded) < 3 {
				padded = append(padded, 0)
			}
			enc := []float64{3, padded[0], padded[1], padded[2], float64(len(stops))}
			for _, stop := range stops {
				enc = append(enc, stop.offset, stop.color[0], stop.color[1], stop.color[2], stop.color[3])
			}
			return enc
		default:
			for len(padded) < 4 {
				padded = append(padded, 0)
			}
			enc := []float64{1, padded[0], padded[1], padded[2], padded[3], float64(len(stops))}
			for _, stop := range stops {
				enc = append(enc, stop.offset, stop.color[0], stop.color[1], stop.color[2], stop.color[3])
			}
			return enc
		}
	})
	_ = obj.Set("addColorStop", func(call goja.FunctionCall) goja.Value {
		offset := 0.0
		color := ""
		if len(call.Arguments) >= 1 {
			offset = call.Arguments[0].ToFloat()
		}
		if len(call.Arguments) >= 2 {
			color = call.Arguments[1].String()
		}
		gData.mu.Lock()
		gData.stops = append(gData.stops, gradientStop{offset: offset, color: color})
		gData.mu.Unlock()
		return goja.Undefined()
	})
	return obj
}

func (r *Runtime) setupCanvasGradient() {
	ctor := func(call goja.ConstructorCall) *goja.Object {
		return r.newCanvasGradient("linear", nil)
	}
	ctorVal := r.vm.ToValue(ctor)
	_ = r.vm.Set("CanvasGradient", ctorVal)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("CanvasGradient", ctorVal)
		}
	}
}

type canvasPatternData struct {
	mu         sync.Mutex
	image      interface{}
	repetition string
	matrix     []float64
}

func (r *Runtime) newCanvasPattern(image interface{}, repetition string) *goja.Object {
	pData := &canvasPatternData{image: image, repetition: repetition}
	obj := r.vm.NewObject()
	_ = obj.Set("__is_pattern__", true)
	_ = obj.Set("setTransform", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) >= 1 {
			if domMatrix, ok := call.Arguments[0].Export().([]float64); ok {
				pData.mu.Lock()
				pData.matrix = domMatrix
				pData.mu.Unlock()
			}
		}
		return goja.Undefined()
	})
	return obj
}

func (r *Runtime) setupCanvasPattern() {
	ctor := func(call goja.ConstructorCall) *goja.Object {
		return r.newCanvasPattern(nil, "repeat")
	}
	ctorVal := r.vm.ToValue(ctor)
	_ = r.vm.Set("CanvasPattern", ctorVal)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("CanvasPattern", ctorVal)
		}
	}
}

type path2DData struct {
	mu  sync.Mutex
	ops []canvasDrawOp
}

func (r *Runtime) appendPath2DOp(data *path2DData, op canvasDrawOp) {
	if len(data.ops) >= maxCanvasOps {
		panic(r.vm.NewTypeError("Canvas path operation limit exceeded"))
	}
	data.ops = append(data.ops, op)
}

func (r *Runtime) setupPath2D() {
	path2DCtor := func(call goja.ConstructorCall) *goja.Object {
		pData := &path2DData{}
		if len(call.Arguments) > 0 {
			if existing, ok := call.Arguments[0].(*goja.Object); ok {
				if pOpsVal := existing.Get("__path_ops__"); pOpsVal != nil && !goja.IsUndefined(pOpsVal) {
					if fn, ok := goja.AssertFunction(pOpsVal); ok {
						if res, err := fn(existing); err == nil {
							if existingOps, ok := res.Export().([]canvasDrawOp); ok {
								pData.ops = append(pData.ops, existingOps...)
							}
						}
					}
				}
			}
		}
		obj := call.This
		_ = obj.Set("__is_path2d__", true)
		_ = obj.Set("__path_ops__", func() []canvasDrawOp {
			pData.mu.Lock()
			defer pData.mu.Unlock()
			cp := make([]canvasDrawOp, len(pData.ops))
			copy(cp, pData.ops)
			return cp
		})
		_ = obj.Set("beginPath", func(call goja.FunctionCall) goja.Value {
			pData.mu.Lock()
			pData.ops = nil
			pData.mu.Unlock()
			return goja.Undefined()
		})
		_ = obj.Set("closePath", func(call goja.FunctionCall) goja.Value {
			pData.mu.Lock()
			r.appendPath2DOp(pData, canvasDrawOp{Method: "closePath"})
			pData.mu.Unlock()
			return goja.Undefined()
		})
		_ = obj.Set("moveTo", func(call goja.FunctionCall) goja.Value {
			args, ok := parseCanvasFloatArgs(call, 2)
			if !ok {
				return goja.Undefined()
			}
			pData.mu.Lock()
			r.appendPath2DOp(pData, canvasDrawOp{Method: "moveTo", Args: []interface{}{args[0], args[1]}})
			pData.mu.Unlock()
			return goja.Undefined()
		})
		_ = obj.Set("lineTo", func(call goja.FunctionCall) goja.Value {
			args, ok := parseCanvasFloatArgs(call, 2)
			if !ok {
				return goja.Undefined()
			}
			pData.mu.Lock()
			r.appendPath2DOp(pData, canvasDrawOp{Method: "lineTo", Args: []interface{}{args[0], args[1]}})
			pData.mu.Unlock()
			return goja.Undefined()
		})
		_ = obj.Set("arc", func(call goja.FunctionCall) goja.Value {
			args, ok := parseCanvasFloatArgs(call, 6)
			if !ok {
				return goja.Undefined()
			}
			if args[2] < 0 {
				panic(r.domError("IndexSizeError", "Canvas arc radius must not be negative"))
			}
			counterclockwise := false
			if len(call.Arguments) >= 6 {
				counterclockwise = call.Arguments[5].ToBoolean()
			}
			pData.mu.Lock()
			r.appendPath2DOp(pData, canvasDrawOp{Method: "arc", Args: []interface{}{args[0], args[1], args[2], args[3], args[4], counterclockwise}})
			pData.mu.Unlock()
			return goja.Undefined()
		})
		_ = obj.Set("rect", func(call goja.FunctionCall) goja.Value {
			args, ok := parseCanvasFloatArgs(call, 4)
			if !ok {
				return goja.Undefined()
			}
			pData.mu.Lock()
			r.appendPath2DOp(pData, canvasDrawOp{Method: "rect", Args: []interface{}{args[0], args[1], args[2], args[3]}})
			pData.mu.Unlock()
			return goja.Undefined()
		})
		_ = obj.Set("roundRect", func(call goja.FunctionCall) goja.Value {
			args, ok := parseCanvasFloatArgs(call, 4)
			if !ok {
				return goja.Undefined()
			}
			radius, ok := canvasRoundRectRadius(call, 4)
			if !ok {
				return goja.Undefined()
			}
			pData.mu.Lock()
			r.appendPath2DOp(pData, canvasDrawOp{Method: "roundRect", Args: []interface{}{args[0], args[1], args[2], args[3], radius}})
			pData.mu.Unlock()
			return goja.Undefined()
		})
		_ = obj.Set("bezierCurveTo", func(call goja.FunctionCall) goja.Value {
			args, ok := parseCanvasFloatArgs(call, 6)
			if !ok {
				return goja.Undefined()
			}
			pData.mu.Lock()
			r.appendPath2DOp(pData, canvasDrawOp{Method: "bezierCurveTo", Args: []interface{}{args[0], args[1], args[2], args[3], args[4], args[5]}})
			pData.mu.Unlock()
			return goja.Undefined()
		})
		_ = obj.Set("quadraticCurveTo", func(call goja.FunctionCall) goja.Value {
			args, ok := parseCanvasFloatArgs(call, 4)
			if !ok {
				return goja.Undefined()
			}
			pData.mu.Lock()
			r.appendPath2DOp(pData, canvasDrawOp{Method: "quadraticCurveTo", Args: []interface{}{args[0], args[1], args[2], args[3]}})
			pData.mu.Unlock()
			return goja.Undefined()
		})
		_ = obj.Set("ellipse", func(call goja.FunctionCall) goja.Value {
			args, ok := parseCanvasFloatArgs(call, 8)
			if !ok {
				return goja.Undefined()
			}
			if args[2] < 0 || args[3] < 0 {
				panic(r.domError("IndexSizeError", "Canvas ellipse radii must not be negative"))
			}
			counterclockwise := false
			if len(call.Arguments) >= 8 {
				counterclockwise = call.Arguments[7].ToBoolean()
			}
			pData.mu.Lock()
			r.appendPath2DOp(pData, canvasDrawOp{Method: "ellipse", Args: []interface{}{args[0], args[1], args[2], args[3], args[4], args[5], args[6], counterclockwise}})
			pData.mu.Unlock()
			return goja.Undefined()
		})
		_ = obj.Set("addPath", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) > 0 {
				if other, ok := call.Arguments[0].(*goja.Object); ok {
					if pOpsVal := other.Get("__path_ops__"); pOpsVal != nil && !goja.IsUndefined(pOpsVal) {
						if fn, ok := goja.AssertFunction(pOpsVal); ok {
							if res, err := fn(other); err == nil {
								if ops, ok := res.Export().([]canvasDrawOp); ok {
									pData.mu.Lock()
									for _, op := range ops {
										r.appendPath2DOp(pData, op)
									}
									pData.mu.Unlock()
								}
							}
						}
					}
				}
			}
			return goja.Undefined()
		})
		return nil
	}
	ctorVal := r.vm.ToValue(path2DCtor)
	_ = r.vm.Set("Path2D", ctorVal)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("Path2D", ctorVal)
		}
	}
}
