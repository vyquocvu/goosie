package ekuma

import (
	"context"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
)

// NewObject creates a new empty plain JS object without invoking a JS helper.
func (vm *VM) NewObject() Value {
	vm.initIfNeeded()
	r := vm.initialRealm
	return Value{value: r.cx.HostNewOrdinaryObject(), realm: r}
}

// IsConstructor reports whether v is a constructible function without invoking JS.
func (v Value) IsConstructor() bool {
	if v.realm == nil {
		return false
	}
	return v.realm.cx.HostIsConstructor(v.value)
}

// GetOrMissing reads v[name] and reports whether the property exists on v or its prototype chain.
func (v Value) GetOrMissing(ctx context.Context, name string) (Value, bool, error) {
	if v.realm == nil {
		return Undefined(), false, nil
	}
	var exists bool
	res, err := v.runOp(ctx, "Value.GetOrMissing", valueReceiverProperty, Value{}, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		val, ex, err := cx.HostGetOrMissing(v.value, cx.StringFromGo(name))
		exists = ex
		return val, err
	})
	return res, exists, err
}

// GetWithValueKeyOrMissing reads v[key] and reports whether the property exists.
func (v Value) GetWithValueKeyOrMissing(ctx context.Context, key Value) (Value, bool, error) {
	if v.realm == nil {
		return Undefined(), false, nil
	}
	var exists bool
	res, err := v.runOp(ctx, "Value.GetWithValueKeyOrMissing", valueReceiverProperty, key, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		val, ex, err := cx.HostGetOrMissing(v.value, key.value)
		exists = ex
		return val, err
	})
	return res, exists, err
}

// HasProperty reports whether name exists on v or its prototype chain.
func (v Value) HasProperty(ctx context.Context, name string) (bool, error) {
	if v.realm == nil {
		return false, nil
	}
	var exists bool
	_, err := v.runOp(ctx, "Value.HasProperty", valueReceiverProperty, Value{}, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		ex, err := cx.HostHasProperty(v.value, cx.StringFromGo(name))
		exists = ex
		return value.Undefined, err
	})
	return exists, err
}

// DefineDataProperty defines a data property directly on v without allocating a JS descriptor object.
func (v Value) DefineDataProperty(ctx context.Context, key, val Value, writable, configurable, enumerable int) error {
	if v.realm == nil {
		return nil
	}
	_, err := v.runOp(ctx, "Value.DefineDataProperty", valueReceiverProperty, key, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return value.Undefined, cx.HostDefineDataProperty(v.value, key.value, val.value, writable, configurable, enumerable)
	})
	return err
}

// DefineAccessorProperty defines an accessor property directly on v without allocating a JS descriptor object.
func (v Value) DefineAccessorProperty(ctx context.Context, key, getter, setter Value, hasGet, hasSet bool, configurable, enumerable int) error {
	if v.realm == nil {
		return nil
	}
	_, err := v.runOp(ctx, "Value.DefineAccessorProperty", valueReceiverProperty, key, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return value.Undefined, cx.HostDefineAccessorProperty(v.value, key.value, getter.value, setter.value, hasGet, hasSet, configurable, enumerable)
	})
	return err
}

// GetPrototype returns [[GetPrototypeOf]] of v.
func (v Value) GetPrototype(ctx context.Context) (Value, error) {
	if v.realm == nil {
		return Null(), nil
	}
	return v.runOp(ctx, "Value.GetPrototype", valueReceiverProperty, Value{}, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return cx.HostGetPrototype(v.value)
	})
}

// SetPrototype calls [[SetPrototypeOf]] on v.
func (v Value) SetPrototype(ctx context.Context, proto Value) error {
	if v.realm == nil {
		return nil
	}
	_, err := v.runOp(ctx, "Value.SetPrototype", valueReceiverProperty, proto, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return value.Undefined, cx.HostSetPrototype(v.value, proto.value)
	})
	return err
}
