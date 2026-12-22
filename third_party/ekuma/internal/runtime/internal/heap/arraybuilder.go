// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"math"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// ArrayBuilder collects the elements of a new array. It must not be copied after the first append.
type ArrayBuilder struct {
	realm *RealmPart
	room  int
	// kind tells which of ints, nums and vals holds the elements.
	kind itemsStorage
	// noPromote reports that b keeps its kind of storage: it has seen an element incompatible
	// with a narrower storage (a non-number for itemsBoxed, or a non-int32 number for
	// itemsNums), or it has taken []float64 elements that are presumed not to be all int32.
	noPromote bool
	// A map that converts an existing prefix uses private storage for
	// the rest of the operation. Only stable representations share blocks.
	converted bool
	// filterPos counts input positions through the last accepted element, or zero outside filter.
	filterPos uint32
	ints      []int32
	nums      []float64
	vals      []Value
}

// growPackedCap returns the capacity for newly promoted packed numeric storage of n elements.
func growPackedCap(n int) int {
	return packedCapacity(n, n+1)
}

// RealmNewArrayBuilder returns a builder for an array of approximately n elements.
func RealmNewArrayBuilder(r *RealmPart, n int) ArrayBuilder {
	b := ArrayBuilder{
		realm: r,
		room:  min(n, denseSliceLimit()),
	}
	// The elements of a long array of numbers end up packed, so they are collected unboxed.
	if n >= packedIntThreshold {
		b.kind = itemsInts
	}
	return b
}

// SmallAddressSpace reports whether allocations must fit in a 32-bit address space.
const SmallAddressSpace = strconv.IntSize == 32 || runtime.GOARCH == "wasm"

// Use the same physical limit for both packed formats so any int32 array can
// widen to float64 and two []Value buffers fit comfortably within a 32-bit address space.
func denseSliceLimit() int {
	if SmallAddressSpace {
		return 1 << 25
	}
	return min(math.MaxInt, MaxArrayIndex+1)
}

var maxDenseValueSliceLen atomic.Int64

func init() {
	maxDenseValueSliceLen.Store(int64(denseSliceLimit()))
}

// MaxValueSliceLen returns the active maximum length for dense []Value slices.
func MaxValueSliceLen() int64 {
	return maxDenseValueSliceLen.Load()
}

// ListLimit returns the maximum length for a slice of T within the active address-space budget.
func ListLimit[T any]() int64 {
	limit := MaxValueSliceLen()
	if SmallAddressSpace {
		var item T
		size := int64(unsafe.Sizeof(item))
		if size == 0 {
			return limit
		}
		// Round up to an eight-byte boundary even on targets with four-byte alignment.
		size = (size + 7) &^ 7
		limit = min(limit, math.MaxInt32/size)
	}
	return limit
}

// MaxCollectionEntries returns the maximum number of live entries in a keyed collection.
func MaxCollectionEntries() int {
	const maxEntries = 1 << 24
	return int(min(int64(maxEntries), MaxValueSliceLen()))
}

// MakeValues allocates a []Value slice of length n if 0 <= n <= MaxValueSliceLen.
func MakeValues(n int64) ([]Value, bool) {
	if n < 0 || n > maxDenseValueSliceLen.Load() {
		return nil, false
	}
	if n == 0 {
		return nil, true
	}
	return make([]Value, int(n)), true
}

// MakeValuesCap allocates a zero-length []Value slice with capacity n if 0 <= n <= MaxValueSliceLen.
func MakeValuesCap(n int64) ([]Value, bool) {
	if n < 0 || n > maxDenseValueSliceLen.Load() {
		return nil, false
	}
	if n == 0 {
		return nil, true
	}
	return make([]Value, 0, int(n)), true
}

// SetMaxValueSliceLen overrides the active maximum length for dense []Value slices and returns the
// previous value. It is intended for testing 32-bit slice length limits on 64-bit platforms.
func SetMaxValueSliceLen(n int64) int64 {
	return maxDenseValueSliceLen.Swap(n)
}

// AppendValue appends v to s without exceeding MaxValueSliceLen.
// It reports false and leaves s unchanged when s is already at the limit.
func AppendValue(p poll.Poller, s []Value, v Value) ([]Value, bool) {
	if len(s) < cap(s) {
		return append(s, v), true
	}
	return appendValueSlow(p, s, v)
}

