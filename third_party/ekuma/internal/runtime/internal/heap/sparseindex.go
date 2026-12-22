// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"math/bits"
	"slices"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// maxIdleSparseIndices is the capacity above which sparseIndexCache shrinks its indices slice
// when fewer than a quarter of its capacity is needed.
const maxIdleSparseIndices = 4096

// sparseIndexCache holds the array indices that the keys of one shape contain.
type sparseIndexCache struct {
	// shape and count identify the shape whose array index keys indices holds in ascending
	// order. A private shape only grows in place, so its count tells whether the keys changed.
	// shape is held weakly so the cache does not keep a dropped realm's shape alive.
	shape    weak.Pointer[Shape]
	count    int32
	removals int32
	indices  []uint32
}

// maybeShrink releases excess capacity from c.indices once it exceeds maxIdleSparseIndices
// and most of it is unused.
func (c *sparseIndexCache) maybeShrink(p *Poller) {
	if cap(c.indices) > maxIdleSparseIndices && cap(c.indices) > 4*len(c.indices) {
		if len(c.indices) == 0 {
			c.indices = nil
			return
		}
		dst := poll.MakeSlice[uint32](p, len(c.indices))
		Copy(p, dst, c.indices)
		c.indices = dst
	}
}

// list returns the array indices that o stores in its shape, in ascending order.
// The result must not be modified.
func (c *sparseIndexCache) list(o *Object) []uint32 {
	s := o.shape
	if c.shape.Value() == s && c.count == s.count {
		if ValidateExec {
			c.checkSparseIndices(s)
		}
		return c.indices
	}
	// addedKeys appends at most maxSparseIndexInserts keys, so buf holds them all.
	var buf [maxSparseIndexInserts]*Object
	if added, ok := c.addedKeys(s, buf[:0]); ok {
		idxs := c.indices
		for _, k := range added {
			if k.kind != KindString {
				continue
			}
			if i, ok := StringIndex(ObjectRawString(k)); ok {
				if p, found := slices.BinarySearch(idxs, i); !found {
					idxs = slices.Insert(idxs, p, i)
				}
			}
		}
		c.shape = weak.Make(s)
		c.count = s.count
		c.removals = 0
		c.indices = idxs
		return idxs
	}
	var idxs []uint32
	if cap(c.indices) <= maxIdleSparseIndices || cap(c.indices) <= 4*int(s.count) {
		idxs = c.indices[:0]
	}
	for i, k := range s.Keys() {
		PollerPollAtIndex(&s.space.Poller, int64(i))
		if k.kind != KindString {
			continue
		}
		if idx, ok := StringIndex(ObjectRawString(k)); ok {
			idxs = append(idxs, idx)
		}
	}
	SortUint32(&s.space.Poller, idxs)
	c.shape = weak.Make(s)
	c.count = s.count
	c.removals = 0
	c.indices = idxs
	c.maybeShrink(&s.space.Poller)
	return c.indices
}

// SortUint32 sorts s in ascending order, checking p for interruptions on large slices.
func SortUint32(p *Poller, s []uint32) {
	if len(s) <= poll.Interval {
		slices.Sort(s)
		return
	}
	src, dst := s, poll.MakeSlice[uint32](p, len(s))
	count := make([]int, 1<<16)
	for shift := 0; shift < 32; shift += 16 {
		clear(count)
		for i, v := range src {
			PollerPollAtIndex(p, int64(i))
			count[(v>>shift)&0xFFFF]++
		}
		sum := 0
		for d, c := range count {
			count[d] = sum
			sum += c
		}
		for i, v := range src {
			PollerPollAtIndex(p, int64(i))
			b := (v >> shift) & 0xFFFF
			dst[count[b]] = v
			count[b]++
		}
		src, dst = dst, src
	}
}

