// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

// Intrinsic identifies an intrinsic object.
type Intrinsic uint8

const (
	IntrinsicObjectPrototype Intrinsic = iota
	IntrinsicFunctionPrototype
	IntrinsicArrayPrototype
	IntrinsicStringPrototype
	IntrinsicNumberPrototype
	IntrinsicBooleanPrototype
	IntrinsicSymbolPrototype
	IntrinsicBigIntPrototype
	IntrinsicIteratorPrototype
	IntrinsicAsyncIteratorPrototype
	IntrinsicArrayIteratorPrototype
	IntrinsicStringIteratorPrototype
	IntrinsicMapIteratorPrototype
	IntrinsicSetIteratorPrototype
	IntrinsicRegExpStringIteratorPrototype
	IntrinsicIteratorHelperPrototype
	IntrinsicWrapForValidIteratorPrototype
	IntrinsicGeneratorPrototype
	IntrinsicAsyncGeneratorPrototype
	IntrinsicGeneratorFunctionPrototype
	IntrinsicAsyncFunctionPrototype
	IntrinsicAsyncGeneratorFunctionPrototype
	IntrinsicRegExpPrototype
	IntrinsicPromisePrototype
	IntrinsicMapPrototype
	IntrinsicSetPrototype
	IntrinsicDatePrototype
	IntrinsicWeakMapPrototype
	IntrinsicWeakSetPrototype
	IntrinsicWeakRefPrototype
	IntrinsicFinalizationRegistryPrototype
	IntrinsicDisposableStackPrototype
	IntrinsicAsyncDisposableStackPrototype
	IntrinsicShadowRealmPrototype
	IntrinsicAbstractModuleSourcePrototype
	IntrinsicPromise
	IntrinsicArray
	IntrinsicObject
	IntrinsicFunction
	IntrinsicRegExp
	IntrinsicIterator
	IntrinsicAbstractModuleSource

	IntrinsicTemporal

	IntrinsicIntl
	IntrinsicIntlDateTimeFormat
	IntrinsicIntlNumberFormat
	IntrinsicIntlSegmentsPrototype
	IntrinsicIntlSegmentIteratorPrototype

	// The Temporal namespace initializes this range of prototypes.
	IntrinsicTemporalInstantPrototype
	IntrinsicTemporalDurationPrototype
	IntrinsicTemporalPlainDatePrototype
	IntrinsicTemporalPlainTimePrototype
	IntrinsicTemporalPlainDateTimePrototype
	IntrinsicTemporalPlainYearMonthPrototype
	IntrinsicTemporalPlainMonthDayPrototype
	IntrinsicTemporalZonedDateTimePrototype

	// The Intl namespace initializes this range of prototypes.
	IntrinsicIntlCollatorPrototype
	IntrinsicIntlDateTimeFormatPrototype
	IntrinsicIntlDisplayNamesPrototype
	IntrinsicIntlDurationFormatPrototype
	IntrinsicIntlListFormatPrototype
	IntrinsicIntlLocalePrototype
	IntrinsicIntlNumberFormatPrototype
	IntrinsicIntlPluralRulesPrototype
	IntrinsicIntlRelativeTimeFormatPrototype
	IntrinsicIntlSegmenterPrototype

	// The prototypes of the native error types are in the order of engine.ErrorKind.
	IntrinsicErrorPrototype
	IntrinsicTypeErrorPrototype
	IntrinsicRangeErrorPrototype
	intrinsicReferenceErrorPrototype
	intrinsicSyntaxErrorPrototype
	intrinsicEvalErrorPrototype
	intrinsicURIErrorPrototype
	intrinsicAggregateErrorPrototype
	intrinsicSuppressedErrorPrototype

	IntrinsicThrowTypeError

	// The getters of the caller and arguments properties of non-strict ordinary functions.
	IntrinsicFunctionCallerGetter
	IntrinsicFunctionArgumentsGetter

	// The binary built-ins are initialized together.
	IntrinsicArrayBuffer
	IntrinsicArrayBufferPrototype
	IntrinsicSharedArrayBuffer
	IntrinsicSharedArrayBufferPrototype
	IntrinsicDataViewPrototype
	IntrinsicTypedArrayPrototypeLengthGetter

	// The typed array constructors are in the order of [element.Type].
	IntrinsicInt8Array
	IntrinsicUint8Array
	intrinsicUint8ClampedArray
	intrinsicInt16Array
	intrinsicUint16Array
	intrinsicInt32Array
	intrinsicUint32Array
	intrinsicFloat16Array
	intrinsicFloat32Array
	intrinsicFloat64Array
	intrinsicBigInt64Array
	intrinsicBigUint64Array

	// The prototypes of the typed array constructors are in the order of [element.Type].
	IntrinsicInt8ArrayPrototype
	IntrinsicUint8ArrayPrototype
	intrinsicUint8ClampedArrayPrototype
	intrinsicInt16ArrayPrototype
	intrinsicUint16ArrayPrototype
	intrinsicInt32ArrayPrototype
	intrinsicUint32ArrayPrototype
	intrinsicFloat16ArrayPrototype
	intrinsicFloat32ArrayPrototype
	intrinsicFloat64ArrayPrototype
	intrinsicBigInt64ArrayPrototype
	intrinsicBigUint64ArrayPrototype

	// The initial values of these functions are what the engine treats specially.
	IntrinsicFunctionPrototypeCall
	IntrinsicFunctionPrototypeApply
	IntrinsicReflectApply
	IntrinsicStringPrototypeConcat
	IntrinsicStringPrototypeIterator
	IntrinsicEval
	IntrinsicFunctionPrototypeHasInstance
	IntrinsicArrayPrototypeValues
	IntrinsicArrayPrototypePush
	IntrinsicArrayPrototypePop
	IntrinsicArrayIteratorPrototypeNext
	IntrinsicStringIteratorPrototypeNext
	IntrinsicArraySpeciesGetter
	IntrinsicGeneratorPrototypeNext
	IntrinsicDateNow
	IntrinsicNumberPrototypeToString

	// The initial values of these functions are what the built-ins treat specially.
	IntrinsicArrayPrototypeToString
	IntrinsicRegExpPrototypeExec
	IntrinsicMapPrototypeSet
	IntrinsicMapPrototypeEntries
	IntrinsicMapIteratorPrototypeNext
	IntrinsicSetPrototypeAdd
	IntrinsicSetPrototypeHas
	IntrinsicSetPrototypeValues
	IntrinsicSetIteratorPrototypeNext
	IntrinsicWeakMapPrototypeSet
	IntrinsicWeakSetPrototypeAdd

	// The engine calls this function to parse a JSON module when no JSON parser is registered.
	IntrinsicJSONParse

	// The global parse functions shared with Number.
	IntrinsicParseFloat
	IntrinsicParseInt

	intrinsicCount
)