//go:noinline
func appendValueSlow(p poll.Poller, s []Value, v Value) ([]Value, bool) {
	limit := maxDenseValueSliceLen.Load()
	n := len(s)
	if int64(n) >= limit {
		return s, false
	}
	c := int64(cap(s))
	var newCap int64
	if c == 0 {
		newCap = 8
	} else if c < 256 {
		newCap = c * 2
	} else {
		newCap = c + c/4
	}
	if newCap < int64(n)+1 {
		newCap = int64(n) + 1
	}
	if newCap > limit {
		newCap = limit
	}
	grown := poll.MakeSliceCap[Value](p, n+1, int(newCap))
	poll.Copy(p, grown, s)
	grown[n] = v
	return grown, true
}

// Append adds v after the elements of b. It reports false if the elements would exceed the storage limit.
func (b *ArrayBuilder) Append(v Value) bool {
	// vals has room only while it holds the elements.
	if vals := b.vals; len(vals) < cap(vals) {
		b.vals = append(vals, v)
		return true
	}
	return b.append(v)
}

// AppendFiltered is [ArrayBuilder.Append] for a value selected at array index i.
func (b *ArrayBuilder) AppendFiltered(v Value, i uint32) bool {
	b.filterPos = i + 1
	return b.Append(v)
}

// append is Append when vals has no room.
//
//go:noinline
func (b *ArrayBuilder) append(v Value) bool {
	// ints and nums have room only while they hold the elements.
	if v.o == numberObject {
		if n := len(b.ints); n < cap(b.ints) {
			if iv, ok := isInt32Val(v.n); ok {
				b.ints = b.ints[:n+1]
				b.ints[n] = iv
				return true
			}
		} else if n := len(b.nums); n < cap(b.nums) {
			b.nums = b.nums[:n+1]
			b.nums[n] = v.n
			return true
		}
	}
	return b.appendSlow(v)
}

// appendSlow is append when neither ints nor nums has room for v.
//
//go:noinline
func (b *ArrayBuilder) appendSlow(v Value) bool {
	if max(len(b.ints), len(b.nums), len(b.vals)) >= denseSliceLimit() {
		return false
	}
	p := &b.realm.Poller
	if b.kind == itemsInts {
		if v.o == numberObject {
			if iv, ok := isInt32Val(v.n); ok {
				if cap(b.ints) == 0 {
					b.ints = builderInts.allocate(b, 0, b.initialRoom())
				} else if len(b.ints) >= packedGrowthThreshold {
					return b.appendInts([]int32{iv})
				}
				b.ints = append(b.ints, iv)
				return true
			}
			b.converted = len(b.ints) != 0
			nums := builderNums.allocate(b, len(b.ints), b.growCap(cap(b.ints), len(b.ints)+1))
			widenInts(p, nums, b.ints)
			b.nums = append(nums, v.n)
			b.ints = nil
			b.kind = itemsNums
			b.noPromote = true
			return true
		}
		limit := maxDenseValueSliceLen.Load()
		if int64(len(b.ints)) >= limit {
			return false
		}
		b.converted = len(b.ints) != 0
		vals := builderValues.allocate(b, len(b.ints), b.growValueCap(cap(b.ints), len(b.ints)+1, limit))
		boxInts(p, vals, b.ints)
		b.vals = append(vals, v)
		b.ints = nil
		b.kind = itemsBoxed
		b.noPromote = true
		return true
	}
	if b.kind == itemsNums {
		if v.o == numberObject {
			n := len(b.nums)
			if !b.noPromote && n >= packedIntThreshold {
				if iv, ok := isInt32Val(v.n); ok {
					if ints, ok := intsOf(p, b.nums, growPackedCap(n)); ok {
						b.ints = append(ints, iv)
						b.nums = nil
						b.kind = itemsInts
						return true
					}
				}
				b.noPromote = true
			}
			if n >= packedGrowthThreshold {
				return b.appendNums([]float64{v.n})
			}
			b.nums = append(b.nums, v.n)
			return true
		}
		limit := maxDenseValueSliceLen.Load()
		if int64(len(b.nums)) >= limit {
			return false
		}
		b.converted = true
		vals := poll.MakeSliceCap[Value](p, len(b.nums), b.growValueCap(cap(b.nums), len(b.nums)+1, limit))
		boxNums(p, vals, b.nums)
		b.vals = append(vals, v)
		b.nums = nil
		b.kind = itemsBoxed
		b.noPromote = true
		return true
	}
	if v.o != numberObject {
		b.noPromote = true
	} else if !b.noPromote && len(b.vals) >= packElemsThreshold {
		n := len(b.vals)
		switch classifyItems(p, b.vals) {
		case itemsBoxed:
			b.noPromote = true
		case itemsInts:
			if iv, ok := isInt32Val(v.n); ok {
				if n >= packedIntThreshold {
					ints := poll.MakeSliceCap[int32](p, n, growPackedCap(n))
					writeInts(p, ints, b.vals)
					b.ints = append(ints, iv)
					b.vals = nil
					b.kind = itemsInts
					return true
				}
			} else {
				b.noPromote = true
			}
			nums := poll.MakeSliceCap[float64](p, n, growPackedCap(n))
			writeNums(p, nums, b.vals)
			b.nums = append(nums, v.n)
			b.vals = nil
			b.kind = itemsNums
			return true
		case itemsNums:
			nums := poll.MakeSliceCap[float64](p, n, growPackedCap(n))
			writeNums(p, nums, b.vals)
			b.nums = append(nums, v.n)
			b.vals = nil
			b.kind = itemsNums
			b.noPromote = true
			return true
		}
	}
	limit := maxDenseValueSliceLen.Load()
	n := len(b.vals)
	if int64(n) >= limit {
		return false
	}
	if cap(b.vals) == 0 {
		room := b.initialRoom()
		if int64(room) > limit {
			room = int(limit)
		}
		if room < 1 {
			room = 1
		}
		b.vals = poll.MakeSliceCap[Value](p, 0, room)
	} else if n == cap(b.vals) {
		b.vals = builderValues.grow(b, b.vals, b.growValueCap(n, n+1, limit))
	}
	b.vals = append(b.vals, v)
	return true
}

