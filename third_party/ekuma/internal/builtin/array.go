// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"math"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/shortstrings"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// maxArrayFromPresize is the largest number of elements that Array.from reserves for the values
// of an iterator before it has them.
const maxArrayFromPresize = 1 << 16

// bigKey returns the property key for an integer index, which may be beyond the array indices.
func bigKey(cx *engine.ExecutionContext, i int64) value.PropKey {
	if i >= 0 && i <= value.MaxArrayIndex {
		return value.IndexKey(uint32(i))
	}
	return value.NamedKey(cx.Intern(numconv.NumberToString(float64(i))))
}

// getAt returns the property of o with the integer index i. A loop over consecutive indices
// that calls it checks for an interruption regularly.
func getAt(cx *engine.ExecutionContext, o *value.Object, i int64) value.Value {
	if e, ok := value.Element(o, i); ok {
		cx.PollAt(i)
		return e
	}
	cx.Poll()
	return cx.Get(o, bigKey(cx, i))
}

// hasAt reports whether o has a property with the integer index i. A loop over consecutive
// indices that calls it checks for an interruption regularly.
func hasAt(cx *engine.ExecutionContext, o *value.Object, i int64) bool {
	if _, ok := value.Element(o, i); ok {
		cx.PollAt(i)
		return true
	}
	cx.Poll()
	return cx.HasProperty(o, bigKey(cx, i))
}

// getPresentAt returns the property of o with the integer index i and reports whether it exists.
// A loop over consecutive indices that calls it checks for an interruption regularly.
func getPresentAt(cx *engine.ExecutionContext, o *value.Object, i int64) (value.Value, bool) {
	if e, ok := value.Element(o, i); ok {
		cx.PollAt(i)
		return e, true
	}
	if !hasAt(cx, o, i) {
		return value.Undefined, false
	}
	return getAt(cx, o, i), true
}

// skipHoles returns an index from i toward end, which is excluded, such that o has no property from i
// up to it, or end.
func skipHoles(cx *engine.ExecutionContext, o *value.Object, i, end int64, backward bool) int64 {
	if backward {
		return cx.Quiet().SkipHolesBackward(o, i, end)
	}
	return cx.Quiet().SkipHoles(o, i, end)
}

// holeSteps returns a number of consecutive indices from i, moving by dir (1 or -1) and at most
// count, at which neither o nor its prototypes have a property.
func holeSteps(cx *engine.ExecutionContext, o *value.Object, i, count, dir int64) int64 {
	if _, ok := value.Element(o, i); ok || i > value.MaxArrayIndex {
		return 0
	}
	if dir > 0 {
		count = min(count, value.MaxArrayIndex+1-i)
		return cx.Quiet().SkipHoles(o, i, i+count) - i
	}
	return i - cx.Quiet().SkipHolesBackward(o, i, i-count)
}

// minMoveRun is the number of steps of the first look ahead of moveSteps.
const minMoveRun = 256

// moveSteps returns a number of steps, at most count, of a loop that moves the property at src to dst,
// or deletes the property at dst when src has none, that change nothing. Both indices move by dir (1
// or -1).
func moveSteps(cx *engine.ExecutionContext, o *value.Object, src, dst, count, dir int64) int64 {
	// A long run of holes at one index can meet a property at the other, so each look ahead is
	// limited in proportion to the steps found so far.
	n := int64(0)
	for run := int64(minMoveRun); n < count; run *= 8 {
		c := min(run, count-n)
		m := holeSteps(cx, o, src+dir*n, c, dir)
		if m > 0 {
			m = holeSteps(cx, o, dst+dir*n, m, dir)
		}
		n += m
		if m < c {
			break
		}
	}
	return n
}

// putAt sets the property of o with the integer index i to v. A loop over consecutive indices
// that calls it checks for an interruption regularly.
func putAt(cx *engine.ExecutionContext, o *value.Object, i int64, v value.Value) {
	if o.SetElement(i, v) {
		cx.PollAt(i)
		return
	}
	cx.Poll()
	cx.Set(o, bigKey(cx, i), v)
}

// deleteAt deletes the property of o with the integer index i. A loop over consecutive indices
// that calls it checks for an interruption regularly.
func deleteAt(cx *engine.ExecutionContext, o *value.Object, i int64) {
	cx.Poll()
	k := bigKey(cx, i)
	if !cx.DeleteProp(o, k) {
		cx.ThrowTypeError("cannot delete property '" + wtf8.DisplayUTF8(cx.KeyString(k)) + "'")
	}
}

func setLength(cx *engine.ExecutionContext, o *value.Object, n int64) {
	cx.Set(o, value.NamedKey(cx.Key(value.KeyLength)), value.Number(float64(n)))
}

// arraySpeciesCreate implements ArraySpeciesCreate.
func arraySpeciesCreate(cx *engine.ExecutionContext, orig *value.Object, n int64) *value.Object {
	if a, ok := cx.Quiet().ArraySpeciesCreatePlain(orig, n); ok {
		return a
	}
	if cx.IsArray(value.ObjectValue(orig)) {
		c := cx.GetV(value.ObjectValue(orig), cx.Key(value.KeyConstructor))
		if c.IsObject() {
			if c.IsCallable() && cx.IsConstructor(c.Object()) && cx.IsIntrinsicOfOtherRealm(c.Object(), value.IntrinsicArray) {
				c = value.Undefined
			} else if s := cx.GetV(c, cx.WellKnownSymbol(value.SymbolSpecies)); s.IsNull() {
				c = value.Undefined
			} else {
				c = s
			}
		}
		if !c.IsUndefined() && !(c.IsObject() && c.Object() == cx.Intrinsic(value.IntrinsicArray)) {
			if !c.IsCallable() || !cx.IsConstructor(c.Object()) {
				cx.ThrowTypeError("object.constructor[Symbol.species] is not a constructor")
			}
			return cx.Construct(c.Object(), []value.Value{value.Number(float64(n))}, c.Object())
		}
	}
	if n > value.MaxArrayIndex+1 {
		cx.ThrowRangeError("invalid array length")
	}
	return cx.ArrayCreate(uint32(n), cx.Intrinsic(value.IntrinsicArrayPrototype))
}

func callback(cx *engine.ExecutionContext, args []value.Value, what string) *value.Object {
	f := arg(args, 0)
	if !f.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(f) + " is not a function")
	}
	return f.Object()
}

// joinArray implements Array.prototype.join for the first n elements of the object o.
func joinArray(cx *engine.ExecutionContext, o *value.Object, n int64, sep wtf8.String) value.Value {
	if !cx.EnterJoin(o) {
		return cx.NewString("")
	}
	defer cx.LeaveJoin()
	switch v, res := cx.Quiet().JoinStrings(o, n, sep); res {
	case value.FastOverflow:
		cx.ThrowRangeError("invalid string length")
	case value.FastOK:
		return v
	}
	return joinElements(cx, o, n, sep, nil)
}

// tryWriteString writes ToString(v) to b, reporting false if it would exceed b.Limit.
func tryWriteString(cx *engine.ExecutionContext, b *wtf8.LimitedBuilder, v value.Value) bool {
	if v.IsString() {
		if data, n, ok := v.PackedShortString(); ok {
			buf := shortstrings.Bytes(data)
			return b.TryWriteStringBytes(cx, buf[:n])
		}
		return b.TryWriteString(cx, v.String())
	}
	if v.IsNumber() {
		var buf [32]byte
		return b.TryWriteStringBytes(cx, numconv.AppendNumber(buf[:0], v.Number()))
	}
	return b.TryWriteString(cx, cx.ToString(v))
}

// joinSeparatorsOverflow reports whether the n-1 separators of a join alone exceed
// limits.MaxStringLength bytes even if every element is empty.
func joinSeparatorsOverflow(n int64, sep wtf8.String) bool {
	if n <= 1 || len(sep) == 0 {
		return false
	}
	step := len(sep)
	if wtf8.JoinsPair(sep, sep) {
		step -= 2
	}
	return n-2 > (int64(limits.MaxStringLength)-int64(len(sep)))/int64(step)
}

// joinLenCounter tracks the WTF-8 byte length of a joined string without buffering its bytes,
// so a join whose separators alone overflow throws RangeError at the index where buffering would.
type joinLenCounter struct {
	length   int64
	endsHigh bool
}

func (c *joinLenCounter) addString(s wtf8.String) bool {
	if len(s) == 0 {
		return true
	}
	add := int64(len(s))
	if c.endsHigh && wtf8.JoinsPair("\xed\xa0\x80", s) {
		add -= 2
	}
	if add > int64(limits.MaxStringLength)-c.length {
		return false
	}
	c.length += add
	c.endsHigh = wtf8.JoinsPair(s, "\xed\xb0\x80")
	return true
}

func (c *joinLenCounter) addRepeated(s wtf8.String, count int64) bool {
	if count <= 0 || len(s) == 0 {
		return true
	}
	first := int64(len(s))
	if c.endsHigh && wtf8.JoinsPair("\xed\xa0\x80", s) {
		first -= 2
	}
	step := int64(len(s))
	if wtf8.JoinsPair(s, s) {
		step -= 2
	}
	room := int64(limits.MaxStringLength) - c.length
	if first > room || (count > 1 && count-1 > (room-first)/step) {
		return false
	}
	c.length += first + (count-1)*step
	c.endsHigh = wtf8.JoinsPair(s, "\xed\xb0\x80")
	return true
}

