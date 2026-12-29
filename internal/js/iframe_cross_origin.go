package js

import (
	"strconv"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) iframeCrossOriginLocation(frame *dom.Node) *goja.Object {
	if r.iframeCrossOriginLocations == nil {
		r.iframeCrossOriginLocations = make(map[*dom.Node]*goja.Object)
	}
	if location := r.iframeCrossOriginLocations[frame]; location != nil {
		return location
	}
	target := r.vm.NewObject()
	_ = target.DefineAccessorProperty("href", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return goja.Undefined()
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.iframeLocationNavigate(frame, NavigationAssign, call)
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = target.Set("assign", func(call goja.FunctionCall) goja.Value {
		return r.iframeLocationNavigate(frame, NavigationAssign, call)
	})
	_ = target.Set("replace", func(call goja.FunctionCall) goja.Value {
		return r.iframeLocationNavigate(frame, NavigationReplace, call)
	})
	_ = target.Set("reload", func(call goja.FunctionCall) goja.Value {
		return r.iframeLocationNavigate(frame, NavigationReload, call)
	})
	location := r.vm.ToValue(r.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(object *goja.Object, property string, _ goja.Value) goja.Value {
			if property == "href" {
				panic(r.domError("SecurityError", "Blocked a cross-origin Location href read"))
			}
			if property == "assign" || property == "replace" || property == "reload" {
				return object.Get(property)
			}
			if property == "then" || property == "Symbol.toStringTag" {
				return goja.Undefined()
			}
			panic(r.domError("SecurityError", "Blocked a cross-origin Location property access"))
		},
		Set: func(_ *goja.Object, property string, value goja.Value, _ goja.Value) bool {
			if property != "href" {
				panic(r.domError("SecurityError", "Blocked a cross-origin Location property assignment"))
			}
			r.iframeLocationNavigate(frame, NavigationAssign, goja.FunctionCall{Arguments: []goja.Value{value}})
			return true
		},
		Has: func(_ *goja.Object, property string) bool {
			if property == "href" || property == "assign" || property == "replace" || property == "reload" || property == "then" {
				return true
			}
			panic(r.domError("SecurityError", "Blocked a cross-origin Location property check"))
		},
		GetOwnPropertyDescriptor: func(object *goja.Object, property string) goja.PropertyDescriptor {
			switch property {
			case "then":
				return goja.PropertyDescriptor{
					Value:        goja.Undefined(),
					Writable:     goja.FLAG_FALSE,
					Enumerable:   goja.FLAG_FALSE,
					Configurable: goja.FLAG_TRUE,
				}
			case "href":
				getDescriptor, ok := goja.AssertFunction(r.vm.Get("Object").ToObject(r.vm).Get("getOwnPropertyDescriptor"))
				if !ok {
					return goja.PropertyDescriptor{}
				}
				descriptor, err := getDescriptor(goja.Undefined(), object, r.vm.ToValue("href"))
				if err != nil || goja.IsUndefined(descriptor) || goja.IsNull(descriptor) {
					return goja.PropertyDescriptor{}
				}
				return goja.PropertyDescriptor{
					Setter:       descriptor.ToObject(r.vm).Get("set"),
					Enumerable:   goja.FLAG_FALSE,
					Configurable: goja.FLAG_TRUE,
				}
			case "assign", "replace", "reload":
				return goja.PropertyDescriptor{
					Value:        object.Get(property),
					Writable:     goja.FLAG_FALSE,
					Enumerable:   goja.FLAG_FALSE,
					Configurable: goja.FLAG_TRUE,
				}
			default:
				panic(r.domError("SecurityError", "Blocked a cross-origin Location property descriptor access"))
			}
		},
		OwnKeys: func(*goja.Object) *goja.Object {
			keys := []interface{}{"href", "assign", "replace", "reload", "then"}
			symbol := r.vm.Get("Symbol").ToObject(r.vm)
			for _, name := range []string{"toStringTag", "hasInstance", "isConcatSpreadable"} {
				keys = append(keys, symbol.Get(name))
			}
			return r.vm.NewArray(keys...)
		},
		GetSym: func(_ *goja.Object, symbol *goja.Symbol, _ goja.Value) goja.Value {
			if r.isCrossOriginWindowSymbol(symbol) {
				return goja.Undefined()
			}
			panic(r.domError("SecurityError", "Blocked a cross-origin Location symbol access"))
		},
		HasSym: func(_ *goja.Object, symbol *goja.Symbol) bool {
			if r.isCrossOriginWindowSymbol(symbol) {
				return true
			}
			panic(r.domError("SecurityError", "Blocked a cross-origin Location symbol check"))
		},
		GetOwnPropertyDescriptorSym: func(_ *goja.Object, symbol *goja.Symbol) goja.PropertyDescriptor {
			if r.isCrossOriginWindowSymbol(symbol) {
				return crossOriginWindowSymbolDescriptor()
			}
			panic(r.domError("SecurityError", "Blocked a cross-origin Location symbol descriptor access"))
		},
		DeletePropertySym: func(_ *goja.Object, _ *goja.Symbol) bool {
			panic(r.domError("SecurityError", "Blocked a cross-origin Location symbol deletion"))
		},
		DefinePropertySym: func(_ *goja.Object, _ *goja.Symbol, _ goja.PropertyDescriptor) bool {
			panic(r.domError("SecurityError", "Blocked a cross-origin Location symbol definition"))
		},
		DeleteProperty: func(_ *goja.Object, property string) bool {
			panic(r.domError("SecurityError", "Blocked a cross-origin Location property deletion"))
		},
		DefineProperty: func(_ *goja.Object, property string, _ goja.PropertyDescriptor) bool {
			panic(r.domError("SecurityError", "Blocked a cross-origin Location property definition"))
		},
		GetPrototypeOf:    func(*goja.Object) *goja.Object { return nil },
		SetPrototypeOf:    func(_ *goja.Object, prototype *goja.Object) bool { return prototype == nil },
		IsExtensible:      func(*goja.Object) bool { return true },
		PreventExtensions: func(*goja.Object) bool { return false },
	})).ToObject(r.vm)
	r.iframeCrossOriginLocations[frame] = location
	return location
}