// Only a successful growth supplies a reusable block. The hint avoids
// initializing a pool for maps that hit a hole, change type or throw.
// A GC or another goroutine can still leave the pool empty.
type mapBlock[T any] struct {
	available atomic.Bool
	blocks    sync.Pool
}

func (m *mapBlock[T]) take(capacity int) []T {
	if !m.available.Swap(false) {
		return nil
	}
	slot, _ := m.blocks.Get().(*[]T)
	if slot == nil {
		return nil
	}
	// The header can be reused independently of the backing array.
	block := *slot
	*slot = nil
	m.blocks.Put(slot)
	if cap(block) < capacity {
		return nil
	}
	return block[:0:capacity]
}

func (m *mapBlock[T]) put(block []T) {
	slot, _ := m.blocks.Get().(*[]T)
	if slot == nil {
		slot = new([]T)
	}
	*slot = block[:0]
	m.blocks.Put(slot)
	m.available.Store(true)
}

type builderBlockPool[T int32 | float64 | Value] struct {
	filter               sync.Pool
	small, medium, large mapBlock[T]
}

var (
	builderInts   builderBlockPool[int32]
	builderNums   builderBlockPool[float64]
	builderValues builderBlockPool[Value]
)

// Only intermediate storage up to one MiB is eligible. Separate size
// classes keep alternating input lengths from displacing each other.
func (p *builderBlockPool[T]) mapSlot(b *ArrayBuilder, capacity int) *mapBlock[T] {
	if b.filterPos != 0 || b.converted || capacity >= b.room {
		return nil
	}
	var zero T
	size := int(unsafe.Sizeof(zero))
	switch {
	case capacity <= (64<<10)/size:
		return &p.small
	case capacity <= (256<<10)/size:
		return &p.medium
	case capacity <= (1<<20)/size:
		return &p.large
	}
	return nil
}

func (p *builderBlockPool[T]) allocate(b *ArrayBuilder, n, capacity int) []T {
	if b.room > MaxPresizedElems {
		if slot := p.mapSlot(b, capacity); slot != nil {
			if block := slot.take(capacity); block != nil {
				return block[:n]
			}
		} else if b.filterPos != 0 && capacity == MaxPresizedElems {
			if block, ok := p.filter.Get().(*[MaxPresizedElems]T); ok {
				return block[:n]
			}
		}
	}
	return poll.MakeSliceCap[T](b.realm, n, capacity)
}