// joinElements joins the strings of the first n elements of the object o that are neither
// undefined nor null, with sep between elements. The string of an element e is ToString(e),
// or ToString(Invoke(e, method)) when method is not nil.
func joinElements(cx *engine.ExecutionContext, o *value.Object, n int64, sep wtf8.String, method *value.Object) value.Value {
	overflow := joinSeparatorsOverflow(n, sep)
	b := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
	var counter joinLenCounter
	checkOverflowAt := math.MaxInt
	if method == nil && !overflow {
		checkOverflowAt = 1 << 20
	}
	for i := int64(0); i < n; {
		if i > 0 {
			cx.Poll()
		}
		i, checkOverflowAt = joinRun(cx, &b, &counter, o, i, min(n, i+poll.Interval), n, sep, method, checkOverflowAt, overflow)
	}
	if overflow {
		cx.ThrowRangeError("invalid string length")
	}
	return cx.NewBuilderString(&b.Builder)
}

// joinRun writes the elements of o from i up to end, or further when holes follow, to b as
// joinElements joins the first n elements, and returns the index after the last one it wrote
// along with the updated overflow-check threshold. When overflow is true, elements are read and
// counted in counter without writing to b, throwing RangeError when the length exceeds MaxStringLength.
func joinRun(cx *engine.ExecutionContext, b *wtf8.LimitedBuilder, counter *joinLenCounter, o *value.Object, i, end, n int64, sep wtf8.String, method *value.Object, checkOverflowAt int, overflow bool) (int64, int) {
	for ; i < end; i++ {
		if i > 0 {
			if overflow {
				if !counter.addString(sep) {
					cx.ThrowRangeError("invalid string length")
				}
			} else if !b.TryWriteString(cx, sep) {
				cx.ThrowRangeError("invalid string length")
			}
		}
		e, ok := value.Element(o, i)
		if !ok {
			if j := cx.Quiet().SkipHoles(o, i, n); j > i {
				// The indices from i to j-1 read as undefined.
				if overflow {
					if !counter.addRepeated(sep, j-1-i) {
						cx.ThrowRangeError("invalid string length")
					}
				} else {
					writeSeparators(cx, b, sep, j-1-i)
				}
				i = j - 1
				e = value.Undefined
			} else {
				e = getAt(cx, o, i)
			}
		}
		switch {
		case e.IsNullish():
		case method != nil:
			s := cx.ToString(cx.CallValue(cx.GetV(e, method), e))
			if overflow {
				if !counter.addString(s) {
					cx.ThrowRangeError("invalid string length")
				}
			} else if !b.TryWriteString(cx, s) {
				cx.ThrowRangeError("invalid string length")
			}
		case overflow:
			if !counter.addString(cx.ToString(e)) {
				cx.ThrowRangeError("invalid string length")
			}
		default:
			if !tryWriteString(cx, b, e) {
				cx.ThrowRangeError("invalid string length")
			}
		}
		if b.Len() >= checkOverflowAt {
			checkOverflowAt = math.MaxInt
			if cx.Quiet().JoinWouldOverflowFrom(o, n, i+1, int64(b.Len()), sep) {
				cx.ThrowRangeError("invalid string length")
			}
		}
	}
	return i, checkOverflowAt
}

// writeSeparators writes sep count times to b, and throws a RangeError instead when b would get
// longer than MaxStringLength.
func writeSeparators(cx *engine.ExecutionContext, b *wtf8.LimitedBuilder, sep wtf8.String, count int64) {
	if count <= 0 || len(sep) == 0 {
		return
	}
	if count > int64(b.Limit) || !b.TryWriteRepeated(cx, sep, int(count)) {
		cx.ThrowRangeError("invalid string length")
	}
}

// flatCollector collects the flattened output elements of Array.prototype.flat and flatMap.
// When a is nil, elements at array indices are appended to b and materialized into a on finish
// or if the output length exceeds value.MaxArrayIndex.
type flatCollector struct {
	a *value.Object
	b value.ArrayBuilder
	n int64
}

func newFlatCollector(cx *engine.ExecutionContext, o *value.Object, l int64) flatCollector {
	if cx.Quiet().ArrayCtorPlain(o) {
		// ArraySpeciesCreate(o, 0) produces a fresh ordinary Array unreachable from JavaScript
		// until flat/flatMap returns.
		room := max(min(l, int64(value.ElementCount(value.ObjectValue(o))), maxArrayFromPresize), 8)
		return flatCollector{
			b: cx.Quiet().NewArrayBuilder(int(room)),
		}
	}
	return flatCollector{
		a: arraySpeciesCreate(cx, o, 0),
	}
}

func (c *flatCollector) append(cx *engine.ExecutionContext, v value.Value) {
	if c.a == nil && c.n <= value.MaxArrayIndex {
		if !c.b.Append(v) {
			cx.ThrowRangeError("invalid array length")
		}
	} else {
		if c.a == nil {
			c.a = c.b.Array(uint32(c.n))
		}
		cx.CreateDataPropertyOrThrow(c.a, bigKey(cx, c.n), v)
	}
	c.n++
}

func (c *flatCollector) appendArray(src *value.Object, l int64) bool {
	if c.a != nil || l < 0 || l != int64(value.ElementCount(value.ObjectValue(src))) || c.n+l > value.MaxArrayIndex+1 {
		return false
	}
	if !c.b.AppendElementsOf(src) {
		return false
	}
	c.n += l
	return true
}

func (c *flatCollector) result() value.Value {
	if c.a == nil {
		return value.ObjectValue(c.b.Array(uint32(c.n)))
	}
	return value.ObjectValue(c.a)
}

// flattenIntoArray implements FlattenIntoArray for the first l elements of src without a mapper function.
// Nested arrays are kept on an explicit stack bounded by limits.MaxFlatDepth.
func flattenIntoArray(cx *engine.ExecutionContext, c *flatCollector, src *value.Object, l int64, depth float64) {
	type level struct {
		src   *value.Object
		i, l  int64
		depth float64
	}
	var stackBuf [4]level
	stack := append(stackBuf[:0], level{
		src:   src,
		l:     l,
		depth: depth,
	})
	var pacer poll.Pacer
	for len(stack) > 0 {
		pacer.Step(cx)
		cx.PollStep()
		t := &stack[len(stack)-1]
		if t.i >= t.l {
			stack = stack[:len(stack)-1]
			continue
		}
		if t.depth <= 0 && t.i == 0 && c.appendArray(t.src, t.l) {
			stack = stack[:len(stack)-1]
			continue
		}
		i := t.i
		v, ok := value.Element(t.src, i)
		if ok {
			t.i = i + 1
		} else {
			if next := cx.Quiet().SkipHoles(t.src, i, t.l); next > i {
				pacer.Steps(cx, int(min(next-i, poll.Interval)))
				i = next
			}
			if i >= t.l {
				stack = stack[:len(stack)-1]
				continue
			}
			t.i = i + 1
			if !hasAt(cx, t.src, i) {
				continue
			}
			v = getAt(cx, t.src, i)
		}
		if t.depth > 0 && cx.IsArray(v) {
			if len(stack) >= limits.MaxFlatDepth {
				cx.ThrowRangeError("maximum call stack size exceeded")
			}
			stack = append(stack, level{
				src:   v.Object(),
				l:     cx.LengthOfArrayLike(v.Object()),
				depth: t.depth - 1,
			})
			continue
		}
		c.append(cx, v)
	}
}

var (
	nativeArrayConstructor = engine.RegisterNative(arrayConstructor)
	nativeArrayIsArray     = engine.RegisterNativeWithKernels(arrayIsArray, engine.Kernels{
		Method1:  quiet.ArrayIsArrayKernel,
		Contract: shortContract,
	})
	nativeArrayOf   = engine.RegisterNative(arrayOf)
	nativeArrayFrom = engine.RegisterNative(arrayFrom)
	nativeArrayPush = engine.RegisterNativeWithKernels(arrayPush, engine.Kernels{
		Method1:  engine.ArrayPushKernel,
		Contract: polledContract,
	})
	nativeArrayPop = engine.RegisterNativeWithKernels(arrayPop, engine.Kernels{
		Method0:  quiet.ArrayPopKernel,
		Contract: shortContract,
	})
	nativeArrayShift = engine.RegisterNativeWithKernels(arrayShift, engine.Kernels{
		Method0:  quiet.ArrayShiftKernel,
		Contract: shortContract,
	})
	nativeArrayUnshift = engine.RegisterNative(arrayUnshift)
	nativeArraySlice   = engine.RegisterNativeWithKernels(arraySlice, engine.Kernels{
		Method0:  quiet.ArraySliceKernel0,
		Method1:  quiet.ArraySliceKernel1,
		Method2:  quiet.ArraySliceKernel2,
		Contract: shortContract,
	})
	nativeArraySplice   = engine.RegisterNative(arraySplice)
	nativeArrayConcat   = engine.RegisterNative(arrayConcat)
	nativeArrayJoin     = engine.RegisterNative(arrayJoin)
	nativeArrayToString = engine.RegisterNative(arrayToString)
	nativeArrayReverse  = engine.RegisterNativeWithKernels(arrayReverse, engine.Kernels{
		Method0:  quiet.ArrayReverseKernel,
		Contract: polledContract,
	})
	nativeArrayForEach   = engine.RegisterNative(arrayForEach)
	nativeArrayMap       = engine.RegisterNative(arrayMap)
	nativeArrayFilter    = engine.RegisterNative(arrayFilter)
	nativeArraySome      = engine.RegisterNative(arraySome)
	nativeArrayEvery     = engine.RegisterNative(arrayEvery)
	nativeArrayFind      = engine.RegisterNative(arrayFind)
	nativeArrayFindIndex = engine.RegisterNative(arrayFindIndex)
	nativeArrayFill      = engine.RegisterNativeWithKernels(arrayFill, engine.Kernels{
		Method0:  quiet.ArrayFillKernel0,
		Method1:  quiet.ArrayFillKernel1,
		Method2:  quiet.ArrayFillKernel2,
		Contract: polledContract,
	})
	nativeArrayAt = engine.RegisterNativeWithKernels(arrayAt, engine.Kernels{
		Method1:  quiet.ArrayAtKernel,
		Contract: shortContract,
	})
	nativeArraySort    = engine.RegisterNative(arraySort)
	nativeArrayFlat    = engine.RegisterNative(arrayFlat)
	nativeArrayFlatMap = engine.RegisterNative(arrayFlatMap)
	nativeArrayKeys    = engine.RegisterNative(arrayKeys)
	nativeArrayEntries = engine.RegisterNative(arrayEntries)
	nativeArrayValues  = engine.RegisterNative(arrayValues)
)

