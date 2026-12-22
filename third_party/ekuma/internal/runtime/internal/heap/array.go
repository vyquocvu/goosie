// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// MinElems is the number of elements that the storage of an array has room for when it is
// first allocated to add an element.
const MinElems = 4

// MaxPresizedElems is the largest length for which packed arrays presize or double their
// storage upfront.
const MaxPresizedElems = 65536

// maxPresizedBoxedElems is the largest length for which ArrayCreate allocates boxed element
// storage upfront.
const maxPresizedBoxedElems = 1024

// minShrinkElems is the capacity up to which the storage of the elements of an array is kept
// however few elements remain.
const minShrinkElems = 64

// shiftCopyElems is the length below which removing the first element of an array moves
// the other elements, so that the storage keeps its room for elements added later.
const shiftCopyElems = 32

// NewArray returns a new array with the given elements, which it may keep.
func (r *RealmPart) NewArray(elems []Value) *Object {
	if len(elems) > packElemsThreshold && elems[0].o == numberObject && allNumeric(&r.Poller, elems) {
		return r.newPackedFromValues(elems)
	}
	return newArray(r.shapes.array, elems)
}

// RealmNewArrayUnpolled returns a new array with the given elements without polling for interruptions.
// It is intended for host APIs that do not take a context.Context and must remain statically
// poll-free.
func RealmNewArrayUnpolled(r *RealmPart, elems []Value) *Object {
	// Separate from NewArray so unpolled host APIs do not reach r.Poller or the packed-array scan.
	return newArray(r.shapes.array, elems)
}

func (r *RealmPart) newPackedFromValues(elems []Value) *Object {
	p := &r.Poller
	if len(elems) >= packedIntThreshold {
		ints := poll.MakeSlice[int32](p, len(elems))
		for i, v := range elems {
			if i > 0 && i&(poll.Interval-1) == 0 {
				p.Poll()
			}
			iv, ok := isInt32Val(v.n)
			if !ok {
				nums := poll.MakeSlice[float64](p, len(elems))
				widenInts(p, nums[:i], ints[:i])
				writeNums(p, nums[i:], elems[i:])
				return r.newPackedNumArray(nums)
			}
			ints[i] = iv
		}
		return r.newPackedIntArray(ints)
	}
	nums := poll.MakeSlice[float64](p, len(elems))
	writeNums(p, nums, elems)
	return r.newPackedNumArray(nums)
}

// RealmNewArrayOfLength returns a new array of the length n whose first elements are elems, which it
// may keep. n must not be less than len(elems).
func RealmNewArrayOfLength(r *RealmPart, elems []Value, n uint32) *Object {
	if int64(len(elems)) == int64(n) {
		return r.NewArray(elems)
	}
	if keptRoom(len(elems), cap(elems)) < cap(elems) {
		fitted := poll.MakeSlice[Value](&r.Poller, len(elems))
		Copy(&r.Poller, fitted, elems)
		elems = fitted
	}
	a := newArray(r.shapes.array, elems)
	a.length = n
	return a
}

// keptRoom returns how many elements a new array keeps room for when its storage for n elements
// has room for c.
func keptRoom(n, c int) int {
	if c > maxPresizedBoxedElems && n < c/4 {
		// The array would keep the storage of many elements that it does not have.
		return n
	}
	return c
}

// newArray returns a new array with the shape s and the given elements, which it keeps.
func newArray(s *Shape, elems []Value) *Object {
	a := (&PropertyObject{
		kind:   KindArray,
		class:  ClassArray,
		shape:  s,
		length: uint32(len(elems)),
	}).init()
	a.setValueElems(elems)
	return a
}

func (r *RealmPart) newPackedNumArray(nums []float64) *Object {
	a := (&PropertyObject{
		kind:   KindArray,
		class:  ClassArray,
		pinned: packedNums,
		shape:  r.shapes.array,
		length: uint32(len(nums)),
	}).init()
	a.setFloat64Elems(nums)
	return a
}

func (r *RealmPart) newPackedIntArray(ints []int32) *Object {
	a := (&PropertyObject{
		kind:   KindArray,
		class:  ClassArray,
		pinned: packedInts,
		shape:  r.shapes.array,
		length: uint32(len(ints)),
	}).init()
	a.setInt32Elems(ints)
	return a
}

// ArrayCreate implements ArrayCreate.
func (r *RealmPart) ArrayCreate(length uint32, proto *Object) *Object {
	var a *Object
	if length > 0 && length <= maxPresizedBoxedElems {
		// The array is usually filled up to its length afterwards.
		var elems []Value
		a, elems = newTailObjectWithStorage(int(length))
		a.kind = KindArray
		a.class = ClassArray
		if proto == RealmIntrinsic(r, IntrinsicArrayPrototype) {
			a.shape = r.shapes.array
		} else {
			a.shape = SpaceRootShape(r.Space, proto, r, ArrayRoot)
		}
		a.initElems(elems[:0])
	} else {
		a = r.NewArray(nil)
		if proto != RealmIntrinsic(r, IntrinsicArrayPrototype) {
			a.shape = SpaceRootShape(r.Space, proto, r, ArrayRoot)
		}
	}
	a.length = length
	return a
}

