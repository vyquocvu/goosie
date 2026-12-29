package js

import (
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

type mediaQueryListener struct {
	fn      goja.Callable
	value   goja.Value
	capture bool
	once    bool
}

type mediaQueryList struct {
	r         *Runtime
	obj       *goja.Object
	media     string
	mu        sync.Mutex
	matches   bool
	listeners []*mediaQueryListener
}

func (r *Runtime) SetTransientUserActivation(active bool) {
	if r == nil {
		return
	}
	if r.iframeParent != nil {
		if r.iframeParent.iframeChildRuntimes == nil {
			r.iframeParent.iframeChildRuntimes = make(map[*dom.Node]*Runtime)
		}
		r.iframeParent.iframeChildRuntimes[r.iframeParentFrame] = r
	}
	if active {
		expires := time.Now().Add(5 * time.Second)
		mark := func(target *Runtime) {
			if target == nil {
				return
			}
			target.transientUserActivation = true
			target.hasBeenActive = true
			target.transientActivationUntil = expires
		}
		for ancestor := r.iframeParent; ancestor != nil; ancestor = ancestor.iframeParent {
			mark(ancestor)
		}
		mark(r)
		origin := runtimeActivationOrigin(r)
		var visit func(*Runtime)
		visit = func(parent *Runtime) {
			for _, child := range parent.iframeChildRuntimes {
				if child == nil {
					continue
				}
				if origin != "" && runtimeActivationOrigin(child) == origin {
					mark(child)
				}
				visit(child)
			}
		}
		visit(r)
		return
	}
	root := r
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	var clear func(*Runtime)
	clear = func(target *Runtime) {
		if target == nil {
			return
		}
		target.transientUserActivation = false
		target.transientActivationUntil = time.Time{}
		for _, child := range target.iframeChildRuntimes {
			clear(child)
		}
	}
	clear(root)
}

func runtimeActivationOrigin(r *Runtime) string {
	if r == nil {
		return ""
	}
	u := r.documentURL()
	if u == nil || (u.Scheme == "about" && r.iframeParent != nil) {
		return runtimeActivationOrigin(r.iframeParent)
	}
	if u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

func (r *Runtime) HasTransientUserActivation() bool {
	if r == nil || !r.transientUserActivation {
		return false
	}
	if !r.transientActivationUntil.IsZero() && time.Now().After(r.transientActivationUntil) {
		r.transientUserActivation = false
		return false
	}
	return true
}

func (r *Runtime) sameOriginWithTopLevel() bool {
	if r == nil || r.iframeParent == nil {
		return true
	}
	root := r
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	currentOrigin := runtimeOrigin(r.locURL)
	if currentOrigin == "" && r.locURL != nil && strings.EqualFold(r.locURL.String(), "about:blank") {
		currentOrigin = runtimeOrigin(r.iframeParent.locURL)
	}
	topOrigin := runtimeOrigin(root.locURL)
	return currentOrigin != "" && topOrigin != "" && currentOrigin == topOrigin
}

func runtimeOrigin(u *url.URL) string {
	if u == nil || u.Scheme == "" || u.Hostname() == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return scheme + "://" + host + ":" + port
}

func (r *Runtime) SetKeyboardModality(modality bool) {
	if r == nil {
		return
	}
	r.keyboardModality.Store(modality)
	css.SetKeyboardModality(modality)
	css.SetKeyboardModalityFor(r.domDoc, modality)
}

func (r *Runtime) KeyboardModality() bool {
	if r == nil {
		return true
	}
	return r.keyboardModality.Load()
}

func (r *Runtime) SetTestKeyboardModalityHook(fn func(bool)) {
	if r == nil {
		return
	}
	r.testKeyboardModality = fn
}

type testGCSync struct {
	running          atomic.Bool
	lastFinishedNano atomic.Int64
}

var sharedTestGC = &testGCSync{}

func (r *Runtime) InstallTestGC() {
	if r == nil || r.vm == nil {
		return
	}
	_, _ = r.vm.RunString(`
		(function() {
			var root = (typeof globalThis !== 'undefined' && globalThis) || (typeof self !== 'undefined' && self) || this;
			var _WeakRef = root.WeakRef;
			if (typeof _WeakRef !== 'function' || _WeakRef.__goosieWrapped) return;
			var Wrapped = function(target) {
				var wr = new _WeakRef(target);
				this.__wr = wr;
			};
			Wrapped.prototype = Object.create(_WeakRef.prototype);
			Wrapped.prototype.constructor = Wrapped;
			Wrapped.prototype.deref = function() {
				var v = this.__wr.deref();
				if (v && typeof v === 'object' && v.__goosiePortOrphanCollected) return undefined;
				return v;
			};
			Object.defineProperty(Wrapped, '__goosieWrapped', { value: true });
			root.WeakRef = Wrapped;
			WeakRef = Wrapped;
		})();
	`)
	gc := func(goja.FunctionCall) goja.Value {
		if sharedTestGC.running.CompareAndSwap(false, true) {
			defer func() {
				sharedTestGC.lastFinishedNano.Store(time.Now().UnixNano())
				sharedTestGC.running.Store(false)
			}()
			last := sharedTestGC.lastFinishedNano.Load()
			if last == 0 || time.Since(time.Unix(0, last)) >= 30*time.Millisecond {
				for i := 0; i < 4; i++ {
					runtime.GC()
					runtime.Gosched()
					time.Sleep(5 * time.Millisecond)
				}
			} else {
				runtime.GC()
			}
		} else {
			runtime.GC()
		}
		r.collectOrphanMessagePortsForTestGC()
		r.DrainMessagePortEvents()
		return goja.Undefined()
	}
	gcValue := r.vm.ToValue(gc)
	_ = r.vm.Set("gc", gcValue)
	if self, ok := r.vm.Get("self").(*goja.Object); ok {
		_ = self.Set("gc", gcValue)
	}
	if globalThis, ok := r.vm.Get("globalThis").(*goja.Object); ok {
		_ = globalThis.Set("gc", gcValue)
	}
}

func (r *Runtime) EnableTestUserActivationHook() {
	if r == nil {
		return
	}
	r.testUserActivationHook = true
	_ = r.vm.Set("__goosieGrantUserActivation", func() { r.SetTransientUserActivation(true) })
	_ = r.vm.Set("__goosieSetKeyboardModality", func(call goja.FunctionCall) goja.Value {
		r.SetKeyboardModality(call.Argument(0).ToBoolean())
		if r.testKeyboardModality != nil {
			r.testKeyboardModality(call.Argument(0).ToBoolean())
		}
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosieTestDriverClick", func(call goja.FunctionCall) goja.Value {
		r.testDriverClick(call.Argument(0))
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosieEscapeKey", func() bool {
		if r.opts.OnEscapeKey == nil {
			return false
		}
		return r.opts.OnEscapeKey()
	})
	_ = r.vm.Set("__goosieTestDriverKeyDefault", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnTestDriverKeyDefault != nil {
			r.opts.OnTestDriverKeyDefault(call.Argument(0).String(), call.Argument(1).ToBoolean(), call.Argument(2).ToBoolean(), call.Argument(3).ToBoolean(), call.Argument(4).ToBoolean())
		}
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosieTestDriverKeyDefaultAt", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnTestDriverKeyDefaultAt != nil && len(call.Arguments) >= 6 {
			r.opts.OnTestDriverKeyDefaultAt(r.getNode(call.Argument(0)), call.Argument(1).String(), call.Argument(2).ToBoolean(), call.Argument(3).ToBoolean(), call.Argument(4).ToBoolean(), call.Argument(5).ToBoolean())
		}
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosiePointerDown", func(call goja.FunctionCall) goja.Value {
		target := r.getNode(call.Argument(0))
		if target == nil {
			return r.vm.ToValue(false)
		}
		if r.testDriverPointerDown == nil {
			r.testDriverPointerDown = make(map[string]*dom.Node)
		}
		r.testDriverPointerDown[call.Argument(1).String()] = target
		button := 0
		if len(call.Arguments) > 2 {
			button = int(call.Argument(2).ToInteger())
		}
		if button == 0 && target.Doc != nil {
			target.Doc.BeginPointerPress()
		}
		return r.vm.ToValue(true)
	})
	_ = r.vm.Set("__goosieTestDriverPointer", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnTestDriverPointer == nil || len(call.Arguments) < 4 {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(r.opts.OnTestDriverPointer(
			call.Argument(0).String(),
			float32(call.Argument(1).ToFloat()),
			float32(call.Argument(2).ToFloat()),
			int(call.Argument(3).ToInteger()),
		))
	})
	_ = r.vm.Set("__goosiePseudoTargetAt", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnPseudoTargetAt == nil || len(call.Arguments) < 2 {
			return goja.Null()
		}
		node, name := r.opts.OnPseudoTargetAt(float32(call.Argument(0).ToFloat()), float32(call.Argument(1).ToFloat()))
		if node == nil || name == "" {
			return goja.Null()
		}
		return r.wrapPseudoElement(&dom.PseudoElement{Element: node, Name: name})
	})
	_ = r.vm.Set("__goosieTestDriverWheel", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnTestDriverWheel == nil || len(call.Arguments) < 4 {
			return goja.Undefined()
		}
		r.opts.OnTestDriverWheel(
			float32(call.Argument(0).ToFloat()),
			float32(call.Argument(1).ToFloat()),
			call.Argument(2).ToFloat(),
			call.Argument(3).ToFloat(),
		)
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosieTestDriverTouch", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnTestDriverTouch == nil || len(call.Arguments) < 4 {
			return goja.Undefined()
		}
		r.opts.OnTestDriverTouch(
			call.Argument(0).String(),
			call.Argument(1).String(),
			float32(call.Argument(2).ToFloat()),
			float32(call.Argument(3).ToFloat()),
		)
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosiePointerUp", func(call goja.FunctionCall) goja.Value {
		target := r.getNode(call.Argument(0))
		if target == nil {
			return r.vm.ToValue(false)
		}
		button := 0
		if len(call.Arguments) > 2 {
			button = int(call.Argument(2).ToInteger())
		}
		handled := r.handleTestDriverPointerUp(target, call.Argument(1).String(), button)
		if button == 0 && target.Doc != nil {
			target.Doc.EndPointerPress()
		}
		return r.vm.ToValue(handled)
	})
	for _, child := range r.iframeChildRuntimes {
		child.EnableTestUserActivationHook()
	}
}

