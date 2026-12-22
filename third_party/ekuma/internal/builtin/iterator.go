// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"math"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// iterRecord is an Iterator Record without [[Done]].
type iterRecord struct {
	it   value.Value
	next value.Value
}

// stepValue implements IteratorStepValue.
func (r *iterRecord) stepValue(cx *engine.ExecutionContext) (value.Value, bool) {
	return cx.IteratorStepValue(r.it, r.next)
}

// getIteratorDirect implements GetIteratorDirect.
func getIteratorDirect(cx *engine.ExecutionContext, it value.Value) iterRecord {
	return iterRecord{
		it:   it,
		next: cx.GetV(it, cx.Key(value.KeyNext)),
	}
}

// helperBody is the algorithm of an iterator helper object.
type helperBody interface {
	// step returns the next value of the helper, or reports false when the helper is done.
	step(cx *engine.ExecutionContext) (value.Value, bool)

	// close closes the underlying iterators when return is called before the helper is done.
	close(cx *engine.ExecutionContext)
}

type helperState uint8

const (
	helperSuspendedStart helperState = iota
	helperSuspendedYield
	helperExecuting
	helperCompleted
)

// iteratorHelper is the state of an iterator helper object, which behaves like a generator.
type iteratorHelper struct {
	state helperState
	body  helperBody
}

// Release marks the helper completed and drops its body.
func (h *iteratorHelper) Release() {
	h.state = helperCompleted
	h.body = nil
}

// complete detaches the body and returns it for any remaining close calls.
func (h *iteratorHelper) complete() helperBody {
	body := h.body
	h.Release()
	return body
}

// resumeHelper runs a next or return resumption and reports whether the helper yielded.
func resumeHelper(cx *engine.ExecutionContext, h *iteratorHelper, bodyRealm engine.RealmRef, mode engine.ResumeMode) (value.Value, bool) {
	switch h.state {
	case helperExecuting:
		cx.ThrowTypeError("generator is already running")
	case helperCompleted:
		return value.Undefined, false
	case helperSuspendedStart:
		if mode == engine.ResumeReturn {
			// Before the first yield, the return method closes the underlying iterators itself.
			h.complete().close(cx)
			return value.Undefined, false
		}
	}

	if bodyRealm.Is(cx) {
		return h.resumeBody(cx, mode)
	}
	var v value.Value
	var yielded bool
	bodyRealm.Enter(func(bcx *engine.ExecutionContext) {
		v, yielded = h.resumeBody(bcx, mode)
	})
	return v, yielded
}

// resumeBody runs in the helper's creation realm.
func (h *iteratorHelper) resumeBody(cx *engine.ExecutionContext, mode engine.ResumeMode) (v value.Value, yielded bool) {
	h.state = helperExecuting
	defer func() {
		if yielded {
			h.state = helperSuspendedYield
		} else {
			h.complete()
		}
	}()
	if mode == engine.ResumeReturn {
		h.body.close(cx)
		return value.Undefined, false
	}
	return h.body.step(cx)
}

// newIteratorHelper returns a new iterator helper object with body.
func newIteratorHelper(cx *engine.ExecutionContext, body helperBody) value.Value {
	return value.ObjectValue(cx.NewIteratorObject(cx.Intrinsic(value.IntrinsicIteratorHelperPrototype), &iteratorHelper{body: body}))
}

// setIgnoringIteratorPrototype sets the property key of this to v as the setters of
// Iterator.prototype do.
func setIgnoringIteratorPrototype(cx *engine.ExecutionContext, this value.Value, key *value.Object, v value.Value) {
	setterThatIgnoresPrototypeProperties(cx, this, cx.Intrinsic(value.IntrinsicIteratorPrototype), value.NamedKey(key), v, "Iterator.prototype setter")
}

var (
	nativeIteratorConstructor       = engine.RegisterNative(iteratorConstructor)
	nativeIteratorConstructorGetter = engine.RegisterNative(iteratorConstructorGetter)
	nativeIteratorConstructorSetter = engine.RegisterNative(iteratorConstructorSetter)
	nativeIteratorToStringTagGetter = engine.RegisterNative(iteratorToStringTagGetter)
	nativeIteratorToStringTagSetter = engine.RegisterNative(iteratorToStringTagSetter)
	nativeIteratorDispose           = engine.RegisterNative(iteratorDispose)
	nativeIteratorHelperReturn      = engine.RegisterNative(iteratorHelperReturn)
)