func (p *builderBlockPool[T]) grow(b *ArrayBuilder, src []T, capacity int) []T {
	dst := p.allocate(b, len(src), capacity)
	Copy(&b.realm.Poller, dst, src)
	if b.room <= MaxPresizedElems || cap(src) == 0 || cap(src) >= b.room {
		return dst
	}
	if slot := p.mapSlot(b, cap(src)); slot != nil {
		poll.Clear(b.realm, src)
		slot.put(src)
	} else if b.filterPos != 0 && cap(src) == MaxPresizedElems {
		poll.Clear(b.realm, src)
		p.filter.Put((*[MaxPresizedElems]T)(src[:cap(src)]))
	}
	return dst
}

const mapGrowthFactor = 16

// Work backwards from the dense length so the last growth has room
// for the full result. Four divisions bring even a 2^32-element hint
// down to MaxPresizedElems.
func mapRoom(room, limit int) int {
	for range 4 {
		if room <= limit {
			break
		}
		room = (room-1)/mapGrowthFactor + 1
	}
	return room
}

func (b *ArrayBuilder) initialRoom() int {
	if b.room > MaxPresizedElems && b.filterPos == 0 {
		return mapRoom(b.room, MaxPresizedElems)
	}
	return min(b.room, MaxPresizedElems)
}

func (b *ArrayBuilder) growCap(curCap, need int) int {
	if need <= curCap {
		return curCap
	}
	grown := packedCapacity(curCap, need)
	if curCap == 0 {
		return max(grown, b.initialRoom())
	}
	if b.room <= MaxPresizedElems || curCap >= b.room {
		return max(grown, b.room)
	}
	if b.filterPos == 0 {
		return max(need, mapRoom(b.room, mapGrowthFactor*curCap))
	}

	// The preceding positions yielded curCap matches. Reestimate at
	// each growth and leave room for at most the remaining input.
	seen := uint64(b.filterPos - 1)
	if seen < uint64(curCap) || seen >= uint64(b.room) {
		return grown
	}
	// The array length and position fit in 32 bits. Round up so that a
	// steady match rate fills the result without an extra growth.
	estimate := (uint64(b.room)*uint64(curCap) + seen - 1) / seen
	upper := uint64(b.room) - seen + uint64(curCap)
	return max(need, int(min(upper, 4*uint64(curCap), max(estimate, uint64(grown)))))
}

func packedCapacity(room, need int) int {
	return min(denseSliceLimit(), max(need, min(2*room, MaxPresizedElems), room+room/4))
}

func (b *ArrayBuilder) growValueCap(curCap, need int, limit int64) int {
	if curCap == 0 {
		need = max(need, 8)
	}
	return int(min(int64(b.growCap(curCap, need)), limit))
}

// AppendElementsOf appends all elements of src to b when src is an array with an own data
// property at every index below its length. It reports false and leaves b unchanged otherwise.
func (b *ArrayBuilder) AppendElementsOf(src *Object) bool {
	if src == nil || !src.elemsComplete() {
		return false
	}
	if ObjectElemCount(src) > denseSliceLimit()-max(len(b.ints), len(b.nums), len(b.vals)) {
		return false
	}
	p := &b.realm.Poller
	if src.isPackedInts() {
		ints := src.int32Elems()
		if len(ints) == 0 {
			return true
		}
		return b.appendInts(ints)
	}
	if src.isPackedNums() {
		nums := src.float64Elems()
		if len(nums) == 0 {
			return true
		}
		return b.appendNums(nums)
	}
	elems := src.valueElems()
	if hasHole(p, elems) {
		return false
	}
	if len(elems) == 0 {
		return true
	}
	return b.appendValues(elems)
}

