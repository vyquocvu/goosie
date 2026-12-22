// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"math"
	"math/bits"

	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// builtinGlobalSpec describes a standard global property installed lazily on a realm's global object.
type builtinGlobalSpec struct {
	name   wtf8.String
	Flags  uint8
	Family BuiltinFamily
}

const (
	builtinGlobalThis uint8 = iota
	builtinGlobalUndefined
	builtinGlobalNaN
	builtinGlobalInfinity
	builtinGlobalFirstFamily
)

// builtinGlobalSpecs lists all standard global properties in canonical creation order.
// Intl is last so it can be enabled conditionally when package intl is imported.
var builtinGlobalSpecs = [...]builtinGlobalSpec{
	builtinGlobalThis:      {name: "globalThis", Flags: FlagsHidden},
	builtinGlobalUndefined: {name: "undefined", Flags: 0},
	builtinGlobalNaN:       {name: "NaN", Flags: 0},
	builtinGlobalInfinity:  {name: "Infinity", Flags: 0},

	{name: "Object", Flags: FlagsHidden, Family: FamilyObject},
	{name: "Function", Flags: FlagsHidden, Family: FamilyFunction},
	{name: "Error", Flags: FlagsHidden, Family: FamilyError},
	{name: "TypeError", Flags: FlagsHidden, Family: FamilyError},
	{name: "RangeError", Flags: FlagsHidden, Family: FamilyError},
	{name: "ReferenceError", Flags: FlagsHidden, Family: FamilyError},
	{name: "SyntaxError", Flags: FlagsHidden, Family: FamilyError},
	{name: "EvalError", Flags: FlagsHidden, Family: FamilyError},
	{name: "URIError", Flags: FlagsHidden, Family: FamilyError},
	{name: "AggregateError", Flags: FlagsHidden, Family: FamilyError},
	{name: "SuppressedError", Flags: FlagsHidden, Family: FamilyError},
	{name: "Array", Flags: FlagsHidden, Family: FamilyArray},
	{name: "String", Flags: FlagsHidden, Family: FamilyString},
	{name: "RegExp", Flags: FlagsHidden, Family: FamilyRegExp},
	{name: "Number", Flags: FlagsHidden, Family: FamilyNumber},
	{name: "Boolean", Flags: FlagsHidden, Family: FamilyBoolean},
	{name: "Symbol", Flags: FlagsHidden, Family: FamilySymbol},
	{name: "BigInt", Flags: FlagsHidden, Family: FamilyBigInt},
	{name: "Math", Flags: FlagsHidden, Family: FamilyMath},
	{name: "Iterator", Flags: FlagsHidden, Family: FamilyIterators},
	{name: "JSON", Flags: FlagsHidden, Family: FamilyJSON},
	{name: "Reflect", Flags: FlagsHidden, Family: FamilyReflect},
	{name: "Proxy", Flags: FlagsHidden, Family: FamilyProxy},
	{name: "Map", Flags: FlagsHidden, Family: FamilyMap},
	{name: "Set", Flags: FlagsHidden, Family: FamilySet},
	{name: "WeakMap", Flags: FlagsHidden, Family: FamilyWeakMap},
	{name: "WeakSet", Flags: FlagsHidden, Family: FamilyWeakSet},
	{name: "WeakRef", Flags: FlagsHidden, Family: FamilyWeakRef},
	{name: "FinalizationRegistry", Flags: FlagsHidden, Family: FamilyFinalizationRegistry},
	{name: "Date", Flags: FlagsHidden, Family: FamilyDate},
	{name: "Temporal", Flags: FlagsHidden, Family: FamilyTemporal},
	{name: "ShadowRealm", Flags: FlagsHidden, Family: FamilyShadowRealm},
	{name: "Promise", Flags: FlagsHidden, Family: FamilyPromise},
	{name: "DisposableStack", Flags: FlagsHidden, Family: FamilyDisposableStacks},
	{name: "AsyncDisposableStack", Flags: FlagsHidden, Family: FamilyDisposableStacks},
	{name: "ArrayBuffer", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "SharedArrayBuffer", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Int8Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Uint8Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Uint8ClampedArray", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Int16Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Uint16Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Int32Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Uint32Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Float16Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Float32Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Float64Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "BigInt64Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "BigUint64Array", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "DataView", Flags: FlagsHidden, Family: FamilyBinary},
	{name: "Atomics", Flags: FlagsHidden, Family: FamilyAtomics},
	{name: "eval", Flags: FlagsHidden, Family: FamilyGlobalFunctions},
	{name: "isNaN", Flags: FlagsHidden, Family: FamilyGlobalFunctions},
	{name: "isFinite", Flags: FlagsHidden, Family: FamilyGlobalFunctions},
	{name: "parseFloat", Flags: FlagsHidden, Family: FamilyParseFunctions},
	{name: "parseInt", Flags: FlagsHidden, Family: FamilyParseFunctions},
	{name: "decodeURI", Flags: FlagsHidden, Family: FamilyGlobalFunctions},
	{name: "decodeURIComponent", Flags: FlagsHidden, Family: FamilyGlobalFunctions},
	{name: "encodeURI", Flags: FlagsHidden, Family: FamilyGlobalFunctions},
	{name: "encodeURIComponent", Flags: FlagsHidden, Family: FamilyGlobalFunctions},
	{name: "escape", Flags: FlagsHidden, Family: FamilyGlobalFunctions},
	{name: "unescape", Flags: FlagsHidden, Family: FamilyGlobalFunctions},
	{name: "Intl", Flags: FlagsHidden, Family: FamilyIntl},
}

