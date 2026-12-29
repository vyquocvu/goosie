package js

import (
	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) domError(name, msg string) *goja.Object {
	if constructor, ok := goja.AssertConstructor(r.vm.Get("DOMException")); ok {
		if exception, err := constructor(nil, r.vm.ToValue(msg), r.vm.ToValue(name)); err == nil {
			return exception
		}
	}
	e := r.vm.NewTypeError(msg)
	_ = e.Set("name", name)
	return e
}

func (r *Runtime) queueFullscreenChange() {
	r.queueMicrotask(func() error {
		if r.domDoc != nil {
			r.dispatchWithWindowStep(&r.domDoc.Node, dom.NewTrustedEvent("fullscreenchange", false, false))
		}
		return nil
	})
}
