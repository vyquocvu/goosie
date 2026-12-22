// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

const (
	nativeFuncSourcePrefix wtf8.String = "function "
	nativeFuncSourceSuffix wtf8.String = "() { [native code] }"
	nativeFuncSourceTail   wtf8.String = " }"
)

func nativeFunctionSourceName(cx *ExecutionContext, fn *heap.Function) wtf8.String {
	name := fn.NativeName()
	if code := fn.Code(); code != nil {
		name = code.Name()
	}
	// The name is a PropertyName after at most one accessor word, and is left out when it is not.
	n := string(name)
	if rest, ok := strings.CutPrefix(n, "get "); ok {
		n = rest
	} else if rest, ok := strings.CutPrefix(n, "set "); ok {
		n = rest
	}
	if !parser.IsPropertyName(cx, wtf8.String(n)) {
		return ""
	}
	return name
}

// FunctionSourceText returns the result of Function.prototype.toString for f and its backing byte length.
func FunctionSourceText(cx *ExecutionContext, f *heap.Object) (wtf8.String, int) {
	return functionSourceTextLimited(cx, f, limits.MaxStringLength)
}

func functionSourceTextLimited(cx *ExecutionContext, f *heap.Object, limit int) (wtf8.String, int) {
	fn := heap.ObjectFn(f)
	if code := fn.Code(); code != nil && code.Source != "" {
		parentLen := code.SourceBackingLen
		if code.Lines != nil {
			parentLen = max(parentLen, code.Lines.SourceLen())
		}
		if limits.ShouldDetach(len(code.Source), parentLen) {
			return wtf8.Clone(cx, code.Source), len(code.Source)
		}
		return code.Source, max(parentLen, len(code.Source))
	}
	name := nativeFunctionSourceName(cx, fn)
	if len(name) > limit-len(nativeFuncSourcePrefix)-len(nativeFuncSourceSuffix) {
		cx.ThrowRangeError("invalid string length")
	}
	var b wtf8.LimitedBuilder
	b.Limit = limit
	if !b.TryWriteString(cx, nativeFuncSourcePrefix) ||
		!b.TryWriteString(cx, name) ||
		!b.TryWriteString(cx, nativeFuncSourceSuffix) {
		cx.ThrowRangeError("invalid string length")
	}
	return b.String(), b.Len()
}

func functionDescription(cx *ExecutionContext, f *heap.Object) wtf8.String {
	fn := heap.ObjectFn(f)
	if code := fn.Code(); code != nil && code.Source != "" {
		raw := code.Source
		if len(raw) <= 128 {
			return wtf8.Clone(cx, raw)
		}
		if p128 := wtf8.Seek(raw, wtf8.Pos{}, 128); p128.Byte == len(raw) && !p128.Low {
			return wtf8.Clone(cx, raw)
		}
		p111 := wtf8.Seek(raw, wtf8.Pos{}, 111)
		prefix, _ := wtf8.Slice(raw, wtf8.Pos{}, p111)
		r1, s1 := wtf8.DecodeLastRune(raw)
		var suffix wtf8.String
		if r1 >= 0x10000 {
			suffix = raw[len(raw)-s1:]
		} else {
			r2, s2 := wtf8.DecodeLastRune(raw[:len(raw)-s1])
			if r2 >= 0x10000 {
				var sb wtf8.Buffer
				sb.WriteRune(0xDC00 + ((r2 - 0x10000) & 0x3FF))
				sb.WriteString(raw[len(raw)-s1:])
				suffix = sb.String()
			} else {
				suffix = raw[len(raw)-s1-s2:]
			}
		}
		return prefix + "...<omitted>..." + suffix
	}
	name := nativeFunctionSourceName(cx, fn)
	maxName := 128 - len(nativeFuncSourcePrefix) - len(nativeFuncSourceSuffix)
	if len(name) <= maxName {
		return nativeFuncSourcePrefix + name + nativeFuncSourceSuffix
	}
	if p := wtf8.Seek(name, wtf8.Pos{}, maxName); p.Byte == len(name) && !p.Low {
		return nativeFuncSourcePrefix + name + nativeFuncSourceSuffix
	}
	pPrefix := wtf8.Seek(name, wtf8.Pos{}, 111-len(nativeFuncSourcePrefix))
	sub, _ := wtf8.Slice(name, wtf8.Pos{}, pPrefix)
	prefix := nativeFuncSourcePrefix + sub
	return prefix + "...<omitted>..." + nativeFuncSourceTail
}

// This file holds the operations for Go code outside the engine. Unlike the rest of the engine,
// they report a JavaScript exception as an error.

// GlobalObject returns the global object.
func (cx *ExecutionContext) GlobalObject() heap.Value {
	return heap.RawObjectValue(heap.RealmGlobal(&cx.realm.realmPart))
}

// ExceptionLocation identifies the throw site. Line and Column are 1-based,
// Column counts UTF-16 code units, and zero indicates an unknown position.
type ExceptionLocation struct {
	File       string
	Line       int
	Column     int
	SourceLine wtf8.String
}

