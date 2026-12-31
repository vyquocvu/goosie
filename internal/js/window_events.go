package js

import (
	"reflect"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

const (
	ReadyLoading     = "loading"
	ReadyInteractive = "interactive"
	ReadyComplete    = "complete"
)

type windowListener struct {
	typ        string
	fn         goja.Callable
	fnVal      goja.Value
	capture    bool
	once       bool
	passive    bool
	signal     *goja.Object
	handler    bool
	content    string
	hasContent bool
	compiled   bool
}

func (r *Runtime) setupWindowEvents() {
	win := r.vm.GlobalObject()
	_ = win.DefineAccessorProperty("crossOriginIsolated", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(r.crossOriginIsolated)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	for _, typ := range globalEventHandlerTypes {
		installWindowEventHandlerAttribute(r, win, typ)
	}
	for _, typ := range windowEventHandlerTypes {
		installWindowEventHandlerAttribute(r, win, typ)
	}
	_ = win.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		r.jsWindowAddEventListener(call)
		return goja.Undefined()
	})
	_ = win.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		r.jsWindowRemoveEventListener(call)
		return goja.Undefined()
	})
	_ = win.Set("dispatchEvent", func(call goja.FunctionCall) goja.Value {
		return r.jsWindowDispatchEvent(call)
	})
	r.setupWindowPostMessage(win)

	_ = r.docObj().DefineAccessorProperty("readyState", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(r.readyState())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.setReadyState(ReadyLoading)
}

func installWindowEventHandlerAttribute(r *Runtime, win *goja.Object, typ string) {
	eventType := typ
	_ = win.DefineAccessorProperty("on"+eventType, r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		r.winMu.Lock()
		for _, l := range r.winListeners {
			if l.typ == eventType && l.handler && (l.fnVal != nil || l.hasContent) {
				if l.hasContent && !l.compiled {
					r.compileWindowContentEventHandler(l)
				}
				value := l.fnVal
				r.winMu.Unlock()
				if value != nil {
					return value
				}
				return goja.Null()
			}
		}
		r.winMu.Unlock()
		return goja.Null()
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		value := call.Argument(0)
		fn, callable := goja.AssertFunction(value)
		r.winMu.Lock()
		for i, l := range r.winListeners {
			if l.typ != eventType || !l.handler || (l.fnVal == nil && !l.hasContent) {
				continue
			}
			if goja.IsNull(value) || goja.IsUndefined(value) || !callable {
				r.winListeners = append(r.winListeners[:i], r.winListeners[i+1:]...)
			} else {
				l.fn = fn
				l.fnVal = value
				l.content, l.hasContent, l.compiled = "", false, true
			}
			r.winMu.Unlock()
			return goja.Undefined()
		}
		if callable && !goja.IsNull(value) && !goja.IsUndefined(value) {
			r.winListeners = append(r.winListeners, &windowListener{
				typ: eventType, fn: fn, fnVal: value, handler: true,
			})
		}
		r.winMu.Unlock()
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) syncWindowContentEventHandler(node *dom.Node, typ, source string, present bool) {
	if node == nil || (node.Data != "body" && node.Data != "frameset") {
		return
	}
	r.winMu.Lock()
	defer r.winMu.Unlock()
	for i, listener := range r.winListeners {
		if listener.typ != typ || !listener.handler || (listener.fnVal == nil && !listener.hasContent) {
			continue
		}
		if !present {
			r.winListeners = append(r.winListeners[:i], r.winListeners[i+1:]...)
		} else {
			listener.fn, listener.fnVal = nil, nil
			listener.content, listener.hasContent, listener.compiled = source, true, false
		}
		return
	}
	if present {
		r.winListeners = append(r.winListeners, &windowListener{
			typ: typ, handler: true, content: source, hasContent: true,
		})
	}
}

func (r *Runtime) compileWindowContentEventHandler(listener *windowListener) {
	if listener == nil || listener.compiled || !listener.hasContent {
		return
	}
	listener.compiled = true
	if r.opts.ScriptingDisabled || (r.opts.CSP != nil && !r.opts.CSP.AllowsInlineScript()) {
		return
	}
	params := "event"
	if listener.typ == "error" {
		params = "event, source, lineno, colno, error"
	}
	source := "(function on" + listener.typ + "(" + params + ") {\n" + listener.content + "\n})"
	program, err := goja.Compile(r.opts.URL+"#event-handler", source, false)
	if err != nil {
		return
	}
	value, err := r.vm.RunProgram(program)
	if err != nil {
		return
	}
	if fn, ok := goja.AssertFunction(value); ok {
		listener.fn, listener.fnVal = fn, value
	}
}

func (r *Runtime) docObj() *goja.Object {
	if v := r.vm.Get("document"); v != nil {
		if o, ok := v.(*goja.Object); ok {
			return o
		}
	}
	return r.vm.NewObject()
}

func (r *Runtime) readyState() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ready == "" {
		return ReadyLoading
	}
	return r.ready
}

