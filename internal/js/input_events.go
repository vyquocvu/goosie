package js

import (
	"fmt"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) installInputEventConstructors() {
	e := newInputEventCtorEnv(r)
	e.setupBasicEventConstructors()
	e.setupKeyboardEventConstructors()
	e.setupUIEventConstructor()
	e.setupRemainingEventConstructors()
}

type inputEventCtorEnv struct {
	r               *Runtime
	isTrustedGetter goja.Value
	setIsTrusted    func(obj *goja.Object, trusted bool)
	readBool        func(obj *goja.Object, name string) bool
	readInt         func(obj *goja.Object, name string) int64
	readInit        func(init goja.Value) (*goja.Object, bool, bool)
	constructor     func(name string, keyboard bool) goja.Value
}

func newInputEventCtorEnv(r *Runtime) *inputEventCtorEnv {
	e := &inputEventCtorEnv{r: r}
	e.isTrustedGetter = r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return call.This.ToObject(r.vm).Get("__isTrusted")
	})
	e.setIsTrusted = func(obj *goja.Object, trusted bool) {
		_ = obj.Set("__isTrusted", trusted)
		_ = obj.DefineAccessorProperty("isTrusted", e.isTrustedGetter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	e.readBool = func(obj *goja.Object, name string) bool {
		if obj == nil {
			return false
		}
		value := obj.Get(name)
		return value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) && value.ToBoolean()
	}
	e.readInt = func(obj *goja.Object, name string) int64 {
		if obj == nil {
			return 0
		}
		value := obj.Get(name)
		if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
			return 0
		}
		return value.ToInteger()
	}
	e.readInit = func(init goja.Value) (*goja.Object, bool, bool) {
		if init == nil || goja.IsNull(init) || goja.IsUndefined(init) {
			return nil, false, false
		}
		obj := init.ToObject(r.vm)
		return obj, e.readBool(obj, "bubbles"), e.readBool(obj, "cancelable")
	}
	e.constructor = func(name string, keyboard bool) goja.Value {
		ctor := func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				panic(r.vm.NewTypeError("Failed to construct '" + name + "': 1 argument required"))
			}
			typ := ""
			if len(call.Arguments) > 0 && call.Arguments[0] != nil {
				typ = r.jsToString(call.Arguments[0])
			}
			var init *goja.Object
			bubbles, cancelable := false, false
			if len(call.Arguments) > 1 {
				init, bubbles, cancelable = e.readInit(call.Arguments[1])
			}
			obj := call.This.ToObject(r.vm)
			_ = obj.Set("type", typ)
			_ = obj.Set("bubbles", bubbles)
			_ = obj.Set("cancelable", cancelable)
			_ = obj.Set("composed", e.readBool(init, "composed"))
			e.setIsTrusted(obj, false)
			_ = obj.Set("defaultPrevented", false)
			_ = obj.Set("target", goja.Null())
			_ = obj.Set("currentTarget", goja.Null())
			_ = obj.Set("eventPhase", 0)
			_ = obj.Set("srcElement", goja.Null())
			_ = obj.Set("__passiveListener", false)
			_ = obj.Set("__dispatching", false)
			_ = obj.Set("__initialized", true)
			_ = obj.Set("__goosieEvent", true)
			_ = obj.Set("__timeStamp", r.eventTimestampNow())
			if keyboard {
				_ = obj.Set("__goosieEventInterface", "KeyboardEvent")
				for _, key := range []string{"key", "code"} {
					v := ""
					if init != nil && init.Get(key) != nil && !goja.IsUndefined(init.Get(key)) {
						v = init.Get(key).String()
					}
					_ = obj.Set(key, v)
				}
				for _, key := range []string{"altKey", "ctrlKey", "shiftKey", "metaKey", "repeat"} {
					v := e.readBool(init, key)
					_ = obj.Set(key, v)
				}
				_ = obj.Set("isComposing", e.readBool(init, "isComposing"))
				for _, key := range []string{"charCode", "keyCode", "which"} {
					v := int64(0)
					if init != nil && init.Get(key) != nil && !goja.IsUndefined(init.Get(key)) {
						v = init.Get(key).ToInteger()
					}
					_ = obj.Set(key, v)
				}
				view := goja.Value(goja.Null())
				detail := int64(0)
				if init != nil {
					if v := init.Get("view"); v != nil && !goja.IsUndefined(v) {
						view = v
					}
					if v := init.Get("detail"); v != nil && !goja.IsUndefined(v) {
						detail = v.ToInteger()
					}
				}
				if !goja.IsNull(view) {
					if _, ok := view.(*goja.Object); !ok {
						panic(r.vm.NewTypeError("KeyboardEvent view must be a Window or null"))
					}
				}
				_ = obj.Set("view", view)
				_ = obj.Set("detail", detail)
				location := int64(0)
				if init != nil && init.Get("location") != nil && !goja.IsUndefined(init.Get("location")) {
					location = init.Get("location").ToInteger()
				}
				_ = obj.Set("location", location)
			} else if name == "AnimationEvent" || name == "TransitionEvent" {
				_ = obj.Set("__goosieEventInterface", name)
				fields := map[string]goja.Value{}
				if name == "AnimationEvent" {
					fields["animationName"] = r.vm.ToValue("")
				} else {
					fields["propertyName"] = r.vm.ToValue("")
				}
				fields["elapsedTime"] = r.vm.ToValue(float64(0))
				fields["pseudoElement"] = r.vm.ToValue("")
				if init != nil {
					for field := range fields {
						if v := init.Get(field); v != nil && !goja.IsUndefined(v) {
							fields[field] = v
						}
					}
				}
				for field, v := range fields {
					_ = obj.Set(field, v)
				}
			}
			_ = obj.Set("preventDefault", func() {
				if cancelable && !obj.Get("__passiveListener").ToBoolean() {
					_ = obj.Set("defaultPrevented", true)
				}
			})
			_ = obj.DefineAccessorProperty("returnValue", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
				return r.vm.ToValue(!obj.Get("defaultPrevented").ToBoolean())
			}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				if !call.Argument(0).ToBoolean() && cancelable && !obj.Get("__passiveListener").ToBoolean() {
					_ = obj.Set("defaultPrevented", true)
				}
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			_ = obj.Set("stopPropagation", func() { _ = obj.Set("__propagationStopped", true) })
			_ = obj.Set("stopImmediatePropagation", func() { _ = obj.Set("__propagationStopped", true); _ = obj.Set("__immediateStopped", true) })
			_ = obj.DefineAccessorProperty("cancelBubble", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
				return r.vm.ToValue(obj.Get("__propagationStopped").ToBoolean())
			}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				if call.Argument(0).ToBoolean() {
					_ = obj.Set("__propagationStopped", true)
				}
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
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
					values[i] = path.Get(fmt.Sprint(i))
				}
				return r.vm.NewArray(values...)
			})
			_ = obj.Set("__composedPath", r.vm.NewArray())
			return obj
		}
		native := r.vm.ToValue(ctor)
		functionConstructor := r.vm.Get("Function")
		createWrapper, ok := goja.AssertFunction(functionConstructor)
		if !ok {
			panic(r.vm.NewTypeError("Function constructor is unavailable"))
		}
		body := fmt.Sprintf("return function %s(type, init) { if (!new.target) throw new TypeError(%q); if (arguments.length === 0) throw new TypeError(%q); return native.call(this, type, init); };", name, name+" constructor requires 'new'", "Failed to construct '"+name+"': 1 argument required")
		factoryValue, err := createWrapper(functionConstructor, r.vm.ToValue("native"), r.vm.ToValue(body))
		if err != nil {
			panic(err)
		}
		factory, ok := goja.AssertFunction(factoryValue)
		if !ok {
			panic(r.vm.NewTypeError("Unable to create " + name + " constructor"))
		}
		wrapped, err := factory(goja.Undefined(), native)
		if err != nil {
			panic(err)
		}
		return wrapped
	}
	return e
}

