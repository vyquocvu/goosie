// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// This file holds the operations on the internal slots of the built-in objects.

// NewNumberObject returns a Number object for n with the prototype proto.
func (cx *ExecutionContext) NewNumberObject(n float64, proto *heap.Object) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassNumber, n)
}

// NewBooleanObject returns a Boolean object for b with the prototype proto.
func (cx *ExecutionContext) NewBooleanObject(b bool, proto *heap.Object) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassBoolean, b)
}

// NewErrorObject returns an Error object with prototype proto and no own properties.
func (cx *ExecutionContext) NewErrorObject(proto *heap.Object) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassError, nil)
}

// NewGoError returns an Error object with the given message that [heap.GoError] maps back to err.
func (cx *ExecutionContext) NewGoError(err error, message string) heap.Value {
	e := cx.newError(ErrorKindError, message)
	heap.ObjectExtState(e).(*heap.ErrorData).SetGoErr(err)
	return heap.RawObjectValue(e)
}

// NewIteratorObject returns a built-in iterator object with the prototype proto.
// state is what [heap.IteratorState] returns for it.
func (cx *ExecutionContext) NewIteratorObject(proto *heap.Object, state any) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassIterator, state)
}

// NewTemporalObject returns an object of one of the Temporal types with the prototype proto,
// whose internal slots are data.
func (cx *ExecutionContext) NewTemporalObject(proto *heap.Object, data any) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassTemporal, data)
}

// NewIntlObject returns an object of one of the Intl types with the prototype proto, whose
// internal slots are data.
func (cx *ExecutionContext) NewIntlObject(proto *heap.Object, data any) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassIntl, data)
}

// dateObject keeps a Date object and its [[DateValue]] in one allocation. The internal state of
// the object points to tv, so that setting the date value allocates nothing.
type dateObject struct {
	propertyObject
	tv float64
}

// NewDateObject returns a Date object with the prototype proto whose [[DateValue]] is tv.
func (cx *ExecutionContext) NewDateObject(proto *heap.Object, tv float64) *heap.Object {
	var s *heap.Shape
	if proto == cx.Intrinsic(heap.IntrinsicDatePrototype) {
		s = heap.RealmDateShape(cx.realmPart)
	} else {
		s = heap.RealmShapeFor(cx.realmPart, proto)
	}
	d := &dateObject{tv: tv}
	return d.InitWithState(s, heap.ClassDate, &d.tv)
}

// IteratorStateAndRealm returns the state and creation realm of a built-in iterator.
// For other values it returns nil and a zero [RealmRef].
func IteratorStateAndRealm(v heap.Value) (any, RealmRef) {
	if v.IsObject() && heap.ObjectClass(heap.ValueRawObject(v)) == heap.ClassIterator {
		return heap.ObjectExtState(heap.ValueRawObject(v)), RealmRef{cx: executionContextOf(heap.ObjectShape(heap.ValueRawObject(v)).Realm())}
	}
	return nil, RealmRef{}
}

// BuiltinTag returns the name that Object.prototype.toString uses for o
// when o has no Symbol.toStringTag property.
func (cx *ExecutionContext) BuiltinTag(o *heap.Object) wtf8.String {
	switch {
	case cx.IsArray(heap.RawObjectValue(o)):
		return "Array"
	case heap.ObjectFn(o) != nil:
		return "Function"
	}
	switch heap.ObjectClass(o) {
	case heap.ClassError:
		return "Error"
	case heap.ClassBoolean:
		return "Boolean"
	case heap.ClassNumber:
		return "Number"
	case heap.ClassString:
		return "String"
	case heap.ClassDate:
		return "Date"
	case heap.ClassRegExp:
		return "RegExp"
	case heap.ClassArguments:
		return "Arguments"
	}
	return "Object"
}

// objectTagStringsLimit bounds the number of tags whose strings a realm keeps,
// and objectTagMaxLen bounds the byte length of a cached tag.
const (
	objectTagStringsLimit = 64
	objectTagMaxLen       = 64
)

// ObjectTagString returns the string "[object tag]". It throws a RangeError when that is too long.
func (cx *ExecutionContext) ObjectTagString(tag wtf8.String) heap.Value {
	r := cx.realm
	m := heap.RealmObjectTagStrings(&r.realmPart)
	if len(tag) <= objectTagMaxLen {
		if v, ok := m[tag]; ok {
			return v
		}
	}
	s := cx.AffixString("[object ", tag, "]")
	v := cx.NewString(s)
	if len(tag) <= objectTagMaxLen && len(m) < objectTagStringsLimit {
		if m == nil {
			m = map[wtf8.String]heap.Value{}
			heap.RealmSetObjectTagStrings(&r.realmPart, m)
		}
		// Slice the freshly concatenated string so the map key never retains a foreign
		// realm's inline text object or an external parent string backing buffer.
		m[s[8:len(s)-1]] = v
	}
	return v
}

// NewRawJSONObject returns an object without any property or prototype
// that has the internal slot [[IsRawJSON]].
func (cx *ExecutionContext) NewRawJSONObject() *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, nil), heap.ClassRawJSON, nil)
}

// NewDisposableStackObject returns a DisposableStack object, or an AsyncDisposableStack object
// when async is set, with the prototype proto. state is what [heap.DisposableStackState]
// returns for it.
func (cx *ExecutionContext) NewDisposableStackObject(proto *heap.Object, async bool, state any) *heap.Object {
	c := heap.ClassDisposableStack
	if async {
		c = heap.ClassAsyncDisposableStack
	}
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), c, state)
}