func initArray(cx *engine.ExecutionContext) {
	proto := cx.Intrinsic(value.IntrinsicArrayPrototype)
	ctor := lazyConstructor(cx, "Array", 1, value.IntrinsicArrayPrototype, nativeArrayConstructor)
	cx.SetIntrinsic(value.IntrinsicArray, ctor)
	speciesGetter := cx.NewNative("get [Symbol.species]", 0, nativeReturnThis)
	cx.SetIntrinsic(value.IntrinsicArraySpeciesGetter, speciesGetter)
	cx.DefineAccessor(ctor, cx.WellKnownSymbol(value.SymbolSpecies), speciesGetter, nil, value.FlagConfigurable)

	method(cx, ctor, "isArray", 1, nativeArrayIsArray)
	method(cx, ctor, "of", 0, nativeArrayOf)
	method(cx, ctor, "from", 1, nativeArrayFrom)
	method(cx, ctor, "fromAsync", 1, nativeArrayFromAsync)

	cx.SetIntrinsic(value.IntrinsicArrayPrototypePush, method(cx, proto, "push", 1, nativeArrayPush))
	cx.SetIntrinsic(value.IntrinsicArrayPrototypePop, method(cx, proto, "pop", 0, nativeArrayPop))
	method(cx, proto, "shift", 0, nativeArrayShift)
	method(cx, proto, "unshift", 1, nativeArrayUnshift)
	method(cx, proto, "slice", 2, nativeArraySlice)
	method(cx, proto, "splice", 2, nativeArraySplice)
	method(cx, proto, "concat", 1, nativeArrayConcat)
	method(cx, proto, "join", 1, nativeArrayJoin)
	cx.SetIntrinsic(value.IntrinsicArrayPrototypeToString, method(cx, proto, "toString", 0, nativeArrayToString))
	method(cx, proto, "reverse", 0, nativeArrayReverse)

	method(cx, proto, "indexOf", 1, nativeArrayIndexOf)
	method(cx, proto, "lastIndexOf", 1, nativeArrayLastIndexOf)
	method(cx, proto, "includes", 1, nativeArrayIncludes)

	method(cx, proto, "forEach", 1, nativeArrayForEach)
	method(cx, proto, "map", 1, nativeArrayMap)
	method(cx, proto, "filter", 1, nativeArrayFilter)
	method(cx, proto, "some", 1, nativeArraySome)
	method(cx, proto, "every", 1, nativeArrayEvery)
	method(cx, proto, "find", 1, nativeArrayFind)
	method(cx, proto, "findIndex", 1, nativeArrayFindIndex)
	method(cx, proto, "findLast", 1, nativeArrayFindLast)
	method(cx, proto, "findLastIndex", 1, nativeArrayFindLastIndex)

	method(cx, proto, "reduce", 1, nativeArrayReduce)
	method(cx, proto, "reduceRight", 1, nativeArrayReduceRight)

	method(cx, proto, "fill", 1, nativeArrayFill)
	method(cx, proto, "at", 1, nativeArrayAt)
	method(cx, proto, "sort", 1, nativeArraySort)
	method(cx, proto, "flat", 0, nativeArrayFlat)
	method(cx, proto, "flatMap", 1, nativeArrayFlatMap)

	method(cx, proto, "keys", 0, nativeArrayKeys)
	method(cx, proto, "entries", 0, nativeArrayEntries)
	cx.SetIntrinsic(value.IntrinsicArrayPrototypeValues, method(cx, proto, "values", 0, nativeArrayValues))
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolIterator), value.ObjectValue(cx.Intrinsic(value.IntrinsicArrayPrototypeValues)), value.FlagsHidden)
	initArrayAdditions(cx, proto)
}

func arrayConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	proto := cx.Intrinsic(value.IntrinsicArrayPrototype)
	if nt := cx.GetNewTarget(); nt != nil && nt != cx.Intrinsic(value.IntrinsicArray) {
		proto = cx.GetPrototypeFromConstructor(nt, value.IntrinsicArrayPrototype)
	}
	if len(args) == 1 {
		if n := args[0]; n.IsNumber() {
			u := numconv.ToUint32(n.Number())
			if float64(u) != n.Number() {
				cx.ThrowRangeError("invalid array length")
			}
			return value.ObjectValue(cx.ArrayCreate(u, proto))
		}
	}
	var a *value.Object
	if len(args) == 0 {
		a = cx.NewEmptyArrayWithRoom(4)
	} else {
		a = cx.Quiet().NewArrayCopy(args)
	}
	if proto != cx.Intrinsic(value.IntrinsicArrayPrototype) {
		cx.SetPrototypeOf(a, proto)
	}
	return value.ObjectValue(a)
}

func arrayIsArray(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Bool(cx.IsArray(arg(args, 0)))
}

func arrayOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if this.IsCallable() && cx.IsConstructor(this.Object()) && this.Object() != cx.Intrinsic(value.IntrinsicArray) {
		a := cx.Construct(this.Object(), []value.Value{value.Number(float64(len(args)))}, this.Object())
		for i, v := range args {
			cx.PollAt(int64(i))
			cx.CreateDataPropertyOrThrow(a, value.IndexKey(uint32(i)), v)
		}
		setLength(cx, a, int64(len(args)))
		return value.ObjectValue(a)
	}
	return value.ObjectValue(cx.Quiet().NewArrayCopy(args))
}

func arrayFrom(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	items, mapFn, thisArg := arg(args, 0), arg(args, 1), arg(args, 2)
	if !mapFn.IsUndefined() && !mapFn.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(mapFn) + " is not a function")
	}
	custom := this.IsCallable() && cx.IsConstructor(this.Object()) && this.Object() != cx.Intrinsic(value.IntrinsicArray)
	mapped := func(v value.Value, i int64) value.Value {
		if mapFn.IsUndefined() {
			return v
		}
		return cx.Call(mapFn.Object(), thisArg, v, value.Number(float64(i)))
	}
	if m := cx.GetMethod(items, cx.WellKnownSymbol(value.SymbolIterator)); m != nil {
		if !custom && mapFn.IsUndefined() && m == cx.Intrinsic(value.IntrinsicArrayPrototypeValues) && items.IsObject() {
			if a, ok := cx.Quiet().CopyArrayFromPlain(items.Object()); ok {
				return value.ObjectValue(a)
			}
		}
		// A new array is out of reach of JavaScript until it is returned, so its
		// elements are collected first while they fit in one.
		var a *value.Object
		var size int
		if custom {
			a = cx.Construct(this.Object(), nil, this.Object())
		} else {
			// The size of the source is only a guess of how many values the iterator gives,
			// which a replaced iterator may not give at all.
			size = value.ElementCount(items)
			if items.IsString() {
				size = items.StringLength()
			}
			size = max(min(size, maxArrayFromPresize), 8)
		}
		b := cx.Quiet().NewArrayBuilder(size)
		var i int64
		cx.IterateFromMethod(items, m, func(v value.Value) bool {
			v = mapped(v, i)
			if a == nil && i <= value.MaxArrayIndex {
				if !b.Append(v) {
					cx.ThrowRangeError("invalid array length")
				}
			} else {
				if a == nil {
					a = b.Array(uint32(i))
				}
				cx.CreateDataPropertyOrThrow(a, bigKey(cx, i), v)
			}
			i++
			return true
		})
		if a == nil {
			return value.ObjectValue(b.Array(uint32(i)))
		}
		setLength(cx, a, i)
		return value.ObjectValue(a)
	}
	src := cx.ToObject(items)
	n := cx.LengthOfArrayLike(src)
	if !custom {
		if n > value.MaxArrayIndex+1 {
			cx.ThrowRangeError("invalid array length")
		}
		if n <= value.MaxInlineObjectValues {
			var small [value.MaxInlineObjectValues]value.Value
			vals := small[:0]
			for i := range n {
				vals = append(vals, mapped(getAt(cx, src, i), i))
			}
			return value.ObjectValue(cx.Quiet().NewArrayCopyOfLength(vals, uint32(n)))
		}
		b := cx.Quiet().NewArrayBuilder(engine.InitialArrayLikeCap(n))
		for i := range n {
			if !b.Append(mapped(getAt(cx, src, i), i)) {
				cx.ThrowRangeError("invalid array length")
			}
		}
		return value.ObjectValue(b.Array(uint32(n)))
	}
	a := cx.Construct(this.Object(), []value.Value{value.Number(float64(n))}, this.Object())
	for i := range n {
		cx.CreateDataPropertyOrThrow(a, bigKey(cx, i), mapped(getAt(cx, src, i), i))
	}
	setLength(cx, a, n)
	return value.ObjectValue(a)
}

