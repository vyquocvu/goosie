package js

import (
	"fmt"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) WheelListenerState(target *dom.Node) (hasWheel, cancelableByListener bool) {
	matches := func(typ string, passive bool) {
		switch typ {
		case "wheel":
			hasWheel = true
			if !passive {
				cancelableByListener = true
			}
		case "mousewheel":
			if !passive {
				cancelableByListener = true
			}
		}
	}
	for node := target; node != nil; node = node.Parent {
		for _, listener := range dom.GetNodeListeners(node) {
			matches(listener.Type, listener.Passive)
		}
	}
	r.winMu.Lock()
	defer r.winMu.Unlock()
	for _, listener := range r.winListeners {
		matches(listener.typ, listener.passive)
	}
	return hasWheel, cancelableByListener
}

func (r *Runtime) DispatchTrustedWheel(target *dom.Node, x, y float32, deltaX, deltaY float64) bool {
	hasWheel, cancelable := r.WheelListenerState(target)
	if !hasWheel {
		mousewheel := dom.NewTrustedWheelEvent("mousewheel", deltaX, deltaY, float64(x), float64(y))
		mousewheel.SetScrollCancelableByListener(cancelable)
		if !r.dispatchWithWindowStep(target, mousewheel) {
			return false
		}
	}
	wheel := dom.NewTrustedWheelEvent("wheel", deltaX, deltaY, float64(x), float64(y))
	wheel.SetScrollCancelableByListener(cancelable)
	return r.dispatchWithWindowStep(target, wheel)
}

func (r *Runtime) nameConstructor(name string, native goja.Value) goja.Value {
	functionCtor := r.vm.Get("Function")
	createWrapper, ok := goja.AssertFunction(functionCtor)
	if !ok {
		return native
	}
	body := fmt.Sprintf("return function %s() { return Reflect.construct(native, arguments, %s); }", name, name)
	factoryValue, err := createWrapper(functionCtor, r.vm.ToValue("native"), r.vm.ToValue(body))
	if err != nil {
		return native
	}
	factory, ok := goja.AssertFunction(factoryValue)
	if !ok {
		return native
	}
	wrapped, err := factory(goja.Undefined(), native)
	if err != nil {
		return native
	}
	return wrapped
}