// SetExceptionReporter sets the current realm's handler for exceptions escaping
// an outermost host call or a queued callback. The handler receives the thrown
// value and its source location before the next microtask runs.
func (cx *ExecutionContext) SetExceptionReporter(report func(heap.Value, ExceptionLocation)) {
	cx.realm.exceptionReporter = report
}

// ExceptionDescription describes a thrown Error or proxy without invoking JavaScript.
// It returns undefined when the host should convert the thrown value to a string.
// objectToString and errorToString are the reporting realm's original built-in methods.
func (cx *ExecutionContext) ExceptionDescription(v, objectToString, errorToString heap.Value) heap.Value {
	if !v.IsObject() {
		return heap.Undefined
	}
	o := heap.ValueRawObject(v)
	for i := int64(0); heap.ObjectClass(o) == heap.ClassProxy; i++ {
		cx.PollAt(i)
		st := heap.ObjectExtState(o).(*heap.ProxyState)
		if st.IsGlobal() {
			// Shell globals are ordinary receivers for exception reporting.
			if o == heap.ValueRawObject(v) {
				return heap.Undefined
			}
			break
		}
		o = st.Target()
		if o == nil {
			return cx.NewString("null")
		}
	}
	if o == heap.ValueRawObject(v) && heap.ObjectClass(o) != heap.ClassError {
		return heap.Undefined
	}
	if heap.ObjectFn(o) != nil {
		return cx.NewString(functionDescription(cx, o))
	}
	method, _ := heap.DiagnosticDataProperty(o, cx.Key(heap.KeyToString))
	if heap.ObjectClass(o) == heap.ClassError || heap.IsStrictlyEqual(cx, method, errorToString) {
		name, _ := heap.DiagnosticDataProperty(o, cx.Key(heap.KeyName))
		message, _ := heap.DiagnosticDataProperty(o, cx.Key(heap.KeyMessage))
		if !message.IsString() {
			message = heap.EmptyString()
		}
		if !name.IsString() || name.StringLength() == 0 {
			return message
		}
		if message.StringLength() == 0 {
			return name
		}
		return cx.ConcatStrings([]heap.Value{name, cx.NewString(": "), message})
	}
	if heap.IsStrictlyEqual(cx, method, objectToString) {
		ctor, _ := heap.DiagnosticDataProperty(o, cx.Key(heap.KeyConstructor))
		if ctor.IsCallable() && heap.ObjectClass(heap.ValueRawObject(ctor)) != heap.ClassProxy {
			if name := diagnosticFunctionName(heap.ObjectFn(heap.ValueRawObject(ctor))); name != "" {
				return cx.NewString("#<" + name + ">")
			}
		}
	}
	return cx.NewString("[object Object]")
}

func diagnosticFunctionName(fn *heap.Function) wtf8.String {
	const limit = 1000
	var prefix wtf8.Buffer
	for fn.Bound() != nil {
		prefix.WriteString("bound ")
		if prefix.Len() >= limit {
			return prefix.String()[:limit]
		}
		fn = heap.ObjectFn(fn.Bound().Target())
	}
	name := fn.NativeName()
	if code := fn.Code(); code != nil {
		name = code.Name()
	}
	end := wtf8.Seek(name, wtf8.Pos{}, limit-prefix.Len())
	sub, _ := wtf8.Slice(name, wtf8.Pos{}, end)
	return prefix.String() + sub
}

// NewFunction returns a function implemented by f. name is UTF-8.
func (cx *ExecutionContext) NewFunction(name string, f NativeFunc) heap.Value {
	return heap.RawObjectValue(cx.newGoFunction(wtf8.CloneUnpolled(HostStringText(name)), f))
}

// newGoFunction returns a function with the code f, which need not be registered.
func (cx *ExecutionContext) newGoFunction(name wtf8.String, f NativeFunc) *heap.Object {
	if f == nil {
		panic("engine: nil function")
	}
	return cx.NewNativeWithState(name, 0, nativeGoFunction, f)
}

// goFunction is the code of the functions that newGoFunction makes. Their state is a [NativeFunc].
func goFunction(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	heap.SpaceReleaseTransCache(cx.space)
	return cx.ActiveNativeState().(NativeFunc)(cx, this, args)
}

// NewHTMLDDA returns a function implemented by f that has the [[IsHTMLDDA]] internal slot.
func (cx *ExecutionContext) NewHTMLDDA(f NativeFunc) heap.Value {
	o := cx.newGoFunction("", f)
	heap.ObjectMakeHTMLDDA(o)
	cx.madeHTMLDDA = true
	return heap.RawObjectValue(o)
}

// NewArrayOf returns a new array with the given elements, which it keeps.
func (cx *ExecutionContext) NewArrayOf(elems []heap.Value) heap.Value {
	return heap.RawObjectValue(cx.NewArray(elems))
}

