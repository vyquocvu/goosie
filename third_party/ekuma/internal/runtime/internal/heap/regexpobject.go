// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/regexp"
)

// NewRegExpObject returns a new RegExp object with the shape s, whose only property is lastIndex,
// and the internal state state.
func NewRegExpObject(s *Shape, state *RegExpState) *Object {
	o, slots := newTailObjectWithStorage(1)
	o.kind = KindObject
	o.class = ClassRegExp
	o.shape = s
	slots[0] = Number(0)
	o.initSlots(slots)
	o.ext = state
	return o
}

// RealmRegExpShape returns the shape of a new RegExp object whose prototype is %RegExp.prototype%.
func RealmRegExpShape(r *RealmPart) *Shape {
	proto := RealmIntrinsic(r, IntrinsicRegExpPrototype)
	if s := r.shapes.regExp; s != nil && s.proto == proto {
		return s
	}
	s := RealmShapeFor(r, proto).With(r.Key(KeyLastIndex), FlagWritable)
	r.shapes.regExp = s
	return s
}

// hasRegExpShape reports whether o has the shape of a new RegExp object whose prototype is
// %RegExp.prototype%, so that its only own property is a writable lastIndex in slot 0.
func (r *RealmPart) hasRegExpShape(o *Object) bool {
	if ValidateExec {
		r.checkRegExpShape(o)
	}
	s := r.shapes.regExp
	return s != nil && o.shape == s
}

// RealmRegExpLastIndex is quiet.Context.RegExpLastIndex.
func RealmRegExpLastIndex(r *RealmPart, o *Object) (Value, bool) {
	if !r.hasRegExpShape(o) {
		return Undefined, false
	}
	return *o.slotAt(0), true
}

// RealmSetRegExpLastIndex is quiet.Context.SetRegExpLastIndex.
func RealmSetRegExpLastIndex(r *RealmPart, o *Object, v Value) bool {
	if !r.hasRegExpShape(o) {
		return false
	}
	if v.o == numberObject {
		SetNumber(o.slotAt(0), v.n)
	} else {
		*o.slotAt(0) = v
	}
	r.touchProto(o)
	return true
}

// ObjectRenewRegExp makes the RegExp object o like a new one whose shape is s.
func ObjectRenewRegExp(o *Object, s *Shape) {
	// Only the pointers that differ from those of a new object are stored, so that reusing o needs
	// no write barrier while the garbage collector marks.
	if o.shape != s {
		o.shape = s
	}
	SetNumber(o.slotAt(0), 0)
}

// regExpOriginals is what quiet.Context.UnmodifiedRegExpMatcher compares against.
type regExpOriginals struct {
	props []originalProp

	// data holds the data properties of props, found at epoch. Assigning to a data property
	// does not move ProtoEpoch, so their values are compared at every check.
	data []originalData

	// epoch is the value of [SpaceProtoEpoch] when the slots of props were last found.
	epoch   uint64
	checked bool
	// found reports whether every property of props had its recorded attributes at epoch,
	// and every accessor property its recorded getter.
	found bool
}

// originalProp is a recorded own property of an object.
type originalProp struct {
	holder *Object
	key    *Object
	flags  uint8
	// value is the value of a data property, or the getter of an accessor property.
	value *Object
	// slot is the slot of the property in holder, found at regExpOriginals.epoch.
	slot int32
}

// originalData is a recorded data property of an object.
type originalData struct {
	// ref points at the value of the property, which is in the slots of its holder.
	ref   *Value
	value *Object
}

// find looks the property up in its holder, and reports whether it has the recorded attributes,
// and the recorded getter if it is an accessor property.
func (p *originalProp) find() bool {
	q, ok := p.holder.shape.Lookup(p.key)
	if !ok || q.slot < 0 || q.flags != p.flags {
		return false
	}
	p.slot = q.slot
	if q.flags&FlagAccessor != 0 {
		return ValueAccessor(*p.holder.slotAt(int(q.slot))).getter == p.value
	}
	return true
}

// RecordRegExpOriginals records the current own properties protoKeys of %RegExp.prototype%
// and ctorKeys of %RegExp%, which quiet.Context.UnmodifiedRegExpMatcher requires to stay unchanged.
// Every key must name an existing property whose value, if it is a data property, is an object.
func (r *RealmPart) RecordRegExpOriginals(protoKeys, ctorKeys []*Object) {
	proto := RealmIntrinsic(r, IntrinsicRegExpPrototype)
	ctor := RealmIntrinsic(r, IntrinsicRegExp)
	o := &r.regExpOriginals
	// hasRegExpShape compares against this shape, so it must exist from now on.
	RealmRegExpShape(r)
	o.props = o.props[:0]
	record := func(holder *Object, keys []*Object) {
		for _, k := range keys {
			p, ok := holder.shape.Lookup(k)
			if !ok || p.slot < 0 {
				panic("storage: RecordRegExpOriginals: missing property " + ObjectRawString(k))
			}
			v := *holder.slotAt(int(p.slot))
			var val *Object
			if p.flags&FlagAccessor != 0 {
				val = ValueAccessor(v).getter
			} else {
				val = v.o
			}
			if val == nil {
				panic("storage: RecordRegExpOriginals: property " + ObjectRawString(k) + " holds no object")
			}
			o.props = append(o.props, originalProp{
				holder: holder,
				key:    k,
				flags:  p.flags,
				value:  val,
				slot:   p.slot,
			})
		}
	}
	record(proto, protoKeys)
	record(ctor, ctorKeys)
	// Adding, removing or redefining a property of an object marked as a prototype moves
	// ProtoEpoch. Assigning to a data property does not.
	r.markPrototype(ctor)
	o.checked = false
}

