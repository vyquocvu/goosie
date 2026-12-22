// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"maps"
	"slices"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

type Prop struct {
	slot  int32
	flags uint8
}

func (p Prop) Slot() int32  { return p.slot }
func (p Prop) Flags() uint8 { return p.flags }

type shapeKey struct {
	key   *Object
	flags uint8
}

// transitionKey identifies a transition in [transitionTable.rest] without keeping the key alive
// or taking a weak pointer to shared strings.
type transitionKey struct {
	keyID uint64
	flags uint8
}

// PrivateShapeThreshold is the number of properties above which an object stops sharing its shape.
const PrivateShapeThreshold = 128

// A shapeFamily determines which receivers can share a tree of named property layouts.
type shapeFamily uint8

const (
	OrdinaryRoot shapeFamily = iota
	ArrayRoot
	typedArrayRoot
	LazyFunctionRoot
	// These families start a separate tree for each request.
	DelegatedRoot
	primitiveStringRoot
)

// Shape describes the layout of an object: which property lives in which slot, and the prototype.
//
// The root fixes the creation realm, prototype, and behavior of named properties. Objects built
// from that root by adding the same properties in the same order share a shape, until one
// gets a private shape, which is changed in place.
//
// A shared shape never changes, so an inline cache that remembers one stays valid for as long
// as the prototypes it looked through keep their properties.
type Shape struct {
	id uint64

	// space and realm identify where the objects with this shape were created.
	space *Space
	realm *RealmPart

	proto  *Object
	parent *Shape
	root   *Shape

	// key is the property this shape adds to parent, stored in slot count-1.
	// It is an interned string or a symbol.
	key    *Object
	flags  uint8
	family shapeFamily

	// enumerable tells whether a shared shape has an enumerable property whose key is a
	// string, once that is known: one of the enumerable* values.
	enumerable uint8

	count int32

	// table maps every property of the shape to its slot. A private shape always has one.
	// A shared shape with more than smallShapeSize properties builds it on first lookup,
	// or takes it over from its parent.
	table map[*Object]Prop

	// transitions maps a property to the shared shape that adds it to this one.
	transitions transitionTable

	// small lists the properties of a shared shape with at most smallShapeSize properties,
	// by slot. It is nil for any other shape.
	small []shapeEntry

	private bool

	// renewOnAdd is set on a private shape when a cache relies on a key being absent.
	// Adding a property must then give the object a new shape.
	renewOnAdd bool

	// flatBased is set for a shared shape without parent that has properties of its own
	// (see [SpaceFinishBuiltins]) and for the shapes that add properties to it. Such a shape with
	// more than smallShapeSize properties keeps a table from the start.
	flatBased bool

	// plainData is set when every transition from root to this shape added a string-keyed
	// property with FlagsData.
	plainData bool

	// extraSlots is the number of extra property slots reserved for new instances of this shape,
	// up to maxInstanceSlots.
	extraSlots uint8

	// transSlot indexes [Space.transCache] for fast lookup of a recent transition from
	// this shape.
	transSlot uint8

	// allocCount counts instances allocated at this shape, modulo 256, to pace extraSlots checks.
	allocCount uint8

	// extraEpoch is the GC epoch in which extraSlots was last checked.
	extraEpoch uint32

	// sample is a weakly-held recent instance allocated at this shape, used to measure the
	// actual property count reached by typical instances.
	sample weak.Pointer[Object]

	// readID identifies this shape in its agent's megamorphic read caches. Zero is unassigned.
	readID uint32

	// samplePeak is the largest property count observed on sample before a property deletion,
	// up to maxInstanceSlots.
	samplePeak uint8

	// order lists the keys of a private shape in insertion order, at the indices of their
	// slots. A deleted key leaves nil behind until the shape is compacted, so count is the number
	// of keys and len(order) the number of slots.
	order []*Object

	// deletion is the result of the last deletion of a property from a shared shape, or nil.
	deletion *deletion
}