func (b *ArrayBuilder) appendInts(src []int32) bool {
	p := &b.realm.Poller
	switch b.kind {
	case itemsInts:
		n := len(b.ints)
		newLen := n + len(src)
		if newLen > cap(b.ints) {
			b.ints = builderInts.grow(b, b.ints, b.growCap(cap(b.ints), newLen))[:newLen]
		} else {
			b.ints = b.ints[:newLen]
		}
		Copy(p, b.ints[n:], src)
		return true
	case itemsNums:
		if cap(b.nums) == 0 {
			b.nums = poll.MakeSliceCap[float64](p, len(src), max(len(src), b.initialRoom()))
			widenInts(p, b.nums, src)
			return true
		}
		b.nums = appendIntsToNums(p, b.nums, src)
		return true
	}
	if !b.noPromote && len(b.vals)+len(src) > packElemsThreshold {
		total := len(b.vals) + len(src)
		switch classifyItems(p, b.vals) {
		case itemsBoxed:
			b.noPromote = true
		case itemsInts:
			if total >= packedIntThreshold {
				ints := poll.MakeSliceCap[int32](p, total, b.growCap(cap(b.vals), total))
				writeInts(p, ints, b.vals)
				Copy(p, ints[len(b.vals):], src)
				b.ints = ints
				b.vals = nil
				b.kind = itemsInts
				return true
			}
			nums := poll.MakeSliceCap[float64](p, total, b.growCap(cap(b.vals), total))
			writeNums(p, nums, b.vals)
			widenInts(p, nums[len(b.vals):], src)
			b.nums = nums
			b.vals = nil
			b.kind = itemsNums
			return true
		case itemsNums:
			nums := poll.MakeSliceCap[float64](p, total, b.growCap(cap(b.vals), total))
			writeNums(p, nums, b.vals)
			widenInts(p, nums[len(b.vals):], src)
			b.nums = nums
			b.vals = nil
			b.kind = itemsNums
			b.noPromote = true
			return true
		}
	}
	n := len(b.vals)
	limit := maxDenseValueSliceLen.Load()
	if int64(n)+int64(len(src)) > limit {
		return false
	}
	newLen := n + len(src)
	if newLen > cap(b.vals) {
		grown := poll.MakeSliceCap[Value](p, newLen, b.growValueCap(cap(b.vals), newLen, limit))
		Copy(p, grown, b.vals)
		b.vals = grown
	} else {
		b.vals = b.vals[:newLen]
	}
	boxInts(p, b.vals[n:], src)
	return true
}

func (b *ArrayBuilder) appendNums(src []float64) bool {
	p := &b.realm.Poller
	switch b.kind {
	case itemsInts:
		n := len(b.ints)
		newLen := n + len(src)
		nums := poll.MakeSliceCap[float64](p, newLen, b.growCap(cap(b.ints), newLen))
		widenInts(p, nums, b.ints)
		Copy(p, nums[n:], src)
		b.nums = nums
		b.ints = nil
		b.kind = itemsNums
		b.noPromote = true
		return true
	case itemsNums:
		if len(src) >= packedIntThreshold {
			b.noPromote = true
		}
		n := len(b.nums)
		newLen := n + len(src)
		if newLen > cap(b.nums) {
			b.nums = builderNums.grow(b, b.nums, b.growCap(cap(b.nums), newLen))[:newLen]
		} else {
			b.nums = b.nums[:newLen]
		}
		Copy(p, b.nums[n:], src)
		return true
	}
	if !b.noPromote && len(b.vals)+len(src) > packElemsThreshold {
		if allNumeric(p, b.vals) {
			total := len(b.vals) + len(src)
			nums := poll.MakeSliceCap[float64](p, total, b.growCap(cap(b.vals), total))
			writeNums(p, nums, b.vals)
			Copy(p, nums[len(b.vals):], src)
			b.nums = nums
			b.vals = nil
			b.kind = itemsNums
			if len(src) >= packedIntThreshold {
				b.noPromote = true
			}
			return true
		}
		b.noPromote = true
	}
	n := len(b.vals)
	limit := maxDenseValueSliceLen.Load()
	if int64(n)+int64(len(src)) > limit {
		return false
	}
	newLen := n + len(src)
	if newLen > cap(b.vals) {
		grown := poll.MakeSliceCap[Value](p, newLen, b.growValueCap(cap(b.vals), newLen, limit))
		Copy(p, grown, b.vals)
		b.vals = grown
	} else {
		b.vals = b.vals[:newLen]
	}
	boxNums(p, b.vals[n:], src)
	return true
}

