// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"unsafe"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// [Object] flags.
const (
	// objInterned marks a string that is the unique representative of its contents,
	// so that it can serve as a property key compared by identity.
	objInterned uint8 = 1 << iota

	// objASCIIKnown says that objASCII is valid.
	objASCIIKnown
	objASCII

	// objNotExtensible marks an object that refuses new properties.
	objNotExtensible

	// objIsProto marks an object that is the prototype of some shape. Changing the properties
	// of such an object invalidates the inline caches that looked through it.
	objIsProto

	// objFrozenLength marks an array whose length is not writable, or a private name for a method.
	objFrozenLength

	// objSparse marks an object that has properties with array index keys outside elems:
	// they are in the shape under their canonical string keys. elems only ever holds
	// data properties that are writable, enumerable and configurable.
	objSparse

	// objExotic marks an object whose named properties cannot be found by looking at its shape alone.
	objExotic
)

// objDeque marks a string whose builder word holds a *DequeBuf rather than a *StringBuf.
const objDeque = objFrozenLength

// objExclusive marks a string or BigInt owned by a variable's register and eligible for
// in-place updates. Its bit is that of objSparse, which only objects use.
const objExclusive = objSparse

// objKept marks an interned string that the agent keeps alive for as long as it lives. Its bit is
// that of objIsProto, which strings never use.
const objKept = objIsProto

// objShortPlaceholder marks the shared per-length placeholder objects of packed short strings.
// Its bit is that of objNotExtensible, which strings never use.
const objShortPlaceholder = objNotExtensible

// objOwnedText marks a string whose backing text is known to be smaller than limits.MinDetachBackingBytes
// and not a slice of a larger string. Its bit is that of objExotic, which strings never use.
const objOwnedText = objExotic

// [Object] pinned bits, which mark storage that stays reachable after the slots or the elements
// of the object move out of it.
const (
	// pinnedSlots and pinnedElems mark slots and elements that may be in the object's allocation.
	pinnedSlots uint8 = 1 << iota
	pinnedElems

	// pinnedGlobalSlots marks the slots of a global object or of the global lexical bindings,
	// which the inline caches of global variables point into.
	pinnedGlobalSlots
)

// sharedElems is the bit of [Object.pinned] that marks elements which are the constants of an
// array literal, shared by the arrays that it made. They have no holes and no room for more
// elements.
const sharedElems = pinnedGlobalSlots << 1

// packedNums is the bit of [Object.pinned] that marks arrays and plain objects whose elements are
// stored as float64 values in [objectTail.elemsData].
const packedNums = sharedElems << 1

// packedInts is the bit of [Object.pinned] that marks arrays whose elements are stored as
// int32 values in [objectTail.elemsData].
const packedInts = packedNums << 1

// packedMask matches either packed numeric array representation.
const packedMask = packedNums | packedInts

// sharedTail is the bit of [Object.pinned] that marks an object sharing another object's
// read-only [objectTail] (in particular [RealmNewArrayOfConstants] sharing the template's
// tail). Any write to the tail must give the object a tail of its own first via [Object.ownTail].
const sharedTail = packedInts << 1

// pinnedSampled is the bit of [Object.pinned] that marks an object recorded as a shape's
// sampled instance.
const pinnedSampled = sharedTail << 1

// pinnedSliceText marks a string allocated as a [sliceText] that records its backing buffer
// byte length. It occupies bit 7 of [Object.pinned], above [ConcatCount]'s 6 bits.
const pinnedSliceText uint8 = 1 << 7

// concatCountMask masks the 6 bits of [Object.pinned] used by [ConcatCount] on strings.
const concatCountMask uint8 = 1<<6 - 1

// class distinguishes the built-in objects that have internal state or exotic behavior.
type class uint8

const (
	ClassObject class = iota
	ClassArray
	ClassFunction
	ClassError
	ClassBoolean
	ClassNumber
	ClassString
	ClassSymbol
	ClassBigInt
	ClassArguments
	ClassDate
	ClassRegExp
	ClassMap
	ClassSet
	ClassWeakMap
	ClassWeakSet
	ClassWeakRef
	ClassFinalizationRegistry
	classArrayBuffer
	ClassTypedArray
	classDataView
	ClassPromise
	ClassGenerator
	ClassProxy
	ClassGlobalProxyHandler
	ClassIterator
	ClassForIn
	ClassPrivateName
	ClassModuleNamespace
	ClassRawJSON
	ClassDisposableStack
	ClassAsyncDisposableStack
	ClassTemporal
	ClassIntl
	ClassShadowRealm
	ClassModuleSource
	// ClassLazy is an ordinary object whose properties are not defined yet.
	ClassLazy

	// ClassEvalScope is the scope of OpEvalScope, whose properties are the variables that
	// direct evals declare in a function.
	ClassEvalScope

	// classDeferredAccessor marks an internal accessor template.
	classDeferredAccessor
)

// Object is every heap value: plain objects, arrays, functions, strings, symbols, and the singletons.
type Object struct {
	kind  Kind
	class class
	flags uint8

	// pinned holds the pinned bits of the storage of slots and elems, [sharedElems],
	// [packedNums], [packedInts], and [sharedTail]. A string, which has none of these, holds its
	// [ConcatCount] in the low bits instead.
	pinned uint8

	// length is the length of an array (which is at least its element count), 0 or the array index
	// plus one for a string (see [ObjectArrayIndex]), or packed slotLen | slotCap<<16 for objects
	// with properties other than arrays (when slotCap < slotCapOverflow; larger capacities and
	// array slot counts live in [objectMeta]).
	length uint32

	// shape is the layout of slots. Only the singletons and internal values have none.
	shape *Shape

	// objectTail holds what plain objects and most strings do not need. It is never nil: such an
	// object shares zeroTail (or a shared template tail when [sharedTail] is set), which is never
	// written. See [Object.ownTail].
	*objectTail

	// slots points to the values of the named properties in the order of the shape. Primitive
	// values have none: a string or a symbol is a [textObject] whose text begins at this offset.
	// See [ObjectRawString].
	slots *Value
}