// pairArray is an array of two elements together with the storage of its elements,
// so that creating one is a single allocation.
type pairArray struct {
	PropertyObject
	pair [2]Value
}

// NewArrayPair returns a new array with the elements a and b.
func (r *RealmPart) NewArrayPair(a, b Value) *Object {
	p := &pairArray{
		kind:   KindArray,
		class:  ClassArray,
		pinned: pinnedElems,
		shape:  r.shapes.array,
		length: 2,
		pair:   [2]Value{a, b},
	}
	p.setValueElems(p.pair[:])
	return p.init()
}

// RealmNewTemplateArray returns a new frozen array with the elements vals, which still can be given
// named properties by [SpaceAdd].
func RealmNewTemplateArray(r *RealmPart, vals []Value) *Object {
	a := r.NewArray(nil)
	for i, v := range vals {
		PollerPollAtIndex(&r.Space.Poller, int64(i))
		SpaceAdd(r.Space, a, RealmIndexName(r, uint32(i)), v, FlagEnumerable)
	}
	a.length = uint32(len(vals))
	a.flags |= objSparse | objFrozenLength | objNotExtensible
	return a
}

// ObjectFreezeLength makes the length of the array o read-only, or marks the private name o as one
// for a method.
func ObjectFreezeLength(o *Object) {
	if ValidateExec && o.kind != KindArray && o.class != ClassPrivateName {
		panic("storage: FreezeLength on non-array/private-name")
	}
	o.ensureUnpacked()
	o.flags |= objFrozenLength
}

// ObjectInheritsNoIndex reports whether no prototype of o has a property with an array index, and
// looking for one runs no JavaScript. It says nothing about o itself.
func ObjectInheritsNoIndex(o *Object) bool {
	for i, h := int64(0), o.shape.proto; h != nil; i, h = i+1, h.shape.proto {
		PollerPollAtIndex(&o.shape.space.Poller, i)
		if ObjectElemCount(h) != 0 || h.flags&objSparse != 0 || (h.flags&objExotic != 0 && !ObjectIsLazyPrototype(h)) ||
			h.class != ClassObject && h.class != ClassArray && h.class != ClassFunction {
			return false
		}
	}
	return true
}

// ObjectHolesAreAbsent reports whether o is an array, and an array index that it does not store is
// absent from it and its prototypes, and finding that out runs no JavaScript. An array marked
// objSparse stores some indices in its shape.
func ObjectHolesAreAbsent(o *Object) bool {
	return o.kind == KindArray && ObjectInheritsNoIndex(o)
}

// RealmArrayProtoPlain is [ObjectInheritsNoIndex] for the objects whose prototype is %Array.prototype%,
// except that it also reports false when %Object.prototype% does not follow in the prototype chain.
func RealmArrayProtoPlain(r *RealmPart) bool {
	plain := !r.protoElemsDirty
	if !plain {
		// %Array.prototype% is an array and %Object.prototype% an ordinary object from the start;
		// neither gains indexed-property behavior of its own (a lazy prototype's objExotic flag
		// affects only named properties).
		a := RealmIntrinsic(r, IntrinsicArrayPrototype)
		o := RealmIntrinsic(r, IntrinsicObjectPrototype)
		plain = a.shape.proto == o && o.shape.proto == nil &&
			ObjectElemCount(a) == 0 && ObjectElemCount(o) == 0 && (a.flags|o.flags)&objSparse == 0
	}
	if ValidateExec && plain {
		r.checkArrayProtoPlain()
	}
	return plain
}

// RealmNewElementsPlain reports whether storing a new element in the array o defines it as an own
// data property without consulting a prototype, when o accepts it.
func RealmNewElementsPlain(r *RealmPart, o *Object) bool {
	return o.shape.proto == RealmIntrinsic(r, IntrinsicArrayPrototype) && RealmArrayProtoPlain(r)
}

// RealmNewObjectElementsPlain reports whether storing a new element in the plain ordinary object o
// defines it as an own data property without consulting a prototype.
func RealmNewObjectElementsPlain(r *RealmPart, o *Object) bool {
	proto := RealmIntrinsic(r, IntrinsicObjectPrototype)
	if o.shape.proto != proto {
		return false
	}
	if !r.protoElemsDirty {
		return true
	}
	return proto.shape.proto == nil && ObjectElemCount(proto) == 0 && proto.flags&objSparse == 0
}

// elemsComplete reports whether o is an array whose index properties are exactly those in elems
// and whose length is that of elems. There can be holes. It permits reading only.
func (o *Object) elemsComplete() bool {
	return o.kind == KindArray && int64(o.length) == int64(ObjectElemCount(o)) && o.flags&objSparse == 0
}

// elemsChangeable reports whether o is an array whose index properties are exactly those in elems
// and that accepts changes to its elements and its length, which can be greater than that of elems.
func (o *Object) elemsChangeable() bool {
	return o.kind == KindArray && o.flags&(objSparse|objNotExtensible|objFrozenLength) == 0
}

// ObjectElemsResizable is elemsComplete and elemsChangeable.
func ObjectElemsResizable(o *Object) bool {
	if o.kind != KindArray || o.flags&(objSparse|objNotExtensible|objFrozenLength) != 0 {
		return false
	}
	return int64(o.length) == int64(ObjectElemCount(o))
}