const (
	_ = -uint(len(builtinGlobalSpecs) / 129) // must fit in [2]uint64
)

var (
	builtinGlobalByName    map[wtf8.String]uint8
	builtinGlobalsMaskBase [2]uint64
	builtinGlobalsMaskIntl [2]uint64
)

func init() {
	builtinGlobalByName = make(map[wtf8.String]uint8, len(builtinGlobalSpecs))
	for i, spec := range builtinGlobalSpecs {
		builtinGlobalByName[spec.name] = uint8(i)
		bit := uint64(1) << (uint(i) & 63)
		builtinGlobalsMaskIntl[i>>6] |= bit
		if spec.Family != FamilyIntl {
			builtinGlobalsMaskBase[i>>6] |= bit
		}
	}
}

// RealmEnableLazyGlobals marks all standard built-in globals of r as unmaterialized.
func RealmEnableLazyGlobals(r *RealmPart, includeIntl bool) {
	mask := builtinGlobalsMaskBase
	if includeIntl {
		mask = builtinGlobalsMaskIntl
	}
	r.pendingGlobals = mask
	r.canonicalGlobals = mask
}

// hasPendingGlobals reports whether r has any unmaterialized built-in global properties.
func (r *RealmPart) hasPendingGlobals() bool {
	return r.pendingGlobals[0]|r.pendingGlobals[1] != 0
}

// RealmHasCanonicalGlobals reports whether r tracks canonical built-in ordering for OwnKeys(Global).
func RealmHasCanonicalGlobals(r *RealmPart) bool {
	return r.canonicalGlobals[0]|r.canonicalGlobals[1] != 0
}

// RealmPendingBuiltinGlobal reports whether key names an unmaterialized built-in global of r.
func RealmPendingBuiltinGlobal(r *RealmPart, key *Object) (builtinGlobalSpec, uint8, bool) {
	if key == nil || key.kind != KindString {
		return builtinGlobalSpec{}, 0, false
	}
	return r.pendingBuiltinGlobalName(ObjectRawString(key))
}

func (r *RealmPart) pendingBuiltinGlobalName(name wtf8.String) (builtinGlobalSpec, uint8, bool) {
	if r.pendingGlobals[0]|r.pendingGlobals[1] == 0 {
		return builtinGlobalSpec{}, 0, false
	}
	id, ok := builtinGlobalByName[name]
	if !ok || r.pendingGlobals[id>>6]&(1<<(id&63)) == 0 {
		return builtinGlobalSpec{}, 0, false
	}
	return builtinGlobalSpecs[id], id, true
}