// ObjectRawString returns the stored WTF-8 bytes of a string or the description of a symbol.
// Strings backed by [StringBuf] or [DequeBuf] are in forward order.
// For packed short string placeholders, only the byte length is meaningful.
func ObjectRawString(o *Object) wtf8.String {
	if ValidateExec && o.kind != KindString && o.kind != KindSymbol {
		panic("storage: RawString on non-string/symbol object")
	}
	return (*textObject)(unsafe.Pointer(o)).text
}

// isShortPlaceholder reports whether o is a shared per-length placeholder for packed short strings.
func (o *Object) isShortPlaceholder() bool {
	return o.kind == KindString && o.flags&objShortPlaceholder != 0
}

// setRawString sets the stored bytes of a string or the description of a symbol.
func (o *Object) setRawString(s wtf8.String) {
	if ValidateExec && (o.kind != KindString && o.kind != KindSymbol || o.isShortPlaceholder()) {
		panic("storage: SetRawString on non-string/symbol or short-string placeholder")
	}
	(*textObject)(unsafe.Pointer(o)).text = s
}

// textObject is an Object of a string or a symbol, with its text starting at the offset of
// [Object.slots]. Its prefix layout matches [Object] with the same pointers at the same offsets,
// followed by the length word of text and builder. Every string and symbol is allocated as a
// textObject (or [textTailObject]), so that the collector sees its pointers.
type textObject struct {
	kind   Kind
	class  class
	flags  uint8
	pinned uint8
	length uint32
	shape  *Shape
	*objectTail
	text wtf8.String

	// builder is the builder that the string is backed by: a *DequeBuf when the string is
	// marked objDeque, and a *StringBuf otherwise. See concat.go.
	builder unsafe.Pointer
}

// The prefix layouts of textObject and Object must agree.
const (
	_ = -uint(unsafe.Sizeof(Object{}) ^ (8 + 3*unsafe.Sizeof(uintptr(0))))
	_ = -uint(unsafe.Sizeof(wtf8.String("")) ^ (2 * unsafe.Sizeof(uintptr(0))))
	_ = -uint(unsafe.Sizeof(textObject{}) ^ (unsafe.Sizeof(Object{}) + 2*unsafe.Sizeof(uintptr(0))))
	_ = -uint(unsafe.Offsetof(textObject{}.length) ^ unsafe.Offsetof(Object{}.length))
	_ = -uint(unsafe.Offsetof(textObject{}.shape) ^ unsafe.Offsetof(Object{}.shape))
	_ = -uint(unsafe.Offsetof(textObject{}.objectTail) ^ unsafe.Offsetof(Object{}.objectTail))
	_ = -uint(unsafe.Offsetof(textObject{}.text) ^ unsafe.Offsetof(Object{}.slots))
)

// stringBuilder returns the builder word of the string o.
func (o *Object) stringBuilder() unsafe.Pointer {
	return (*textObject)(unsafe.Pointer(o)).builder
}

// tailBuf returns the buffer of a tail builder string, or nil.
func (o *Object) tailBuf() *StringBuf {
	if o.flags&objDeque != 0 {
		return nil
	}
	return (*StringBuf)((*textObject)(unsafe.Pointer(o)).builder)
}

// dequeBuf returns the buffer of a double-ended builder string, or nil.
func (o *Object) dequeBuf() *DequeBuf {
	if o.flags&objDeque == 0 {
		return nil
	}
	return (*DequeBuf)((*textObject)(unsafe.Pointer(o)).builder)
}

// setBufText updates the text of an exclusive builder string to sb's current contents.
func (o *Object) setBufText(sb *StringBuf) {
	(*textObject)(unsafe.Pointer(o)).text = wtf8.String(unsafe.String(unsafe.SliceData(sb.buf), len(sb.buf)))
}

// setDequeText updates the text of an exclusive deque builder string to d's current contents.
func (o *Object) setDequeText(d *DequeBuf) {
	(*textObject)(unsafe.Pointer(o)).text = wtf8.String(unsafe.String(&d.buf[d.start], d.end-d.start))
}

func (o *Object) checkSetBufText(sb *StringBuf) {
	if o.kind != KindString || o.flags&(objExclusive|objInterned|objDeque|objASCIIKnown|objASCII) != objExclusive|objASCIIKnown|objASCII || o.length != 0 || o.tailBuf() != sb {
		panic("storage: SetBufText on a string that is not an exclusive ASCII tail builder")
	}
}

func (o *Object) checkSetDequeText(d *DequeBuf) {
	if o.kind != KindString || o.flags&(objExclusive|objInterned|objDeque|objASCIIKnown|objASCII) != objExclusive|objDeque|objASCIIKnown|objASCII || o.length != 0 || o.dequeBuf() != d {
		panic("storage: SetDequeText on a string that is not an exclusive ASCII deque builder")
	}
}

// ObjectClearBuilder detaches the string o from its builder.
func ObjectClearBuilder(o *Object) {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: ClearBuilder on non-string or short-string placeholder")
	}
	(*textObject)(unsafe.Pointer(o)).builder = nil
}

// newText returns the Object of t.
func newText(t *textObject) *Object {
	return (*Object)(unsafe.Pointer(t))
}

// textTailObject is a textObject together with its tail.
type textTailObject struct {
	textObject
	tail objectTail
}

func (t *textTailObject) init() *Object {
	t.objectTail = &t.tail
	return newText(&t.textObject)
}

// keyTextObject is a textObject for an interned string or symbol, carrying a monotonic keyID
// so shape transitions can key on keyID without taking weak pointers to shared strings.
type keyTextObject struct {
	textObject
	keyID uint64
}

// keyTextTailObject is a keyTextObject together with its tail.
type keyTextTailObject struct {
	keyTextObject
	tail objectTail
}

func (t *keyTextTailObject) init() *Object {
	t.objectTail = &t.tail
	return newText(&t.textObject)
}

const (
	_ = -uint(unsafe.Offsetof(keyTextObject{}.textObject))
	_ = -uint(unsafe.Offsetof(keyTextTailObject{}.keyTextObject))
)