// initIteratorHelpers defines Iterator and the iterator helpers.
func initIteratorHelpers(cx *engine.ExecutionContext) {
	proto := cx.Intrinsic(value.IntrinsicIteratorPrototype)
	ctor := cx.NewNativeConstructor("Iterator", 0, nativeIteratorConstructor)
	cx.SetIntrinsic(value.IntrinsicIterator, ctor)
	cx.DefineConstructorPrototype(ctor, value.IntrinsicIteratorPrototype)
	cx.FillBuiltinGlobal("Iterator", value.ObjectValue(ctor))

	// The properties that Iterator.prototype had in earlier editions are accessors whose setters
	// ignore the prototype.
	cx.DefineAccessor(proto, cx.Key(value.KeyConstructor),
		cx.NewNative("get constructor", 0, nativeIteratorConstructorGetter),
		cx.NewNative("set constructor", 1, nativeIteratorConstructorSetter),
		value.FlagConfigurable)
	tag := cx.SharedString("Iterator")
	cx.DefineAccessor(proto, cx.WellKnownSymbol(value.SymbolToStringTag),
		cx.NewNativeWithState("get [Symbol.toStringTag]", 0, nativeIteratorToStringTagGetter, &tag),
		cx.NewNative("set [Symbol.toStringTag]", 1, nativeIteratorToStringTagSetter),
		value.FlagConfigurable)

	symMethod(cx, proto, cx.WellKnownSymbol(value.SymbolDispose), "[Symbol.dispose]", 0, nativeIteratorDispose)

	helperProto := cx.NewObject(proto)
	cx.SetIntrinsic(value.IntrinsicIteratorHelperPrototype, helperProto)
	method(cx, helperProto, "next", 0, nativeIteratorHelperNext)
	method(cx, helperProto, "return", 0, nativeIteratorHelperReturn)
	cx.Define(helperProto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Iterator Helper"), value.FlagConfigurable)

	initIteratorFrom(cx, ctor)
	initIteratorConcat(cx, ctor)
	initIteratorZip(cx, ctor)
	initLazyIteratorMethods(cx)
	initEagerIteratorMethods(cx)
}

func iteratorConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil || nt == cx.Intrinsic(value.IntrinsicIterator) {
		cx.ThrowTypeError("Iterator cannot be constructed directly")
	}
	return value.ObjectValue(cx.NewInstance(cx.GetPrototypeFromConstructor(nt, value.IntrinsicIteratorPrototype)))
}

func iteratorConstructorGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return cx.IntrinsicValue(value.IntrinsicIterator)
}

func iteratorConstructorSetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	setIgnoringIteratorPrototype(cx, this, cx.Key(value.KeyConstructor), arg(args, 0))
	return value.Undefined
}

func iteratorToStringTagGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return *cx.ActiveNativeState().(*value.Value)
}

func iteratorToStringTagSetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	setIgnoringIteratorPrototype(cx, this, cx.WellKnownSymbol(value.SymbolToStringTag), arg(args, 0))
	return value.Undefined
}

func iteratorDispose(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if m := cx.GetMethod(this, cx.Key(value.KeyReturn)); m != nil {
		cx.Call(m, this)
	}
	return value.Undefined
}

// nativeIteratorHelperNext is %IteratorHelperPrototype%.next.
var nativeIteratorHelperNext = engine.RegisterIteratorNext(
	engine.IteratorClosureRealm,
	"Iterator Helper.prototype.next requires that 'this' be an Iterator Helper",
	iteratorHelperStep,
)

func iteratorHelperStep(cx *engine.ExecutionContext, this value.Value, h *iteratorHelper) (value.Value, bool) {
	_, bodyRealm := engine.IteratorStateAndRealm(this)
	return resumeHelper(cx, h, bodyRealm, engine.ResumeNext)
}

func iteratorHelperReturn(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	state, bodyRealm := engine.IteratorStateAndRealm(this)
	h, _ := state.(*iteratorHelper)
	if h == nil {
		cx.ThrowTypeError("Iterator Helper.prototype.return requires that 'this' be an Iterator Helper")
	}
	resumeHelper(cx, h, bodyRealm, engine.ResumeReturn)
	return cx.CreateIterResultObject(value.Undefined, true)
}

// wrappedIterator is the state of an object that Iterator.from wraps an iterator in.
type wrappedIterator struct {
	iterRecord
}

func requireWrappedIterator(cx *engine.ExecutionContext, w *wrappedIterator, what string) {
	if w == nil {
		throwNotWrappedIterator(cx, what)
	}
}

func throwNotWrappedIterator(cx *engine.ExecutionContext, what string) {
	cx.ThrowTypeError("%WrapForValidIteratorPrototype%." + what + " called on an incompatible receiver")
}

var (
	nativeWrappedIteratorNext   = engine.RegisterNative(wrappedIteratorNext)
	nativeWrappedIteratorReturn = engine.RegisterNative(wrappedIteratorReturn)
	nativeIteratorFrom          = engine.RegisterNative(iteratorFrom)
)

func initIteratorFrom(cx *engine.ExecutionContext, ctor *value.Object) {
	wrapProto := cx.NewObject(cx.Intrinsic(value.IntrinsicIteratorPrototype))
	cx.SetIntrinsic(value.IntrinsicWrapForValidIteratorPrototype, wrapProto)
	method(cx, wrapProto, "next", 0, nativeWrappedIteratorNext)
	method(cx, wrapProto, "return", 0, nativeWrappedIteratorReturn)
	method(cx, ctor, "from", 1, nativeIteratorFrom)
}

