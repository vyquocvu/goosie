package goja

import (
	"encoding/json"
	"math"
	"reflect"
	"time"

	"github.com/hajimehoshi/ekuma"
)

// Object represents a JavaScript Object or Function backed by an ekuma.Value.
type Object struct {
	runtime *Runtime
	ev      ekuma.Value
	goVal   any     // optional Go-side value for Export() (e.g., Go structs, ArrayBuffer, Proxy)
	origin  *Object // non-nil if this Object is a cross-VM bridge proxy for origin
}

func (o *Object) ToInteger() int64 {
	if o == nil || o.runtime == nil {
		return 0
	}
	return o.runtime.ekumaToInteger(o.ev)
}

func (o *Object) ToFloat() float64 {
	if o == nil || o.runtime == nil {
		return 0
	}
	return o.runtime.ekumaToFloat(o.ev)
}

func (o *Object) ToNumber() Value {
	return valueFloat(o.ToFloat())
}

func (o *Object) ToString() Value {
	return valueString(o.String())
}

func (o *Object) String() string {
	if o == nil || o.runtime == nil {
		return ""
	}
	return o.runtime.ekumaToString(o.ev)
}

func (o *Object) ToBoolean() bool {
	if o == nil {
		return false
	}
	return true
}

func (o *Object) ToObject(*Runtime) *Object {
	return o
}

func (o *Object) SameAs(other Value) bool {
	oo, ok := other.(*Object)
	if !ok || o == nil || oo == nil {
		return false
	}
	if o == oo {
		return true
	}
	if o.runtime == oo.runtime {
		return o.ev.Equal(oo.ev)
	}
	return false
}

func (o *Object) Equals(other Value) bool {
	if o == nil {
		return IsNull(other) || IsUndefined(other)
	}
	if o.SameAs(other) {
		return true
	}
	if o.runtime == nil {
		return false
	}
	return o.runtime.ekumaEquals(o.ev, o.runtime.toEkuma(other))
}

func (o *Object) StrictEquals(other Value) bool {
	return o.SameAs(other)
}

func (o *Object) Export() interface{} {
	return o.exportVisited(make(map[*Object]interface{}))
}

func (o *Object) exportVisited(seen map[*Object]interface{}) interface{} {
	if o == nil {
		return nil
	}
	if o.goVal != nil {
		return o.goVal
	}
	if o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	if prev, ok := seen[o]; ok {
		return prev
	}
	// Check Date -> time.Time (matches Goja)
	if o.ClassName() == "Date" {
		if tv, err := o.ev.Call(o.runtime.activeCtx(), "getTime"); err == nil {
			ms := tv.Float()
			if !math.IsNaN(ms) && !math.IsInf(ms, 0) {
				return time.UnixMilli(int64(ms)).UTC()
			}
		}
	}
	// Check ArrayBuffer / SharedArrayBuffer
	if ab, ok := o.runtime.asArrayBuffer(o); ok {
		return ab
	}
	// Check Array -> []interface{}
	if o.runtime.isArray(o.ev) {
		ctx := o.runtime.activeCtx()
		lv, err := o.ev.Get(ctx, "length")
		if err == nil {
			n := lv.Int()
			out := make([]interface{}, n)
			seen[o] = out
			for i := 0; i < n; i++ {
				iv, err := o.ev.Index(ctx, i)
				if err == nil {
					v := o.runtime.fromEkuma(iv)
					if child, ok := v.(*Object); ok {
						out[i] = child.exportVisited(seen)
					} else if v != nil {
						out[i] = v.Export()
					}
				}
			}
			return out
		}
	}
	// Check Function
	if o.ev.Type() == ekuma.TypeFunction {
		fn, _ := AssertFunction(o)
		return fn
	}
	// Plain object -> map[string]interface{}
	keys := o.Keys()
	m := make(map[string]interface{}, len(keys))
	seen[o] = m
	for _, k := range keys {
		v := o.Get(k)
		if child, ok := v.(*Object); ok {
			m[k] = child.exportVisited(seen)
		} else if v != nil {
			m[k] = v.Export()
		}
	}
	return m
}

func (o *Object) ExportType() reflect.Type {
	if o == nil {
		return nil
	}
	if o.goVal != nil {
		return reflect.TypeOf(o.goVal)
	}
	if o.ev.Type() == ekuma.TypeFunction {
		return reflect.TypeOf((Callable)(nil))
	}
	if o.runtime != nil && !o.runtime.isUnusable() {
		rawClass := o.runtime.className(o.ev)
		switch rawClass {
		case "Date":
			return reflect.TypeOf(time.Time{})
		case "Map":
			return reflect.TypeOf([][2]interface{}{})
		case "Set":
			return reflect.TypeOf([]interface{}{})
		case "Uint8Array", "Uint8ClampedArray":
			return reflect.TypeOf([]byte{})
		case "Int8Array":
			return reflect.TypeOf([]int8{})
		case "Int16Array":
			return reflect.TypeOf([]int16{})
		case "Uint16Array":
			return reflect.TypeOf([]uint16{})
		case "Int32Array":
			return reflect.TypeOf([]int32{})
		case "Uint32Array":
			return reflect.TypeOf([]uint32{})
		case "BigInt64Array":
			return reflect.TypeOf([]int64{})
		case "BigUint64Array":
			return reflect.TypeOf([]uint64{})
		case "Float32Array":
			return reflect.TypeOf([]float32{})
		case "Float64Array":
			return reflect.TypeOf([]float64{})
		}
		if _, ok := o.runtime.asArrayBuffer(o); ok {
			return arrayBufferType
		}
		if o.runtime.isArray(o.ev) {
			return reflect.TypeOf([]interface{}{})
		}
	}
	return reflect.TypeOf(map[string]interface{}{})
}