func (r *Runtime) crossOriginWindowValue(frame *dom.Node, proxy, target *goja.Object, property string) (goja.Value, bool) {
	if index, ok := canonicalWindowIndex(property); ok {
		child := r.iframeChildRuntimes[frame]
		if child == nil {
			return nil, false
		}
		children := child.windowFrameNodes()
		if index < 0 || index >= len(children) {
			return nil, false
		}
		return r.importChildValue(child, child.iframeWindow(children[index]), make(map[*goja.Object]*goja.Object), 0), true
	}
	switch property {
	case "window", "self", "frames":
		return proxy, true
	case "location":
		return r.iframeCrossOriginLocation(frame), true
	case "length":
		if child := r.iframeChildRuntimes[frame]; child != nil {
			return r.vm.ToValue(len(child.windowFrameNodes())), true
		}
		return r.vm.ToValue(0), true
	case "close", "closed", "focus", "blur", "top", "opener", "parent", "postMessage":
		return target.Get(property), true
	case "then":
		return goja.Undefined(), true
	default:
		return nil, false
	}
}

func canonicalWindowIndex(property string) (int, bool) {
	index, err := strconv.Atoi(property)
	if err != nil || index < 0 || strconv.Itoa(index) != property {
		return 0, false
	}
	return index, true
}

func (r *Runtime) isCrossOriginWindowSymbol(symbol *goja.Symbol) bool {
	if symbol == nil {
		return false
	}
	constructor := r.vm.Get("Symbol").ToObject(r.vm)
	for _, name := range []string{"toStringTag", "hasInstance", "isConcatSpreadable"} {
		if symbol.StrictEquals(constructor.Get(name)) {
			return true
		}
	}
	return false
}

func crossOriginWindowSymbolDescriptor() goja.PropertyDescriptor {
	return goja.PropertyDescriptor{
		Value:        goja.Undefined(),
		Writable:     goja.FLAG_FALSE,
		Enumerable:   goja.FLAG_FALSE,
		Configurable: goja.FLAG_TRUE,
	}
}

func (r *Runtime) crossOriginWindowKeys(frame *dom.Node, target *goja.Object) []interface{} {
	keys := make([]interface{}, 0, 18)
	if child := r.iframeChildRuntimes[frame]; child != nil {
		for i := range child.windowFrameNodes() {
			keys = append(keys, r.vm.ToValue(strconv.Itoa(i)))
		}
	}
	for _, property := range []string{"window", "self", "location", "close", "closed", "focus", "blur", "frames", "length", "top", "opener", "parent", "postMessage", "then"} {
		keys = append(keys, r.vm.ToValue(property))
	}
	symbol := r.vm.Get("Symbol").ToObject(r.vm)
	for _, name := range []string{"toStringTag", "hasInstance", "isConcatSpreadable"} {
		keys = append(keys, symbol.Get(name))
	}
	return keys
}

