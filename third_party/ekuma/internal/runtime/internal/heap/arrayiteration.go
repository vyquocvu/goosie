// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

// arrayIterCache is what [SpaceArrayIterationUnmodified] found for arrays with the initial shape.
type arrayIterCache struct {
	// iterRef and nextRef point to the live data slots for iteration at epoch, or are both nil.
	// The interpreter reads these slots without modifying them.
	iterRef *Value
	nextRef *Value

	// epoch is the value of [SpaceProtoEpoch] at which the slots were found.
	epoch   uint64
	checked bool
	// noReturn reports whether array iterators had no return method at epoch.
	noReturn bool
}

// hasOriginalMethods reports whether the cached slots still hold the original iterator methods.
func (c *arrayIterCache) hasOriginalMethods(r *RealmPart) bool {
	// Existing data slots can change value while the epoch stays the same.
	return c.iterRef != nil && c.iterRef.o == r.intrinsics[IntrinsicArrayPrototypeValues] &&
		c.nextRef.o == r.intrinsics[IntrinsicArrayIteratorPrototypeNext]
}

// RealmArrayIterEpoch returns the prototype epoch at which the cached array iterator slots were recorded.
func RealmArrayIterEpoch(r *RealmPart) uint64 {
	return r.arrayIter.epoch
}

// RealmArrayIterValues returns the current object in the cached %Array.prototype%[@@iterator] slot,
// or nil when no slot is cached.
func RealmArrayIterValues(r *RealmPart) *Object {
	if r.arrayIter.iterRef == nil {
		return nil
	}
	return r.arrayIter.iterRef.o
}

// RealmArrayIterNext returns the current object in the cached %ArrayIteratorPrototype%.next slot.
// The caller must have checked that [RealmArrayIterValues] is non-nil.
func RealmArrayIterNext(r *RealmPart) *Object {
	return r.arrayIter.nextRef.o
}

// RealmArrayIterFastNoReturn reports whether the cached array iterator state for r is current at epoch
// and has no return method.
func RealmArrayIterFastNoReturn(r *RealmPart, epoch uint64) bool {
	c := &r.arrayIter
	return c.epoch == epoch && c.noReturn
}

// RealmArrayIterationPlain reports whether o uses the original array values and next methods.
// Reading an element can still invoke a getter.
func RealmArrayIterationPlain(r *RealmPart, o *Object) bool {
	if ValidateExec {
		RealmCheckPlainArrayIteration(r, o)
	}
	return o.shape == r.shapes.array && SpaceArrayIterationUnmodified(r.Space, r)
}

// uninitializedArrayIterNext is the zero Value pointed to by arrayIterCache.nextRef while
// %ArrayIteratorPrototype% has not been initialized yet (so IntrinsicArrayIteratorPrototypeNext
// is also nil). Once %ArrayIteratorPrototype% initializes, the intrinsic becomes non-nil and
// cached pointer comparisons fail immediately.
var uninitializedArrayIterNext Value

// SpaceArrayIterationUnmodified reports whether %Array.prototype%[@@iterator] and
// %ArrayIteratorPrototype%.next are the original functions.
func SpaceArrayIterationUnmodified(sp *Space, r *RealmPart) bool {
	c := &r.arrayIter
	if c.epoch != sp.protoEpoch || !c.checked {
		arrayProto := r.intrinsics[IntrinsicArrayPrototype]
		arrayIterProto := r.intrinsics[IntrinsicArrayIteratorPrototype]
		c.iterRef, c.nextRef = nil, nil
		if ObjectIsLazyPrototype(arrayProto) {
			sp.markPrototype(arrayProto)
			c.iterRef = &uninitializedArrayIterNext
		} else if iter := RealmLookupDataSlot(r, arrayProto, sp.WellKnownSymbol(SymbolIterator)); iter.holder != nil && r.intrinsics[IntrinsicArrayPrototypeValues] != nil {
			c.iterRef = iter.holder.slotAt(int(iter.slot))
		}
		if arrayIterProto == nil {
			if c.iterRef != nil {
				c.nextRef = &uninitializedArrayIterNext
			}
			c.noReturn = SpaceNoArrayIteratorReturn(sp, r.intrinsics[IntrinsicObjectPrototype])
		} else {
			if next := RealmLookupDataSlot(r, arrayIterProto, sp.Key(KeyNext)); next.holder != nil && c.iterRef != nil {
				c.nextRef = next.holder.slotAt(int(next.slot))
			} else {
				c.iterRef = nil
			}
			c.noReturn = SpaceNoArrayIteratorReturn(sp, arrayIterProto)
		}
		c.checked = true
		c.epoch = sp.protoEpoch
	}
	if ValidateExec {
		r.checkArrayIteration()
	}
	return c.hasOriginalMethods(r)
}

// SpaceNoArrayIteratorReturn reports whether array iterators have no return method, which closing
// one calls. The prototypes that it looks at count as prototypes from then on, so that adding a
// property to one advances [SpaceProtoEpoch].
func SpaceNoArrayIteratorReturn(sp *Space, proto *Object) bool {
	key := sp.Key(KeyReturn)
	for i, p := int64(0), proto; p != nil; i, p = i+1, p.shape.proto {
		PollerPollAtIndex(&sp.Poller, i)
		sp.markPrototype(p)
		if _, ok := p.getOwn(key); ok || p.flags&objExotic != 0 && !ObjectIsLazyPrototype(p) {
			return false
		}
	}
	return true
}

// SpacePairDestructuringPlain reports whether destructuring a new array of two elements into two
// bindings runs nothing that JavaScript could observe.
func SpacePairDestructuringPlain(sp *Space, r *RealmPart) bool {
	return SpaceArrayIterationUnmodified(sp, r) && r.arrayIter.noReturn
}
