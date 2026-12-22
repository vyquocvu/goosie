// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma

import (
	"context"
	"math"
	"math/big"
	"strconv"

	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
)

// Type is the type of a JavaScript value. Null has type [TypeNull], and
// callable objects have type [TypeFunction], including those with [[IsHTMLDDA]].
type Type int

// JavaScript value types returned by [Value.Type].
const (
	TypeUndefined Type = iota
	TypeNull
	TypeBoolean
	TypeNumber
	TypeString
	TypeSymbol
	TypeBigInt
	TypeObject
	TypeFunction
)

// String returns the name of the JavaScript type.
func (t Type) String() string {
	switch t {
	case TypeUndefined:
		return "undefined"
	case TypeNull:
		return "null"
	case TypeBoolean:
		return "boolean"
	case TypeNumber:
		return "number"
	case TypeString:
		return "string"
	case TypeSymbol:
		return "symbol"
	case TypeBigInt:
		return "bigint"
	case TypeObject:
		return "object"
	case TypeFunction:
		return "function"
	}
	return "Type(" + strconv.Itoa(int(t)) + ")"
}

// Value is a JavaScript value. The zero value is undefined.
//
// Values cannot be compared with ==. Use [Value.Equal] to compare them with JavaScript
// === semantics.
//
// Strings, symbols, objects and functions belong to their creating VM and may pass between
// its realms. Passing one into another VM, including in a callback result or exception,
// panics and leaves the owning VM usable. If the panic unwinds through a host callback,
// the VM running the callback becomes unusable.
//
// Other primitives may pass between VMs. To share SharedArrayBuffer memory, pass its
// [SharedDataBlock] to [VM.ValueOf].
//
// While a Value method is running JavaScript, [VM.AwaitJobs] and [Module.Evaluate]
// return [ErrRunning]. If the VM becomes unusable, methods that take a context panic.
// Other methods remain available.
type Value struct {
	value value.Value
	realm *Realm
}

// canonicalNaN is the NaN that [Value.Float] returns.
var canonicalNaN = math.Float64frombits(0x7ff8000000000000)

// fromEngine converts a value of the engine to a [Value] belonging to vm.
func (vm *VM) fromEngine(cx *engine.ExecutionContext, v value.Value) Value {
	switch {
	case v.IsObject():
		if ocx := engine.CreationContext(v.Object()); ocx != nil {
			return Value{
				value: v,
				realm: vm.realmOf(ocx),
			}
		}
		if cx != nil {
			return Value{
				value: v,
				realm: vm.realmOf(cx),
			}
		}
		return Value{
			value: v,
			realm: vm.initialRealm,
		}
	case v.IsString(), v.IsSymbol():
		if cx != nil {
			return Value{
				value: v,
				realm: vm.realmOf(cx),
			}
		}
		return Value{
			value: v,
			realm: vm.initialRealm,
		}
	default:
		return Value{
			value: v,
		}
	}
}

// Undefined returns the JavaScript value undefined. The zero [Value] is also undefined.
func Undefined() Value {
	return Value{}
}

// Null returns the JavaScript value null.
func Null() Value {
	return Value{
		value: value.Null,
	}
}

// Type returns the type of v.
func (v Value) Type() Type {
	v.owner().checkReentry()
	return valueType(v.value)
}

func valueType(e value.Value) Type {
	switch {
	case e.IsUndefined():
		return TypeUndefined
	case e.IsNumber():
		return TypeNumber
	case e.IsNull():
		return TypeNull
	case e.IsBool():
		return TypeBoolean
	case e.IsString():
		return TypeString
	case e.IsSymbol():
		return TypeSymbol
	case e.IsCallable():
		return TypeFunction
	case e.IsObject():
		return TypeObject
	}
	return TypeBigInt
}

// IsUndefined reports whether v is undefined.
func (v Value) IsUndefined() bool {
	v.owner().checkReentry()
	return v.value.IsUndefined()
}

// IsNull reports whether v is null.
func (v Value) IsNull() bool {
	v.owner().checkReentry()
	return v.value.IsNull()
}

// IsNaN reports whether v is the number NaN.
func (v Value) IsNaN() bool {
	v.owner().checkReentry()
	return v.value.IsNumber() && math.IsNaN(v.value.Number())
}