func wrappedIteratorNext(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	w, _ := value.IteratorState(this).(*wrappedIterator)
	requireWrappedIterator(cx, w, "next")
	return cx.CallValue(w.next, w.it)
}

func wrappedIteratorReturn(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	w, _ := value.IteratorState(this).(*wrappedIterator)
	requireWrappedIterator(cx, w, "return")
	m := cx.GetMethod(w.it, cx.Key(value.KeyReturn))
	if m == nil {
		return cx.CreateIterResultObject(value.Undefined, true)
	}
	return cx.Call(m, w.it)
}

func iteratorFrom(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	var r iterRecord
	r.it, r.next = cx.GetIteratorFlattenable(arg(args, 0), true)
	if cx.OrdinaryHasInstance(value.ObjectValue(cx.Intrinsic(value.IntrinsicIterator)), r.it) {
		return r.it
	}
	return value.ObjectValue(cx.NewIteratorObject(cx.Intrinsic(value.IntrinsicWrapForValidIteratorPrototype), &wrappedIterator{iterRecord: r}))
}

// concatHelper is the helper that Iterator.concat returns.
type concatHelper struct {
	// Store inputs in reverse order so popping preserves the backing capacity.
	inputs []concatInput
	inner  iterRecord
}

type concatInput struct {
	iterable value.Value
	method   *value.Object
}

func (h *concatHelper) step(cx *engine.ExecutionContext) (value.Value, bool) {
	for {
		if !h.inner.it.IsUndefined() {
			if v, ok := h.inner.stepValue(cx); ok {
				return v, true
			}
			h.inner = iterRecord{}
		}
		if len(h.inputs) == 0 {
			return value.Undefined, false
		}
		last := len(h.inputs) - 1
		input := h.inputs[last]
		h.inputs[last] = concatInput{}
		h.inputs = poll.ShrinkSlice(cx, h.inputs[:last], 64)
		h.inner.it, h.inner.next = cx.GetIteratorFromMethod(input.iterable, input.method)
	}
}

func (h *concatHelper) close(cx *engine.ExecutionContext) {
	if !h.inner.it.IsUndefined() {
		cx.IteratorClose(h.inner.it)
	}
}

var nativeIteratorConcat = engine.RegisterNative(iteratorConcat)

func initIteratorConcat(cx *engine.ExecutionContext, ctor *value.Object) {
	method(cx, ctor, "concat", 0, nativeIteratorConcat)
}

func iteratorConcat(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	h := &concatHelper{
		inputs: poll.MakeSlice[concatInput](cx, len(args)),
	}
	for i, item := range args {
		cx.PollStep()
		if !item.IsObject() {
			cx.ThrowTypeError(cx.DisplayString(item) + " is not an object")
		}
		m := cx.GetMethod(item, cx.WellKnownSymbol(value.SymbolIterator))
		if m == nil {
			cx.ThrowTypeError(cx.DisplayString(item) + " is not iterable")
		}
		h.inputs[len(args)-1-i] = concatInput{
			iterable: item,
			method:   m,
		}
	}
	return newIteratorHelper(cx, h)
}

type zipMode uint8

const (
	zipShortest zipMode = iota
	zipLongest
	zipStrict
)

// zipHelper is the helper that Iterator.zip and Iterator.zipKeyed return. It implements IteratorZip.
type zipHelper struct {
	// open and next hold the iterators and their next methods in input order.
	// A finished iterator has undefined entries in both slices.
	open    []value.Value
	next    []value.Value
	mode    zipMode
	padding []value.Value

	// keys are the property keys of the results of Iterator.zipKeyed. The results of Iterator.zip
	// are arrays when keys is nil.
	keys []value.PropKey
}

func (h *zipHelper) step(cx *engine.ExecutionContext) (value.Value, bool) {
	var results []value.Value
	cx.IfAbruptCloseIterators(h.open, func() {
		results = h.nextRow(cx)
	})
	if results == nil {
		h.close(cx)
		return value.Undefined, false
	}
	if h.keys == nil {
		return cx.NewArrayOf(results), true
	}
	o := cx.NewObject(nil)
	for i, key := range h.keys {
		cx.PollStep()
		cx.CreateDataPropertyOrThrow(o, key, results[i])
	}
	return value.ObjectValue(o), true
}

// nextRow returns the next row, or nil when iteration is done.
func (h *zipHelper) nextRow(cx *engine.ExecutionContext) []value.Value {
	results := engine.MakeValues(cx, int64(len(h.open)))
	var yielded bool
	for i, it := range h.open {
		cx.PollAt(int64(i))
		if it.IsUndefined() {
			results[i] = h.padding[i]
			continue
		}
		v, ok := h.stepInput(cx, i, true)
		if ok {
			results[i] = v
			yielded = true
			continue
		}
		switch h.mode {
		case zipShortest:
			return nil
		case zipStrict:
			if i == 0 && h.remainingDone(cx) {
				return nil
			}
			cx.ThrowTypeError("Iterator.zip: an iterator finished before the others in strict mode")
		}
		results[i] = h.padding[i]
	}
	if !yielded {
		return nil
	}
	return results
}