func (s *Shape) Space() *Space        { return s.space }
func (s *Shape) Realm() *RealmPart    { return s.realm }
func (s *Shape) Proto() *Object       { return s.proto }
func (s *Shape) Count() int32         { return s.count }
func (s *Shape) Private() bool        { return s.private }
func (s *Shape) Family() shapeFamily  { return s.family }
func (s *Shape) TransitionCount() int { return s.transitions.len() }
func (s *Shape) OrderCap() int        { return cap(s.order) }

// AppendEnumerableKeys appends the enumerable string keys of s to keys in property order.
func (s *Shape) AppendEnumerableKeys(keys []PropKey) []PropKey {
	if s.private {
		for i, end := range poll.Ranges(s.space, len(s.order), poll.Interval) {
			keys = appendEnumerableNames(keys, s, s.order[i:end])
		}
		return keys
	}
	// The chain of a shared shape lists its keys from the last one.
	base := len(keys)
	keys = slices.Grow(keys, int(s.count))[:base+int(s.count)]
	t := s
	for ; t.parent != nil; t = t.parent {
		keys[base+int(t.count)-1] = enumerableKey(t.key, t.flags)
	}
	for _, e := range t.small {
		keys[base+int(e.slot)] = enumerableKey(e.key, e.flags)
	}
	for key, p := range t.table {
		keys[base+int(p.slot)] = enumerableKey(key, p.flags)
	}
	n := base
	for _, k := range keys[base:] {
		if k.key != nil {
			keys[n] = k
			n++
		}
	}
	clear(keys[n:])
	return keys[:n]
}

// deletion is the shared shape that deleting the property key from a shared shape gives.
type deletion struct {
	key          *Object
	shape        weak.Pointer[Shape]
	slot         int32
	configurable bool
}

// shapeEntry is a property of a shape and where it is.
type shapeEntry struct {
	key *Object
	Prop
}

// transCacheEntry caches one recent shape transition in [Space.transCache].
// The table itself is held weakly so garbage collection clears all cached references.
type transCacheEntry struct {
	from  *Shape
	key   *Object
	to    *Shape
	flags uint8
}

// transitionTable maps a property to the shared shape that adds it to a shape.
// The zero value is an empty table.
type transitionTable struct {
	// only is the shape of the sole transition while there is only one, and zero otherwise.
	// Its key and flags are the key of the transition.
	only weak.Pointer[Shape]

	// rest holds the transitions once there is more than one.
	rest sweptTable[transitionKey, Shape]
}

// get returns the shape under key and flags, or nil.
func (t *transitionTable) get(key *Object, flags uint8) *Shape {
	if s := t.only.Value(); s != nil {
		if s.key == key && s.flags == flags {
			return s
		}
		return nil
	}
	if t.rest.entries == nil {
		return nil
	}
	return t.rest.get(transitionKey{
		keyID: key.propertyKeyID(),
		flags: flags,
	})
}

// put adds s under the key that s adds to its parent, which the table must not have.
func (t *transitionTable) put(s *Shape) {
	if t.rest.entries == nil {
		only := t.only.Value()
		if only == nil {
			t.only = weak.Make(s)
			return
		}
		t.only = weak.Pointer[Shape]{}
		t.rest.put(transitionKey{
			keyID: only.key.propertyKeyID(),
			flags: only.flags,
		}, only, transitionsMinSweep, true, nil)
	}
	if len(ObjectRawString(s.key)) > largeInternedBytes && len(t.rest.entries) > 0 && currentGCEpoch() != t.rest.epoch {
		t.rest.sweep(nil)
	}
	t.rest.put(transitionKey{
		keyID: s.key.propertyKeyID(),
		flags: s.flags,
	}, s, transitionsMinSweep, true, nil)
}

// empty reports whether no transition was ever added.
func (t *transitionTable) empty() bool {
	return t.only == (weak.Pointer[Shape]{}) && t.rest.entries == nil
}

// len returns the number of entries.
func (t *transitionTable) len() int {
	if t.only.Value() != nil {
		return 1
	}
	return len(t.rest.entries)
}

// transitionsMinSweep is the default minimum number of transitions from one shape before its
// table is swept on insertion; long keys may trigger an earlier sweep.
const transitionsMinSweep = 8

// smallShapeSize is the number of properties up to which a shared shape is searched linearly.
const smallShapeSize = 8

