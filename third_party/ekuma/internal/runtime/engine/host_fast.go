package engine

import "github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"

// HostNewOrdinaryObject creates an empty plain JS object in cx's realm.
func (cx *ExecutionContext) HostNewOrdinaryObject() heap.Value {
	return heap.RawObjectValue(cx.NewOrdinaryObject())
}

// HostGetOrMissing reads v[key] and reports whether the property exists on v or its prototype chain.
func (cx *ExecutionContext) HostGetOrMissing(v, key heap.Value) (heap.Value, bool, error) {
	var exists bool
	res, err := cx.enter(func() heap.Value {
		if v.IsObject() {
			o := heap.ValueRawObject(v)
			k := cx.ToPropertyKey(key)
			if !cx.HasProperty(o, k) {
				return heap.Undefined
			}
			exists = true
			return cx.Get(o, k)
		}
		exists = true
		val, getter := cx.getValue(v, key)
		if getter != nil {
			return cx.Call(getter, v)
		}
		return val
	})
	return res, exists, err
}

// HostHasProperty reports whether key is in v.
func (cx *ExecutionContext) HostHasProperty(v, key heap.Value) (bool, error) {
	if !v.IsObject() {
		return false, nil
	}
	var exists bool
	_, err := cx.enter(func() heap.Value {
		o := heap.ValueRawObject(v)
		k := cx.ToPropertyKey(key)
		exists = cx.HasProperty(o, k)
		return heap.Undefined
	})
	return exists, err
}

// HostDefineDataProperty defines a data property directly without allocating a JS descriptor object.
// Flags use 0=not set, 1=false, 2=true.
func (cx *ExecutionContext) HostDefineDataProperty(v, key, val heap.Value, writable, configurable, enumerable int) error {
	_, err := cx.enter(func() heap.Value {
		if !v.IsObject() {
			cx.ThrowTypeError("Object.defineProperty called on non-object")
		}
		o := heap.ValueRawObject(v)
		k := cx.ToPropertyKey(key)
		var desc heap.PropDesc
		desc.SetValue(val)
		if writable != 0 {
			desc.SetWritable(writable == 2)
		}
		if configurable != 0 {
			desc.SetConfigurable(configurable == 2)
		}
		if enumerable != 0 {
			desc.SetEnumerable(enumerable == 2)
		}
		cx.DefinePropertyOrThrow(o, k, desc)
		return heap.Undefined
	})
	return err
}

// HostDefineAccessorProperty defines an accessor property directly without allocating a JS descriptor object.
// Flags use 0=not set, 1=false, 2=true.
func (cx *ExecutionContext) HostDefineAccessorProperty(v, key, getter, setter heap.Value, hasGet, hasSet bool, configurable, enumerable int) error {
	_, err := cx.enter(func() heap.Value {
		if !v.IsObject() {
			cx.ThrowTypeError("Object.defineProperty called on non-object")
		}
		o := heap.ValueRawObject(v)
		k := cx.ToPropertyKey(key)
		var desc heap.PropDesc
		if hasGet {
			if getter.IsCallable() {
				desc.SetGetter(heap.ValueRawObject(getter))
			} else if getter.IsUndefined() {
				desc.SetGetter(nil)
			} else {
				cx.ThrowTypeError("Getter must be a function")
			}
		}
		if hasSet {
			if setter.IsCallable() {
				desc.SetSetter(heap.ValueRawObject(setter))
			} else if setter.IsUndefined() {
				desc.SetSetter(nil)
			} else {
				cx.ThrowTypeError("Setter must be a function")
			}
		}
		if configurable != 0 {
			desc.SetConfigurable(configurable == 2)
		}
		if enumerable != 0 {
			desc.SetEnumerable(enumerable == 2)
		}
		cx.DefinePropertyOrThrow(o, k, desc)
		return heap.Undefined
	})
	return err
}

// HostGetPrototype returns [[GetPrototypeOf]] of v.
func (cx *ExecutionContext) HostGetPrototype(v heap.Value) (heap.Value, error) {
	if !v.IsObject() {
		return heap.Null, nil
	}
	return cx.enter(func() heap.Value {
		p := cx.ProtoOf(heap.ValueRawObject(v))
		if p == nil {
			return heap.Null
		}
		return heap.RawObjectValue(p)
	})
}

// HostSetPrototype calls [[SetPrototypeOf]] on v.
func (cx *ExecutionContext) HostSetPrototype(v, proto heap.Value) error {
	_, err := cx.enter(func() heap.Value {
		if !v.IsObject() {
			cx.ThrowTypeError("Object.setPrototypeOf called on non-object")
		}
		var p *heap.Object
		if proto.IsObject() {
			p = heap.ValueRawObject(proto)
		} else if !proto.IsNull() {
			cx.ThrowTypeError("Object prototype may only be an Object or null")
		}
		if !cx.SetPrototypeOf(heap.ValueRawObject(v), p) {
			cx.ThrowTypeError("could not set prototype")
		}
		return heap.Undefined
	})
	return err
}

// HostIsConstructor reports whether v is a constructible function without invoking it.
func (cx *ExecutionContext) HostIsConstructor(v heap.Value) bool {
	if !v.IsCallable() {
		return false
	}
	return cx.IsConstructor(heap.ValueRawObject(v))
}