// propertyKeyID returns the monotonic key ID of an interned string or symbol.
func (o *Object) propertyKeyID() uint64 {
	if ValidateExec && (o.kind != KindSymbol && (o.kind != KindString || o.flags&objInterned == 0)) {
		panic("storage: propertyKeyID on non-key object")
	}
	return (*keyTextObject)(unsafe.Pointer(o)).keyID
}

// objectTail holds the fields of an object that plain objects do not use.
type objectTail struct {
	// elemsData, elemsLen, and elemsCap hold the dense array-index elements: *Value when
	// neither [packedNums] nor [packedInts] is set (missing elements hold Hole), *float64 when
	// [packedNums] is set, or *int32 when [packedInts] is set on [Object.pinned].
	elemsData unsafe.Pointer
	elemsLen  int
	elemsCap  int

	// fn is set for a callable object. A closure must call ObjectOwnFunction before changing its state.
	fn *Function

	// ext is the internal state of a built-in object or the push size hint of a closure.
	// A string may store its cached property key here directly or in [stringMeta].
	// For a symbol it is true when the symbol has a description.
	// When the object has side data, ext is its *objectMeta, or *weakEntries when it only has
	// weak collection entries, which holds the internal state instead. See [ObjectExtState]
	// and [Object.meta].
	ext any
}

// zeroTail is the tail of the objects that have no elements, function state or internal state.
var zeroTail objectTail

// ownTail returns the tail of o, which it gives o first if o shares zeroTail or a shared tail.
func (o *Object) ownTail() *objectTail {
	if o.objectTail == &zeroTail || (o.kind != KindString && o.pinned&sharedTail != 0) {
		o.newTail()
	}
	return o.objectTail
}

// newTail gives o a tail of its own. It stays out of line so that ownTail can be inlined.
//
//go:noinline
func (o *Object) newTail() {
	t := &objectTail{}
	if o.kind != KindString && o.pinned&sharedTail != 0 {
		t.elemsData = o.elemsData
		t.elemsLen = o.elemsLen
		t.elemsCap = o.elemsCap
		o.pinned &^= sharedTail
	}
	o.objectTail = t
}

// PropertyObject keeps an object's header and its tail in one allocation, for the objects that
// have elements, function state or internal state.
type PropertyObject struct {
	Object
	objectTail
}

func (o *PropertyObject) init() *Object {
	o.Object.objectTail = &o.objectTail
	return &o.Object
}

// plainObject is an object without a tail of its own.
type plainObject struct {
	Object
}

func (o *plainObject) init() *Object {
	o.Object.objectTail = &zeroTail
	return &o.Object
}

// weakTail gives an object its own tail and entry store in one allocation.
type weakTail struct {
	objectTail
	entries weakEntries
}

// stringMeta caches UTF-16 indexing information and the interned key of a string.
type stringMeta struct {
	// length and cursor are the cached UTF-16 view of a string that is not ASCII:
	// its length, or 0 before it is known, and the position of the most recent access.
	// Host strings can exceed MaxStringLength. Only the cursor requires 32-bit offsets.
	length int
	cursor stringPos

	// checkpoints holds the positions of the code units of such a string whose indices are
	// multiples of checkpointInterval, once an access far from cursor needed one. See
	// [checkpointsOf].
	checkpoints *[]uint32

	// cachedKey holds the interned property key matching this string once looked up.
	cachedKey *Object
}

// objectMeta is the side data that few non-string objects need:
// the entries in weak collections of an object or a symbol, the empty shapes of the objects
// whose prototype is this object, and the room that removing the first elements of an array left.
type objectMeta struct {
	// weak holds the values that the weak collections associate with an object or a symbol,
	// by collection. See [WeakTable].
	weak *weakEntries

	protoShapes prototypeShapeCache

	// otherProtoShapes holds the roots for receivers with special named properties.
	otherProtoShapes *[DelegatedRoot - ArrayRoot]prototypeShapeCache

	// shiftedElems is the number of unused values before the elements of an array in their
	// storage, left by removing the first elements. It counts only while the elements have the
	// capacity shiftedCap: growing them makes the capacity greater, and the operations that can
	// make it smaller keep the two in step. See [ObjectElemsStorage].
	shiftedElems int
	shiftedCap   int

	// slotLen and slotCap hold the length and capacity of [Object.slots] for arrays with named
	// properties (other than exact-fit match results) and for objects whose slot capacity reaches
	// slotCapOverflow.
	slotLen int
	slotCap int

	// ext is the internal state of the object that has this side data.
	ext any

	// hostData is the host-defined data associated with the object.
	hostData any
}

// isEmpty reports whether m holds no non-zero side data.
func (m *objectMeta) isEmpty() bool {
	return m.weak == nil &&
		m.protoShapes == (prototypeShapeCache{}) &&
		m.otherProtoShapes == nil &&
		m.shiftedElems == 0 &&
		m.shiftedCap == 0 &&
		m.slotLen == 0 &&
		m.slotCap == 0 &&
		m.ext == nil &&
		m.hostData == nil
}

// HostData returns the host data associated with o, or nil when it has none.
func (o *Object) HostData() any {
	if m := o.meta(); m != nil {
		return m.hostData
	}
	return nil
}

// SetHostData associates data with o.
func (o *Object) SetHostData(data any) {
	if data == nil {
		if m := o.meta(); m != nil {
			m.hostData = nil
		}
		return
	}
	o.ensureMeta().hostData = data
}

// ObjectExtState returns the internal state of o.
func ObjectExtState(o *Object) any {
	switch ext := o.ext.(type) {
	case *objectMeta:
		return ext.ext
	case *stringMeta:
		if ext.cachedKey == nil {
			return nil
		}
		return ext.cachedKey
	case *weakEntries:
		return nil
	default:
		return ext
	}
}