func (o *Object) Get(name string) Value {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	v, exists, err := o.ev.GetOrMissing(o.runtime.activeCtx(), name)
	if err != nil || !exists {
		return nil
	}
	return o.runtime.fromEkuma(v)
}

func (o *Object) GetSymbol(sym *Symbol) Value {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() || sym == nil {
		return nil
	}
	sv := o.runtime.symbolToEkuma(sym)
	v, exists, err := o.ev.GetWithValueKeyOrMissing(o.runtime.activeCtx(), sv)
	if err != nil || !exists {
		return nil
	}
	return o.runtime.fromEkuma(v)
}

func (o *Object) Set(name string, value interface{}) error {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	ctx := o.runtime.activeCtx()
	ev := o.runtime.toEkumaAny(value)
	if err := o.ev.Set(ctx, name, ev); err != nil {
		return o.runtime.convertEkumaError(err)
	}
	return nil
}

func (o *Object) SetSymbol(sym *Symbol, value interface{}) error {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() || sym == nil {
		return nil
	}
	ctx := o.runtime.activeCtx()
	sv := o.runtime.symbolToEkuma(sym)
	ev := o.runtime.toEkumaAny(value)
	if err := o.ev.SetWithValueKey(ctx, sv, ev); err != nil {
		return o.runtime.convertEkumaError(err)
	}
	return nil
}

func (o *Object) Delete(name string) error {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	ctx := o.runtime.activeCtx()
	if err := o.ev.Delete(ctx, name); err != nil {
		return o.runtime.convertEkumaError(err)
	}
	return nil
}

func (o *Object) DeleteSymbol(sym *Symbol) error {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() || sym == nil {
		return nil
	}
	ctx := o.runtime.activeCtx()
	sv := o.runtime.symbolToEkuma(sym)
	if err := o.ev.DeleteWithValueKey(ctx, sv); err != nil {
		return o.runtime.convertEkumaError(err)
	}
	return nil
}

func (o *Object) Keys() []string {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	return o.runtime.objectKeys(o.ev)
}

func (o *Object) GetOwnPropertyNames() []string {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	return o.runtime.objectOwnPropertyNames(o.ev)
}

func (o *Object) Symbols() []*Symbol {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	return o.runtime.objectOwnPropertySymbols(o.ev)
}

func (o *Object) DefineDataProperty(name string, value Value, writable, configurable, enumerable Flag) error {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	return o.runtime.defineDataProperty(o.ev, o.runtime.vm.ValueOf(name), value, writable, configurable, enumerable)
}

func (o *Object) DefineDataPropertySymbol(sym *Symbol, value Value, writable, configurable, enumerable Flag) error {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() || sym == nil {
		return nil
	}
	return o.runtime.defineDataProperty(o.ev, o.runtime.symbolToEkuma(sym), value, writable, configurable, enumerable)
}

func (o *Object) DefineAccessorProperty(name string, getter, setter Value, configurable, enumerable Flag) error {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	return o.runtime.defineAccessorProperty(o.ev, o.runtime.vm.ValueOf(name), getter, setter, configurable, enumerable)
}

func (o *Object) DefineAccessorPropertySymbol(sym *Symbol, getter, setter Value, configurable, enumerable Flag) error {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() || sym == nil {
		return nil
	}
	return o.runtime.defineAccessorProperty(o.ev, o.runtime.symbolToEkuma(sym), getter, setter, configurable, enumerable)
}

func (o *Object) Prototype() *Object {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	return o.runtime.getPrototype(o.ev)
}

func (o *Object) SetPrototype(proto *Object) error {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return nil
	}
	return o.runtime.setPrototype(o.ev, proto)
}

func (o *Object) ClassName() string {
	if o == nil || o.runtime == nil || o.runtime.isUnusable() {
		return "Object"
	}
	cn := o.runtime.className(o.ev)
	if cn == "Set" || cn == "Map" {
		return "Object"
	}
	return cn
}

func (o *Object) MarshalJSON() ([]byte, error) {
	if o == nil || o.runtime == nil {
		return []byte("null"), nil
	}
	return json.Marshal(o.Export())
}

func (o *Object) UnmarshalJSON(b []byte) error {
	return nil
}