func arrayPush(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	if n, ok := engine.PushElements(cx.Quiet(), o, args); ok {
		return value.Number(float64(n))
	}
	n := cx.LengthOfArrayLike(o)
	if n+int64(len(args)) > numconv.MaxSafeInteger {
		cx.ThrowTypeError("pushing elements past the maximum length")
	}
	if cx.PushOverflows(o, n, args) {
		cx.ThrowRangeError("invalid array length")
	}
	for _, v := range args {
		cx.PollStep()
		cx.Set(o, bigKey(cx, n), v)
		n++
	}
	setLength(cx, o, n)
	return value.Number(float64(n))
}

func arrayPop(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	if v, ok := o.RemoveLastElement(); ok {
		return v
	}
	n := cx.LengthOfArrayLike(o)
	if n == 0 {
		setLength(cx, o, 0)
		return value.Undefined
	}
	v := getAt(cx, o, n-1)
	deleteAt(cx, o, n-1)
	setLength(cx, o, n-1)
	return v
}

func arrayShift(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	if v, ok := o.RemoveFirstElement(); ok {
		return v
	}
	if v, ok := cx.Quiet().ShiftSparseElements(o); ok {
		return v
	}
	n := cx.LengthOfArrayLike(o)
	if n == 0 {
		setLength(cx, o, 0)
		return value.Undefined
	}
	first := getAt(cx, o, 0)
	for i := int64(1); i < n; i++ {
		if v, ok := getPresentAt(cx, o, i); ok {
			putAt(cx, o, i-1, v)
		} else {
			deleteAt(cx, o, i-1)
			i += moveSteps(cx, o, i+1, i, n-i-1, 1)
		}
	}
	deleteAt(cx, o, n-1)
	setLength(cx, o, n-1)
	return first
}

func arrayUnshift(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	k := int64(len(args))
	if n, ok := cx.Quiet().PrependElements(o, args); ok {
		return value.Number(float64(n))
	}
	n := cx.LengthOfArrayLike(o)
	if k > 0 {
		if n+k > numconv.MaxSafeInteger {
			cx.ThrowTypeError("unshifting elements past the maximum length")
		}
		for i := n - 1; i >= 0; i-- {
			if v, ok := getPresentAt(cx, o, i); ok {
				putAt(cx, o, i+k, v)
			} else {
				deleteAt(cx, o, i+k)
				i -= moveSteps(cx, o, i-1, i+k-1, i, -1)
			}
		}
		for i, v := range args {
			putAt(cx, o, int64(i), v)
		}
	}
	setLength(cx, o, n+k)
	return value.Number(float64(n + k))
}

func arraySlice(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	start := relIndex(cx.ToIntegerOrInfinity(arg(args, 0)), n)
	end := n
	if e := arg(args, 1); !e.IsUndefined() {
		end = relIndex(cx.ToIntegerOrInfinity(e), n)
	}
	if a, ok := cx.Quiet().CopyElementRange(o, start, end); ok {
		return value.ObjectValue(a)
	}
	count := max(end-start, 0)
	if cx.Quiet().ArraySpeciesPlain(o) && count <= value.MaxArrayIndex+1 {
		if count == 0 {
			return value.ObjectValue(cx.NewArray(nil))
		}
		var a *value.Object
		var i int64
		if count <= value.MaxInlineObjectValues {
			var small [value.MaxInlineObjectValues]value.Value
			vals := small[:0]
			for i = start; i < end; i++ {
				v, present := getPresentAt(cx, o, i)
				if !present {
					break
				}
				vals = append(vals, v)
			}
			a = cx.Quiet().NewArrayCopyOfLength(vals, uint32(count))
		} else {
			b := cx.Quiet().NewArrayBuilder(engine.InitialArrayLikeCap(count))
			for i = start; i < end; i++ {
				v, present := getPresentAt(cx, o, i)
				if !present {
					break
				}
				if !b.Append(v) {
					cx.ThrowRangeError("invalid array length")
				}
			}
			if i == end {
				return value.ObjectValue(b.Array(uint32(count)))
			}
			a = b.ArrayWithRoom(uint32(count))
		}
		if i == end {
			return value.ObjectValue(a)
		}
		for i++; i < end; i++ {
			if i = cx.Quiet().SkipHoles(o, i, end); i == end {
				break
			}
			if v, present := getPresentAt(cx, o, i); present {
				cx.CreateDataPropertyOrThrow(a, bigKey(cx, i-start), v)
			}
		}
		return value.ObjectValue(a)
	}
	a := arraySpeciesCreate(cx, o, count)
	for i := start; i < end; i++ {
		if i = cx.Quiet().SkipHoles(o, i, end); i == end {
			break
		}
		if v, present := getPresentAt(cx, o, i); present {
			cx.CreateDataPropertyOrThrow(a, bigKey(cx, i-start), v)
		}
	}
	setLength(cx, a, count)
	return value.ObjectValue(a)
}

func arraySplice(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	start := relIndex(cx.ToIntegerOrInfinity(arg(args, 0)), n)
	var items []value.Value
	del := int64(0)
	switch {
	case len(args) == 1:
		del = n - start
	case len(args) >= 2:
		del = int64(math.Min(math.Max(cx.ToIntegerOrInfinity(args[1]), 0), float64(n-start)))
		items = args[2:]
	}
	k := int64(len(items))
	if n+k-del > numconv.MaxSafeInteger {
		cx.ThrowTypeError("splicing elements past the maximum length")
	}
	if removed, ok := cx.Quiet().SpliceElements(o, n, start, del, items); ok {
		return value.ObjectValue(removed)
	}
	a := arraySpeciesCreate(cx, o, del)
	for i := int64(0); i < del; i++ {
		if v, ok := getPresentAt(cx, o, start+i); ok {
			cx.CreateDataPropertyOrThrow(a, bigKey(cx, i), v)
		} else {
			i += holeSteps(cx, o, start+i+1, del-i-1, 1)
		}
	}
	setLength(cx, a, del)
	switch {
	case k < del:
		for i := start; i < n-del; i++ {
			if v, ok := getPresentAt(cx, o, i+del); ok {
				putAt(cx, o, i+k, v)
			} else {
				deleteAt(cx, o, i+k)
				i += moveSteps(cx, o, i+del+1, i+k+1, n-del-i-1, 1)
			}
		}
		for i := n; i > n-del+k; i-- {
			deleteAt(cx, o, i-1)
			i -= holeSteps(cx, o, i-2, i-1-(n-del+k), -1)
		}
	case k > del:
		for i := n - del; i > start; i-- {
			if v, ok := getPresentAt(cx, o, i+del-1); ok {
				putAt(cx, o, i+k-1, v)
			} else {
				deleteAt(cx, o, i+k-1)
				i -= moveSteps(cx, o, i+del-2, i+k-2, i-start-1, -1)
			}
		}
	}
	for i, v := range items {
		putAt(cx, o, start+int64(i), v)
	}
	setLength(cx, o, n-del+k)
	return value.ObjectValue(a)
}

func arrayConcat(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	a := arraySpeciesCreate(cx, o, 0)
	n := int64(0)
	for k := -1; k < len(args); k++ {
		cx.PollStep()
		item := value.ObjectValue(o)
		if k >= 0 {
			item = args[k]
		}
		spreadable := false
		if item.IsObject() {
			if s := cx.GetV(item, cx.WellKnownSymbol(value.SymbolIsConcatSpreadable)); !s.IsUndefined() {
				spreadable = value.ToBoolean(s)
			} else {
				spreadable = cx.IsArray(item)
			}
		}
		if !spreadable {
			if n >= numconv.MaxSafeInteger {
				cx.ThrowTypeError("array too long")
			}
			if n <= value.MaxArrayIndex && cx.Quiet().AppendElementAt(a, n, item) {
				n++
				continue
			}
			cx.CreateDataPropertyOrThrow(a, bigKey(cx, n), item)
			n++
			continue
		}
		l := cx.LengthOfArrayLike(item.Object())
		if n+l > numconv.MaxSafeInteger {
			cx.ThrowTypeError("array too long")
		}
		if cx.Quiet().AppendElementsOf(a, n, item.Object()) {
			n += l
			continue
		}
		// Skipping the holes of an item can look at many elements.
		cx.Poll()
		for i := int64(0); i < l; i++ {
			if i = cx.Quiet().SkipHoles(item.Object(), i, l); i == l {
				break
			}
			if v, ok := getPresentAt(cx, item.Object(), i); ok {
				cx.CreateDataPropertyOrThrow(a, bigKey(cx, n+i), v)
			}
		}
		n += l
	}
	setLength(cx, a, n)
	return value.ObjectValue(a)
}

func arrayJoin(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	sep := wtf8.String(",")
	if s := arg(args, 0); !s.IsUndefined() {
		sep = cx.ToString(s)
	}
	return joinArray(cx, o, n, sep)
}

func arrayToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	if j := cx.GetV(value.ObjectValue(o), cx.Intern("join")); j.IsCallable() {
		return cx.Call(j.Object(), value.ObjectValue(o))
	}
	return objectToString(cx, o)
}

