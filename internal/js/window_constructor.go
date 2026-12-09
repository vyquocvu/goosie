package js

import (
	"github.com/dop251/goja"
)

func (r *Runtime) setupWindowConstructor(win *goja.Object) {
	proto := r.vm.NewObject()
	r.windowProto = proto
	r.defineInterfaceToStringTag("Window", proto)
	if r.ifaceCtors == nil {
		r.ifaceCtors = make(map[string]*goja.Object)
	}
	ctor := r.defineConstructor("Window", proto)
	if ctor != nil {
		_ = win.Set("Window", ctor)
	}
	_ = win.SetPrototype(proto)
	_ = win.DeleteSymbol(goja.SymToStringTag)
}

func (r *Runtime) linkWindowPrototype() {
	if r == nil || r.windowProto == nil || r.eventTargetProto == nil {
		return
	}
	_ = r.windowProto.SetPrototype(r.eventTargetProto)
}

func (r *Runtime) scrubWindowConstructorForWorker(global *goja.Object) {
	if r == nil || global == nil {
		return
	}
	_ = global.Delete("Window")
	if objectValue := r.vm.Get("Object"); objectValue != nil && !goja.IsUndefined(objectValue) {
		if objectProto, ok := objectValue.ToObject(r.vm).Get("prototype").(*goja.Object); ok && objectProto != nil {
			_ = global.SetPrototype(objectProto)
		}
	}
	_ = global.DefineDataPropertySymbol(goja.SymToStringTag, r.vm.ToValue("global"), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
}