// ObjectElementsPlain reports whether o is an array with an own data property at every index below its length.
func ObjectElementsPlain(o *Object) bool {
	return o != nil && o.elemsComplete() && !o.hasHole()
}

// isDense reports whether o is an array whose elements are all present in elems
// and that accepts changes to its elements and its length.
func (o *Object) isDense() bool {
	return ObjectElemsResizable(o) && !o.hasHole()
}

// elemsMovable reports whether moving the elements of the array o by index, holes included,
// does what moving them one by one with HasProperty, Set and DeletePropertyOrThrow does, and
// whether o accepts changes to its elements and its length.
func (o *Object) elemsMovable() bool {
	return ObjectElemsResizable(o) && (o.isPacked() || ObjectInheritsNoIndex(o) || !o.hasHole())
}

// containsHole reports whether elems has a hole.
func containsHole(elems []Value) bool {
	if ValidateExec && len(elems) > poll.Interval {
		panic("storage: containsHole on oversized slice")
	}
	for i := range elems {
		if elems[i].IsHole() {
			return true
		}
	}
	return false
}

// Element returns the own property of o with the integer index i when reading it
// cannot run any JavaScript. It reports false when that is not known.
func Element(o *Object, i int64) (Value, bool) {
	if o.isPackedInts() {
		ints := o.int32Elems()
		if uint64(i) < uint64(len(ints)) {
			return Number(float64(ints[i])), true
		}
		return Value{}, false
	}
	if o.isPackedNums() {
		nums := o.float64Elems()
		if uint64(i) < uint64(len(nums)) {
			return Number(nums[i]), true
		}
		return Value{}, false
	}
	if i >= 0 && i < int64(o.elemsLen) {
		if e := o.valueElems()[i]; !e.IsHole() {
			return e, true
		}
	}
	if o.class == ClassTypedArray && i >= 0 && i <= MaxArrayIndex {
		t := ObjectExtState(o).(*TypedArray)
		if b, ok := TypedArrayElementBytes(t, uint32(i)); ok {
			return SpaceElementFromBytes(o.shape.realm.Space, t.elemType, b)
		}
	}
	return Value{}, false
}

// ObjectCanStoreElementInPlace reports whether v fits the current element representation
// without copying shared elements or converting packed storage.
func ObjectCanStoreElementInPlace(o *Object, v Value) bool {
	if ObjectSharesElements(o) {
		return false
	}
	if !o.isPacked() {
		return true
	}
	if !v.IsNumber() {
		return false
	}
	if o.isPackedInts() {
		_, ok := isInt32Val(v.Number())
		return ok
	}
	return true
}

// SetElement stores v as the own property of o with the integer index i when Element returns
// that property and o is not a typed array, and reports whether it did. It does not store into
// boxed elements that are shared (see [sharedElems]); shared packed elements are copied first. It
// does not store what [ObjectElemOverflows] reports.
func (o *Object) SetElement(i int64, v Value) bool {
	if o.isPacked() {
		if uint64(i) < uint64(o.elemsLen) && (v.o == numberObject || o.elemsFit(int64(o.elemsLen), false)) {
			o.storeElem(uint32(i), v)
			return true
		}
		return false
	}
	if i >= 0 && i < int64(o.elemsLen) && o.pinned&sharedElems == 0 {
		elems := o.valueElems()
		if !elems[i].IsHole() {
			elems[i] = v
			return true
		}
	}
	return false
}

// RealmSetDenseElements replaces all elements of the plain dense array o with vals followed by
// undefs undefined values when o is still a plain dense array whose length equals
// len(vals)+undefs. It reports false and leaves o unchanged otherwise.
func RealmSetDenseElements(r *RealmPart, o *Object, vals []Value, undefs int64) bool {
	if undefs < 0 || !o.isDense() || int64(len(vals))+undefs != int64(ObjectElemCount(o)) {
		return false
	}
	p := &r.Poller
	if undefs == 0 {
		if o.isPackedInts() && classifyItems(p, vals) == itemsInts {
			writeInts(p, o.int32Elems(), vals)
			return true
		}
		if o.isPackedNums() && allNumeric(p, vals) {
			o.ownNums()
			writeNums(p, o.float64Elems(), vals)
			return true
		}
	}
	if !o.elemsFit(int64(ObjectElemCount(o)), false) {
		return false
	}
	o.ownElems()
	elems := o.valueElems()
	Copy(p, elems, vals)
	Clear(p, elems[len(vals):])
	return true
}

// ElementCount returns how many elements the array v holds in memory, holes included, or 0
// when v is not an array.
func ElementCount(v Value) int {
	if v.o == nil || v.o.kind != KindArray {
		return 0
	}
	return ObjectElemCount(v.o)
}