func (s *Shape) Lookup(key *Object) (Prop, bool) {
	if s.small == nil {
		if s.table == nil {
			s.table = make(map[*Object]Prop, s.count)
			for t := s; t.parent != nil; t = t.parent {
				s.table[t.key] = Prop{
					slot:  t.count - 1,
					flags: t.flags,
				}
			}
		}
		p, ok := s.table[key]
		return p, ok
	}
	for _, e := range s.small {
		if e.key == key {
			return e.Prop, true
		}
	}
	return Prop{}, false
}

// Keys returns the property keys in insertion order. The result must not be modified.
func (s *Shape) Keys() []*Object {
	if s.private {
		if len(s.order) != int(s.count) {
			keys := poll.MakeSliceCap[*Object](&s.space.Poller, 0, int(s.count))
			for i, k := range s.order {
				PollerPollAtIndex(&s.space.Poller, int64(i))
				if k != nil {
					keys = append(keys, k)
				}
			}
			return keys
		}
		return s.order
	}
	return s.sharedKeys()
}

// sharedKeys returns the property keys of a shared shape in insertion order.
func (s *Shape) sharedKeys() []*Object {
	keys := make([]*Object, s.count)
	t := s
	for ; t.parent != nil; t = t.parent {
		keys[t.count-1] = t.key
	}
	// A shared shape without parent may have properties of its own: see [SpaceFinishBuiltins].
	for _, e := range t.small {
		keys[e.slot] = e.key
	}
	for k, p := range t.table {
		keys[p.slot] = k
	}
	return keys
}

// StringKeys returns the property keys of s that are strings, in insertion order.
func (s *Shape) StringKeys() []PropKey {
	if s.private {
		keys := poll.MakeSliceCap[PropKey](&s.space.Poller, 0, int(s.count))
		for i, k := range s.order {
			PollerPollAtIndex(&s.space.Poller, int64(i))
			if k != nil && k.kind == KindString {
				keys = append(keys, NamedKey(k))
			}
		}
		return keys
	}
	keys := poll.MakeSlice[PropKey](&s.space.Poller, int(s.count))
	t := s
	for ; t.parent != nil; t = t.parent {
		keys[t.count-1] = NamedKey(t.key)
	}
	for _, e := range t.small {
		keys[e.slot] = NamedKey(e.key)
	}
	for k, p := range t.table {
		keys[p.slot] = NamedKey(k)
	}
	return slices.DeleteFunc(keys, PropKey.IsSymbol)
}

// Values of Shape.enumerable.
const (
	enumerableUnknown uint8 = iota
	enumerableNone
	enumerableSome
)

// HasEnumerableString reports whether s has an enumerable property whose key is a string, checking
// for an interruption while it looks at many.
func (s *Shape) HasEnumerableString() bool {
	if s.private {
		var n int
		for k, p := range s.table {
			if isEnumerableString(k, p.flags) {
				return true
			}
			if n++; n%poll.Interval == 0 {
				s.space.Poll()
			}
		}
		return false
	}
	// A shared shape does not change.
	if s.enumerable == enumerableUnknown {
		s.enumerable = enumerableNone
		if s.sharedHasEnumerableString() {
			s.enumerable = enumerableSome
		}
	}
	if ValidateExec {
		s.checkEnumerable()
	}
	return s.enumerable == enumerableSome
}

// sharedHasEnumerableString reports whether the shared shape s has an enumerable property
// whose key is a string.
func (s *Shape) sharedHasEnumerableString() bool {
	t := s
	for ; t.parent != nil; t = t.parent {
		if isEnumerableString(t.key, t.flags) {
			return true
		}
	}
	// A shared shape without parent may have properties of its own: see [SpaceFinishBuiltins].
	for _, e := range t.small {
		if isEnumerableString(e.key, e.flags) {
			return true
		}
	}
	for k, p := range t.table {
		if isEnumerableString(k, p.flags) {
			return true
		}
	}
	return false
}

// transCacheCheckInterval is the number of transition cache hits between GC epoch checks.
// It must be a power of two.
const transCacheCheckInterval = 4096

