// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package value exposes the safe ECMAScript value, object, descriptor, and typed-buffer surface
// from internal/runtime/internal/heap to packages outside internal/runtime.
//
// An alias such as type X = heap.X exposes every exported method and struct field of heap.X.
// Keep heap-only fields unexported. Define heap-only operations as package functions in heap
// or as methods on types that this package does not alias.
package value

import (
	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Safe value, object, descriptor, and buffer type aliases.
type (
	ArrayBuffer       = heap.ArrayBuffer
	ArrayBuilder      = heap.ArrayBuilder
	AtomicOp          = heap.AtomicOp
	BuiltinFamily     = heap.BuiltinFamily
	CommonKey         = heap.CommonKey
	ComparisonBudget  = heap.ComparisonBudget
	DataView          = heap.DataView
	Error             = heap.Error
	FastResult        = heap.FastResult
	InterruptSignal   = heap.InterruptSignal
	Intrinsic         = heap.Intrinsic
	LegacyRegExpMatch = heap.LegacyRegExpMatch
	Native            = heap.Native
	Object            = heap.Object
	PropDesc          = heap.PropDesc
	PropKey           = heap.PropKey
	SharedDataBlock   = heap.SharedDataBlock
	TypedArray        = heap.TypedArray
	Value             = heap.Value
	WeakTable         = heap.WeakTable
	WellKnownSymbol   = heap.WellKnownSymbol
)

// Sentinel values.
var (
	Undefined = heap.Undefined
	Null      = heap.Null
	True      = heap.True
	False     = heap.False
	Hole      = heap.Hole
)

// IntrinsicCount is the total number of realm intrinsic slots.
const IntrinsicCount = heap.IntrinsicCount

func Number(n float64) Value { return heap.Number(n) }
func Bool(b bool) Value      { return heap.Bool(b) }
func ObjectValue(o *Object) Value {
	return heap.ObjectValue(o)
}
func ToBoolean(v Value) bool { return heap.ToBoolean(v) }

func IsStrictlyEqual(p poll.Poller, a, b Value) bool { return heap.IsStrictlyEqual(p, a, b) }
func IsStrictlyEqualUnpolled(a, b Value) bool        { return heap.IsStrictlyEqualUnpolled(a, b) }
func SameValueZero(p poll.Poller, a, b Value) bool   { return heap.SameValueZero(p, a, b) }
func SameValue(p poll.Poller, a, b Value) bool       { return heap.SameValue(p, a, b) }
func SameValueSnapshot(a, b Value) bool              { return heap.SameValueSnapshot(a, b) }
func SameBits(a, b Value) bool                       { return heap.SameBits(a, b) }

// StringWithBacking returns the text of a string and the byte length of its backing buffer.
func StringWithBacking(v Value) (wtf8.String, int) {
	return heap.ValueStringWithBacking(v)
}

func DisplayString(v Value) string  { return heap.DisplayString(v) }
func IsShortString(v Value) bool    { return heap.ValueIsShortString(v) }
func CheckStringInvariants(v Value) { heap.CheckStringInvariants(v) }
func CompareStrings(poller poll.Poller, a, b Value) int {
	return heap.CompareStrings(poller, a, b)
}

func IndexKey(i uint32) PropKey    { return heap.IndexKey(i) }
func NamedKey(key *Object) PropKey { return heap.NamedKey(key) }
func SymbolDescription(sym *Object) (wtf8.String, bool) {
	return heap.SymbolDescription(sym)
}

func Element(o *Object, i int64) (Value, bool) { return heap.Element(o, i) }
func ElementCount(v Value) int                 { return heap.ElementCount(v) }
func AppendValue(p poll.Poller, s []Value, v Value) ([]Value, bool) {
	return heap.AppendValue(p, s, v)
}
func MaxValueSliceLen() int64           { return heap.MaxValueSliceLen() }
func MaxCollectionEntries() int         { return heap.MaxCollectionEntries() }
func SetMaxValueSliceLen(n int64) int64 { return heap.SetMaxValueSliceLen(n) }
func ListLimit[T any]() int64           { return heap.ListLimit[T]() }

func ArrayBufferData(v Value) *ArrayBuffer { return heap.ArrayBufferData(v) }
func DataViewData(v Value) *DataView       { return heap.DataViewData(v) }
func TypedArrayData(v Value) *TypedArray   { return heap.TypedArrayData(v) }
func ElementBits(t element.Type, v Value) uint64 {
	return heap.ElementBits(t, v)
}
func SetValueInBuffer(b []byte, t element.Type, v Value, littleEndian bool) {
	heap.SetValueInBuffer(b, t, v, littleEndian)
}

func IsError(v Value) bool                    { return heap.IsError(v) }
func GoError(v Value) error                   { return heap.GoError(v) }
func TemporalData(v Value) any                { return heap.TemporalData(v) }
func IntlData(v Value) any                    { return heap.IntlData(v) }
func ThisTimeValue(v Value) (float64, bool)   { return heap.ThisTimeValue(v) }
func SetDateValue(v Value, tv float64)        { heap.SetDateValue(v, tv) }
func IteratorState(v Value) any               { return heap.IteratorState(v) }
func ThisNumberValue(v Value) (float64, bool) { return heap.ThisNumberValue(v) }
func ThisBooleanValue(v Value) (bool, bool)   { return heap.ThisBooleanValue(v) }
func ThisStringValue(v Value) (Value, bool)   { return heap.ThisStringValue(v) }
func ThisBigIntValue(v Value) (Value, bool)   { return heap.ThisBigIntValue(v) }
func ThisSymbolValue(v Value) (*Object, bool) { return heap.ThisSymbolValue(v) }
func DisposableStackState(v Value, async bool) any {
	return heap.DisposableStackState(v, async)
}
func NewDeferredNativeAccessor(name wtf8.String, getter, setter Native, state any) Value {
	return heap.NewDeferredNativeAccessor(name, getter, setter, state)
}