// RealmAppendStringElements appends each code point of the string primitive v as a single-code-point
// string to the plain dense array o. It reports false without changing o when the elements of o
// with one more element per code unit of v need boxed storage for more values than
// [MaxValueSliceLen] allows.
func RealmAppendStringElements(r *RealmPart, o *Object, v Value) bool {
	text := v.String()
	if len(text) == 0 {
		return true
	}
	unitLen := v.StringLength()
	if !o.elemsFit(int64(o.elemsLen)+int64(unitLen), false) {
		return false
	}
	o.reserveElems(unitLen)
	if v.IsASCII() {
		for i := 0; i < len(text); i++ {
			PollerPollAtIndex(&r.Space.Poller, int64(i))
			o.pushElem(Character(text[i]))
		}
		o.length = uint32(o.elemsLen)
		return true
	}
	for pos, count := 0, int64(0); pos < len(text); count++ {
		PollerPollAtIndex(&r.Space.Poller, count)
		if b := text[pos]; b < 0x80 {
			o.pushElem(Character(b))
			pos++
			continue
		}
		_, size := wtf8.DecodeRune(text[pos:])
		o.pushElem(r.NewString(text[pos : pos+size]))
		pos += size
	}
	o.length = uint32(o.elemsLen)
	return true
}

// RealmCopyElementList copies the dense elements of o into dst when reading them cannot run any
// JavaScript. It returns the resulting slice and whether the copy succeeded.
func RealmCopyElementList(r *RealmPart, dst []Value, o *Object) ([]Value, bool) {
	if o == nil || !o.elemsComplete() {
		return nil, false
	}
	n := ObjectElemCount(o)
	if int64(n) > maxDenseValueSliceLen.Load() {
		return nil, false
	}
	if o.isPackedInts() {
		ints := o.int32Elems()
		if n > len(ints) {
			return nil, false
		}
		dst = growValues(&r.Poller, dst[:0], n)[:n]
		boxInts(&r.Poller, dst, ints[:n])
		return dst, true
	}
	if o.isPackedNums() {
		nums := o.float64Elems()
		if n > len(nums) {
			return nil, false
		}
		dst = growValues(&r.Poller, dst[:0], n)[:n]
		boxNums(&r.Poller, dst, nums[:n])
		return dst, true
	}
	elems := o.valueElems()
	if hasHole(&r.Poller, elems) {
		return nil, false
	}
	return appendSlice(&r.Poller, dst[:0], elems), true
}

// ElementList returns a copy of the elements of the array o
// when reading them cannot run any JavaScript.
func (o *Object) ElementList() ([]Value, bool) {
	if o == nil || !o.elemsComplete() {
		return nil, false
	}
	if o.isPacked() {
		return PollerCopyDenseElements(&o.shape.space.Poller, o)
	}
	elems := o.valueElems()
	if int64(len(elems)) > maxDenseValueSliceLen.Load() {
		return nil, false
	}
	p := &o.shape.space.Poller
	if hasHole(p, elems) {
		return nil, false
	}
	return appendSlice(p, nil, elems), true
}

type arrayCtorCache struct {
	protoShape  *Shape
	ctorShape   *Shape
	ctorSlot    int32
	speciesSlot int32
}

// RealmArrayCtorPlain reports whether creating the result of a method for the array o
// makes a plain array, because o has the original constructor.
func RealmArrayCtorPlain(r *RealmPart, o *Object) bool {
	if o.shape != r.shapes.array {
		return false
	}
	proto := RealmIntrinsic(r, IntrinsicArrayPrototype)
	ctor := RealmIntrinsic(r, IntrinsicArray)
	if c := &r.arrayCtor; c.protoShape == proto.shape && c.ctorShape == ctor.shape {
		// Values can change without changing either shape.
		return proto.slotAt(int(c.ctorSlot)).o == ctor &&
			ValueAccessor(*ctor.slotAt(int(c.speciesSlot))).getter == RealmIntrinsic(r, IntrinsicArraySpeciesGetter)
	}
	c := RealmLookupDataSlot(r, proto, r.Key(KeyConstructor))
	if c.holder == nil || c.Value().o != ctor {
		return false
	}
	p, found := ctor.getOwn(r.WellKnownSymbol(SymbolSpecies))
	if !found || p.flags&FlagAccessor == 0 || ValueAccessor(*ctor.slotAt(int(p.slot))).getter != RealmIntrinsic(r, IntrinsicArraySpeciesGetter) {
		return false
	}
	if c.holder == proto {
		r.arrayCtor = arrayCtorCache{
			protoShape:  proto.shape,
			ctorShape:   ctor.shape,
			ctorSlot:    c.slot,
			speciesSlot: p.slot,
		}
	}
	return true
}

// RealmAppendElement adds v at the end of the array o and returns the new length when it can do so directly.
func RealmAppendElement(r *RealmPart, o *Object, v Value) (uint32, bool) {
	if o.length == MaxArrayIndex+1 || !ObjectElemsResizable(o) || !RealmNewElementsPlain(r, o) || !ObjectAppendElem(o, v) {
		return 0, false
	}
	o.length++
	return o.length, true
}

