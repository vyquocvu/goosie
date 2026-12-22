// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build ekumavalidate

package heap

import (
	"fmt"
	"slices"
)

// peekKind is the kind of the outcome of a lookup that runs no JavaScript.
type peekKind uint8

const (
	// PeekMiss is the end of the prototype chain.
	PeekMiss peekKind = iota

	// PeekNumericMiss is a typed array that answers for a key that is not an array index.
	PeekNumericMiss

	PeekData
	PeekAccessor

	// PeekLength is the length of an array or a primitive string, which has no slot.
	PeekLength

	// PeekOpaque is an object that has to perform the operation itself.
	PeekOpaque
)

type Peeked struct {
	kind   peekKind
	holder *Object
	prop   Prop

	// length is the value of a PeekLength.
	length float64

	// why describes the object of a PeekOpaque.
	why string
}

func NewPeekedData(holder *Object, prop Prop) Peeked {
	return Peeked{
		kind:   PeekData,
		holder: holder,
		prop:   prop,
	}
}

func NewPeekedOpaque(holder *Object, why string) Peeked {
	return Peeked{
		kind:   PeekOpaque,
		holder: holder,
		why:    why,
	}
}

func (p Peeked) Kind() peekKind  { return p.kind }
func (p Peeked) Holder() *Object { return p.holder }
func (p Peeked) Prop() Prop      { return p.prop }
func (p Peeked) Length() float64 { return p.length }

// IsAddedDataShape reports whether next is the shared shape that adds the data property key to s.
func (s *Shape) IsAddedDataShape(key *Object, next *Shape) bool {
	return next.parent == s && next.key == key && next.flags == FlagsData && next.count == s.count+1 &&
		!next.private && next.proto == s.proto && next.realm == s.realm && next.family == s.family
}

// IsEmptyOrdinaryRoot reports whether s is an empty shared ordinary root shape for proto in r and sp.
func (s *Shape) IsEmptyOrdinaryRoot(proto *Object, r *RealmPart, sp *Space) bool {
	return s.proto == proto && s.realm == r && s.space == sp && s.family == OrdinaryRoot && s.parent == nil && s.count == 0 && !s.private
}

// Slot returns the slot of a data property or an accessor property.
func (p *Peeked) Slot() *Value {
	return p.holder.slotAt(int(p.prop.slot))
}

func (p *Peeked) String() string {
	switch p.kind {
	case PeekMiss:
		return "no property"
	case PeekNumericMiss:
		return "no property of a typed array"
	case PeekData:
		return fmt.Sprintf("a data property in slot %d of the object %p with the attributes %#x", p.prop.slot, p.holder, p.prop.flags)
	case PeekAccessor:
		v := p.Slot()
		if v.o.class == classDeferredAccessor {
			return fmt.Sprintf("a deferred accessor property in slot %d of the object %p", p.prop.slot, p.holder)
		}
		a := ValueAccessor(*v)
		return fmt.Sprintf("an accessor property in slot %d of the object %p with the getter %p and the setter %p", p.prop.slot, p.holder, a.getter, a.setter)
	case PeekLength:
		return fmt.Sprintf("the length %v", p.length)
	}
	return "an operation of " + p.why
}

// RealmPeek looks the named property key of v up without running JavaScript.
func RealmPeek(r *RealmPart, v Value, key *Object) Peeked {
	start := v.o
	switch {
	case v.IsNullish():
		return Peeked{
			kind: PeekOpaque,
			why:  "a value without properties",
		}
	case v.o == numberObject:
		start = RealmIntrinsic(r, IntrinsicNumberPrototype)
	case v.IsString():
		if key == r.Key(KeyLength) {
			return Peeked{
				kind:   PeekLength,
				length: float64(v.StringLength()),
			}
		}
		start = RealmIntrinsic(r, IntrinsicStringPrototype)
		if !ObjectIsProto(start) {
			panic("storage: unmarked string prototype")
		}
	case v.IsBool():
		start = RealmIntrinsic(r, IntrinsicBooleanPrototype)
	case v.IsSymbol():
		start = RealmIntrinsic(r, IntrinsicSymbolPrototype)
	case v.IsBigInt():
		start = RealmIntrinsic(r, IntrinsicBigIntPrototype)
	}
	return RealmPeekFrom(r, start, key)
}

