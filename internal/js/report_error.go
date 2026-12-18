package js

import "github.com/dop251/goja"

func (r *Runtime) setupReportError() {
	_ = r.installGlobal("reportError", r.nativeNamedFunction("reportError", "reportError", 1, func(call goja.FunctionCall) goja.Value {
		r.reportErrorValue(call.Argument(0))
		return goja.Undefined()
	}))
}

func (r *Runtime) reportErrorValue(value goja.Value) {
	message := errorEventMessage(value)
	filename, lineno, colno := r.errorEventLocation()

	constructor, ok := goja.AssertConstructor(r.vm.Get("ErrorEvent"))
	if !ok {
		r.reportErrorToConsole(message)
		return
	}
	init := r.vm.NewObject()
	_ = init.Set("cancelable", true)
	_ = init.Set("message", message)
	_ = init.Set("filename", filename)
	_ = init.Set("lineno", int64(lineno))
	_ = init.Set("colno", int64(colno))
	_ = init.Set("error", value)
	event, err := constructor(nil, r.vm.ToValue("error"), init)
	if err != nil || event == nil {
		r.reportErrorToConsole(message)
		return
	}
	_ = event.Set("error", value)
	result := r.jsWindowDispatchEvent(goja.FunctionCall{This: r.vm.GlobalObject(), Arguments: []goja.Value{event}})
	if result == nil || result.ToBoolean() {
		r.reportErrorToConsole(message)
	}
}

func errorEventMessage(value goja.Value) string {
	if value == nil || goja.IsUndefined(value) {
		return "Uncaught undefined"
	}
	if goja.IsNull(value) {
		return "Uncaught null"
	}
	if object, ok := value.(*goja.Object); ok {
		name := ""
		if property := object.Get("name"); property != nil && !goja.IsUndefined(property) && !goja.IsNull(property) {
			name = property.String()
		}
		if property := object.Get("message"); property != nil && !goja.IsUndefined(property) && !goja.IsNull(property) {
			if message := property.String(); message != "" {
				if name != "" {
					return "Uncaught " + name + ": " + message
				}
				return "Uncaught " + message
			}
		}
	}
	return "Uncaught " + value.String()
}

func (r *Runtime) errorEventLocation() (string, uint32, uint32) {
	for _, frame := range r.vm.CaptureCallStack(0, nil) {
		position := frame.Position()
		if position.Filename == "" || position.Line <= 0 {
			continue
		}
		column := position.Column
		if column < 0 {
			column = 0
		}
		return position.Filename, uint32(position.Line), uint32(column)
	}
	return "", 0, 0
}

func (r *Runtime) reportErrorToConsole(message string) {
	console, ok := r.vm.Get("console").(*goja.Object)
	if !ok {
		return
	}
	logError, ok := goja.AssertFunction(console.Get("error"))
	if !ok {
		return
	}
	_, _ = logError(console, r.vm.ToValue(message))
}