// RealmAppendElements is quiet.Context.AppendElements.
func RealmAppendElements(r *RealmPart, o *Object, vals []Value) (uint32, bool) {
	if len(vals) == 1 {
		return RealmAppendElement(r, o, vals[0])
	}
	n := int64(o.length) + int64(len(vals))
	if n > MaxArrayIndex+1 || int64(int(n)) != n || !ObjectElemsResizable(o) || !RealmNewElementsPlain(r, o) {
		return 0, false
	}
	if len(vals) == 0 {
		return o.length, true
	}
	if n > maxDenseValueSliceLen.Load() && !o.elemsFit(n, allNumeric(&r.Poller, vals)) {
		return 0, false
	}
	o.touchProtoElems()
	if !o.appendNumericValues(&r.Poller, vals) {
		if o.isPacked() {
			var extra int
			if len(vals) <= poll.Interval {
				extra = len(vals)
			}
			o.unpackNums(extra)
		}
		if o.elemsCap == 0 && len(vals) < MinElems {
			o.reserveElems(MinElems)
		}
		old := o.valueElems()
		if len(vals) > poll.Interval {
			// A poll during the copy may leave references beyond the visible length.
			o.setElems(appendValues(&r.Poller, old[:len(old):len(old)], vals))
			o.leaveElems(old)
		} else {
			o.setElems(appendValues(&r.Poller, old, vals))
			if o.elemsCap != cap(old) {
				o.leaveElems(old)
			}
		}
	}
	o.length = uint32(n)
	return o.length, true
}

// RealmPrependElements is quiet.Context.PrependElements.
func RealmPrependElements(r *RealmPart, o *Object, vals []Value) (uint32, bool) {
	if !o.elemsMovable() || !RealmNewElementsPlain(r, o) {
		return 0, false
	}
	if _, ok := checkedArrayLength(int64(o.length), len(vals)); !ok {
		return 0, false
	}
	k := len(vals)
	if k == 0 {
		return o.length, true
	}
	if total := int64(o.length) + int64(k); total > maxDenseValueSliceLen.Load() && !o.elemsFit(total, allNumeric(&r.Poller, vals)) {
		return 0, false
	}
	o.touchProtoElems()
	if o.isPackedInts() {
		switch classifyItems(&r.Poller, vals) {
		case itemsInts:
			splicePacked(r, o, o.int32Elems(), 0, 0, vals)
			return o.length, true
		case itemsNums:
			o.widenIntsToNums()
			o.ownNums()
			splicePacked(r, o, o.float64Elems(), 0, 0, vals)
			return o.length, true
		default:
			o.unpackNums(k)
		}
	} else if o.isPackedNums() {
		if allNumeric(&r.Poller, vals) {
			o.ownNums()
			splicePacked(r, o, o.float64Elems(), 0, 0, vals)
			return o.length, true
		}
		o.unpackNums(k)
	}
	old := o.valueElems()
	n := len(old)
	if cap(old)-n >= k && o.pinned&sharedElems == 0 && n+k <= poll.Interval {
		grown := old[:n+k]
		copy(grown[k:], old[:n])
		copy(grown, vals)
		o.elemsLen = n + k
	} else {
		elems := poll.MakeSliceCap[Value](&r.Poller, n+k, valueRoom(n+k, n+k+max((n+k)/2, MinElems)))
		Copy(&r.Poller, elems[k:], old)
		Copy(&r.Poller, elems, vals)
		o.leaveElems(old)
		o.ownTail().setValueElems(elems)
	}
	o.length = uint32(o.elemsLen)
	return o.length, true
}

// RemoveLastElement removes the last element of the array o and returns it.
// It reports false and does nothing when o needs the generic algorithm.
func (o *Object) RemoveLastElement() (Value, bool) {
	return o.removeLastElement(true)
}

// ObjectRemoveLastElementInPlace is RemoveLastElement when the array can keep its storage.
func ObjectRemoveLastElementInPlace(o *Object) (Value, bool) {
	return o.removeLastElement(false)
}

func (o *Object) removeLastElement(resize bool) (Value, bool) {
	if !o.elemsChangeable() {
		return Value{}, false
	}
	if o.length == 0 {
		return Undefined, true
	}
	if o.isPackedInts() {
		ints := o.int32Elems()
		if int64(o.length) != int64(len(ints)) {
			return Value{}, false
		}
		n := len(ints) - 1
		oversized := ElemsStorageOversized(n, ObjectElemsStorage(o))
		if oversized && !resize {
			return Value{}, false
		}
		v := Number(float64(ints[n]))
		o.elemsLen = n
		o.length = uint32(n)
		if oversized {
			o.shape.space.reallocElems(o)
		}
		return v, true
	}
	if o.isPackedNums() {
		nums := o.float64Elems()
		if int64(o.length) != int64(len(nums)) {
			return Value{}, false
		}
		n := len(nums) - 1
		shared := o.pinned&sharedElems != 0
		oversized := !shared && ElemsStorageOversized(n, ObjectElemsStorage(o))
		if !resize && (shared || oversized) {
			return Value{}, false
		}
		v := Number(nums[n])
		if shared {
			o.setSharedNums(appendSlice(&o.shape.space.Poller, nil, nums[:n]))
		} else {
			o.elemsLen = n
		}
		o.length = uint32(n)
		if oversized {
			o.shape.space.reallocElems(o)
		}
		return v, true
	}
	elems := o.valueElems()
	if int64(o.length) != int64(len(elems)) {
		return Value{}, false
	}
	// Holes before the last element stay holes after it is removed.
	n := len(elems) - 1
	v := elems[n]
	if v.IsHole() {
		return Value{}, false
	}
	shared := o.pinned&sharedElems != 0
	oversized := !shared && ElemsStorageOversized(n, ObjectElemsStorage(o))
	if !resize && (shared || oversized) {
		return Value{}, false
	}
	if shared {
		o.replaceElems(appendSlice(&o.shape.space.Poller, nil, elems[:n]))
	} else {
		o.removeLastElem(elems)
	}
	o.length = uint32(n)
	if oversized {
		o.shape.space.reallocElems(o)
	}
	return v, true
}