// NewArrayOfUnpolled returns a new array with the given elements without polling for interruptions.
// It is intended for host APIs that do not take a context.Context and must remain statically
// poll-free.
func (cx *ExecutionContext) NewArrayOfUnpolled(elems []heap.Value) heap.Value {
	return heap.RawObjectValue(heap.RealmNewArrayUnpolled(cx.realmPart, elems))
}

// GoString returns the content of the string v as UTF-8, with lone surrogates replaced by U+FFFD.
func GoString(v heap.Value) string {
	s, backingLen := heap.ValueStringWithBacking(v)
	if backingLen > len(s) && backingLen >= limits.MinDetachBackingBytes {
		return wtf8.ToClonedValidUTF8(nil, s)
	}
	return wtf8.ToValidUTF8(nil, s)
}

// HostGet returns v[key].
func (cx *ExecutionContext) HostGet(v, key heap.Value) (heap.Value, error) {
	return cx.enter(func() heap.Value {
		val, getter := cx.getValue(v, key)
		if getter != nil {
			return cx.Call(getter, v)
		}
		return val
	})
}

// HostSet stores v[key] = val the way strict mode code does.
func (cx *ExecutionContext) HostSet(v, key, val heap.Value) error {
	_, err := cx.enter(func() heap.Value {
		if setter := cx.setValue(v, key, val, true); setter != nil {
			cx.Call(setter, v, val)
		}
		return heap.Undefined
	})
	return err
}

// HostDelete deletes v[key] the way strict mode code does.
func (cx *ExecutionContext) HostDelete(v, key heap.Value) error {
	_, err := cx.enter(func() heap.Value {
		return cx.deleteValue(v, key, true)
	})
	return err
}

// HostCall calls f with the given this value and arguments.
func (cx *ExecutionContext) HostCall(f, this heap.Value, args []heap.Value) (heap.Value, error) {
	return cx.enter(func() heap.Value {
		return cx.CallValue(f, this, args...)
	})
}

// HostCallMethod calls the method v[key] with v as this.
func (cx *ExecutionContext) HostCallMethod(v, key heap.Value, args []heap.Value) (heap.Value, error) {
	return cx.enter(func() heap.Value {
		f, getter := cx.getValue(v, key)
		if getter != nil {
			f = cx.Call(getter, v)
		}
		if !f.IsCallable() {
			cx.ThrowTypeError(cx.DisplayString(key) + " is not a function")
		}
		return cx.CallValue(f, v, args...)
	})
}

// HostConstruct implements new f(...args).
func (cx *ExecutionContext) HostConstruct(f heap.Value, args []heap.Value) (heap.Value, error) {
	return cx.enter(func() heap.Value {
		if !f.IsCallable() || !cx.IsConstructor(heap.ValueRawObject(f)) {
			cx.ThrowTypeError(cx.DisplayString(f) + " is not a constructor")
		}
		return heap.RawObjectValue(cx.Construct(heap.ValueRawObject(f), args, heap.ValueRawObject(f)))
	})
}

// HostSettlePromise runs a host promise settlement and drains jobs at the outermost entry.
func (cx *ExecutionContext) HostSettlePromise(settle func()) error {
	_, err := cx.enter(func() heap.Value {
		settle()
		return heap.Undefined
	})
	return err
}

// HostInstanceOf implements v instanceof t.
func (cx *ExecutionContext) HostInstanceOf(v, t heap.Value) (heap.Value, error) {
	return cx.enter(func() heap.Value {
		return heap.Bool(cx.instanceOf(v, t, nil))
	})
}

// ThrownMessage describes the thrown value v for a Go error, without running any JavaScript.
func ThrownMessage(v heap.Value) string {
	if !v.IsObject() || heap.ObjectShape(heap.ValueRawObject(v)) == nil {
		// Describing primitives needs no space.
		return "uncaught " + heap.DisplayString(v)
	}
	return heap.SpaceErrorOf(heap.ObjectShape(heap.ValueRawObject(v)).Space(), v).Error()
}

// ContinuationData returns the continuation data, the value of the host that promise
// reactions, awaits and FinalizationRegistry objects capture when they are made, and that
// their jobs run with.
func (ag *agent) ContinuationData() any {
	return ag.continuationData
}

// SetContinuationData sets data as the continuation data.
func (ag *agent) SetContinuationData(data any) {
	ag.continuationData = data
}

// ArrayBufferViewMeta reports length-tracking and out-of-bounds state for a TypedArray or DataView.
func ArrayBufferViewMeta(v heap.Value) (lengthTracking, outOfBounds, ok bool) {
	if t := heap.TypedArrayData(v); t != nil {
		_, inBounds := t.Length()
		return t.IsLengthTracking(), !inBounds, true
	}
	if d := heap.DataViewData(v); d != nil {
		_, inBounds := d.ByteLength()
		return d.IsLengthTracking(), !inBounds, true
	}
	return false, false, false
}