// Truthy returns the boolean that v converts to.
func (v Value) Truthy() bool {
	v.owner().checkReentry()
	return value.ToBoolean(v.value)
}

// Bool returns the boolean v. It panics with a [*ValueError] when v is not a boolean.
func (v Value) Bool() bool {
	v.owner().checkReentry()
	e := v.value
	if !e.IsBool() {
		panic(&ValueError{
			Method: "Value.Bool",
			Type:   v.Type(),
		})
	}
	return value.ToBoolean(e)
}

// Float returns the number v. A NaN always has the bits 0x7ff8000000000000. Float panics with
// a [*ValueError] when v is not a number.
func (v Value) Float() float64 {
	v.owner().checkReentry()
	if !v.value.IsNumber() {
		panic(&ValueError{
			Method: "Value.Float",
			Type:   v.Type(),
		})
	}
	n := v.value.Number()
	if math.IsNaN(n) {
		return canonicalNaN
	}
	return n
}

// Int returns the number v truncated toward zero to an int. NaN gives 0, and a number below or
// above the range of an int gives [math.MinInt] or [math.MaxInt]. It panics with a
// [*ValueError] when v is not a number.
func (v Value) Int() int {
	v.owner().checkReentry()
	if !v.value.IsNumber() {
		panic(&ValueError{
			Method: "Value.Int",
			Type:   v.Type(),
		})
	}
	n := v.value.Number()
	switch {
	case math.IsNaN(n):
		return 0
	case n >= math.MaxInt:
		return math.MaxInt
	case n <= math.MinInt:
		return math.MinInt
	}
	return int(n)
}

// BigInt returns the BigInt v as a new [*big.Int]. It panics with a [*ValueError] when v is not
// a BigInt.
func (v Value) BigInt() *big.Int {
	v.owner().checkReentry()
	e := v.value
	if !e.IsBigInt() {
		panic(&ValueError{
			Method: "Value.BigInt",
			Type:   v.Type(),
		})
	}
	if i, ok := e.BigInt64(); ok {
		return big.NewInt(i)
	}
	return new(big.Int).Set(e.BigInt())
}

// String returns the string v as UTF-8, with lone surrogates replaced by U+FFFD.
// For a value of another type, it returns a description such as "<object>" or "<number: 42>"
// and runs no JavaScript.
func (v Value) String() string {
	switch t := v.Type(); t {
	case TypeString:
		return engine.GoString(v.value)
	case TypeBoolean:
		return "<boolean: " + strconv.FormatBool(v.Bool()) + ">"
	case TypeNumber:
		return "<number: " + strconv.FormatFloat(v.value.Number(), 'g', -1, 64) + ">"
	default:
		return "<" + t.String() + ">"
	}
}

// Equal reports whether v and w are equal according to the JavaScript === operator.
// Strings are compared by content without panicking even across different VMs.
func (v Value) Equal(w Value) bool {
	v.owner().checkReentry()
	w.owner().checkReentry()
	return value.IsStrictlyEqualUnpolled(v.value, w.value)
}

// SetHostData associates data with the object or function v, replacing any previous host data.
// The data is inaccessible from JavaScript. It runs no JavaScript and panics with a [*ValueError]
// when v is not an object or function.
func (v Value) SetHostData(data any) {
	v.owner().checkReentry()
	if !v.value.IsObject() {
		panic(&ValueError{
			Method: "Value.SetHostData",
			Type:   v.Type(),
		})
	}
	v.value.Object().SetHostData(data)
}

// HostData returns the host data associated with v, or nil when v is not an object or function or
// has none. It runs no JavaScript.
func (v Value) HostData() any {
	v.owner().checkReentry()
	if !v.value.IsObject() {
		return nil
	}
	return v.value.Object().HostData()
}

type valueReceiverKind uint8

const (
	valueReceiverProperty valueReceiverKind = iota
	valueReceiverFunction
)

// resultContext returns v's creation realm context for operations on v, or fallback when v has none.
func (v Value) resultContext(fallback *engine.ExecutionContext) *engine.ExecutionContext {
	if v.realm != nil {
		return v.realm.cx
	}
	return fallback
}