// RealmPeekFrom is [RealmPeek] from the object start on.
func RealmPeekFrom(r *RealmPart, start, key *Object) Peeked {
	for h := start; h != nil; h = h.shape.proto {
		p, why := SpacePeekOwn(r.Space, h, key)
		if why != "" {
			return Peeked{
				kind:   PeekOpaque,
				holder: h,
				why:    why,
			}
		}
		if p.kind != PeekMiss {
			if h != start && !ObjectIsProto(h) {
				panic("storage: unmarked prototype in property lookup")
			}
			return p
		}
	}
	return Peeked{}
}

// SpacePeekOwn looks the own named property key of h up. why describes h when h has to perform the
// operation itself.
func SpacePeekOwn(sp *Space, h, key *Object) (p Peeked, why string) {
	switch {
	case h.class == ClassProxy:
		return Peeked{}, "a proxy"
	case h.class == ClassModuleNamespace:
		return Peeked{}, "a module namespace"
	case h.class == ClassLazy:
		return Peeked{}, "an object whose properties are not defined yet"
	case ObjectIsLazyPrototype(h):
		if h == h.shape.realm.intrinsics[IntrinsicObjectPrototype] && !IsObjectPrototypeKey(key) {
			return Peeked{kind: PeekMiss}, ""
		}
		return Peeked{}, "a prototype whose properties are not defined yet"
	case h.fn != nil && !h.fn.materialized && SpaceIsLazyKey(sp, key):
		return Peeked{}, "a function whose initial properties are not stored yet"
	case h.kind == KindArray && key == sp.Key(KeyLength):
		return Peeked{
			kind:   PeekLength,
			holder: h,
			length: float64(h.length),
		}, ""
	case h.class == ClassTypedArray && IsCanonicalNumericString(key):
		return Peeked{
			kind:   PeekNumericMiss,
			holder: h,
		}, ""
	}
	q, ok := h.shape.Lookup(key)
	if !ok {
		if h.pinned&pinnedGlobalSlots != 0 && h == h.shape.realm.global {
			if _, _, pending := RealmPendingBuiltinGlobal(h.shape.realm, key); pending {
				return Peeked{}, "an unmaterialized built-in global"
			}
		}
		return Peeked{}, ""
	}
	p = Peeked{
		kind:   PeekData,
		holder: h,
		prop:   q,
	}
	if q.flags&FlagAccessor != 0 {
		p.kind = PeekAccessor
	}
	return p, ""
}

// originalFailure is agent.cacheFailure for a check that does not know the running instruction.
func originalFailure(cache string, key *Object, got, want string) string {
	if key != nil {
		cache += " of " + DisplayString(ObjectValue(key))
	}
	return "storage: " + CacheMismatch(cache, got, want)
}

// CacheMismatch describes a cache that answered with got where the lookup finds want.
func CacheMismatch(cache, got, want string) string {
	return cache + " answered " + got + ", but the lookup finds " + want
}

// checkArrayIteration checks what r.arrayIter, which [SpaceArrayIterationUnmodified] has brought up
// to date, says about the iteration of the arrays of r.
func (r *RealmPart) checkArrayIteration() {
	c := &r.arrayIter
	values := r.intrinsics[IntrinsicArrayPrototypeValues]
	next := r.intrinsics[IntrinsicArrayIteratorPrototypeNext]
	if c.hasOriginalMethods(r) {
		if ap := r.intrinsics[IntrinsicArrayPrototype]; !ObjectIsLazyPrototype(ap) {
			r.checkOriginal(ap, r.WellKnownSymbol(SymbolIterator), values)
		}
		if proto := r.intrinsics[IntrinsicArrayIteratorPrototype]; proto != nil {
			r.checkOriginal(proto, r.Key(KeyNext), next)
		}
	}
	if c.noReturn {
		RealmCheckNoIteratorReturn(r)
	}
}