// stepInput releases a finished or throwing input before the other inputs can be closed.
func (h *zipHelper) stepInput(cx *engine.ExecutionContext, i int, readValue bool) (v value.Value, yielded bool) {
	defer func() {
		if !yielded {
			h.open[i], h.next[i] = value.Undefined, value.Undefined
		}
	}()
	if readValue {
		return cx.IteratorStepValue(h.open[i], h.next[i])
	}
	return value.Undefined, cx.IteratorStep(h.open[i], h.next[i])
}

// remainingDone checks the remaining iterators when the first finishes in strict mode.
func (h *zipHelper) remainingDone(cx *engine.ExecutionContext) bool {
	for i := 1; i < len(h.open); i++ {
		if _, ok := h.stepInput(cx, i, false); ok {
			return false
		}
	}
	return true
}

func (h *zipHelper) close(cx *engine.ExecutionContext) {
	cx.IteratorCloseAll(h.open)
}

func newZipHelper(cx *engine.ExecutionContext, open, next []value.Value, mode zipMode) *zipHelper {
	h := &zipHelper{
		open: open,
		next: next,
		mode: mode,
	}
	if mode == zipLongest {
		h.padding = engine.MakeValues(cx, int64(len(open)))
	}
	return h
}

// zipOptions reads the options of Iterator.zip and Iterator.zipKeyed and returns the mode and
// the padding option.
func zipOptions(cx *engine.ExecutionContext, iterables, opts value.Value) (zipMode, value.Value) {
	if !iterables.IsObject() {
		cx.ThrowTypeError(cx.DisplayString(iterables) + " is not an object")
	}
	// GetOptionsObject.
	if opts.IsUndefined() {
		return zipShortest, value.Undefined
	}
	if !opts.IsObject() {
		cx.ThrowTypeError("the options must be an object")
	}
	mode := zipShortest
	switch m := cx.GetV(opts, cx.Key(value.KeyMode)); {
	case m.IsUndefined():
	case m.IsString() && m.String() == "shortest":
	case m.IsString() && m.String() == "longest":
		mode = zipLongest
	case m.IsString() && m.String() == "strict":
		mode = zipStrict
	default:
		cx.ThrowTypeError("the mode must be \"shortest\", \"longest\" or \"strict\"")
	}
	pad := value.Undefined
	if mode == zipLongest {
		pad = cx.GetV(opts, cx.Key(value.KeyPadding))
		if !pad.IsUndefined() && !pad.IsObject() {
			cx.ThrowTypeError("the padding must be an object")
		}
	}
	return mode, pad
}

var (
	nativeIteratorZip      = engine.RegisterNative(iteratorZip)
	nativeIteratorZipKeyed = engine.RegisterNative(iteratorZipKeyed)
)

func initIteratorZip(cx *engine.ExecutionContext, ctor *value.Object) {
	method(cx, ctor, "zip", 1, nativeIteratorZip)
	method(cx, ctor, "zipKeyed", 1, nativeIteratorZipKeyed)
}

// appendZipIterator closes the new iterator on overflow. The caller closes the earlier ones.
func appendZipIterator(cx *engine.ExecutionContext, open, next []value.Value, v value.Value) ([]value.Value, []value.Value) {
	it, method := cx.GetIteratorFlattenable(v, false)
	open, ok := value.AppendValue(cx, open, it)
	if !ok {
		closeAndThrowRangeError(cx, it, "invalid array length")
	}
	// next has at most as many entries as open.
	return open, cx.AppendListValue(next, method)
}

func iteratorZip(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	iterables := arg(args, 0)
	mode, pad := zipOptions(cx, iterables, arg(args, 1))
	input, inputNext := cx.GetIterator(iterables)
	open := []value.Value{input}
	var next []value.Value
	for {
		var v value.Value
		var ok bool
		cx.IfAbruptCloseIterators(open[1:], func() {
			v, ok = cx.IteratorStepValue(input, inputNext)
		})
		if !ok {
			break
		}
		cx.IfAbruptCloseIterators(open, func() {
			open, next = appendZipIterator(cx, open, next, v)
		})
	}
	open[0] = value.Undefined
	h := newZipHelper(cx, open[1:], next, mode)
	if mode == zipLongest && !pad.IsUndefined() {
		var padIt, padNext value.Value
		cx.IfAbruptCloseIterators(h.open, func() {
			padIt, padNext = cx.GetIterator(pad)
		})
		using := true
		for i := range h.padding {
			var v value.Value
			cx.IfAbruptCloseIterators(h.open, func() {
				v, using = cx.IteratorStepValue(padIt, padNext)
			})
			if !using {
				break
			}
			h.padding[i] = v
		}
		if using {
			cx.IfAbruptCloseIterators(h.open, func() {
				cx.IteratorClose(padIt)
			})
		}
	}
	return newIteratorHelper(cx, h)
}

