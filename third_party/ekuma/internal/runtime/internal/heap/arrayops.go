// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"math"
	"slices"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// RealmFillElements is quiet.Context.FillElements.
func RealmFillElements(r *RealmPart, o *Object, n, start, end int64, v Value) (filled, overflow bool) {
	if !o.elemsChangeable() || int64(o.length) != n {
		return false, false
	}
	// Storing past the stored elements must not skip an index.
	if start < 0 || start > int64(ObjectElemCount(o)) || end > n || !ObjectHolesAreAbsent(o) {
		return false, false
	}
	if start >= end {
		return true, false
	}
	if end > int64(denseSliceLimit()) {
		return false, true
	}
	s, e := int(start), int(end)
	if !o.elemsFit(int64(max(e, ObjectElemCount(o))), v.o == numberObject) {
		return false, false
	}
	if e > ObjectElemCount(o) {
		o.touchProtoElems()
	}
	p := &r.Poller
	if v.o != numberObject {
		o.ownElems()
		r.fillBoxed(o, s, e, v)
		return true, false
	}
	switch {
	case o.isPackedInts():
		if iv, ok := isInt32Val(v.n); ok {
			fillPacked(p, o, o.int32Elems(), s, e, iv)
			return true, false
		}
		o.widenIntsToNums()
	case o.isPackedNums():
		o.ownNums()
	case r.fillPacking(o, s, e, v.n):
		return true, false
	default:
		o.ownElems()
		r.fillBoxed(o, s, e, v)
		return true, false
	}
	fillPacked(p, o, o.float64Elems(), s, e, v.n)
	return true, false
}

// fillPacking packs the elements of the boxed array o, as [RealmFillElements] is about to store the number
// x at the indices from start up to end, when they are numbers afterwards and there are enough of
// them. Then it stores x at those indices too. It reports whether it did.
func (r *RealmPart) fillPacking(o *Object, start, end int, x float64) bool {
	elems := o.valueElems()
	if end <= packElemsThreshold || end < len(elems) || o.flags != 0 {
		return false
	}
	p := &r.Poller
	kind := classifyItems(p, elems[:start])
	if kind == itemsBoxed {
		return false
	}
	// The new storage replaces elems only when it has every element of elems, so that an
	// interruption leaves the elements of o as they were or as the fill makes them.
	n := len(elems)
	room := filledRoom(0, max(n, start+min(poll.Interval, end-start)), end)
	if iv, ok := isInt32Val(x); ok && kind == itemsInts && end >= packedIntThreshold {
		ints := poll.MakeSliceCap[int32](p, n, room)
		writeInts(p, ints, elems[:start])
		fillPacked(p, nil, ints, start, n, iv)
		o.packInts(ints)
		fillPacked(p, o, o.int32Elems(), n, end, iv)
		return true
	}
	nums := poll.MakeSliceCap[float64](p, n, room)
	writeNums(p, nums, elems[:start])
	fillPacked(p, nil, nums, start, n, x)
	o.packNums(nums)
	fillPacked(p, o, o.float64Elems(), n, end, x)
	return true
}

// filledRoom returns the capacity of new storage for the elements of an array that a fill up to
// end extends, when the storage needs room for next elements and room is its current capacity.
func filledRoom(room, next, end int) int {
	if end <= MaxPresizedElems {
		return end
	}
	// Grow in steps so that an interruption can stop the fill of a long array.
	return max(next, room+min(room, end-room))
}

// fillPacked stores v at the indices from start up to end of the packed elements elems, extending
// elems and updating o when end is beyond its length. start must not be beyond the length of elems.
// It checks for an interruption between runs of poll.Interval stores, when o covers the indices
// stored so far.
func fillPacked[T int32 | float64](p *Poller, o *Object, elems []T, start, end int, v T) {
	for i := start; i < end; {
		if i > start {
			p.Poll()
		}
		next := i + min(poll.Interval, end-i)
		if next > len(elems) {
			if next > cap(elems) {
				grown := poll.MakeSliceCap[T](p, len(elems), filledRoom(cap(elems), next, end))
				Copy(p, grown, elems)
				elems = grown
			}
			elems = elems[:next]
			setPackedElems(o, elems)
		}
		run := elems[i:next]
		for k := range run {
			run[k] = v
		}
		i = next
	}
}

