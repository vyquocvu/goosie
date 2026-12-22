// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"encoding/binary"
	"math"

	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// SetBuiltinInitializer registers the lazy initializer for built-in families of cx.
// The initializer must run without calling guest or host code.
func (cx *ExecutionContext) SetBuiltinInitializer(init func(*ExecutionContext, heap.BuiltinFamily)) {
	cx.realm.builtinInit = init
}

// SetJSONParser registers the JSON text parser used by [ExecutionContext.ParseJSONModule].
// The parser must run without calling guest or host code.
func (cx *ExecutionContext) SetJSONParser(parse func(*ExecutionContext, wtf8.String) heap.Value) {
	cx.realm.parseJSON = parse
}

// JSONParserState returns the cached JSON parser state of cx's agent, or nil.
func (cx *ExecutionContext) JSONParserState() any {
	return cx.agent.jsonParser
}

// SetJSONParserState stores the cached JSON parser state on cx's agent.
func (cx *ExecutionContext) SetJSONParserState(state any) {
	cx.agent.jsonParser = state
}

// FillBuiltinGlobal installs a built-in global value if the reserved property is still pending.
func (cx *ExecutionContext) FillBuiltinGlobal(name wtf8.String, v heap.Value) {
	heap.RealmFillPendingGlobal(cx.realmPart, cx.InternUnpolled(name), v)
}

// FillBinaryGlobal installs a binary constructor if the reserved property is still pending.
func (cx *ExecutionContext) FillBinaryGlobal(name wtf8.String, ctor *heap.Object) {
	heap.RealmFillPendingGlobal(cx.realmPart, cx.InternUnpolled(name), heap.ObjectValue(ctor))
}

// EnableLazyGlobals marks all standard built-in globals of cx's realm for on-demand creation.
func (cx *ExecutionContext) EnableLazyGlobals(includeIntl bool) {
	heap.RealmEnableLazyGlobals(cx.realmPart, includeIntl)
}

// MarkCorePrototypesLazy marks the core built-in prototypes of cx's realm as lazy so their
// own methods are populated on first property access or constructor use.
func (cx *ExecutionContext) MarkCorePrototypesLazy() {
	r := cx.realm
	heap.SpaceMarkLazyPrototype(cx.space, heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicObjectPrototype))
	heap.SpaceMarkLazyPrototype(cx.space, heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicFunctionPrototype))
	heap.SpaceMarkLazyPrototype(cx.space, heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicArrayPrototype))
	heap.SpaceMarkLazyPrototype(cx.space, heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicStringPrototype))
	if np := heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicNumberPrototype); np != nil {
		heap.SpaceMarkLazyPrototype(cx.space, np)
	}
}

func (cx *ExecutionContext) endLazyPrototypeForFamily(f heap.BuiltinFamily) {
	r := cx.realm
	switch f {
	case heap.FamilyObject:
		heap.SpaceEndLazyPrototype(cx.space, heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicObjectPrototype), heap.OrdinaryRoot)
	case heap.FamilyFunction:
		heap.SpaceEndLazyPrototype(cx.space, heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicFunctionPrototype), heap.LazyFunctionRoot)
	case heap.FamilyArray:
		heap.SpaceEndLazyPrototype(cx.space, heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicArrayPrototype), heap.ArrayRoot)
	case heap.FamilyString:
		heap.SpaceEndLazyPrototype(cx.space, heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicStringPrototype), heap.OrdinaryRoot)
	case heap.FamilyNumber:
		if np := heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicNumberPrototype); np != nil {
			heap.SpaceEndLazyPrototype(cx.space, np, heap.OrdinaryRoot)
		}
	}
}

func (cx *ExecutionContext) initLazyPrototype(o *heap.Object) {
	rcx := cx.contextOf(heap.ObjectCreationRealm(o))
	r := rcx.realm
	switch o {
	case heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicObjectPrototype):
		rcx.initBuiltinFamily(heap.FamilyObject)
	case heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicFunctionPrototype):
		rcx.initBuiltinFamily(heap.FamilyFunction)
	case heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicArrayPrototype):
		rcx.initBuiltinFamily(heap.FamilyArray)
	case heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicStringPrototype):
		rcx.initBuiltinFamily(heap.FamilyString)
	case heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicNumberPrototype):
		rcx.initBuiltinFamily(heap.FamilyNumber)
	}
}

func (cx *ExecutionContext) initBuiltinFamily(f heap.BuiltinFamily) {
	if f == heap.FamilyNone {
		return
	}
	bit := uint64(1) << f
	if cx.realm.builtinInited&bit != 0 {
		return
	}
	if f == heap.FamilyBinary && cx.realm.initBinaryBuiltins != nil {
		init := cx.realm.initBinaryBuiltins
		cx.realm.initBinaryBuiltins = nil
		cx.realm.builtinInited |= bit
		if heap.SpaceStartBuiltins(cx.space) {
			defer heap.SpaceFinishBuiltins(cx.space)
		}
		cx.Run(func() {
			init(cx)
		})
		return
	}
	init := cx.realm.builtinInit
	if init == nil {
		return
	}
	cx.realm.builtinInited |= bit
	cx.endLazyPrototypeForFamily(f)
	if heap.SpaceStartBuiltins(cx.space) {
		defer heap.SpaceFinishBuiltins(cx.space)
	}
	cx.Run(func() {
		init(cx, f)
	})
}