func iteratorZipKeyed(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	iterables := arg(args, 0)
	mode, pad := zipOptions(cx, iterables, arg(args, 1))
	o := iterables.Object()
	var open, next []value.Value
	var keys []value.PropKey
	for _, key := range cx.OwnKeys(o) {
		cx.PollStep()
		cx.IfAbruptCloseIterators(open, func() {
			d, ok := cx.GetOwnProperty(o, key)
			if !ok || !d.Enumerable() {
				return
			}
			v := cx.Get(o, key)
			if v.IsUndefined() {
				return
			}
			open, next = appendZipIterator(cx, open, next, v)
			keys = append(keys, key)
		})
	}
	h := newZipHelper(cx, open, next, mode)
	h.keys = keys
	if keys == nil {
		h.keys = []value.PropKey{}
	}
	if mode == zipLongest && !pad.IsUndefined() {
		p := pad.Object()
		for i, key := range keys {
			cx.PollStep()
			cx.IfAbruptCloseIterators(h.open, func() {
				h.padding[i] = cx.Get(p, key)
			})
		}
	}
	return newIteratorHelper(cx, h)
}

// receiver returns this as the iterator of an Iterator.prototype method.
func receiver(cx *engine.ExecutionContext, this value.Value, name string) value.Value {
	if !this.IsObject() {
		cx.ThrowTypeError("Iterator.prototype." + name + " called on non-object")
	}
	return this
}

// closeAndThrowTypeError closes the iterator it and throws a TypeError, as the methods
// of Iterator.prototype do for an invalid argument.
func closeAndThrowTypeError(cx *engine.ExecutionContext, it value.Value, msg string) {
	cx.IfAbruptCloseIterator(it, func() {
		cx.ThrowTypeError(msg)
	})
}

// closeAndThrowRangeError is closeAndThrowTypeError for a RangeError.
func closeAndThrowRangeError(cx *engine.ExecutionContext, it value.Value, msg string) {
	cx.IfAbruptCloseIterator(it, func() {
		cx.ThrowRangeError(msg)
	})
}

// callableArg returns the function argument of an Iterator.prototype method, closing it and throwing
// a TypeError when f is not callable.
func callableArg(cx *engine.ExecutionContext, it, f value.Value) *value.Object {
	if !f.IsCallable() {
		closeAndThrowTypeError(cx, it, cx.DisplayString(f)+" is not a function")
	}
	return f.Object()
}

// limitArg converts the limit argument of take and drop, closing it when the argument is invalid.
func limitArg(cx *engine.ExecutionContext, it, limit value.Value) float64 {
	var n float64
	cx.IfAbruptCloseIterator(it, func() {
		n = cx.ToNumber(limit)
	})
	if n != n {
		closeAndThrowRangeError(cx, it, cx.DisplayString(limit)+" must be a number")
	}
	n = numconv.ToIntegerOrInfinity(n)
	if n < 0 || (n > numconv.MaxSafeInteger && !math.IsInf(n, 1)) {
		closeAndThrowRangeError(cx, it, cx.DisplayString(limit)+" must be between 0 and 2^53 - 1")
	}
	return n
}

// sizeArg checks the size argument of chunks and windows, closing it when the argument is invalid.
func sizeArg(cx *engine.ExecutionContext, it, size value.Value) uint32 {
	if !size.IsNumber() || size.Number() != math.Trunc(size.Number()) || math.IsInf(size.Number(), 0) {
		closeAndThrowTypeError(cx, it, cx.DisplayString(size)+" must be an integer")
	}
	n := size.Number()
	if n < 1 || n > math.MaxUint32 {
		closeAndThrowRangeError(cx, it, cx.DisplayString(size)+" must be between 1 and 2^32 - 1")
	}
	return uint32(n)
}

type mapHelper struct {
	src     iterRecord
	f       *value.Object
	counter float64
}

func (h *mapHelper) step(cx *engine.ExecutionContext) (value.Value, bool) {
	v, ok := h.src.stepValue(cx)
	if !ok {
		return value.Undefined, false
	}
	var r value.Value
	cx.IfAbruptCloseIterator(h.src.it, func() {
		r = cx.Call(h.f, value.Undefined, v, value.Number(h.counter))
	})
	h.counter++
	return r, true
}

func (h *mapHelper) close(cx *engine.ExecutionContext) {
	cx.IteratorClose(h.src.it)
}

type filterHelper struct {
	src     iterRecord
	f       *value.Object
	counter float64
}

func (h *filterHelper) step(cx *engine.ExecutionContext) (value.Value, bool) {
	for {
		v, ok := h.src.stepValue(cx)
		if !ok {
			return value.Undefined, false
		}
		var selected bool
		cx.IfAbruptCloseIterator(h.src.it, func() {
			selected = value.ToBoolean(cx.Call(h.f, value.Undefined, v, value.Number(h.counter)))
		})
		h.counter++
		if selected {
			return v, true
		}
	}
}