// fillBoxed is fillPacked for the boxed elements of o, which are its own.
func (r *RealmPart) fillBoxed(o *Object, start, end int, v Value) {
	for i := start; i < end; {
		if i > start {
			r.Poll()
		}
		next := i + min(poll.Interval, end-i)
		elems := o.valueElems()
		if next > len(elems) {
			if next > cap(elems) {
				grown := poll.MakeSliceCap[Value](&r.Poller, len(elems), filledRoom(cap(elems), next, end))
				Copy(&r.Poller, grown, elems)
				o.setElems(grown)
				o.leaveElems(elems)
				elems = grown
			}
			elems = elems[:next]
			o.setElems(elems)
		}
		run := elems[i:next]
		for k := range run {
			run[k] = v
		}
		i = next
	}
}

func hasHole(p *Poller, s []Value) bool {
	if len(s) <= poll.Interval {
		return containsHole(s)
	}
	for base := 0; base < len(s); {
		if base > 0 {
			p.Poll()
		}
		limit := base + min(len(s)-base, poll.Interval)
		if containsHole(s[base:limit]) {
			return true
		}
		base = limit
	}
	return false
}

// RealmCopyElementsWithin is quiet.Context.CopyElementsWithin.
func RealmCopyElementsWithin(r *RealmPart, o *Object, n, to, from, count int64) bool {
	if o.kind != KindArray || o.flags&objSparse != 0 || int64(o.length) != n {
		return false
	}
	if from < 0 || to < 0 || count < 0 || from+count > n || to+count > n || n > int64(ObjectElemCount(o)) {
		return false
	}
	if count == 0 {
		return true
	}
	t, f, c := int(to), int(from), int(count)
	if o.isPackedInts() {
		if t != f {
			s := o.int32Elems()
			copySliceWithin(&r.Poller, s[t:t+c], s[f:f+c], t > f)
		} else if c >= poll.Interval {
			r.Poll()
		}
		return true
	}
	if o.isPackedNums() {
		if t != f {
			o.ownNums()
			s := o.float64Elems()
			copySliceWithin(&r.Poller, s[t:t+c], s[f:f+c], t > f)
		} else if c >= poll.Interval {
			r.Poll()
		}
		return true
	}
	elems := o.valueElems()
	if t < f+c && f < t+c {
		if hasHole(&r.Poller, elems[min(t, f):max(t, f)+c]) {
			return false
		}
	} else {
		if hasHole(&r.Poller, elems[f:f+c]) || hasHole(&r.Poller, elems[t:t+c]) {
			return false
		}
	}
	if t != f {
		o.ownElems()
		elems = o.valueElems()
		copySliceWithin(&r.Poller, elems[t:t+c], elems[f:f+c], t > f)
	} else if c >= poll.Interval {
		r.Poll()
	}
	return true
}

// RealmSearchElements is quiet.Context.SearchElements.
func RealmSearchElements(r *RealmPart, o *Object, i, end int64, target Value, sameValueZero bool) (found, next int64) {
	if o.isPackedInts() {
		return r.searchInts(o.int32Elems(), i, end, target)
	}
	if o.isPackedNums() {
		return r.searchNums(o.float64Elems(), i, end, target, sameValueZero)
	}
	// Only strings and BigInts can take long to compare.
	if t := target.o; t != nil && (t.kind == KindString && len(ObjectRawString(t)) > maxQuickCompare || t.kind == KindBigInt) {
		return r.searchElementsSlow(o, i, end, target)
	}
	eq := IsStrictlyEqual
	if sameValueZero {
		eq = SameValueZero
	}
	elems := o.valueElems()
	// The runs between two checks for an interruption end at multiples of poll.Interval, so that
	// the checks keep their pace when the callers resume a search after a hole.
	if end < i {
		for i > end && i < int64(len(elems)) {
			stop := max(end, (i&^(poll.Interval-1))-1)
			for ; i > stop; i-- {
				e := elems[i]
				if e.IsHole() {
					return -1, i
				}
				if eq(&r.Poller, e, target) {
					return i, i
				}
			}
			if i > end && i&(poll.Interval-1) == poll.Interval-1 {
				r.Poll()
			}
		}
		return -1, i
	}
	for i < end && i < int64(len(elems)) {
		stop := min(end, int64(len(elems)), (i|(poll.Interval-1))+1)
		for ; i < stop; i++ {
			e := elems[i]
			if e.IsHole() {
				return -1, i
			}
			if eq(&r.Poller, e, target) {
				return i, i
			}
		}
		if i < end && i&(poll.Interval-1) == 0 {
			r.Poll()
		}
	}
	return -1, i
}

