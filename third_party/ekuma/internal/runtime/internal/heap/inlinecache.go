// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import "github.com/hajimehoshi/ekuma/internal/poll"

// Kinds of inline cache entries.
const (
	cacheNone uint8 = iota

	// CacheOwn: the property is in slot of the receiver.
	CacheOwn

	// CacheProto: ref points to an inherited data slot or the undefined slot for a cached miss.
	CacheProto

	// CacheGetter and CacheSetter: holder is the function to call.
	CacheGetter
	CacheSetter

	// CacheOwnGetter: the property is an accessor in slot of the receiver, whose getter is called.
	CacheOwnGetter

	// CacheAdd: a store adds the property and moves the receiver to the shape next.
	CacheAdd
)

// CacheEntry is what an inline cache remembers about one receiver shape.
type CacheEntry struct {
	// shape is the shape of the receiver the entry is valid for.
	shape *Shape
	kind  uint8
	slot  int32

	holder *Object

	// epoch is the value of [SpaceProtoEpoch] the entry was filled at.
	epoch uint64

	next *Shape

	ref *Value
}

func (e *CacheEntry) Shape() *Shape   { return e.shape }
func (e *CacheEntry) Kind() uint8     { return e.kind }
func (e *CacheEntry) Slot() int32     { return e.slot }
func (e *CacheEntry) Holder() *Object { return e.holder }
func (e *CacheEntry) Epoch() uint64   { return e.epoch }
func (e *CacheEntry) Next() *Shape    { return e.next }
func (e *CacheEntry) Ref() *Value     { return e.ref }

// setOwn records an own property at slot for shape s.
func (e *CacheEntry) setOwn(s *Shape, slot int32) {
	*e = CacheEntry{
		shape: s,
		kind:  CacheOwn,
		slot:  slot,
	}
}

// setInheritedOwn records an own property at slot for shape s that also depends on
// prototype-chain invariants at epoch.
func (e *CacheEntry) setInheritedOwn(s *Shape, slot int32, epoch uint64) {
	*e = CacheEntry{
		shape: s,
		kind:  CacheOwn,
		slot:  slot,
		epoch: epoch,
	}
	if s.private {
		s.renewOnAdd = true
	}
}

// setOwnGetter records an own accessor property at slot for shape s.
func (e *CacheEntry) setOwnGetter(s *Shape, slot int32) {
	*e = CacheEntry{
		shape: s,
		kind:  CacheOwnGetter,
		slot:  slot,
	}
}

// setProto records an inherited data slot or cached miss ref for shape s at epoch.
func (e *CacheEntry) setProto(s *Shape, ref *Value, epoch uint64) {
	*e = CacheEntry{
		shape: s,
		kind:  CacheProto,
		epoch: epoch,
		ref:   ref,
	}
	if s.private {
		s.renewOnAdd = true
	}
}

// setGetter records an inherited getter for shape s at epoch.
func (e *CacheEntry) setGetter(s *Shape, getter *Object, epoch uint64) {
	*e = CacheEntry{
		shape:  s,
		kind:   CacheGetter,
		holder: getter,
		epoch:  epoch,
	}
	if s.private {
		s.renewOnAdd = true
	}
}

// setSetter records an inherited setter for shape s at epoch.
func (e *CacheEntry) setSetter(s *Shape, setter *Object, epoch uint64) {
	*e = CacheEntry{
		shape:  s,
		kind:   CacheSetter,
		holder: setter,
		epoch:  epoch,
	}
	if s.private {
		s.renewOnAdd = true
	}
}

// setAdd records a property addition from shape old to shape next at epoch.
func (e *CacheEntry) setAdd(old, next *Shape, epoch uint64) {
	*e = CacheEntry{
		shape: old,
		kind:  CacheAdd,
		epoch: epoch,
		next:  next,
	}
}

// setInstanceShape records the prototype and initial instance shape on an own-prototype cache entry.
func (e *CacheEntry) setInstanceShape(proto *Object, next *Shape) {
	if ValidateExec && e.kind != CacheOwn {
		panic("storage: SetInstanceShape on non-CacheOwn entry")
	}
	e.holder = proto
	e.next = next
}

// RealmCanCacheShape reports whether s may be stored in an inline cache belonging to r without
// retaining a foreign realm.
func RealmCanCacheShape(r *RealmPart, s *Shape) bool {
	var pacer poll.Pacer
	for cur := s; cur != nil; {
		if cur.realm != nil && cur.realm != r {
			return false
		}
		p := cur.proto
		if p == nil {
			break
		}
		pacer.Step(&s.space.Poller)
		cur = p.shape
	}
	return true
}

// RealmCanCacheObject reports whether o may be referenced from an inline cache belonging to r without
// retaining a foreign realm.
func RealmCanCacheObject(r *RealmPart, o *Object) bool {
	return o == nil || RealmCanCacheShape(r, o.shape)
}