func (r *Runtime) setReadyState(state string) {
	r.mu.Lock()
	r.ready = state
	r.mu.Unlock()
}

func (r *Runtime) jsWindowAddEventListener(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	typ := call.Arguments[0].String()
	fn, ok := goja.AssertFunction(call.Arguments[1])
	if !ok {
		return goja.Undefined()
	}
	capture, once, passive, signalValue := windowListenerOptions(r.vm, call.Arguments[2:], defaultPassiveEventType(typ))
	var signal *goja.Object
	if signalValue != nil && !goja.IsUndefined(signalValue) {
		var ok bool
		signal, ok = signalValue.(*goja.Object)
		if !ok {
			panic(r.vm.NewTypeError("EventListenerOptions.signal must be an AbortSignal"))
		}
		if _, callable := goja.AssertFunction(signal.Get("__registerAbortAlgorithm__")); !callable {
			panic(r.vm.NewTypeError("EventListenerOptions.signal must be an AbortSignal"))
		}
		if signal.Get("aborted").ToBoolean() {
			return goja.Undefined()
		}
	}
	r.winMu.Lock()
	defer r.winMu.Unlock()
	for _, l := range r.winListeners {
		if l.typ == typ && l.capture == capture && l.fnVal == call.Arguments[1] {
			return goja.Undefined()
		}
	}
	listener := &windowListener{
		typ: typ, fn: fn, fnVal: call.Arguments[1], capture: capture, once: once, passive: passive, signal: signal,
	}
	r.winListeners = append(r.winListeners, listener)
	if signal != nil {
		register, _ := goja.AssertFunction(signal.Get("__registerAbortAlgorithm__"))
		cleanup := r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			r.removeWindowListener(listener)
			return goja.Undefined()
		})
		_, _ = register(signal, cleanup)
	}
	return goja.Undefined()
}

func windowListenerOptions(vm *goja.Runtime, args []goja.Value, defaultPassive bool) (capture, once, passive bool, signal goja.Value) {
	passive = defaultPassive
	if len(args) == 0 || args[0] == nil || goja.IsNull(args[0]) || goja.IsUndefined(args[0]) {
		return false, false, passive, nil
	}
	if args[0].ExportType().Kind() == reflect.Bool {
		return args[0].ToBoolean(), false, passive, nil
	}
	options := args[0].ToObject(vm)
	if value := options.Get("capture"); value != nil && !goja.IsUndefined(value) {
		capture = value.ToBoolean()
	}
	if value := options.Get("once"); value != nil && !goja.IsUndefined(value) {
		once = value.ToBoolean()
	}
	if value := options.Get("passive"); value != nil && !goja.IsUndefined(value) {
		passive = value.ToBoolean()
	}
	signal = options.Get("signal")
	return capture, once, passive, signal
}

func defaultPassiveEventType(typ string) bool {
	return dom.IsScrollBlockingEventType(typ)
}