func (h *filterHelper) close(cx *engine.ExecutionContext) {
	cx.IteratorClose(h.src.it)
}

type takeHelper struct {
	src       iterRecord
	remaining float64
}

func (h *takeHelper) step(cx *engine.ExecutionContext) (value.Value, bool) {
	if h.remaining == 0 {
		cx.IteratorClose(h.src.it)
		return value.Undefined, false
	}
	if !math.IsInf(h.remaining, 1) {
		h.remaining--
	}
	return h.src.stepValue(cx)
}

func (h *takeHelper) close(cx *engine.ExecutionContext) {
	cx.IteratorClose(h.src.it)
}

type dropHelper struct {
	src       iterRecord
	remaining float64
}

func (h *dropHelper) step(cx *engine.ExecutionContext) (value.Value, bool) {
	for h.remaining > 0 {
		if !math.IsInf(h.remaining, 1) {
			h.remaining--
		}
		if !cx.IteratorStep(h.src.it, h.src.next) {
			return value.Undefined, false
		}
	}
	return h.src.stepValue(cx)
}

func (h *dropHelper) close(cx *engine.ExecutionContext) {
	cx.IteratorClose(h.src.it)
}

type flatMapHelper struct {
	src     iterRecord
	f       *value.Object
	counter float64
	inner   iterRecord
}

func (h *flatMapHelper) step(cx *engine.ExecutionContext) (value.Value, bool) {
	for {
		if !h.inner.it.IsUndefined() {
			var v value.Value
			var ok bool
			cx.IfAbruptCloseIterator(h.src.it, func() {
				v, ok = h.inner.stepValue(cx)
			})
			if ok {
				return v, true
			}
			h.inner = iterRecord{}
		}
		v, ok := h.src.stepValue(cx)
		if !ok {
			return value.Undefined, false
		}
		cx.IfAbruptCloseIterator(h.src.it, func() {
			mapped := cx.Call(h.f, value.Undefined, v, value.Number(h.counter))
			h.inner.it, h.inner.next = cx.GetIteratorFlattenable(mapped, false)
		})
		h.counter++
	}
}

func (h *flatMapHelper) close(cx *engine.ExecutionContext) {
	if !h.inner.it.IsUndefined() {
		cx.IfAbruptCloseIterator(h.src.it, func() {
			cx.IteratorClose(h.inner.it)
		})
	}
	cx.IteratorClose(h.src.it)
}

// chunksHelper is the helper that chunks and windows return.
type chunksHelper struct {
	src     iterRecord
	size    uint32
	windows bool
	// allowPartial is set for windows when undersized is "allow-partial".
	allowPartial bool
	buf          []value.Value
	head         int
}

func (h *chunksHelper) step(cx *engine.ExecutionContext) (value.Value, bool) {
	if h.src.it.IsUndefined() {
		return value.Undefined, false
	}
	for {
		v, ok := h.src.stepValue(cx)
		if !ok {
			h.src = iterRecord{}
			buf := h.buf
			h.buf = nil
			h.head = 0
			if len(buf) == 0 || (h.windows && (!h.allowPartial || uint32(len(buf)) == h.size)) {
				return value.Undefined, false
			}
			return cx.NewArrayOf(buf), true
		}
		if !h.windows {
			var appended bool
			h.buf, appended = value.AppendValue(cx, h.buf, v)
			if !appended {
				it := h.src.it
				h.src = iterRecord{}
				h.buf = nil
				closeAndThrowRangeError(cx, it, "invalid array length")
			}
			if uint32(len(h.buf)) == h.size {
				buf := h.buf
				h.buf = nil
				return cx.NewArrayOf(buf), true
			}
			continue
		}
		if uint32(len(h.buf)) == h.size {
			h.buf[h.head] = v
			h.head++
			if h.head == len(h.buf) {
				h.head = 0
			}
		} else {
			var appended bool
			h.buf, appended = value.AppendValue(cx, h.buf, v)
			if !appended {
				it := h.src.it
				h.src = iterRecord{}
				h.buf = nil
				h.head = 0
				closeAndThrowRangeError(cx, it, "invalid array length")
			}
		}
		if uint32(len(h.buf)) == h.size {
			clone := engine.MakeValues(cx, int64(len(h.buf)))
			if h.head == 0 {
				engine.Copy(cx, clone, h.buf)
			} else {
				tail := len(h.buf) - h.head
				engine.Copy(cx, clone[:tail], h.buf[h.head:])
				engine.Copy(cx, clone[tail:], h.buf[:h.head])
			}
			h.buf[h.head] = value.Undefined
			return cx.NewArrayOf(clone), true
		}
	}
}

func (h *chunksHelper) close(cx *engine.ExecutionContext) {
	if !h.src.it.IsUndefined() {
		cx.IteratorClose(h.src.it)
	}
}

