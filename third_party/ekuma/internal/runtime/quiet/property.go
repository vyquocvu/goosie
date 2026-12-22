// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// HasPropertyPlain is HasProperty of o and the named key when finding out runs no code. ok is
// false otherwise.
func (q Context) HasPropertyPlain(o, key *heap.Object) (has, ok bool) {
	switch heap.RealmLookup(q.realm, o, key).Kind() {
	case heap.LookupSlot, heap.LookupLength:
		return true, true
	case heap.LookupAbsent, heap.LookupNumericMiss:
		return false, true
	}
	return false, false
}

// HasOwnPropertyPlain is HasOwnProperty of o and the key k when finding out neither throws nor
// runs code, and takes a short time. It reports false as ok otherwise.
func (q Context) HasOwnPropertyPlain(o *heap.Object, k heap.Value) (has, ok bool) {
	return heap.RealmHasOwnPropertyPlain(q.realm, o, k)
}

// LookupNamed finds the named property key on o and its prototype chain, as far as that runs no
// code.
func (q Context) LookupNamed(o, key *heap.Object) heap.NamedLookup {
	return heap.RealmLookup(q.realm, o, key)
}

// Delegates reports whether looking up a property that is not found on o and its prototype chain
// can run code.
func (q Context) Delegates(o *heap.Object) bool {
	for i, h := int64(0), o; h != nil; i, h = i+1, heap.ObjectShape(h).Proto() {
		heap.PollerPollAtIndex(&q.realm.Space.Poller, i)
		if heap.ObjectShape(h).Family() == heap.DelegatedRoot {
			return true
		}
	}
	return false
}

// GetVWithoutCall is GetV(v, key) when that runs no code and does not throw. ok is false
// otherwise.
func (q Context) GetVWithoutCall(v heap.Value, key *heap.Object) (val heap.Value, ok bool) {
	return heap.RealmGetVWithoutCall(q.realm, v, key, nil)
}

// hasOwnMethod reports whether method is the value of the own data property key of o. It can
// report false for an object with internal methods of its own.
func (q Context) hasOwnMethod(o, key, method *heap.Object) bool {
	return heap.ObjectHasOwnMethod(o, key, method)
}

// inheritsMethod reports whether o has no own property key, its prototype is proto, and method
// is the value of the own data property key of proto. It can report false for an object with
// internal methods of its own.
func (q Context) inheritsMethod(o, proto, key, method *heap.Object) bool {
	return heap.ObjectInheritsMethod(o, proto, key, method)
}

// AssignDataProperties copies the own enumerable properties of from to to as Object.assign does,
// when that is known to run no code, and reports whether it did.
func (q Context) AssignDataProperties(to, from *heap.Object) bool {
	return heap.RealmAssignDataProperties(q.realm, to, from)
}

// PlainEnumerableOwn returns the values or [key, value] pairs of the own enumerable string-keyed
// properties of o when o is an ordinary object with only plain data properties and no elements.
func (q Context) PlainEnumerableOwn(o *heap.Object, entries bool) ([]heap.Value, bool) {
	return heap.RealmPlainEnumerableOwn(q.realm, o, entries)
}

// SealOrFreezePlain seals or freezes o in one pass and reports whether it did. It does nothing
// unless o is an ordinary object that has no elements and no sparse storage, is not a global
// object, and has at most [poll.Interval] properties.
func (q Context) SealOrFreezePlain(o *heap.Object, frozen bool) bool {
	return heap.ObjectSealOrFreezePlain(o, frozen)
}
