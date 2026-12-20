package js

import "github.com/dop251/goja"

func (r *Runtime) setupQueueMicrotask() {
	fn := func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'queueMicrotask': 1 argument required"))
		}
		callback, ok := goja.AssertFunction(call.Arguments[0])
		if !ok {
			panic(r.vm.NewTypeError("Failed to execute 'queueMicrotask': parameter 1 is not of type 'Function'"))
		}
		r.queueMicrotask(func() error {
			_, err := callback(goja.Undefined())
			return err
		})
		return goja.Undefined()
	}
	_ = r.installGlobal("queueMicrotask", r.vm.ToValue(fn))
}