// RealmCanCacheReadSlot reports whether caching a read of p on start/holder in an inline cache
// belonging to r will not retain a foreign realm.
func RealmCanCacheReadSlot(r *RealmPart, start, holder *Object, p Prop) bool {
	if !RealmCanCacheShape(r, start.shape) || !RealmCanCacheObject(r, holder) {
		return false
	}
	if p.flags&FlagAccessor != 0 && holder != start {
		if g := ObjectAccessorAt(holder, p.slot).getter; g != nil && !RealmCanCacheObject(r, g) {
			return false
		}
	}
	return true
}

// PropCache holds two inline entries for a property access site and records additional
// receiver shapes (including a 4-slot polymorphic cache) in reads.
type PropCache struct {
	first  CacheEntry
	second CacheEntry
	reads  *namedReads
}

func (c *PropCache) First() *CacheEntry  { return &c.first }
func (c *PropCache) Second() *CacheEntry { return &c.second }

func (c *PropCache) Shape() *Shape   { return c.first.shape }
func (c *PropCache) Kind() uint8     { return c.first.kind }
func (c *PropCache) Slot() int32     { return c.first.slot }
func (c *PropCache) Holder() *Object { return c.first.holder }
func (c *PropCache) Epoch() uint64   { return c.first.epoch }
func (c *PropCache) Next() *Shape    { return c.first.next }
func (c *PropCache) Ref() *Value     { return c.first.ref }

func (c *PropCache) SetOwn(s *Shape, slot int32) { c.first.setOwn(s, slot) }
func (c *PropCache) setInheritedOwn(s *Shape, slot int32, epoch uint64) {
	c.first.setInheritedOwn(s, slot, epoch)
}
func (c *PropCache) setOwnGetter(s *Shape, slot int32) { c.first.setOwnGetter(s, slot) }
func (c *PropCache) setProto(s *Shape, ref *Value, epoch uint64) {
	c.first.setProto(s, ref, epoch)
}
func (c *PropCache) setGetter(s *Shape, getter *Object, epoch uint64) {
	c.first.setGetter(s, getter, epoch)
}
func (c *PropCache) SetSetter(s *Shape, setter *Object, epoch uint64) {
	c.first.setSetter(s, setter, epoch)
}
func (c *PropCache) SetAdd(old, next *Shape, epoch uint64) { c.first.setAdd(old, next, epoch) }
func (c *PropCache) SetInstanceShape(proto *Object, next *Shape) {
	c.first.setInstanceShape(proto, next)
}
func (c *PropCache) AddTo(o *Object, v Value) { c.first.AddTo(o, v) }

// Entry returns the inline entry for s, or nil on a miss.
func (c *PropCache) Entry(s *Shape) *CacheEntry {
	if c.first.shape == s {
		return &c.first
	}
	if c.second.shape == s {
		return &c.second
	}
	return nil
}

// EntryPoly returns the inline or polymorphic entry for s, or nil on a miss.
func (c *PropCache) EntryPoly(s *Shape) *CacheEntry {
	if e := c.Entry(s); e != nil {
		return e
	}
	if p := c.Overflow(); p != nil {
		return p.Entry(s)
	}
	return nil
}

// Overflow returns the additional cache entries, or nil if there are none.
func (c *PropCache) Overflow() *cacheOverflow {
	if c.reads != nil {
		return c.reads.poly
	}
	return nil
}

type cacheOverflow struct {
	entries [4]CacheEntry
}

// Entry returns the cached entry for s, or nil on a miss.
func (p *cacheOverflow) Entry(s *Shape) (match *CacheEntry) {
	for i := range p.entries {
		if p.entries[i].shape == s {
			return &p.entries[i]
		}
	}
	return
}

// LookupRead returns the remembered holder and property for o in sp, if any.
// refill reports whether the caller should promote the hit into the inline cache entries,
// and rotate reports whether the promotion should rotate displaced entries into the polymorphic cache.
func (c *PropCache) LookupRead(sp *Space, o *Object) (holder *Object, prop Prop, ok, refill, rotate bool) {
	r := c.reads
	if r == nil || r.space != sp || r.epoch != sp.protoEpoch {
		return nil, Prop{}, false, false, false
	}
	if o == nil || o.kind != KindObject || o.class != ClassObject || o.flags&objExotic != 0 || o.shape.space != sp {
		return nil, Prop{}, false, false, false
	}
	id := o.shape.readID
	e, found := r.shapes[id]
	if !found || e.count != o.shape.count {
		return nil, Prop{}, false, false, false
	}
	h := o
	for i := range e.depth {
		PollerPollAtIndex(&sp.Poller, int64(i))
		h = h.shape.proto
	}
	r.hits++
	rotate = r.hits&63 == 0
	refill = r.lastID == id || rotate
	r.lastID = id
	return h, e.Prop, true, refill, rotate
}

// namedReads holds the locations of properties read at a site with several receiver shapes.
// shapes does not keep shapes, their prototypes or their property values alive; poly holds up
// to four strong CacheEntry records for the fast path.
type namedReads struct {
	poly   *cacheOverflow
	space  *Space
	shapes map[uint32]namedRead
	epoch  uint64
	lastID uint32
	hits   uint8
}