// With returns the shared shape that has key in addition to the properties of s.
func (s *Shape) With(key *Object, flags uint8) *Shape {
	sp := s.space
	if sp != nil {
		if cache := sp.transCache; cache != nil {
			e := &cache[s.transSlot]
			if e.from == s && e.key == key && e.flags == flags {
				sp.transCacheHits++
				if sp.transCacheHits&(transCacheCheckInterval-1) == 0 {
					sp.checkTransCacheEpoch()
				}
				return e.to
			}
		}
	}
	if t := s.transitions.get(key, flags); t != nil {
		if sp != nil {
			sp.putTransCache(s, key, t, flags)
		}
		return t
	}
	var transSlot uint8
	if sp != nil {
		sp.nextTransSlot++
		if sp.nextTransSlot == 0 && sp.transCache != nil {
			sp.checkTransCacheEpoch()
		}
		transSlot = sp.nextTransSlot
	}
	t := &Shape{
		id:        sp.allocShapeID(),
		space:     sp,
		realm:     s.realm,
		proto:     s.proto,
		family:    s.family,
		parent:    s,
		root:      s.root,
		key:       key,
		flags:     flags,
		count:     s.count + 1,
		plainData: s.plainData && flags == FlagsData && key.kind == KindString,
		transSlot: transSlot,
	}
	if t.count <= smallShapeSize {
		t.small = append(make([]shapeEntry, 0, t.count), s.small...)
		t.small = append(t.small, shapeEntry{
			key:   key,
			slot:  s.count,
			flags: flags,
		})
	}
	switch {
	case s.flatBased:
		t.flatBased = true
		if t.small == nil {
			// The chain of t does not list the properties of its base, so t cannot build its
			// table from the chain.
			t.table = make(map[*Object]Prop, t.count)
			maps.Copy(t.table, s.table)
			for _, e := range s.small {
				t.table[e.key] = e.Prop
			}
			t.table[key] = Prop{
				slot:  s.count,
				flags: flags,
			}
		}
	case s.table != nil && s.transitions.empty() && !s.private:
		// An object that gains properties one by one looks each intermediate shape up once, so the
		// first child takes over the table, and s builds a new one only if it is looked up again.
		t.table, s.table = s.table, nil
		t.table[key] = Prop{
			slot:  s.count,
			flags: flags,
		}
	}
	s.transitions.put(t)
	d := 1
	for p := s; p != nil && d <= maxInstanceSlots; p = p.parent {
		p.extraSlots = max(p.extraSlots, uint8(d))
		d++
	}
	return t
}

func (sp *Space) checkTransCacheEpoch() *[256]transCacheEntry {
	if ep := currentGCEpoch(); ep != sp.transCacheEpoch {
		sp.transCache = nil
		sp.transCacheWeak = weak.Pointer[[256]transCacheEntry]{}
		sp.transCacheEpoch = ep
		return nil
	}
	return sp.transCache
}

func (sp *Space) putTransCache(from *Shape, key *Object, to *Shape, flags uint8) {
	if sp.transCacheSkip > 0 {
		sp.transCacheSkip--
		return
	}
	sp.transCachePuts++
	if sp.transCachePuts >= 16 {
		churning := uint16(sp.transCacheHits-sp.transCacheHitsAtPuts) < 64
		sp.transCachePuts = 0
		sp.transCacheHitsAtPuts = sp.transCacheHits
		if churning {
			if cache := sp.transCache; cache != nil {
				clear(cache[:])
				sp.transCache = nil
			}
			sp.transCacheSkip = 255
			return
		}
		if sp.transCache != nil {
			sp.checkTransCacheEpoch()
		}
	}
	cache := sp.transCache
	if cache == nil {
		ep := currentGCEpoch()
		if ep != sp.transCacheEpoch {
			sp.transCacheWeak = weak.Pointer[[256]transCacheEntry]{}
			sp.transCacheEpoch = ep
		}
		if cache = sp.transCacheWeak.Value(); cache == nil {
			cache = new([256]transCacheEntry)
			sp.transCacheWeak = weak.Make(cache)
		}
		sp.transCache = cache
	}
	cache[from.transSlot] = transCacheEntry{
		from:  from,
		key:   key,
		to:    to,
		flags: flags,
	}
}