func clampSearchEnd(length int, i, end int64) int64 {
	if uint64(i) >= uint64(length) || i == end {
		return i
	}
	if end < i {
		return max(end, -1)
	}
	return min(end, int64(length))
}

func (r *RealmPart) searchNums(nums []float64, i, end int64, target Value, sameValueZero bool) (int64, int64) {
	if target.o != numberObject {
		return -1, clampSearchEnd(len(nums), i, end)
	}
	step := int64(1)
	if end < i {
		step = -1
	}
	isNaN := sameValueZero && math.IsNaN(target.n)
	for ; i != end && uint64(i) < uint64(len(nums)); i += step {
		n := nums[i]
		if n == target.n || isNaN && math.IsNaN(n) {
			return i, i
		}
		if (i+step)&(poll.Interval-1) == 0 {
			r.Poll()
		}
	}
	return -1, i
}

// searchElementsSlow is [RealmSearchElements] for a target that can take long to
// compare. The target is not a number, so both comparisons are IsStrictlyEqual.
func (r *RealmPart) searchElementsSlow(o *Object, i, end int64, target Value) (found, next int64) {
	step := int64(1)
	if end < i {
		step = -1
	}
	elems := o.valueElems()
	// Each comparison also counts as reading the element.
	n := max(comparedBytes(target), maxQuickCompare)
	var read int
	for ; i != end && i < int64(len(elems)); i += step {
		e := elems[i]
		if e.IsHole() {
			// A caller that resumes after the hole does not count what was read before it.
			r.Poll()
			return -1, i
		}
		if IsStrictlyEqual(&r.Poller, e, target) {
			return i, i
		}
		if read += n; read >= compareBudget {
			read = 0
			r.Poll()
		}
	}
	return -1, i
}

func (r *RealmPart) searchInts(ints []int32, i, end int64, target Value) (int64, int64) {
	if target.o != numberObject {
		return -1, clampSearchEnd(len(ints), i, end)
	}
	iv := int32(target.n)
	if float64(iv) != target.n {
		return -1, clampSearchEnd(len(ints), i, end)
	}
	step := int64(1)
	if end < i {
		step = -1
	}
	for ; i != end && uint64(i) < uint64(len(ints)); i += step {
		if ints[i] == iv {
			return i, i
		}
		if (i+step)&(poll.Interval-1) == 0 {
			r.Poll()
		}
	}
	return -1, i
}

// RealmReverseElements is quiet.Context.ReverseElements.
func RealmReverseElements(r *RealmPart, o *Object) bool {
	if !o.isDense() {
		return false
	}
	if o.isPackedInts() {
		ints := o.int32Elems()
		for i, j := 0, len(ints)-1; i < j; i, j = i+1, j-1 {
			PollerPollAtIndex(&r.Space.Poller, int64(i))
			ints[i], ints[j] = ints[j], ints[i]
		}
		return true
	}
	if o.isPackedNums() {
		if o.elemsLen > 1 {
			o.ownNums()
		}
		nums := o.float64Elems()
		for i, j := 0, len(nums)-1; i < j; i, j = i+1, j-1 {
			PollerPollAtIndex(&r.Space.Poller, int64(i))
			nums[i], nums[j] = nums[j], nums[i]
		}
		return true
	}
	o.ownElems()
	elems := o.valueElems()
	for i, j := 0, len(elems)-1; i < j; i, j = i+1, j-1 {
		PollerPollAtIndex(&r.Space.Poller, int64(i))
		elems[i], elems[j] = elems[j], elems[i]
	}
	return true
}

