// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// IntrinsicCount is the total number of realm intrinsic slots.
const IntrinsicCount = intrinsicCount

// RealmPart is the storage state of a realm, which the realm embeds.
type RealmPart struct {
	intrinsics [intrinsicCount]*Object

	shapes shapeTable

	arrayIter arrayIterCache

	arrayCtor arrayCtorCache

	regExpOriginals regExpOriginals

	// matchResultShapes are the shapes of RegExp match results of this realm.
	matchResultShapes matchResultShapes

	global *Object

	// globalThis is the global this value, which a host can set to a global proxy.
	globalThis *Object

	// globalLex holds the top-level let, const and class declarations.
	globalLex *Object

	// pendingGlobals marks built-in globals not yet materialized as slots on global.
	// canonicalGlobals marks built-in globals still occupying their canonical OwnKeys positions.
	pendingGlobals   [2]uint64
	canonicalGlobals [2]uint64

	// objectTagStrings are results of Object.prototype.toString, by tag.
	objectTagStrings map[wtf8.String]Value

	// strictCallee is the callee property of unmapped arguments objects, or the zero value
	// until it is needed.
	strictCallee Value

	// regExpFlagStrings holds the value of the flags getter for each set of the 8 flags, once
	// computed. It is nil until it is needed.
	regExpFlagStrings *[1 << 8]Value

	// asyncFromSyncProto is %AsyncFromSyncIteratorPrototype%, or nil until it is needed.
	asyncFromSyncProto *Object

	legacyRegExp legacyRegExpStatics

	// shortStrCache caches unpacked short strings for repeated regexp and string-kernel reads.
	shortStrCache *[shortStrCacheSize]shortStrCacheEntry

	// Space is the space of the agent of the realm.
	*Space

	// owner is the execution context of the realm. Only executionContextOf and the
	// interpreter loop read it.
	owner any
}

func RealmGlobal(r *RealmPart) *Object                               { return r.global }
func RealmSetGlobal(r *RealmPart, o *Object)                         { r.global = o }
func RealmGlobalThis(r *RealmPart) *Object                           { return r.globalThis }
func RealmSetGlobalThis(r *RealmPart, o *Object)                     { r.globalThis = o }
func RealmGlobalLex(r *RealmPart) *Object                            { return r.globalLex }
func RealmSetGlobalLex(r *RealmPart, o *Object)                      { r.globalLex = o }
func RealmObjectTagStrings(r *RealmPart) map[wtf8.String]Value       { return r.objectTagStrings }
func RealmSetObjectTagStrings(r *RealmPart, m map[wtf8.String]Value) { r.objectTagStrings = m }
func RealmStrictCallee(r *RealmPart) Value                           { return r.strictCallee }
func RealmSetStrictCallee(r *RealmPart, v Value)                     { r.strictCallee = v }
func RealmRegExpFlagStrings(r *RealmPart) *[1 << 8]Value             { return r.regExpFlagStrings }
func RealmSetRegExpFlagStrings(r *RealmPart, t *[1 << 8]Value)       { r.regExpFlagStrings = t }
func RealmAsyncFromSyncProto(r *RealmPart) *Object                   { return r.asyncFromSyncProto }
func RealmSetAsyncFromSyncProto(r *RealmPart, o *Object)             { r.asyncFromSyncProto = o }
func RealmOwner(r *RealmPart) any                                    { return r.owner }
func RealmSetOwner(r *RealmPart, owner any)                          { r.owner = owner }
func RealmAllIntrinsics(r *RealmPart) []*Object                      { return r.intrinsics[:] }

func RealmObjectShape(r *RealmPart) *Shape   { return r.shapes.object }
func RealmArrayShape(r *RealmPart) *Shape    { return r.shapes.array }
func RealmFunctionShape(r *RealmPart) *Shape { return r.shapes.function }
func RealmProxyShape(r *RealmPart) *Shape    { return r.shapes.proxy }
func RealmNullProtoShape(r *RealmPart, f shapeFamily) *Shape {
	return r.shapes.nullProto[f]
}

// RealmInitCorePrototypes creates the core prototypes and initial shapes of r.
func RealmInitCorePrototypes(r *RealmPart, functionProtoNative Native) {
	r.shapes.nullProto[OrdinaryRoot] = r.newShape(nil, r, OrdinaryRoot)
	r.shapes.proxy = SpaceRootShape(r.Space, nil, r, DelegatedRoot)
	objectProto := NewObject(r.shapes.nullProto[OrdinaryRoot])
	r.intrinsics[IntrinsicObjectPrototype] = objectProto
	r.shapes.object = RealmShapeFor(r, objectProto)
	functionProto := r.newNativeFunctionWithShape(RealmFunctionShapeFor(r, objectProto), functionProtoNative)
	r.intrinsics[IntrinsicFunctionPrototype] = functionProto
	r.shapes.function = RealmFunctionShapeFor(r, functionProto)
	r.shapes.materializedFunction = RealmShapeFor(r, functionProto)
	arrayProto := newArray(SpaceRootShape(r.Space, objectProto, r, ArrayRoot), nil)
	r.intrinsics[IntrinsicArrayPrototype] = arrayProto
	r.shapes.array = SpaceRootShape(r.Space, arrayProto, r, ArrayRoot)
	stringProto := NewObjectWithState(RealmShapeFor(r, objectProto), ClassString, ValueRawObject(EmptyString()))
	// Primitive strings inherit from this realm's prototype without creating a shape for it.
	r.markPrototype(stringProto)
	r.intrinsics[IntrinsicStringPrototype] = stringProto
}

func ObjectCreationRealm(o *Object) *RealmPart {
	if o.class == ClassProxy {
		st := ObjectExtState(o).(*ProxyState)
		if st.IsGlobal() {
			if st.target == nil {
				return nil
			}
			o = st.target
		}
	}
	return o.shape.realm
}