// ObjectSetExtState sets the internal state of o to v.
func ObjectSetExtState(o *Object, v any) {
	if ValidateExec && o.isShortPlaceholder() {
		panic("storage: SetExtState on short-string placeholder")
	}
	switch ext := o.ext.(type) {
	case *objectMeta:
		ext.ext = v
		return
	case *stringMeta:
		if v == nil {
			ext.cachedKey = nil
		} else {
			ext.cachedKey = v.(*Object)
		}
		return
	case *weakEntries:
		if v != nil {
			o.ownTail().ext = &objectMeta{
				weak: ext,
				ext:  v,
			}
		}
		return
	}
	if v != nil || o.objectTail != &zeroTail {
		o.ownTail().ext = v
	}
}

// ObjectExtConcatCount returns the concatenation count of the string o, or 0.
func ObjectExtConcatCount(o *Object) ConcatCount {
	if ValidateExec && o.kind != KindString {
		panic("storage: ExtConcatCount on non-string")
	}
	return ConcatCount(o.pinned & concatCountMask)
}

// ObjectCachedKey returns the cached interned property key for the string o, and reports whether there
// is one.
func ObjectCachedKey(o *Object) (*Object, bool) {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: CachedKey on non-string or short-string placeholder")
	}
	if k, ok := o.ext.(*Object); ok {
		return k, true
	}
	if m, ok := o.ext.(*stringMeta); ok {
		return m.cachedKey, m.cachedKey != nil
	}
	return nil, false
}

// meta returns the side data of the non-string object o, or nil when it has none.
func (o *Object) meta() *objectMeta {
	if ValidateExec && o.kind == KindString {
		panic("storage: meta on KindString")
	}
	m, _ := o.ext.(*objectMeta)
	return m
}

// ensureMeta returns the side data of the non-string object o, creating it if needed.
func (o *Object) ensureMeta() *objectMeta {
	if ValidateExec && (o.kind == KindString || o.isShortPlaceholder()) {
		panic("storage: ensureMeta on KindString or short-string placeholder")
	}
	if m := o.meta(); m != nil {
		return m
	}
	m := &objectMeta{}
	if w, ok := o.ext.(*weakEntries); ok {
		m.weak = w
	} else {
		m.ext = o.ext
	}
	o.ownTail().ext = m
	return m
}

// stringMeta returns the UTF-16 indexing metadata of the string o, or nil when it has none.
func (o *Object) stringMeta() *stringMeta {
	if ValidateExec && o.kind != KindString {
		panic("storage: stringMeta on non-string")
	}
	m, _ := o.ext.(*stringMeta)
	return m
}

// ensureStringMeta returns the UTF-16 indexing metadata of the string o, creating it if needed.
func (o *Object) ensureStringMeta() *stringMeta {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: ensureStringMeta on non-string or short-string placeholder")
	}
	if m := o.stringMeta(); m != nil {
		return m
	}
	m := &stringMeta{}
	if k, ok := o.ext.(*Object); ok {
		m.cachedKey = k
	}
	o.ownTail().ext = m
	return m
}

func (o *Object) weak() *weakEntries {
	switch ext := o.ext.(type) {
	case *weakEntries:
		return ext
	case *objectMeta:
		return ext.weak
	default:
		return nil
	}
}

func (o *Object) ensureWeak() *weakEntries {
	switch ext := o.ext.(type) {
	case *weakEntries:
		return ext
	case nil:
		if o.objectTail == &zeroTail {
			t := &weakTail{}
			t.ext = &t.entries
			o.objectTail = &t.objectTail
			return &t.entries
		}
		w := &weakEntries{}
		o.ownTail().ext = w
		return w
	default:
		m := o.ensureMeta()
		if m.weak == nil {
			m.weak = &weakEntries{}
		}
		return m.weak
	}
}

// ObjectDelegatesPropertyAccess reports whether a lookup must use the object's property operations
// even when its storage has no matching key.
func ObjectDelegatesPropertyAccess(o *Object) bool {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: DelegatesPropertyAccess on non-object")
	}
	return o.flags&objExotic != 0 && o.shape.family == DelegatedRoot
}

// ObjectIndicesInElements reports whether elems accounts for all own indexed properties.
func ObjectIndicesInElements(o *Object) bool {
	return (o.kind == KindObject && o.class == ClassObject || o.kind == KindArray) && o.flags&(objSparse|objExotic) == 0
}

// hasSpecialNamedProperties reports whether o's named properties cannot be resolved or mutated
// through its shape alone: exotic objects (proxies, lazy objects/prototypes, functions,
// namespaces, arguments) and the global object and the global lexical bindings object of a
// realm.
func (o *Object) hasSpecialNamedProperties() bool {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: HasSpecialNamedProperties on non-object")
	}
	return o.flags&objExotic != 0 || o.pinned&pinnedGlobalSlots != 0
}

// ObjectIsPlainFieldTarget reports whether a new enumerable data field can be added directly to o's
// shape without exotic, prototype, extensibility, or global-object checks.
func ObjectIsPlainFieldTarget(o *Object) bool {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: IsPlainFieldTarget on non-object")
	}
	return o.class == ClassObject && o.flags&(objNotExtensible|objIsProto|objExotic) == 0 && o.pinned&pinnedGlobalSlots == 0
}

// ObjectIsPlainIndexedDeleteTarget reports whether deleting an array index on o can update elems
// directly without falling back to DeleteProp (excluding exotic, sparse, String, and TypedArray).
func ObjectIsPlainIndexedDeleteTarget(o *Object) bool {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: IsPlainIndexedDeleteTarget on non-object")
	}
	return o.flags&(objExotic|objSparse) == 0 && o.class != ClassString && o.class != ClassTypedArray
}

// ObjectIsPlainOwnKeysTarget reports whether o's enumerable own keys can be read directly from its
// elements and shape without invoking OwnKeys.
func ObjectIsPlainOwnKeysTarget(o *Object) bool {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: IsPlainOwnKeysTarget on non-object")
	}
	return (o.class == ClassObject || o.class == ClassArray || o.class == ClassFunction) &&
		o.flags&(objSparse|objExotic) == 0 && o.pinned&pinnedGlobalSlots == 0
}