// RealmCheckNoIteratorReturn checks that the array iterators of r have no return method.
func RealmCheckNoIteratorReturn(r *RealmPart) {
	key := r.Key(KeyReturn)
	proto := r.intrinsics[IntrinsicArrayIteratorPrototype]
	if proto == nil {
		proto = r.intrinsics[IntrinsicObjectPrototype]
		if ObjectIsLazyPrototype(proto) {
			return
		}
	}
	if p := RealmPeekFrom(r, proto, key); p.kind != PeekMiss {
		panic(originalFailure("the array iteration cache", key, "no property", p.String()))
	}
}

// RealmCheckPlainArrayIteration checks the array iteration cache for o.
func RealmCheckPlainArrayIteration(r *RealmPart, o *Object) {
	if o.shape != r.shapes.array || !SpaceArrayIterationUnmodified(r.Space, r) {
		return
	}
	if ObjectIsLazyPrototype(r.intrinsics[IntrinsicArrayPrototype]) {
		return
	}
	r.checkOriginal(o, r.WellKnownSymbol(SymbolIterator), RealmIntrinsic(r, IntrinsicArrayPrototypeValues))
}

// checkOriginal checks that the property key of o is a data property whose value is want.
func (r *RealmPart) checkOriginal(o, key, want *Object) {
	if p := RealmPeekFrom(r, o, key); p.kind != PeekData || p.Slot().o != want {
		panic(originalFailure("the cache of original properties", key, fmt.Sprintf("the function %p", want), p.String()))
	}
}

// checkUnmodifiedRegExp checks that o finds the properties recorded by
// [RealmPart.RecordRegExpOriginals].
func (r *RealmPart) checkUnmodifiedRegExp(o *Object) {
	proto := RealmIntrinsic(r, IntrinsicRegExpPrototype)
	for i := range r.regExpOriginals.props {
		q := &r.regExpOriginals.props[i]
		start := q.holder
		if start == proto {
			start = o
		}
		p := RealmPeekFrom(r, start, q.key)
		ok := p.holder == q.holder
		switch p.kind {
		case PeekData:
			ok = ok && q.flags&FlagAccessor == 0 && p.Slot().o == q.value
		case PeekAccessor:
			ok = ok && q.flags&FlagAccessor != 0 && ValueAccessor(*p.Slot()).getter == q.value
		default:
			ok = false
		}
		if !ok {
			panic(originalFailure("the cache of RegExp properties", q.key, fmt.Sprintf("the function %p", q.value), p.String()))
		}
	}
}

// checkRegExpShape checks that the own lastIndex property of o is a writable data property in slot
// 0, if o has the shape that says so.
func (r *RealmPart) checkRegExpShape(o *Object) {
	s := r.shapes.regExp
	if s == nil || o.shape != s {
		return
	}
	p, _ := SpacePeekOwn(r.Space, o, r.Key(KeyLastIndex))
	if p.kind != PeekData || p.prop.slot != 0 || p.prop.flags != FlagWritable || s.proto != RealmIntrinsic(r, IntrinsicRegExpPrototype) {
		panic(originalFailure("the RegExp shape", r.Key(KeyLastIndex), "the slot 0", p.String()))
	}
}

// checkEnumerable checks what the shared shape s remembers about its enumerable properties.
func (s *Shape) checkEnumerable() {
	if want := s.sharedHasEnumerableString(); (s.enumerable == enumerableSome) != want {
		panic("storage: " + CacheMismatch("the cache of enumerable properties", fmt.Sprint(!want), fmt.Sprint(want)))
	}
}

// maxCheckedSparseIndices is the number of properties up to which checkSparseIndices lists them
// again, which bounds its cost.
const maxCheckedSparseIndices = 4096

// checkSparseIndices checks the array indices that c remembers of the shape s.
func (c *sparseIndexCache) checkSparseIndices(s *Shape) {
	if s.count > maxCheckedSparseIndices {
		return
	}
	var want []uint32
	for _, k := range s.Keys() {
		if k.kind == KindString {
			if i, ok := StringIndex(ObjectRawString(k)); ok {
				want = append(want, i)
			}
		}
	}
	slices.Sort(want)
	if !slices.Equal(c.indices, want) {
		panic("storage: " + CacheMismatch("the cache of array indices", fmt.Sprint(c.indices), fmt.Sprint(want)))
	}
}