func arrayReverse(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	if cx.Quiet().ReverseElements(o) {
		return value.ObjectValue(o)
	}
	for lo, hi := int64(0), n-1; lo < hi; lo, hi = lo+1, hi-1 {
		lv, lok := getPresentAt(cx, o, lo)
		hv, hok := getPresentAt(cx, o, hi)
		switch {
		case lok && hok:
			putAt(cx, o, lo, hv)
			putAt(cx, o, hi, lv)
		case hok:
			putAt(cx, o, lo, hv)
			deleteAt(cx, o, hi)
		case lok:
			deleteAt(cx, o, lo)
			putAt(cx, o, hi, lv)
		default:
			// A pair of holes changes nothing, and so do the pairs of holes that follow.
			// Grow the lookahead exponentially so alternating elements on one side do not
			// repeatedly scan the full remaining half-span on the other.
			maxSpan := (hi - lo - 1) / 2
			var skipped int64
			for run := int64(minMoveRun); skipped < maxSpan; run *= 8 {
				cx.Poll()
				c := min(run, maxSpan-skipped)
				m := holeSteps(cx, o, lo+1+skipped, c, 1)
				if m > 0 {
					m = holeSteps(cx, o, hi-1-skipped, m, -1)
				}
				skipped += m
				if m < c {
					break
				}
			}
			lo, hi = lo+skipped, hi-skipped
		}
	}
	return value.ObjectValue(o)
}

var (
	// The kernels of indexOf and includes are the searches of an Array from its start.
	nativeArrayIndexOf = engine.RegisterNativeWithKernels(arraySearchNative(false, false), engine.Kernels{
		Method1:  quiet.ArrayIndexOfKernel,
		Contract: polledContract,
	})
	nativeArrayLastIndexOf = engine.RegisterNativeWithKernels(arraySearchNative(true, false), engine.Kernels{
		Method1:  quiet.ArrayLastIndexOfKernel,
		Contract: polledContract,
	})
	nativeArrayIncludes = engine.RegisterNativeWithKernels(arraySearchNative(false, true), engine.Kernels{
		Method1:  quiet.ArrayIncludesKernel,
		Contract: polledContract,
	})
)

// arraySearchNative returns a method that searches an array for a value. With fromEnd, the method
// goes from the end of the array to its start. With same, it compares by SameValueZero and returns
// whether it finds the value. Otherwise, it compares by IsStrictlyEqual and returns the index.
//
//go:noinline
func arraySearchNative(fromEnd, same bool) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		o := cx.ToObject(this)
		n := cx.LengthOfArrayLike(o)
		target := arg(args, 0)
		eq := value.IsStrictlyEqual
		if same {
			eq = value.SameValueZero
		}
		if n == 0 {
			if same {
				return value.False
			}
			return value.Number(-1)
		}
		if fromEnd {
			from := n - 1
			if len(args) > 1 {
				f := cx.ToIntegerOrInfinity(args[1])
				if f < 0 {
					from = n + int64(math.Max(f, float64(-n-1)))
				} else {
					from = int64(math.Min(f, float64(n-1)))
				}
			}
			for i := from; i >= 0; i-- {
				f, next := cx.Quiet().SearchElements(o, i, -1, target, false)
				if f >= 0 {
					return value.Number(float64(f))
				}
				if i = next; i < 0 {
					break
				}
				cx.PollAt(i)
				if e, ok := value.Element(o, i); ok {
					if eq(cx, e, target) {
						return value.Number(float64(i))
					}
					continue
				}
				if i = cx.Quiet().SkipHolesBackward(o, i, -1); i < 0 {
					break
				}
				if hasAt(cx, o, i) && eq(cx, getAt(cx, o, i), target) {
					return value.Number(float64(i))
				}
			}
			return value.Number(-1)
		}
		from := relIndex(cx.ToIntegerOrInfinity(arg(args, 1)), n)
		for i := from; i < n; i++ {
			f, next := cx.Quiet().SearchElements(o, i, n, target, same)
			if f >= 0 {
				if same {
					return value.True
				}
				return value.Number(float64(f))
			}
			if i = next; i == n {
				break
			}
			cx.PollAt(i)
			if same {
				e, ok := value.Element(o, i)
				if !ok {
					if j := cx.Quiet().SkipHoles(o, i, n); j > i {
						// The indices from i to j-1 read as undefined.
						if target.IsUndefined() {
							return value.True
						}
						i = j - 1
						continue
					}
					e = getAt(cx, o, i)
				}
				if eq(cx, e, target) {
					return value.True
				}
				continue
			}
			if e, ok := value.Element(o, i); ok {
				if eq(cx, e, target) {
					return value.Number(float64(i))
				}
				continue
			}
			if i = cx.Quiet().SkipHoles(o, i, n); i == n {
				break
			}
			if hasAt(cx, o, i) && eq(cx, getAt(cx, o, i), target) {
				return value.Number(float64(i))
			}
		}
		if same {
			return value.False
		}
		return value.Number(-1)
	}
}

func arrayForEach(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	l := newEachLoop(cx, this, args, "forEach", true)
	for {
		if _, _, ok := l.next(); !ok {
			return value.Undefined
		}
	}
}

func arrayMap(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	l := newEachLoop(cx, this, args, "map", true)
	var a *value.Object
	if cx.Quiet().ArrayCtorPlain(l.o) {
		// ArraySpeciesCreate(l.o, l.n) makes an ordinary Array of the length l.n, which JavaScript
		// cannot reach until map returns, so its elements are collected first while they have no
		// hole. l.n <= value.MaxArrayIndex+1 because l.o is an Array.
		var r value.Value
		var hole bool
		if l.n <= value.MaxInlineObjectValues {
			var small [value.MaxInlineObjectValues]value.Value
			var vals []value.Value
			vals, r, hole = mapUntilHole(&l, small[:0])
			a = cx.Quiet().NewArrayCopyOfLength(vals, uint32(l.n))
		} else {
			b := l.arrayBuilder()
			r, hole = mapUntilHoleInto(&l, &b)
			if hole {
				// The elements after a hole are stored one by one, into the room of b.
				a = b.ArrayWithRoom(uint32(l.n))
			} else {
				a = b.Array(uint32(l.n))
			}
		}
		if !hole {
			return value.ObjectValue(a)
		}
		cx.CreateDataPropertyOrThrow(a, bigKey(cx, l.i), r)
	} else {
		a = arraySpeciesCreate(cx, l.o, l.n)
	}
	for {
		_, r, ok := l.next()
		if !ok {
			return value.ObjectValue(a)
		}
		cx.CreateDataPropertyOrThrow(a, bigKey(cx, l.i), r)
	}
}

// mapUntilHole appends to vals the results of the callback of l for the elements of l.o from the
// start up to the first hole, and returns them. When there is a hole, it also returns the result for
// the element after it and reports true.
func mapUntilHole(l *eachLoop, vals []value.Value) ([]value.Value, value.Value, bool) {
	for {
		_, r, ok := l.next()
		if !ok {
			return vals, value.Value{}, false
		}
		if l.i != int64(len(vals)) {
			return vals, r, true
		}
		vals = append(vals, r)
	}
}

// mapUntilHoleInto is mapUntilHole that appends the results to b.
func mapUntilHoleInto(l *eachLoop, b *value.ArrayBuilder) (value.Value, bool) {
	for i := int64(0); ; i++ {
		_, r, ok := l.next()
		if !ok {
			return value.Value{}, false
		}
		if l.i != i {
			return r, true
		}
		if !b.Append(r) {
			l.cx.ThrowRangeError("invalid array length")
		}
	}
}

func arrayFilter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	l := newEachLoop(cx, this, args, "filter", true)
	if cx.Quiet().ArrayCtorPlain(l.o) {
		// ArraySpeciesCreate(l.o, 0) produces a fresh ordinary Array unreachable from JavaScript
		// until filter returns, and l.n <= value.MaxArrayIndex+1 because l.o is an Array.
		if l.n <= value.MaxInlineObjectValues {
			var small [value.MaxInlineObjectValues]value.Value
			vals := small[:0]
			for {
				v, r, ok := l.next()
				if !ok {
					return value.ObjectValue(cx.Quiet().NewArrayCopyOfLength(vals, uint32(len(vals))))
				}
				if value.ToBoolean(r) {
					vals = append(vals, v)
				}
			}
		}
		b := l.arrayBuilder()
		var count uint32
		for {
			v, r, ok := l.next()
			if !ok {
				return value.ObjectValue(b.Array(count))
			}
			if value.ToBoolean(r) {
				if !b.AppendFiltered(v, uint32(l.i)) {
					cx.ThrowRangeError("invalid array length")
				}
				count++
			}
		}
	}
	a := arraySpeciesCreate(cx, l.o, 0)
	j := int64(0)
	for {
		v, r, ok := l.next()
		if !ok {
			return value.ObjectValue(a)
		}
		if value.ToBoolean(r) {
			cx.CreateDataPropertyOrThrow(a, bigKey(cx, j), v)
			j++
		}
	}
}

func arraySome(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	l := newEachLoop(cx, this, args, "some", true)
	for {
		_, r, ok := l.next()
		if !ok {
			return value.False
		}
		if value.ToBoolean(r) {
			return value.True
		}
	}
}

func arrayEvery(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	l := newEachLoop(cx, this, args, "every", true)
	for {
		_, r, ok := l.next()
		if !ok {
			return value.True
		}
		if !value.ToBoolean(r) {
			return value.False
		}
	}
}