// ObjectIsPlainForInTarget reports whether for-in can enumerate o's own keys from elems and shape
// without calling OwnKeys.
func ObjectIsPlainForInTarget(o *Object) bool {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: IsPlainForInTarget on non-object")
	}
	return o.flags&(objExotic|objSparse) == 0 && o.pinned&pinnedGlobalSlots == 0 && o.class != ClassString && o.class != ClassTypedArray && !o.hasHole()
}

// ObjectTypedArrayState returns the internal state of a TypedArray object, or (nil, false).
func ObjectTypedArrayState(o *Object) (*TypedArray, bool) {
	if o.class != ClassTypedArray {
		return nil, false
	}
	return ObjectExtState(o).(*TypedArray), true
}

// NewObject returns a new empty object with the prototype proto, which may be nil.
func (r *RealmPart) NewObject(proto *Object) *Object {
	return NewObject(RealmShapeFor(r, proto))
}

func NewObject(s *Shape) *Object {
	return (&plainObject{Object{
		kind:  KindObject,
		shape: s,
	}}).init()
}

// maxInstanceSlots bounds the room for properties that NewInstance gives an object.
const maxInstanceSlots = 16

// branchedInstanceSlots is the room for properties that NewInstance gives an object when
// the objects with its shape have been given different properties.
const branchedInstanceSlots = 4

// NewInstance returns a new empty ordinary object with the shape s, with room for the
// properties that objects with s usually gain next.
func NewInstance(s *Shape) *Object {
	var n int
	var sample bool
	if s.transitions.rest.entries != nil {
		// The prototype of a subclass also starts with s.
		n = branchedInstanceSlots
	} else {
		if s.extraSlots > 0 {
			s.allocCount++
			if s.allocCount == 0 {
				sample = s.checkExtraSlots()
			}
		}
		n = int(s.extraSlots)
	}
	o, slots := newObjectWithStorage(min(n, maxInstanceSlots))
	o.kind = KindObject
	o.shape = s
	o.initSlots(slots[:0])
	if sample {
		s.sample = weak.Make(o)
		o.pinned |= pinnedSampled
	}
	return o
}

func ctorFieldVal(f ctorField, args []Value) Value {
	switch f.kind {
	case ctorFieldParam:
		if int(f.param) < len(args) {
			return args[f.param]
		}
		return Undefined
	case ctorFieldParamOrDefault:
		if int(f.param) < len(args) && args[f.param].o != nil {
			return args[f.param]
		}
		return f.val
	case ctorFieldParamOrFalsyDefault:
		if int(f.param) < len(args) && ToBoolean(args[f.param]) {
			return args[f.param]
		}
		return f.val
	}
	return f.val
}

func ctorFalsyDefault(v, def Value) Value {
	if v.o == numberObject {
		if v.n != 0 && v.n == v.n {
			return v
		}
		return def
	}
	if ToBoolean(v) {
		return v
	}
	return def
}

// NewSimpleInstance creates an instance directly at finalShape with fields populated from args.
func NewSimpleInstance(finalShape *Shape, sc *simpleCtor, args []Value) *Object {
	fields := sc.fields
	nf := len(fields)
	if finalShape.extraSlots == 0 {
		switch nf {
		case 1:
			var v0 Value
			if sc.fastKind == simpleCtorDirectParams && len(args) >= 1 {
				v0 = args[0]
			} else if sc.fastKind == simpleCtorFalsyDefaultParams && len(args) >= 1 {
				v0 = ctorFalsyDefault(args[0], fields[0].val)
			} else {
				v0 = ctorFieldVal(fields[0], args)
			}
			w := &objectWith[[1]Value]{
				kind:       KindObject,
				pinned:     pinnedSlots | pinnedElems,
				shape:      finalShape,
				objectTail: &zeroTail,
				storage:    [1]Value{v0},
			}
			w.initInlineSlots(&w.storage[0], 1, 1)
			return &w.Object
		case 2:
			var v0, v1 Value
			if sc.fastKind == simpleCtorDirectParams && len(args) >= 2 {
				v0, v1 = args[0], args[1]
			} else if sc.fastKind == simpleCtorFalsyDefaultParams && len(args) >= 2 {
				v0 = ctorFalsyDefault(args[0], fields[0].val)
				v1 = ctorFalsyDefault(args[1], fields[1].val)
			} else {
				v0 = ctorFieldVal(fields[0], args)
				v1 = ctorFieldVal(fields[1], args)
			}
			w := &objectWith[[2]Value]{
				kind:       KindObject,
				pinned:     pinnedSlots | pinnedElems,
				shape:      finalShape,
				objectTail: &zeroTail,
				storage:    [2]Value{v0, v1},
			}
			w.initInlineSlots(&w.storage[0], 2, 2)
			return &w.Object
		case 3:
			var v0, v1, v2 Value
			if sc.fastKind == simpleCtorDirectParams && len(args) >= 3 {
				v0, v1, v2 = args[0], args[1], args[2]
			} else if sc.fastKind == simpleCtorFalsyDefaultParams && len(args) >= 3 {
				v0 = ctorFalsyDefault(args[0], fields[0].val)
				v1 = ctorFalsyDefault(args[1], fields[1].val)
				v2 = ctorFalsyDefault(args[2], fields[2].val)
			} else {
				v0 = ctorFieldVal(fields[0], args)
				v1 = ctorFieldVal(fields[1], args)
				v2 = ctorFieldVal(fields[2], args)
			}
			w := &objectWith[[3]Value]{
				kind:       KindObject,
				pinned:     pinnedSlots | pinnedElems,
				shape:      finalShape,
				objectTail: &zeroTail,
				storage:    [3]Value{v0, v1, v2},
			}
			w.initInlineSlots(&w.storage[0], 3, 3)
			return &w.Object
		case 4:
			var v0, v1, v2, v3 Value
			if sc.fastKind == simpleCtorDirectParams && len(args) >= 4 {
				v0, v1, v2, v3 = args[0], args[1], args[2], args[3]
			} else if sc.fastKind == simpleCtorFalsyDefaultParams && len(args) >= 4 {
				v0 = ctorFalsyDefault(args[0], fields[0].val)
				v1 = ctorFalsyDefault(args[1], fields[1].val)
				v2 = ctorFalsyDefault(args[2], fields[2].val)
				v3 = ctorFalsyDefault(args[3], fields[3].val)
			} else {
				v0 = ctorFieldVal(fields[0], args)
				v1 = ctorFieldVal(fields[1], args)
				v2 = ctorFieldVal(fields[2], args)
				v3 = ctorFieldVal(fields[3], args)
			}
			w := &objectWith[[4]Value]{
				kind:       KindObject,
				pinned:     pinnedSlots | pinnedElems,
				shape:      finalShape,
				objectTail: &zeroTail,
				storage:    [4]Value{v0, v1, v2, v3},
			}
			w.initInlineSlots(&w.storage[0], 4, 4)
			return &w.Object
		}
	}
	var sample bool
	finalShape.allocCount++
	if finalShape.allocCount == 0 {
		sample = finalShape.checkExtraSlots()
	}
	room := nf + int(finalShape.extraSlots)
	o, slots := newObjectWithStorage(min(max(room, nf), maxInstanceSlots))
	o.kind = KindObject
	o.shape = finalShape
	for i, f := range fields {
		slots[i] = ctorFieldVal(f, args)
	}
	o.initSlots(slots[:nf])
	if sample {
		finalShape.sample = weak.Make(o)
		o.pinned |= pinnedSampled
	}
	return o
}