// recordSamplePeak records oldCount on an ancestor shape whose sampled instance is o,
// so deleting a temporary property does not understate the peak slot count reached by o.
func (s *Shape) recordSamplePeak(o *Object, oldCount int32) {
	for p := s; p != nil && oldCount-p.count <= maxInstanceSlots; p = p.parent {
		if p.sample != (weak.Pointer[Object]{}) && p.sample.Value() == o {
			p.samplePeak = max(p.samplePeak, uint8(min(oldCount, maxInstanceSlots)))
			return
		}
	}
}

// checkExtraSlots updates extraSlots from a previously sampled instance or, when no live sample
// is available, from the live shape transition tree. It returns whether the caller should record
// the newly allocated instance as the next sample.
func (s *Shape) checkExtraSlots() bool {
	peak := int(s.samplePeak)
	s.samplePeak = 0
	if prev := s.sample.Value(); prev != nil {
		s.sample = weak.Pointer[Object]{}
		prev.pinned &^= pinnedSampled
		peak = max(peak, int(prev.shape.count))
		used := max(peak-int(s.count), 0)
		s.extraSlots = uint8(min(used, maxInstanceSlots))
		s.extraEpoch = currentGCEpoch()
		return false
	}
	if peak > 0 {
		s.sample = weak.Pointer[Object]{}
		used := max(peak-int(s.count), 0)
		s.extraSlots = uint8(min(used, maxInstanceSlots))
		s.extraEpoch = currentGCEpoch()
		return false
	}
	ep := currentGCEpoch()
	if ep == s.extraEpoch {
		return false
	}
	s.refreshExtraSlots()
	if s.extraSlots == 0 {
		s.extraEpoch = ep
		return false
	}
	return true
}

// refreshExtraSlots recomputes extraSlots by walking live transitions from s.
func (s *Shape) refreshExtraSlots() {
	var n uint8
	var pacer poll.Pacer
	for t := s; n < maxInstanceSlots; {
		pacer.Step(&s.space.Poller)
		next := t.transitions.only.Value()
		if next != nil {
			n++
			t = next
			continue
		}
		if t.transitions.rest.entries != nil {
			var best uint8
			for _, ref := range t.transitions.rest.entries {
				pacer.Step(&s.space.Poller)
				c := ref.strong
				if c == nil {
					c = ref.weak.Value()
				}
				if c != nil {
					best = max(best, 1+c.extraSlots)
				}
			}
			n = min(n+best, maxInstanceSlots)
		}
		break
	}
	s.extraSlots = n
}

// maxReadded is the largest number of properties after a deleted one for which the deletion
// gives a shared shape.
const maxReadded = 16

// without returns the shared shape with the properties of the shared shape s other than key, in
// the same order and with the same attributes. It returns nil when the chain of s does not add
// key or adds more than maxReadded properties after it.
func (s *Shape) without(key *Object) *Shape {
	if d := s.deletion; d != nil && d.key == key {
		if t := d.shape.Value(); t != nil {
			return t
		}
	}
	// The properties after key, from the last one. Each can make a shape that the tree of shapes
	// did not have yet.
	var buf [maxReadded]shapeKey
	later := buf[:0]
	p := s
	for p != nil && p.key != key {
		if len(later) == maxReadded {
			return nil
		}
		later = append(later, shapeKey{
			key:   p.key,
			flags: p.flags,
		})
		p = p.parent
	}
	if p == nil {
		return nil
	}
	t := p.parent
	for _, k := range slices.Backward(later) {
		t = t.With(k.key, k.flags)
	}
	if s.deletion == nil {
		s.deletion = &deletion{}
	}
	s.deletion.key = key
	s.deletion.shape = weak.Make(t)
	s.deletion.slot = p.count - 1
	s.deletion.configurable = p.flags&FlagConfigurable != 0
	return t
}

// privateCopy returns a private shape with the properties of s in the same slots.
func (s *Shape) privateCopy() *Shape {
	return s.privateCopyBuilt(false, false, false)
}