func (e *inputEventCtorEnv) setupBasicEventConstructors() {
	_ = e.r.vm.Set("Event", e.constructor("Event", false))
	for _, name := range []string{"AnimationEvent", "BeforeUnloadEvent", "DeviceMotionEvent", "DeviceOrientationEvent", "DragEvent", "HashChangeEvent", "StorageEvent", "TextEvent", "TransitionEvent"} {
		if existing := e.r.vm.Get(name); existing == nil || goja.IsUndefined(existing) {
			_ = e.r.vm.Set(name, e.constructor(name, false))
		}
	}
	if eventCtor, ok := e.r.vm.Get("Event").(*goja.Object); ok {
		_ = e.r.vm.Set("GamepadEvent", eventCtor)
		if eventProto, ok := eventCtor.Get("prototype").(*goja.Object); ok {
			_ = eventProto.DefineAccessorProperty("timeStamp", e.r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				if obj, ok := call.This.(*goja.Object); ok {
					if v := obj.Get("__timeStamp"); v != nil && !goja.IsUndefined(v) {
						return v
					}
				}
				return e.r.vm.ToValue(float64(0))
			}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
			for name, value := range map[string]int{"NONE": 0, "CAPTURING_PHASE": 1, "AT_TARGET": 2, "BUBBLING_PHASE": 3} {
				_ = eventProto.Set(name, value)
				_ = eventCtor.Set(name, value)
			}
			_ = eventProto.Set("initEvent", func(call goja.FunctionCall) goja.Value {
				event := call.This.ToObject(e.r.vm)
				if len(call.Arguments) == 0 {
					panic(e.r.vm.NewTypeError("Failed to execute 'initEvent': 1 argument required"))
				}
				if event.Get("__dispatching").ToBoolean() {
					return goja.Undefined()
				}
				if len(call.Arguments) > 0 {
					_ = event.Set("type", e.r.jsToString(call.Arguments[0]))
				}
				_ = event.Set("bubbles", len(call.Arguments) > 1 && call.Arguments[1].ToBoolean())
				_ = event.Set("cancelable", len(call.Arguments) > 2 && call.Arguments[2].ToBoolean())
				_ = event.Set("defaultPrevented", false)
				_ = event.Set("__propagationStopped", false)
				_ = event.Set("__immediateStopped", false)
				_ = event.Set("__initialized", true)
				return goja.Undefined()
			})
			customProto := e.r.vm.NewObject()
			_ = customProto.SetPrototype(eventProto)
			_ = customProto.Set("initCustomEvent", func(call goja.FunctionCall) goja.Value {
				event := call.This.ToObject(e.r.vm)
				if len(call.Arguments) == 0 {
					panic(e.r.vm.NewTypeError("Failed to execute 'initCustomEvent': 1 argument required"))
				}
				if event.Get("__dispatching").ToBoolean() {
					return goja.Undefined()
				}
				if len(call.Arguments) > 0 {
					_ = event.Set("type", e.r.jsToString(call.Arguments[0]))
				}
				if len(call.Arguments) > 1 {
					_ = event.Set("bubbles", call.Arguments[1].ToBoolean())
				}
				if len(call.Arguments) > 2 {
					_ = event.Set("cancelable", call.Arguments[2].ToBoolean())
				}
				if len(call.Arguments) > 3 {
					_ = event.Set("detail", call.Arguments[3])
				} else {
					_ = event.Set("detail", goja.Null())
				}
				_ = event.Set("defaultPrevented", false)
				_ = event.Set("__propagationStopped", false)
				_ = event.Set("__immediateStopped", false)
				_ = event.Set("__initialized", true)
				return goja.Undefined()
			})
			customCtor := e.r.nameConstructor("CustomEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
				typ := ""
				if len(call.Arguments) > 0 && call.Arguments[0] != nil {
					typ = e.r.jsToString(call.Arguments[0])
				}
				var init *goja.Object
				bubbles, cancelable := false, false
				if len(call.Arguments) > 1 {
					init, bubbles, cancelable = e.readInit(call.Arguments[1])
				}
				obj := call.This
				_ = obj.Set("type", typ)
				_ = obj.Set("bubbles", bubbles)
				_ = obj.Set("cancelable", cancelable)
				_ = obj.Set("composed", e.readBool(init, "composed"))
				_ = obj.Set("isTrusted", false)
				_ = obj.Set("defaultPrevented", false)
				_ = obj.Set("target", goja.Null())
				_ = obj.Set("currentTarget", goja.Null())
				_ = obj.Set("eventPhase", 0)
				_ = obj.Set("__passiveListener", false)
				_ = obj.Set("__dispatching", false)
				_ = obj.Set("__initialized", true)
				_ = obj.Set("__goosieEvent", true)
				_ = obj.Set("__timeStamp", e.r.eventTimestampNow())
				detail := goja.Null()
				if init != nil && init.Get("detail") != nil && !goja.IsUndefined(init.Get("detail")) {
					detail = init.Get("detail")
				}
				_ = obj.Set("detail", detail)
				_ = obj.Set("preventDefault", func() {
					if cancelable && !obj.Get("__passiveListener").ToBoolean() {
						_ = obj.Set("defaultPrevented", true)
					}
				})
				_ = obj.Set("stopPropagation", func() {})
				_ = obj.Set("stopImmediatePropagation", func() { _ = obj.Set("__immediateStopped", true) })
				_ = obj.DefineAccessorProperty("returnValue", e.r.vm.ToValue(func(goja.FunctionCall) goja.Value {
					return e.r.vm.ToValue(!obj.Get("defaultPrevented").ToBoolean())
				}), e.r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
					if !call.Argument(0).ToBoolean() {
						if fn, ok := goja.AssertFunction(obj.Get("preventDefault")); ok {
							_, _ = fn(obj)
						}
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
				_ = obj.Set("composedPath", func() goja.Value {
					if !obj.Get("__dispatching").ToBoolean() {
						return e.r.vm.NewArray()
					}
					path, _ := obj.Get("__composedPath").(*goja.Object)
					if path == nil {
						return e.r.vm.NewArray()
					}
					length := path.Get("length").ToInteger()
					values := make([]interface{}, length)
					for i := int64(0); i < length; i++ {
						values[i] = path.Get(fmt.Sprint(i))
					}
					return e.r.vm.NewArray(values...)
				})
				_ = obj.Set("__composedPath", e.r.vm.NewArray())
				return obj
			})).(*goja.Object)
			_ = customCtor.Set("prototype", customProto)
			_ = customProto.Set("constructor", customCtor)
			_ = e.r.vm.Set("CustomEvent", customCtor)
			snapProto := e.r.vm.NewObject()
			_ = snapProto.SetPrototype(eventProto)
			snapCtor := e.r.nameConstructor("SnapEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
				if len(call.Arguments) == 0 {
					panic(e.r.vm.NewTypeError("Failed to construct 'SnapEvent': 1 argument required"))
				}
				typ := e.r.jsToString(call.Arguments[0])
				var init *goja.Object
				bubbles, cancelable := false, false
				if len(call.Arguments) > 1 {
					init, bubbles, cancelable = e.readInit(call.Arguments[1])
				}
				obj := call.This
				_ = obj.Set("type", typ)
				_ = obj.Set("bubbles", bubbles)
				_ = obj.Set("cancelable", cancelable)
				_ = obj.Set("isTrusted", false)
				_ = obj.Set("defaultPrevented", false)
				_ = obj.Set("target", goja.Null())
				_ = obj.Set("currentTarget", goja.Null())
				_ = obj.Set("eventPhase", 0)
				_ = obj.Set("__passiveListener", false)
				_ = obj.Set("__dispatching", false)
				_ = obj.Set("__initialized", true)
				_ = obj.Set("__goosieEvent", true)
				_ = obj.Set("__goosieEventInterface", "SnapEvent")
				_ = obj.Set("__timeStamp", e.r.eventTimestampNow())
				for _, field := range []string{"snapTargetBlock", "snapTargetInline"} {
					value := goja.Value(goja.Null())
					if init != nil {
						if got := init.Get(field); got != nil && !goja.IsUndefined(got) {
							value = got
						}
					}
					_ = obj.Set(field, value)
				}
				_ = obj.Set("preventDefault", func() {
					if cancelable && !obj.Get("__passiveListener").ToBoolean() {
						_ = obj.Set("defaultPrevented", true)
					}
				})
				_ = obj.Set("stopPropagation", func() { _ = obj.Set("__propagationStopped", true) })
				_ = obj.Set("stopImmediatePropagation", func() {
					_ = obj.Set("__propagationStopped", true)
					_ = obj.Set("__immediateStopped", true)
				})
				_ = obj.Set("__composedPath", e.r.vm.NewArray())
				return obj
			})).(*goja.Object)
			_ = snapCtor.Set("prototype", snapProto)
			_ = snapProto.Set("constructor", snapCtor)
			_ = e.r.vm.Set("SnapEvent", snapCtor)
		}
	}
}