func (b *ArrayBuilder) appendValues(src []Value) bool {
	p := &b.realm.Poller
	switch b.kind {
	case itemsInts:
		n := len(b.ints)
		newLen := n + len(src)
		switch classifyItems(p, src) {
		case itemsInts:
			if newLen > cap(b.ints) {
				grown := poll.MakeSliceCap[int32](p, newLen, b.growCap(cap(b.ints), newLen))
				Copy(p, grown, b.ints)
				b.ints = grown
			} else {
				b.ints = b.ints[:newLen]
			}
			writeInts(p, b.ints[n:], src)
		case itemsNums:
			nums := poll.MakeSliceCap[float64](p, newLen, b.growCap(cap(b.ints), newLen))
			widenInts(p, nums, b.ints)
			writeNums(p, nums[n:], src)
			b.nums = nums
			b.ints = nil
			b.kind = itemsNums
			b.noPromote = true
		default:
			limit := maxDenseValueSliceLen.Load()
			if int64(n)+int64(len(src)) > limit {
				return false
			}
			vals := poll.MakeSliceCap[Value](p, newLen, b.growValueCap(cap(b.ints), newLen, limit))
			boxInts(p, vals, b.ints)
			Copy(p, vals[n:], src)
			b.vals = vals
			b.ints = nil
			b.kind = itemsBoxed
			b.noPromote = true
		}
		return true
	case itemsNums:
		n := len(b.nums)
		newLen := n + len(src)
		if !b.noPromote {
			switch classifyItems(p, src) {
			case itemsInts:
				if newLen > cap(b.nums) {
					grown := poll.MakeSliceCap[float64](p, newLen, b.growCap(cap(b.nums), newLen))
					Copy(p, grown, b.nums)
					b.nums = grown
				} else {
					b.nums = b.nums[:newLen]
				}
				writeNums(p, b.nums[n:], src)
				return true
			case itemsNums:
				b.noPromote = true
				if newLen > cap(b.nums) {
					grown := poll.MakeSliceCap[float64](p, newLen, b.growCap(cap(b.nums), newLen))
					Copy(p, grown, b.nums)
					b.nums = grown
				} else {
					b.nums = b.nums[:newLen]
				}
				writeNums(p, b.nums[n:], src)
				return true
			}
		} else if allNumeric(p, src) {
			if newLen > cap(b.nums) {
				grown := poll.MakeSliceCap[float64](p, newLen, b.growCap(cap(b.nums), newLen))
				Copy(p, grown, b.nums)
				b.nums = grown
			} else {
				b.nums = b.nums[:newLen]
			}
			writeNums(p, b.nums[n:], src)
			return true
		}
		limit := maxDenseValueSliceLen.Load()
		if int64(n)+int64(len(src)) > limit {
			return false
		}
		vals := poll.MakeSliceCap[Value](p, newLen, b.growValueCap(cap(b.nums), newLen, limit))
		boxNums(p, vals, b.nums)
		Copy(p, vals[n:], src)
		b.vals = vals
		b.nums = nil
		b.kind = itemsBoxed
		b.noPromote = true
		return true
	}
	if !b.noPromote && len(b.vals)+len(src) > packElemsThreshold {
		srcKind := classifyItems(p, src)
		if srcKind == itemsBoxed {
			b.noPromote = true
		} else {
			dstKind := classifyItems(p, b.vals)
			if dstKind == itemsBoxed {
				b.noPromote = true
			} else {
				total := len(b.vals) + len(src)
				if dstKind == itemsInts && srcKind == itemsInts && total >= packedIntThreshold {
					ints := poll.MakeSliceCap[int32](p, total, b.growCap(cap(b.vals), total))
					writeInts(p, ints, b.vals)
					writeInts(p, ints[len(b.vals):], src)
					b.ints = ints
					b.vals = nil
					b.kind = itemsInts
					return true
				}
				nums := poll.MakeSliceCap[float64](p, total, b.growCap(cap(b.vals), total))
				writeNums(p, nums, b.vals)
				writeNums(p, nums[len(b.vals):], src)
				b.nums = nums
				b.vals = nil
				b.kind = itemsNums
				if dstKind == itemsNums || srcKind == itemsNums {
					b.noPromote = true
				}
				return true
			}
		}
	}
	n := len(b.vals)
	limit := maxDenseValueSliceLen.Load()
	if int64(n)+int64(len(src)) > limit {
		return false
	}
	newLen := n + len(src)
	if newLen > cap(b.vals) {
		grown := poll.MakeSliceCap[Value](p, newLen, b.growValueCap(cap(b.vals), newLen, limit))
		Copy(p, grown, b.vals)
		b.vals = grown
	} else {
		b.vals = b.vals[:newLen]
	}
	Copy(p, b.vals[n:], src)
	return true
}