var (
	nativeIteratorMap     = engine.RegisterNative(iteratorMap)
	nativeIteratorFilter  = engine.RegisterNative(iteratorFilter)
	nativeIteratorTake    = engine.RegisterNative(iteratorTake)
	nativeIteratorDrop    = engine.RegisterNative(iteratorDrop)
	nativeIteratorFlatMap = engine.RegisterNative(iteratorFlatMap)
	nativeIteratorChunks  = engine.RegisterNative(iteratorChunks)
	nativeIteratorWindows = engine.RegisterNative(iteratorWindows)
)

// initLazyIteratorMethods defines the methods of Iterator.prototype that return iterator helpers.
func initLazyIteratorMethods(cx *engine.ExecutionContext) {
	proto := cx.Intrinsic(value.IntrinsicIteratorPrototype)
	method(cx, proto, "map", 1, nativeIteratorMap)
	method(cx, proto, "filter", 1, nativeIteratorFilter)
	method(cx, proto, "take", 1, nativeIteratorTake)
	method(cx, proto, "drop", 1, nativeIteratorDrop)
	method(cx, proto, "flatMap", 1, nativeIteratorFlatMap)
	method(cx, proto, "chunks", 1, nativeIteratorChunks)
	method(cx, proto, "windows", 1, nativeIteratorWindows)
}

func iteratorMap(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "map")
	f := callableArg(cx, it, arg(args, 0))
	return newIteratorHelper(cx, &mapHelper{
		src: getIteratorDirect(cx, it),
		f:   f,
	})
}

func iteratorFilter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "filter")
	f := callableArg(cx, it, arg(args, 0))
	return newIteratorHelper(cx, &filterHelper{
		src: getIteratorDirect(cx, it),
		f:   f,
	})
}

func iteratorTake(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "take")
	n := limitArg(cx, it, arg(args, 0))
	return newIteratorHelper(cx, &takeHelper{
		src:       getIteratorDirect(cx, it),
		remaining: n,
	})
}

func iteratorDrop(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "drop")
	n := limitArg(cx, it, arg(args, 0))
	return newIteratorHelper(cx, &dropHelper{
		src:       getIteratorDirect(cx, it),
		remaining: n,
	})
}

func iteratorFlatMap(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "flatMap")
	f := callableArg(cx, it, arg(args, 0))
	return newIteratorHelper(cx, &flatMapHelper{
		src: getIteratorDirect(cx, it),
		f:   f,
	})
}

func iteratorChunks(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "chunks")
	size := sizeArg(cx, it, arg(args, 0))
	return newIteratorHelper(cx, &chunksHelper{
		src:  getIteratorDirect(cx, it),
		size: size,
	})
}

func iteratorWindows(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "windows")
	size := sizeArg(cx, it, arg(args, 0))
	allowPartial := false
	switch u := arg(args, 1); {
	case u.IsUndefined():
	case u.IsString() && u.String() == "only-full":
	case u.IsString() && u.String() == "allow-partial":
		allowPartial = true
	default:
		closeAndThrowTypeError(cx, it, "undersized must be \"only-full\" or \"allow-partial\"")
	}
	return newIteratorHelper(cx, &chunksHelper{
		src:          getIteratorDirect(cx, it),
		size:         size,
		windows:      true,
		allowPartial: allowPartial,
	})
}

// searchIterator stops at the first value for which the predicate's truth value equals want.
// It returns that value and true, or undefined and false if the iterator is exhausted.
func searchIterator(cx *engine.ExecutionContext, this value.Value, args []value.Value, name string, want bool) (value.Value, bool) {
	it := receiver(cx, this, name)
	f := callableArg(cx, it, arg(args, 0))
	r := getIteratorDirect(cx, it)
	counter := 0.0
	found := false
	result := value.Undefined
	cx.IterateRecord(r.it, r.next, func(v value.Value) bool {
		if value.ToBoolean(cx.Call(f, value.Undefined, v, value.Number(counter))) == want {
			found = true
			result = v
			return false
		}
		counter++
		return true
	})
	return result, found
}

var (
	nativeIteratorReduce   = engine.RegisterNative(iteratorReduce)
	nativeIteratorToArray  = engine.RegisterNative(iteratorToArray)
	nativeIteratorForEach  = engine.RegisterNative(iteratorForEach)
	nativeIteratorSome     = engine.RegisterNative(iteratorSome)
	nativeIteratorEvery    = engine.RegisterNative(iteratorEvery)
	nativeIteratorFind     = engine.RegisterNative(iteratorFind)
	nativeIteratorIncludes = engine.RegisterNative(iteratorIncludes)
	nativeIteratorJoin     = engine.RegisterNative(iteratorJoin)
)