// Get returns the value of the property named name on v.
// It panics when name exceeds the maximum string length.
//
// The error is a [*ValueError] when v is not an object, a function or a string,
// and a [*ScriptError] when the operation throws a JavaScript exception.
// If ctx is already done or interrupts the operation or its jobs, the VM becomes unusable and the
// error is [context.Cause](ctx).
func (v Value) Get(ctx context.Context, name string) (Value, error) {
	return v.runOp(ctx, "Value.Get", valueReceiverProperty, Value{}, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return cx.HostGet(v.value, cx.StringFromGo(name))
	})
}

// GetWithValueKey is like [Value.Get], but key is converted to a property key the way the
// expression v[key] converts it, and a conversion that throws is a [*ScriptError]. It panics if key
// belongs to a different VM from v.
func (v Value) GetWithValueKey(ctx context.Context, key Value) (Value, error) {
	return v.runOp(ctx, "Value.GetWithValueKey", valueReceiverProperty, key, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return cx.HostGet(v.value, key.value)
	})
}

// Set sets the property named name on v to [Realm.ValueOf](x) of v's realm, as an assignment in
// strict mode does. It panics when name exceeds the maximum string length. The errors are those of
// [Value.Get].
func (v Value) Set(ctx context.Context, name string, x any) error {
	_, err := v.runOp(ctx, "Value.Set", valueReceiverProperty, Value{}, []any{x}, func(vm *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return value.Undefined, cx.HostSet(v.value, cx.StringFromGo(name), vm.valueOf(cx, x))
	})
	return err
}

// SetWithValueKey is like [Value.Set], but takes key as [Value.GetWithValueKey] does.
func (v Value) SetWithValueKey(ctx context.Context, key Value, x any) error {
	_, err := v.runOp(ctx, "Value.SetWithValueKey", valueReceiverProperty, key, []any{x}, func(vm *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return value.Undefined, cx.HostSet(v.value, key.value, vm.valueOf(cx, x))
	})
	return err
}

// Delete deletes the property named name from v, as the delete operator in strict mode does.
// It panics when name exceeds the maximum string length. The errors are those of [Value.Get].
func (v Value) Delete(ctx context.Context, name string) error {
	_, err := v.runOp(ctx, "Value.Delete", valueReceiverProperty, Value{}, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return value.Undefined, cx.HostDelete(v.value, cx.StringFromGo(name))
	})
	return err
}

// DeleteWithValueKey is like [Value.Delete], but takes key as [Value.GetWithValueKey] does.
func (v Value) DeleteWithValueKey(ctx context.Context, key Value) error {
	_, err := v.runOp(ctx, "Value.DeleteWithValueKey", valueReceiverProperty, key, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return value.Undefined, cx.HostDelete(v.value, key.value)
	})
	return err
}

func indexKey(cx *engine.ExecutionContext, i int) value.Value {
	if uint64(i) <= value.MaxArrayIndex {
		return value.Number(float64(i))
	}
	return cx.StringFromGo(strconv.Itoa(i))
}

// Index returns the property of v named by the decimal representation of i.
// The errors are those of [Value.Get].
func (v Value) Index(ctx context.Context, i int) (Value, error) {
	return v.runOp(ctx, "Value.Index", valueReceiverProperty, Value{}, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return cx.HostGet(v.value, indexKey(cx, i))
	})
}

// SetIndex sets the property of v named by the decimal representation of i to [Realm.ValueOf](x) of
// v's realm. The errors are those of [Value.Get].
func (v Value) SetIndex(ctx context.Context, i int, x any) error {
	_, err := v.runOp(ctx, "Value.SetIndex", valueReceiverProperty, Value{}, []any{x}, func(vm *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return value.Undefined, cx.HostSet(v.value, indexKey(cx, i), vm.valueOf(cx, x))
	})
	return err
}

// Call calls the method named name on v with v as this. The arguments are converted with
// [Realm.ValueOf] of v's realm. It panics when name exceeds the maximum string length.
// The errors are those of [Value.Get], and a [*ScriptError] when the method throws. When the
// property is missing or its value is not a function, the error is a [*ScriptError] holding a
// TypeError.
func (v Value) Call(ctx context.Context, name string, args ...any) (Value, error) {
	return v.runOp(ctx, "Value.Call", valueReceiverProperty, Value{}, args, func(vm *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return vm.withArgs(cx, args, func(a []value.Value) (value.Value, error) {
			return cx.HostCallMethod(v.value, cx.StringFromGo(name), a)
		})
	})
}

