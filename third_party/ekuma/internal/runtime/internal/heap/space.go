// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"slices"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/regexp"
)

// Space is the state of an agent that its objects and values need: the property keys and the
// strings, the symbols, the shapes that belong to no realm, the epoch and the IDs that the inline
// caches rely on, and the objects that WeakRefs keep alive. The objects of an agent lead to its
// space through their shapes. It also holds what operations on them need besides: the state of
// polling, whether the host set a clock or a time zone, the BigInt bit limit, and the RegExp
// matcher.
//
// It must not refer to the agent, a realm, a frame or an execution context, except that a shape
// records its realm. hostDefinedValue belongs to the host and is opaque to the engine.
type Space struct {
	// Poller comes first, as the interpreter loop reads its flag often.
	Poller

	keys keys

	strings stringTable

	// missHolder holds undefined in its one slot, where the cache entries of properties that
	// were not found point.
	missHolder *Object

	// protoEpoch changes whenever the prototype of an object changes, the properties of a
	// prototype object change, or the slots of a prototype object move.
	protoEpoch uint64

	// protoElemsDirty is set if a prototype may have had a stored index or changed its own
	// prototype.
	protoElemsDirty bool

	lastReadShapeID uint32
	nextShapeID     uint64

	nextTransSlot        uint8
	transCachePuts       uint8
	transCacheSkip       uint8
	transCacheHits       uint16
	transCacheHitsAtPuts uint16
	transCacheEpoch      uint32
	transCache           *[256]transCacheEntry
	transCacheWeak       weak.Pointer[[256]transCacheEntry]

	sparseIndices  sparseIndexCache
	lastSweepEpoch uint32
	deleteTick     uint32

	// indexStrings holds the pre-packed strings of the smallest array indices that were made, by
	// index, and zero values for the others.
	indexStrings []Value

	// symbolShape is the shape of the symbols of the agent. It records the space that they belong
	// to, and no lookup starts from it.
	symbolShape *Shape

	builtins builtinLayout

	// maxBigIntResultBits is the bit limit for checked BigInt results.
	// Tests lower it to exercise overflow with small operands.
	maxBigIntResultBits int64

	// symbolRegistry is the GlobalSymbolRegistry List, by key.
	symbolRegistry symbolRegistry

	// keptObjects is the [[KeptAlive]] list.
	keptObjects keptObjects

	// hasHostClock is set if a host function gives the current time.
	hasHostClock bool

	// hasHostTimeZone is set if the host configured the local time zone.
	hasHostTimeZone bool

	// regExpMatcher matches regular expressions. Nothing that a match runs starts another one.
	regExpMatcher regexp.Matcher

	// hostDefinedValue is the value that [Space.HostDefined] returns.
	hostDefinedValue any
}

func (sp *Space) allocShapeID() uint64 {
	if sp == nil {
		return 0
	}
	sp.nextShapeID++
	return sp.nextShapeID
}

// SpaceInitPrimitiveShapes initializes the agent's realm-independent symbol shape.
func SpaceInitPrimitiveShapes(sp *Space) {
	sp.symbolShape = &Shape{
		id:    sp.allocShapeID(),
		space: sp,
		small: []shapeEntry{},
	}
}

func SpaceMissHolder(sp *Space) *Object              { return sp.missHolder }
func SpaceProtoEpoch(sp *Space) uint64               { return sp.protoEpoch }
func SpaceProtoElemsDirty(sp *Space) bool            { return sp.protoElemsDirty }
func SpaceIndexStrings(sp *Space) []Value            { return sp.indexStrings }
func SpaceSetIndexStrings(sp *Space, s []Value)      { sp.indexStrings = s }
func SpaceMaxBigIntResultBits(sp *Space) int64       { return sp.maxBigIntResultBits }
func SpaceSetMaxBigIntResultBits(sp *Space, n int64) { sp.maxBigIntResultBits = n }
func SpaceHasHostClock(sp *Space) bool               { return sp.hasHostClock }
func SpaceSetHasHostClock(sp *Space, v bool)         { sp.hasHostClock = v }
func SpaceHasHostTimeZone(sp *Space) bool            { return sp.hasHostTimeZone }
func SpaceSetHasHostTimeZone(sp *Space, v bool)      { sp.hasHostTimeZone = v }
func SpaceRegExpMatcher(sp *Space) *regexp.Matcher   { return &sp.regExpMatcher }
func SpaceSetHostDefined(sp *Space, v any)           { sp.hostDefinedValue = v }

// SpaceReleaseTransCache drops the strong pin on the shape transition cache.
func SpaceReleaseTransCache(sp *Space) {
	sp.transCache = nil
}

// CurrentGCEpoch returns the number of completed GC cycles plus one.
func CurrentGCEpoch() uint32 {
	return currentGCEpoch()
}

// SpaceSweepStale advances weak-table sweeping for interned strings and the symbol registry
// when a garbage collection cycle has completed since the last sweep.
func SpaceSweepStale(sp *Space) {
	if cap(sp.sparseIndices.indices) <= maxIdleSparseIndices && !sp.symbolRegistry.hasEntries() && !sp.strings.idleSweepDue() {
		return
	}
	ep := currentGCEpoch()
	if ep == sp.lastSweepEpoch {
		return
	}
	sp.lastSweepEpoch = ep
	// Loading the weak pointer during marking keeps the shape alive for that cycle.
	if cap(sp.sparseIndices.indices) > maxIdleSparseIndices && sp.sparseIndices.shape.Value() == nil {
		sp.sparseIndices = sparseIndexCache{}
	}
	sp.strings.sweepIfNewEpoch(ep)
	sp.symbolRegistry.sweepIfNewEpoch(ep)
}

// HostDefined returns the host-defined value of the agent.
func (sp *Space) HostDefined() any {
	return sp.hostDefinedValue
}

// hostDefined returns the host-defined value of the agent that owns o, or nil for shared values.
func (o *Object) hostDefined() any {
	if o.shape == nil || o.shape.space == nil {
		return nil
	}
	return o.shape.space.hostDefinedValue
}

// ValueHostDefined returns the host-defined value of the agent that owns v, or nil for shared values.
func ValueHostDefined(v Value) any {
	if v.o == nil {
		return nil
	}
	return v.o.hostDefined()
}

// owns reports whether o belongs to the agent of sp or is shared by all agents.
func (sp *Space) owns(o *Object) bool {
	return o.shape == nil || o.shape.space == sp || o.shape.space == nil
}

// SpaceOwnsValue reports whether v belongs to the agent of sp or is shared by all agents.
func SpaceOwnsValue(sp *Space, v Value) bool {
	return v.o == nil || sp.owns(v.o)
}

// SpaceInitMissHolder creates the object that missHolder describes, with the shape s.
func SpaceInitMissHolder(sp *Space, s *Shape) {
	w := &tailObjectWith[[1]Value]{}
	o := w.init()
	o.kind = KindObject
	o.shape = s
	o.pinned = pinnedSlots
	o.initSlots(w.storage[:])
	sp.missHolder = o
}

// SpaceInternedStringCount returns the number of entries in the interned string table of sp.
func SpaceInternedStringCount(sp *Space) int {
	return sp.strings.count()
}

// SpaceBuiltinHolders returns a copy of the objects that received a private shape during built-in
// initialization.
func SpaceBuiltinHolders(sp *Space) []*Object {
	return slices.Clone(sp.builtins.objects)
}