// RealmCopyElementRange is quiet.Context.CopyElementRange.
func RealmCopyElementRange(r *RealmPart, o *Object, start, end int64) (*Object, bool) {
	if !o.elemsComplete() || start < 0 || end > int64(ObjectElemCount(o)) || !RealmArrayCtorPlain(r, o) {
		return nil, false
	}
	if start >= end {
		return r.NewArray(nil), true
	}
	if o.isPackedInts() {
		src := o.int32Elems()[start:end]
		if len(src) <= MaxInlineObjectValues && int64(len(src)) <= maxDenseValueSliceLen.Load() {
			a := r.NewArrayWithRoom(len(src), 0)
			boxInts(&r.Poller, a.valueElems(), src)
			return a, true
		}
		return r.newPackedIntArray(appendSlice(&r.Poller, nil, src)), true
	}
	if o.isPackedNums() {
		src := o.float64Elems()[start:end]
		if len(src) <= MaxInlineObjectValues && int64(len(src)) <= maxDenseValueSliceLen.Load() {
			a := r.NewArrayWithRoom(len(src), 0)
			boxNums(&r.Poller, a.valueElems(), src)
			return a, true
		}
		return r.newPackedNumArray(appendSlice(&r.Poller, nil, src)), true
	}
	elems := o.valueElems()[start:end]
	if hasHole(&r.Poller, elems) {
		return nil, false
	}
	if len(elems) <= MaxInlineObjectValues {
		return r.NewArrayCopy(elems), true
	}
	return r.NewArray(appendSlice(&r.Poller, nil, elems)), true
}

// RealmCopyElementsReversed is quiet.Context.CopyElementsReversed.
func RealmCopyElementsReversed(r *RealmPart, o *Object) (*Object, bool) {
	if !o.elemsComplete() {
		return nil, false
	}
	n := ObjectElemCount(o)
	if n == 0 {
		return r.NewArray(nil), true
	}
	if o.isPackedInts() {
		ints := o.int32Elems()
		if n <= MaxInlineObjectValues && int64(n) <= maxDenseValueSliceLen.Load() {
			a := r.NewArrayWithRoom(n, 0)
			dst := a.valueElems()
			for i := range dst {
				dst[i] = Number(float64(ints[n-1-i]))
			}
			return a, true
		}
		return r.newPackedIntArray(reversed(&r.Poller, ints)), true
	}
	if o.isPackedNums() {
		nums := o.float64Elems()
		if n <= MaxInlineObjectValues && int64(n) <= maxDenseValueSliceLen.Load() {
			a := r.NewArrayWithRoom(n, 0)
			dst := a.valueElems()
			for i := range dst {
				dst[i] = Number(nums[n-1-i])
			}
			return a, true
		}
		return r.newPackedNumArray(reversed(&r.Poller, nums)), true
	}
	elems := o.valueElems()
	if n <= MaxInlineObjectValues {
		if containsHole(elems) {
			return nil, false
		}
		a := r.NewArrayWithRoom(n, 0)
		dst := a.valueElems()
		for i := range dst {
			dst[i] = elems[n-1-i]
		}
		return a, true
	}
	if hasHole(&r.Poller, elems) {
		return nil, false
	}
	if int64(n) > maxDenseValueSliceLen.Load() {
		return nil, false
	}
	return newArray(r.shapes.array, reversed(&r.Poller, elems)), true
}

// reversed returns a copy of s in reverse order, polling between chunks.
func reversed[T int32 | float64 | Value](p *Poller, s []T) []T {
	dst := poll.MakeSlice[T](p, len(s))
	reverseCopy(p, dst, s)
	return dst
}

// reverseCopy copies s into dst in reverse order, polling between chunks.
func reverseCopy[T int32 | float64 | Value](p *Poller, dst, s []T) {
	n := len(s)
	for base := 0; base < n; {
		if base > 0 {
			p.Poll()
		}
		end := base + min(poll.Interval, n-base)
		run := dst[base:end]
		for i := range run {
			run[i] = s[n-1-base-i]
		}
		base = end
	}
}

