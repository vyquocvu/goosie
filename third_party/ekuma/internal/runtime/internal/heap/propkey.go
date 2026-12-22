// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"math"
	"strconv"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/shortstrings"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// PropKey is a property key: an array index when key is nil, otherwise an interned string or a symbol.
type PropKey struct {
	key *Object
	idx uint32
}

// IndexKey returns the property key for the array index i.
func IndexKey(i uint32) PropKey {
	return PropKey{idx: i}
}

// NamedKey returns the property key for key, which is an interned string or a symbol.
func NamedKey(key *Object) PropKey {
	return PropKey{key: key}
}

func (k PropKey) Key() *Object { return k.key }
func (k PropKey) Idx() uint32  { return k.idx }

func (k PropKey) IsIndex() bool {
	return k.key == nil
}

// IsSymbol reports whether k is a symbol.
func (k PropKey) IsSymbol() bool {
	return k.key != nil && k.key.kind == KindSymbol
}

// KeyOfString returns the property key for the string s.
// It does not keep s.
func (r *RealmPart) KeyOfString(s wtf8.String) PropKey {
	if i, ok := StringIndex(s); ok {
		return PropKey{idx: i}
	}
	return PropKey{
		key: r.Intern(s),
	}
}

// RealmKeyOfStringUnpolled returns the property key for the string s without polling for interruptions.
// It does not keep s.
func RealmKeyOfStringUnpolled(r *RealmPart, s wtf8.String) PropKey {
	if i, ok := StringIndex(s); ok {
		return PropKey{idx: i}
	}
	return PropKey{
		key: r.InternUnpolled(s),
	}
}

// RealmIndexName returns the key under which the array index i is stored in a shape.
func RealmIndexName(r *RealmPart, i uint32) *Object {
	if i < 10 {
		return Character(byte('0' + i)).o
	}
	var buf [10]byte
	s := wtf8.String(strconv.AppendUint(buf[:0], uint64(i), 10))
	if o := r.strings.lookup(s); o != nil {
		return o
	}
	return r.strings.add(wtf8.CloneUnpolled(s))
}

// SpaceIndexKey returns the interned key for the index i, or nil when the key is not interned,
// in which case no object has a property with that key.
func SpaceIndexKey(sp *Space, i uint32) *Object {
	if i < 10 {
		return Character(byte('0' + i)).o
	}
	var buf [10]byte
	return sp.strings.lookup(wtf8.String(strconv.AppendUint(buf[:0], uint64(i), 10)))
}

// QueryKey is a property key for an operation that only reads properties. It may be a string that
// no property key has.
type QueryKey struct {
	// key and idx are as in [PropKey], except that key is not interned when idx is MissingKey.
	key *Object
	idx uint32
}

// MissingKey is the idx of a query key whose key has the contents of no property key.
const MissingKey = 1

// MissingQueryKey returns the query key for key, which is a string that is not interned.
func MissingQueryKey(key *Object) QueryKey {
	return QueryKey{key: key, idx: MissingKey}
}

func (k QueryKey) Key() *Object { return k.key }
func (k QueryKey) Idx() uint32  { return k.idx }

func (k QueryKey) Missing() bool {
	return k.key != nil && k.idx == MissingKey
}

type shortText struct {
	textObject
	buf [shortstrings.MaxBytes]byte
}

// SpaceShortQueryKey returns the query key for the short string v, which is not interned.
func SpaceShortQueryKey(sp *Space, v Value) QueryKey {
	data := shortstrings.Bytes(math.Float64bits(v.n))
	n := len(ObjectRawString(v.o))
	// s does not escape through StringIndex or lookupInterned.
	s := wtf8.String(unsafe.String(&data[0], n))
	if i, ok := StringIndex(s); ok {
		return QueryKey{idx: i}
	}
	if o := sp.lookupInterned(s); o != nil {
		return QueryKey{key: o}
	}
	t := &shortText{
		kind:       KindString,
		shape:      v.o.shape,
		objectTail: &zeroTail,
		buf:        data,
	}
	t.text = wtf8.String(unsafe.String(&t.buf[0], n))
	return QueryKey{
		key: newText(&t.textObject),
		idx: MissingKey,
	}
}

// SpaceQueryStringKey returns the query key for the string o.
func SpaceQueryStringKey(sp *Space, o *Object) QueryKey {
	c := o.String()
	if len(c) > 0 && c[0] >= '0' && c[0] <= '9' {
		if i, ok := ObjectArrayIndex(o); ok {
			return QueryKey{idx: i}
		}
	}
	if o.flags&objInterned != 0 {
		return QueryKey{key: o}
	}
	if k, ok := ObjectCachedKey(o); ok {
		return QueryKey{key: k}
	}
	if k := sp.lookupInterned(c); k != nil {
		ObjectSetExtState(o, k)
		return QueryKey{key: k}
	}
	return QueryKey{key: o, idx: MissingKey}
}

// isEnumerableString reports whether key is a string and flags make the property enumerable.
func isEnumerableString(key *Object, flags uint8) bool {
	return key.kind == KindString && flags&FlagEnumerable != 0
}

// enumerableKey returns key as a property key when it is a string and flags make it enumerable,
// and the zero PropKey otherwise.
func enumerableKey(key *Object, flags uint8) PropKey {
	if isEnumerableString(key, flags) {
		return PropKey{key: key}
	}
	return PropKey{}
}

// maxNumberStringLen bounds the length of the string of a number, such as
// "-1.2345678901234567e-308".
const maxNumberStringLen = 32

// IsCanonicalNumericString reports whether CanonicalNumericIndexString returns a number for the string key.
// The array indices are not named keys, so they are not considered.
func IsCanonicalNumericString(key *Object) bool {
	if key.kind != KindString {
		return false
	}
	s := key.String()
	if len(s) == 0 {
		return false
	}
	if c := s[0]; c != '-' && c != 'I' && c != 'N' && (c < '0' || c > '9') {
		return false
	}
	if s == "-0" {
		return true
	}
	// The string of a number is short.
	if len(s) > maxNumberStringLen {
		return false
	}
	return numconv.NumberToString(numconv.StringToNumber(nil, s)) == s
}

// AppendIndexRun appends the keys of the indices from i up to j to keys.
func AppendIndexRun(keys []PropKey, i, j int) []PropKey {
	for ; i < j; i++ {
		keys = append(keys, IndexKey(uint32(i)))
	}
	return keys
}

// AppendElemRun appends the keys of the elements of o from start to end to keys.
func AppendElemRun(keys []PropKey, o *Object, start, end int) []PropKey {
	if o.isPacked() {
		return AppendIndexRun(keys, start, end)
	}
	for i, e := range o.valueElems()[start:end] {
		if !e.IsHole() {
			keys = append(keys, IndexKey(uint32(start+i)))
		}
	}
	return keys
}

// appendEnumerableNames appends the enumerable string keys among names, which are keys of the
// private shape s, to keys.
func appendEnumerableNames(keys []PropKey, s *Shape, names []*Object) []PropKey {
	for _, k := range names {
		if k != nil && k.kind == KindString && s.table[k].flags&FlagEnumerable != 0 {
			keys = append(keys, NamedKey(k))
		}
	}
	return keys
}
