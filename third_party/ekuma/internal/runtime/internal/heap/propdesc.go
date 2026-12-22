// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"math/bits"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Fields of a property descriptor that are present.
const (
	hasValue uint8 = 1 << iota
	hasWritable
	hasGet
	hasSet
	hasEnumerable
	hasConfigurable
)

// PropDesc is a property descriptor.
type PropDesc struct {
	value  Value
	getter *Object
	setter *Object

	// flags holds the attributes. Only the ones that has names are meaningful.
	flags uint8
	has   uint8
}

// Value returns the [[Value]] field of the data descriptor d.
func (d *PropDesc) Value() Value {
	return d.value
}

// Getter returns the [[Get]] field of the accessor descriptor d, or nil when it is undefined.
func (d *PropDesc) Getter() *Object {
	return d.getter
}

// Setter returns the [[Set]] field of the accessor descriptor d, or nil when it is undefined.
func (d *PropDesc) Setter() *Object {
	return d.setter
}

// Writable reports the [[Writable]] field of d, which is false when absent.
func (d *PropDesc) Writable() bool {
	return d.flags&FlagWritable != 0
}

// Enumerable reports the [[Enumerable]] field of d, which is false when absent.
func (d *PropDesc) Enumerable() bool {
	return d.flags&FlagEnumerable != 0
}

// Configurable reports the [[Configurable]] field of d, which is false when absent.
func (d *PropDesc) Configurable() bool {
	return d.flags&FlagConfigurable != 0
}

// SetValue sets the [[Value]] field of d to v.
func (d *PropDesc) SetValue(v Value) {
	d.value = v
	d.has |= hasValue
}

// SetGetter sets the [[Get]] field of d to f, where nil stands for undefined.
func (d *PropDesc) SetGetter(f *Object) {
	d.getter = f
	d.has |= hasGet
}

// SetSetter sets the [[Set]] field of d to f, where nil stands for undefined.
func (d *PropDesc) SetSetter(f *Object) {
	d.setter = f
	d.has |= hasSet
}

// SetWritable sets the [[Writable]] field of d to b.
func (d *PropDesc) SetWritable(b bool) {
	d.setFlag(hasWritable, FlagWritable, b)
}

// SetEnumerable sets the [[Enumerable]] field of d to b.
func (d *PropDesc) SetEnumerable(b bool) {
	d.setFlag(hasEnumerable, FlagEnumerable, b)
}

// SetConfigurable sets the [[Configurable]] field of d to b.
func (d *PropDesc) SetConfigurable(b bool) {
	d.setFlag(hasConfigurable, FlagConfigurable, b)
}

// setFlag makes the field has of d present with the attribute flag set to b.
func (d *PropDesc) setFlag(has, flag uint8, b bool) {
	d.has |= has
	if b {
		d.flags |= flag
	} else {
		d.flags &^= flag
	}
}

// IsAccessor implements IsAccessorDescriptor.
func (d *PropDesc) IsAccessor() bool {
	return d.has&(hasGet|hasSet) != 0
}

// IsData implements IsDataDescriptor.
func (d *PropDesc) IsData() bool {
	return d.has&(hasValue|hasWritable) != 0
}

func DataDesc(v Value, flags uint8) PropDesc {
	return PropDesc{
		value: v,
		flags: flags,
		has:   hasValue | hasWritable | hasEnumerable | hasConfigurable,
	}
}

// ValueDesc returns a descriptor with the [[Value]] field v and no others.
func ValueDesc(v Value) PropDesc {
	return PropDesc{
		value: v,
		has:   hasValue,
	}
}

// AccessorDesc returns the descriptor of an accessor property with the content a of its slot and
// the attributes flags, which include [FlagAccessor].
func AccessorDesc(a *accessorPair, flags uint8) PropDesc {
	return PropDesc{
		getter: a.getter,
		setter: a.setter,
		flags:  flags,
		has:    hasGet | hasSet | hasEnumerable | hasConfigurable,
	}
}

// HasValue reports whether the [[Value]] field is present.
func (d *PropDesc) HasValue() bool {
	return d.has&hasValue != 0
}