// remove updates the cache for the deletion of key from the shape old, which made the shape s.
func (c *sparseIndexCache) remove(old, s *Shape, key *Object) {
	if c.shape.Value() != old || c.count != old.count {
		return
	}
	if key.kind == KindString {
		if i, ok := StringIndex(ObjectRawString(key)); ok {
			c.removals++
			if c.removals > maxSparseIndexRemovals {
				c.shape = weak.Pointer[Shape]{}
				c.removals = 0
				if cap(c.indices) > maxIdleSparseIndices {
					c.indices = nil
				}
				return
			}
			if p, found := slices.BinarySearch(c.indices, i); found {
				c.indices = slices.Delete(c.indices, p, p+1)
			}
		}
	}
	c.shape = weak.Make(s)
	c.count = s.count
	c.maybeShrink(&s.space.Poller)
}

const (
	// maxSparseIndexInserts is the number of new keys above which sparseIndexCache.list rebuilds
	// the list instead of inserting each one.
	maxSparseIndexInserts = 16

	// maxSparseIndexRemovals is the number of deleted array-index keys above which
	// sparseIndexCache.remove invalidates the cache instead of shifting c.indices.
	maxSparseIndexRemovals = 16
)

// addedKeys returns the keys that s has in addition to those of the cached shape, appended to
// buf, and reports whether s has all of those keys in the same slots and they are at most
// maxSparseIndexInserts.
func (c *sparseIndexCache) addedKeys(s *Shape, buf []*Object) ([]*Object, bool) {
	cached, n := c.shape.Value(), c.count
	if cached == nil || s.count < n {
		return nil, false
	}
	if s.private {
		// A private shape only grows in place.
		if cached != s || s.count-n > maxSparseIndexInserts {
			return nil, false
		}
		// Without deletions since, the added keys are the last ones.
		return s.order[len(s.order)-int(s.count-n):], true
	}
	if cached.private {
		return nil, false
	}
	if s.count-n > maxSparseIndexInserts {
		return nil, false
	}
	added := buf
	t := s
	for ; t.count > n; t = t.parent {
		if t.parent == nil {
			return nil, false
		}
		added = append(added, t.key)
	}
	if t != cached {
		return nil, false
	}
	return added, true
}

// denseFactor is the largest number of slots per element for which [RealmPart.densify] moves the
// array index properties of an object into elems.
const denseFactor = 4

// minSparsifyElems is the smallest dense elems length at which deletions or growth check whether
// mostly-hole elements should move to sparse storage.
const minSparsifyElems = 2048

// sparsifyFactor is the number of slots per live element from which dense elems move to sparse
// storage. It is larger than denseFactor to avoid oscillating.
const sparsifyFactor = 16

// denseArrayIndices is the maximum array length for which a descending second store
// (such as a[--n] = x) promotes a sparse single-element array into dense elems.
const denseArrayIndices = 1024

// growElems reports whether storing the index i should extend elems.
func growElems(elems []Value, i uint32) bool {
	return growElemsCap(len(elems), cap(elems), i)
}

func growElemsCap(elemsLen, elemsCap int, i uint32) bool {
	if int64(i) >= maxDenseValueSliceLen.Load() {
		return false
	}
	n := int64(elemsLen)
	return int64(i) < int64(elemsCap) || int64(i) <= n+n/2+16
}

// RealmDeleteElement deletes the dense element at index i of o, which must exist.
// It returns false without changing o if boxing would exceed [MaxValueSliceLen].
func RealmDeleteElement(r *RealmPart, o *Object, i uint32) bool {
	if !o.elemsFit(int64(o.elemsLen), false) {
		return false
	}
	ObjectStoreElement(o, i, Hole)
	n := o.elemsLen
	if n >= minSparsifyElems {
		r.deleteTick++
		mask := uint32(1)<<(bits.Len(uint(n))-4) - 1
		if r.deleteTick&mask == 0 {
			r.sparsifyElems(o)
		}
	}
	return true
}

// sparsifyElems moves the non-hole elements of o into o's shape and releases dense elements when
// o is an extensible array or ordinary object and at most one in sparsifyFactor of the slots of
// dense elements holds an element. It reports whether it sparsified o.
func (r *RealmPart) sparsifyElems(o *Object) bool {
	if o.kind != KindArray && o.class != ClassObject || o.flags&(objExotic|objNotExtensible) != 0 {
		return false
	}
	elems := o.valueElems()
	threshold := len(elems) / sparsifyFactor
	live := 0
	for i, e := range elems {
		PollerPollAtIndex(&r.Space.Poller, int64(i))
		if !e.IsHole() {
			live++
			if live > threshold {
				return false
			}
		}
	}
	o.flags |= objSparse
	elems = o.detachElems()
	if live > PrivateShapeThreshold && !o.shape.private {
		ObjectMakePrivate(o)
	}
	for idx, e := range elems {
		PollerPollAtIndex(&r.Space.Poller, int64(idx))
		if !e.IsHole() {
			SpaceAdd(r.Space, o, RealmIndexName(r, uint32(idx)), e, FlagsData)
		}
	}
	o.leaveElems(elems)
	return true
}