// NewObjectLit returns a new ordinary object at finalShape with its inline slots populated from
// vals (1 <= len(vals) <= 4).
func NewObjectLit(finalShape *Shape, vals []Value) *Object {
	nf := len(vals)
	if finalShape.extraSlots == 0 {
		switch nf {
		case 1:
			w := &objectWith[[1]Value]{
				kind:       KindObject,
				pinned:     pinnedSlots | pinnedElems,
				shape:      finalShape,
				objectTail: &zeroTail,
				storage:    [1]Value{vals[0]},
			}
			w.initInlineSlots(&w.storage[0], 1, 1)
			return &w.Object
		case 2:
			w := &objectWith[[2]Value]{
				kind:       KindObject,
				pinned:     pinnedSlots | pinnedElems,
				shape:      finalShape,
				objectTail: &zeroTail,
				storage:    [2]Value{vals[0], vals[1]},
			}
			w.initInlineSlots(&w.storage[0], 2, 2)
			return &w.Object
		case 3:
			w := &objectWith[[3]Value]{
				kind:       KindObject,
				pinned:     pinnedSlots | pinnedElems,
				shape:      finalShape,
				objectTail: &zeroTail,
				storage:    [3]Value{vals[0], vals[1], vals[2]},
			}
			w.initInlineSlots(&w.storage[0], 3, 3)
			return &w.Object
		case 4:
			w := &objectWith[[4]Value]{
				kind:       KindObject,
				pinned:     pinnedSlots | pinnedElems,
				shape:      finalShape,
				objectTail: &zeroTail,
				storage:    [4]Value{vals[0], vals[1], vals[2], vals[3]},
			}
			w.initInlineSlots(&w.storage[0], 4, 4)
			return &w.Object
		}
	}
	var sample bool
	finalShape.allocCount++
	if finalShape.allocCount == 0 {
		sample = finalShape.checkExtraSlots()
	}
	room := nf + int(finalShape.extraSlots)
	o, slots := newObjectWithStorage(min(max(room, nf), maxInstanceSlots))
	o.kind = KindObject
	o.shape = finalShape
	copy(slots, vals)
	o.initSlots(slots[:nf])
	if sample {
		finalShape.sample = weak.Make(o)
		o.pinned |= pinnedSampled
	}
	return o
}

// RealmNewEmptyObjectWithRoom returns a new empty ordinary object whose prototype is %Object.prototype%,
// with room for n properties.
func RealmNewEmptyObjectWithRoom(r *RealmPart, n int) *Object {
	poll.BeforeAlloc(r, n)
	o, slots := newObjectWithStorage(n)
	o.kind = KindObject
	o.shape = r.shapes.object
	o.initSlots(slots[:0])
	return o
}

// RealmNewOrdinaryObjectWithTailRoom returns a new empty ordinary object with an inline objectTail
// and inline room for n named properties, avoiding a second allocation when elements are added.
func RealmNewOrdinaryObjectWithTailRoom(r *RealmPart, n int) *Object {
	poll.BeforeAlloc(r, n)
	o, slots := newTailObjectWithStorage(n)
	o.kind = KindObject
	o.pinned &^= pinnedElems
	o.shape = r.shapes.object
	o.initSlots(slots[:0])
	return o
}

const MaxInlineObjectValues = bytecode.MaxInlineObjectValues

// newObjectWithStorage returns an object without a tail of its own and storage for n values. The
// object is zero but for its pinned bits. For a small n, both are a single allocation, and the
// storage may have room for more values.
func newObjectWithStorage(n int) (*Object, []Value) {
	var o *Object
	var storage []Value
	switch n {
	case 0:
		return (&plainObject{}).init(), nil
	case 1:
		w := &objectWith[[1]Value]{}
		o, storage = w.init(), w.storage[:]
	case 2:
		w := &objectWith[[2]Value]{}
		o, storage = w.init(), w.storage[:]
	case 3:
		w := &objectWith[[3]Value]{}
		o, storage = w.init(), w.storage[:]
	case 4:
		w := &objectWith[[4]Value]{}
		o, storage = w.init(), w.storage[:]
	case 5:
		w := &objectWith[[5]Value]{}
		o, storage = w.init(), w.storage[:]
	case 6:
		w := &objectWith[[6]Value]{}
		o, storage = w.init(), w.storage[:]
	case 7:
		w := &objectWith[[7]Value]{}
		o, storage = w.init(), w.storage[:]
	case 8:
		w := &objectWith[[8]Value]{}
		o, storage = w.init(), w.storage[:]
	case 9:
		w := &objectWith[[9]Value]{}
		o, storage = w.init(), w.storage[:]
	case 10:
		w := &objectWith[[10]Value]{}
		o, storage = w.init(), w.storage[:]
	case 11:
		w := &objectWith[[11]Value]{}
		o, storage = w.init(), w.storage[:]
	case 12:
		w := &objectWith[[12]Value]{}
		o, storage = w.init(), w.storage[:]
	case 13:
		w := &objectWith[[13]Value]{}
		o, storage = w.init(), w.storage[:]
	case 14:
		w := &objectWith[[14]Value]{}
		o, storage = w.init(), w.storage[:]
	// The capacities of the larger storage fill an allocation size class.
	case 15, MaxInlineObjectValues:
		w := &objectWith[[MaxInlineObjectValues]Value]{}
		o, storage = w.init(), w.storage[:n]
	default:
		return (&plainObject{}).init(), make([]Value, n)
	}
	// The storage becomes the slots, the elements or both.
	o.pinned = pinnedSlots | pinnedElems
	return o, storage
}