// RealmCopyElementsSpliced is quiet.Context.CopyElementsSpliced.
func RealmCopyElementsSpliced(r *RealmPart, o *Object, n, start, skip int64, items []Value) (*Object, bool) {
	if !o.elemsComplete() || int64(o.length) != n || start < 0 || skip < 0 || start+skip > n {
		return nil, false
	}
	newLen := n - skip + int64(len(items))
	if newLen < 0 || newLen > int64(denseSliceLimit()) {
		return nil, false
	}
	if newLen == 0 {
		return r.NewArray(nil), true
	}
	p := &r.Poller
	if newLen <= MaxInlineObjectValues && newLen <= maxDenseValueSliceLen.Load() {
		s, rest := int(start), int(start+skip)
		if o.isPackedInts() {
			src := o.int32Elems()
			a := r.NewArrayWithRoom(int(newLen), 0)
			dst := a.valueElems()
			boxInts(p, dst[:s], src[:s])
			copy(dst[s:], items)
			boxInts(p, dst[s+len(items):], src[rest:])
			return a, true
		}
		if o.isPackedNums() {
			src := o.float64Elems()
			a := r.NewArrayWithRoom(int(newLen), 0)
			dst := a.valueElems()
			boxNums(p, dst[:s], src[:s])
			copy(dst[s:], items)
			boxNums(p, dst[s+len(items):], src[rest:])
			return a, true
		}
		elems := o.valueElems()
		if containsHole(elems[:s]) || containsHole(elems[rest:]) {
			return nil, false
		}
		a := r.NewArrayWithRoom(int(newLen), 0)
		dst := a.valueElems()
		copy(dst[:s], elems[:s])
		copy(dst[s:], items)
		copy(dst[s+len(items):], elems[rest:])
		return a, true
	}
	if !o.isPacked() {
		return nil, false
	}
	kind := classifyItems(p, items)
	if kind == itemsBoxed {
		return nil, false
	}
	if n >= poll.Interval && newLen <= poll.Interval {
		p.Poll()
	}
	s, rest := int(start), int(start+skip)
	if o.isPackedInts() {
		src := o.int32Elems()
		if kind == itemsInts {
			ints := poll.MakeSlice[int32](p, newLen)
			Copy(p, ints, src[:s])
			writeInts(p, ints[s:], items)
			Copy(p, ints[s+len(items):], src[rest:])
			return r.newPackedIntArray(ints), true
		}
		nums := poll.MakeSlice[float64](p, newLen)
		widenInts(p, nums, src[:s])
		writeNums(p, nums[s:], items)
		widenInts(p, nums[s+len(items):], src[rest:])
		return r.newPackedNumArray(nums), true
	}
	src := o.float64Elems()
	nums := poll.MakeSlice[float64](p, newLen)
	Copy(p, nums, src[:s])
	writeNums(p, nums[s:], items)
	Copy(p, nums[s+len(items):], src[rest:])
	return r.newPackedNumArray(nums), true
}

// RealmSpliceElements is quiet.Context.SpliceElements.
func RealmSpliceElements(r *RealmPart, o *Object, length, start, del int64, items []Value) (*Object, bool) {
	if length != int64(ObjectElemCount(o)) || start < 0 || start > length || del < 0 || del > length-start {
		return nil, false
	}
	n := length - del + int64(len(items))
	if n > MaxArrayIndex+1 || int64(int(n)) != n {
		return nil, false
	}
	if !o.elemsMovable() || !RealmArrayCtorPlain(r, o) || !RealmArrayProtoPlain(r) {
		return nil, false
	}
	// Boxing the elements holds the old ones and then the new ones.
	if m := max(n, length); m > maxDenseValueSliceLen.Load() && !o.elemsFit(m, allNumeric(&r.Poller, items)) {
		return nil, false
	}
	if len(items) != 0 {
		o.touchProtoElems()
	}
	if o.isPackedInts() {
		kind := classifyItems(&r.Poller, items)
		ints := o.int32Elems()
		var removed *Object
		switch {
		case del == 0:
			removed = r.NewArray(nil)
		case del <= MaxInlineObjectValues:
			removed = r.NewArrayWithRoom(int(del), 0)
			boxInts(&r.Poller, removed.valueElems(), ints[start:start+del])
		default:
			removed = r.newPackedIntArray(appendSlice(&r.Poller, nil, ints[start:start+del]))
		}
		switch kind {
		case itemsInts:
			splicePacked(r, o, ints, int(start), int(del), items)
		case itemsNums:
			o.widenIntsToNums()
			o.ownNums()
			splicePacked(r, o, o.float64Elems(), int(start), int(del), items)
		default:
			o.unpackNums(max(len(items)-int(del), 0))
			r.spliceBoxed(o, int(start), int(del), items)
		}
		return removed, true
	}
	if o.isPackedNums() {
		numeric := allNumeric(&r.Poller, items)
		nums := o.float64Elems()
		var removed *Object
		switch {
		case del == 0:
			removed = r.NewArray(nil)
		case del <= MaxInlineObjectValues:
			removed = r.NewArrayWithRoom(int(del), 0)
			boxNums(&r.Poller, removed.valueElems(), nums[start:start+del])
		default:
			removed = r.newPackedNumArray(appendSlice(&r.Poller, nil, nums[start:start+del]))
		}
		if numeric {
			o.ownNums()
			splicePacked(r, o, o.float64Elems(), int(start), int(del), items)
		} else {
			o.unpackNums(max(len(items)-int(del), 0))
			r.spliceBoxed(o, int(start), int(del), items)
		}
		return removed, true
	}
	elems := o.valueElems()
	var removed *Object
	switch {
	case del == 0:
		removed = r.NewArray(nil)
	case del <= MaxInlineObjectValues:
		removed = r.NewArrayCopy(elems[start : start+del])
	default:
		removed = r.NewArray(appendSlice(&r.Poller, nil, elems[start:start+del]))
	}
	r.spliceBoxed(o, int(start), int(del), items)
	return removed, true
}

