package js

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) jsAddEventListener(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	typ := call.Arguments[0].String()
	capture, once := false, false
	passive := defaultPassiveEventType(typ) && defaultPassiveNodeTarget(node)
	var signal *goja.Object
	if len(call.Arguments) >= 3 {
		options := call.Arguments[2]
		if object, ok := options.(*goja.Object); ok && !goja.IsNull(options) {
			if value := object.Get("capture"); value != nil {
				capture = value.ToBoolean()
			}
			if value := object.Get("once"); value != nil {
				once = value.ToBoolean()
			}
			if value := object.Get("passive"); value != nil && !goja.IsUndefined(value) {
				passive = value.ToBoolean()
			}
			if value := object.Get("signal"); value != nil && !goja.IsUndefined(value) {
				if signalObject, ok := value.(*goja.Object); ok {
					signal = signalObject
				} else {
					panic(r.vm.NewTypeError("EventListenerOptions.signal must be an AbortSignal"))
				}
			}
		} else {
			capture = options.ToBoolean()
		}
	}
	if signal != nil {
		if _, callable := goja.AssertFunction(signal.Get("__registerAbortAlgorithm__")); !callable {
			panic(r.vm.NewTypeError("EventListenerOptions.signal must be an AbortSignal"))
		}
		if signal.Get("aborted").ToBoolean() {
			return goja.Undefined()
		}
	}
	listener := call.Arguments[1]
	fn, callable := goja.AssertFunction(listener)
	listenerRealm := r
	if listenerObject, ok := listener.(*goja.Object); ok {
		if callable {
			if realm := r.iframeImportedFunctionRealms[listenerObject]; realm != nil {
				listenerRealm = realm
			} else {
				listenerRealm = r.runtimeForFunctionObject(listenerObject)
			}
		} else {
			listenerRealm = r.importedObjectRealm(listenerObject)
		}
	}
	if !callable {
		if goja.IsNull(listener) || goja.IsUndefined(listener) {
			return goja.Undefined()
		}
		listenerObject, ok := listener.(*goja.Object)
		if !ok {
			return goja.Undefined()
		}
		realm := listenerRealm
		if realm == nil {
			realm = r
		}
		reflectObject := realm.vm.Get("Reflect").ToObject(realm.vm)
		reflectGet, _ := goja.AssertFunction(reflectObject.Get("get"))
		reflectApply, _ := goja.AssertFunction(reflectObject.Get("apply"))
		fn = func(_ goja.Value, args ...goja.Value) (goja.Value, error) {
			method, err := reflectGet(goja.Undefined(), listenerObject, realm.vm.ToValue("handleEvent"))
			if err != nil {
				return nil, err
			}
			arguments := make([]interface{}, len(args))
			for i, arg := range args {
				arguments[i] = arg
			}
			return reflectApply(goja.Undefined(), method, listenerObject, realm.vm.NewArray(arguments...))
		}
	}
	thisValue := call.This
	registeredIncumbent := listenerRealm
	if r.callerRealm != nil && r.callerRealm != r {
		registeredIncumbent = r.callerRealm
	}

	callback := func(e *dom.Event) {
		if listenerRealm != nil && !listenerRealm.isFullyActiveBrowsingContext() {
			return
		}
		eventObj := r.wrapEvent(e)
		var callbackErr error
		previousIncumbent := r.incumbentRealm
		if registeredIncumbent != nil && registeredIncumbent != r {
			r.incumbentRealm = registeredIncumbent
		}
		r.withEventListenerInvocation(func() {
			r.withCurrentEventOnNode(eventObj, node, func() { _, callbackErr = fn(thisValue, eventObj) })
		})
		r.incumbentRealm = previousIncumbent
		listenerRealm.reportWindowExceptionFrom(r, callbackErr)
	}
	key := call.Arguments[1]
	if once {
		callback = func(e *dom.Event) {
			dom.RemoveEventListenerByKey(node, typ, key, capture)
			if listenerRealm != nil && !listenerRealm.isFullyActiveBrowsingContext() {
				return
			}
			eventObj := r.wrapEvent(e)
			var callbackErr error
			previousIncumbent := r.incumbentRealm
			if registeredIncumbent != nil && registeredIncumbent != r {
				r.incumbentRealm = registeredIncumbent
			}
			r.withEventListenerInvocation(func() {
				r.withCurrentEventOnNode(eventObj, node, func() { _, callbackErr = fn(thisValue, eventObj) })
			})
			r.incumbentRealm = previousIncumbent
			listenerRealm.reportWindowExceptionFrom(r, callbackErr)
		}
	}
	added := dom.AddEventListenerWithOptionsAndKey(node, typ, callback, capture, passive, key)
	if added && signal != nil {
		register := signal.Get("__registerAbortAlgorithm__")
		if fn, ok := goja.AssertFunction(register); ok {
			cleanup := r.vm.ToValue(func(goja.FunctionCall) goja.Value {
				dom.RemoveEventListenerByKey(node, typ, key, capture)
				return goja.Undefined()
			})
			_, _ = fn(signal, cleanup)
		}
	}
	return goja.Undefined()
}