// RemoveFirstElement removes the first element of the array o and returns it.
// It reports false and does nothing when o needs the generic algorithm.
func (o *Object) RemoveFirstElement() (Value, bool) {
	return o.removeFirstElement(true)
}

// ObjectRemoveFirstElementInPlace is RemoveFirstElement when the array can keep its storage and,
// if its elements are boxed, [RealmNewElementsPlain] reports true for it.
func ObjectRemoveFirstElementInPlace(o *Object) (Value, bool) {
	return o.removeFirstElement(false)
}

func (o *Object) removeFirstElement(resize bool) (Value, bool) {
	if !o.elemsChangeable() {
		return Value{}, false
	}
	if o.length == 0 {
		return Undefined, true
	}
	if int64(o.length) != int64(ObjectElemCount(o)) {
		return Value{}, false
	}
	if o.isPackedInts() {
		ints := o.int32Elems()
		n := len(ints) - 1
		oversized := ElemsStorageOversized(n, ObjectElemsStorage(o))
		if oversized && !resize {
			return Value{}, false
		}
		v := Number(float64(ints[0]))
		if n < shiftCopyElems {
			copy(ints, ints[1:])
			o.elemsLen = n
		} else {
			o.recordShift(cap(ints))
			o.setInt32Elems(ints[1:])
		}
		o.length = uint32(n)
		if oversized {
			o.shape.space.reallocElems(o)
		}
		return v, true
	}
	if o.isPackedNums() {
		nums := o.float64Elems()
		n := len(nums) - 1
		shared := o.pinned&sharedElems != 0
		oversized := !shared && ElemsStorageOversized(n, ObjectElemsStorage(o))
		if !resize && (shared || oversized) {
			return Value{}, false
		}
		if shared {
			o.ownNums()
			nums = o.float64Elems()
		}
		v := Number(nums[0])
		if n < shiftCopyElems {
			copy(nums, nums[1:])
			o.elemsLen = n
		} else {
			o.recordShift(cap(nums))
			o.setFloat64Elems(nums[1:])
		}
		o.length = uint32(n)
		if oversized {
			o.shape.space.reallocElems(o)
		}
		return v, true
	}
	elems := o.valueElems()
	v := elems[0]
	if v.IsHole() {
		return Value{}, false
	}
	shared := o.pinned&sharedElems != 0
	n := len(elems) - 1
	oversized := !shared && ElemsStorageOversized(n, ObjectElemsStorage(o))
	if !resize {
		if shared || oversized {
			return Value{}, false
		}
		// Avoid walking arbitrary prototype chains or scanning elements for holes in a short kernel.
		if r := o.shape.realm; r == nil || !RealmNewElementsPlain(r, o) {
			return Value{}, false
		}
	} else if !ObjectHolesAreAbsent(o) && o.hasHole() {
		// A hole after the first element moves with the elements when no prototype can have
		// an element.
		return Value{}, false
	}
	if shared {
		o.ownElems()
		elems = o.valueElems()
	}
	if n < shiftCopyElems {
		copy(elems, elems[1:])
		elems[n] = Value{}
		o.elemsLen = n
	} else {
		o.shiftElem()
	}
	o.length = uint32(n)
	if oversized {
		o.shape.space.reallocElems(o)
	}
	return v, true
}

// ObjectElemCount returns how many elements o holds in memory, holes included.
func ObjectElemCount(o *Object) int {
	return o.elemsLen
}

// ObjectElemRoom returns how many elements the storage of the elements of o has room for.
func ObjectElemRoom(o *Object) int {
	return o.elemsCap
}

// ObjectElementAt returns the element i of o, and reports whether o holds it.
func ObjectElementAt(o *Object, i uint32) (Value, bool) {
	if o.isPackedInts() {
		ints := o.int32Elems()
		if uint(i) < uint(len(ints)) {
			return Number(float64(ints[i])), true
		}
		return Value{}, false
	}
	if o.isPackedNums() {
		nums := o.float64Elems()
		if uint(i) < uint(len(nums)) {
			return Number(nums[i]), true
		}
		return Value{}, false
	}
	if int64(i) < int64(o.elemsLen) {
		if e := o.valueElems()[i]; !e.IsHole() {
			return e, true
		}
	}
	return Value{}, false
}

// ObjectHasElementAt reports whether o, which must have property storage, holds the element i.
func ObjectHasElementAt(o *Object, i uint32) bool {
	if o.isPacked() {
		return uint(i) < uint(o.elemsLen)
	}
	return int64(i) < int64(o.elemsLen) && !o.valueElems()[i].IsHole()
}

// ObjectStoreElement stores v, which can be a hole, at index i of o.
// [ObjectHasElementAt] must report true for i.
func ObjectStoreElement(o *Object, i uint32, v Value) {
	if ValidateExec && !ObjectHasElementAt(o, i) {
		panic("storage: StoreElement of an element that does not exist")
	}
	o.storeElem(i, v)
}