func (s *Shape) privateCopyBuilt(exact, seal, freeze bool) *Shape {
	if ValidateExec && s.private {
		panic("storage: privateCopyBuilt on private shape")
	}
	hint := int(s.count)
	if !exact {
		hint += 8
	}
	t := &Shape{
		id:      s.space.allocShapeID(),
		space:   s.space,
		realm:   s.realm,
		proto:   s.proto,
		family:  s.family,
		count:   s.count,
		table:   make(map[*Object]Prop, hint),
		private: true,
	}
	if s.count == 0 {
		return t
	}
	order := make([]*Object, s.count)
	cur := s
	for ; cur.parent != nil; cur = cur.parent {
		idx := cur.count - 1
		order[idx] = cur.key
		f := cur.flags
		if seal && cur.key.class != ClassPrivateName {
			f &^= FlagConfigurable
			if freeze && f&FlagAccessor == 0 {
				f &^= FlagWritable
			}
		}
		t.table[cur.key] = Prop{
			slot:  idx,
			flags: f,
		}
	}
	for _, e := range cur.small {
		order[e.slot] = e.key
		f := e.flags
		if seal && e.key.class != ClassPrivateName {
			f &^= FlagConfigurable
			if freeze && f&FlagAccessor == 0 {
				f &^= FlagWritable
			}
		}
		t.table[e.key] = Prop{
			slot:  e.slot,
			flags: f,
		}
	}
	for key, p := range cur.table {
		order[p.slot] = key
		if seal && key.class != ClassPrivateName {
			p.flags &^= FlagConfigurable
			if freeze && p.flags&FlagAccessor == 0 {
				p.flags &^= FlagWritable
			}
		}
		t.table[key] = p
	}
	t.order = order
	return t
}

// ObjectSealOrFreezePlain seals or freezes o in one pass and reports whether it did. It does nothing
// unless o is an ordinary object that has no elements and no sparse storage, is not a global
// object, and has at most [poll.Interval] properties.
func ObjectSealOrFreezePlain(o *Object, frozen bool) bool {
	if o.kind == kindFunction && o.class == ClassFunction && o.flags&objExotic != 0 && o.fn != nil && o.fn.code == nil && !ObjectIsLazyPrototype(o) {
		RealmMaterialize(o.shape.realm, o)
	}
	if (o.kind != KindObject || o.class != ClassObject) && (o.kind != kindFunction || o.class != ClassFunction) {
		return false
	}
	if o.flags&(objExotic|objSparse) != 0 || o.elemsLen != 0 || o.pinned&pinnedGlobalSlots != 0 {
		return false
	}
	s := o.shape
	if s.count > poll.Interval {
		return false
	}
	o.flags |= objNotExtensible
	if !s.private {
		o.shape = s.privateCopyBuilt(true, true, frozen)
		if o.flags&objIsProto != 0 {
			o.shape.space.protoEpoch++
		}
		return true
	}
	changed := false
	for k, p := range s.table {
		if k.class == ClassPrivateName {
			continue
		}
		f := p.flags &^ FlagConfigurable
		if frozen && f&FlagAccessor == 0 {
			f &^= FlagWritable
		}
		if f != p.flags {
			p.flags = f
			s.table[k] = p
			changed = true
		}
	}
	if changed {
		o.shape = s.handOver()
		if o.flags&objIsProto != 0 {
			o.shape.space.protoEpoch++
		}
	}
	return true
}

// handOver returns a new private shape with the properties of the private shape s, which
// it takes from s. Only the object that has s may call it.
func (s *Shape) handOver() *Shape {
	t := &Shape{
		id:      s.space.allocShapeID(),
		space:   s.space,
		realm:   s.realm,
		proto:   s.proto,
		family:  s.family,
		count:   s.count,
		table:   s.table,
		private: true,
		order:   s.order,
	}
	s.table = nil
	s.order = nil
	return t
}

// RealmDateShape returns the shape of a new Date with %Date.prototype% as its prototype.
func RealmDateShape(r *RealmPart) *Shape {
	proto := RealmIntrinsic(r, IntrinsicDatePrototype)
	if s := r.shapes.date; s != nil && s.proto == proto {
		return s
	}
	s := RealmShapeFor(r, proto)
	r.shapes.date = s
	return s
}