// objectWith is an object without a tail of its own together with storage for its slots or
// elements.
type objectWith[S any] struct {
	plainObject
	storage S
}

// newTailObjectWithStorage is [newObjectWithStorage] for an object with a tail of its own, such as
// an array.
func newTailObjectWithStorage(n int) (*Object, []Value) {
	var o *Object
	var storage []Value
	switch n {
	case 0:
		return (&PropertyObject{}).init(), nil
	case 1:
		w := &tailObjectWith[[1]Value]{}
		o, storage = w.init(), w.storage[:]
	case 2:
		w := &tailObjectWith[[2]Value]{}
		o, storage = w.init(), w.storage[:]
	case 3:
		w := &tailObjectWith[[3]Value]{}
		o, storage = w.init(), w.storage[:]
	case 4:
		w := &tailObjectWith[[4]Value]{}
		o, storage = w.init(), w.storage[:]
	case 5:
		w := &tailObjectWith[[5]Value]{}
		o, storage = w.init(), w.storage[:]
	case 6:
		w := &tailObjectWith[[6]Value]{}
		o, storage = w.init(), w.storage[:]
	case 7:
		w := &tailObjectWith[[7]Value]{}
		o, storage = w.init(), w.storage[:]
	case 8:
		w := &tailObjectWith[[8]Value]{}
		o, storage = w.init(), w.storage[:]
	case 9:
		w := &tailObjectWith[[9]Value]{}
		o, storage = w.init(), w.storage[:]
	case 10:
		w := &tailObjectWith[[10]Value]{}
		o, storage = w.init(), w.storage[:]
	case 11:
		w := &tailObjectWith[[11]Value]{}
		o, storage = w.init(), w.storage[:]
	// The capacities of the larger storage fill an allocation size class.
	case 12, 13:
		w := &tailObjectWith[[13]Value]{}
		o, storage = w.init(), w.storage[:n]
	case 14, 15:
		w := &tailObjectWith[[15]Value]{}
		o, storage = w.init(), w.storage[:n]
	case MaxInlineObjectValues:
		w := &tailObjectWith[[MaxInlineObjectValues + 1]Value]{}
		o, storage = w.init(), w.storage[:n]
	default:
		return (&PropertyObject{}).init(), make([]Value, n)
	}
	// The storage becomes the slots, the elements or both.
	o.pinned = pinnedSlots | pinnedElems
	return o, storage
}

// tailObjectWith is an object with a tail of its own together with storage for its slots or
// elements.
type tailObjectWith[S any] struct {
	PropertyObject
	storage S
}

// touchProto records that the named properties of o changed, if o is a prototype: one was added,
// removed or defined, or its attributes changed. Whatever moves the slots of a prototype calls it
// too, because CacheProto entries point into them.
//
// A change of elements, of the length of an array or of the value of a data property does not need
// it. The caches of property lookups and the records of original built-in properties hold named
// properties in slots only.
func (sp *Space) touchProto(o *Object) {
	if o.flags&objIsProto != 0 {
		sp.protoEpoch++
	}
}

func (sp *Space) markPrototype(o *Object) {
	if o.flags&objIsProto != 0 {
		return
	}
	o.flags |= objIsProto
	if ObjectElemCount(o) != 0 || o.flags&objSparse != 0 {
		sp.protoElemsDirty = true
	}
}

func (o *Object) touchProtoElems() {
	if o.flags&objIsProto != 0 {
		o.shape.space.protoElemsDirty = true
	}
}

// SpaceSetProto changes the prototype of o. It stays out of line to keep ArrayCreate small.
//
//go:noinline
func SpaceSetProto(sp *Space, o *Object, proto *Object) {
	if o.shape.proto != proto {
		sp.rebuildShape(o, proto, o.shape.family)
		sp.touchProto(o)
		o.touchProtoElems()
	}
}

// ObjectMakeNonExtensible makes o refuse new properties.
func ObjectMakeNonExtensible(o *Object) {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: MakeNonExtensible on non-object")
	}
	o.ensureUnpacked()
	o.flags |= objNotExtensible
	// The inline caches that add properties are keyed by shared shapes.
	if !o.shape.private {
		o.shape = o.shape.privateCopyBuilt(true, false, false)
	}
}

// SpaceEndLazy makes the lazy object o an ordinary object without properties.
func SpaceEndLazy(sp *Space, o *Object) {
	o.class = ClassObject
	ObjectSetExtState(o, nil)
	o.flags &^= objExotic
	sp.rebuildShape(o, o.shape.proto, OrdinaryRoot)
}

// SpaceMarkLazyPrototype marks a core built-in prototype whose own methods are populated on first use.
func SpaceMarkLazyPrototype(sp *Space, o *Object) {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: MarkLazyPrototype on non-object")
	}
	o.flags |= objExotic
	sp.rebuildShape(o, o.shape.proto, DelegatedRoot)
}

