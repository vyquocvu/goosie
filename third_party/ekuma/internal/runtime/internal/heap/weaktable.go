// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"maps"
	"math/bits"
	"runtime"
	"runtime/metrics"
	"sync"
	"sync/atomic"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// WeakTable is the [[WeakMapData]] of a WeakMap or the [[WeakSetData]] of a WeakSet.
// Every key must be a value for which CanBeHeldWeakly holds.
type WeakTable struct {
	self weak.Pointer[WeakTable]
	keys *weakTableKeys

	prims *weakPrims
}

// weakTableKeys tracks the key stores that hold heap values for a table.
// It can outlive the table so its cleanup can release those values.
type weakTableKeys struct {
	mu sync.Mutex

	table   weak.Pointer[WeakTable]
	entries map[weak.Pointer[weakEntries]]struct{}
	sweepAt int

	// room is the largest number of entries that a check has seen since entries was made, or the
	// size that a shrink made entries with if that is larger.
	room  int
	usage weakUsage
}

const minWeakSweep = 8

// minShrinkWeakMap is the room up to which a map of weak entries is kept however few entries
// remain.
const minShrinkWeakMap = 64

// weakMapOversized reports whether a map with room for room entries is large enough and its n
// entries use fewer than a quarter of it.
func weakMapOversized(n, room int) bool {
	return room > minShrinkWeakMap && n < room/4
}

// shrunk returns a copy of m with room for n entries.
func shrunk[M ~map[K]V, K comparable, V any](p *Poller, m M, n int) M {
	if p != nil {
		poll.BeforeAlloc(p, n)
	}
	c := make(M, n)
	if len(m) <= poll.Interval || p == nil {
		maps.Copy(c, m)
		return c
	}
	var pacer poll.Pacer
	for k, v := range m {
		pacer.Step(p)
		c[k] = v
	}
	return c
}

// metrics.Read makes a local sample escape. Share one sample under the
// lock so a collection check does not itself allocate.
var (
	gcSampleMu sync.Mutex
	gcSample   = [1]metrics.Sample{
		{
			Name: "/gc/cycles/total:gc-cycles",
		},
	}
)

// currentGCEpoch returns the number of completed GC cycles plus one.
func currentGCEpoch() uint32 {
	gcSampleMu.Lock()
	defer gcSampleMu.Unlock()
	metrics.Read(gcSample[:])
	return uint32(gcSample[0].Value.Uint64()) + 1
}

// weakUsage tracks the insertions into the storage of a weak table, so that the storage gives up
// only room that it has not needed for a whole cycle of garbage collection.
type weakUsage struct {
	inserts int    // The insertions since the last check that counted them.
	checked uint32 // The GC epoch of that check.
}

// weakCheckInterval is the number of insertions between checks of a weak table's storage. It is
// a power of two.
const weakCheckInterval = 256

// inserted counts an insertion and reports whether the storage should be checked.
func (u *weakUsage) inserted() bool {
	u.inserts++
	return u.inserts&(weakCheckInterval-1) == 0
}

// recentInserts reports whether a whole cycle of garbage collection has passed since the last
// call that reported true, and if so returns the insertions since that call and starts a new
// count.
func (u *weakUsage) recentInserts() (int, bool) {
	epoch := currentGCEpoch()
	if epoch-u.checked < 2 {
		return 0, false
	}
	n := u.inserts
	u.inserts, u.checked = 0, epoch
	return n, true
}

func objectPoller(o *Object) *Poller {
	if o != nil && o.shape != nil && o.shape.space != nil {
		return &o.shape.space.Poller
	}
	return nil
}

func (t *WeakTable) addKey(p *Poller, w weak.Pointer[weakEntries]) {
	if t.keys == nil {
		t.keys = &weakTableKeys{
			table:   t.self,
			entries: make(map[weak.Pointer[weakEntries]]struct{}),
			sweepAt: minWeakSweep,
		}
		runtime.AddCleanup(t, (*weakTableKeys).clear, t.keys)
	}
	t.keys.add(p, w)
}

func (keys *weakTableKeys) add(p *Poller, w weak.Pointer[weakEntries]) {
	keys.mu.Lock()
	defer keys.mu.Unlock()
	if len(keys.entries) >= keys.sweepAt {
		keys.sweep(p)
	}
	keys.entries[w] = struct{}{}
	if len(keys.entries) > keys.room {
		keys.room = len(keys.entries)
	}
	if keys.usage.inserted() {
		keys.check(p)
	}
}