func arrayFind(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	l := newEachLoop(cx, this, args, "find", false)
	for {
		v, r, ok := l.next()
		if !ok {
			return value.Undefined
		}
		if value.ToBoolean(r) {
			return v
		}
	}
}

func arrayFindIndex(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	l := newEachLoop(cx, this, args, "findIndex", false)
	for {
		_, r, ok := l.next()
		if !ok {
			return value.Number(-1)
		}
		if value.ToBoolean(r) {
			return value.Number(float64(l.i))
		}
	}
}

var (
	nativeArrayFindLast      = engine.RegisterNative(arrayFindLastNative("findLast", false))
	nativeArrayFindLastIndex = engine.RegisterNative(arrayFindLastNative("findLastIndex", true))
)

// arrayFindLastNative returns the method name, which finds the last element that its callback
// accepts. With index, the method returns the index of the element.
//
//go:noinline
func arrayFindLastNative(name string, index bool) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		o := cx.ToObject(this)
		n := cx.LengthOfArrayLike(o)
		cb := callback(cx, args, name)
		for i := n - 1; i >= 0; i-- {
			v := getAt(cx, o, i)
			if value.ToBoolean(cx.Call(cb, arg(args, 1), v, value.Number(float64(i)), value.ObjectValue(o))) {
				if index {
					return value.Number(float64(i))
				}
				return v
			}
		}
		if index {
			return value.Number(-1)
		}
		return value.Undefined
	}
}

var (
	nativeArrayReduce      = engine.RegisterNative(arrayReduceNative("reduce", false))
	nativeArrayReduceRight = engine.RegisterNative(arrayReduceNative("reduceRight", true))
)

// arrayReduceNative returns the method name, which reduces an array. With right, the method goes
// from the end of the array to its start.
//
//go:noinline
func arrayReduceNative(name string, right bool) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		o := cx.ToObject(this)
		n := cx.LengthOfArrayLike(o)
		cb := callback(cx, args, name)
		i, end, d := int64(0), n, int64(1)
		if right {
			i, end, d = n-1, -1, -1
		}
		var acc value.Value
		if len(args) >= 2 {
			acc = args[1]
		} else {
			found := false
			for ; i != end; i += d {
				v, ok := value.Element(o, i)
				if ok {
					cx.PollAt(i)
				} else {
					if i = skipHoles(cx, o, i, end, right); i == end {
						break
					}
					if !hasAt(cx, o, i) {
						continue
					}
					v = getAt(cx, o, i)
				}
				acc = v
				found = true
				i += d
				break
			}
			if !found {
				cx.ThrowTypeError("reduce of empty array with no initial value")
			}
		}
		for ; i != end; i += d {
			v, ok := value.Element(o, i)
			if ok {
				cx.PollAt(i)
			} else {
				if i = skipHoles(cx, o, i, end, right); i == end {
					break
				}
				if !hasAt(cx, o, i) {
					continue
				}
				v = getAt(cx, o, i)
			}
			acc = cx.Call(cb, value.Undefined, acc, v, value.Number(float64(i)), value.ObjectValue(o))
		}
		return acc
	}
}

func arrayFill(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	start := relIndex(cx.ToIntegerOrInfinity(arg(args, 1)), n)
	end := n
	if e := arg(args, 2); !e.IsUndefined() {
		end = relIndex(cx.ToIntegerOrInfinity(e), n)
	}
	filled, overflow := cx.Quiet().FillElements(o, n, start, end, arg(args, 0))
	if overflow {
		cx.ThrowRangeError("invalid array length")
	}
	if filled {
		return value.ObjectValue(o)
	}
	for i := start; i < end; i++ {
		putAt(cx, o, i, arg(args, 0))
	}
	return value.ObjectValue(o)
}

func arrayAt(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	i := cx.ToIntegerOrInfinity(arg(args, 0))
	if i < 0 {
		i += float64(n)
	}
	if i < 0 || i >= float64(n) {
		return value.Undefined
	}
	return getAt(cx, o, int64(i))
}

func arraySort(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cmp := arg(args, 0)
	if !cmp.IsUndefined() && !cmp.IsCallable() {
		cx.ThrowTypeError("the comparison function must be either a function or undefined")
	}
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	capHint := int(min(n, int64(value.ElementCount(value.ObjectValue(o))), value.MaxValueSliceLen()))
	vals := cx.TakeValueScratch(capHint)
	defer func() { cx.PutValueScratch(vals) }()
	var undefs int64
	if elems, ok := cx.Quiet().CopyElementList(vals, o); ok && int64(len(elems)) == n {
		vals = elems
		if len(vals) >= poll.Interval {
			cx.Poll()
		}
		w := 0
		for i, v := range vals {
			cx.PollAt(int64(i))
			if !v.IsUndefined() {
				vals[w] = v
				w++
			}
		}
		undefs = int64(len(vals) - w)
		engine.Clear(cx, vals[w:])
		vals = vals[:w]
	} else {
		engine.Clear(cx, elems)
		for i := int64(0); i < n; i++ {
			v, ok := value.Element(o, i)
			if ok {
				cx.PollAt(i)
			} else {
				if i = cx.Quiet().SkipHoles(o, i, n); i == n {
					break
				}
				if !hasAt(cx, o, i) {
					continue
				}
				v = getAt(cx, o, i)
			}
			if v.IsUndefined() {
				undefs++
				continue
			}
			if vals, ok = value.AppendValue(cx, vals, v); !ok {
				cx.ThrowRangeError("invalid array length")
			}
		}
	}
	sortValues(cx, vals, cmp)
	if int64(len(vals))+undefs == n && cx.Quiet().SetDenseElements(o, vals, undefs) {
		return value.ObjectValue(o)
	}
	i := int64(0)
	for _, v := range vals {
		putAt(cx, o, i, v)
		i++
	}
	for ; undefs > 0; undefs-- {
		putAt(cx, o, i, value.Undefined)
		i++
	}
	for ; i < n; i++ {
		if i = cx.Quiet().SkipHoles(o, i, n); i == n {
			break
		}
		deleteAt(cx, o, i)
	}
	return value.ObjectValue(o)
}

func arrayFlat(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	l := cx.LengthOfArrayLike(o)
	depth := 1.0
	if d := arg(args, 0); !d.IsUndefined() {
		depth = cx.ToIntegerOrInfinity(d)
	}
	c := newFlatCollector(cx, o, l)
	flattenIntoArray(cx, &c, o, l, depth)
	return c.result()
}

func arrayFlatMap(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	l := cx.LengthOfArrayLike(o)
	cb := callback(cx, args, "flatMap")
	c := newFlatCollector(cx, o, l)
	for i := int64(0); i < l; i++ {
		e, ok := value.Element(o, i)
		if ok {
			cx.PollAt(i)
		} else {
			if i = cx.Quiet().SkipHoles(o, i, l); i == l {
				break
			}
			if !hasAt(cx, o, i) {
				continue
			}
			e = getAt(cx, o, i)
		}
		v := cx.Call(cb, arg(args, 1), e, value.Number(float64(i)), value.ObjectValue(o))
		if cx.IsArray(v) {
			vo := v.Object()
			vl := cx.LengthOfArrayLike(vo)
			if !c.appendArray(vo, vl) {
				flattenIntoArray(cx, &c, vo, vl, 0)
			}
			continue
		}
		c.append(cx, v)
	}
	return c.result()
}

func arrayKeys(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.ObjectValue(cx.NewArrayIterator(cx.ToObject(this), quiet.IterateKeys))
}

func arrayEntries(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.ObjectValue(cx.NewArrayIterator(cx.ToObject(this), quiet.IterateEntries))
}

func arrayValues(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.ObjectValue(cx.NewArrayIterator(cx.ToObject(this), quiet.IterateValues))
}

// newArrayOfLength checks that n is a valid array length as ArrayCreate does, and returns the storage
// for the elements of a new array of that length.
func newArrayOfLength(cx *engine.ExecutionContext, n int64) []value.Value {
	if n > value.MaxArrayIndex+1 {
		cx.ThrowRangeError("invalid array length")
	}
	// The length is not trusted to allocate: the values are read one by one, which may throw.
	return engine.MakeValuesInitialCap(n)
}

var (
	nativeArrayCopyWithin     = engine.RegisterNative(arrayCopyWithin)
	nativeArrayToLocaleString = engine.RegisterNative(arrayToLocaleString)
	nativeArrayToReversed     = engine.RegisterNative(arrayToReversed)
	nativeArrayToSorted       = engine.RegisterNative(arrayToSorted)
	nativeArrayToSpliced      = engine.RegisterNative(arrayToSpliced)
	nativeArrayWith           = engine.RegisterNative(arrayWith)
)

// initArrayAdditions defines copyWithin, toLocaleString, the methods that change an array by copy,
// and Symbol.unscopables on Array.prototype.
func initArrayAdditions(cx *engine.ExecutionContext, proto *value.Object) {
	method(cx, proto, "copyWithin", 2, nativeArrayCopyWithin)
	toLocaleString := nativeArrayToLocaleString
	if h := intlHooksOf(cx); h.ArrayToLocaleString != (value.Native{}) {
		toLocaleString = h.ArrayToLocaleString
	}
	method(cx, proto, "toLocaleString", 0, toLocaleString)
	method(cx, proto, "toReversed", 0, nativeArrayToReversed)
	method(cx, proto, "toSorted", 1, nativeArrayToSorted)
	method(cx, proto, "toSpliced", 2, nativeArrayToSpliced)
	method(cx, proto, "with", 2, nativeArrayWith)

	unscopables := cx.NewObject(nil)
	for _, name := range []wtf8.String{
		"at", "copyWithin", "entries", "fill", "find", "findIndex", "findLast", "findLastIndex",
		"flat", "flatMap", "includes", "keys", "toReversed", "toSorted", "toSpliced", "values",
	} {
		cx.Define(unscopables, cx.InternUnpolled(name), value.True, value.FlagsData)
	}
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolUnscopables), value.ObjectValue(unscopables), value.FlagConfigurable)
}