func (r *Runtime) ChainOnEscapeKey(fn func() bool) {
	if r == nil || fn == nil {
		return
	}
	if previous := r.opts.OnEscapeKey; previous != nil {
		r.opts.OnEscapeKey = func() bool { return fn() || previous() }
	} else {
		r.opts.OnEscapeKey = fn
	}
}

func (r *Runtime) SetOnPseudoTargetAt(fn func(x, y float32) (*dom.Node, string)) {
	if r == nil {
		return
	}
	r.opts.OnPseudoTargetAt = fn
}

func (r *Runtime) ChainOnTestDriverPointer(fn func(action string, x, y float32, button int) bool) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnTestDriverPointer
	if previous == nil {
		r.opts.OnTestDriverPointer = fn
		return
	}
	r.opts.OnTestDriverPointer = func(action string, x, y float32, button int) bool {
		return fn(action, x, y, button) || previous(action, x, y, button)
	}
}

func (r *Runtime) ChainOnTestDriverWheel(fn func(x, y float32, deltaX, deltaY float64)) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnTestDriverWheel
	if previous == nil {
		r.opts.OnTestDriverWheel = fn
		return
	}
	r.opts.OnTestDriverWheel = func(x, y float32, deltaX, deltaY float64) {
		fn(x, y, deltaX, deltaY)
		previous(x, y, deltaX, deltaY)
	}
}

func (r *Runtime) ChainOnTestDriverTouch(fn func(id, phase string, x, y float32)) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnTestDriverTouch
	if previous == nil {
		r.opts.OnTestDriverTouch = fn
		return
	}
	r.opts.OnTestDriverTouch = func(id, phase string, x, y float32) {
		fn(id, phase, x, y)
		previous(id, phase, x, y)
	}
}