func (keys *weakTableKeys) remove(p *Poller, w weak.Pointer[weakEntries]) {
	keys.mu.Lock()
	defer keys.mu.Unlock()
	delete(keys.entries, w)
	if keys.room > minShrinkWeakMap && weakMapOversized(len(keys.entries), keys.room) {
		keys.entries = shrunk(p, keys.entries, len(keys.entries))
		keys.room = len(keys.entries)
	}
}

// sweep drops the stores of collected keys. keys.mu must be held.
func (keys *weakTableKeys) sweep(p *Poller) {
	var pacer poll.Pacer
	for key := range keys.entries {
		if p != nil {
			pacer.Step(p)
		}
		if key.Value() == nil {
			delete(keys.entries, key)
		}
	}
	keys.sweepAt = max(minWeakSweep, 2*len(keys.entries))
}

// check moves the entries to a smaller map when neither they nor the recent insertions need
// most of the room. keys.mu must be held.
func (keys *weakTableKeys) check(p *Poller) {
	keys.room = max(keys.room, len(keys.entries))
	if keys.room <= minShrinkWeakMap {
		return
	}
	recent, ok := keys.usage.recentInserts()
	if !ok || !weakMapOversized(recent, keys.room) {
		return
	}
	if !weakMapOversized(len(keys.entries)+recent, keys.room) && !weakMapOversized(keys.sampledLive()+recent, keys.room) {
		return
	}
	keys.sweep(p)
	if need := len(keys.entries) + recent; weakMapOversized(need, keys.room) {
		keys.entries = shrunk(p, keys.entries, need)
		keys.room = need
	}
}

// sampledLive estimates the number of stores whose keys are alive from a few of them.
func (keys *weakTableKeys) sampledLive() int {
	const samples = 8
	var seen, alive int
	for key := range keys.entries {
		if key.Value() != nil {
			alive++
		}
		if seen++; seen == samples {
			break
		}
	}
	if seen == 0 {
		return 0
	}
	return alive * len(keys.entries) / seen
}

func (keys *weakTableKeys) clear() {
	keys.mu.Lock()
	defer keys.mu.Unlock()
	for key := range keys.entries {
		if w := key.Value(); w != nil {
			w.delete(nil, keys.table)
			runtime.KeepAlive(w)
		}
	}
	keys.entries = nil
}

// weakEntries belongs to one key. Heap values stay on the key so that a value
// that references its key cannot keep the key alive through the table.
type weakEntries struct {
	firstTable weak.Pointer[WeakTable]
	first      Value
	extra      *weakExtra
}

type weakExtra struct {
	// self is set by the agent before publishing the store to any table
	// cleanup. From then on mu guards firstTable, first and rest.
	self weak.Pointer[weakEntries]
	mu   sync.Mutex
	rest map[weak.Pointer[WeakTable]]Value

	// restRoom is the largest number of entries in rest since it was made, once that is more
	// than minShrinkWeakMap.
	restRoom int

	// Only the agent uses the key's identity for the tables' primitive entries.
	key     weak.Pointer[Object]
	keyHash uint32
}

func (w *weakEntries) ensureExtra() *weakExtra {
	if w.extra == nil {
		w.extra = &weakExtra{}
	}
	return w.extra
}

func (ex *weakExtra) setRest(table weak.Pointer[WeakTable], v Value) {
	if ex.rest == nil {
		ex.rest = make(map[weak.Pointer[WeakTable]]Value)
	}
	ex.rest[table] = v
	if n := len(ex.rest); n > minShrinkWeakMap {
		ex.restRoom = max(ex.restRoom, n)
	}
}

func (ex *weakExtra) deleteRest(p *Poller, table weak.Pointer[WeakTable]) {
	delete(ex.rest, table)
	if weakMapOversized(len(ex.rest), ex.restRoom) {
		ex.rest = shrunk(p, ex.rest, len(ex.rest))
		ex.restRoom = len(ex.rest)
	}
}

// weakPrims holds the table's secondary primitive entries. Only the agent changes it.
type weakPrims struct {
	// slots holds one-based indices into the entries. A zero slot is empty.
	// Deleted entries keep their slot until reuse or a rebuild.
	slots   []int
	blocks  [][]weakPrimEntry
	count   int // Includes deleted entries and collected keys until rebuild.
	deleted int // The deleted entries among count.
	usage   weakUsage
}

// minWeakPrimSlots is the smallest number of slots of a table's primitive entries.
const minWeakPrimSlots = 16

// minShrinkWeakPrimSlots is the number of slots up to which a table keeps the storage of its
// primitive entries however few entries remain.
const minShrinkWeakPrimSlots = 64