// BuiltinFamily identifies a group of built-in objects that are initialized together on first use.
type BuiltinFamily uint8

const (
	FamilyNone BuiltinFamily = iota
	FamilyObject
	FamilyFunction
	FamilyThrowTypeError
	FamilyError
	FamilyArray
	FamilyString
	FamilyRegExp
	FamilyNumber
	FamilyBoolean
	FamilySymbol
	FamilyBigInt
	FamilyMath
	FamilyIterators
	FamilyJSON
	FamilyReflect
	FamilyProxy
	FamilyMap
	FamilySet
	FamilyWeakMap
	FamilyWeakSet
	FamilyWeakRef
	FamilyFinalizationRegistry
	FamilyDate
	FamilyTemporal
	FamilyShadowRealm
	FamilyAbstractModuleSource
	FamilyPromise
	FamilyAsync
	FamilyDisposableStacks
	FamilyBinary
	FamilyAtomics
	FamilyParseFunctions
	FamilyGlobalFunctions
	FamilyIntl
	FamilyCount
)

// isBinary reports whether i belongs to the binary built-in family.
func (i Intrinsic) isBinary() bool {
	return IntrinsicArrayBuffer <= i && i <= intrinsicBigUint64ArrayPrototype
}

// Family returns the built-in family that initializes intrinsic i, or FamilyNone.
func (i Intrinsic) Family() BuiltinFamily {
	switch {
	case i == IntrinsicObject:
		return FamilyObject
	case i == IntrinsicFunction || i == IntrinsicFunctionPrototypeCall || i == IntrinsicFunctionPrototypeApply ||
		i == IntrinsicFunctionPrototypeHasInstance || i == IntrinsicFunctionCallerGetter || i == IntrinsicFunctionArgumentsGetter:
		return FamilyFunction
	case i == IntrinsicThrowTypeError:
		return FamilyThrowTypeError
	case IntrinsicErrorPrototype <= i && i <= intrinsicSuppressedErrorPrototype:
		return FamilyError
	case i == IntrinsicArray || i == IntrinsicArrayPrototypeValues || i == IntrinsicArrayPrototypePush ||
		i == IntrinsicArrayPrototypePop || i == IntrinsicArraySpeciesGetter || i == IntrinsicArrayPrototypeToString:
		return FamilyArray
	case i == IntrinsicStringPrototypeConcat || i == IntrinsicStringPrototypeIterator:
		return FamilyString
	case i == IntrinsicRegExp || i == IntrinsicRegExpPrototype || i == IntrinsicRegExpPrototypeExec ||
		i == IntrinsicRegExpStringIteratorPrototype:
		return FamilyRegExp
	case i == IntrinsicNumberPrototype || i == IntrinsicNumberPrototypeToString:
		return FamilyNumber
	case i == IntrinsicBooleanPrototype:
		return FamilyBoolean
	case i == IntrinsicSymbolPrototype:
		return FamilySymbol
	case i == IntrinsicBigIntPrototype:
		return FamilyBigInt
	case i == IntrinsicIterator || i == IntrinsicIteratorPrototype || i == IntrinsicArrayIteratorPrototype ||
		i == IntrinsicStringIteratorPrototype || i == IntrinsicIteratorHelperPrototype ||
		i == IntrinsicWrapForValidIteratorPrototype || i == IntrinsicGeneratorPrototype ||
		i == IntrinsicGeneratorFunctionPrototype || i == IntrinsicArrayIteratorPrototypeNext ||
		i == IntrinsicStringIteratorPrototypeNext || i == IntrinsicGeneratorPrototypeNext:
		return FamilyIterators
	case i == IntrinsicJSONParse:
		return FamilyJSON
	case i == IntrinsicReflectApply:
		return FamilyReflect
	case i == IntrinsicMapPrototype || i == IntrinsicMapIteratorPrototype ||
		(IntrinsicMapPrototypeSet <= i && i <= IntrinsicMapIteratorPrototypeNext):
		return FamilyMap
	case i == IntrinsicSetPrototype || i == IntrinsicSetIteratorPrototype ||
		(IntrinsicSetPrototypeAdd <= i && i <= IntrinsicSetIteratorPrototypeNext):
		return FamilySet
	case i == IntrinsicWeakMapPrototype || i == IntrinsicWeakMapPrototypeSet:
		return FamilyWeakMap
	case i == IntrinsicWeakSetPrototype || i == IntrinsicWeakSetPrototypeAdd:
		return FamilyWeakSet
	case i == IntrinsicWeakRefPrototype:
		return FamilyWeakRef
	case i == IntrinsicFinalizationRegistryPrototype:
		return FamilyFinalizationRegistry
	case i == IntrinsicDatePrototype || i == IntrinsicDateNow:
		return FamilyDate
	case i == IntrinsicTemporal || (IntrinsicTemporalInstantPrototype <= i && i <= IntrinsicTemporalZonedDateTimePrototype):
		return FamilyTemporal
	case i == IntrinsicShadowRealmPrototype:
		return FamilyShadowRealm
	case i == IntrinsicAbstractModuleSource || i == IntrinsicAbstractModuleSourcePrototype:
		return FamilyAbstractModuleSource
	case i == IntrinsicPromise || i == IntrinsicPromisePrototype:
		return FamilyPromise
	case i == IntrinsicAsyncIteratorPrototype || i == IntrinsicAsyncGeneratorPrototype ||
		i == IntrinsicAsyncFunctionPrototype || i == IntrinsicAsyncGeneratorFunctionPrototype:
		return FamilyAsync
	case i == IntrinsicDisposableStackPrototype || i == IntrinsicAsyncDisposableStackPrototype:
		return FamilyDisposableStacks
	case i.isBinary():
		return FamilyBinary
	case i == IntrinsicParseFloat || i == IntrinsicParseInt:
		return FamilyParseFunctions
	case i == IntrinsicEval:
		return FamilyGlobalFunctions
	case i == IntrinsicIntl || (IntrinsicIntlDateTimeFormat <= i && i <= IntrinsicIntlSegmentIteratorPrototype) ||
		(IntrinsicIntlCollatorPrototype <= i && i <= IntrinsicIntlSegmenterPrototype):
		return FamilyIntl
	}
	return FamilyNone
}

// RealmIntrinsic returns the intrinsic object id of r, or nil when it is not initialized yet.
func RealmIntrinsic(r *RealmPart, id Intrinsic) *Object {
	return r.intrinsics[id]
}

// SetIntrinsic makes o the intrinsic object id.
func (r *RealmPart) SetIntrinsic(id Intrinsic, o *Object) {
	r.intrinsics[id] = o
}