// shapeTable holds the shapes that new objects start with.
type shapeTable struct {
	nullProto            [DelegatedRoot]*Shape
	object               *Shape
	array                *Shape
	function             *Shape
	materializedFunction *Shape
	iterResult           *Shape
	arguments            *Shape
	date                 *Shape

	// regExp is the shape of a new RegExp object whose prototype is %RegExp.prototype%,
	// once one was made.
	regExp *Shape

	// proxy is the shape of a new Proxy object. It has no prototype, so that a lookup in shapes
	// stops at a proxy, and only ever gains private names.
	proxy *Shape
}

// newShape returns a new empty shared shape for objects whose prototype is proto.
func (sp *Space) newShape(proto *Object, r *RealmPart, family shapeFamily) *Shape {
	if proto != nil {
		sp.markPrototype(proto)
	}
	sp.nextTransSlot++
	s := &Shape{
		id:        sp.allocShapeID(),
		space:     sp,
		realm:     r,
		proto:     proto,
		family:    family,
		small:     []shapeEntry{},
		plainData: true,
		transSlot: sp.nextTransSlot,
	}
	s.root = s
	return s
}

// RealmShapeFor returns the ordinary root shape in r for prototype proto, which may be nil.
func RealmShapeFor(r *RealmPart, proto *Object) *Shape {
	return SpaceShapeForRealm(r.Space, proto, r)
}

// SpaceShapeForRealm returns the ordinary root shape in r for prototype proto, which may be nil.
func SpaceShapeForRealm(sp *Space, proto *Object, r *RealmPart) *Shape {
	if proto == nil {
		return r.shapes.nullProto[OrdinaryRoot]
	}
	return proto.ensureMeta().protoShapes.forRealm(sp, proto, r, OrdinaryRoot)
}

// SpaceRootShape returns the root shape for receivers of family with the prototype proto in r.
// Receivers of a family before [DelegatedRoot] share it; each call for another family makes a
// new one.
func SpaceRootShape(sp *Space, proto *Object, r *RealmPart, family shapeFamily) *Shape {
	if family == OrdinaryRoot {
		return SpaceShapeForRealm(sp, proto, r)
	}
	if family >= DelegatedRoot {
		return sp.newShape(proto, r, family)
	}
	if proto == nil {
		s := &r.shapes.nullProto[family]
		if *s == nil {
			*s = sp.newShape(nil, r, family)
		}
		return *s
	}
	m := proto.ensureMeta()
	if m.otherProtoShapes == nil {
		m.otherProtoShapes = new([DelegatedRoot - ArrayRoot]prototypeShapeCache)
	}
	return m.otherProtoShapes[family-ArrayRoot].forRealm(sp, proto, r, family)
}

type prototypeShapeCache struct {
	local *Shape
	// A prototype can outlive the realm that created an object with it.
	foreign weak.Pointer[Shape]
}

func (c *prototypeShapeCache) forRealm(sp *Space, proto *Object, r *RealmPart, family shapeFamily) *Shape {
	if proto.shape.realm != r {
		if s := c.foreign.Value(); s != nil && s.realm == r {
			return s
		}
		s := sp.newShape(proto, r, family)
		c.foreign = weak.Make(s)
		return s
	}
	// The shape is stored on proto, so that it and the shapes derived from it are collected
	// together with proto.
	if c.local == nil {
		c.local = sp.newShape(proto, r, family)
	}
	return c.local
}

// RealmFunctionShapeFor returns the root for functions whose initial named properties are still implicit.
func RealmFunctionShapeFor(r *RealmPart, proto *Object) *Shape {
	return SpaceRootShape(r.Space, proto, r, LazyFunctionRoot)
}

// ObjectRenewShape gives o a private shape with the properties of its shape, which no inline cache
// has seen.
func ObjectRenewShape(o *Object) {
	if o.shape.private {
		o.shape = o.shape.handOver()
	} else {
		o.shape = o.shape.privateCopy()
	}
}