func defaultPassiveNodeTarget(node *dom.Node) bool {
	if node == nil {
		return false
	}
	if node.Type == dom.NodeDocument {
		return true
	}
	if node.Type != dom.NodeElement {
		return false
	}
	if node.Data == "html" && node.Parent != nil && node.Parent.Type == dom.NodeDocument {
		return true
	}
	return node.Data == "body" && node.Parent != nil && node.Parent.Data == "html" &&
		node.Parent.Parent != nil && node.Parent.Parent.Type == dom.NodeDocument
}

func (r *Runtime) removeWindowListener(listener *windowListener) {
	if listener == nil {
		return
	}
	r.winMu.Lock()
	defer r.winMu.Unlock()
	for i, current := range r.winListeners {
		if current == listener {
			r.winListeners = append(r.winListeners[:i], r.winListeners[i+1:]...)
			return
		}
	}
}

func (r *Runtime) jsWindowRemoveEventListener(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	typ := call.Arguments[0].String()
	capture := windowListenerCapture(r.vm, call.Arguments[2:])
	r.winMu.Lock()
	defer r.winMu.Unlock()
	for i, l := range r.winListeners {
		if l.typ == typ && l.capture == capture && l.fnVal == call.Arguments[1] {
			r.winListeners = append(r.winListeners[:i], r.winListeners[i+1:]...)
			break
		}
	}
	return goja.Undefined()
}

func windowListenerCapture(vm *goja.Runtime, args []goja.Value) bool {
	if len(args) == 0 || args[0] == nil || goja.IsNull(args[0]) || goja.IsUndefined(args[0]) {
		return false
	}
	if args[0].ExportType().Kind() == reflect.Bool {
		return args[0].ToBoolean()
	}
	if value := args[0].ToObject(vm).Get("capture"); value != nil && !goja.IsUndefined(value) {
		return value.ToBoolean()
	}
	return false
}

func (r *Runtime) fireWindowListeners(ev *dom.Event, capture bool) {
	r.winMu.Lock()
	listeners := make([]*windowListener, len(r.winListeners))
	copy(listeners, r.winListeners)
	r.winMu.Unlock()
	for _, l := range listeners {
		if l.typ != ev.Type || l.capture != capture {
			continue
		}
		r.winMu.Lock()
		if l.once {
			for i, current := range r.winListeners {
				if current == l {
					r.winListeners = append(r.winListeners[:i], r.winListeners[i+1:]...)
					break
				}
			}
		}
		if l.hasContent && !l.compiled {
			r.compileWindowContentEventHandler(l)
		}
		fn := l.fn
		r.winMu.Unlock()
		if fn == nil {
			continue
		}
		ev.SetInPassiveListener(l.passive)
		wrapped := r.wrapWindowEvent(ev, capture)
		var result goja.Value
		var err error
		listenerRealm := r
		if l.fnVal != nil {
			if obj, ok := l.fnVal.(*goja.Object); ok {
				if realm := r.iframeImportedFunctionRealms[obj]; realm != nil {
					listenerRealm = realm
				} else if resolved := r.runtimeForFunctionObject(obj); resolved != nil {
					listenerRealm = resolved
				}
			}
		}
		invoke := func() {
			if l.handler && ev.Type == "error" {
				if errorEvent := ev.AsError(); errorEvent != nil {
					var errorValue goja.Value
					if value, ok := errorEvent.Error.(goja.Value); ok {
						if source, _ := errorEvent.ErrorSource.(*Runtime); source != nil && source != r {
							errorValue = importRuntimeValue(source, r, value)
						} else {
							errorValue = value
						}
					} else {
						errorValue = r.vm.ToValue(errorEvent.Error)
					}
					result, err = fn(r.vm.GlobalObject(), r.vm.ToValue(errorEvent.Message), r.vm.ToValue(errorEvent.Filename), r.vm.ToValue(errorEvent.Lineno), r.vm.ToValue(errorEvent.Colno), errorValue)
				} else {
					result, err = fn(r.vm.GlobalObject(), wrapped)
				}
			} else {
				result, err = fn(r.vm.GlobalObject(), wrapped)
			}
			if l.handler && ev.Type == "beforeunload" && err == nil && result != nil && !goja.IsNull(result) && !goja.IsUndefined(result) {
				_ = result.ToString()
			}
			if err != nil && listenerRealm != nil {
				previousLegacyEvent := listenerRealm.legacyWindowEvent
				if listenerRealm != r && r.iframeEventContext != nil && !goja.IsUndefined(r.iframeEventContext) {
					listenerRealm.legacyWindowEvent = listenerRealm.importParentValue(r, r.iframeEventContext)
				}
				listenerRealm.reportWindowExceptionFrom(r, err)
				listenerRealm.legacyWindowEvent = previousLegacyEvent
			}
		}
		currentEventIsPreserved := (r.reportingWindowError || r.preserveWindowErrorEvent) && ev.Type == "error" && r.legacyWindowEvent != nil && !goja.IsUndefined(r.legacyWindowEvent)
		run := invoke
		if listenerRealm != r && listenerRealm != nil {
			listenerEvent := listenerRealm.wrapEvent(ev)
			preserveListener := (listenerRealm.reportingWindowError || listenerRealm.preserveWindowErrorEvent) && ev.Type == "error" && listenerRealm.legacyWindowEvent != nil && !goja.IsUndefined(listenerRealm.legacyWindowEvent)
			if !preserveListener {
				inner := run
				run = func() { listenerRealm.withCurrentEvent(listenerEvent, inner) }
			}
		}
		if currentEventIsPreserved {
			run()
		} else {
			r.withCurrentEvent(wrapped, run)
		}
		ev.SetInPassiveListener(false)
		if !l.handler || err != nil || result == nil || goja.IsNull(result) || goja.IsUndefined(result) {
			continue
		}
		boolean, isBoolean := result.Export().(bool)
		switch ev.Type {
		case "error":
			if isBoolean && boolean {
				ev.PreventDefault()
			}
		case "beforeunload":
			ev.PreventDefault()
		default:
			if isBoolean && !boolean {
				ev.PreventDefault()
			}
		}
	}
}