func arrayCopyWithin(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	to := relIndex(cx.ToIntegerOrInfinity(arg(args, 0)), n)
	from := relIndex(cx.ToIntegerOrInfinity(arg(args, 1)), n)
	end := n
	if e := arg(args, 2); !e.IsUndefined() {
		end = relIndex(cx.ToIntegerOrInfinity(e), n)
	}
	count := min(end-from, n-to)
	if count <= 0 {
		return value.ObjectValue(o)
	}
	if cx.Quiet().CopyElementsWithin(o, n, to, from, count) {
		return value.ObjectValue(o)
	}
	dir := int64(1)
	if from < to && to < from+count {
		dir = -1
		from += count - 1
		to += count - 1
	}
	for ; count > 0; count-- {
		if v, ok := getPresentAt(cx, o, from); ok {
			putAt(cx, o, to, v)
		} else {
			deleteAt(cx, o, to)
			m := moveSteps(cx, o, from+dir, to+dir, count-1, dir)
			from += dir * m
			to += dir * m
			count -= m
		}
		from += dir
		to += dir
	}
	return value.ObjectValue(o)
}

func arrayToLocaleString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	if !cx.EnterLocaleJoin(o) {
		return cx.NewString("")
	}
	defer cx.LeaveLocaleJoin()
	return joinElements(cx, o, n, ",", cx.Key(value.KeyToLocaleString))
}

func arrayToReversed(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	if a, ok := cx.Quiet().CopyElementsReversed(o); ok {
		return value.ObjectValue(a)
	}
	if vals, ok := o.ElementList(); ok {
		if len(vals) >= poll.Interval {
			cx.Poll()
		}
		for i, j := 0, len(vals)-1; i < j; i, j = i+1, j-1 {
			cx.PollAt(int64(i))
			vals[i], vals[j] = vals[j], vals[i]
		}
		return cx.NewArrayOf(vals)
	}
	n := cx.LengthOfArrayLike(o)
	if n > value.MaxArrayIndex+1 {
		cx.ThrowRangeError("invalid array length")
	}
	if n <= value.MaxInlineObjectValues {
		var small [value.MaxInlineObjectValues]value.Value
		vals := small[:0]
		for i := n - 1; i >= 0; i-- {
			vals = append(vals, getAt(cx, o, i))
		}
		return value.ObjectValue(cx.Quiet().NewArrayCopyOfLength(vals, uint32(n)))
	}
	b := cx.Quiet().NewArrayBuilder(engine.InitialArrayLikeCap(n))
	for i := n - 1; i >= 0; i-- {
		v := getAt(cx, o, i)
		if n-1-i >= value.MaxValueSliceLen() || !b.Append(v) {
			cx.ThrowRangeError("invalid array length")
		}
	}
	return value.ObjectValue(b.Array(uint32(n)))
}

func arrayToSorted(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cmp := arg(args, 0)
	if !cmp.IsUndefined() && !cmp.IsCallable() {
		cx.ThrowTypeError("the comparison function must be either a function or undefined")
	}
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	if capHint := value.ElementCount(value.ObjectValue(o)); capHint > 0 && int64(capHint) == n && n <= value.MaxValueSliceLen() {
		elems := cx.TakeValueScratch(capHint)
		if got, ok := cx.Quiet().CopyElementList(elems, o); ok && int64(len(got)) == n {
			elems = got
			defer func() { cx.PutValueScratch(elems) }()
			if len(elems) >= poll.Interval {
				cx.Poll()
			}
			w := 0
			for i, v := range elems {
				cx.PollAt(int64(i))
				if !v.IsUndefined() {
					elems[w] = v
					w++
				}
			}
			sortValues(cx, elems[:w], cmp)
			engine.Clear(cx, elems[w:])
			return value.ObjectValue(cx.Quiet().NewArrayCopy(elems))
		} else {
			cx.PutValueScratch(got)
		}
	}
	vals := newArrayOfLength(cx, n)
	for i := int64(0); i < n; {
		v, ok := value.Element(o, i)
		if !ok {
			if next := cx.Quiet().SkipHoles(o, i, n); next > i {
				cx.Poll()
				i = next
				continue
			}
			v = getAt(cx, o, i)
		} else {
			cx.PollAt(i)
		}
		if !v.IsUndefined() {
			vals = cx.AppendListValue(vals, v)
		}
		i++
	}
	sortValues(cx, vals, cmp)
	// The remaining entries are undefined.
	if int64(cap(vals)) < n {
		grown := engine.MakeValues(cx, n)
		engine.Copy(cx, grown, vals)
		vals = grown
	} else {
		vals = vals[:n]
	}
	return cx.NewArrayOf(vals)
}

func arrayToSpliced(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	start := relIndex(cx.ToIntegerOrInfinity(arg(args, 0)), n)
	var items []value.Value
	if len(args) > 2 {
		items = args[2:]
	}
	var skip int64
	switch {
	case len(args) == 0:
	case len(args) == 1:
		skip = n - start
	default:
		skip = int64(math.Min(math.Max(cx.ToIntegerOrInfinity(args[1]), 0), float64(n-start)))
	}
	newLen := n + int64(len(items)) - skip
	if newLen > numconv.MaxSafeInteger {
		cx.ThrowTypeError("invalid array length")
	}
	if newLen > value.MaxArrayIndex+1 {
		cx.ThrowRangeError("invalid array length")
	}
	if newLen == 0 {
		return cx.NewArrayOf(nil)
	}
	if a, ok := cx.Quiet().CopyElementsSpliced(o, n, start, skip, items); ok {
		return value.ObjectValue(a)
	}
	if elems, ok := o.ElementList(); ok && int64(len(elems)) == n {
		if len(elems) >= poll.Interval || newLen >= poll.Interval {
			cx.Poll()
		}
		if newLen <= int64(cap(elems)) && newLen*4 >= int64(cap(elems)) {
			to, from := start+int64(len(items)), start+skip
			elems = elems[:max(newLen, n)]
			engine.CopyWithin(cx, elems[to:newLen], elems[from:n], to > from)
			engine.Copy(cx, elems[start:], items)
			engine.Clear(cx, elems[newLen:])
			return cx.NewArrayOf(elems[:newLen])
		}
		vals := engine.MakeValues(cx, newLen)
		engine.Copy(cx, vals, elems[:start])
		engine.Copy(cx, vals[start:], items)
		engine.Copy(cx, vals[start+int64(len(items)):], elems[start+skip:])
		return cx.NewArrayOf(vals)
	}
	if newLen <= value.MaxInlineObjectValues {
		var small [value.MaxInlineObjectValues]value.Value
		vals := small[:0]
		for i := range start {
			vals = append(vals, getAt(cx, o, i))
		}
		vals = append(vals, items...)
		for i := start + skip; i < n; i++ {
			vals = append(vals, getAt(cx, o, i))
		}
		return value.ObjectValue(cx.Quiet().NewArrayCopyOfLength(vals, uint32(newLen)))
	}
	b := cx.Quiet().NewArrayBuilder(engine.InitialArrayLikeCap(newLen))
	var written int64
	for i := range start {
		v := getAt(cx, o, i)
		if written >= value.MaxValueSliceLen() || !b.Append(v) {
			cx.ThrowRangeError("invalid array length")
		}
		written++
	}
	for i, v := range items {
		cx.PollAt(int64(i))
		if written >= value.MaxValueSliceLen() || !b.Append(v) {
			cx.ThrowRangeError("invalid array length")
		}
		written++
	}
	for i := start + skip; i < n; i++ {
		v := getAt(cx, o, i)
		if written >= value.MaxValueSliceLen() || !b.Append(v) {
			cx.ThrowRangeError("invalid array length")
		}
		written++
	}
	return value.ObjectValue(b.Array(uint32(newLen)))
}

func arrayWith(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	rel := cx.ToIntegerOrInfinity(arg(args, 0))
	idx := rel
	if rel < 0 {
		idx = float64(n) + rel
	}
	if idx < 0 || idx >= float64(n) {
		cx.ThrowRangeError("invalid index")
	}
	item := [1]value.Value{arg(args, 1)}
	if a, ok := cx.Quiet().CopyElementsSpliced(o, n, int64(idx), 1, item[:]); ok {
		return value.ObjectValue(a)
	}
	if vals, ok := o.ElementList(); ok && int64(len(vals)) == n {
		if len(vals) >= poll.Interval {
			cx.Poll()
		}
		vals[int(idx)] = arg(args, 1)
		return cx.NewArrayOf(vals)
	}
	if n > value.MaxArrayIndex+1 {
		cx.ThrowRangeError("invalid array length")
	}
	targetIdx := int64(idx)
	val := arg(args, 1)
	if n <= value.MaxInlineObjectValues {
		var small [value.MaxInlineObjectValues]value.Value
		vals := small[:0]
		for i := range n {
			if i == targetIdx {
				vals = append(vals, val)
				continue
			}
			vals = append(vals, getAt(cx, o, i))
		}
		return value.ObjectValue(cx.Quiet().NewArrayCopyOfLength(vals, uint32(n)))
	}
	b := cx.Quiet().NewArrayBuilder(engine.InitialArrayLikeCap(n))
	for i := range n {
		var v value.Value
		if i == targetIdx {
			v = val
		} else {
			v = getAt(cx, o, i)
		}
		if i >= value.MaxValueSliceLen() || !b.Append(v) {
			cx.ThrowRangeError("invalid array length")
		}
	}
	return value.ObjectValue(b.Array(uint32(n)))
}