// HasWritable reports whether the [[Writable]] field is present.
func (d *PropDesc) HasWritable() bool {
	return d.has&hasWritable != 0
}

// HasGet reports whether the [[Get]] field is present.
func (d *PropDesc) HasGet() bool {
	return d.has&hasGet != 0
}

// HasSet reports whether the [[Set]] field is present.
func (d *PropDesc) HasSet() bool {
	return d.has&hasSet != 0
}

// HasEnumerable reports whether the [[Enumerable]] field is present.
func (d *PropDesc) HasEnumerable() bool {
	return d.has&hasEnumerable != 0
}

// HasConfigurable reports whether the [[Configurable]] field is present.
func (d *PropDesc) HasConfigurable() bool {
	return d.has&hasConfigurable != 0
}

// FieldCount returns the number of fields of d that are present.
func (d *PropDesc) FieldCount() int {
	return bits.OnesCount8(d.has)
}

// NewData returns the value and the attributes of the new data property that d, which is no
// accessor descriptor, defines.
func (d *PropDesc) NewData() (Value, uint8) {
	val := d.value
	if d.has&hasValue == 0 {
		val = Undefined
	}
	return val, d.flags & d.attrMask()
}

// NewAccessorProperty returns the content of the slot and the attributes of the new accessor
// property that d, which is an accessor descriptor, defines.
func (d *PropDesc) NewAccessorProperty() (Value, uint8) {
	return NewAccessor(d.getter, d.setter), d.flags&d.attrMask()&^FlagWritable | FlagAccessor
}

// KeepsData reports whether d redefines the existing data property described by cur as a data property.
func (d *PropDesc) KeepsData(cur *PropDesc) bool {
	return d.has&(hasGet|hasSet) == 0 && cur.flags&FlagAccessor == 0
}

// RedefinedData returns the value and the attributes that the existing data property described by
// cur has once d, for which KeepsData holds, redefined it.
func (d *PropDesc) RedefinedData(cur *PropDesc) (Value, uint8) {
	val := cur.value
	if d.has&hasValue != 0 {
		val = d.value
	}
	m := d.attrMask()
	return val, cur.flags&^m | d.flags&m
}

// RedefinedProperty returns the content of the slot and the attributes that the existing property
// described by cur has once d, for which KeepsData does not hold, redefined it.
func (d *PropDesc) RedefinedProperty(cur *PropDesc) (Value, uint8) {
	m := d.attrMask()
	flags := cur.flags&^m | d.flags&m
	switch {
	case d.IsAccessor():
		g, s := cur.getter, cur.setter
		if cur.flags&FlagAccessor == 0 {
			g, s = nil, nil
		}
		if d.has&hasGet != 0 {
			g = d.getter
		}
		if d.has&hasSet != 0 {
			s = d.setter
		}
		return NewAccessor(g, s), flags&^FlagWritable | FlagAccessor
	case !d.IsData():
		return NewAccessor(cur.getter, cur.setter), flags
	}
	// A data property takes the place of an accessor property.
	val := Undefined
	if d.has&hasValue != 0 {
		val = d.value
	}
	return val, cur.flags&^(FlagAccessor|FlagWritable|m) | d.flags&m
}

// attrMask returns the attribute bits that d specifies.
func (d *PropDesc) attrMask() uint8 {
	var m uint8
	if d.has&hasEnumerable != 0 {
		m |= FlagEnumerable
	}
	if d.has&hasConfigurable != 0 {
		m |= FlagConfigurable
	}
	if d.has&hasWritable != 0 {
		m |= FlagWritable
	}
	return m
}

// IsCompatiblePropertyDescriptor implements IsCompatiblePropertyDescriptor. hasCur reports whether
// the property described by cur exists.
func IsCompatiblePropertyDescriptor(p poll.Poller, extensible bool, d, cur *PropDesc, hasCur bool) bool {
	if !hasCur {
		return extensible
	}
	return cur.flags&FlagConfigurable != 0 || NonConfigurableCompatible(p, cur, d)
}

