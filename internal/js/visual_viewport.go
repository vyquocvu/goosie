package js

import (
	"math"

	"github.com/dop251/goja"
)

type visualViewportState struct {
	scale   float64
	offsetX float64
	offsetY float64
	width   float64
	height  float64
}

func (r *Runtime) ensureVisualViewportState() *visualViewportState {
	if r.visualViewport == nil {
		r.visualViewport = &visualViewportState{scale: 1}
	}
	return r.visualViewport
}

func (r *Runtime) setupVisualViewport(win *goja.Object) {
	vv := r.vm.NewObject()
	r.initializeGenericEventTarget(vv)
	// Ensure EventTarget methods are present even if proto was not wired yet.
	if vv.Get("addEventListener") == nil || goja.IsUndefined(vv.Get("addEventListener")) {
		_ = vv.Set("addEventListener", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			r.addGenericEventListener(call)
			return goja.Undefined()
		}))
		_ = vv.Set("removeEventListener", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			r.jsRemoveGenericEventListener(call)
			return goja.Undefined()
		}))
		_ = vv.Set("dispatchEvent", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return r.dispatchGenericEvent(call)
		}))
	}
	r.visualViewportObj = vv
	_ = r.ensureVisualViewportState()

	getScale := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.visualViewportMu.Lock()
		scale := r.ensureVisualViewportState().scale
		r.visualViewportMu.Unlock()
		return r.vm.ToValue(scale)
	})
	getOffsetLeft := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.visualViewportMu.Lock()
		v := r.ensureVisualViewportState().offsetX
		r.visualViewportMu.Unlock()
		return r.vm.ToValue(v)
	})
	getOffsetTop := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.visualViewportMu.Lock()
		v := r.ensureVisualViewportState().offsetY
		r.visualViewportMu.Unlock()
		return r.vm.ToValue(v)
	})
	getPageLeft := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.visualViewportMu.Lock()
		v := r.ensureVisualViewportState().offsetX
		r.visualViewportMu.Unlock()
		return r.vm.ToValue(r.WindowScrollX() + v)
	})
	getPageTop := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.visualViewportMu.Lock()
		v := r.ensureVisualViewportState().offsetY
		r.visualViewportMu.Unlock()
		return r.vm.ToValue(r.WindowScrollY() + v)
	})
	getWidth := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.visualViewportMu.Lock()
		st := r.ensureVisualViewportState()
		w := st.width
		scale := st.scale
		r.visualViewportMu.Unlock()
		if w <= 0 {
			r.viewportMu.Lock()
			w = float64(r.viewportWidth)
			r.viewportMu.Unlock()
		}
		if scale > 0 {
			w = w / scale
		}
		return r.vm.ToValue(w)
	})
	getHeight := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.visualViewportMu.Lock()
		st := r.ensureVisualViewportState()
		h := st.height
		scale := st.scale
		r.visualViewportMu.Unlock()
		if h <= 0 {
			r.viewportMu.Lock()
			h = float64(r.viewportHeight)
			r.viewportMu.Unlock()
		}
		if scale > 0 {
			h = h / scale
		}
		return r.vm.ToValue(h)
	})

	_ = vv.DefineAccessorProperty("offsetLeft", getOffsetLeft, goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = vv.DefineAccessorProperty("offsetTop", getOffsetTop, goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = vv.DefineAccessorProperty("pageLeft", getPageLeft, goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = vv.DefineAccessorProperty("pageTop", getPageTop, goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = vv.DefineAccessorProperty("width", getWidth, goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = vv.DefineAccessorProperty("height", getHeight, goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = vv.DefineAccessorProperty("scale", getScale, goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)

	var onscroll, onscrollend goja.Value = goja.Null(), goja.Null()
	_ = vv.DefineAccessorProperty("onscroll", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return onscroll
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			onscroll = call.Arguments[0]
		} else {
			onscroll = goja.Null()
		}
		return goja.Undefined()
	}), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = vv.DefineAccessorProperty("onscrollend", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return onscrollend
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			onscrollend = call.Arguments[0]
		} else {
			onscrollend = goja.Null()
		}
		return goja.Undefined()
	}), goja.FLAG_FALSE, goja.FLAG_TRUE)

	_ = win.Set("visualViewport", vv)
}

func (r *Runtime) syncVisualViewportSize(width, height float64) {
	r.visualViewportMu.Lock()
	st := r.ensureVisualViewportState()
	st.width = width
	st.height = height
	r.visualViewportMu.Unlock()
}

func (r *Runtime) VisualViewportScale() float64 {
	if r == nil {
		return 1
	}
	r.visualViewportMu.Lock()
	st := r.ensureVisualViewportState()
	scale := st.scale
	r.visualViewportMu.Unlock()
	if scale <= 0 {
		return 1
	}
	return scale
}

func (r *Runtime) SetVisualViewportScaleOffset(scale, offsetX, offsetY float64) {
	r.visualViewportMu.Lock()
	st := r.ensureVisualViewportState()
	if scale < 1 {
		scale = 1
	}
	st.scale = scale
	st.offsetX = offsetX
	st.offsetY = offsetY
	r.visualViewportMu.Unlock()
}