// weakPrimRoom returns the number of entries that a table with the given number of slots holds
// before its slots grow or are rebuilt.
func weakPrimRoom(slots int) int {
	return slots * 7 / 10
}

// oversized reports whether the slots are large enough and n entries use fewer than a quarter of
// their room.
func (p *weakPrims) oversized(n int) bool {
	return len(p.slots) > minShrinkWeakPrimSlots && n < weakPrimRoom(len(p.slots))/4
}

// weakPrimEntry holds a weak key and the kind and payload of a value with no
// collectable referent.
type weakPrimEntry struct {
	key  weak.Pointer[Object]
	n    float64
	hash uint32
	kind Kind
}

var weakPrimObjects = [...]*Object{
	kindNumber: numberObject,
	KindNull:   nullObject,
	KindFalse:  falseObject,
	KindTrue:   trueObject,
	KindBigInt: bigInt64Object,
}

func isWeakPrimitive(v Value) bool {
	return v.o == nil || v.o.kind <= KindTrue || v.o == bigInt64Object
}

var weakKeyID atomic.Uint64

func (ex *weakExtra) initKey(k *Object) {
	ex.key = weak.Make(k)
	ex.keyHash = max(1, uint32(weakKeyID.Add(1)*0x9e3779b97f4a7c15>>32))
}

// The first two blocks have eight entries each. Each later block starts at
// the index equal to its length, so the top bit of the index selects it.
const weakPrimBlockShift = 3

func (p *weakPrims) at(index int) *weakPrimEntry {
	block := p.blocks[bits.Len(uint(index>>weakPrimBlockShift))]
	return &block[index&(len(block)-1)]
}

// probe returns the matching bucket or a bucket available for insertion.
// An empty slot ends the probe. A deleted entry can be reused, but an existing
// match may be farther along the probe sequence.
func (p *weakPrims) probe(key weak.Pointer[Object], hash uint32) (int, bool) {
	if len(p.slots) == 0 {
		return -1, false
	}
	mask := len(p.slots) - 1
	free := -1
	for slot := int(hash) & mask; ; slot = (slot + 1) & mask {
		index := p.slots[slot]
		if index == 0 {
			if free >= 0 {
				return free, false
			}
			return slot, false
		}
		entry := p.at(index - 1)
		if entry.hash == hash && entry.key == key {
			return slot, true
		}
		if free < 0 && entry.key == (weak.Pointer[Object]{}) {
			free = slot
		}
	}
}

// rebuild drops the deleted entries and those of collected keys, and sizes the slots for the
// entries that remain. When shrink is true, it also gives up the room beyond what the remaining
// entries and recent insertions need.
func (p *weakPrims) rebuild(poller *Poller, recent int, shrink bool) {
	var pacer poll.Pacer
	next := weakPrims{
		usage: p.usage,
	}
	for index := range p.count {
		if poller != nil {
			pacer.Step(poller)
		}
		entry := *p.at(index)
		if entry.key.Value() == nil {
			continue
		}
		if bits.Len(uint(next.count>>weakPrimBlockShift)) == len(next.blocks) {
			block := make([]weakPrimEntry, max(1<<weakPrimBlockShift, next.count))
			next.blocks = append(next.blocks, block)
		}
		*next.at(next.count) = entry
		next.count++
	}
	live := next.count

	size := len(p.slots)
	switch {
	case live*2 >= size:
		if size <= 256 {
			size = max(minWeakPrimSlots, 4*size)
		} else {
			size = 2 * size
		}
	case shrink && p.oversized(live+recent):
		// The smallest power of two above twice the entries and insertions.
		size = max(minWeakPrimSlots, 1<<bits.Len(uint(2*(live+recent))))
	}
	next.slots = make([]int, size)
	for index := range live {
		if poller != nil {
			pacer.Step(poller)
		}
		entry := next.at(index)
		slot, _ := next.probe(entry.key, entry.hash)
		next.slots[slot] = index + 1
	}
	*p = next
}

// sampledLive estimates the number of entries whose keys are alive from a few of them.
func (p *weakPrims) sampledLive() int {
	const samples = 8
	if p.count == 0 {
		return 0
	}
	var alive int
	for i := range samples {
		if p.at((2*i+1)*p.count/(2*samples)).key.Value() != nil {
			alive++
		}
	}
	return alive * p.count / samples
}

