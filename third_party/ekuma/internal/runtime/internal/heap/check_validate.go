// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build ekumavalidate

package heap

import (
	"math"

	"github.com/hajimehoshi/ekuma/internal/limits"
)

// ValidateExec enables the interpreter's frame and bytecode checks. The registers must belong
// to the running frame. Each instruction must write only the registers in [bytecode.Opcode.Operands]
// and continue where [bytecode.Opcode.Flow] or a jump target allows. A cache that answers for a
// property lookup must answer as the lookup does (see cachecheck_validate.go). Every request for room
// on the stack moves the stack, so that registers that are not reloaded after one are stale.
const ValidateExec = true

// StalePoison fills the stack storage that the interpreter has moved away from. It has no shape,
// so that most uses as an object fail at once.
var StalePoison = Value{
	n: math.Inf(-1),
	o: &Object{
		kind:       KindObject,
		objectTail: &zeroTail,
	},
}

// UninitPoison fills frame registers that entry setup leaves uncleared so reading one before an
// instruction writes it fails under ekumavalidate.
var UninitPoison = Value{
	n: math.Inf(-1),
	o: &Object{
		kind:       KindObject,
		objectTail: &zeroTail,
	},
}

// IsStale reports whether v was read from storage that the stack has moved away from.
func IsStale(v Value) bool {
	return v.o == StalePoison.o
}

// IsUninit reports whether v was read from an uninitialized frame register.
func IsUninit(v Value) bool {
	return v.o == UninitPoison.o
}

// CheckValue checks that v was not read from stale or uninitialized registers.
func CheckValue(v Value) {
	if IsStale(v) {
		panic("storage: a value was read from stale registers")
	}
	if IsUninit(v) {
		panic("storage: a value was read from an uninitialized register")
	}
}

// checkArrayProtoPlain checks that the prototypes of plain arrays have no index property and run no
// code.
func (r *RealmPart) checkArrayProtoPlain() {
	a := RealmIntrinsic(r, IntrinsicArrayPrototype)
	o := RealmIntrinsic(r, IntrinsicObjectPrototype)
	if a.kind != KindArray || (a.flags&objExotic != 0 && !ObjectIsLazyPrototype(a)) || a.flags&objSparse != 0 || ObjectElemCount(a) != 0 ||
		a.shape.proto != o || o.shape.proto != nil || !ObjectInheritsNoIndex(a) {
		panic("storage: the prototypes of plain arrays are not plain")
	}
}

// CheckStringInvariants panics if v violates internal string storage invariants.
func CheckStringInvariants(v Value) {
	if !v.IsString() || ValueIsShortString(v) {
		return
	}
	if v.o.flags&objOwnedText != 0 && v.o.backingLen() >= limits.MinDetachBackingBytes {
		panic("storage: string has objOwnedText set with backingLen >= MinDetachBackingBytes")
	}
}

// ObjectCheckArrayInvariants panics if o violates internal array storage invariants.
func ObjectCheckArrayInvariants(o *Object) {
	if o == nil || o.kind != KindArray {
		return
	}
	if o.pinned&packedMask == packedMask {
		panic("storage: array has both packedInts and packedNums set")
	}
	if int64(ObjectElemCount(o)) > int64(o.length) {
		panic("storage: array ElemCount exceeds length")
	}
	if o.isPackedInts() {
		if o.pinned&sharedElems != 0 {
			panic("storage: packedInts array has sharedElems set")
		}
	} else if !o.isPacked() {
		elems := o.valueElems()
		full := elems[:cap(elems)]
		for i := len(elems); i < len(full); i++ {
			// Numbers and holes point to static singletons that keep nothing alive; any other
			// non-nil pointer in spare capacity [len:cap] retains a dead heap object.
			if full[i].o != nil && full[i].o != numberObject && !full[i].IsHole() {
				panic("storage: boxed array has uncleared object pointer in spare capacity [len:cap]")
			}
		}
		if o.pinned&sharedElems != 0 {
			for _, v := range elems {
				if v.IsHole() {
					panic("storage: sharedElems array contains a hole")
				}
			}
		}
	}
	for _, k := range o.shape.Keys() {
		if k.kind != KindString {
			continue
		}
		if idx, ok := ObjectArrayIndex(k); ok {
			if o.flags&objSparse == 0 {
				panic("storage: array has index property in shape without objSparse flag")
			}
			if uint64(idx) < uint64(ObjectElemCount(o)) {
				if o.isPacked() || !o.valueElems()[idx].IsHole() {
					panic("storage: array index property exists in both dense elements and shape")
				}
			}
		}
	}
}