// initEagerIteratorMethods defines the methods of Iterator.prototype that consume the iterator.
func initEagerIteratorMethods(cx *engine.ExecutionContext) {
	proto := cx.Intrinsic(value.IntrinsicIteratorPrototype)
	method(cx, proto, "reduce", 1, nativeIteratorReduce)
	method(cx, proto, "toArray", 0, nativeIteratorToArray)
	method(cx, proto, "forEach", 1, nativeIteratorForEach)
	method(cx, proto, "some", 1, nativeIteratorSome)
	method(cx, proto, "every", 1, nativeIteratorEvery)
	method(cx, proto, "find", 1, nativeIteratorFind)
	method(cx, proto, "includes", 1, nativeIteratorIncludes)
	method(cx, proto, "join", 1, nativeIteratorJoin)
}

func iteratorReduce(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "reduce")
	f := callableArg(cx, it, arg(args, 0))
	r := getIteratorDirect(cx, it)
	var acc value.Value
	counter := 0.0
	if len(args) < 2 {
		v, ok := cx.IteratorStepValue(r.it, r.next)
		if !ok {
			cx.ThrowTypeError("reduce of empty iterator with no initial value")
		}
		acc = v
		counter = 1
	} else {
		acc = args[1]
	}
	cx.IterateRecord(r.it, r.next, func(v value.Value) bool {
		acc = cx.Call(f, value.Undefined, acc, v, value.Number(counter))
		counter++
		return true
	})
	return acc
}

func iteratorToArray(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "toArray")
	r := getIteratorDirect(cx, it)
	b := cx.Quiet().NewArrayBuilder(8)
	var a *value.Object
	var count int64
	for {
		v, ok := cx.IteratorStepValue(r.it, r.next)
		if !ok {
			if a == nil {
				return value.ObjectValue(b.Array(uint32(count)))
			}
			return value.ObjectValue(a)
		}
		if a == nil && count <= value.MaxArrayIndex {
			if !b.Append(v) {
				closeAndThrowRangeError(cx, r.it, "invalid array length")
			}
		} else {
			if a == nil {
				a = b.Array(uint32(count))
			}
			cx.CreateDataPropertyOrThrow(a, bigKey(cx, count), v)
		}
		count++
	}
}

func iteratorForEach(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "forEach")
	f := callableArg(cx, it, arg(args, 0))
	r := getIteratorDirect(cx, it)
	counter := 0.0
	cx.IterateRecord(r.it, r.next, func(v value.Value) bool {
		cx.Call(f, value.Undefined, v, value.Number(counter))
		counter++
		return true
	})
	return value.Undefined
}

func iteratorSome(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	_, found := searchIterator(cx, this, args, "some", true)
	return value.Bool(found)
}

func iteratorEvery(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	_, found := searchIterator(cx, this, args, "every", false)
	return value.Bool(!found)
}

func iteratorFind(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	v, _ := searchIterator(cx, this, args, "find", true)
	return v
}

func iteratorIncludes(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "includes")
	target := arg(args, 0)
	toSkip := 0.0
	if s := arg(args, 1); !s.IsUndefined() {
		if !s.IsNumber() {
			closeAndThrowTypeError(cx, it, cx.DisplayString(s)+" must be an integer")
		}
		n := s.Number()
		if n != math.Trunc(n) && !math.IsInf(n, 0) {
			closeAndThrowTypeError(cx, it, cx.DisplayString(s)+" must be an integer")
		}
		if n < 0 || (!math.IsInf(n, 1) && n > numconv.MaxSafeInteger) {
			closeAndThrowRangeError(cx, it, cx.DisplayString(s)+" must be between 0 and 2^53 - 1")
		}
		toSkip = n
	}
	r := getIteratorDirect(cx, it)
	skipped := 0.0
	var budget value.ComparisonBudget
	var pace poll.Pacer
	found := false
	for {
		v, ok := cx.IteratorStepValue(r.it, r.next)
		if !ok {
			return value.False
		}
		pace.Step(cx)
		if skipped < toSkip {
			skipped++
			continue
		}
		if budget.SameValueZero(cx, v, target) {
			found = true
			break
		}
	}
	cx.IteratorClose(r.it)
	return value.Bool(found)
}

func iteratorJoin(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	it := receiver(cx, this, "join")
	sep := wtf8.String(",")
	if s := arg(args, 0); !s.IsUndefined() {
		cx.IfAbruptCloseIterator(it, func() {
			sep = cx.ToString(s)
		})
	}
	r := getIteratorDirect(cx, it)
	sb := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
	first := true
	for {
		cx.PollStep()
		v, ok := cx.IteratorStepValue(r.it, r.next)
		if !ok {
			return cx.NewBuilderString(&sb.Builder)
		}
		// The value is converted before the result grows, so the string length limit throws only
		// after the steps of the specification for the value.
		var s wtf8.String
		if !v.IsNullish() {
			cx.IfAbruptCloseIterator(it, func() {
				s = cx.ToString(v)
			})
		}
		if (!first && !sb.TryWriteString(cx, sep)) || !sb.TryWriteString(cx, s) {
			closeAndThrowRangeError(cx, it, "invalid string length")
		}
		first = false
	}
}