// check rebuilds the table into smaller storage when neither its entries nor the recent
// insertions need most of the room.
func (p *weakPrims) check(poller *Poller) {
	if len(p.slots) <= minShrinkWeakPrimSlots {
		return
	}
	recent, ok := p.usage.recentInserts()
	if !ok || !p.oversized(recent) {
		return
	}
	if p.oversized(p.count-p.deleted+recent) || p.oversized(p.sampledLive()+recent) {
		p.rebuild(poller, recent, true)
	}
}

// grow rehashes the entries into a larger slot array without sweeping weak keys.
// Callers use it only for small tables with no deleted entries.
func (p *weakPrims) grow() {
	size := 2 * len(p.slots)
	if len(p.slots) <= 256 {
		size = 4 * len(p.slots)
	}
	p.slots = make([]int, size)
	mask := size - 1
	for index := range p.count {
		entry := p.at(index)
		slot := int(entry.hash) & mask
		for p.slots[slot] != 0 {
			slot = (slot + 1) & mask
		}
		p.slots[slot] = index + 1
	}
}

func (p *weakPrims) set(poller *Poller, ex *weakExtra, v Value) {
	if len(p.slots) == 0 {
		p.rebuild(poller, 0, false)
	}
	slot, found := p.probe(ex.key, ex.keyHash)
	if !found && p.slots[slot] == 0 && p.count >= weakPrimRoom(len(p.slots)) {
		if len(p.slots) < 2048 && p.deleted == 0 {
			p.grow()
		} else {
			var recent int
			var shrink bool
			if len(p.slots) > minShrinkWeakPrimSlots {
				recent, shrink = p.usage.recentInserts()
			}
			p.rebuild(poller, recent, shrink)
		}
		slot, _ = p.probe(ex.key, ex.keyHash)
	}
	kind := KindUndefined
	if v.o != nil {
		kind = v.o.kind
	}
	entry := weakPrimEntry{
		key:  ex.key,
		n:    v.n,
		hash: ex.keyHash,
		kind: kind,
	}
	if index := p.slots[slot]; index != 0 {
		*p.at(index - 1) = entry
		if found {
			return
		}
		// The probe found a deleted entry to reuse.
		p.deleted--
	} else {
		p.appendEntry(slot, entry)
	}
	if p.usage.inserted() {
		p.check(poller)
	}
}

// appendEntry stores entry after the others and puts its index in slot.
func (p *weakPrims) appendEntry(slot int, entry weakPrimEntry) {
	index := p.count
	if bits.Len(uint(index>>weakPrimBlockShift)) == len(p.blocks) {
		block := make([]weakPrimEntry, max(1<<weakPrimBlockShift, index))
		p.blocks = append(p.blocks, block)
	}
	*p.at(index) = entry
	p.count++
	p.slots[slot] = index + 1
}

func (t *WeakTable) setPrim(poller *Poller, ex *weakExtra, v Value) {
	if t.prims == nil {
		t.prims = &weakPrims{}
	}
	t.prims.set(poller, ex, v)
}

func (t *WeakTable) findPrim(ex *weakExtra) *weakPrimEntry {
	if p := t.prims; p != nil && len(p.slots) > 0 && ex != nil && ex.keyHash != 0 {
		if slot, found := p.probe(ex.key, ex.keyHash); found {
			return p.at(p.slots[slot] - 1)
		}
	}
	return nil
}

func (t *WeakTable) deletePrim(poller *Poller, ex *weakExtra) bool {
	if t.prims == nil {
		return false
	}
	deleted := t.prims.delete(poller, ex)
	if len(t.prims.slots) == 0 {
		t.prims = nil
	}
	return deleted
}

// delete deletes the entry of the key of ex and reports whether there was one.
func (p *weakPrims) delete(poller *Poller, ex *weakExtra) bool {
	if ex == nil || ex.keyHash == 0 || len(p.slots) == 0 {
		return false
	}
	slot, found := p.probe(ex.key, ex.keyHash)
	if !found {
		return false
	}
	*p.at(p.slots[slot] - 1) = weakPrimEntry{}
	p.deleted++
	live := p.count - p.deleted
	if live == 0 && len(p.slots) > minShrinkWeakPrimSlots {
		*p = weakPrims{}
	} else if len(p.slots) > minShrinkWeakPrimSlots && p.oversized(live) {
		p.rebuild(poller, 0, true)
	}
	return true
}

func NewWeakTable() *WeakTable {
	return &WeakTable{}
}

// Get returns the value of the entry with the key k.
func (t *WeakTable) Get(k Value) (Value, bool) {
	v, ok := t.lookup(k)
	runtime.KeepAlive(t)
	return v, ok
}