// Intrinsic returns the intrinsic object identified by id in cx's realm, or nil if unavailable.
func (cx *ExecutionContext) Intrinsic(id heap.Intrinsic) *heap.Object {
	if o := heap.RealmIntrinsic(cx.realmPart, id); o != nil {
		return o
	}
	return cx.initIntrinsic(id)
}

func (cx *ExecutionContext) initIntrinsic(id heap.Intrinsic) *heap.Object {
	if f := id.Family(); f != heap.FamilyNone {
		cx.initBuiltinFamily(f)
		return heap.RealmIntrinsic(cx.realmPart, id)
	}
	return nil
}

// checkBufferLength throws a RangeError when a data block of n bytes cannot be created.
func (cx *ExecutionContext) checkBufferLength(n int64) {
	if n > limits.MaxBufferLength {
		cx.ThrowRangeError("array buffer allocation failed")
	}
}

// NewArrayBufferObject implements AllocateArrayBuffer and AllocateSharedArrayBuffer:
// it returns a buffer object of byteLength zero bytes with the prototype proto.
// maxByteLength is -1 for a buffer whose length is fixed. It throws a RangeError
// when the lengths are too large.
func (cx *ExecutionContext) NewArrayBufferObject(proto *heap.Object, byteLength, maxByteLength int64, shared bool) *heap.Object {
	cx.checkBufferLength(byteLength)
	cx.checkBufferLength(maxByteLength)
	if byteLength > heap.PollChunk {
		cx.Poll()
	}
	if shared {
		return cx.NewSharedArrayBufferObject(proto, heap.NewSharedDataBlock(byteLength, maxByteLength))
	}
	return heap.RealmNewArrayBufferFromBytes(cx.realmPart, proto, make([]byte, byteLength), int(maxByteLength))
}

// NewOwnedArrayBufferObject returns a fixed-length ArrayBuffer with the prototype proto whose data
// block is data, which it keeps. The caller must not retain or modify data afterwards.
// It throws a RangeError when len(data) is too large.
func (cx *ExecutionContext) NewOwnedArrayBufferObject(proto *heap.Object, data []byte) *heap.Object {
	cx.checkBufferLength(int64(len(data)))
	if data == nil {
		data = []byte{}
	}
	return heap.RealmNewArrayBufferFromBytes(cx.realmPart, proto, data, -1)
}

// TransferArrayBuffer implements the end of ArrayBufferCopyAndDetach: it returns a new ArrayBuffer
// with the prototype proto that has the first newByteLength bytes of the buffer object o,
// zero-filled beyond its length, and detaches o. maxByteLength is -1 for a buffer whose length is fixed.
// The new buffer is immutable when immutable is set. o must be mutable and have no detach key.
// It throws a RangeError when the lengths are too large.
func (cx *ExecutionContext) TransferArrayBuffer(o *heap.Object, proto *heap.Object, newByteLength, maxByteLength int64, immutable bool) *heap.Object {
	cx.checkBufferLength(newByteLength)
	cx.checkBufferLength(maxByteLength)
	b := heap.ObjectExtState(o).(*heap.ArrayBuffer)
	n := int(newByteLength)
	var data []byte
	buf := b.Bytes()
	if old := len(buf); n <= cap(buf) && n >= cap(buf)/2 {
		// The data block moves to the new buffer.
		data = buf[:n]
		if n > old {
			for old < n {
				end := old + min(n-old, heap.PollChunk)
				clear(data[old:end])
				old = end
				if old < n {
					cx.Poll()
				}
			}
		}
	} else {
		if n > heap.PollChunk {
			cx.Poll()
		}
		data = make([]byte, n)
		Copy(cx, data, buf)
	}
	b.Detach()
	r := heap.RealmNewArrayBufferFromBytes(cx.realmPart, proto, data, int(maxByteLength))
	heap.ArrayBufferSetImmutable(heap.ObjectExtState(r).(*heap.ArrayBuffer), immutable)
	return r
}

// ToElementValue converts v as TypedArraySetElement does for an element of the type t:
// by ToBigInt for a BigInt type and by ToNumber otherwise.
func (cx *ExecutionContext) ToElementValue(t element.Type, v heap.Value) heap.Value {
	if t.IsBigInt() {
		return cx.ToBigInt(v)
	}
	if v.IsNumber() {
		return v
	}
	return heap.Number(cx.ToNumber(v))
}