func splicePacked[T int32 | float64](r *RealmPart, o *Object, elems []T, start, del int, items []Value) {
	end, newEnd := start+del, start+len(items)
	tail := elems[end:]
	newLen := newEnd + len(tail)
	// Stage long edits in separate storage so a poll cannot interrupt an in-place move.
	if newLen > cap(elems) || (end != newEnd && len(tail) > poll.Interval) || len(items) > poll.Interval {
		room := cap(elems)
		if newLen > room {
			room += room / 4
		}
		if ElemsStorageOversized(newLen, room) {
			room = max(2*newLen, MinElems)
		}
		grown := poll.MakeSliceCap[T](&r.Poller, newLen, min(denseSliceLimit(), max(newLen, room)))
		Copy(&r.Poller, grown[:start], elems[:start])
		Copy(&r.Poller, grown[newEnd:], tail)
		writePacked(&r.Poller, grown[start:newEnd], items)
		elems = grown
		o.clearShiftedElems()
	} else {
		elems = elems[:max(len(elems), newLen)]
		if end != newEnd {
			copy(elems[newEnd:], tail)
		}
		writePacked(&r.Poller, elems[start:newEnd], items)
	}
	setPackedElems(o, elems[:newLen])
	o.length = uint32(newLen)
	if o.elemsOversized() {
		r.reallocElems(o)
	}
}

func writePacked[T int32 | float64](p *Poller, dst []T, vals []Value) {
	for i, v := range vals {
		if i > 0 && i%poll.Interval == 0 {
			p.Poll()
		}
		dst[i] = T(v.n)
	}
}

func (r *RealmPart) spliceBoxed(o *Object, start, del int, items []Value) {
	n, k := o.elemsLen, len(items)
	newLen := n - del + k
	o.ownElems()
	elems := o.valueElems()
	// Stage long edits in separate storage so a poll cannot interrupt an in-place move.
	if newLen > cap(elems) || (del != k && n-start-del > poll.Interval) || k > poll.Interval {
		room := cap(elems)
		if newLen > room {
			room += room / 4
		}
		if ElemsStorageOversized(newLen, room) {
			room = max(2*newLen, MinElems)
		}
		grown := poll.MakeSliceCap[Value](&r.Poller, newLen, valueRoom(newLen, max(newLen, room)))
		Copy(&r.Poller, grown[:start], elems[:start])
		Copy(&r.Poller, grown[start+k:], elems[start+del:n])
		Copy(&r.Poller, grown[start:start+k], items)
		o.setElems(grown)
		o.leaveElems(elems)
	} else {
		elems = elems[:max(n, newLen)]
		if del != k {
			copy(elems[start+k:], elems[start+del:n])
		}
		copy(elems[start:], items)
		// The storage that the elements keep still holds the values past the new length.
		if tail := elems[newLen:]; len(tail) == 1 {
			clearLeft(&tail[0])
		} else {
			Clear(&r.Poller, tail)
		}
		o.elemsLen = newLen
	}
	o.length = uint32(newLen)
	if o.elemsOversized() {
		r.reallocElems(o)
	}
}