func (t *WeakTable) lookup(k Value) (Value, bool) {
	w := k.o.weak()
	if w == nil || t.self == (weak.Pointer[WeakTable]{}) {
		return Undefined, false
	}
	// Until a store is published to a table cleanup, only the agent can
	// access its inline slot and all secondary entries are primitives.
	if ex := w.extra; ex == nil || ex.self == (weak.Pointer[weakEntries]{}) {
		if w.firstTable == t.self {
			return w.first, true
		}
	} else if v, ok := w.getTracked(t.self); ok {
		return v, true
	}
	if entry := t.findPrim(w.extra); entry != nil {
		return Value{
			n: entry.n,
			o: weakPrimObjects[entry.kind],
		}, true
	}
	return Undefined, false
}

func (w *weakEntries) getTracked(table weak.Pointer[WeakTable]) (Value, bool) {
	ex := w.extra
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if w.firstTable == table {
		return w.first, true
	}
	v, ok := ex.rest[table]
	return v, ok
}

// Has reports whether t has an entry with the key k.
func (t *WeakTable) Has(k Value) bool {
	_, ok := t.Get(k)
	return ok
}

// Set sets the value of the entry with the key k.
func (t *WeakTable) Set(k, v Value) {
	defer runtime.KeepAlive(t)
	defer runtime.KeepAlive(k.o)
	if t.self == (weak.Pointer[WeakTable]{}) {
		t.self = weak.Make(t)
	}

	poller := objectPoller(k.o)
	w := k.o.ensureWeak()
	primitive := isWeakPrimitive(v)
	wasTracked := w.set(poller, t, k.o, v, primitive)
	if primitive {
		if wasTracked {
			t.keys.remove(poller, w.extra.self)
		}
	} else if !wasTracked {
		ex := w.ensureExtra()
		if ex.self == (weak.Pointer[weakEntries]{}) {
			ex.self = weak.Make(w)
		}
		t.addKey(poller, ex.self)
	}
}

// set reports whether the previous value needed table cleanup.
func (w *weakEntries) set(poller *Poller, t *WeakTable, k *Object, v Value, primitive bool) bool {
	ex := w.extra
	if ex != nil && ex.self != (weak.Pointer[weakEntries]{}) {
		ex.mu.Lock()
		defer ex.mu.Unlock()
	}
	if w.firstTable == t.self {
		wasTracked := !isWeakPrimitive(w.first)
		w.first = v
		return wasTracked
	}
	if w.firstTable.Value() == nil {
		// This table might already have an entry outside the inline slot.
		var wasTracked bool
		if ex != nil && (t.prims != nil || ex.rest != nil) {
			if _, wasTracked = ex.rest[t.self]; wasTracked {
				ex.deleteRest(poller, t.self)
			}
			t.deletePrim(poller, ex)
		}
		w.firstTable = t.self
		w.first = v
		return wasTracked
	}

	ex = w.ensureExtra()
	_, wasTracked := ex.rest[t.self]
	if primitive {
		if wasTracked {
			ex.deleteRest(poller, t.self)
		}
		if ex.keyHash == 0 {
			ex.initKey(k)
		}
		t.setPrim(poller, ex, v)
		return wasTracked
	}
	t.deletePrim(poller, ex)
	ex.setRest(t.self, v)
	return wasTracked
}

// Delete deletes the entry with the key k and reports whether there was one.
func (t *WeakTable) Delete(k Value) bool {
	w := k.o.weak()
	if w == nil || t.self == (weak.Pointer[WeakTable]{}) {
		return false
	}
	defer runtime.KeepAlive(t)
	poller := objectPoller(k.o)
	deleted, tracked := w.delete(poller, t.self)
	if tracked {
		t.keys.remove(poller, w.extra.self)
	}
	return deleted || t.deletePrim(poller, w.extra)
}

// delete reports whether it deleted an entry and whether that entry needed table cleanup.
func (w *weakEntries) delete(poller *Poller, table weak.Pointer[WeakTable]) (bool, bool) {
	ex := w.extra
	if ex != nil && ex.self != (weak.Pointer[weakEntries]{}) {
		ex.mu.Lock()
		defer ex.mu.Unlock()
	}
	if w.firstTable == table {
		tracked := !isWeakPrimitive(w.first)
		w.firstTable = weak.Pointer[WeakTable]{}
		w.first = Undefined
		return true, tracked
	}
	if ex != nil {
		if _, ok := ex.rest[table]; ok {
			ex.deleteRest(poller, table)
			return true, true
		}
	}
	return false, false
}