// RealmAddIndex creates the data property with the array index i on o, which has no such own property.
// It reports false when o does not allow it or [ObjectElemOverflows] reports true.
func RealmAddIndex(r *RealmPart, o *Object, i uint32, val Value, flags uint8) bool {
	if o.flags&objNotExtensible != 0 {
		return false
	}
	o.touchProtoElems()
	if o.isPacked() {
		var extra int
		if flags == FlagsData && uint(i) == uint(o.elemsLen) {
			if val.o == numberObject {
				if o.elemsLen >= denseSliceLimit() {
					return false
				}
				o.appendNum(val.n)
				if o.kind == KindArray {
					o.length = max(o.length, i+1)
				}
				return true
			}
			extra = 1
		}
		if !o.elemsFit(int64(o.elemsLen)+int64(extra), false) {
			return false
		}
		o.unpackNums(extra)
	}
	if o.kind == KindArray && i >= o.length {
		if o.flags&objFrozenLength != 0 {
			return false
		}
		o.length = i + 1
	}
	n := o.elemsLen
	if flags == FlagsData {
		if uint(i) < uint(n) {
			o.valueElems()[i] = val
			return true
		}
		if uint(i) == uint(n) && n == o.elemsCap && val.o == numberObject &&
			(n >= packElemsThreshold || o.kind == KindObject && n == packObjectElemsThreshold) &&
			o.tryPackNums(val.n) {
			return true
		}
		if growElemsCap(o.elemsLen, o.elemsCap, i) {
			if int64(i) >= int64(o.elemsCap) && o.elemsLen >= minSparsifyElems && r.sparsifyElems(o) {
				// Dense elems were mostly holes and moved to sparse storage; fall through.
			} else {
				o.reserveElems(int(i) + 1 - n)
				var pacer poll.Pacer
				for uint32(o.elemsLen) < i {
					pacer.Step(&r.Poller)
					o.pushElem(Hole)
				}
				o.pushElem(val)
				// The elements may have reached the indices in the shape. Checking only when their
				// number passes a power of two bounds the cost of the checks by that of the growth.
				if o.flags&objSparse != 0 && bits.Len(uint(n)) != bits.Len(uint(o.elemsLen)) {
					r.densify(o)
				}
				return true
			}
		}
	}
	o.flags |= objSparse
	SpaceAdd(r.Space, o, RealmIndexName(r, i), val, flags)
	// Checking only when the number of properties in the shape reaches a power of two bounds
	// the cost of the checks by that of the additions. The elements would need more than i
	// slots.
	if c := int64(o.shape.count); flags == FlagsData && c&(c-1) == 0 && (int64(o.elemsLen)+c)*denseFactor > int64(i) {
		r.densify(o)
	}
	return true
}