// ObjectIsLazyPrototype reports whether o is an uninitialized lazy core built-in prototype.
func ObjectIsLazyPrototype(o *Object) bool {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: IsLazyPrototype on non-object")
	}
	return o.flags&objExotic != 0 && o.shape.family == DelegatedRoot &&
		o.class != ClassProxy && o.class != ClassModuleNamespace && o.class != ClassLazy
}

// IsObjectPrototypeKey reports whether key is one of the 12 own properties defined on
// %Object.prototype% by initialization.
func IsObjectPrototypeKey(key *Object) bool {
	if key == nil || key.kind != KindString {
		return false
	}
	switch key.String() {
	case "constructor", "hasOwnProperty", "isPrototypeOf", "propertyIsEnumerable",
		"toString", "toLocaleString", "valueOf", "__proto__",
		"__defineGetter__", "__defineSetter__", "__lookupGetter__", "__lookupSetter__":
		return true
	}
	return false
}

// SpaceEndLazyPrototype restores a lazy core built-in prototype to its normal shape family.
func SpaceEndLazyPrototype(sp *Space, o *Object, family shapeFamily) {
	if !ObjectIsLazyPrototype(o) {
		return
	}
	if family != LazyFunctionRoot {
		o.flags &^= objExotic
	}
	sp.rebuildShape(o, o.shape.proto, family)
}

// ObjectHasProperties reports whether o has property storage, which primitive values lack.
func ObjectHasProperties(o *Object) bool {
	return o.kind >= kindFirstObject
}

// ObjectKind returns the value kind of o.
func ObjectKind(o *Object) Kind {
	return o.kind
}

// ObjectClass returns the built-in class of o.
func ObjectClass(o *Object) class {
	return o.class
}

// ObjectHasGlobalSlots reports whether o holds global bindings with stable slot addresses.
func ObjectHasGlobalSlots(o *Object) bool {
	return o.pinned&pinnedGlobalSlots != 0
}

// ObjectHasPackedElements reports whether o stores unboxed numeric elements.
func ObjectHasPackedElements(o *Object) bool {
	return o.isPacked()
}

// ObjectSharesElements reports whether writes to o require a private copy of its elements.
func ObjectSharesElements(o *Object) bool {
	return o.pinned&sharedElems != 0
}

// ObjectFn returns the function state of o, or nil when o is not callable.
func ObjectFn(o *Object) *Function {
	return o.fn
}

// ObjectShape returns the layout of the slots of o, or nil for the singletons and internal values.
func ObjectShape(o *Object) *Shape {
	return o.shape
}

// ObjectAllowsDirectElementChanges reports whether o has no property restrictions or
// prototype dependencies that require the general element operations.
func ObjectAllowsDirectElementChanges(o *Object) bool {
	return o.flags == 0
}

// ObjectIsExtensible reports whether o accepts new properties.
func ObjectIsExtensible(o *Object) bool {
	return o.flags&objNotExtensible == 0
}

// ObjectIsExotic reports whether named property lookup requires special handling.
func ObjectIsExotic(o *Object) bool {
	return o.flags&objExotic != 0
}

// ObjectIsInterned reports whether o is an interned string.
func ObjectIsInterned(o *Object) bool {
	return o.flags&objInterned != 0
}

// ObjectIsKnownASCII reports whether o is already known to be an ASCII string.
func ObjectIsKnownASCII(o *Object) bool {
	return o.flags&(objASCIIKnown|objASCII) == objASCIIKnown|objASCII
}

// ObjectIsExclusiveASCII reports whether o is an exclusive string known to be ASCII.
func ObjectIsExclusiveASCII(o *Object) bool {
	return o.flags&(objExclusive|objASCIIKnown|objASCII) == objExclusive|objASCIIKnown|objASCII
}

// ObjectIsDeque reports whether the string o is backed by a double-ended builder.
func ObjectIsDeque(o *Object) bool {
	if ValidateExec && o.kind != KindString {
		panic("storage: IsDeque on non-string")
	}
	return o.flags&objDeque != 0
}

// ObjectIsExclusive reports whether the string or BigInt o is exclusively owned by a register.
func ObjectIsExclusive(o *Object) bool {
	if ValidateExec && o.kind != KindString && o.kind != KindBigInt {
		panic("storage: IsExclusive on non-string/BigInt")
	}
	return o.flags&objExclusive != 0
}

// ObjectIsFrozenLength reports whether the length of the array o is read-only.
func ObjectIsFrozenLength(o *Object) bool {
	if ValidateExec && o.kind != KindArray {
		panic("storage: IsFrozenLength on non-array")
	}
	return o.flags&objFrozenLength != 0
}

// ObjectIsPrivateMethod reports whether the private name o represents a method.
func ObjectIsPrivateMethod(o *Object) bool {
	if ValidateExec && o.class != ClassPrivateName {
		panic("storage: IsPrivateMethod on non-private-name")
	}
	return o.flags&objFrozenLength != 0
}

// ObjectIsSparse reports whether the object o has array-index properties outside its elements slice.
func ObjectIsSparse(o *Object) bool {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: IsSparse on non-object")
	}
	return o.flags&objSparse != 0
}

// ObjectIsProto reports whether the object o is the prototype of some shape.
func ObjectIsProto(o *Object) bool {
	if ValidateExec && !ObjectHasProperties(o) {
		panic("storage: IsProto on non-object")
	}
	return o.flags&objIsProto != 0
}

// ObjectLength returns the length of the array o.
func ObjectLength(o *Object) uint32 {
	if ValidateExec && o.kind != KindArray {
		panic("storage: Length on non-array")
	}
	return o.length
}

// ObjectSetArrayIndex records that the string o stands for the array index i.
func ObjectSetArrayIndex(o *Object, i uint32) {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: SetArrayIndex on non-string or short-string placeholder")
	}
	o.length = i + 1
}

// ObjectGrowLength makes the length of the array o n, which is not smaller.
func ObjectGrowLength(o *Object, n uint32) {
	if ValidateExec && o.kind != KindArray {
		panic("storage: GrowLength on non-array")
	}
	if ValidateExec && n < o.length {
		panic("storage: GrowLength to a smaller length")
	}
	o.length = n
}
