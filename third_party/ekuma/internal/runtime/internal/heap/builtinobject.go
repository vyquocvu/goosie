// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import "github.com/hajimehoshi/ekuma/internal/poll"

// NewObjectWithState returns a new object with the shape s, the class c and the internal state
// state, and no properties.
func NewObjectWithState(s *Shape, c class, state any) *Object {
	return (&PropertyObject{
		kind:  KindObject,
		class: c,
		shape: s,
		ext:   state,
	}).init()
}

// initWithClass makes o, whose internal state and flags must be zero, an object with the shape s
// and the class c.
func (o *PropertyObject) initWithClass(s *Shape, c class) *Object {
	o.kind = KindObject
	o.class = c
	o.shape = s
	return o.init()
}

// InitWithState makes o, which must be zero, what [NewObjectWithState] returns.
func (o *PropertyObject) InitWithState(s *Shape, c class, state any) *Object {
	o.kind = KindObject
	o.class = c
	o.shape = s
	o.ext = state
	return o.init()
}

// NewExoticObject is [NewObjectWithState] for an object whose named properties cannot be found by
// looking at its shape alone.
func NewExoticObject(s *Shape, c class, state any) *Object {
	return (&PropertyObject{
		kind:  KindObject,
		class: c,
		flags: objExotic,
		shape: s,
		ext:   state,
	}).init()
}

// initExotic makes o, which must be zero, what [NewExoticObject] returns.
func (o *PropertyObject) initExotic(s *Shape, c class, state any) *Object {
	o.flags = objExotic
	return o.InitWithState(s, c, state)
}

// NewNamespaceObject is [NewExoticObject] for a module namespace object, which is not extensible.
func NewNamespaceObject(s *Shape, state any) *Object {
	return (&PropertyObject{
		kind:  KindObject,
		class: ClassModuleNamespace,
		flags: objExotic | objNotExtensible,
		shape: s,
		ext:   state,
	}).init()
}

// NewGlobalObject returns a new object for global bindings with the shape s and room for n
// properties. The inline caches of global variables point into its slots.
func NewGlobalObject(s *Shape, n int) *Object {
	o := NewObject(s)
	o.initSlots(make([]Value, 0, n))
	o.pinned = pinnedGlobalSlots
	ObjectMakePrivate(o)
	return o
}

// iterResult is an iterator result object together with the storage of its two properties,
// so that creating one is a single allocation.
type iterResult struct {
	plainObject
	props [2]Value
}

// CreateIterResultObject creates an iterator result in the realm r.
func (r *RealmPart) CreateIterResultObject(v Value, done bool) Value {
	s := r.shapes.iterResult
	if s == nil {
		s = r.shapes.object.With(r.Key(KeyValue), FlagsData).With(r.Key(KeyDone), FlagsData)
		r.shapes.iterResult = s
	}
	result := &iterResult{
		kind:       KindObject,
		pinned:     pinnedSlots,
		shape:      s,
		objectTail: &zeroTail,
		props:      [2]Value{v, Bool(done)},
	}
	result.initInlineSlots(&result.props[0], 2, 2)
	return Value{o: &result.Object}
}

// RealmNewArgumentsObject returns an arguments object of args followed by extra, without its callee.
func RealmNewArgumentsObject(r *RealmPart, args, extra []Value) *Object {
	argc := len(args) + len(extra)
	var a *argumentsObject
	var elems []Value
	switch argc {
	case 0:
		a, elems = &argumentsObject{}, []Value{}
	case 1:
		w := &argumentsObjectWith[[1]Value]{}
		a, elems = &w.argumentsObject, w.elems[:0]
	case 2:
		w := &argumentsObjectWith[[2]Value]{}
		a, elems = &w.argumentsObject, w.elems[:0]
	case 3:
		w := &argumentsObjectWith[[3]Value]{}
		a, elems = &w.argumentsObject, w.elems[:0]
	case 4:
		w := &argumentsObjectWith[[4]Value]{}
		a, elems = &w.argumentsObject, w.elems[:0]
	default:
		a, elems = &argumentsObject{}, poll.MakeSliceCap[Value](&r.Poller, 0, argc)
	}
	elems = elems[:argc]
	Copy(&r.Poller, elems, args)
	Copy(&r.Poller, elems[len(args):], extra)
	s := r.shapes.arguments
	if s == nil {
		s = r.shapes.object.With(r.Key(KeyLength), FlagsHidden).With(r.WellKnownSymbol(SymbolIterator), FlagsHidden)
		r.shapes.arguments = s
	}
	o := a.initWithClass(s, ClassArguments)
	a.setValueElems(elems)
	a.storage = [3]Value{Number(float64(argc)), {o: RealmIntrinsic(r, IntrinsicArrayPrototypeValues)}}
	a.initInlineSlots(&a.storage[0], 2, 3)
	a.pinned = pinnedSlots | pinnedElems
	return o
}