// CallWithValueKey is like [Value.Call], but takes key as [Value.GetWithValueKey] does.
func (v Value) CallWithValueKey(ctx context.Context, key Value, args ...any) (Value, error) {
	return v.runOp(ctx, "Value.CallWithValueKey", valueReceiverProperty, key, args, func(vm *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return vm.withArgs(cx, args, func(a []value.Value) (value.Value, error) {
			return cx.HostCallMethod(v.value, key.value, a)
		})
	})
}

// Invoke calls the function v with undefined as this. The arguments are converted with
// [Realm.ValueOf] of v's realm. The error is a [*ValueError] when v is not a function, and a
// [*ScriptError] when it throws. If ctx is already done or stops execution or its jobs, the VM
// becomes unusable and the error is [context.Cause](ctx).
func (v Value) Invoke(ctx context.Context, args ...any) (Value, error) {
	return v.invoke(ctx, "Value.Invoke", false, Value{}, args)
}

// InvokeWithThis is like [Value.Invoke], but calls v with this as the this value. It panics if
// this belongs to a different VM from v.
func (v Value) InvokeWithThis(ctx context.Context, this Value, args ...any) (Value, error) {
	return v.invoke(ctx, "Value.InvokeWithThis", false, this, args)
}

// New calls the function v as a constructor, as the new operator does. The arguments are
// converted with [Realm.ValueOf] of v's realm. The errors are those of [Value.Invoke].
func (v Value) New(ctx context.Context, args ...any) (Value, error) {
	return v.invoke(ctx, "Value.New", true, Value{}, args)
}

func (v Value) invoke(ctx context.Context, method string, construct bool, this Value, args []any) (Value, error) {
	return v.runOp(ctx, method, valueReceiverFunction, this, args, func(vm *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return vm.withArgs(cx, args, func(a []value.Value) (value.Value, error) {
			if construct {
				return cx.HostConstruct(v.value, a)
			}
			return cx.HostCall(v.value, this.value, a)
		})
	})
}

// InstanceOf reports whether v is an instance of the constructor t, as the instanceof
// operator does.
// The errors are those of [Value.Get], for t. It panics if v
// belongs to a different VM from t.
func (v Value) InstanceOf(ctx context.Context, t Value) (bool, error) {
	r, err := t.runOp(ctx, "Value.InstanceOf", valueReceiverProperty, v, nil, func(_ *VM, cx *engine.ExecutionContext) (value.Value, error) {
		return cx.HostInstanceOf(v.value, t.value)
	})
	return r.Truthy(), err
}

// PromiseState is the state of a promise.
type PromiseState int

// Promise states returned by [Value.PromiseState].
const (
	PromisePending PromiseState = iota
	PromiseFulfilled
	PromiseRejected
)

// String returns the name of the promise state.
func (s PromiseState) String() string {
	switch s {
	case PromisePending:
		return "pending"
	case PromiseFulfilled:
		return "fulfilled"
	case PromiseRejected:
		return "rejected"
	}
	return "PromiseState(" + strconv.Itoa(int(s)) + ")"
}

// IsPromise reports whether v is a Promise object. A mere thenable is not a Promise object.
func (v Value) IsPromise() bool {
	v.owner().checkReentry()
	return engine.IsPromise(v.value)
}

// PromiseState returns the state of the promise v and, unless it is pending, its result: the
// value it was fulfilled with or the reason it was rejected with. It runs no JavaScript and
// does not mark a rejected promise as handled. It panics with a [*ValueError] when v is not a
// promise.
func (v Value) PromiseState() (PromiseState, Value) {
	v.owner().checkReentry()
	e := v.value
	if !engine.IsPromise(e) {
		panic(&ValueError{
			Method: "Value.PromiseState",
			Type:   v.Type(),
		})
	}
	s, r := engine.PromiseStateOf(e)
	cx := engine.CreationContext(e.Object())
	vm := v.realm.vm
	switch s {
	case engine.PromiseFulfilled:
		return PromiseFulfilled, vm.fromEngine(cx, r)
	case engine.PromiseRejected:
		return PromiseRejected, vm.fromEngine(cx, r)
	}
	return PromisePending, Value{}
}