func (r *Runtime) visualViewportMaxOffsetsLocked(st *visualViewportState) (float64, float64) {
	scale := st.scale
	layoutW := st.width
	layoutH := st.height
	if layoutW <= 0 {
		r.viewportMu.Lock()
		layoutW = float64(r.viewportWidth)
		r.viewportMu.Unlock()
	}
	if layoutH <= 0 {
		r.viewportMu.Lock()
		layoutH = float64(r.viewportHeight)
		r.viewportMu.Unlock()
	}
	if scale <= 1 {
		return 0, 0
	}
	maxX := layoutW - layoutW/scale
	maxY := layoutH - layoutH/scale
	if maxX < 0 {
		maxX = 0
	}
	if maxY < 0 {
		maxY = 0
	}
	return maxX, maxY
}

func (r *Runtime) PanVisualViewportBy(dx, dy float64) (moved bool, atXEdge bool, atYEdge bool, overflowX float64, overflowY float64) {
	r.visualViewportMu.Lock()
	st := r.ensureVisualViewportState()
	maxX, maxY := r.visualViewportMaxOffsetsLocked(st)
	oldX, oldY := st.offsetX, st.offsetY
	newX := oldX + dx
	newY := oldY + dy
	if newX < 0 {
		overflowX = newX
		newX = 0
	} else if newX > maxX {
		overflowX = newX - maxX
		newX = maxX
	}
	if newY < 0 {
		overflowY = newY
		newY = 0
	} else if newY > maxY {
		overflowY = newY - maxY
		newY = maxY
	}
	st.offsetX = newX
	st.offsetY = newY
	moved = newX != oldX || newY != oldY
	atXEdge = newX == 0 || newX == maxX
	atYEdge = newY == 0 || newY == maxY
	r.visualViewportMu.Unlock()
	_ = atXEdge
	_ = atYEdge
	return
}

func (r *Runtime) ZoomVisualViewport(scaleFactor, centerX, centerY float64) bool {
	r.visualViewportMu.Lock()
	st := r.ensureVisualViewportState()
	oldScale := st.scale
	newScale := oldScale * scaleFactor
	if newScale < 1 {
		newScale = 1
	}
	if newScale > 1.3 {
		newScale = 1.3
	}
	if math.Abs(newScale-oldScale) < 1e-6 {
		r.visualViewportMu.Unlock()
		return false
	}
	contentX := st.offsetX + centerX/oldScale
	contentY := st.offsetY + centerY/oldScale
	st.scale = newScale
	maxX, maxY := r.visualViewportMaxOffsetsLocked(st)
	st.offsetX = contentX - centerX/newScale
	st.offsetY = contentY - centerY/newScale
	if st.offsetX < 0 {
		st.offsetX = 0
	}
	if st.offsetX > maxX {
		st.offsetX = maxX
	}
	if st.offsetY < 0 {
		st.offsetY = 0
	}
	if st.offsetY > maxY {
		st.offsetY = maxY
	}
	r.visualViewportMu.Unlock()
	return true
}

func (r *Runtime) DispatchVisualViewportEvent(typ string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	obj := r.visualViewportObj
	r.mu.Unlock()
	if obj == nil {
		return
	}
	r.dispatchSimpleEventToTarget(obj, typ)
}

func (r *Runtime) dispatchSimpleEventToTarget(target *goja.Object, typ string) {
	ctor, _ := r.vm.Get("Event").(*goja.Object)
	var evtVal goja.Value
	if ctor != nil {
		v, err := r.vm.New(ctor, r.vm.ToValue(typ))
		if err == nil {
			evtVal = v
		}
	}
	if evtVal == nil {
		o := r.vm.NewObject()
		_ = o.Set("type", typ)
		_ = o.Set("bubbles", false)
		_ = o.Set("cancelable", false)
		evtVal = o
	}
	// Fire on* handler (not wired to generic dispatch for this plain object).
	handlerName := "on" + typ
	if handler := target.Get(handlerName); handler != nil && !goja.IsUndefined(handler) && !goja.IsNull(handler) {
		if fn, ok := goja.AssertFunction(handler); ok {
			_, _ = fn(target, evtVal)
		}
	}
	if dispatch, ok := goja.AssertFunction(target.Get("dispatchEvent")); ok {
		_, _ = dispatch(target, evtVal)
	}
}

func (r *Runtime) BeginVisualViewportScroll() {
	r.visualViewportMu.Lock()
	r.visualViewportScroll = false
	r.visualViewportMu.Unlock()
}

func (r *Runtime) MarkVisualViewportScrolled() {
	r.visualViewportMu.Lock()
	r.visualViewportScroll = true
	r.visualViewportMu.Unlock()
}

func (r *Runtime) ConsumeVisualViewportScrolled() bool {
	r.visualViewportMu.Lock()
	v := r.visualViewportScroll
	r.visualViewportScroll = false
	r.visualViewportMu.Unlock()
	return v
}