func (o *Object) storeElem(i uint32, v Value) {
	if o.isPackedInts() && v.o == numberObject {
		if iv, ok := isInt32Val(v.n); ok {
			o.int32Elems()[i] = iv
			return
		}
		o.widenIntsToNums()
		o.float64Elems()[i] = v.n
		return
	}
	if o.isPackedNums() && v.o == numberObject {
		o.ownNums()
		o.float64Elems()[i] = v.n
		return
	}
	o.ownElems()
	o.valueElems()[i] = v
}

// ObjectHasElement reports whether o holds an element, checking for an interruption while it looks at
// many.
func ObjectHasElement(o *Object) bool {
	if o.isPacked() {
		return o.elemsLen != 0
	}
	for i, e := range o.valueElems() {
		if !e.IsHole() {
			return true
		}
		if i%poll.Interval == poll.Interval-1 {
			o.shape.space.Poll()
		}
	}
	return false
}

// hasHole reports whether one of the elements of o is a hole.
func (o *Object) hasHole() bool {
	if o.isPacked() {
		return false
	}
	elems := o.valueElems()
	if len(elems) <= poll.Interval {
		return containsHole(elems)
	}
	return hasHole(&o.shape.space.Poller, elems)
}

// ObjectPushElement appends v to the elements of the array o, whose length must be the number of its
// elements, and sets its length. It reports false without changing o when the length is already
// the largest array length or the elements need boxed storage for more values than
// [MaxValueSliceLen] allows.
func ObjectPushElement(o *Object, v Value) bool {
	if o.length > MaxArrayIndex || !ObjectAppendElem(o, v) {
		return false
	}
	o.length = uint32(ObjectElemCount(o))
	return true
}

// PollerCopyDenseElements returns a copy of the elements of the array o when none of them is missing.
func PollerCopyDenseElements(p *Poller, o *Object) ([]Value, bool) {
	if int64(o.length) > maxDenseValueSliceLen.Load() {
		return nil, false
	}
	if o.isPackedInts() {
		ints := o.int32Elems()
		if uint64(o.length) <= uint64(len(ints)) {
			elems := poll.MakeSlice[Value](p, o.length)
			boxInts(p, elems, ints[:o.length])
			return elems, true
		}
		return nil, false
	}
	if o.isPackedNums() {
		nums := o.float64Elems()
		if uint64(o.length) <= uint64(len(nums)) {
			elems := poll.MakeSlice[Value](p, o.length)
			boxNums(p, elems, nums[:o.length])
			return elems, true
		}
		return nil, false
	}
	elems := o.valueElems()
	if n := o.length; uint64(n) <= uint64(len(elems)) && !hasHole(p, elems[:n]) {
		return appendSlice(p, nil, elems[:n]), true
	}
	return nil, false
}

// PollerCopyElementsTo copies the elements of o into dst, which must have room for all of them.
func PollerCopyElementsTo(p *Poller, dst []Value, o *Object) {
	if o.isPackedInts() {
		boxInts(p, dst, o.int32Elems())
	} else if o.isPackedNums() {
		boxNums(p, dst, o.float64Elems())
	} else {
		Copy(p, dst, o.valueElems())
	}
}

// PollerTruncateElements removes the elements of the array o from n on and sets its length to n.
func PollerTruncateElements(p *Poller, o *Object, n uint32) {
	if o.isPackedInts() {
		ints := o.int32Elems()
		if uint64(n) < uint64(len(ints)) {
			removed := len(ints) - int(n)
			if removed >= poll.Interval {
				p.Poll()
			}
			o.elemsLen = int(n)
			o.length = n
			if o.elemsOversized() {
				p.reallocElems(o)
			}
		}
		o.length = n
		return
	}
	if o.isPackedNums() {
		nums := o.float64Elems()
		if uint64(n) < uint64(len(nums)) {
			removed := len(nums) - int(n)
			if removed >= poll.Interval {
				p.Poll()
			}
			if o.pinned&sharedElems != 0 {
				o.setSharedNums(appendSlice(p, nil, nums[:n]))
				o.length = n
				return
			}
			o.elemsLen = int(n)
			o.length = n
			if o.elemsOversized() {
				p.reallocElems(o)
			}
		}
		o.length = n
		return
	}
	if int64(n) < int64(o.elemsLen) {
		o.ownElems()
		elems := o.valueElems()
		tail := elems[n:]
		o.elemsLen = int(n)
		oversized := o.elemsOversized()
		o.length = n
		if oversized {
			// The tail goes away with the storage.
			p.reallocElems(o)
		} else if len(tail) == 1 {
			clearLeft(&tail[0])
		} else {
			Clear(p, tail)
		}
	}
	o.length = n
}

// RealmAddMappedElement adds the element i of the arguments object o, which it holds, as an index
// property that maps to a parameter.
func RealmAddMappedElement(r *RealmPart, o *Object, i uint32) {
	// A mapped property stays out of elems, so that every access to it takes a path that consults the map.
	SpaceAdd(r.Space, o, RealmIndexName(r, i), Undefined, FlagsData)
	o.valueElems()[i] = Hole
	o.flags |= objSparse
}

// NewArrayCopy returns a new array with a copy of elems as its elements.
func (r *RealmPart) NewArrayCopy(elems []Value) *Object {
	if len(elems) <= MaxInlineObjectValues {
		return RealmNewArrayCopyOfLength(r, elems, uint32(len(elems)))
	}
	if len(elems) > packElemsThreshold && elems[0].o == numberObject && allNumeric(&r.Poller, elems) {
		return r.newPackedFromValues(elems)
	}
	return newArray(r.shapes.array, appendSlice(&r.Poller, nil, elems))
}