func (r *Runtime) crossOriginWindowDescriptor(frame *dom.Node, proxy, target *goja.Object, property string) (goja.PropertyDescriptor, bool) {
	value, ok := r.crossOriginWindowValue(frame, proxy, target, property)
	if !ok {
		return goja.PropertyDescriptor{}, false
	}
	desc := goja.PropertyDescriptor{Configurable: goja.FLAG_TRUE, Enumerable: goja.FLAG_FALSE}
	if _, indexed := canonicalWindowIndex(property); indexed {
		desc.Enumerable = goja.FLAG_TRUE
	}
	if property == "window" || property == "self" || property == "location" || property == "closed" || property == "frames" || property == "length" || property == "top" || property == "opener" || property == "parent" {
		desc.Getter = r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			current, exists := r.crossOriginWindowValue(frame, proxy, target, property)
			if !exists {
				return goja.Undefined()
			}
			return current
		})
		if property == "location" {
			desc.Setter = r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				r.navigateIFrameLocation(frame, call.Argument(0).String())
				return goja.Undefined()
			})
		}
		return desc, true
	}
	desc.Value = value
	desc.Writable = goja.FLAG_FALSE
	return desc, true
}

func (r *Runtime) ownPropertyDescriptor(target *goja.Object, property string) goja.PropertyDescriptor {
	objectConstructor := r.vm.Get("Object").ToObject(r.vm)
	getDescriptor, ok := goja.AssertFunction(objectConstructor.Get("getOwnPropertyDescriptor"))
	if !ok {
		return goja.PropertyDescriptor{}
	}
	value, err := getDescriptor(goja.Undefined(), target, r.vm.ToValue(property))
	if err != nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return goja.PropertyDescriptor{}
	}
	descriptor := value.ToObject(r.vm)
	result := goja.PropertyDescriptor{}
	if v := descriptor.Get("value"); v != nil && !goja.IsUndefined(v) {
		result.Value = v
	}
	if v := descriptor.Get("get"); v != nil && !goja.IsUndefined(v) {
		result.Getter = v
	}
	if v := descriptor.Get("set"); v != nil && !goja.IsUndefined(v) {
		result.Setter = v
	}
	if v := descriptor.Get("writable"); v != nil && !goja.IsUndefined(v) {
		result.Writable = goja.ToFlag(v.ToBoolean())
	}
	if v := descriptor.Get("enumerable"); v != nil && !goja.IsUndefined(v) {
		result.Enumerable = goja.ToFlag(v.ToBoolean())
	}
	if v := descriptor.Get("configurable"); v != nil && !goja.IsUndefined(v) {
		result.Configurable = goja.ToFlag(v.ToBoolean())
	}
	return result
}

func (r *Runtime) ownSymbolPropertyDescriptor(target *goja.Object, symbol *goja.Symbol) goja.PropertyDescriptor {
	objectConstructor := r.vm.Get("Object").ToObject(r.vm)
	getDescriptor, ok := goja.AssertFunction(objectConstructor.Get("getOwnPropertyDescriptor"))
	if !ok {
		return goja.PropertyDescriptor{}
	}
	value, err := getDescriptor(goja.Undefined(), target, symbol)
	if err != nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return goja.PropertyDescriptor{}
	}
	descriptor := value.ToObject(r.vm)
	result := goja.PropertyDescriptor{}
	if v := descriptor.Get("value"); v != nil && !goja.IsUndefined(v) {
		result.Value = v
	}
	if v := descriptor.Get("get"); v != nil && !goja.IsUndefined(v) {
		result.Getter = v
	}
	if v := descriptor.Get("set"); v != nil && !goja.IsUndefined(v) {
		result.Setter = v
	}
	if v := descriptor.Get("writable"); v != nil && !goja.IsUndefined(v) {
		result.Writable = goja.ToFlag(v.ToBoolean())
	}
	if v := descriptor.Get("enumerable"); v != nil && !goja.IsUndefined(v) {
		result.Enumerable = goja.ToFlag(v.ToBoolean())
	}
	if v := descriptor.Get("configurable"); v != nil && !goja.IsUndefined(v) {
		result.Configurable = goja.ToFlag(v.ToBoolean())
	}
	return result
}