// RealmSetSparseIndex stores val at sparse array index i on o when o is a plain sparse array or object
// with no indexed prototype properties. It returns (stored, handled); when handled is false the
// caller must take the general [[Set]] path.
func RealmSetSparseIndex(r *RealmPart, o *Object, i uint32, val Value) (stored, handled bool) {
	if o.flags&(objSparse|objExotic|objIsProto) != objSparse ||
		(o.class != ClassArray && o.class != ClassObject) ||
		uint(i) < uint(o.elemsLen) || !ObjectInheritsNoIndex(o) {
		return false, false
	}
	key := SpaceIndexKey(r.Space, i)
	if key != nil {
		if p, ok := o.shape.Lookup(key); ok {
			if p.flags&(FlagAccessor|FlagWritable) == FlagWritable {
				ValueSeal(val)
				*o.slotAt(int(p.slot)) = val
				return true, true
			}
			return false, false
		}
	}
	if o.flags&objNotExtensible != 0 {
		return false, true
	}
	if o.kind == KindArray && i >= o.length {
		if o.flags&objFrozenLength != 0 {
			return false, true
		}
		o.length = i + 1
	}
	if o.kind == KindArray && o.elemsLen == 0 && o.length <= denseArrayIndices && i+2 == o.length {
		if promoteReverseFill(o, i, val) {
			return true, true
		}
	}
	if growElemsCap(o.elemsLen, o.elemsCap, i) {
		if o.isPacked() {
			o.unpackNums(0)
		}
		n := o.elemsLen
		if int64(i) >= int64(o.elemsCap) && n >= minSparsifyElems && r.sparsifyElems(o) {
			// Dense elems were mostly holes and moved to sparse storage; fall through.
		} else {
			ValueSeal(val)
			o.reserveElems(int(i) + 1 - n)
			var pacer poll.Pacer
			for uint32(o.elemsLen) < i {
				pacer.Step(&r.Poller)
				o.pushElem(Hole)
			}
			o.pushElem(val)
			if bits.Len(uint(n)) != bits.Len(uint(o.elemsLen)) {
				r.densify(o)
			}
			return true, true
		}
	}
	if key == nil {
		key = RealmIndexName(r, i)
	}
	SpaceAdd(r.Space, o, key, val, FlagsData)
	if c := int64(o.shape.count); c&(c-1) == 0 && (int64(o.elemsLen)+c)*denseFactor > int64(i) {
		r.densify(o)
	}
	return true, true
}

// promoteReverseFill promotes an array holding a single sparse data property at i+1 into dense
// elems when i is stored next, keeping reverse fills (such as a[--n] = x) in dense storage.
func promoteReverseFill(o *Object, i uint32, val Value) bool {
	s := o.shape
	if s.private || s.count != 1 || s.parent == nil || s.parent.count != 0 || s.key.kind != KindString {
		return false
	}
	prev, ok := StringIndex(ObjectRawString(s.key))
	if !ok || prev != i+1 {
		return false
	}
	p, ok := s.Lookup(s.key)
	if !ok || p.flags != FlagsData {
		return false
	}
	prevVal := *o.slotAt(int(p.slot))
	ValueSeal(val)
	o.reserveElems(int(o.length))
	for uint32(o.elemsLen) < i {
		o.pushElem(Hole)
	}
	o.pushElem(val)
	o.pushElem(prevVal)
	slots := o.detachSlots(0, 0)
	o.shape = s.parent
	o.leaveSlots(slots)
	o.flags &^= objSparse
	return true
}

// RealmShiftSparseElements removes the first element of a plain sparse array whose elements are stored
// in a private shape, shifts its remaining sparse index properties down by one, and returns the
// removed value. It reports false and leaves o unchanged when the general shift path is needed.
func RealmShiftSparseElements(r *RealmPart, o *Object) (Value, bool) {
	if o.kind != KindArray || o.flags&(objSparse|objExotic|objIsProto|objNotExtensible|objFrozenLength) != objSparse ||
		o.elemsLen != 0 || !o.shape.private || !ObjectInheritsNoIndex(o) {
		return Undefined, false
	}
	if o.length == 0 {
		return Undefined, true
	}
	old := o.shape
	for slot, k := range old.order {
		PollerPollAtIndex(&r.Space.Poller, int64(slot))
		if k == nil {
			continue
		}
		if k.kind != KindString {
			return Undefined, false
		}
		if _, ok := StringIndex(ObjectRawString(k)); !ok {
			return Undefined, false
		}
		if old.table[k].flags != FlagsData {
			return Undefined, false
		}
	}
	o.ensureArraySlotMeta()
	s := old.handOver()
	o.shape = s
	s.table = make(map[*Object]Prop)
	first := Undefined
	for slot, k := range s.order {
		PollerPollAtIndex(&r.Space.Poller, int64(slot))
		if k == nil {
			continue
		}
		idx, _ := StringIndex(ObjectRawString(k))
		if idx == 0 {
			first = *o.slotAt(slot)
			s.order[slot] = nil
			*o.slotAt(slot) = Value{}
			s.count--
			continue
		}
		nk := RealmIndexName(r, idx-1)
		s.order[slot] = nk
		s.table[nk] = Prop{
			slot:  int32(slot),
			flags: FlagsData,
		}
	}
	n := len(s.order)
	for n > 0 && s.order[n-1] == nil {
		PollerPollAtIndex(&r.Space.Poller, int64(len(s.order)-n))
		n--
	}
	s.order = s.order[:n]
	o.truncateSlots(n)
	if n-int(s.count) > int(s.count) {
		o.compact(&o.shape.space.Poller)
	}
	o.shrinkPrivate()
	if s.count == 0 {
		o.flags &^= objSparse
	}
	o.length--
	return first, true
}