func (r *Runtime) withCurrentEvent(event goja.Value, run func()) {
	previousScript := r.currentScript
	r.currentScript = nil
	defer func() { r.currentScript = previousScript }()

	previous := r.legacyWindowEvent
	if previous == nil {
		previous = goja.Undefined()
	}
	if previous != nil && !goja.IsUndefined(previous) && !goja.IsNull(previous) {
		isCurrent := false
		for _, current := range r.currentEventStack {
			if previous.StrictEquals(current) {
				isCurrent = true
				break
			}
		}
		if !isCurrent {
			run()
			return
		}
	}
	r.legacyWindowEvent = event
	r.currentEventStack = append(r.currentEventStack, event)
	defer func() {
		r.currentEventStack = r.currentEventStack[:len(r.currentEventStack)-1]
		if r.legacyWindowEvent != nil && r.legacyWindowEvent.StrictEquals(event) {
			r.legacyWindowEvent = previous
		}
	}()
	run()
}

func (r *Runtime) withCurrentEventOnNode(event goja.Value, node *dom.Node, run func()) {
	if r.shadowRootForNode(node) != nil {
		run()
		return
	}
	r.withCurrentEvent(event, run)
}

func (r *Runtime) jsRemoveEventListener(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	typ := call.Arguments[0].String()
	capture := false
	if len(call.Arguments) >= 3 {
		option := call.Arguments[2]
		if object, ok := option.(*goja.Object); ok && !goja.IsNull(option) {
			if value := object.Get("capture"); value != nil && !goja.IsUndefined(value) {
				capture = value.ToBoolean()
			}
		} else {
			capture = option.ToBoolean()
		}
	}
	dom.RemoveEventListenerByKey(node, typ, call.Arguments[1], capture)
	return goja.Undefined()
}