// RealmReserveElementsForIteration gives dst room to collect the elements of src, unless the elements
// of dst are packed.
func RealmReserveElementsForIteration(r *RealmPart, dst, src *Object) {
	if dst.isPacked() {
		// Appending grows the numeric storage or unpacks it according to the values read.
		return
	}
	// The elements cannot use room past MaxValueSliceLen.
	if n := valueRoom(ObjectElemCount(dst), ObjectElemCount(dst)+ObjectElemCount(src)) - ObjectElemCount(dst); n > 0 {
		dst.reserveElems(n)
	}
}

// RealmAppendElementsOf is quiet.Context.AppendElementsOf.
func RealmAppendElementsOf(r *RealmPart, dst *Object, n int64, src *Object) bool {
	if !ObjectElemsResizable(dst) || int64(dst.length) != n || dst.shape != r.shapes.array {
		return false
	}
	if src.isPackedInts() && src.elemsComplete() {
		ints := src.int32Elems()
		total, ok := checkedArrayLength(n, len(ints))
		if !ok {
			return false
		}
		if len(ints) == 0 {
			return true
		}
		dst.touchProtoElems()
		if dst.isPackedInts() {
			dst.setInt32Elems(appendSlice(&r.Poller, dst.int32Elems(), ints))
			dst.length = total
			return true
		}
		if dst.isPackedNums() {
			dst.ownNums()
			dst.setFloat64Elems(appendIntsToNums(&r.Poller, dst.float64Elems(), ints))
			dst.length = total
			return true
		}
		if dst.flags == 0 && dst.pinned&sharedElems == 0 {
			if n == 0 {
				dst.packInts(appendSlice(&r.Poller, nil, ints))
				dst.length = total
				return true
			}
			elems := dst.valueElems()
			switch classifyItems(&r.Poller, elems) {
			case itemsInts:
				if int(total) >= packedIntThreshold {
					packed := poll.MakeSlice[int32](&r.Poller, int(total))
					writeInts(&r.Poller, packed, elems)
					Copy(&r.Poller, packed[len(elems):], ints)
					dst.packInts(packed)
					dst.length = total
					return true
				}
				packed := newPackedNums(&r.Poller, int(total))
				writeNums(&r.Poller, packed, elems)
				widenInts(&r.Poller, packed[len(elems):], ints)
				dst.packNums(packed)
				dst.length = total
				return true
			case itemsNums:
				packed := newPackedNums(&r.Poller, int(total))
				writeNums(&r.Poller, packed, elems)
				widenInts(&r.Poller, packed[len(elems):], ints)
				dst.packNums(packed)
				dst.length = total
				return true
			}
		}
		if int64(total) > maxDenseValueSliceLen.Load() {
			return false
		}
		old := dst.valueElems()
		oldLen := len(old)
		reallocated := int(total) > cap(old) || dst.pinned&sharedElems != 0
		var elems []Value
		if reallocated {
			room := valueRoom(int(total), max(cap(old)+cap(old)/4, MinElems))
			elems = poll.MakeSliceCap[Value](&r.Poller, int(total), room)
			Copy(&r.Poller, elems, old)
		} else {
			elems = old[:int(total)]
		}
		boxInts(&r.Poller, elems[oldLen:], ints)
		dst.setElems(elems)
		if reallocated {
			dst.leaveElems(old)
		}
		dst.length = total
		return true
	}
	if src.isPackedNums() && src.elemsComplete() {
		nums := src.float64Elems()
		total, ok := checkedArrayLength(n, len(nums))
		if !ok {
			return false
		}
		if len(nums) == 0 {
			return true
		}
		dst.touchProtoElems()
		if dst.isPackedInts() {
			dst.widenIntsToNums()
		}
		if dst.isPackedNums() {
			dst.ownNums()
			dst.setFloat64Elems(appendSlice(&r.Poller, dst.float64Elems(), nums))
			dst.length = total
			return true
		}
		if dst.flags == 0 && dst.pinned&sharedElems == 0 {
			if n == 0 {
				dst.packNums(appendSlice(&r.Poller, nil, nums))
				dst.length = total
				return true
			}
			elems := dst.valueElems()
			if allNumeric(&r.Poller, elems) {
				packed := newPackedNums(&r.Poller, int(total))
				writeNums(&r.Poller, packed, elems)
				Copy(&r.Poller, packed[len(elems):], nums)
				dst.packNums(packed)
				dst.length = total
				return true
			}
		}
		if int64(total) > maxDenseValueSliceLen.Load() {
			return false
		}
		old := dst.valueElems()
		oldLen := len(old)
		reallocated := int(total) > cap(old) || dst.pinned&sharedElems != 0
		var elems []Value
		if reallocated {
			room := valueRoom(int(total), max(cap(old)+cap(old)/4, MinElems))
			elems = poll.MakeSliceCap[Value](&r.Poller, int(total), room)
			Copy(&r.Poller, elems, old)
		} else {
			elems = old[:int(total)]
		}
		boxNums(&r.Poller, elems[oldLen:], nums)
		dst.setElems(elems)
		if reallocated {
			dst.leaveElems(old)
		}
		dst.length = total
		return true
	}
	if !src.elemsComplete() || src.isPacked() {
		return false
	}
	elems := src.valueElems()
	if hasHole(&r.Poller, elems) {
		return false
	}
	total, ok := checkedArrayLength(n, len(elems))
	if !ok {
		return false
	}
	if len(elems) == 0 {
		return true
	}
	dst.touchProtoElems()
	if dst.isPacked() && dst.appendNumericValues(&r.Poller, elems) {
		dst.length = total
		return true
	}
	if int64(total) > maxDenseValueSliceLen.Load() {
		return false
	}
	dst.ensureUnpacked()
	old := dst.valueElems()
	dst.ownTail().setValueElems(appendValues(&r.Poller, old, elems))
	if dst.elemsCap != cap(old) {
		dst.leaveElems(old)
	}
	dst.length = total
	return true
}

