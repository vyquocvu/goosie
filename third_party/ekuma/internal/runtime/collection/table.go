// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package collection implements the ordered tables of the keyed collections Map and Set.
package collection

import (
	"encoding/binary"
	"hash/maphash"
	"math"
	"math/big"
	"math/bits"
	"math/rand/v2"
	"slices"
	"sort"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// smallSize is the number of live entries up to which a table finds keys by a linear scan.
const smallSize = 4

// minDeleted is the number of deleted entries below which a table is never compacted.
const minDeleted = 8

// minShrinkEntries is the capacity up to which a table keeps the storage of its entries however
// few entries remain.
const minShrinkEntries = 64

// blockShift is the base-2 logarithm of blockSize.
const blockShift = 7

// blockSize is the number of entries of a block. A table that has room for at most blockSize
// entries keeps them in a single slice.
const blockSize = 1 << blockShift

// minSlots is the smallest number of slots of an indexed table.
const minSlots = 32

// At most 2^25 eight-byte slots keep the index within 256 MiB even on 32-bit systems and Wasm.
// The limit is a multiple of blockSize so rounding up to whole blocks cannot exceed it.
const (
	maxEntries = 1 << 24
	maxSlots   = 2 * maxEntries
)

// MaxEntries returns the maximum number of live entries in a Map or Set.
func MaxEntries() int {
	return heap.MaxCollectionEntries()
}

const (
	slotEmpty   int32 = 0
	slotDeleted int32 = -1
)

// Only medium strings use the Go map. Hashing a longer key needs interruption checks.
const mapKeyBytes = poll.Interval / 16

// shortKeyBytes is the largest string key hashed inline.
const shortKeyBytes = 16

// canonicalNaN is the key of every NaN.
const canonicalNaN = 0x7ff8000000000001

// The seeds of the hashes of keys, which differ from process to process.
var (
	seed         = maphash.MakeSeed()
	seed0, seed1 = rand.Uint64(), rand.Uint64() | 1
)

// Table is the list of entries of a Map or a Set, the [[MapData]] or [[SetData]] internal slot.
// Keys are compared with SameValueZero, and entries are kept in insertion order.
// The zero value is an empty table.
type Table struct {
	// small holds the entries while the table has room for at most blockSize of them, and
	// blocks from then on, when small is nil. The entries are in insertion order, including the
	// deleted ones that compaction has not removed yet. The storage after the entries is zero.
	small  []entry
	blocks []*[blockSize]entry

	// n is the number of entries, including the deleted ones.
	n int

	// live is the number of entries that are not deleted.
	live int

	// head is the number of leading entries that are all deleted.
	head int

	// indexed says that slots, strs and objs locate every live entry by its key. Only an
	// indexed table keeps its entries in blocks.
	indexed bool

	// A rebuild that can poll while hashing must publish its new index atomically.
	longKeys bool
	budget   heap.ComparisonBudget

	// slots is an open-addressing table of the entries whose keys are numbers, short or long
	// strings or BigInts, probed linearly from the hash of a key. Its length
	// is a power of two of at least twice the capacity of the storage of the entries. Live
	// entries store index+1; 0 is empty and -1 is deleted.
	slots []slot

	// strs maps medium strings to the indices of their entries by their contents, and objs
	// every other key by identity.
	strs map[wtf8.String]int32
	objs map[*heap.Object]int32

	// gen is the generation that cursors start in, or nil when no cursor was ever created.
	gen *generation

	// prevGen is the generation immediately preceding gen, held weakly so its removed slice
	// is reclaimed once no live cursor can traverse it.
	prevGen weak.Pointer[generation]
}

// deletedEntry is what a deleted entry becomes.
var deletedEntry = entry{
	key: heap.Hole,
}

var (
	undefinedKey = new(heap.Object)
	nullKey      = new(heap.Object)
	falseKey     = new(heap.Object)
	trueKey      = new(heap.Object)
)

// objKey returns the identity map key for a value that is neither a number, a string, nor a BigInt.
func objKey(k heap.Value) *heap.Object {
	if o := k.Object(); o != nil {
		return o
	}
	return objKeySlow(k)
}

func objKeySlow(k heap.Value) *heap.Object {
	if s := k.Symbol(); s != nil {
		return s
	}
	if k.IsUndefined() {
		return undefinedKey
	}
	if k.IsNull() {
		return nullKey
	}
	if k.IsBool() {
		if heap.ToBoolean(k) {
			return trueKey
		}
		return falseKey
	}
	if heap.ValidateExec {
		panic("collection: unexpected key kind")
	}
	return nil
}

type entry struct {
	key   heap.Value
	value heap.Value
}

// slot locates the entry at index-1, whose key has the hash hash. An empty slot has index 0
// ([slotEmpty]) and a deleted slot has index -1 ([slotDeleted]).
type slot struct {
	hash  uint32
	index int32
}

func (e *entry) deleted() bool {
	return e.key.IsHole()
}

// entryAt returns the entry at the index i of the storage small or blocks of a table.
func entryAt(small []entry, blocks []*[blockSize]entry, i int) *entry {
	if blocks == nil {
		return &small[i]
	}
	return &blocks[i>>blockShift][i&(blockSize-1)]
}

// at returns the entry at the index i.
func (t *Table) at(i int) *entry {
	return entryAt(t.small, t.blocks, i)
}

// capacity returns the number of entries that the storage has room for.
func (t *Table) capacity() int {
	if t.blocks == nil {
		return len(t.small)
	}
	return len(t.blocks) << blockShift
}

func (t *Table) nextCapacity() int {
	if t.blocks == nil && len(t.small) < blockSize {
		return min(max(4, 2*len(t.small)), blockSize)
	}
	return t.capacity() + blockSize
}

func (t *Table) grow(next int) {
	if next <= blockSize {
		t.resizeSmall(next)
		return
	}
	if t.blocks == nil {
		t.blocks = append(t.blocks, (*[blockSize]entry)(t.small))
		t.small = nil
	}
	t.blocks = append(t.blocks, new([blockSize]entry))
}

// resizeSmall moves the entries of a table without blocks to storage with room for n entries.
func (t *Table) resizeSmall(n int) {
	small := make([]entry, n)
	copy(small, t.small[:t.n])
	t.small = small
}

// resizeStorage replaces the entry storage without changing the entries. Only the
// blocks themselves can be shared with the old table until a rebuild succeeds.
func (t *Table) resizeStorage(poller poll.Poller, n int) {
	if n <= blockSize {
		if t.blocks != nil {
			t.small = t.blocks[0][:]
			t.blocks = nil
		}
		t.resizeSmall(n)
		return
	}
	blocks := make([]*[blockSize]entry, (n+blockSize-1)>>blockShift)
	first := copy(blocks, t.blocks)
	if t.small != nil {
		blocks[0] = new([blockSize]entry)
		copy(blocks[0][:], t.small)
		first = 1
	}
	const blocksPerPoll = poll.Interval / blockSize
	for i := first; i < len(blocks); i++ {
		if poller != nil && i%blocksPerPoll == blocksPerPoll-1 {
			poller.Poll()
		}
		blocks[i] = new([blockSize]entry)
	}
	t.small, t.blocks = nil, blocks
}

// generation is a period of the life of a table between two compactions.
// A cursor that was positioned in a generation that ended translates its position
// through the following generations.
type generation struct {
	// next is the generation that followed this one, or nil for the current one.
	next *generation

	// removed lists the positions of the deleted entries that the compaction ending this
	// generation removed, in increasing order.
	removed []int32

	// live is the number of entries surviving from this generation into next.
	live int32

	// cleared says that the generation ended because the table was cleared.
	cleared bool

	// observed says that at least one cursor has pointed directly to this generation.
	observed bool
}

// Cursor is a position in a table that stays valid across insertions, deletions,
// compactions and clearing, as the iteration over the list of entries in the specification does.
type Cursor struct {
	gen *generation
	pos int
}

// numberKey returns the map key of the number n: -0 is the same key as +0 and every NaN is one key.
func numberKey(n float64) uint64 {
	if n == 0 {
		return 0
	}
	if n != n {
		return canonicalNaN
	}
	return math.Float64bits(n)
}

// hashBigInt returns the hash of x from its sign and canonical magnitude words without allocating.
func hashBigInt(poller poll.Poller, x *big.Int) uint32 {
	var h maphash.Hash
	h.SetSeed(seed)
	h.WriteByte(byte(x.Sign() + 1))
	var buf [8]byte
	const words = poll.Interval / (bits.UintSize / 8)
	for i, w := range x.Bits() {
		if i > 0 && i%words == 0 && poller != nil {
			poller.Poll()
		}
		binary.LittleEndian.PutUint64(buf[:], uint64(w))
		h.Write(buf[:])
	}
	return uint32(h.Sum64())
}

// Size returns the number of entries.
func (t *Table) Size() int {
	return t.live
}

// find returns the index of the live entry with the key k, or -1.
func (t *Table) find(poller poll.Poller, k heap.Value) int {
	switch {
	case !t.indexed:
		return t.scan(poller, k)
	case k.IsNumber():
		if len(t.slots) == 0 {
			return -1
		}
		n := numberKey(k.Number())
		i, _ := t.probeNumber(n, hashNumber(n))
		return i
	case hashed(k):
		if len(t.slots) == 0 {
			return -1
		}
		_, i, _ := t.locate(poller, k)
		return i
	}
	var i int32
	var ok bool
	if k.IsString() {
		t.budget.Charge(poller, k.StringByteLength())
		i, ok = t.strs[k.String()]
	} else {
		i, ok = t.objs[objKey(k)]
	}
	if !ok {
		return -1
	}
	return int(i)
}

// locate returns the hash of the key k, which the slots locate, and what a probe for k returns.
func (t *Table) locate(poller poll.Poller, k heap.Value) (h uint32, i int, s uint32) {
	if k.IsNumber() {
		n := numberKey(k.Number())
		h = hashNumber(n)
		i, s = t.probeNumber(n, h)
		return h, i, s
	}
	if data, n, ok := k.PackedShortString(); ok {
		h = hashShortString(data, n)
		i, s = t.probeShortString(data, n, h)
		return h, i, s
	}
	if x, ok := k.BigInt64(); ok {
		h = hashBigInt64(x)
		i, s = t.probeBigInt64(x, h)
		return h, i, s
	}
	if !k.IsString() || k.StringByteLength() > shortKeyBytes {
		t.chargeKey(poller, k)
	}
	h = hashKey(poller, k)
	i, s = t.probe(poller, k, h)
	return h, i, s
}

func (t *Table) chargeKey(poller poll.Poller, k heap.Value) {
	var n int
	if k.IsString() {
		n = k.StringByteLength()
	} else if k.IsBigInt() {
		if _, ok := k.BigInt64(); !ok {
			n = k.BigInt().BitLen() / 8
		}
	}
	if n > 64 {
		t.longKeys = true
		t.budget.Charge(poller, n)
	}
}

// hashed reports whether the slots, rather than strs or objs, locate the key k.
func hashed(k heap.Value) bool {
	return k.IsNumber() || k.IsBigInt() || k.IsString() && (k.StringByteLength() <= shortKeyBytes || k.StringByteLength() > mapKeyBytes)
}

// mapIndex records that the key k, which the slots do not locate, is at the index i.
func (t *Table) mapIndex(k heap.Value, i int) {
	if k.IsString() {
		if t.strs == nil {
			t.strs = map[wtf8.String]int32{}
		}
		t.strs[k.String()] = int32(i)
		return
	}
	if t.objs == nil {
		t.objs = map[*heap.Object]int32{}
	}
	t.objs[objKey(k)] = int32(i)
}

// mapUnindex forgets the location of the key k, which the slots do not locate.
func (t *Table) mapUnindex(k heap.Value) {
	if k.IsString() {
		delete(t.strs, k.String())
		return
	}
	delete(t.objs, objKey(k))
}

// mix mixes a and b into a hash.
func mix(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	return hi ^ lo
}

// hashNumber returns the hash of a number key whose [numberKey] is n.
func hashNumber(n uint64) uint32 {
	return uint32(mix(n^seed0, seed1))
}

func hashShortString(data uint64, n int) uint32 {
	return uint32(mix(data^seed0, seed1^uint64(n)))
}

func hashBigInt64(n int64) uint32 {
	return uint32(mix(uint64(n)^seed1, seed0))
}

// hashKey returns the hash of the key k, which the slots locate. Keys that are the same for
// SameValueZero have the same hash.
func hashKey(poller poll.Poller, k heap.Value) uint32 {
	switch {
	case k.IsNumber():
		return hashNumber(numberKey(k.Number()))
	case k.IsString():
		if data, n, ok := k.PackedShortString(); ok {
			return hashShortString(data, n)
		}
		n := k.StringByteLength()
		if n > mapKeyBytes {
			var h maphash.Hash
			h.SetSeed(seed)
			s := k.String()
			for len(s) > poll.Interval {
				h.WriteString(string(s[:poll.Interval]))
				s = s[poll.Interval:]
				if poller != nil {
					poller.Poll()
				}
			}
			h.WriteString(string(s))
			return uint32(h.Sum64())
		}
		// The bytes after the string stay zero, and the length tells the strings apart that
		// differ only in trailing zero bytes.
		var buf [shortKeyBytes]byte
		k.AppendStringBytes(buf[:0])
		a, b := binary.LittleEndian.Uint64(buf[:8]), binary.LittleEndian.Uint64(buf[8:])
		return uint32(mix(a^seed0, b^seed1^uint64(n)))
	default:
		if n, ok := k.BigInt64(); ok {
			return hashBigInt64(n)
		}
		return hashBigInt(poller, k.BigInt())
	}
}

// probeNumber looks for the live entry with the number key whose [numberKey] is n and whose
// hash is h. It returns the index of the entry and its slot, or -1 and the slot where an
// insertion should place it.
func (t *Table) probeNumber(n uint64, h uint32) (int, uint32) {
	slots, small, blocks := t.slots, t.small, t.blocks
	mask := uint32(len(slots) - 1)
	var firstTomb uint32
	hasTomb := false
	// The hash is compared first, so that a probe reads the entries only for a likely match.
	// The number keys are stored as numberKey returns them.
	for s := h & mask; ; s = (s + 1) & mask {
		sl := slots[s]
		if sl.index == 0 {
			if hasTomb {
				return -1, firstTomb
			}
			return -1, s
		}
		if sl.index < 0 {
			if !hasTomb {
				firstTomb = s
				hasTomb = true
			}
			continue
		}
		if sl.hash != h {
			continue
		}
		idx := int(sl.index - 1)
		if a := entryAt(small, blocks, idx).key; a.IsNumber() && math.Float64bits(a.Number()) == n {
			return idx, s
		}
	}
}

// probeShortString is probeNumber for the short string with packed bytes data and length n.
func (t *Table) probeShortString(data uint64, n int, h uint32) (int, uint32) {
	slots, small, blocks := t.slots, t.small, t.blocks
	mask := uint32(len(slots) - 1)
	var firstTomb uint32
	hasTomb := false
	for s := h & mask; ; s = (s + 1) & mask {
		sl := slots[s]
		if sl.index == 0 {
			if hasTomb {
				return -1, firstTomb
			}
			return -1, s
		}
		if sl.index < 0 {
			if !hasTomb {
				firstTomb = s
				hasTomb = true
			}
			continue
		}
		if sl.hash != h {
			continue
		}
		idx := int(sl.index - 1)
		if b, length, ok := entryAt(small, blocks, idx).key.PackedShortString(); ok && b == data && length == n {
			return idx, s
		}
	}
}

// probeBigInt64 is probeNumber for the inline BigInt x.
func (t *Table) probeBigInt64(x int64, h uint32) (int, uint32) {
	slots, small, blocks := t.slots, t.small, t.blocks
	mask := uint32(len(slots) - 1)
	var firstTomb uint32
	hasTomb := false
	for s := h & mask; ; s = (s + 1) & mask {
		sl := slots[s]
		if sl.index == 0 {
			if hasTomb {
				return -1, firstTomb
			}
			return -1, s
		}
		if sl.index < 0 {
			if !hasTomb {
				firstTomb = s
				hasTomb = true
			}
			continue
		}
		if sl.hash != h {
			continue
		}
		idx := int(sl.index - 1)
		if y, ok := entryAt(small, blocks, idx).key.BigInt64(); ok && y == x {
			return idx, s
		}
	}
}

// probe is probeNumber for the other strings and BigInts that the slots locate.
func (t *Table) probe(poller poll.Poller, k heap.Value, h uint32) (int, uint32) {
	slots, small, blocks := t.slots, t.small, t.blocks
	mask := uint32(len(slots) - 1)
	var firstTomb uint32
	hasTomb := false
	for s := h & mask; ; s = (s + 1) & mask {
		sl := slots[s]
		if sl.index == 0 {
			if hasTomb {
				return -1, firstTomb
			}
			return -1, s
		}
		if sl.index < 0 {
			if !hasTomb {
				firstTomb = s
				hasTomb = true
			}
			continue
		}
		if sl.hash != h {
			continue
		}
		idx := int(sl.index - 1)
		key := entryAt(small, blocks, idx).key
		if k.IsString() && k.StringByteLength() <= shortKeyBytes {
			if heap.IsStrictlyEqual(poller, key, k) {
				return idx, s
			}
			continue
		}
		if t.budget.SameValueZero(poller, key, k) {
			return idx, s
		}
	}
}

// scan is find for a table that is not indexed.
func (t *Table) scan(poller poll.Poller, k heap.Value) int {
	entries := t.small[:t.n]
	switch {
	case k.IsNumber():
		n := numberKey(k.Number())
		for i := range entries {
			e := &entries[i]
			if e.key.IsNumber() && numberKey(e.key.Number()) == n && !e.deleted() {
				return i
			}
		}
	case k.IsString(), k.IsBigInt():
		for i := range entries {
			if t.budget.SameValueZero(poller, entries[i].key, k) {
				return i
			}
		}
	default:
		o := objKey(k)
		for i := range entries {
			if e := &entries[i]; !e.deleted() && !e.key.IsNumber() && !e.key.IsString() && !e.key.IsBigInt() && objKey(e.key) == o {
				return i
			}
		}
	}
	return -1
}

// slotCount returns the number of slots for n entries, or zero for an invalid capacity.
func slotCount(n int) int {
	if n < 0 || n > maxEntries {
		return 0
	}
	if n <= minSlots/2 {
		return minSlots
	}
	return 2 << bits.Len(uint(n-1))
}

// reindex locates every live entry again, with as many slots as the storage of the entries calls
// for.
func (t *Table) reindex(poller poll.Poller, strRoom, objRoom int) {
	poll.BeforeAlloc(poller, strRoom+objRoom)
	t.strs = nil
	if strRoom > 0 {
		t.strs = make(map[wtf8.String]int32, strRoom)
	}
	t.objs = nil
	if objRoom > 0 {
		t.objs = make(map[*heap.Object]int32, objRoom)
	}
	oldSlots := t.slots
	t.slots = nil
	var mask uint32
	for i := range t.n {
		if poller != nil && i%poll.Interval == poll.Interval-1 {
			poller.Poll()
		}
		e := t.at(i)
		if e.deleted() {
			continue
		}
		t.chargeKey(poller, e.key)
		if hashed(e.key) {
			if t.slots == nil {
				t.slots = emptySlots(poller, oldSlots, slotCount(min(t.capacity(), maxEntries)))
				mask = uint32(len(t.slots) - 1)
			}
			h := hashKey(poller, e.key)
			s := h & mask
			for t.slots[s].index != 0 {
				s = (s + 1) & mask
			}
			t.slots[s] = slot{
				hash:  h,
				index: int32(i + 1),
			}
		} else {
			t.mapIndex(e.key, i)
		}
	}
	t.indexed = true
}

// growSlots moves the slots of the live entries into as many slots as the storage of the entries
// calls for.
func (t *Table) growSlots(poller poll.Poller, capacity int) {
	old := t.slots
	want := slotCount(min(capacity, maxEntries))
	if len(old) > 0 && len(old) <= 256 && want < 4*len(old) {
		want = 4 * len(old)
	}
	slots := emptySlots(poller, nil, want)
	mask := uint32(len(slots) - 1)
	for i, sl := range old {
		if poller != nil && i%poll.Interval == poll.Interval-1 {
			poller.Poll()
		}
		if sl.index <= 0 || t.at(int(sl.index-1)).deleted() {
			continue
		}
		s := sl.hash & mask
		for slots[s].index != 0 {
			s = (s + 1) & mask
		}
		slots[s] = sl
	}
	t.slots = slots
}

// emptySlots returns n empty slots, in the storage of slots when it is large enough and not
// much larger.
func emptySlots(poller poll.Poller, slots []slot, n int) []slot {
	if cap(slots) >= n && cap(slots) <= 2*n {
		slots = slots[:n]
		poll.Clear(poller, slots)
		return slots
	}
	poll.BeforeAlloc(poller, n)
	return make([]slot, n)
}

// Get returns the value of the entry with the key k.
func (t *Table) Get(poller poll.Poller, k heap.Value) (heap.Value, bool) {
	i := t.find(poller, k)
	if i < 0 {
		return heap.Undefined, false
	}
	return t.at(i).value, true
}

// Has reports whether the table has an entry with the key k.
func (t *Table) Has(poller poll.Poller, k heap.Value) bool {
	return t.find(poller, k) >= 0
}

func (t *Table) hashForInsert(poller poll.Poller, k heap.Value) uint32 {
	if !k.IsNumber() {
		if !k.IsString() || k.StringByteLength() > shortKeyBytes {
			t.chargeKey(poller, k)
		}
	}
	return hashKey(poller, k)
}

func (t *Table) findEmptySlot(h uint32) uint32 {
	mask := uint32(len(t.slots) - 1)
	s := h & mask
	for t.slots[s].index > 0 {
		s = (s + 1) & mask
	}
	return s
}

// Set sets the value of the entry with the key k, appending a new entry when there is none.
// A key -0 is stored as +0. It returns false if the table would exceed [MaxEntries].
func (t *Table) Set(poller poll.Poller, k, v heap.Value) bool {
	if !t.indexed || !hashed(k) {
		if i := t.find(poller, k); i >= 0 {
			t.at(i).value = v
			return true
		}
		return t.Append(poller, k, v)
	}
	if len(t.slots) == 0 {
		return t.appendHashed(poller, k, v, t.hashForInsert(poller, k), 0)
	}
	h, i, s := t.locate(poller, k)
	if i >= 0 {
		t.at(i).value = v
		return true
	}
	return t.appendHashed(poller, k, v, h, s)
}

// Add appends an entry whose key and value are k when the table has no entry with the key k.
// A key -0 is stored as +0. It returns false if the table would exceed [MaxEntries].
func (t *Table) Add(poller poll.Poller, k heap.Value) bool {
	if k.IsNumber() && k.Number() == 0 {
		k = heap.Number(0)
	}
	if !t.indexed || !hashed(k) {
		if t.find(poller, k) >= 0 {
			return true
		}
		return t.Append(poller, k, k)
	}
	if len(t.slots) == 0 {
		return t.appendHashed(poller, k, k, t.hashForInsert(poller, k), 0)
	}
	h, i, s := t.locate(poller, k)
	if i >= 0 {
		return true
	}
	return t.appendHashed(poller, k, k, h, s)
}

// Append appends an entry with the key k, which the table must not have yet.
// A key -0 is stored as +0. It returns false if the table would exceed [MaxEntries].
func (t *Table) Append(poller poll.Poller, k, v heap.Value) bool {
	if t.indexed && hashed(k) {
		if len(t.slots) == 0 {
			return t.appendHashed(poller, k, v, t.hashForInsert(poller, k), 0)
		}
		h, _, s := t.locate(poller, k)
		return t.appendHashed(poller, k, v, h, s)
	}
	if k.IsNumber() {
		k = heap.Number(math.Float64frombits(numberKey(k.Number())))
	}
	if t.live >= MaxEntries() {
		return false
	}
	t.makeRoom(poller)
	if !t.indexed && t.live == smallSize {
		// Hashing one of the original keys can be interrupted.
		next := *t
		next.reindex(poller, 0, 0)
		*t = next
		if hashed(k) {
			if len(t.slots) == 0 {
				return t.appendHashed(poller, k, v, t.hashForInsert(poller, k), 0)
			}
			h, _, s := t.locate(poller, k)
			return t.appendHashed(poller, k, v, h, s)
		}
	}
	if t.indexed {
		t.chargeKey(poller, k)
	}
	*t.at(t.n) = entry{
		key:   k,
		value: v,
	}
	t.n++
	t.live++
	if t.indexed {
		t.mapIndex(k, t.n-1)
	}
	return true
}

// appendHashed appends an entry with the key k of the hash h, which the table must not have
// yet and whose probe ended at the slot s.
func (t *Table) appendHashed(poller poll.Poller, k, v heap.Value, h, s uint32) bool {
	if k.IsNumber() {
		// probeNumber compares the stored bits.
		k = heap.Number(math.Float64frombits(numberKey(k.Number())))
	}
	if t.live >= MaxEntries() {
		return false
	}
	rebuilt := false
	if t.n == t.capacity() {
		rebuilt = t.makeRoom(poller)
	}
	if len(t.slots) == 0 {
		t.slots = emptySlots(poller, nil, slotCount(min(t.capacity(), maxEntries)))
		s = h & uint32(len(t.slots)-1)
	} else if rebuilt {
		s = t.findEmptySlot(h)
	}
	*t.at(t.n) = entry{
		key:   k,
		value: v,
	}
	t.slots[s] = slot{
		hash:  h,
		index: int32(t.n + 1),
	}
	t.n++
	t.live++
	return true
}

// makeRoom makes room for one more entry, and reports whether the slots were rebuilt.
func (t *Table) makeRoom(poller poll.Poller) bool {
	if t.n < t.capacity() {
		return false
	}
	limit := MaxEntries()
	maxN := limit + max(minDeleted, limit/4)
	if dead := t.n - t.live; t.n >= maxN || dead >= minDeleted && dead >= t.live {
		// The storage of the deleted entries makes the room.
		t.compact(poller)
		return t.indexed
	}
	// Grow the index before adding storage so an interruption leaves both unchanged.
	next := t.nextCapacity()
	rebuilt := t.indexed && len(t.slots) > 0 && next > len(t.slots)/2 && len(t.slots) < maxSlots
	if rebuilt {
		t.growSlots(poller, next)
	}
	t.grow(next)
	return rebuilt
}

// Delete deletes the entry with the key k and reports whether there was one.
func (t *Table) Delete(poller poll.Poller, k heap.Value) bool {
	// Check for a pending interruption before committing a deletion that may compact the table.
	if t.n >= poll.Interval && poller != nil {
		poller.Poll()
	}
	if t.indexed && hashed(k) {
		if len(t.slots) == 0 {
			return false
		}
		_, i, s := t.locate(poller, k)
		if i < 0 {
			return false
		}
		t.deleteSlot(s)
		t.deleteAt(poller, i)
		return true
	}
	i := t.find(poller, k)
	if i < 0 {
		return false
	}
	t.deleteAt(poller, i)
	return true
}

func (t *Table) deleteSlot(s uint32) {
	mask := uint32(len(t.slots) - 1)
	if t.slots[(s+1)&mask].index == 0 {
		t.slots[s] = slot{}
		for p := (s - 1) & mask; t.slots[p].index < 0; p = (p - 1) & mask {
			t.slots[p] = slot{}
		}
	} else {
		t.slots[s] = slot{index: slotDeleted}
	}
}

// deleteAt deletes the live entry at the index i.
func (t *Table) deleteAt(poller poll.Poller, i int) {
	e := t.at(i)
	if t.indexed && !hashed(e.key) {
		t.mapUnindex(e.key)
	}
	*e = deletedEntry
	t.live--
	if t.live == 0 && t.gen == nil && t.oversized() {
		t.Clear()
		return
	}
	if i == t.head {
		var pacer poll.Pacer
		for t.head < t.n && t.at(t.head).deleted() {
			pacer.Step(poller)
			t.head++
		}
	}
	// Iterations skip the deleted entries before head at once, so a table whose deleted entries
	// are mostly before head is compacted only to give up heap.
	if dead := t.n - t.live; dead >= minDeleted && dead >= t.live && ((dead-t.head > 0 && dead-t.head >= t.live) || t.oversized()) {
		t.compact(poller)
	}
}

// oversized reports whether the storage of the entries is large enough and live entries use
// fewer than a quarter of it, so that compaction gives up most of it.
func (t *Table) oversized() bool {
	return t.capacity() > minShrinkEntries && t.live < t.capacity()/4
}

// compact removes the deleted entries.
func (t *Table) compact(poller poll.Poller) {
	var removed []int32
	if t.gen != nil && t.live > 0 {
		poll.BeforeAlloc(poller, t.n-t.live)
		removed = make([]int32, 0, t.n-t.live)
	}
	var n int
	var pacer poll.Pacer
	for i := range t.n {
		pacer.Step(poller)
		e := t.at(i)
		if e.deleted() {
			if removed != nil {
				removed = append(removed, int32(i))
			}
			continue
		}
		if n != i {
			*t.at(n) = *e
		}
		n++
	}
	for i := n; i < t.n; i++ {
		pacer.Step(poller)
		*t.at(i) = entry{}
	}
	t.n = n
	t.head = 0
	// The maps keep their room until they are rebuilt.
	if t.oversized() {
		t.shrink(poller)
	}
	t.advanceGeneration(poller, removed)
	if t.indexed {
		t.reindex(poller, len(t.strs), len(t.objs))
	}
}

func (t *Table) advanceGeneration(poller poll.Poller, removed []int32) {
	if t.gen == nil {
		return
	}
	if t.live == 0 {
		t.advanceGenerationCleared()
		return
	}
	if !t.gen.observed {
		prev := t.prevGen.Value()
		if prev == nil || prev.cleared {
			return
		}
		// Only deletions at positions below prev.live affect cursors that were positioned in prev.
		var count int
		var pacer poll.Pacer
		for count < len(removed) && removed[count] < prev.live {
			pacer.Step(poller)
			count++
		}
		if count == 0 {
			return
		}
		prev.live -= int32(count)
		if prev.live == 0 {
			prev.cleared = true
			prev.removed = nil
			return
		}
		poll.BeforeAlloc(poller, len(prev.removed)+count)
		merged := make([]int32, 0, len(prev.removed)+count)
		var i int
		for _, r2 := range removed[:count] {
			pacer.Step(poller)
			for i < len(prev.removed) && prev.removed[i] <= r2+int32(i) {
				pacer.Step(poller)
				merged = append(merged, prev.removed[i])
				i++
			}
			merged = append(merged, r2+int32(i))
		}
		poll.Copy(poller, merged[len(merged):cap(merged)], prev.removed[i:])
		prev.removed = merged[:cap(merged)]
		return
	}
	next := &generation{}
	t.gen.removed = removed
	t.gen.live = int32(t.live)
	t.gen.next = next
	t.prevGen = weak.Make(t.gen)
	t.gen = next
}

func (t *Table) advanceGenerationCleared() {
	if t.gen == nil {
		return
	}
	if !t.gen.observed {
		if prev := t.prevGen.Value(); prev != nil {
			prev.cleared = true
			prev.removed = nil
			prev.live = 0
		}
		return
	}
	next := &generation{}
	t.gen.cleared = true
	t.gen.next = next
	t.prevGen = weak.Make(t.gen)
	t.gen = next
}

// shrink moves the entries to storage with room for twice as many.
func (t *Table) shrink(poller poll.Poller) {
	if want := 2 * t.n; want <= blockSize {
		t.resizeStorage(poller, want)
		return
	}
	t.trimBlocks(2 * t.n)
}

// trimBlocks gives up the blocks beyond those that n entries need.
func (t *Table) trimBlocks(n int) {
	k := (n + blockSize - 1) >> blockShift
	if k <= cap(t.blocks)/4 {
		// Most of the room for pointers to blocks would stay unused.
		t.blocks = slices.Clone(t.blocks[:k])
		return
	}
	clear(t.blocks[k:])
	t.blocks = t.blocks[:k]
}

// Clear deletes every entry.
func (t *Table) Clear() {
	wasEmpty := t.n == 0
	t.small, t.blocks = nil, nil
	t.n = 0
	t.live = 0
	t.head = 0
	t.indexed = false
	t.longKeys = false
	t.slots, t.strs, t.objs = nil, nil, nil
	if !wasEmpty {
		t.advanceGenerationCleared()
	}
}

// Keys returns the live keys in insertion order. poller, which may be nil, is called now and then
// over many entries.
func (t *Table) Keys(poller poll.Poller) []heap.Value {
	if t.live == 0 {
		return nil
	}
	poll.BeforeAlloc(poller, t.live)
	keys := make([]heap.Value, 0, t.live)
	for i := t.head; i < t.n; i++ {
		if poller != nil && i&(poll.Interval-1) == poll.Interval-1 {
			poller.Poll()
		}
		if e := t.at(i); !e.deleted() {
			keys = append(keys, e.key)
		}
	}
	return keys
}

// Clone returns a new table with the same entries. poller is as for [Table.copyFrom].
func (t *Table) Clone(poller poll.Poller) *Table {
	c := &Table{}
	c.copyFrom(poller, t)
	return c
}

// copyFrom copies the entries of src into the empty table t in order.
// If poller panics, t is unchanged.
func (t *Table) copyFrom(poller poll.Poller, src *Table) {
	var dst Table
	dst.copyLive(poller, src)
	// An empty table can still have deleted entries and cursors positioned after them.
	if t.n != 0 {
		t.Clear()
	}
	dst.gen, dst.prevGen = t.gen, t.prevGen
	*t = dst
}

func (t *Table) copyLive(poller poll.Poller, src *Table) {
	t.resizeStorage(poller, src.live)
	for i := range src.n {
		if poller != nil && i%poll.Interval == poll.Interval-1 {
			poller.Poll()
		}
		if e := src.at(i); !e.deleted() {
			*t.at(t.n) = *e
			t.n++
		}
	}
	t.live = t.n
	if src.indexed {
		t.reindex(poller, len(src.strs), len(src.objs))
	}
}

// Reserve makes room for n entries in all, returning false if n exceeds [MaxEntries].
func (t *Table) Reserve(poller poll.Poller, n int) bool {
	if n < 0 || n > MaxEntries() {
		return false
	}
	if n <= t.capacity() {
		return true
	}
	t.resize(poller, n)
	return true
}

// Trim gives up the room for entries that is mostly unused.
func (t *Table) Trim(poller poll.Poller) {
	if t.capacity() >= 2*t.n+minDeleted {
		t.resize(poller, t.n)
	}
}

// resize publishes new storage and its index together so a poll can interrupt either step.
func (t *Table) resize(poller poll.Poller, n int) {
	next := *t
	next.resizeStorage(poller, n)
	if t.indexed || next.blocks != nil {
		share := func(kind int) int {
			return int(int64(n) * int64(kind) / int64(max(t.live, 1)))
		}
		next.slots = nil
		next.reindex(poller, share(len(t.strs)), share(len(t.objs)))
	}
	*t = next
}

// Start returns a cursor at the first entry.
func (t *Table) Start() Cursor {
	if t.gen == nil {
		t.gen = &generation{}
	}
	t.gen.observed = true
	return Cursor{gen: t.gen}
}

// NextDirect returns the next entry at c in O(1) when c is at the current generation and the table
// has no deleted entries. It reports fast=false when callers must fall back to [Table.Next].
func (t *Table) NextDirect(c *Cursor) (key, value heap.Value, ok, fast bool) {
	if c.gen != t.gen || t.n != t.live {
		return heap.Undefined, heap.Undefined, false, false
	}
	i := c.pos
	if i >= t.n {
		return heap.Undefined, heap.Undefined, false, true
	}
	e := t.at(i)
	c.pos = i + 1
	return e.key, e.value, true, true
}

// Next returns the entry at the cursor c, which must have been created by [Table.Start] of t,
// and moves c past it, calling poller periodically when traversing long generation chains or runs of
// deleted entries. It reports false when there is no entry left.
func (t *Table) Next(poller poll.Poller, c *Cursor) (key, value heap.Value, ok bool) {
	if c.gen == t.gen && t.n == t.live {
		i := c.pos
		if i >= t.n {
			return heap.Undefined, heap.Undefined, false
		}
		e := t.at(i)
		c.pos = i + 1
		return e.key, e.value, true
	}
	return t.nextAfterDeletion(poller, c)
}

func (t *Table) nextAfterDeletion(poller poll.Poller, c *Cursor) (key, value heap.Value, ok bool) {
	var steps int
	for c.gen.next != nil {
		if poller != nil {
			steps++
			if steps&(poll.Interval-1) == 0 {
				poller.Poll()
			}
		}
		g := c.gen
		if g.cleared {
			c.pos = 0
		} else {
			c.pos -= sort.Search(len(g.removed), func(i int) bool {
				return int(g.removed[i]) >= c.pos
			})
		}
		c.gen = g.next
	}
	c.gen.observed = true
	// The entries before head are deleted.
	c.pos = max(c.pos, t.head)
	for c.pos < t.n {
		if poller != nil {
			steps++
			if steps&(poll.Interval-1) == 0 {
				poller.Poll()
			}
		}
		e := t.at(c.pos)
		c.pos++
		if !e.deleted() {
			return e.key, e.value, true
		}
	}
	return heap.Undefined, heap.Undefined, false
}