func (r *Runtime) wrapWindowEvent(ev *dom.Event, capture bool) *goja.Object {
	wrapped := r.wrapEvent(ev).(*goja.Object)
	win := r.vm.GlobalObject()
	_ = wrapped.Set("currentTarget", win)
	if capture {
		_ = wrapped.Set("eventPhase", int(dom.CapturingPhase))
	} else {
		_ = wrapped.Set("eventPhase", int(dom.BubblingPhase))
	}
	if ev.Target() == nil {
		_ = wrapped.Set("target", win)
	}
	return wrapped
}

func (r *Runtime) DispatchTrustedEvent(target *dom.Node, ev *dom.Event) bool {
	return r.dispatchWithWindowStep(target, ev)
}

func (r *Runtime) dispatchWithWindowStep(target *dom.Node, ev *dom.Event) bool {
	if target == nil {
		return true
	}
	path := dom.EventPath(target)
	if !ev.Composed() {
		if sr := r.shadowRootContainingNode(target); sr != nil {
			for i, current := range path {
				if current == sr.Host {
					path = path[:i]
					break
				}
			}
		}
	}
	return r.dispatchWithEventPath(target, ev, path)
}

func (r *Runtime) dispatchWithEventPath(target *dom.Node, ev *dom.Event, path []*dom.Node) bool {
	if target == nil {
		return true
	}
	includeWindow := false
	if r.domDoc != nil {
		for _, current := range path {
			if current == &r.domDoc.Node {
				includeWindow = true
				break
			}
		}
	}
	defer ev.ClearPropagationFlags()
	ev.SetTarget(target)
	if r.activeEventObjects == nil {
		r.activeEventObjects = make(map[*dom.Event]goja.Value)
	}
	ownedEventObject := r.activeEventObjects[ev] == nil
	if ownedEventObject {
		r.activeEventObjects[ev] = r.wrapEvent(ev)
	}
	wrapped, _ := r.activeEventObjects[ev].(*goja.Object)
	if wrapped != nil {
		_ = wrapped.Set("__dispatching", true)
		wrappedPath := make([]interface{}, 0, len(path)+2)
		sr := r.shadowRootContainingNode(target)
		insertedSR := false
		for _, current := range path {
			if sr != nil && !insertedSR && current == sr.Host {
				if root := r.shadowRootObjectFor(sr); root != nil {
					wrappedPath = append(wrappedPath, root)
				}
				insertedSR = true
			}
			wrappedPath = append(wrappedPath, r.wrapNode(current))
		}
		if sr != nil && !insertedSR {
			if root := r.shadowRootObjectFor(sr); root != nil {
				wrappedPath = append(wrappedPath, root)
			}
		}
		if includeWindow {
			wrappedPath = append(wrappedPath, r.vm.GlobalObject())
		}
		_ = wrapped.Set("__composedPath", r.vm.NewArray(wrappedPath...))
	}
	defer func() {
		if wrapped != nil {
			_ = wrapped.Set("__dispatching", false)
			_ = wrapped.Set("__composedPath", r.vm.NewArray())
			_ = wrapped.Set("currentTarget", goja.Null())
			_ = wrapped.Set("eventPhase", 0)
			if ev.AsInput() != nil {
				_ = wrapped.Set("__targetRanges", r.vm.NewArray())
			}
		}
		if ownedEventObject {
			delete(r.activeEventObjects, ev)
		}
	}()
	if includeWindow && !ev.PropagationStopped() {
		r.fireWindowListeners(ev, true)
		if ev.PropagationStopped() {
			return !ev.DefaultPrevented()
		}
	}
	if target.Type == dom.NodeDocument {
		ok := dom.DispatchEventWithPathWhile(target, ev, path, func() bool { return r.isFullyActiveDocument(target.Doc) })
		if !ev.PropagationStopped() {
			r.fireWindowListeners(ev, false)
		}
		return ok
	}
	sr := r.shadowRootContainingNode(target)
	hostIdx := -1
	if sr != nil && ev.Composed() {
		for i, current := range path {
			if current == sr.Host {
				hostIdx = i
				break
			}
		}
	}
	if hostIdx > 0 {
		ok := dom.DispatchEventWithPathWhile(target, ev, path[:hostIdx], func() bool { return r.isFullyActiveDocument(target.Doc) })
		if ev.Bubbles() && !ev.PropagationStopped() {
			r.fireShadowRootEvent(sr, ev)
		}
		if !ev.PropagationStopped() && r.isFullyActiveDocument(target.Doc) {
			ev.SetTarget(sr.Host)
			if wrapped != nil {
				_ = wrapped.Set("target", r.wrapNode(sr.Host))
				_ = wrapped.Set("srcElement", r.wrapNode(sr.Host))
			}
			outerPath := path[hostIdx:]
			outerOK := dom.DispatchEventWithPathWhile(sr.Host, ev, outerPath, func() bool { return r.isFullyActiveDocument(sr.Host.Doc) })
			ok = ok && outerOK
			if includeWindow && ev.Bubbles() && !ev.PropagationStopped() {
				r.fireWindowListeners(ev, false)
			}
		}
		return ok
	}
	ok := dom.DispatchEventWithPathWhile(target, ev, path, func() bool { return r.isFullyActiveDocument(target.Doc) })
	if sr != nil && ev.Bubbles() && !ev.PropagationStopped() {
		r.fireShadowRootEvent(sr, ev)
	}
	if includeWindow && ev.Bubbles() && !ev.PropagationStopped() {
		r.fireWindowListeners(ev, false)
	}
	return ok
}