// RealmSkipHoles is quiet.Context.SkipHoles.
func RealmSkipHoles(r *RealmPart, o *Object, i, end int64) int64 {
	if i < 0 || i >= end || i > MaxArrayIndex {
		return i
	}
	if end > MaxArrayIndex+1 {
		end = MaxArrayIndex + 1
	}
	if o.isPacked() {
		if i < int64(o.elemsLen) {
			return i
		}
	} else if i < int64(o.elemsLen) && !o.valueElems()[i].IsHole() {
		return i
	}
	// The callers check for an interruption only at some of the elements, which holes may separate,
	// and the prototype chain can be long.
	if r.interruptFlag.Load() {
		r.Poll()
	}
	if !ObjectHolesAreAbsent(o) {
		return i
	}
	if o.flags&objSparse != 0 {
		// The elements are looked at only up to the next index in the shape, so that a walk over
		// those indices looks at each element once.
		idxs := r.sparseIndices.list(o)
		if p, _ := slices.BinarySearch(idxs, uint32(i)); p < len(idxs) {
			end = min(end, int64(idxs[p]))
		}
	}
	if o.isPacked() {
		return end
	}
	elems := o.valueElems()
	j, n := end, min(end, int64(len(elems)))
	if stop := i + poll.Interval; n > stop {
		// The caller continues from there.
		j, n = stop, stop
	}
	for k := i; k < n; k++ {
		if !elems[k].IsHole() {
			return k
		}
	}
	return j
}

// RealmSkipHolesBackward is quiet.Context.SkipHolesBackward.
func RealmSkipHolesBackward(r *RealmPart, o *Object, i, end int64) int64 {
	if i <= end || i < 0 || i > MaxArrayIndex {
		return i
	}
	if o.isPacked() {
		if i < int64(o.elemsLen) {
			return i
		}
	} else if i < int64(o.elemsLen) && !o.valueElems()[i].IsHole() {
		return i
	}
	// See [RealmSkipHoles].
	if r.interruptFlag.Load() {
		r.Poll()
	}
	if !ObjectHolesAreAbsent(o) {
		return i
	}
	if o.flags&objSparse != 0 {
		// The elements are looked at only down to the next index in the shape, as in [RealmSkipHoles].
		idxs := r.sparseIndices.list(o)
		p, found := slices.BinarySearch(idxs, uint32(i))
		if found {
			p++
		}
		if p > 0 {
			end = max(end, int64(idxs[p-1]))
		}
	}
	if o.isPacked() {
		return max(end, int64(o.elemsLen)-1)
	}
	elems := o.valueElems()
	k := min(i, int64(len(elems))-1)
	j := max(end, k-poll.Interval, -1)
	for ; k > j; k-- {
		if !elems[k].IsHole() {
			return k
		}
	}
	return j
}