// densify moves the array index properties of o from its shape to elems, and clears objSparse,
// when they are all writable, enumerable and configurable data properties and elems would have
// at most denseFactor slots per element.
func (r *RealmPart) densify(o *Object) {
	if o.kind != KindArray && o.class != ClassObject || o.flags&(objExotic|objNotExtensible) != 0 {
		return
	}
	// The new shape adds the named properties to root, which keeps its own properties, if any,
	// in the first base slots.
	s := o.shape
	var root *Shape
	var base int
	if s.private {
		root = SpaceRootShape(r.Space, s.proto, s.realm, s.family)
	} else {
		root = s
		for root.parent != nil {
			root = root.parent
		}
		base = int(root.count)
	}
	keys := s.Keys()
	var count int64
	oldDenseElems := o.valueElems()
	end := int64(len(oldDenseElems))
	for j, k := range keys {
		PollerPollAtIndex(&r.Space.Poller, int64(j))
		if k.kind != KindString {
			continue
		}
		i, ok := StringIndex(ObjectRawString(k))
		if !ok {
			continue
		}
		if j < base {
			return
		}
		if p, _ := s.Lookup(k); p.flags != FlagsData {
			return
		}
		count++
		end = max(end, int64(i)+1)
	}
	if end > maxDenseValueSliceLen.Load() || (int64(len(oldDenseElems))+count)*denseFactor < end {
		return
	}
	present := count
	for j, e := range oldDenseElems {
		PollerPollAtIndex(&r.Space.Poller, int64(j))
		if !e.IsHole() {
			present++
		}
	}
	if present*denseFactor < end {
		return
	}

	var newElems []Value
	if end > 0 {
		newElems = poll.MakeSlice[Value](&r.Poller, int(end))
		Copy(&r.Poller, newElems, oldDenseElems)
		for i := len(oldDenseElems); i < int(end); i++ {
			PollerPollAtIndex(&r.Space.Poller, int64(i))
			newElems[i] = Hole
		}
	}
	oldSlots := o.slotsSlice()
	room := ObjectSlotCount(o) - int(count)
	stage := Object{
		kind:       KindObject,
		shape:      root,
		objectTail: &zeroTail,
	}
	if room > 0 || base > 0 {
		slots := poll.MakeSliceCap[Value](&r.Poller, base, max(room, base))
		Copy(&r.Poller, slots, oldSlots[:base])
		stage.setSlots(slots)
	}
	for j, k := range keys[base:] {
		PollerPollAtIndex(&r.Space.Poller, int64(j))
		p, _ := s.Lookup(k)
		if k.kind == KindString {
			if i, ok := StringIndex(ObjectRawString(k)); ok {
				newElems[i] = oldSlots[p.slot]
				continue
			}
		}
		SpaceAdd(r.Space, &stage, k, oldSlots[p.slot], p.flags)
	}
	// All polled work and allocations have succeeded; commit to o atomically.
	o.ensureArraySlotMeta()
	if end > 0 {
		o.setElems(newElems)
		o.leaveElems(oldDenseElems)
	}
	o.shape = stage.shape
	o.replaceSlots(stage.slotsSlice())
	o.flags &^= objSparse
	if o.kind != KindArray {
		// The shape may be one that o had before, with other slots. The inline caches of
		// global variables point into the slots of the global object while it keeps its
		// shape, so o gets a new one.
		ObjectMakePrivate(o)
	}
	r.touchProto(o)
}