// compact removes the deleted slots of the private shape of o.
func (o *Object) compact(poller poll.Poller) {
	s := o.shape
	if !s.private || len(s.order) == int(s.count) {
		return
	}
	o.ensureArraySlotMeta()
	slots := o.slotsSlice()
	n := 0
	for i, k := range s.order {
		if poller != nil && i > 0 && i&(poll.Interval-1) == 0 {
			poller.Poll()
		}
		if k == nil {
			continue
		}
		p := s.table[k]
		p.slot = int32(n)
		s.table[k] = p
		s.order[n] = k
		slots[n] = slots[i]
		n++
	}
	poll.Clear(poller, s.order[n:])
	s.order = s.order[:n]
	o.truncateSlots(n)
}

const minPrivateShrinkCap = 64

// shrinkPrivate rebuilds the table and order slice of o's private shape when the order slice has
// a capacity of at least minPrivateShrinkCap and at most a quarter of it is in use, and then the
// slot buffer of o under the same rule.
func (o *Object) shrinkPrivate() {
	s := o.shape
	if cap(s.order) < minPrivateShrinkCap || len(s.order) > cap(s.order)/4 {
		return
	}
	s.order = poll.ShrinkSlice(&s.space.Poller, s.order, minPrivateShrinkCap-1)
	table := poll.MakeMap[*Object, Prop](&s.space.Poller, len(s.table))
	var n int64
	for k, p := range s.table {
		PollerPollAtIndex(&s.space.Poller, n)
		n++
		table[k] = p
	}
	s.table = table
	if slots := o.slotsSlice(); cap(slots) >= minPrivateShrinkCap && len(slots) <= cap(slots)/4 {
		if len(slots) == 0 {
			o.replaceSlots(nil)
		} else {
			next := poll.MakeSlice[Value](&s.space.Poller, len(slots))
			Copy(&s.space.Poller, next, slots)
			o.replaceSlots(next)
		}
	}
}

// rebuildShape preserves the slots of o when its prototype or named property behavior changes.
func (sp *Space) rebuildShape(o *Object, proto *Object, family shapeFamily) {
	old := o.shape
	if old.private {
		s := old.handOver()
		s.proto = proto
		s.family = family
		if proto != nil {
			sp.markPrototype(proto)
		}
		o.shape = s
		return
	}
	s := SpaceRootShape(sp, proto, old.realm, family)
	for _, k := range old.sharedKeys() {
		p, _ := old.Lookup(k)
		s = s.With(k, p.flags)
	}
	o.shape = s
}

// ObjectMakePrivate gives o a shape of its own, so that no inline cache filled for another object applies to it.
func ObjectMakePrivate(o *Object) {
	if !o.shape.private {
		o.shape = o.shape.privateCopy()
	}
}

// builtinLayout is the state of the creation of the built-in objects.
type builtinLayout struct {
	// building is set between [SpaceStartBuiltins] and [SpaceFinishBuiltins].
	building bool

	// objects are the objects that a property addition gave a private shape while building.
	objects []*Object
}

// SpaceStartBuiltins starts the creation of built-in objects if no creation is in progress.
// The caller that starts creation must end it with [SpaceFinishBuiltins].
func SpaceStartBuiltins(sp *Space) bool {
	if sp.builtins.building {
		return false
	}
	sp.builtins.building = true
	sp.strings.startKeeping()
	return true
}

// SpaceFinishBuiltins ends the creation of the built-in objects.
func SpaceFinishBuiltins(sp *Space) {
	for _, o := range sp.builtins.objects {
		o.shareShape()
	}
	sp.builtins = builtinLayout{}
	sp.strings.endKeeping()
	sp.protoEpoch++
}

// shareShape turns the private shape of o, unless o is not extensible, into a shared shape
// without parent that holds all the properties itself, so that inline caches apply to o. The
// shape must not change afterwards.
func (o *Object) shareShape() {
	s := o.shape
	if !s.private || o.flags&objNotExtensible != 0 {
		return
	}
	o.compact(nil)
	s = o.shape
	// The keys of a private shape are in the order of their slots.
	s.private = false
	s.flatBased = true
	order := s.order
	s.order = nil
	if s.count <= smallShapeSize {
		s.small = make([]shapeEntry, len(order))
		for i, k := range order {
			s.small[i] = shapeEntry{
				key:  k,
				Prop: s.table[k],
			}
		}
		s.table = nil
	}
}