// RealmIsCanonicalBuiltinGlobal reports whether key currently occupies its canonical built-in position.
func RealmIsCanonicalBuiltinGlobal(r *RealmPart, key *Object) bool {
	if r.canonicalGlobals[0]|r.canonicalGlobals[1] == 0 || key == nil || key.kind != KindString {
		return false
	}
	id, ok := builtinGlobalByName[ObjectRawString(key)]
	return ok && r.canonicalGlobals[id>>6]&(1<<(id&63)) != 0
}

// RealmClearPendingGlobal marks built-in global id as no longer pending in r.
func RealmClearPendingGlobal(r *RealmPart, id uint8) {
	r.pendingGlobals[id>>6] &^= 1 << (id & 63)
}

// RealmClearCanonicalGlobalID removes id from r's pending and canonical built-in global sets.
func RealmClearCanonicalGlobalID(r *RealmPart, id uint8) {
	bit := uint64(1) << (id & 63)
	r.pendingGlobals[id>>6] &^= bit
	r.canonicalGlobals[id>>6] &^= bit
}

// RealmClearCanonicalGlobal removes key from r's canonical built-in global set if present.
func RealmClearCanonicalGlobal(r *RealmPart, key *Object) {
	if r.canonicalGlobals[0]|r.canonicalGlobals[1] == 0 || key == nil || key.kind != KindString {
		return
	}
	if id, ok := builtinGlobalByName[ObjectRawString(key)]; ok {
		r.canonicalGlobals[id>>6] &^= 1 << (id & 63)
	}
}

// RealmBuiltinGlobalInitialValue returns the initial slot value for built-in global id:
// the concrete value for globalThis/undefined/NaN/Infinity, or a pendingGlobal marker otherwise.
func RealmBuiltinGlobalInitialValue(r *RealmPart, id uint8) Value {
	switch id {
	case builtinGlobalThis:
		return ObjectValue(r.globalThis)
	case builtinGlobalUndefined:
		return Undefined
	case builtinGlobalNaN:
		return Number(math.NaN())
	case builtinGlobalInfinity:
		return Number(math.Inf(1))
	default:
		return pendingGlobal(builtinGlobalSpecs[id].Family)
	}
}

// RealmMaterializePendingGlobalSlot creates the own slot for pending built-in global id on r.global.
func RealmMaterializePendingGlobalSlot(r *RealmPart, id uint8, key *Object) (Prop, Value) {
	RealmClearPendingGlobal(r, id)
	spec := builtinGlobalSpecs[id]
	val := RealmBuiltinGlobalInitialValue(r, id)
	SpaceAdd(r.Space, r.global, key, val, spec.Flags)
	p, _ := r.global.shape.Lookup(key)
	return p, val
}

// RealmFlushPendingGlobals adds slots for all remaining unmaterialized built-in globals on r.global.
func RealmFlushPendingGlobals(r *RealmPart) {
	if !r.hasPendingGlobals() {
		return
	}
	for id, spec := range builtinGlobalSpecs {
		if r.pendingGlobals[id>>6]&(1<<(uint(id)&63)) == 0 {
			continue
		}
		RealmMaterializePendingGlobalSlot(r, uint8(id), r.InternUnpolled(spec.name))
	}
}

// RealmCanonicalGlobalKeyCount returns the number of still-present canonical built-in globals.
func RealmCanonicalGlobalKeyCount(r *RealmPart) int {
	return bits.OnesCount64(r.canonicalGlobals[0]) + bits.OnesCount64(r.canonicalGlobals[1])
}

// RealmAppendCanonicalGlobalKeys appends the interned keys of all still-present canonical built-in
// globals of r in canonical order.
func RealmAppendCanonicalGlobalKeys(r *RealmPart, keys []PropKey) []PropKey {
	for id, spec := range builtinGlobalSpecs {
		if r.canonicalGlobals[id>>6]&(1<<(uint(id)&63)) == 0 {
			continue
		}
		keys = append(keys, NamedKey(r.InternUnpolled(spec.name)))
	}
	return keys
}