type namedRead struct {
	// depth counts the prototype links to the holder. count detects properties added
	// to the receiver while it keeps its private shape.
	depth int32
	count int32
	Prop
}

// GlobalCache is the inline cache of an instruction that accesses a global variable. holder is
// the global object of the realm, or nil. While its shape matches, the binding exists.
// A resolution caches existence alone. Reads and writes also cache the initialized slot
// in ref, and writes only cache writable bindings.
//
// Declaring a global lexical binding or invalidating a cached global slot changes the
// global object's shape.
type GlobalCache struct {
	shape  *Shape
	ref    *Value
	holder *Object
}

func (c *GlobalCache) Shape() *Shape   { return c.shape }
func (c *GlobalCache) Ref() *Value     { return c.ref }
func (c *GlobalCache) Holder() *Object { return c.holder }

// SetGlobal records that the global binding exists on global with shape s.
func (c *GlobalCache) SetGlobal(global *Object, s *Shape) {
	*c = GlobalCache{
		shape:  s,
		holder: global,
	}
}

// Keep saves the current entry before c is filled for shape. It reports whether this
// displaces an entry for a third distinct shape.
func (c *PropCache) Keep(shape *Shape) bool {
	if c.first.shape == nil || c.first.shape == shape {
		return false
	}
	previous := c.second.shape
	if previous != nil && previous != shape && previous != c.first.shape {
		r := c.reads
		if r == nil {
			r = &namedReads{}
			c.reads = r
		}
		p := r.poly
		if p == nil {
			p = new(cacheOverflow)
			r.poly = p
		}
		// Keep poly deduplicated and shift displaced entry to front.
		idx := len(p.entries) - 1
		for j := range p.entries {
			if p.entries[j].shape == shape || p.entries[j].shape == previous {
				idx = j
				break
			}
		}
		for j := idx; j > 0; j-- {
			p.entries[j] = p.entries[j-1]
		}
		p.entries[0] = c.second
	}
	c.second = c.first
	return previous != nil && previous != shape && previous != c.first.shape
}

// RememberRead records the location of p for subsequent reads from start's shape.
func (c *PropCache) RememberRead(sp *Space, start, holder *Object, p Prop) {
	s := start.shape
	if s.readID == 0 {
		if sp.lastReadShapeID == ^uint32(0) {
			return
		}
		sp.lastReadShapeID++
		s.readID = sp.lastReadShapeID
	}
	r := c.reads
	if r == nil {
		r = &namedReads{
			shapes: make(map[uint32]namedRead),
		}
		c.reads = r
	} else if r.shapes == nil {
		r.shapes = make(map[uint32]namedRead)
	}
	if r.space != sp || r.epoch != sp.protoEpoch || len(r.shapes) >= 64 {
		clear(r.shapes)
		r.space = sp
		r.epoch = sp.protoEpoch
	}
	var depth int32
	for h := start; h != holder; h = h.shape.proto {
		PollerPollAtIndex(&sp.Poller, int64(depth))
		depth++
	}
	r.shapes[s.readID] = namedRead{
		depth: depth,
		count: s.count,
		Prop:  p,
	}
}

// OwnValue returns the value or the accessors that e, an entry for an own property, remembers
// of o, whose shape is that of e.
func (e *CacheEntry) OwnValue(o *Object) Value {
	return *o.slotAt(int(e.slot))
}

// RememberAbsent records that a receiver with the shape s has no property of the name.
func (c *PropCache) RememberAbsent(sp *Space, s *Shape) {
	c.Keep(s)
	c.first.setProto(s, sp.missHolder.slotAt(0), sp.protoEpoch)
}

// Remember records that a binding of the realm with the global object global is p of holder,
// which is global or the global lexical bindings.
func (c *GlobalCache) Remember(global, holder *Object, p Prop) {
	*c = GlobalCache{
		shape:  global.shape,
		ref:    holder.slotAt(int(p.slot)),
		holder: global,
	}
}

// AddTo adds the property that e, an entry that adds one, remembers to o, whose shape is that of
// e, with the value v.
func (e *CacheEntry) AddTo(o *Object, v Value) {
	o.ensureArraySlotMeta()
	o.shape = e.next
	o.appendSlot(v)
}

// CorruptCaches modifies the inline caches of p so that validation checks fail.
func (p *FuncProto) CorruptCaches(f *Object) {
	for i := range p.caches {
		e := &p.caches[i].first
		switch e.kind {
		case CacheOwn:
			e.slot ^= 1
		case CacheProto:
			v := *e.ref
			e.ref = &v
		case CacheGetter, CacheSetter:
			e.holder = f
		case CacheAdd:
			e.next = e.shape
		}
	}
	for i := range p.globals {
		if c := &p.globals[i]; c.ref != nil {
			v := *c.ref
			c.ref = &v
		}
	}
}