func (r *Runtime) defineOwnProperty(target *goja.Object, property string, descriptor goja.PropertyDescriptor) bool {
	objectConstructor := r.vm.Get("Object").ToObject(r.vm)
	define, ok := goja.AssertFunction(objectConstructor.Get("defineProperty"))
	if !ok {
		return false
	}
	desc := r.vm.NewObject()
	if descriptor.Value != nil {
		_ = desc.Set("value", descriptor.Value)
	}
	if descriptor.Getter != nil {
		_ = desc.Set("get", descriptor.Getter)
	}
	if descriptor.Setter != nil {
		_ = desc.Set("set", descriptor.Setter)
	}
	if descriptor.Writable != goja.FLAG_NOT_SET {
		_ = desc.Set("writable", descriptor.Writable.Bool())
	}
	if descriptor.Enumerable != goja.FLAG_NOT_SET {
		_ = desc.Set("enumerable", descriptor.Enumerable.Bool())
	}
	if descriptor.Configurable != goja.FLAG_NOT_SET {
		_ = desc.Set("configurable", descriptor.Configurable.Bool())
	}
	if _, err := define(goja.Undefined(), target, r.vm.ToValue(property), desc); err != nil {
		return false
	}
	return true
}

func (r *Runtime) defineOwnSymbolProperty(target *goja.Object, symbol *goja.Symbol, descriptor goja.PropertyDescriptor) bool {
	objectConstructor := r.vm.Get("Object").ToObject(r.vm)
	define, ok := goja.AssertFunction(objectConstructor.Get("defineProperty"))
	if !ok {
		return false
	}
	desc := r.vm.NewObject()
	if descriptor.Value != nil {
		_ = desc.Set("value", descriptor.Value)
	}
	if descriptor.Getter != nil {
		_ = desc.Set("get", descriptor.Getter)
	}
	if descriptor.Setter != nil {
		_ = desc.Set("set", descriptor.Setter)
	}
	if descriptor.Writable != goja.FLAG_NOT_SET {
		_ = desc.Set("writable", descriptor.Writable.Bool())
	}
	if descriptor.Enumerable != goja.FLAG_NOT_SET {
		_ = desc.Set("enumerable", descriptor.Enumerable.Bool())
	}
	if descriptor.Configurable != goja.FLAG_NOT_SET {
		_ = desc.Set("configurable", descriptor.Configurable.Bool())
	}
	if _, err := define(goja.Undefined(), target, symbol, desc); err != nil {
		return false
	}
	return true
}

func (r *Runtime) copyOwnDescriptorsSameRealm(source, target *goja.Object) {
	if source == nil || target == nil {
		return
	}
	objectConstructor := r.vm.Get("Object").ToObject(r.vm)
	getDescriptor, ok := goja.AssertFunction(objectConstructor.Get("getOwnPropertyDescriptor"))
	if !ok {
		return
	}
	defineDescriptor, ok := goja.AssertFunction(objectConstructor.Get("defineProperty"))
	if !ok {
		return
	}
	copyWithKey := func(key goja.Value) {
		descriptorValue, err := getDescriptor(goja.Undefined(), source, key)
		if err != nil || descriptorValue == nil || goja.IsUndefined(descriptorValue) || goja.IsNull(descriptorValue) {
			return
		}
		sourceDescriptor := descriptorValue.ToObject(r.vm)
		descriptor := r.vm.NewObject()
		hasGet := false
		hasSet := false
		if value := sourceDescriptor.Get("get"); value != nil && !goja.IsUndefined(value) {
			hasGet = true
			_ = descriptor.Set("get", value)
		}
		if value := sourceDescriptor.Get("set"); value != nil && !goja.IsUndefined(value) {
			hasSet = true
			_ = descriptor.Set("set", value)
		}
		if !hasGet && !hasSet {
			value := sourceDescriptor.Get("value")
			if value == nil {
				value = goja.Undefined()
			}
			_ = descriptor.Set("value", value)
			if writable := sourceDescriptor.Get("writable"); writable != nil && !goja.IsUndefined(writable) {
				_ = descriptor.Set("writable", writable.ToBoolean())
			}
		}
		if enumerable := sourceDescriptor.Get("enumerable"); enumerable != nil && !goja.IsUndefined(enumerable) {
			_ = descriptor.Set("enumerable", enumerable.ToBoolean())
		}
		if configurable := sourceDescriptor.Get("configurable"); configurable != nil && !goja.IsUndefined(configurable) {
			_ = descriptor.Set("configurable", configurable.ToBoolean())
		}
		_, _ = defineDescriptor(goja.Undefined(), target, key, descriptor)
	}
	for _, key := range source.GetOwnPropertyNames() {
		copyWithKey(r.vm.ToValue(key))
	}
	for _, symbol := range source.Symbols() {
		copyWithKey(r.vm.ToValue(symbol))
	}
}