// argumentsObjectWith is an arguments object together with the storage S of its elements.
type argumentsObjectWith[S any] struct {
	argumentsObject
	elems S
}

// argumentsObject is an arguments object together with the storage of its length,
// its iterator and its callee, so that creating one is a single allocation.
type argumentsObject struct {
	PropertyObject
	storage [3]Value
}

// NewObjectFromProperties returns a new ordinary object whose prototype is Object.prototype,
// with the data properties keys[i]: vals[i] created in order as CreateDataProperty creates them.
// A repeated key keeps its first position and takes the last value. It does not keep the slices.
func (r *RealmPart) NewObjectFromProperties(keys []PropKey, vals []Value) *Object {
	poll.BeforeAlloc(r, len(vals))
	o, slots := newObjectWithStorage(len(vals))
	o.kind = KindObject
	o.shape = r.shapes.object
	o.initSlots(slots[:0])
	for i, k := range keys {
		PollerPollAtIndex(&r.Space.Poller, int64(i))
		v := vals[i]
		if k.key == nil {
			if ObjectHasElementAt(o, k.idx) {
				o.storeElem(k.idx, v)
				continue
			}
			if o.flags&objSparse != 0 {
				if key := SpaceIndexKey(r.Space, k.idx); key != nil {
					if _, ok := o.shape.Lookup(key); ok {
						r.Define(o, key, v, FlagsData)
						continue
					}
				}
			}
			RealmAddIndex(r, o, k.idx, v, FlagsData)
			continue
		}
		// A transition exists only for a key that the shape does not have.
		if s := o.shape; !s.private {
			if t := s.transitions.get(k.key, FlagsData); t != nil {
				o.shape = t
				o.appendSlot(v)
				continue
			}
		}
		r.Define(o, k.key, v, FlagsData)
	}
	return o
}

// NewObjectFromPropertiesUnpolled is [RealmPart.NewObjectFromProperties] without polling for
// interruptions. It is intended for host APIs that do not take a context.Context and must remain
// statically poll-free.
func (r *RealmPart) NewObjectFromPropertiesUnpolled(keys []PropKey, vals []Value) *Object {
	// Separate from NewObjectFromProperties so unpolled host APIs cannot statically reach r.Poller.
	o, slots := newObjectWithStorage(len(vals))
	o.kind = KindObject
	o.shape = r.shapes.object
	o.initSlots(slots[:0])
	for i, k := range keys {
		v := vals[i]
		if k.key == nil {
			if o.flags&objSparse != 0 {
				if key := SpaceIndexKey(r.Space, k.idx); key != nil {
					if _, ok := o.shape.Lookup(key); ok {
						r.Define(o, key, v, FlagsData)
						continue
					}
				}
			}
			elems := o.valueElems()
			if uint(k.idx) < uint(len(elems)) {
				elems[k.idx] = v
				continue
			}
			if growElems(elems, k.idx) {
				for uint32(len(elems)) < k.idx {
					elems = append(elems, Hole)
				}
				elems = append(elems, v)
				o.setElems(elems)
				continue
			}
			o.flags |= objSparse
			r.Define(o, RealmIndexName(r, k.idx), v, FlagsData)
			continue
		}
		if s := o.shape; !s.private {
			if t := s.transitions.get(k.key, FlagsData); t != nil {
				o.shape = t
				o.appendSlot(v)
				continue
			}
		}
		r.Define(o, k.key, v, FlagsData)
	}
	return o
}