// SharedDataBlock is the memory of a SharedArrayBuffer, usable by any VM on any goroutine.
type SharedDataBlock struct {
	b *value.SharedDataBlock
}

// SharedDataBlock returns the data block of the SharedArrayBuffer v. It panics with
// a [*ValueError] when v is not a SharedArrayBuffer.
func (v Value) SharedDataBlock() *SharedDataBlock {
	v.owner().checkReentry()
	if b := value.ArrayBufferData(v.value); b != nil && b.IsShared() {
		return &SharedDataBlock{b: b.SharedDataBlock()}
	}
	panic(&ValueError{
		Method: "Value.SharedDataBlock",
		Type:   v.Type(),
	})
}

// uint8ArrayData returns the state of v when v is a Uint8Array or a Uint8ClampedArray,
// and panics with a [*ValueError] otherwise.
func uint8ArrayData(v Value, method string) *value.TypedArray {
	v.owner().checkReentry()
	if t := value.TypedArrayData(v.value); t != nil {
		if e := t.ElementType(); e == element.Uint8 || e == element.Uint8Clamped {
			return t
		}
	}
	panic(&ValueError{
		Method: method,
		Type:   v.Type(),
	})
}

// CopyBytesToGo copies bytes from the Uint8Array or Uint8ClampedArray src to dst
// and returns the number of bytes copied, which is the minimum of their lengths.
// A detached or out of bounds src has no bytes. It panics with a [*ValueError] when src
// is neither a Uint8Array nor a Uint8ClampedArray.
func CopyBytesToGo(dst []byte, src Value) int {
	t := uint8ArrayData(src, "CopyBytesToGo")
	b := t.Lock()
	defer t.Unlock()
	return copy(dst, b)
}

// CopyBytesToJS copies bytes from src to the Uint8Array or Uint8ClampedArray dst
// and returns the number of bytes copied, which is the minimum of their lengths.
// A detached or out of bounds dst has no bytes. It panics with a [*ValueError] when dst
// is neither a Uint8Array nor a Uint8ClampedArray, or is backed by an immutable ArrayBuffer.
func CopyBytesToJS(dst Value, src []byte) int {
	t := uint8ArrayData(dst, "CopyBytesToJS")
	if t.ArrayBuffer().IsImmutable() {
		panic(&ValueError{
			Method: "CopyBytesToJS",
			Type:   dst.Type(),
		})
	}
	b := t.Lock()
	defer t.Unlock()
	return copy(b, src)
}

// NewArrayBuffer returns an ArrayBuffer of the initial realm whose bytes are b, without copying.
// Its length is len(b) and does not change.
//
// The VM reads and writes b only during calls into this package, and never after the ArrayBuffer
// is detached with [VM.DetachArrayBuffer]. Go may read and write b whenever it may call the VM,
// including in a [Func], and either side sees the writes of the other at once.
//
// JavaScript cannot detach the ArrayBuffer: its transfer, transferToFixedLength and
// transferToImmutable methods throw a TypeError. NewArrayBuffer panics when b is longer than an
// ArrayBuffer may be.
func (vm *VM) NewArrayBuffer(b []byte) Value {
	vm.initIfNeeded()
	return vm.initialRealm.NewArrayBuffer(b)
}

// DetachArrayBuffer detaches the ArrayBuffer v, so that v and its views have no bytes.
// Detaching a detached ArrayBuffer does nothing. DetachArrayBuffer panics with a [*ValueError]
// when v is not a mutable ArrayBuffer.
func (vm *VM) DetachArrayBuffer(v Value) {
	enterSyncValue(vm, nil, false, v)
	if b := value.ArrayBufferData(v.value); b != nil && !b.IsShared() && !b.IsImmutable() {
		b.Detach()
		return
	}
	panic(&ValueError{
		Method: "VM.DetachArrayBuffer",
		Type:   v.Type(),
	})
}

// ArrayBufferViewMeta reports length-tracking and out-of-bounds state for a TypedArray or DataView.
func (v Value) ArrayBufferViewMeta() (lengthTracking, outOfBounds, ok bool) {
	return engine.ArrayBufferViewMeta(v.value)
}