func (r *Runtime) jsWindowDispatchEvent(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 1 {
		return r.vm.ToValue(false)
	}
	eventObj := call.Arguments[0]
	object := eventObj.ToObject(r.vm)
	if value := object.Get("__dispatching"); value != nil && value.ToBoolean() {
		panic(r.domError("InvalidStateError", "The event is already being dispatched"))
	}
	if value := object.Get("__initialized"); value != nil && !value.ToBoolean() {
		panic(r.domError("InvalidStateError", "The event has not been initialized"))
	}
	if typ := object.Get("type"); typ == nil || goja.IsUndefined(typ) {
		panic(r.vm.NewTypeError("parameter 1 is not of type 'Event'"))
	}
	if trusted := object.Get("__isTrusted"); trusted != nil && !goja.IsUndefined(trusted) {
		_ = object.Set("__isTrusted", false)
	} else {
		_ = object.Set("isTrusted", false)
	}
	_ = object.Set("__dispatching", true)
	defer func() { _ = object.Set("__dispatching", false) }()
	typ := ""
	if t := object.Get("type"); t != nil && !goja.IsUndefined(t) {
		typ = t.String()
	}
	if typ == "error" && r.legacyWindowEvent != nil && !goja.IsUndefined(r.legacyWindowEvent) {
		previousPreserve := r.preserveWindowErrorEvent
		previousContext := r.iframeEventContext
		r.preserveWindowErrorEvent = true
		r.iframeEventContext = object
		defer func() {
			r.preserveWindowErrorEvent = previousPreserve
			r.iframeEventContext = previousContext
		}()
	}
	readBool := func(name string, fallback bool) bool {
		value := object.Get(name)
		if value == nil || goja.IsUndefined(value) {
			return fallback
		}
		return value.ToBoolean()
	}
	readString := func(name string) string {
		value := object.Get(name)
		if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
			return ""
		}
		return value.String()
	}
	bubbles, cancelable := readBool("bubbles", false), readBool("cancelable", false)
	marker := object.Get("__goosieEventInterface")
	markerName := ""
	if marker != nil && !goja.IsUndefined(marker) && !goja.IsNull(marker) {
		markerName = marker.String()
	}
	var ev *dom.Event
	if markerName == "ErrorEvent" {
		readUint32 := func(name string) uint32 {
			value := object.Get(name)
			if value == nil || goja.IsUndefined(value) || goja.IsNull(value) || value.ToInteger() < 0 {
				return 0
			}
			return uint32(value.ToInteger())
		}
		errorValue := object.Get("error")
		if errorValue == nil {
			errorValue = goja.Null()
		}
		errorEvent := dom.NewErrorEvent(typ, bubbles, cancelable, readString("message"), readString("filename"), readUint32("lineno"), readUint32("colno"), errorValue)
		errorEvent.ErrorSource = r
		ev = &errorEvent.Event
	} else if markerName == "MessageEvent" {
		data := object.Get("data")
		if data == nil {
			data = goja.Null()
		}
		source := object.Get("source")
		if source == nil {
			source = goja.Null()
		}
		message := dom.NewMessageEvent(typ, bubbles, cancelable, data, readString("origin"), readString("lastEventId"), source, eventPorts(object.Get("ports"), r.vm))
		ev = &message.Event
	} else {
		ev = dom.NewEvent(typ, bubbles, cancelable)
	}
	if value := object.Get("__propagationStopped"); value != nil && value.ToBoolean() {
		ev.StopPropagation()
	}
	defer ev.ClearPropagationFlags()
	if r.activeEventObjects == nil {
		r.activeEventObjects = make(map[*dom.Event]goja.Value)
	}
	win := r.vm.GlobalObject()
	_ = object.Set("target", win)
	_ = object.Set("currentTarget", goja.Null())
	_ = object.Set("stopPropagation", func() { ev.StopPropagation() })
	_ = object.Set("stopImmediatePropagation", func() { ev.StopImmediatePropagation() })
	_ = object.Set("preventDefault", func() { ev.PreventDefault() })
	_ = object.DefineAccessorProperty("defaultPrevented", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(ev.DefaultPrevented())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = object.DefineAccessorProperty("returnValue", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(!ev.DefaultPrevented())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if !call.Argument(0).ToBoolean() {
			ev.PreventDefault()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	if value := object.Get("composedPath"); value == nil || goja.IsUndefined(value) {
		_ = object.Set("composedPath", func() goja.Value {
			if !object.Get("__dispatching").ToBoolean() {
				return r.vm.NewArray()
			}
			path, _ := object.Get("__composedPath").(*goja.Object)
			if path == nil {
				return r.vm.NewArray()
			}
			length := path.Get("length").ToInteger()
			values := make([]interface{}, length)
			for i := int64(0); i < length; i++ {
				values[i] = path.Get(strconv.FormatInt(i, 10))
			}
			return r.vm.NewArray(values...)
		})
	}
	r.activeEventObjects[ev] = eventObj
	defer delete(r.activeEventObjects, ev)
	_ = object.Set("__composedPath", r.vm.NewArray(win))
	if r.isFullyActiveBrowsingContext() && !ev.PropagationStopped() {
		r.fireWindowListeners(ev, true)
		if r.isFullyActiveBrowsingContext() && !ev.PropagationStopped() {
			r.fireWindowListeners(ev, false)
		}
	}
	_ = object.Set("defaultPrevented", ev.DefaultPrevented())
	_ = object.Set("__propagationStopped", false)
	_ = object.Set("__immediateStopped", false)
	_ = object.Set("stopPropagation", func() { _ = object.Set("__propagationStopped", true) })
	_ = object.Set("stopImmediatePropagation", func() { _ = object.Set("__propagationStopped", true); _ = object.Set("__immediateStopped", true) })
	_ = object.Set("__composedPath", r.vm.NewArray())
	_ = object.Set("currentTarget", goja.Null())
	_ = object.Set("eventPhase", 0)
	return r.vm.ToValue(!ev.DefaultPrevented())
}

func (r *Runtime) FireDocumentDOMContentLoaded() bool {
	if r.domDoc == nil {
		return false
	}
	r.mu.Lock()
	if r.domContentLoadedFired {
		r.mu.Unlock()
		return false
	}
	r.domContentLoadedFired = true
	r.mu.Unlock()
	_ = r.drainMicrotasks()

	before := r.mutationStamp()
	_, _ = r.callBounded(func() (goja.Value, error) {
		r.setReadyState(ReadyInteractive)
		r.dispatchWithWindowStep(&r.domDoc.Node, dom.NewTrustedEvent("DOMContentLoaded", true, false))
		return goja.Undefined(), nil
	})
	return r.mutationStamp() != before
}

func (r *Runtime) FireDocumentLoad() bool {
	if r.domDoc == nil {
		return false
	}
	mutated := r.FireDocumentDOMContentLoaded()
	r.mu.Lock()
	if r.loadFired {
		r.mu.Unlock()
		return mutated
	}
	r.loadFired = true
	r.mu.Unlock()
	_ = r.drainMicrotasks()

	before := r.mutationStamp()
	_, _ = r.callBounded(func() (goja.Value, error) {
		r.setReadyState(ReadyComplete)
		doc := &r.domDoc.Node
		r.dispatchWithWindowStep(doc, dom.NewTrustedEvent("load", false, false))
		r.dispatchWithWindowStep(doc, dom.NewPageTransitionEvent("pageshow", true, true, false))
		if el := documentElementOf(r.domDoc); el != nil {
			for _, token := range strings.Fields(el.GetAttribute("class")) {
				if token == "reftest-wait" {
					r.dispatchWithWindowStep(el, dom.NewTrustedEvent("TestRendered", true, false))
					break
				}
			}
		}
		return goja.Undefined(), nil
	})
	return mutated || r.mutationStamp() != before
}

func (r *Runtime) FireDocumentLifecycle() bool {
	return r.FireDocumentLoad()
}

func (r *Runtime) mutationStamp() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.mutations
}

func (r *Runtime) MutationStamp() int64 {
	if r == nil {
		return 0
	}
	return r.mutationStamp()
}