// RealmNewArrayCopyOfLength returns a new array of the length n whose first elements are a copy of elems.
// n must not be less than len(elems).
func RealmNewArrayCopyOfLength(r *RealmPart, elems []Value, n uint32) *Object {
	a, values := newTailObjectWithStorage(int(n))
	a.kind = KindArray
	a.class = ClassArray
	a.shape = r.shapes.array
	a.setValueElems(values[:copy(values, elems)])
	a.length = n
	return a
}

// RealmNewArraySlice returns a new array with a copy of the dense suffix of a plain array.
func RealmNewArraySlice(r *RealmPart, o *Object, from uint32) (*Object, bool) {
	end := o.length
	if from >= end {
		return r.NewArray(nil), true
	}
	if o.kind != KindArray || o.shape != r.shapes.array || o.flags != 0 || !RealmArrayProtoPlain(r) {
		return nil, false
	}
	if o.isPackedInts() {
		ints := o.int32Elems()
		if uint64(end) > uint64(len(ints)) {
			return nil, false
		}
		suffix := ints[from:end]
		if len(suffix) <= MaxInlineObjectValues && int64(len(suffix)) <= maxDenseValueSliceLen.Load() {
			a := r.NewArrayWithRoom(len(suffix), 0)
			boxInts(&r.Poller, a.valueElems(), suffix)
			return a, true
		}
		return r.newPackedIntArray(appendSlice(&r.Poller, nil, suffix)), true
	}
	if o.isPackedNums() {
		nums := o.float64Elems()
		if uint64(end) > uint64(len(nums)) {
			return nil, false
		}
		suffix := nums[from:end]
		if len(suffix) <= MaxInlineObjectValues && int64(len(suffix)) <= maxDenseValueSliceLen.Load() {
			a := r.NewArrayWithRoom(len(suffix), 0)
			boxNums(&r.Poller, a.valueElems(), suffix)
			return a, true
		}
		return r.newPackedNumArray(appendSlice(&r.Poller, nil, suffix)), true
	}
	elems := o.valueElems()
	if uint64(end) > uint64(len(elems)) {
		return nil, false
	}
	suffix := elems[from:end]
	for base := 0; base < len(suffix); {
		if base > 0 {
			r.Poll()
		}
		limit := base + min(len(suffix)-base, poll.Interval)
		if containsHole(suffix[base:limit]) {
			return nil, false
		}
		base = limit
	}
	if len(suffix) <= MaxInlineObjectValues {
		return r.NewArrayCopy(suffix), true
	}
	return r.NewArray(appendSlice(&r.Poller, nil, suffix)), true
}

// RealmNewArrayOfConstants returns a new array of the constants in run, the linked constants of an
// array literal, which no other code uses. The first call stores an array of them in run[0] and
// clears the rest of run. The returned arrays share its elements until their own change.
func RealmNewArrayOfConstants(r *RealmPart, run []Value) *Object {
	// A constant is never an array.
	t := run[0].o
	if t == nil || t.kind != KindArray {
		// The arrays keep only t and its elements reachable, not all the constants of the
		// function.
		if len(run) > 0 && allNumeric(&r.Poller, run) {
			nums := poll.MakeSlice[float64](&r.Poller, len(run))
			writeNums(&r.Poller, nums, run)
			t = r.newPackedNumArray(nums)
		} else {
			t = r.NewArrayCopy(run)
		}
		t.clipElems()
		run[0] = Value{o: t}
		Clear(&r.Poller, run[1:])
	}
	return &Object{
		kind:       KindArray,
		class:      ClassArray,
		pinned:     sharedElems | sharedTail | (t.pinned & packedNums),
		length:     t.length,
		shape:      r.shapes.array,
		objectTail: t.objectTail,
	}
}

// NewEmptyArrayWithRoom returns a new empty array with room for n elements.
func (r *RealmPart) NewEmptyArrayWithRoom(n int) *Object {
	poll.BeforeAlloc(r, n)
	a, values := newTailObjectWithStorage(n)
	a.kind = KindArray
	a.class = ClassArray
	a.shape = r.shapes.array
	a.initElems(values[:0])
	return a
}

// NewArrayWithRoom returns an array of length undefined elements with room for n named properties.
func (r *RealmPart) NewArrayWithRoom(length, n int) *Object {
	var a *Object
	var values []Value
	if length+n <= MaxInlineObjectValues {
		a, values = newTailObjectWithStorage(length + n)
		a.initElems(values[:length:length])
		values = values[length:]
	} else {
		// Keep the named properties with the object so they cannot retain the elements
		// after the array shrinks.
		poll.BeforeAlloc(r, n)
		a, values = newTailObjectWithStorage(n)
		a.initElems(poll.MakeSlice[Value](&r.Poller, length))
		a.pinned &^= pinnedElems
	}
	a.kind = KindArray
	a.class = ClassArray
	a.shape = r.shapes.array
	a.length = uint32(length)
	if n > 0 {
		a.initArraySlotRoom(values[:0:n])
	}
	return a
}