// NonConfigurableCompatible reports whether ValidateAndApplyPropertyDescriptor accepts d for the
// existing property described by cur, which is not configurable.
func NonConfigurableCompatible(p poll.Poller, cur, d *PropDesc) bool {
	if d.has&hasConfigurable != 0 && d.flags&FlagConfigurable != 0 {
		return false
	}
	if d.has&hasEnumerable != 0 && (d.flags^cur.flags)&FlagEnumerable != 0 {
		return false
	}
	curAccessor := cur.flags&FlagAccessor != 0
	if d.IsAccessor() != curAccessor && (d.IsAccessor() || d.IsData()) {
		return false
	}
	if curAccessor {
		if d.has&hasGet != 0 && d.getter != cur.getter {
			return false
		}
		if d.has&hasSet != 0 && d.setter != cur.setter {
			return false
		}
	} else if cur.flags&FlagWritable == 0 {
		if d.has&hasWritable != 0 && d.flags&FlagWritable != 0 {
			return false
		}
		if d.has&hasValue != 0 && !SameValue(p, d.value, cur.value) {
			return false
		}
	}
	return true
}

// Complete implements CompletePropertyDescriptor. It also marks an accessor descriptor with
// [FlagAccessor], as the descriptors of existing properties are.
func (d *PropDesc) Complete() {
	if d.IsAccessor() {
		d.has |= hasGet | hasSet
		d.flags = d.flags&^FlagWritable | FlagAccessor
	} else {
		if d.has&hasValue == 0 {
			d.value = Undefined
		}
		if d.has&hasWritable == 0 {
			d.flags &^= FlagWritable
		}
		d.has |= hasValue | hasWritable
	}
	if d.has&hasEnumerable == 0 {
		d.flags &^= FlagEnumerable
	}
	if d.has&hasConfigurable == 0 {
		d.flags &^= FlagConfigurable
	}
	d.has |= hasEnumerable | hasConfigurable
}

// NewAccessor returns the content of the slot of an accessor property with the given getter
// and setter.
func NewAccessor(getter, setter *Object) Value {
	return Value{
		o: (&PropertyObject{
			kind: KindAccessor,
			ext: &accessorPair{
				getter: getter,
				setter: setter,
			},
		}).init(),
	}
}

type deferredNativeAccessor struct {
	getName wtf8.String
	setName wtf8.String
	getter  Native
	setter  Native
	state   any
}

// NewDeferredNativeAccessor returns an accessor slot template with shared internal state.
// A zero setter denotes a getter-only property.
func NewDeferredNativeAccessor(name wtf8.String, getter, setter Native, state any) Value {
	a := &deferredNativeAccessor{
		getName: "get " + name,
		getter:  getter,
		setter:  setter,
		state:   state,
	}
	if setter != (Native{}) {
		a.setName = "set " + name
	}
	return Value{
		o: (&PropertyObject{
			kind:  KindAccessor,
			class: classDeferredAccessor,
			ext:   a,
		}).init(),
	}
}

// ObjectAccessorAt returns the accessors of the given own property slot.
func ObjectAccessorAt(o *Object, slot int32) *accessorPair {
	v := *o.slotAt(int(slot))
	if v.o.class == classDeferredAccessor {
		v = o.materializeAccessor(slot, v.o.ext.(*deferredNativeAccessor))
	}
	return ValueAccessor(v)
}

func (o *Object) materializeAccessor(slot int32, a *deferredNativeAccessor) Value {
	r := o.shape.realm
	get := RealmNewNativeWithState(r, a.getName, 0, a.getter, a.state)
	var set *Object
	if a.setter != (Native{}) {
		set = RealmNewNativeWithState(r, a.setName, 1, a.setter, a.state)
	}
	// Only the slot changes. The property and its attributes are already present.
	v := NewAccessor(get, set)
	*o.slotAt(int(slot)) = v
	return v
}

type accessorPair struct {
	getter *Object
	setter *Object
}

func ValueAccessor(v Value) *accessorPair {
	return v.o.ext.(*accessorPair)
}

func (a *accessorPair) Getter() *Object { return a.getter }
func (a *accessorPair) Setter() *Object { return a.setter }