func (e *inputEventCtorEnv) setupKeyboardEventConstructors() {
	_ = e.r.vm.Set("KeyboardEvent", e.constructor("KeyboardEvent", true))
	if ctor, ok := e.r.vm.Get("KeyboardEvent").(*goja.Object); ok {
		if proto, ok := ctor.Get("prototype").(*goja.Object); ok {
			for name, value := range map[string]int{"DOM_KEY_LOCATION_STANDARD": 0, "DOM_KEY_LOCATION_LEFT": 1, "DOM_KEY_LOCATION_RIGHT": 2, "DOM_KEY_LOCATION_NUMPAD": 3} {
				_ = proto.Set(name, value)
				_ = ctor.Set(name, value)
			}
			_ = proto.Set("initKeyboardEvent", func(call goja.FunctionCall) goja.Value {
				obj := call.This.ToObject(e.r.vm)
				if obj.Get("__dispatching").ToBoolean() {
					return goja.Undefined()
				}
				if len(call.Arguments) > 0 {
					_ = obj.Set("type", e.r.jsToString(call.Arguments[0]))
				}
				if len(call.Arguments) > 1 {
					_ = obj.Set("bubbles", call.Arguments[1].ToBoolean())
				}
				if len(call.Arguments) > 2 {
					_ = obj.Set("cancelable", call.Arguments[2].ToBoolean())
				}
				if len(call.Arguments) > 4 {
					_ = obj.Set("key", call.Arguments[4].String())
				}
				if len(call.Arguments) > 5 {
					_ = obj.Set("location", call.Arguments[5].ToInteger())
				}
				if len(call.Arguments) > 6 {
					_ = obj.Set("ctrlKey", call.Arguments[6].ToBoolean())
				}
				if len(call.Arguments) > 7 {
					_ = obj.Set("altKey", call.Arguments[7].ToBoolean())
				}
				if len(call.Arguments) > 8 {
					_ = obj.Set("shiftKey", call.Arguments[8].ToBoolean())
				}
				if len(call.Arguments) > 9 {
					_ = obj.Set("metaKey", call.Arguments[9].ToBoolean())
				}
				return goja.Undefined()
			})
		}
	}
	_ = e.r.vm.Set("InputEvent", e.r.nameConstructor("InputEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		data := goja.Null()
		inputType := ""
		isComposing := false
		dataTransfer := goja.Null()
		targetRangeStates := make([]*jsRange, 0)
		if init != nil {
			if value := init.Get("data"); value != nil && !goja.IsUndefined(value) {
				if goja.IsNull(value) {
					data = goja.Null()
				} else {
					data = e.r.vm.ToValue(value.String())
				}
			}
			if value := init.Get("inputType"); value != nil && !goja.IsUndefined(value) {
				inputType = value.String()
			}
			if value := init.Get("dataTransfer"); value != nil && !goja.IsUndefined(value) {
				if !goja.IsNull(value) {
					provided, ok := value.(*goja.Object)
					if !ok {
						panic(e.r.vm.NewTypeError("InputEvent dataTransfer must be a DataTransfer or null"))
					}
					isDataTransfer := false
					for _, wrapper := range e.r.dtWrappers {
						if wrapper == provided {
							isDataTransfer = true
							break
						}
					}
					if !isDataTransfer {
						panic(e.r.vm.NewTypeError("InputEvent dataTransfer must be a DataTransfer or null"))
					}
					dataTransfer = value
				}
			}
			isComposing = e.readBool(init, "isComposing")
			if value := init.Get("targetRanges"); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
				items := eventPorts(value, e.r.vm)
				if items == nil && value.ToObject(e.r.vm).Get("length").ToInteger() != 0 {
					panic(e.r.vm.NewTypeError("InputEvent targetRanges must be a sequence of StaticRange objects"))
				}
				for _, item := range items {
					staticRange, ok := item.(*goja.Object)
					state := getStaticRange(staticRange)
					if !ok || state == nil {
						panic(e.r.vm.NewTypeError("InputEvent targetRanges must contain only StaticRange objects"))
					}
					ran := &jsRange{
						start: rangeBoundary{container: state.StartContainer, offset: state.StartOffset},
						end:   rangeBoundary{container: state.EndContainer, offset: state.EndOffset},
					}
					e.r.registerLiveRange(ran)
					targetRangeStates = append(targetRangeStates, ran)
				}
			}
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("defaultPrevented", false)
		_ = obj.Set("isTrusted", false)
		_ = obj.Set("__goosieEventInterface", "InputEvent")
		_ = obj.Set("data", data)
		_ = obj.Set("inputType", inputType)
		_ = obj.Set("isComposing", isComposing)
		_ = obj.Set("__dataTransfer", dataTransfer)
		_ = obj.Set("__targetRanges", e.r.vm.NewArray())
		_ = obj.Set("getTargetRanges", func() goja.Value {
			items := make([]interface{}, 0, len(targetRangeStates))
			staticRanges := make([]dom.StaticRange, 0, len(targetRangeStates))
			for _, ran := range targetRangeStates {
				if ran.start.container == nil || ran.end.container == nil {
					panic(e.r.domError("InvalidStateError", "The StaticRange no longer has valid boundary nodes"))
				}
				if ran.start.offset > nodeChildCount(ran.start.container) || ran.end.offset > nodeChildCount(ran.end.container) {
					panic(e.r.domError("IndexSizeError", "The StaticRange offset is greater than the node length"))
				}
				staticRanges = append(staticRanges, dom.StaticRange{
					StartContainer: ran.start.container, StartOffset: ran.start.offset,
					EndContainer: ran.end.container, EndOffset: ran.end.offset,
				})
			}
			currentValue := obj.Get("currentTarget")
			targetShadowRoot := e.r.shadowRootContainingNode(e.r.getNode(obj.Get("target")))
			currentShadowRoot := e.r.shadowRootContainingNode(e.r.getNode(currentValue))
			if _, shadow := e.r.shadowRootFromValue(currentValue); shadow != nil {
				currentShadowRoot = shadow
			}
			if targetShadowRoot != nil && currentShadowRoot != targetShadowRoot {
				return e.r.vm.NewArray()
			}
			currentTarget := e.r.getNode(currentValue)
			if currentTarget == nil && e.r.domDoc != nil && currentValue != nil && !goja.IsNull(currentValue) && !goja.IsUndefined(currentValue) {
				if object, ok := currentValue.(*goja.Object); ok && object.Get("nodeType") != nil && object.Get("nodeType").ToInteger() == int64(dom.NodeDocument) {
					currentTarget = &e.r.domDoc.Node
				}
			}
			if currentTarget != nil {
				staticRanges = e.r.inputTargetRangesForTree(staticRanges, currentTarget)
			} else if _, shadow := e.r.shadowRootFromValue(currentValue); shadow != nil {
				staticRanges = e.r.inputTargetRangesForShadowRoot(staticRanges, shadow)
			}
			for _, ran := range staticRanges {
				items = append(items, e.r.wrapStaticRange(ran))
			}
			return e.r.vm.NewArray(items...)
		})
		_ = obj.Set("preventDefault", func() {
			if cancelable {
				_ = obj.Set("defaultPrevented", true)
			}
		})
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	_ = e.r.vm.Set("ClipboardEvent", e.r.nameConstructor("ClipboardEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		clipboardData := goja.Null()
		if init != nil {
			if value := init.Get("clipboardData"); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
				provided, ok := value.(*goja.Object)
				isDataTransfer := false
				if ok {
					for _, wrapper := range e.r.dtWrappers {
						if wrapper == provided {
							isDataTransfer = true
							break
						}
					}
				}
				if !isDataTransfer {
					panic(e.r.vm.NewTypeError("ClipboardEvent clipboardData must be a DataTransfer or null"))
				}
				clipboardData = value
			}
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("defaultPrevented", false)
		_ = obj.Set("isTrusted", false)
		_ = obj.Set("__goosieEventInterface", "ClipboardEvent")
		_ = obj.Set("__clipboardData", clipboardData)
		_ = obj.Set("preventDefault", func() { _ = obj.Set("defaultPrevented", true) })
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	_ = e.r.vm.Set("CompositionEvent", e.r.nameConstructor("CompositionEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		data := ""
		view := goja.Value(goja.Null())
		detail := int64(0)
		if init != nil {
			if value := init.Get("data"); value != nil && !goja.IsUndefined(value) {
				data = value.String()
			}
			if value := init.Get("view"); value != nil && !goja.IsUndefined(value) {
				view = value
			}
			if value := init.Get("detail"); value != nil && !goja.IsUndefined(value) {
				detail = value.ToInteger()
			}
		}
		if !goja.IsNull(view) {
			if _, ok := view.(*goja.Object); !ok {
				panic(e.r.vm.NewTypeError("CompositionEvent view must be a Window or null"))
			}
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("defaultPrevented", false)
		_ = obj.Set("isTrusted", false)
		_ = obj.Set("__goosieEventInterface", "CompositionEvent")
		_ = obj.Set("view", view)
		_ = obj.Set("detail", detail)
		_ = obj.Set("data", data)
		_ = obj.Set("preventDefault", func() { _ = obj.Set("defaultPrevented", true) })
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	_ = e.r.vm.Set("MouseEvent", e.r.nameConstructor("MouseEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("composed", e.readBool(init, "composed"))
		_ = obj.Set("defaultPrevented", false)
		e.setIsTrusted(obj, false)
		_ = obj.Set("__dispatching", false)
		_ = obj.Set("__initialized", true)
		_ = obj.Set("__goosieEvent", true)
		_ = obj.Set("__timeStamp", e.r.eventTimestampNow())
		_ = obj.Set("__goosieEventInterface", "MouseEvent")
		for _, key := range []string{"clientX", "clientY", "screenX", "screenY", "button", "buttons", "detail"} {
			v := int64(0)
			if init != nil && init.Get(key) != nil && !goja.IsUndefined(init.Get(key)) {
				v = init.Get(key).ToInteger()
			}
			_ = obj.Set(key, v)
		}
		_ = obj.Set("which", e.readInt(init, "button")+1)
		for _, key := range []string{"offsetX", "offsetY", "pageX", "pageY", "movementX", "movementY"} {
			v := int64(0)
			if init != nil && init.Get(key) != nil && !goja.IsUndefined(init.Get(key)) {
				v = init.Get(key).ToInteger()
			} else if key == "pageX" {
				v = e.readInt(init, "clientX")
			} else if key == "pageY" {
				v = e.readInt(init, "clientY")
			}
			_ = obj.Set(key, v)
		}
		view := goja.Value(goja.Null())
		if init != nil && init.Get("view") != nil && !goja.IsUndefined(init.Get("view")) {
			view = init.Get("view")
			if !goja.IsNull(view) {
				if _, ok := view.(*goja.Object); !ok {
					panic(e.r.vm.NewTypeError("MouseEvent view must be a Window or null"))
				}
			}
		}
		_ = obj.Set("view", view)
		relatedTarget := goja.Value(goja.Null())
		if init != nil && init.Get("relatedTarget") != nil && !goja.IsUndefined(init.Get("relatedTarget")) {
			relatedTarget = init.Get("relatedTarget")
			if !goja.IsNull(relatedTarget) {
				if _, ok := relatedTarget.(*goja.Object); !ok {
					panic(e.r.vm.NewTypeError("MouseEvent relatedTarget must be an EventTarget or null"))
				}
			}
		}
		_ = obj.Set("relatedTarget", relatedTarget)
		for _, key := range []string{"altKey", "ctrlKey", "shiftKey", "metaKey"} {
			_ = obj.Set(key, e.readBool(init, key))
		}
		pseudoTarget := goja.Value(goja.Null())
		if init != nil && init.Get("pseudoTarget") != nil && !goja.IsUndefined(init.Get("pseudoTarget")) {
			pseudoTarget = init.Get("pseudoTarget")
		}
		_ = obj.Set("pseudoTarget", pseudoTarget)
		_ = obj.Set("preventDefault", func() { _ = obj.Set("defaultPrevented", true) })
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	_ = e.r.vm.Set("PointerEvent", e.r.nameConstructor("PointerEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("composed", e.readBool(init, "composed"))
		_ = obj.Set("defaultPrevented", false)
		_ = obj.Set("isTrusted", false)
		_ = obj.Set("__goosieEvent", true)
		_ = obj.Set("__timeStamp", e.r.eventTimestampNow())
		_ = obj.Set("__goosieEventInterface", "PointerEvent")
		for _, key := range []string{"clientX", "clientY", "screenX", "screenY", "button", "buttons", "detail", "pointerId", "width", "height", "tiltX", "tiltY", "twist"} {
			v := int64(0)
			if init != nil && init.Get(key) != nil && !goja.IsUndefined(init.Get(key)) {
				v = init.Get(key).ToInteger()
			}
			_ = obj.Set(key, v)
		}
		_ = obj.Set("which", e.readInt(init, "button")+1)
		for _, key := range []string{"altKey", "ctrlKey", "shiftKey", "metaKey", "isPrimary"} {
			_ = obj.Set(key, e.readBool(init, key))
		}
		pointerType := ""
		if init != nil && init.Get("pointerType") != nil && !goja.IsUndefined(init.Get("pointerType")) {
			pointerType = init.Get("pointerType").String()
		}
		_ = obj.Set("pointerType", pointerType)
		pressure := 0.0
		if init != nil && init.Get("pressure") != nil && !goja.IsUndefined(init.Get("pressure")) {
			pressure = init.Get("pressure").ToFloat()
		}
		_ = obj.Set("pressure", pressure)
		_ = obj.Set("tangentialPressure", 0)
		_ = obj.Set("preventDefault", func() {
			if cancelable {
				_ = obj.Set("defaultPrevented", true)
			}
		})
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	if pointer, ok := e.r.vm.Get("PointerEvent").(*goja.Object); ok {
		if pointerProto, ok := pointer.Get("prototype").(*goja.Object); ok {
			if mouse, ok := e.r.vm.Get("MouseEvent").(*goja.Object); ok {
				if mouseProto, ok := mouse.Get("prototype").(*goja.Object); ok {
					pointerProto.SetPrototype(mouseProto)
				}
			}
		}
	}
	_ = e.r.vm.Set("ProgressEvent", e.r.nameConstructor("ProgressEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("defaultPrevented", false)
		_ = obj.Set("isTrusted", false)
		_ = obj.Set("__goosieEvent", true)
		_ = obj.Set("__timeStamp", e.r.eventTimestampNow())
		_ = obj.Set("__goosieEventInterface", "ProgressEvent")
		_ = obj.Set("lengthComputable", e.readBool(init, "lengthComputable"))
		for _, key := range []string{"loaded", "total"} {
			value := int64(0)
			if init != nil && init.Get(key) != nil && !goja.IsUndefined(init.Get(key)) {
				value = init.Get(key).ToInteger()
			}
			_ = obj.Set(key, value)
		}
		_ = obj.Set("preventDefault", func() {
			if cancelable {
				_ = obj.Set("defaultPrevented", true)
			}
		})
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	if ctor, ok := e.r.vm.Get("MouseEvent").(*goja.Object); ok {
		if proto, ok := ctor.Get("prototype").(*goja.Object); ok {
			_ = proto.Set("initMouseEvent", func(call goja.FunctionCall) goja.Value {
				obj := call.This.ToObject(e.r.vm)
				if obj.Get("__dispatching").ToBoolean() {
					return goja.Undefined()
				}
				if len(call.Arguments) > 0 {
					_ = obj.Set("type", e.r.jsToString(call.Arguments[0]))
				}
				if len(call.Arguments) > 1 {
					_ = obj.Set("bubbles", call.Arguments[1].ToBoolean())
				}
				if len(call.Arguments) > 2 {
					_ = obj.Set("cancelable", call.Arguments[2].ToBoolean())
				}
				return goja.Undefined()
			})
		}
	}
}

func (e *inputEventCtorEnv) setupUIEventConstructor() {
	uiEventCtor := e.r.nameConstructor("UIEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("view", goja.Null())
		_ = obj.Set("detail", int64(0))
		if init != nil {
			if v := init.Get("view"); v != nil && !goja.IsUndefined(v) {
				_ = obj.Set("view", v)
			}
			if v := init.Get("detail"); v != nil && !goja.IsUndefined(v) {
				_ = obj.Set("detail", v.ToInteger())
			}
		}
		if view := obj.Get("view"); !goja.IsNull(view) {
			if _, ok := view.(*goja.Object); !ok {
				panic(e.r.vm.NewTypeError("UIEvent view must be a Window or null"))
			}
		}
		_ = obj.Set("defaultPrevented", false)
		e.setIsTrusted(obj, false)
		_ = obj.Set("__dispatching", false)
		_ = obj.Set("__initialized", true)
		_ = obj.Set("__goosieEvent", true)
		_ = obj.Set("__timeStamp", e.r.eventTimestampNow())
		_ = obj.Set("__goosieEventInterface", "UIEvent")
		_ = obj.Set("target", goja.Null())
		_ = obj.Set("currentTarget", goja.Null())
		_ = obj.Set("eventPhase", 0)
		_ = obj.Set("preventDefault", func() {
			if obj.Get("cancelable").ToBoolean() {
				_ = obj.Set("defaultPrevented", true)
			}
		})
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	}))
	_ = e.r.vm.Set("UIEvent", uiEventCtor)
	if ctor, ok := uiEventCtor.(*goja.Object); ok {
		if proto, ok := ctor.Get("prototype").(*goja.Object); ok {
			_ = proto.Set("initUIEvent", func(call goja.FunctionCall) goja.Value {
				obj := call.This.ToObject(e.r.vm)
				if obj.Get("__dispatching").ToBoolean() {
					return goja.Undefined()
				}
				if len(call.Arguments) > 0 {
					_ = obj.Set("type", e.r.jsToString(call.Arguments[0]))
				}
				if len(call.Arguments) > 1 {
					_ = obj.Set("bubbles", call.Arguments[1].ToBoolean())
				}
				if len(call.Arguments) > 2 {
					_ = obj.Set("cancelable", call.Arguments[2].ToBoolean())
				}
				return goja.Undefined()
			})
		}
	}
}

func (e *inputEventCtorEnv) setupRemainingEventConstructors() {
	_ = e.r.vm.Set("FocusEvent", e.r.nameConstructor("FocusEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("composed", e.readBool(init, "composed"))
		_ = obj.Set("defaultPrevented", false)
		e.setIsTrusted(obj, false)
		_ = obj.Set("__dispatching", false)
		_ = obj.Set("__initialized", true)
		_ = obj.Set("__goosieEvent", true)
		_ = obj.Set("__timeStamp", e.r.eventTimestampNow())
		_ = obj.Set("__goosieEventInterface", "FocusEvent")
		view := goja.Value(goja.Null())
		detail := int64(0)
		relatedTarget := goja.Value(goja.Null())
		if init != nil {
			if value := init.Get("view"); value != nil && !goja.IsUndefined(value) {
				view = value
			}
			if value := init.Get("detail"); value != nil && !goja.IsUndefined(value) {
				detail = value.ToInteger()
			}
			if value := init.Get("relatedTarget"); value != nil && !goja.IsUndefined(value) {
				relatedTarget = value
			}
		}
		if !goja.IsNull(view) {
			if _, ok := view.(*goja.Object); !ok {
				panic(e.r.vm.NewTypeError("FocusEvent view must be a Window or null"))
			}
		}
		if !goja.IsNull(relatedTarget) {
			if _, ok := relatedTarget.(*goja.Object); !ok {
				panic(e.r.vm.NewTypeError("FocusEvent relatedTarget must be an EventTarget or null"))
			}
		}
		_ = obj.Set("view", view)
		_ = obj.Set("detail", detail)
		_ = obj.Set("relatedTarget", relatedTarget)
		_ = obj.Set("target", goja.Null())
		_ = obj.Set("currentTarget", goja.Null())
		_ = obj.Set("eventPhase", 0)
		_ = obj.Set("preventDefault", func() {
			if cancelable {
				_ = obj.Set("defaultPrevented", true)
			}
		})
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	_ = e.r.vm.Set("WheelEvent", e.r.nameConstructor("WheelEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("composed", e.readBool(init, "composed"))
		_ = obj.Set("defaultPrevented", false)
		e.setIsTrusted(obj, false)
		_ = obj.Set("__dispatching", false)
		_ = obj.Set("__initialized", true)
		_ = obj.Set("__goosieEvent", true)
		_ = obj.Set("__timeStamp", e.r.eventTimestampNow())
		_ = obj.Set("__goosieEventInterface", "WheelEvent")
		for _, key := range []string{"screenX", "screenY", "clientX", "clientY", "button", "buttons", "detail", "which"} {
			value := int64(0)
			if init != nil && init.Get(key) != nil && !goja.IsUndefined(init.Get(key)) {
				value = init.Get(key).ToInteger()
			}
			_ = obj.Set(key, value)
		}
		for _, key := range []string{"altKey", "ctrlKey", "shiftKey", "metaKey"} {
			_ = obj.Set(key, e.readBool(init, key))
		}
		view := goja.Value(goja.Null())
		relatedTarget := goja.Value(goja.Null())
		if init != nil {
			if value := init.Get("view"); value != nil && !goja.IsUndefined(value) {
				view = value
			}
			if value := init.Get("relatedTarget"); value != nil && !goja.IsUndefined(value) {
				relatedTarget = value
			}
		}
		if !goja.IsNull(view) {
			if _, ok := view.(*goja.Object); !ok {
				panic(e.r.vm.NewTypeError("WheelEvent view must be a Window or null"))
			}
		}
		if !goja.IsNull(relatedTarget) {
			if _, ok := relatedTarget.(*goja.Object); !ok {
				panic(e.r.vm.NewTypeError("WheelEvent relatedTarget must be an EventTarget or null"))
			}
		}
		_ = obj.Set("view", view)
		_ = obj.Set("relatedTarget", relatedTarget)
		for _, key := range []string{"deltaX", "deltaY", "deltaZ"} {
			value := 0.0
			if init != nil && init.Get(key) != nil && !goja.IsUndefined(init.Get(key)) {
				value = init.Get(key).ToFloat()
			}
			_ = obj.Set(key, value)
		}
		deltaMode := int64(0)
		if init != nil && init.Get("deltaMode") != nil && !goja.IsUndefined(init.Get("deltaMode")) {
			deltaMode = init.Get("deltaMode").ToInteger()
		}
		_ = obj.Set("deltaMode", deltaMode)
		_ = obj.Set("preventDefault", func() {
			if cancelable {
				_ = obj.Set("defaultPrevented", true)
			}
		})
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	_ = e.r.vm.Set("ErrorEvent", e.r.nameConstructor("ErrorEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("defaultPrevented", false)
		_ = obj.Set("__goosieEventInterface", "ErrorEvent")
		for _, key := range []string{"message", "filename"} {
			value := ""
			if init != nil && init.Get(key) != nil && !goja.IsUndefined(init.Get(key)) {
				value = init.Get(key).String()
			}
			_ = obj.Set(key, value)
		}
		for _, key := range []string{"lineno", "colno"} {
			var value int64
			if init != nil && init.Get(key) != nil && !goja.IsUndefined(init.Get(key)) {
				value = init.Get(key).ToInteger()
			}
			if value < 0 {
				value = 0
			}
			_ = obj.Set(key, value)
		}
		errorValue := goja.Null()
		if init != nil && init.Get("error") != nil && !goja.IsUndefined(init.Get("error")) {
			errorValue = init.Get("error")
		}
		_ = obj.Set("error", errorValue)
		_ = obj.Set("preventDefault", func() { _ = obj.Set("defaultPrevented", true) })
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	_ = e.r.vm.Set("SubmitEvent", e.r.nameConstructor("SubmitEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("defaultPrevented", false)
		_ = obj.Set("__goosieEventInterface", "SubmitEvent")
		submitter := goja.Null()
		if init != nil {
			if value := init.Get("submitter"); value != nil && !goja.IsUndefined(value) {
				submitter = value
			}
		}
		_ = obj.Set("submitter", submitter)
		_ = obj.Set("preventDefault", func() { _ = obj.Set("defaultPrevented", true) })
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	_ = e.r.vm.Set("ToggleEvent", e.r.nameConstructor("ToggleEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		if len(call.Arguments) == 0 {
			panic(e.r.vm.NewTypeError("Failed to construct 'ToggleEvent': 1 argument required"))
		}
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		oldState, newState := "", ""
		source := goja.Null()
		if init != nil {
			if value := init.Get("oldState"); value != nil && !goja.IsUndefined(value) {
				oldState = value.String()
			}
			if value := init.Get("newState"); value != nil && !goja.IsUndefined(value) {
				newState = value.String()
			}
			if value := init.Get("source"); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
				source = value
			}
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("defaultPrevented", false)
		_ = obj.Set("__goosieEventInterface", "ToggleEvent")
		_ = obj.DefineDataProperty("oldState", e.r.vm.ToValue(oldState), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		_ = obj.DefineDataProperty("newState", e.r.vm.ToValue(newState), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		_ = obj.DefineDataProperty("source", source, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		_ = obj.Set("preventDefault", func() {
			if cancelable {
				_ = obj.Set("defaultPrevented", true)
			}
		})
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	_ = e.r.vm.Set("FormDataEvent", e.r.nameConstructor("FormDataEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("defaultPrevented", false)
		_ = obj.Set("__goosieEventInterface", "FormDataEvent")
		formData := goja.Null()
		if init != nil {
			if value := init.Get("formData"); value != nil && !goja.IsUndefined(value) {
				formData = value
			}
		}
		_ = obj.Set("formData", formData)
		_ = obj.Set("preventDefault", func() { _ = obj.Set("defaultPrevented", true) })
		_ = obj.Set("stopPropagation", func() {})
		_ = obj.Set("stopImmediatePropagation", func() {})
		return obj
	})))
	_ = e.r.vm.Set("MessageEvent", e.r.nameConstructor("MessageEvent", e.r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		typ := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			typ = e.r.jsToString(call.Arguments[0])
		}
		var init *goja.Object
		bubbles, cancelable := false, false
		if len(call.Arguments) > 1 {
			init, bubbles, cancelable = e.readInit(call.Arguments[1])
		}
		obj := call.This
		_ = obj.Set("type", typ)
		_ = obj.Set("bubbles", bubbles)
		_ = obj.Set("cancelable", cancelable)
		_ = obj.Set("defaultPrevented", false)
		_ = obj.Set("target", goja.Null())
		_ = obj.Set("currentTarget", goja.Null())
		_ = obj.Set("eventPhase", 0)
		_ = obj.Set("isTrusted", false)
		_ = obj.Set("__goosieEvent", true)
		_ = obj.Set("__timeStamp", e.r.eventTimestampNow())
		_ = obj.Set("__initialized", true)
		_ = obj.Set("__dispatching", false)
		_ = obj.Set("__propagationStopped", false)
		_ = obj.Set("__immediateStopped", false)
		_ = obj.Set("__passiveListener", false)
		_ = obj.Set("__goosieEventInterface", "MessageEvent")
		data := goja.Null()
		origin, lastEventID := "", ""
		var source goja.Value = goja.Null()
		ports := e.r.vm.NewArray()
		if init != nil {
			if value := init.Get("data"); value != nil && !goja.IsUndefined(value) {
				data = value
			}
			if value := init.Get("origin"); value != nil && !goja.IsUndefined(value) {
				origin = value.String()
			}
			if value := init.Get("lastEventId"); value != nil && !goja.IsUndefined(value) {
				lastEventID = value.String()
			}
			if value := init.Get("source"); value != nil && !goja.IsUndefined(value) {
				source = value
			}
			if value := init.Get("ports"); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
				array := value.ToObject(e.r.vm)
				length := int(array.Get("length").ToInteger())
				if length > 0 && length <= 1024 {
					for i := 0; i < length; i++ {
						_ = ports.Set(fmt.Sprint(i), array.Get(fmt.Sprint(i)))
					}
				}
			}
			if object := e.r.vm.Get("Object").ToObject(e.r.vm); object != nil {
				if freeze, ok := goja.AssertFunction(object.Get("freeze")); ok {
					if frozen, err := freeze(object, ports); err == nil {
						ports, _ = frozen.(*goja.Object)
					}
				}
			}
		}
		_ = obj.Set("data", data)
		_ = obj.Set("origin", origin)
		_ = obj.Set("lastEventId", lastEventID)
		_ = obj.Set("source", source)
		_ = obj.Set("ports", ports)
		_ = obj.Set("preventDefault", func() {
			if cancelable && !obj.Get("__passiveListener").ToBoolean() {
				_ = obj.Set("defaultPrevented", true)
			}
		})
		_ = obj.Set("stopPropagation", func() { _ = obj.Set("__propagationStopped", true) })
		_ = obj.Set("stopImmediatePropagation", func() {
			_ = obj.Set("__propagationStopped", true)
			_ = obj.Set("__immediateStopped", true)
		})
		return obj
	})))
	_, _ = e.r.vm.RunString(`
		Object.defineProperty(Event.prototype, Symbol.toStringTag, { value: "Event", configurable: true });
		Object.defineProperty(Event.prototype, "composedPath", {
			value: function() {
				if (!this.__dispatching) return [];
				const path = this.__composedPath;
				if (!path) return [];
				return Array.from(path);
			},
			writable: true,
			configurable: true
		});
		for (const name of ["UIEvent", "FocusEvent", "MouseEvent", "WheelEvent", "PointerEvent", "ProgressEvent", "KeyboardEvent", "InputEvent", "ClipboardEvent", "CompositionEvent", "ErrorEvent", "SubmitEvent", "ToggleEvent", "FormDataEvent", "MessageEvent"]) {
			Object.setPrototypeOf(globalThis[name].prototype, Event.prototype);
			Object.defineProperty(globalThis[name].prototype, Symbol.toStringTag, { value: name, configurable: true });
		}
		Object.setPrototypeOf(FocusEvent.prototype, UIEvent.prototype);
		Object.setPrototypeOf(CompositionEvent.prototype, UIEvent.prototype);
		Object.setPrototypeOf(KeyboardEvent.prototype, UIEvent.prototype);
		Object.setPrototypeOf(MouseEvent.prototype, UIEvent.prototype);
		Object.setPrototypeOf(WheelEvent.prototype, MouseEvent.prototype);
		Object.setPrototypeOf(PointerEvent.prototype, MouseEvent.prototype);
		Object.defineProperty(InputEvent.prototype, "dataTransfer", {
			get() { return this.__dataTransfer === undefined ? null : this.__dataTransfer; },
			enumerable: true,
			configurable: true
		});
		Object.defineProperty(InputEvent.prototype, "getTargetRanges", {
			value: function() {
				const ranges = this.__targetRanges;
				if (!ranges) return [];
				return Array.from(ranges);
			},
			writable: true,
			configurable: true
		});
		Object.defineProperty(ClipboardEvent.prototype, "clipboardData", {
			get() { return this.__clipboardData === undefined ? null : this.__clipboardData; },
			enumerable: true,
			configurable: true
		});
	`)
}