func (r *Runtime) jsDispatchEvent(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 1 {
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
	preStopped := object.Get("__propagationStopped") != nil && object.Get("__propagationStopped").ToBoolean()
	preImmediateStopped := object.Get("__immediateStopped") != nil && object.Get("__immediateStopped").ToBoolean()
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
	readInt32 := func(name string) int32 {
		value := object.Get(name)
		if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
			return 0
		}
		return int32(value.ToInteger())
	}
	readInt := func(name string) int {
		value := object.Get(name)
		if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
			return 0
		}
		return int(value.ToInteger())
	}
	bubbles := readBool("bubbles", true)
	cancelable := readBool("cancelable", true)
	var event *dom.Event
	marker := object.Get("__goosieEventInterface")
	markerName := ""
	if marker != nil && !goja.IsUndefined(marker) && !goja.IsNull(marker) {
		markerName = marker.String()
	}
	switch markerName {
	case "FormDataEvent":
		formData := object.Get("formData")
		if formData == nil || goja.IsUndefined(formData) || goja.IsNull(formData) {
			formData = goja.Null()
		}
		wrapped := dom.NewFormDataEvent(typ, bubbles, cancelable, formData)
		event = &wrapped.Event
	case "SubmitEvent":
		var submitter *dom.Node
		if value := object.Get("submitter"); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
			submitter = r.getNode(value)
		}
		wrapped := dom.NewSubmitEvent(typ, bubbles, cancelable, submitter)
		event = &wrapped.Event
	case "ToggleEvent":
		wrapped := dom.NewToggleEvent(typ, bubbles, cancelable, readString("oldState"), readString("newState"))
		if source := object.Get("source"); source != nil && !goja.IsUndefined(source) && !goja.IsNull(source) {
			wrapped.Source = r.getNode(source)
		}
		event = &wrapped.Event
	case "ErrorEvent":
		errorValue := object.Get("error")
		if errorValue == nil {
			errorValue = goja.Null()
		}
		lineno := readInt("lineno")
		colno := readInt("colno")
		if lineno < 0 {
			lineno = 0
		}
		if colno < 0 {
			colno = 0
		}
		wrapped := dom.NewErrorEvent(typ, bubbles, cancelable, readString("message"), readString("filename"), uint32(lineno), uint32(colno), errorValue)
		wrapped.ErrorSource = r
		event = &wrapped.Event
	case "MessageEvent":
		data := object.Get("data")
		if data == nil {
			data = goja.Null()
		}
		source := object.Get("source")
		if source == nil {
			source = goja.Null()
		}
		ports := eventPorts(object.Get("ports"), r.vm)
		message := dom.NewMessageEvent(typ, bubbles, cancelable, data, readString("origin"), readString("lastEventId"), source, ports)
		event = &message.Event
	case "SnapEvent":
		event = dom.NewScrollSnapEvent(typ, bubbles, cancelable, r.getNode(object.Get("snapTargetBlock")), r.getNode(object.Get("snapTargetInline")))
	case "MouseEvent":
		mouse := dom.NewMouseEvent(typ, bubbles, cancelable, readInt32("clientX"), readInt32("clientY"), readInt32("screenX"), readInt32("screenY"), readInt("button"))
		mouse.AltKey = readBool("altKey", false)
		mouse.CtrlKey = readBool("ctrlKey", false)
		mouse.ShiftKey = readBool("shiftKey", false)
		mouse.MetaKey = readBool("metaKey", false)
		mouse.Buttons = readInt("buttons")
		mouse.Detail = readInt("detail")
		if pt := object.Get("pseudoTarget"); pt != nil && !goja.IsUndefined(pt) && !goja.IsNull(pt) {
			if ptObj, ok := pt.(*goja.Object); ok {
				nameVal := ptObj.Get("__pseudoElementType")
				nodeVal := ptObj.Get("__pseudoElementNode")
				if nameVal != nil && !goja.IsUndefined(nameVal) && nodeVal != nil && !goja.IsUndefined(nodeVal) {
					if n := r.getNode(nodeVal); n != nil {
						mouse.PseudoTarget = &dom.PseudoElement{Element: n, Name: nameVal.String()}
					}
				}
			}
		}
		event = &mouse.Event
	case "PointerEvent":
		pointer := dom.NewPointerEvent(typ, bubbles, cancelable, readInt32("clientX"), readInt32("clientY"), readInt("button"))
		pointer.AltKey = readBool("altKey", false)
		pointer.CtrlKey = readBool("ctrlKey", false)
		pointer.ShiftKey = readBool("shiftKey", false)
		pointer.MetaKey = readBool("metaKey", false)
		pointer.Buttons = readInt("buttons")
		pointer.Detail = readInt("detail")
		pointer.PointerID = readInt32("pointerId")
		pointer.Width = float32(object.Get("width").ToFloat())
		pointer.Height = float32(object.Get("height").ToFloat())
		pointer.Pressure = float32(object.Get("pressure").ToFloat())
		pointer.TiltX = readInt32("tiltX")
		pointer.TiltY = readInt32("tiltY")
		pointer.Twist = readInt32("twist")
		if pointerType := readString("pointerType"); pointerType != "" {
			pointer.PointerType = pointerType
		}
		pointer.IsPrimary = readBool("isPrimary", true)
		event = &pointer.Event
	case "KeyboardEvent":
		keyboard := dom.NewKeyboardEvent(typ, bubbles, cancelable, readString("key"), readString("code"))
		keyboard.AltKey = readBool("altKey", false)
		keyboard.CtrlKey = readBool("ctrlKey", false)
		keyboard.ShiftKey = readBool("shiftKey", false)
		keyboard.MetaKey = readBool("metaKey", false)
		keyboard.Repeat = readBool("repeat", false)
		keyboard.Location = readInt("location")
		keyboard.IsComposing = readBool("isComposing", false)
		keyboard.CharCode = readInt("charCode")
		if keyboard.CharCode == 0 {
			keyboard.CharCode = readInt("which")
		}
		event = &keyboard.Event
	case "InputEvent":
		var data *string
		if value := object.Get("data"); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
			value := value.String()
			data = &value
		}
		input := dom.NewInputEvent(typ, bubbles, cancelable, data, readString("inputType"), readBool("isComposing", false))
		event = &input.Event
	case "CompositionEvent":
		composition := dom.NewCompositionEvent(typ, bubbles, cancelable, readString("data"))
		event = &composition.Event
	default:
		if strings.HasPrefix(typ, "key") {
			keyboard := dom.NewKeyboardEvent(typ, bubbles, cancelable, readString("key"), readString("code"))
			keyboard.AltKey = readBool("altKey", false)
			keyboard.CtrlKey = readBool("ctrlKey", false)
			keyboard.ShiftKey = readBool("shiftKey", false)
			keyboard.MetaKey = readBool("metaKey", false)
			keyboard.Repeat = readBool("repeat", false)
			keyboard.Location = readInt("location")
			keyboard.IsComposing = readBool("isComposing", false)
			keyboard.CharCode = readInt("charCode")
			if keyboard.CharCode == 0 {
				keyboard.CharCode = readInt("which")
			}
			event = &keyboard.Event
		} else {
			event = dom.NewEvent(typ, bubbles, cancelable)
		}
	}
	event.SetComposed(readBool("composed", false))
	if preStopped {
		event.StopPropagation()
	}
	if preImmediateStopped {
		event.StopImmediatePropagation()
	}
	if readBool("defaultPrevented", false) {
		event.PreventDefault()
	}
	if mouse := event.AsMouse(); mouse != nil {
		if provider := r.layoutGeometryProvider(); provider != nil {
			if info, ok := provider(node); ok {
				rect := r.clientRectFromNodeInfo(node, info)
				_ = object.Set("offsetX", float64(mouse.ClientX)-rect[0])
				_ = object.Set("offsetY", float64(mouse.ClientY)-rect[1])
			}
		}
	}
	if r.activeEventObjects == nil {
		r.activeEventObjects = make(map[*dom.Event]goja.Value)
	}
	_ = object.Set("target", r.wrapNode(node))
	_ = object.Set("srcElement", r.wrapNode(node))
	_ = object.Set("currentTarget", goja.Null())
	_ = object.Set("stopPropagation", func() { event.StopPropagation() })
	_ = object.Set("stopImmediatePropagation", func() { event.StopImmediatePropagation() })
	_ = object.Set("preventDefault", func() { event.PreventDefault() })
	_ = object.DefineAccessorProperty("defaultPrevented", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(event.DefaultPrevented())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = object.DefineAccessorProperty("returnValue", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(!event.DefaultPrevented())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if !call.Argument(0).ToBoolean() {
			event.PreventDefault()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.activeEventObjects[event] = eventObj
	defer delete(r.activeEventObjects, event)
	var result bool
	if typ == "click" {
		result = r.dispatchSyntheticClick(node, event)
	} else {
		result = r.dispatchWithWindowStep(node, event)
	}
	_ = object.Set("__propagationStopped", false)
	_ = object.Set("__immediateStopped", false)
	_ = object.Set("stopPropagation", func() { _ = object.Set("__propagationStopped", true) })
	_ = object.Set("stopImmediatePropagation", func() {
		_ = object.Set("__propagationStopped", true)
		_ = object.Set("__immediateStopped", true)
	})
	_ = object.DefineAccessorProperty("cancelBubble", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(object.Get("__propagationStopped").ToBoolean())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if call.Argument(0).ToBoolean() {
			_ = object.Set("__propagationStopped", true)
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = object.Set("defaultPrevented", event.DefaultPrevented())
	_ = object.Set("returnValue", !event.DefaultPrevented())
	_ = object.Set("currentTarget", goja.Null())
	_ = object.Set("eventPhase", 0)
	if toggleEvent := event.AsToggle(); toggleEvent != nil {
		if host := shadowTreeHost(toggleEvent.Source); host != nil {
			toggleEvent.Source = host
			_ = object.DefineDataProperty("source", r.wrapNode(host), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
	}
	if trusted := object.Get("isTrusted"); trusted != nil && trusted.ToBoolean() {
		if trusted := object.Get("__isTrusted"); trusted != nil && !goja.IsUndefined(trusted) {
			_ = object.Set("__isTrusted", false)
		} else {
			_ = object.Set("isTrusted", false)
		}
	}
	return r.vm.ToValue(result)
}

func (r *Runtime) wrapPseudoElement(pe *dom.PseudoElement) goja.Value {
	if pe == nil || pe.Element == nil {
		return goja.Null()
	}
	name := pe.Name
	key := fmt.Sprintf("%p\x00%s", pe.Element, name)
	if r.pseudoElements == nil {
		r.pseudoElements = make(map[string]goja.Value)
	}
	if existing, ok := r.pseudoElements[key]; ok {
		return existing
	}
	obj := r.vm.NewObject()
	_ = obj.Set("type", name)
	_ = obj.Set("element", r.wrapNode(pe.Element))
	_ = obj.Set("parent", r.wrapNode(pe.Element))
	_ = obj.Set("__pseudoElementType", name)
	_ = obj.Set("__pseudoElementNode", r.wrapNode(pe.Element))
	r.pseudoElements[key] = obj
	return obj
}

func (r *Runtime) wrapEvent(e *dom.Event) goja.Value {
	if wrapped := r.activeEventObjects[e]; wrapped != nil {
		if object, ok := wrapped.(*goja.Object); ok {
			_ = object.Set("__passiveListener", e.InPassiveListener())
			_ = object.Set("eventPhase", int(e.Phase()))
			if target := e.Target(); target != nil {
				_ = object.Set("target", r.wrapNode(target))
				_ = object.Set("srcElement", r.wrapNode(target))
			}
			if current := e.CurrentTarget(); current != nil {
				_ = object.Set("currentTarget", r.wrapNode(current))
				if input := e.AsInput(); input != nil {
					_ = object.Set("__targetRanges", r.staticRangeArray(r.inputTargetRangesForTree(input.TargetRanges, current)))
				}
			} else {
				_ = object.Set("currentTarget", goja.Null())
			}
			_ = object.DefineAccessorProperty("cancelBubble", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
				return r.vm.ToValue(e.PropagationStopped())
			}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				if call.Argument(0).ToBoolean() {
					e.StopPropagation()
				}
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			if fe := e.AsFocus(); fe != nil {
				related := dom.Retarget(fe.RelatedTarget, e.CurrentTarget())
				if related == nil {
					_ = object.Set("relatedTarget", goja.Null())
				} else {
					_ = object.Set("relatedTarget", r.wrapNode(related))
				}
			}
		}
		return wrapped
	}
	obj := r.vm.NewObject()
	if ctorValue := r.vm.Get(e.InterfaceName()); ctorValue != nil && !goja.IsUndefined(ctorValue) {
		if ctor, ok := ctorValue.(*goja.Object); ok {
			if protoValue := ctor.Get("prototype"); protoValue != nil && !goja.IsUndefined(protoValue) {
				if proto, ok := protoValue.(*goja.Object); ok {
					_ = obj.SetPrototype(proto)
				}
			}
		}
	}
	_ = obj.Set("type", e.Type)
	_ = obj.Set("bubbles", e.Bubbles())
	_ = obj.Set("composed", e.Composed())
	_ = obj.DefineAccessorProperty("cancelable", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(e.Cancelable())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = obj.Set("isTrusted", e.IsTrusted())
	_ = obj.Set("__timeStamp", r.eventTimestamp(e.TimeStamp()))
	_ = obj.Set("__goosieEvent", true)
	_ = obj.Set("__initialized", true)
	_ = obj.Set("__dispatching", e.CurrentTarget() != nil)
	_ = obj.Set("__composedPath", r.vm.NewArray())
	_ = obj.Set("composedPath", func() goja.Value {
		if !obj.Get("__dispatching").ToBoolean() {
			return r.vm.NewArray()
		}
		path, _ := obj.Get("__composedPath").(*goja.Object)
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
	_ = obj.Set("eventPhase", int(e.Phase()))
	if e.InterfaceName() == "PageTransitionEvent" {
		_ = obj.Set("persisted", e.Persisted())
	}
	if errorEvent := e.AsError(); errorEvent != nil {
		_ = obj.Set("message", errorEvent.Message)
		_ = obj.Set("filename", errorEvent.Filename)
		_ = obj.Set("lineno", errorEvent.Lineno)
		_ = obj.Set("colno", errorEvent.Colno)
		if value, ok := errorEvent.Error.(goja.Value); ok {
			if source, _ := errorEvent.ErrorSource.(*Runtime); source != nil && source != r {
				_ = obj.Set("error", importRuntimeValue(source, r, value))
			} else {
				_ = obj.Set("error", value)
			}
		} else {
			_ = obj.Set("error", errorEvent.Error)
		}
	}
	if hashChange := e.AsHashChange(); hashChange != nil {
		_ = obj.Set("oldURL", hashChange.OldURL)
		_ = obj.Set("newURL", hashChange.NewURL)
	}
	if snapEvent := e.AsScrollSnap(); snapEvent != nil {
		if snapEvent.SnapTargetBlock == nil {
			_ = obj.Set("snapTargetBlock", goja.Null())
			_ = obj.Set("snapTargetY", goja.Null())
		} else {
			block := r.wrapNode(snapEvent.SnapTargetBlock)
			_ = obj.Set("snapTargetBlock", block)
			_ = obj.Set("snapTargetY", block)
		}
		if snapEvent.SnapTargetInline == nil {
			_ = obj.Set("snapTargetInline", goja.Null())
			_ = obj.Set("snapTargetX", goja.Null())
		} else {
			inline := r.wrapNode(snapEvent.SnapTargetInline)
			_ = obj.Set("snapTargetInline", inline)
			_ = obj.Set("snapTargetX", inline)
		}
	}
	if popState := e.AsPopState(); popState != nil {
		if value, ok := popState.State.(goja.Value); ok {
			_ = obj.Set("state", value)
		} else if popState.State == nil {
			_ = obj.Set("state", goja.Null())
		} else {
			_ = obj.Set("state", r.vm.ToValue(popState.State))
		}
	}
	if submitEvent := e.AsSubmit(); submitEvent != nil {
		if submitEvent.Submitter == nil {
			_ = obj.Set("submitter", goja.Null())
		} else {
			_ = obj.Set("submitter", r.wrapNode(submitEvent.Submitter))
		}
	}
	if toggleEvent := e.AsToggle(); toggleEvent != nil {
		_ = obj.Set("oldState", toggleEvent.OldState)
		_ = obj.Set("newState", toggleEvent.NewState)
		if toggleEvent.Source == nil {
			_ = obj.Set("source", goja.Null())
		} else {
			_ = obj.Set("source", r.wrapNode(toggleEvent.Source))
		}
	}
	if formDataEvent := e.AsFormData(); formDataEvent != nil {
		if value, ok := formDataEvent.FormData.(goja.Value); ok {
			_ = obj.Set("formData", value)
		} else if formDataEvent.FormData == nil {
			_ = obj.Set("formData", goja.Null())
		} else {
			_ = obj.Set("formData", formDataEvent.FormData)
		}
	}
	if messageEvent := e.AsMessage(); messageEvent != nil {
		if value, ok := messageEvent.Data.(goja.Value); ok {
			_ = obj.Set("data", value)
		} else {
			_ = obj.Set("data", messageEvent.Data)
		}
		_ = obj.Set("origin", messageEvent.Origin)
		_ = obj.Set("lastEventId", messageEvent.LastEventID)
		if value, ok := messageEvent.Source.(goja.Value); ok {
			_ = obj.Set("source", value)
		} else {
			_ = obj.Set("source", messageEvent.Source)
		}
		ports := r.vm.NewArray()
		for i, port := range messageEvent.Ports {
			value, ok := port.(goja.Value)
			if !ok {
				value = r.vm.ToValue(port)
			}
			_ = ports.Set(strconv.Itoa(i), value)
		}
		if object := r.vm.Get("Object").ToObject(r.vm); object != nil {
			if freeze, ok := goja.AssertFunction(object.Get("freeze")); ok {
				if frozen, err := freeze(object, ports); err == nil {
					ports, _ = frozen.(*goja.Object)
				}
			}
		}
		_ = obj.Set("ports", ports)
	}
	_ = obj.Set("stopPropagation", func() { e.StopPropagation() })
	_ = obj.Set("stopImmediatePropagation", func() { e.StopImmediatePropagation() })
	_ = obj.Set("preventDefault", func() { e.PreventDefault() })
	_ = obj.Set("__passiveListener", e.InPassiveListener())
	_ = obj.DefineAccessorProperty("returnValue", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(!e.DefaultPrevented())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if !call.Argument(0).ToBoolean() {
			e.PreventDefault()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	_ = obj.Set("__getDP__", func() bool { return e.DefaultPrevented() })
	_ = r.vm.Set("__goosieWrappedEvent__", obj)
	_ = r.vm.Set("__goosieEventInterfaceName__", e.InterfaceName())
	_, _ = r.vm.RunString(`Object.defineProperty(__goosieWrappedEvent__, Symbol.toStringTag, {
		value: __goosieEventInterfaceName__, configurable: true
	});`)
	_ = r.vm.Set("__goosieWrappedEvent__", nil)
	_ = r.vm.Set("__goosieEventInterfaceName__", nil)
	_ = r.vm.Set("__ev__", obj)
	_, _ = r.vm.RunString(`
		(function() {
			var o = __ev__;
			var getter = o.__getDP__;
			Object.defineProperty(o, 'defaultPrevented', {
				get: getter,
				configurable: true,
				enumerable: true
			});
		})();
	`)
	_ = r.vm.Set("__ev__", nil)

	if e.Target() != nil {
		_ = obj.Set("target", r.wrapNode(e.Target()))
	}
	if e.CurrentTarget() != nil {
		_ = obj.Set("currentTarget", r.wrapNode(e.CurrentTarget()))
	}

	if me := e.AsMouse(); me != nil {
		_ = obj.Set("clientX", me.ClientX)
		_ = obj.Set("clientY", me.ClientY)
		_ = obj.Set("screenX", me.ScreenX)
		_ = obj.Set("screenY", me.ScreenY)
		if me.RelatedTarget == nil {
			_ = obj.Set("relatedTarget", goja.Null())
		} else {
			_ = obj.Set("relatedTarget", r.wrapNode(me.RelatedTarget))
		}
		if me.PseudoTarget == nil {
			_ = obj.Set("pseudoTarget", goja.Null())
		} else {
			_ = obj.Set("pseudoTarget", r.wrapPseudoElement(me.PseudoTarget))
		}
		_ = obj.Set("button", me.Button)
		_ = obj.Set("buttons", me.Buttons)
		_ = obj.Set("detail", me.Detail)
		_ = obj.Set("which", me.Button+1)
		_ = obj.Set("altKey", me.AltKey)
		_ = obj.Set("ctrlKey", me.CtrlKey)
		_ = obj.Set("shiftKey", me.ShiftKey)
		_ = obj.Set("metaKey", me.MetaKey)
	}
	if fe := e.AsFocus(); fe != nil {
		related := dom.Retarget(fe.RelatedTarget, e.CurrentTarget())
		if related == nil {
			_ = obj.Set("relatedTarget", goja.Null())
		} else {
			_ = obj.Set("relatedTarget", r.wrapNode(related))
		}
	}

	if pe := e.AsPointer(); pe != nil {
		_ = obj.Set("pointerId", pe.PointerID)
		_ = obj.Set("pointerType", pe.PointerType)
		_ = obj.Set("isPrimary", pe.IsPrimary)
		_ = obj.Set("width", pe.Width)
		_ = obj.Set("height", pe.Height)
		_ = obj.Set("pressure", pe.Pressure)
		_ = obj.Set("tiltX", pe.TiltX)
		_ = obj.Set("tiltY", pe.TiltY)
		_ = obj.Set("twist", pe.Twist)
	}

	if we := e.AsWheel(); we != nil {
		_ = obj.Set("deltaX", we.DeltaX)
		_ = obj.Set("deltaY", we.DeltaY)
		_ = obj.Set("deltaZ", we.DeltaZ)
	}

	if te := e.AsTouch(); te != nil {
		_ = obj.Set("touches", r.newTouchList(te.Touches))
		_ = obj.Set("targetTouches", r.newTouchList(te.TargetTouches))
		_ = obj.Set("changedTouches", r.newTouchList(te.ChangedTouches))
		_ = obj.Set("altKey", false)
		_ = obj.Set("ctrlKey", false)
		_ = obj.Set("shiftKey", false)
		_ = obj.Set("metaKey", false)
	}

	if ke := e.AsKeyboard(); ke != nil {
		_ = obj.Set("key", ke.Key)
		_ = obj.Set("code", ke.Code)
		_ = obj.Set("altKey", ke.AltKey)
		_ = obj.Set("ctrlKey", ke.CtrlKey)
		_ = obj.Set("shiftKey", ke.ShiftKey)
		_ = obj.Set("metaKey", ke.MetaKey)
		_ = obj.Set("repeat", ke.Repeat)
		_ = obj.Set("location", ke.Location)
		_ = obj.Set("isComposing", ke.IsComposing)
		_ = obj.Set("charCode", ke.CharCode)
		_ = obj.Set("keyCode", ke.CharCode)
		_ = obj.Set("which", ke.CharCode)
	}
	if input := e.AsInput(); input != nil {
		if input.Data == nil {
			_ = obj.Set("data", goja.Null())
		} else {
			_ = obj.Set("data", *input.Data)
		}
		_ = obj.Set("inputType", input.InputType)
		_ = obj.Set("isComposing", input.IsComposing)
		_ = obj.Set("__targetRanges", r.staticRangeArray(r.inputTargetRangesForTree(input.TargetRanges, e.CurrentTarget())))
		_ = obj.Set("getTargetRanges", func(call goja.FunctionCall) goja.Value {
			if !obj.Get("__dispatching").ToBoolean() {
				return r.vm.NewArray()
			}
			targetShadowRoot := r.shadowRootContainingNode(e.Target())
			if targetShadowRoot != nil {
				currentShadowRoot := r.shadowRootContainingNode(r.getNode(obj.Get("currentTarget")))
				if _, shadow := r.shadowRootFromValue(obj.Get("currentTarget")); shadow != nil {
					currentShadowRoot = shadow
				}
				if currentShadowRoot != targetShadowRoot {
					return r.vm.NewArray()
				}
			}
			ranges := input.TargetRanges
			current := obj.Get("currentTarget")
			node := r.getNode(current)
			if node == nil && r.domDoc != nil && current != nil && !goja.IsNull(current) && !goja.IsUndefined(current) {
				if object, ok := current.(*goja.Object); ok && object.Get("nodeType") != nil && object.Get("nodeType").ToInteger() == int64(dom.NodeDocument) {
					node = &r.domDoc.Node
				}
			}
			if node != nil {
				ranges = r.inputTargetRangesForTree(ranges, node)
			} else if _, shadow := r.shadowRootFromValue(current); shadow != nil {
				ranges = r.inputTargetRangesForShadowRoot(ranges, shadow)
			}
			return r.staticRangeArray(ranges)
		})
		if input.DataTransfer == nil {
			_ = obj.Set("__dataTransfer", goja.Null())
		} else {
			_ = obj.Set("__dataTransfer", r.wrapDataTransfer(input.DataTransfer))
		}
	}
	if clipboard := e.AsClipboard(); clipboard != nil {
		if clipboard.ClipboardData == nil {
			_ = obj.Set("__clipboardData", goja.Null())
		} else {
			_ = obj.Set("__clipboardData", r.wrapDataTransfer(clipboard.ClipboardData))
		}
	}
	if composition := e.AsComposition(); composition != nil {
		_ = obj.Set("data", composition.Data)
	}

	if de := e.AsDrag(); de != nil {
		_ = obj.Set("clientX", de.ClientX)
		_ = obj.Set("clientY", de.ClientY)
		_ = obj.Set("screenX", de.ScreenX)
		_ = obj.Set("screenY", de.ScreenY)
		if de.RelatedTarget == nil {
			_ = obj.Set("relatedTarget", goja.Null())
		} else {
			_ = obj.Set("relatedTarget", r.wrapNode(de.RelatedTarget))
		}
		_ = obj.Set("button", de.Button)
		_ = obj.Set("altKey", de.AltKey)
		_ = obj.Set("ctrlKey", de.CtrlKey)
		_ = obj.Set("shiftKey", de.ShiftKey)
		_ = obj.Set("metaKey", de.MetaKey)
		_ = obj.Set("dataTransfer", r.wrapDataTransfer(de.DataTransfer))
	}

	return obj
}