// Array returns a new array of the length n whose first elements are the elements of b, which
// must not be used afterwards. n must not be less than the number of the elements.
func (b *ArrayBuilder) Array(n uint32) *Object {
	r := b.realm
	p := &r.Poller
	switch b.kind {
	case itemsInts:
		ints := b.ints
		if len(ints) <= packElemsThreshold && int64(len(ints)) <= maxDenseValueSliceLen.Load() {
			if len(ints) <= MaxInlineObjectValues && uint32(len(ints)) == n {
				a := r.NewArrayWithRoom(len(ints), 0)
				boxInts(p, a.valueElems(), ints)
				return a
			}
			vals := poll.MakeSlice[Value](p, len(ints))
			boxInts(p, vals, ints)
			return RealmNewArrayOfLength(r, vals, n)
		}
		if keptRoom(len(ints), cap(ints)) < cap(ints) {
			ints = appendSlice(p, nil, ints)
		}
		a := r.newPackedIntArray(ints)
		a.length = n
		return a
	case itemsNums:
		nums := b.nums
		if len(nums) <= packElemsThreshold && int64(len(nums)) <= maxDenseValueSliceLen.Load() {
			if len(nums) <= MaxInlineObjectValues && uint32(len(nums)) == n {
				a := r.NewArrayWithRoom(len(nums), 0)
				boxNums(p, a.valueElems(), nums)
				return a
			}
			vals := poll.MakeSlice[Value](p, len(nums))
			boxNums(p, vals, nums)
			return RealmNewArrayOfLength(r, vals, n)
		}
		if !b.noPromote && len(nums) >= packedIntThreshold {
			if ints, ok := intsOf(p, nums, len(nums)); ok {
				a := r.newPackedIntArray(ints)
				a.length = n
				return a
			}
		}
		if keptRoom(len(nums), cap(nums)) < cap(nums) {
			nums = appendSlice(p, nil, nums)
		}
		a := r.newPackedNumArray(nums)
		a.length = n
		return a
	}
	if b.noPromote && int64(len(b.vals)) == int64(n) {
		vals := b.vals
		if keptRoom(len(vals), cap(vals)) < cap(vals) {
			fitted := poll.MakeSlice[Value](p, len(vals))
			Copy(p, fitted, vals)
			vals = fitted
		}
		return newArray(r.shapes.array, vals)
	}
	return RealmNewArrayOfLength(r, b.vals, n)
}

// ArrayWithRoom is Array for an array to which elements are added later. Its storage has room for
// them unless b has few elements for its room.
func (b *ArrayBuilder) ArrayWithRoom(n uint32) *Object {
	p := &b.realm.Poller
	vals := b.vals
	switch b.kind {
	case itemsInts:
		if int64(len(b.ints)) == int64(n) || int64(len(b.ints)) > maxDenseValueSliceLen.Load() {
			return b.Array(n)
		}
		room := keptRoom(len(b.ints), max(cap(b.ints), b.initialRoom()))
		vals = poll.MakeSliceCap[Value](p, len(b.ints), valueRoom(len(b.ints), room))
		boxInts(p, vals, b.ints)
	case itemsNums:
		if int64(len(b.nums)) == int64(n) || int64(len(b.nums)) > maxDenseValueSliceLen.Load() {
			return b.Array(n)
		}
		room := keptRoom(len(b.nums), max(cap(b.nums), b.initialRoom()))
		vals = poll.MakeSliceCap[Value](p, len(b.nums), valueRoom(len(b.nums), room))
		boxNums(p, vals, b.nums)
	default:
		if cap(vals) == 0 {
			vals = poll.MakeSliceCap[Value](p, 0, valueRoom(0, keptRoom(0, b.initialRoom())))
		}
	}
	return RealmNewArrayOfLength(b.realm, vals, n)
}
