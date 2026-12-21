package js

import (
	"github.com/dop251/goja"
)

func (r *Runtime) setupWeakRef() {
	weakRefProto := r.vm.NewObject()
	r.defineInterfaceToStringTag("WeakRef", weakRefProto)
	_ = weakRefProto.Set("deref", func(call goja.FunctionCall) goja.Value {
		if self, ok := call.This.(*goja.Object); ok {
			if target := self.Get("__target__"); target != nil {
				return target
			}
		}
		return goja.Undefined()
	})
	weakRefCtor := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		target := call.Argument(0)
		if _, ok := target.(*goja.Object); !ok || goja.IsNull(target) || goja.IsUndefined(target) {
			panic(r.vm.NewTypeError("Invalid value used as weak ref target"))
		}
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(weakRefProto)
		_ = obj.DefineDataProperty("__target__", target, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
		return obj
	})
	_ = weakRefCtor.ToObject(r.vm).Set("prototype", weakRefProto)
	_ = weakRefProto.Set("constructor", weakRefCtor)
	_ = r.vm.Set("WeakRef", weakRefCtor)

	frProto := r.vm.NewObject()
	r.defineInterfaceToStringTag("FinalizationRegistry", frProto)
	_ = frProto.Set("register", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0)
		if _, ok := target.(*goja.Object); !ok || goja.IsNull(target) || goja.IsUndefined(target) {
			panic(r.vm.NewTypeError("Invalid value used in FinalizationRegistry.register"))
		}
		return goja.Undefined()
	})
	_ = frProto.Set("unregister", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(false)
	})
	frCtor := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		if _, ok := goja.AssertFunction(call.Argument(0)); !ok {
			panic(r.vm.NewTypeError("FinalizationRegistry cleanup callback must be a function"))
		}
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(frProto)
		return obj
	})
	_ = frCtor.ToObject(r.vm).Set("prototype", frProto)
	_ = frProto.Set("constructor", frCtor)
	_ = r.vm.Set("FinalizationRegistry", frCtor)

	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("WeakRef", weakRefCtor)
			_ = winObj.Set("FinalizationRegistry", frCtor)
		}
	}
}