// RealmUnmodifiedRegExpMatcher is quiet.Context.UnmodifiedRegExpMatcher.
func RealmUnmodifiedRegExpMatcher(r *RealmPart, o *Object) *regexp.Regexp {
	if o.class != ClassRegExp || !r.hasRegExpShape(o) {
		return nil
	}
	matcher := ObjectExtState(o).(*RegExpState).matcher
	if matcher == nil {
		return nil
	}
	rec := &r.regExpOriginals
	if !rec.checked || rec.epoch != r.protoEpoch {
		rec.found = true
		rec.data = rec.data[:0]
		for i := range rec.props {
			p := &rec.props[i]
			if !p.find() {
				rec.found = false
				break
			}
			if p.flags&FlagAccessor == 0 {
				rec.data = append(rec.data, originalData{
					ref:   p.holder.slotAt(int(p.slot)),
					value: p.value,
				})
			}
		}
		rec.epoch = r.protoEpoch
		rec.checked = true
	}
	if !rec.found {
		return nil
	}
	for _, d := range rec.data {
		if d.ref.o != d.value {
			return nil
		}
	}
	if ValidateExec {
		r.checkUnmodifiedRegExp(o)
	}
	return matcher
}

// matchResultShapes are the shapes that a match result array has after
// [RealmPart.DefineMatchResultProperties] or [RealmPart.DefineMatchResultPropertiesWithIndices].
type matchResultShapes struct {
	// array is the shape of a new array that the others derive from.
	array *Shape

	// plain has index, input and groups, and withIndices also indices.
	plain, withIndices *Shape
}

// matchResultShapesFor returns the match result shapes that derive from the shape array of a
// new array of r.
func (r *RealmPart) matchResultShapesFor(array *Shape) *matchResultShapes {
	m := &r.matchResultShapes
	if m.array != array {
		plain := array.With(r.Key(KeyIndex), FlagsData).With(r.Key(keyInput), FlagsData).With(r.Key(KeyGroups), FlagsData)
		*m = matchResultShapes{
			array:       array,
			plain:       plain,
			withIndices: plain.With(r.Intern("indices"), FlagsData),
		}
	}
	return m
}

// NewLiteralMatchResult creates a match array for a result with no captures or indices.
func (r *RealmPart) NewLiteralMatchResult(matched, index, input Value) *Object {
	a, values := newTailObjectWithStorage(4)
	a.kind = KindArray
	a.class = ClassArray
	a.shape = r.matchResultShapesFor(r.shapes.array).plain
	a.length = 1
	values[0], values[1], values[2] = matched, index, input
	a.initElems(values[:1:1])
	a.initSlots(values[1:4:4])
	return a
}

// RealmNewMatchResultStorage creates a match result array with elemCount element slots and
// index, input, groups properties, returning the object and its element slice for the caller to
// populate. Small results share inline storage; larger results keep elements separate so shrinking
// releases the element backing array.
func RealmNewMatchResultStorage(r *RealmPart, elemCount int, index, input Value) (*Object, []Value) {
	if elemCount+3 <= MaxInlineObjectValues {
		a, values := newTailObjectWithStorage(elemCount + 3)
		a.kind = KindArray
		a.class = ClassArray
		a.shape = r.matchResultShapesFor(r.shapes.array).plain
		a.length = uint32(elemCount)
		values[elemCount], values[elemCount+1], values[elemCount+2] = index, input, Undefined
		a.initElems(values[:elemCount:elemCount])
		a.initSlots(values[elemCount : elemCount+3 : elemCount+3])
		return a, values[:elemCount]
	}
	a, slots := newTailObjectWithStorage(3)
	a.pinned = pinnedSlots
	elems := poll.MakeSlice[Value](&r.Poller, elemCount)
	a.kind = KindArray
	a.class = ClassArray
	a.shape = r.matchResultShapesFor(r.shapes.array).plain
	a.length = uint32(elemCount)
	slots[0], slots[1], slots[2] = index, input, Undefined
	a.initElems(elems)
	a.initSlots(slots)
	return a, elems
}

// DefineMatchResultProperties creates the data properties index, input and groups of a match
// result on a, in that order, as CreateDataPropertyOrThrow does. a must be an array from
// [RealmPart.NewArrayWithRoom] that has no named properties.
func (r *RealmPart) DefineMatchResultProperties(a *Object, index, input, groups Value) {
	if a.shape != r.shapes.array || ObjectSlotCount(a) != 0 || a.slots == nil || !a.slots.IsNumber() || a.slots.Number() < 3 {
		panic("storage: DefineMatchResultProperties on an array that is not new or lacks slot room")
	}
	a.shape = r.matchResultShapesFor(a.shape).plain
	s := unsafe.Slice(a.slots, 3)
	s[0], s[1], s[2] = index, input, groups
}

// DefineMatchResultPropertiesWithIndices is like [RealmPart.DefineMatchResultProperties] and creates
// the data property indices after groups.
func (r *RealmPart) DefineMatchResultPropertiesWithIndices(a *Object, index, input, groups, indices Value) {
	if a.shape != r.shapes.array || ObjectSlotCount(a) != 0 || a.slots == nil || !a.slots.IsNumber() || a.slots.Number() < 4 {
		panic("storage: DefineMatchResultPropertiesWithIndices on an array that is not new or lacks slot room")
	}
	a.shape = r.matchResultShapesFor(a.shape).withIndices
	s := unsafe.Slice(a.slots, 4)
	s[0], s[1], s[2], s[3] = index, input, groups, indices
}