// relIndex resolves a relative index against a length, clamping to the range from 0 to n.
func relIndex(f float64, n int64) int64 {
	return numconv.ClampRelativeIndex(f, n)
}

// sortValues sorts vals with the comparison function cmp, or as strings when cmp is undefined.
func sortValues(cx *engine.ExecutionContext, vals []value.Value, cmp value.Value) {
	if len(vals) < 2 {
		return
	}
	if cmp.IsUndefined() {
		allStrings := true
		// The bits of lengths are those of all the lengths of the keys in bytes.
		lengths := 0
		for i, v := range vals {
			cx.PollAt(int64(i))
			if v.IsObject() || v.IsSymbol() {
				// Object conversion can run code and symbol conversion throws.
				var pacer poll.Pacer
				mergeSort(cx, vals, func(a, b value.Value) int {
					x, y := cx.ToString(a), cx.ToString(b)
					pacer.Steps(cx, min(len(x), len(y)))
					return wtf8.Compare(cx, x, y)
				})
				return
			}
			allStrings = allStrings && v.IsString()
			if allStrings {
				lengths |= v.StringByteLength()
			}
		}
		if allStrings {
			cmpStrings := func(a, b value.Value) int {
				return value.CompareStrings(cx, a, b)
			}
			if lengths < longSortKey {
				mergeSort(cx, vals, cmpStrings)
			} else {
				mergeSortLong(cx, vals, value.Value.StringByteLength, cmpStrings)
			}
			return
		}
		if int64(len(vals)) > value.ListLimit[keyedValue]() {
			cx.ThrowRangeError("invalid array length")
		}
		keyed := make([]keyedValue, len(vals))
		for i, end := range poll.Ranges(cx, len(vals), poll.Interval) {
			lengths |= keyValues(cx, keyed[i:], vals[i:end])
		}
		poll := cx
		compareKeyed := func(a, b keyedValue) int {
			return wtf8.Compare(poll, a.key, b.key)
		}
		if lengths < longSortKey {
			mergeSort(cx, keyed, compareKeyed)
		} else {
			mergeSortLong(cx, keyed, keyedValue.keyLength, compareKeyed)
		}
		for i := range vals {
			cx.PollAt(int64(i))
			vals[i] = keyed[i].v
		}
		return
	}
	mergeSortValues(cx, vals, func(a, b value.Value) int {
		if cx.ToNumber(cx.Call(cmp.Object(), value.Undefined, a, b)) < 0 {
			return -1
		}
		return 0
	})
}

func mergeSortValues(cx *engine.ExecutionContext, s []value.Value, compare func(a, b value.Value) int) {
	if len(s) <= insertionSortLength {
		insertionSort(s, compare)
		return
	}
	buf := cx.TakeValueScratch(len(s) / 2)[:len(s)/2]
	defer cx.PutValueScratch(buf)
	mergeSortBuf(cx, s, buf, compare)
}

func mergeSort[E any](cx *engine.ExecutionContext, s []E, compare func(a, b E) int) {
	poll.SortRuns(cx, s, sortRunLength, func(run []E) {
		mergeSortRun(cx, run, compare)
	}, compare)
}

// longSortKey is the length in bytes from which the comparisons of a key count as more than one
// step. It is a power of two.
const longSortKey = 1 << 8

// mergeSortLong is mergeSort for elements with long keys, whose lengths in bytes length
// returns.
func mergeSortLong[E any](cx *engine.ExecutionContext, s []E, length func(e E) int, compare func(a, b E) int) {
	var pacer poll.Pacer
	mergeSort(cx, s, func(a, b E) int {
		pacer.Steps(cx, min(length(a), length(b)))
		return compare(a, b)
	})
}

// insertionSortLength is the length up to which mergeSort sorts by insertion.
const insertionSortLength = 12

// mergeSortRun sorts a run s stably in the order of compare, which only needs to tell whether its
// first argument goes before its second. An inconsistent compare leaves s in some order of its elements.
func mergeSortRun[E any](cx *engine.ExecutionContext, s []E, compare func(a, b E) int) {
	if len(s) <= insertionSortLength {
		insertionSort(s, compare)
		return
	}
	mergeSortBuf(cx, s, make([]E, len(s)/2), compare)
}

// mergeSortBuf is mergeSort with buf, which has room for half of s, as scratch.
func mergeSortBuf[E any](cx *engine.ExecutionContext, s, buf []E, compare func(a, b E) int) {
	cx.PollStep()
	if len(s) <= insertionSortLength {
		insertionSort(s, compare)
		return
	}
	mid := len(s) / 2
	mergeSortBuf(cx, s[:mid], buf, compare)
	mergeSortBuf(cx, s[mid:], buf, compare)
	if compare(s[mid], s[mid-1]) >= 0 {
		return
	}
	// Every element of the left half is taken from the copy in buf, and the index i in s that it
	// is written to never passes the index j of the next right element, so no right element is
	// overwritten before it is taken.
	left := buf[:engine.Copy(cx, buf, s[:mid])]
	i, j := 0, mid
	for len(left) > 0 && j < len(s) {
		if compare(s[j], left[0]) < 0 {
			s[i] = s[j]
			j++
		} else {
			s[i] = left[0]
			left = left[1:]
		}
		i++
	}
	engine.Copy(cx, s[i:], left)
}

// insertionSort sorts s stably in the order of compare by binary insertion.
func insertionSort[E any](s []E, compare func(a, b E) int) {
	for i := 1; i < len(s); i++ {
		x := s[i]
		if compare(x, s[i-1]) >= 0 {
			continue
		}
		// Find the first element that x goes before.
		lo, hi := 0, i-1
		for lo < hi {
			m := int(uint(lo+hi) >> 1)
			if compare(x, s[m]) < 0 {
				hi = m
			} else {
				lo = m + 1
			}
		}
		copy(s[lo+1:i+1], s[lo:i])
		s[lo] = x
	}
}

// keyedValue is a value with the string it sorts by.
type keyedValue struct {
	v   value.Value
	key wtf8.String
}

// keyLength returns the length of the key of v in bytes.
func (v keyedValue) keyLength() int {
	return len(v.key)
}

// keyValues sets the elements of keyed to vals with their strings, and returns the bitwise OR of
// the lengths of the strings in bytes.
func keyValues(cx *engine.ExecutionContext, keyed []keyedValue, vals []value.Value) int {
	lengths := 0
	for i, v := range vals {
		cx.PollAt(int64(i))
		key := cx.ToString(v)
		lengths |= len(key)
		keyed[i] = keyedValue{
			v:   v,
			key: key,
		}
	}
	return lengths
}

// Run lengths for polled sorting.
const (
	// sortRunLength is the run length for elements that are slow to compare, such as strings.
	sortRunLength = 1 << 16

	// numberSortRunLength is the run length for numbers.
	numberSortRunLength = 1 << 18
)

// eachLoop is the loop of an iteration method such as forEach, which calls a callback with
// each element, its index and the object.
type eachLoop struct {
	cx        *engine.ExecutionContext
	o         *value.Object
	n         int64
	cb        *value.Object
	thisArg   value.Value
	skipHoles bool

	// i is the index of the element of the last call of next.
	i int64
}

// newEachLoop converts this to an object, reads its length and checks the callback of the
// method name. With skipHoles, the loop skips the indices that are not present.
func newEachLoop(cx *engine.ExecutionContext, this value.Value, args []value.Value, name string, skipHoles bool) eachLoop {
	o := cx.ToObject(this)
	n := cx.LengthOfArrayLike(o)
	return eachLoop{
		cx:        cx,
		o:         o,
		n:         n,
		cb:        callback(cx, args, name),
		thisArg:   arg(args, 1),
		skipHoles: skipHoles,
		i:         -1,
	}
}

func (l *eachLoop) arrayBuilder() value.ArrayBuilder {
	return l.cx.Quiet().NewArrayBuilder(value.ElementCount(value.ObjectValue(l.o)))
}

// next calls the callback with the next element. It returns the element and the result of
// the callback, or false when no element is left.
func (l *eachLoop) next() (v, r value.Value, ok bool) {
	cx, o := l.cx, l.o
	for i := l.i + 1; i < l.n; i++ {
		if l.skipHoles {
			if v, ok = value.Element(o, i); ok {
				cx.PollAt(i)
			} else {
				if i = cx.Quiet().SkipHoles(o, i, l.n); i == l.n {
					break
				}
				if !hasAt(cx, o, i) {
					continue
				}
				v = getAt(cx, o, i)
			}
		} else {
			v = getAt(cx, o, i)
		}
		l.i = i
		return v, cx.Call(l.cb, l.thisArg, v, value.Number(float64(i)), value.ObjectValue(o)), true
	}
	l.i = l.n
	return value.Undefined, value.Undefined, false
}