// ElementValue decodes a buffer element, throwing on BigInt overflow.
func (cx *ExecutionContext) ElementValue(t element.Type, x uint64) heap.Value {
	return cx.checkElement(heap.SpaceElementFromBits(cx.space, t, x))
}

func (cx *ExecutionContext) typedArrayGet(o *heap.Object, i uint32) heap.Value {
	return cx.checkElement(heap.TypedArrayGet(o, i))
}

func (cx *ExecutionContext) checkElement(v heap.Value, ok bool) heap.Value {
	if !ok {
		cx.ThrowRangeError("maximum BigInt size exceeded")
	}
	return v
}

// typedArraySet implements [[Set]] of the typed array o for an array index and the receiver o.
// It reports false when the buffer is immutable.
func (cx *ExecutionContext) typedArraySet(o *heap.Object, i uint32, val heap.Value) bool {
	t := heap.ObjectExtState(o).(*heap.TypedArray)
	if val.IsNumber() && heap.TypedArrayIsNumberStore(t) {
		if data, f := t.ArrayBuffer().Bytes(), val.Number(); !t.IsLengthTracking() && uint(i) < uint(heap.TypedArrayFixedLength(t)) {
			switch t.ElementType() {
			case element.Int32:
				if p := t.ByteOffset() + int(i)*4; t.ByteOffset()+heap.TypedArrayFixedLength(t)*4 <= len(data) && f >= -2147483648 && f <= 2147483647 {
					binary.LittleEndian.PutUint32(data[p:], uint32(int32(f)))
					return true
				}
			case element.Float64:
				if p := t.ByteOffset() + int(i)*8; t.ByteOffset()+heap.TypedArrayFixedLength(t)*8 <= len(data) {
					binary.LittleEndian.PutUint64(data[p:], math.Float64bits(f))
					return true
				}
			case element.Uint8:
				if p := t.ByteOffset() + int(i); t.ByteOffset()+heap.TypedArrayFixedLength(t) <= len(data) && f >= -2147483648 && f <= 2147483647 {
					data[p] = byte(int32(f))
					return true
				}
			}
		}
		if b, ok := heap.TypedArrayElementBytes(t, i); ok {
			element.StoreNumber(b, t.ElementType(), val.Number())
		}
		return true
	}
	if t.ArrayBuffer().IsImmutable() {
		return false
	}
	cx.typedArraySetElement(t, i, val)
	return true
}

// typedArraySetElement implements TypedArraySetElement for the typed array t on a mutable buffer.
func (cx *ExecutionContext) typedArraySetElement(t *heap.TypedArray, i uint32, val heap.Value) {
	val = cx.ToElementValue(t.ElementType(), val)
	if t.ArrayBuffer().IsShared() {
		if uint64(i) <= math.MaxInt {
			t.StoreElement(int(i), heap.ElementBits(t.ElementType(), val))
		}
		return
	}
	// The conversion may have resized or detached the buffer.
	if b, ok := heap.TypedArrayElementBytes(t, i); ok {
		element.Store(b, t.ElementType(), heap.ElementBits(t.ElementType(), val))
	}
}

// typedArrayDefine implements [[DefineOwnProperty]] of a typed array for an array index.
func (cx *ExecutionContext) typedArrayDefine(o *heap.Object, i uint32, d heap.PropDesc) bool {
	if !heap.TypedArrayHas(o, i) {
		return false
	}
	if heap.TypedArrayImmutable(o) {
		// ValidateAndApplyPropertyDescriptor against a non-configurable, non-writable element.
		if d.Configurable() {
			return false
		}
		if d.HasEnumerable() && !d.Enumerable() {
			return false
		}
		if d.IsAccessor() {
			return false
		}
		if d.Writable() {
			return false
		}
		return !d.HasValue() || heap.SameValue(cx, d.Value(), cx.typedArrayGet(o, i))
	}
	if d.HasConfigurable() && !d.Configurable() {
		return false
	}
	if d.HasEnumerable() && !d.Enumerable() {
		return false
	}
	if d.IsAccessor() {
		return false
	}
	if d.HasWritable() && !d.Writable() {
		return false
	}
	if d.HasValue() {
		cx.typedArraySetElement(heap.ObjectExtState(o).(*heap.TypedArray), i, d.Value())
	}
	return true
}

// typedArraySetNamed implements [[Set]] of the typed array o for a canonical numeric string that is
// not an array index, which is never a valid integer index.
func (cx *ExecutionContext) typedArraySetNamed(o *heap.Object, val heap.Value, receiver heap.Value) {
	if heap.ValueRawObject(receiver) == o {
		cx.ToElementValue(heap.ObjectExtState(o).(*heap.TypedArray).ElementType(), val)
	}
}

// isNumericKey reports whether k is an array index or a canonical numeric string,
// which a typed array handles without looking at its properties.
func isNumericKey(k heap.PropKey) bool {
	return k.Key() == nil || heap.IsCanonicalNumericString(k.Key())
}
