// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"math/rand/v2"
	"slices"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/datetime"
	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xerrors"
)

// NativeFunc is a function implemented in Go.
//
// args is only valid until the function returns. An exception is thrown with the Throw methods of
// [ExecutionContext], which do not return.
type NativeFunc func(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value

// nativeFast holds the forms of a native function that its callers use instead of calling it.
type nativeFast struct {
	// step or framedStep is set for the next method of a built-in iterator. It is what the
	// function does without creating the iterator result. step records the frame of the function
	// where it has to, or declines, returning [iteratorStepDeclined] without doing anything. The
	// caller of framedStep records it.
	step       iteratorStepFunc
	framedStep iteratorStepFunc

	// pairStep is set for the next method of a built-in iterator that can yield pairs. It is
	// what the function does without creating the iterator result or the pair.
	pairStep iteratorPairStepFunc

	// arrayIndex is the indexed element read of the original array iterator next method.
	arrayIndex func(cx *ExecutionContext, o *heap.Object, i uint32) heap.Value

	// number1 and number2 compute the function for exactly one or two arguments that are
	// numbers.
	number1 numberKernel1
	number2 numberKernel2

	// method0, method1 and method2 compute the function for its this value and exactly no, one
	// or two arguments, unless they decline.
	method0 methodKernel0
	method1 methodKernel1
	method2 methodKernel2

	// contract holds for all of the forms, and for what the interpreter computes for the
	// extremum of the function.
	contract ShortcutContract
}

// callMethod calls the method kernel in the realm r for this and the arguments args. It reports false when
// there is none for as many arguments or the kernel declines.
func (k *nativeFast) callMethod(r *heap.RealmPart, this heap.Value, args []heap.Value, discard bool) (heap.Value, bool) {
	switch {
	case len(args) == 0 && k.method0 != nil:
		return k.method0(quiet.ContextOfDiscard(r, discard), this)
	case len(args) == 1 && k.method1 != nil:
		return k.method1(quiet.ContextOfDiscard(r, discard), this, args[0])
	case len(args) == 2 && k.method2 != nil:
		return k.method2(quiet.ContextOfDiscard(r, discard), this, args[0], args[1])
	}
	return heap.Value{}, false
}

// hasIteratorFast reports whether f is a native function of the realm of cx with fast forms.
func (cx *ExecutionContext) hasIteratorFast(f *heap.Function) bool {
	if cx.disableQuietKernels {
		return false
	}
	info := f.Info()
	return info != nil && info.Native().HasFast() && info.Realm() == cx.realmPart
}

// iteratorPairStepOf returns the pair step of the next method f of a built-in iterator in realm r, or nil.
func iteratorPairStepOf(f *heap.Function, r *heap.RealmPart) iteratorPairStepFunc {
	info := f.Info()
	if info == nil || !info.Native().HasFast() || info.Realm() != r {
		return nil
	}
	return nativeFastOf(info.Native()).pairStep
}

// InterruptedError reports the cause of an interruption by [agent.Interrupt].
type InterruptedError struct {
	Cause error
}

func (e *InterruptedError) Error() string {
	if e.Cause == nil {
		return "ekuma: interrupted"
	}
	return "ekuma: interrupted: " + e.Cause.Error()
}

func (e *InterruptedError) Unwrap() error {
	return e.Cause
}

// Interrupt requests an interruption at the next poll. It may be called from any goroutine.
func (ag *agent) Interrupt(cause error) {
	heap.PollerSetInterruptCause(&ag.space.Poller, &cause)
	heap.PollerSetInterrupted(&ag.space.Poller, true)
	ag.mailbox.poke()
}

// ReplaceInterrupt replaces the pending request if it has not yet been observed.
func (ag *agent) ReplaceInterrupt(cause error) {
	if heap.PollerPendingInterruptCause(&ag.space.Poller) != nil {
		ag.Interrupt(cause)
	}
}

// ClearInterrupt withdraws a request of [agent.Interrupt] that no script has observed.
func (ag *agent) ClearInterrupt() {
	heap.PollerSetInterrupted(&ag.space.Poller, false)
	heap.PollerSetInterruptCause(&ag.space.Poller, nil)
}

// Unusable reports whether the agent cannot run JavaScript.
func (ag *agent) Unusable() bool {
	return heap.PollerHasRaised(&ag.Poller) || ag.failure.Load() != nil || ag.unusable.Load()
}

// CheckUsable panics if the agent has been discarded.
func (ag *agent) CheckUsable() {
	if ag.unusable.Load() {
		panic("ekuma: VM is unusable")
	}
}

// ResumeInterruption resumes any interruption or internal failure.
func (ag *agent) ResumeInterruption() {
	heap.PollerResumeInterruption(&ag.Poller)
	if f := ag.failure.Load(); f != nil {
		panic(f)
	}
	ag.CheckUsable()
}

// CheckInterruption panics with any unwinding interruption, internal failure, or pending
// interruption request, without recording a poll.
func (ag *agent) CheckInterruption() {
	ag.ResumeInterruption()
	if heap.PollerInterrupted(&ag.space.Poller) {
		heap.PollerSetInterrupted(&ag.space.Poller, false)
		heap.PollerRaise(&ag.space.Poller)
	}
}

// Poll stops the script when an interruption was requested. A loop calls it only between
// runs of many steps, such as [poll.Interval] steps.
func (ag *agent) Poll() {
	heap.PollerRecordPollIfTracking(&ag.space.Poller)
	heap.PollerPollYield(&ag.space.Poller)
	ag.ResumeInterruption()
	if heap.PollerInterrupted(&ag.space.Poller) {
		heap.PollerSetInterrupted(&ag.space.Poller, false)
		heap.PollerRaise(&ag.space.Poller)
	}
}

// throwSignal is what a thrown JavaScript exception unwinds Go frames with.
// The exception itself is agent.thrown.
type throwSignal struct{}

var errThrow = &throwSignal{}

// nativeCall is a running call of a native function or a proxy, which stack traces show as
// [nativeCall.showsFrame] says.
type nativeCall struct {
	f *heap.Object

	// receiver supplies the type name of the receiver in stack traces.
	receiver heap.Value

	// frames is the number of frames when the call started.
	frames int

	// newTarget is the constructor that the function is being constructed for, and nil in a
	// call.
	newTarget *heap.Object
}

// pushNative records the start of the call of the native function f with the receiver this for
// newTarget, which is nil in a call. It throws a RangeError when limits.MaxEngineNatives calls of
// native functions are running.
func (cx *ExecutionContext) pushNative(f *heap.Object, this heap.Value, newTarget *heap.Object) {
	n := len(cx.natives)
	if n == cap(cx.natives) {
		cx.growNatives()
	}
	if n == maxIdleFrames {
		cx.deepCall = true
	}
	cx.natives = cx.natives[:n+1]
	c := &cx.natives[n]
	c.f, c.receiver, c.frames, c.newTarget = f, this, len(cx.frames), newTarget
}

// growNatives makes room for one more call of a native function, or throws a RangeError when
// limits.MaxEngineNatives calls are running.
//
//go:noinline
func (cx *ExecutionContext) growNatives() {
	if len(cx.natives) >= limits.MaxEngineNatives {
		cx.ThrowRangeError("maximum call stack size exceeded")
	}
	// The capacity never exceeds limits.MaxEngineNatives, so that a push checks only for a full slice.
	s := slices.Grow(cx.natives, 1)
	cx.natives = s[:len(s):min(cap(s), limits.MaxEngineNatives)]
}

// callNative dispatches a native call or construction. A proxy inherits its caller's context.
func (cx *ExecutionContext) callNative(f *heap.Object, this heap.Value, args []heap.Value, newTarget *heap.Object) heap.Value {
	if r := heap.ObjectFn(f).Info().Realm(); r != nil && r != cx.realmPart {
		cx = executionContextOf(r)
	}
	if previous := cx.activate(); previous != cx {
		defer previous.activate()
	}
	return cx.invokeNative(f, this, args, newTarget)
}

// invokeNative runs f with the already active context.
func (cx *ExecutionContext) invokeNative(f *heap.Object, this heap.Value, args []heap.Value, newTarget *heap.Object) heap.Value {
	if validateExec {
		defer cx.releaseArgs(cx.holdArgs(args))
	}
	// This is pushNative written out, since pushNative does not inline. A change there belongs
	// here too.
	ag := cx.agent
	n := len(ag.natives)
	if n >= cap(ag.natives) {
		cx.growNatives()
		return cx.invokeNative(f, this, args, newTarget)
	}
	if n == maxIdleFrames {
		ag.deepCall = true
	}
	ag.natives = ag.natives[:n+1]
	c := &ag.natives[n]
	c.f, c.receiver, c.frames, c.newTarget = f, this, len(ag.frames), newTarget
	r := nativeCodeOf(heap.ObjectFn(f).Info().Native())(cx, this, args)
	cx.popNative()
	return r
}

// showsFrame reports whether stack traces show the call c, and the functions that c calls have
// no caller. A proxy shows its target or its trap instead, and a frameless function nothing.
func (c *nativeCall) showsFrame() bool {
	return heap.ObjectClass(c.f) != heap.ClassProxy && !heap.ObjectFn(c.f).Frameless()
}

// popNative records the end of the innermost call of a native function.
func (ag *agent) popNative() {
	n := len(ag.natives) - 1
	c := &ag.natives[n]
	ag.natives = ag.natives[:n]
	*c = nativeCall{}
}

// truncateNatives drops the calls of native functions after the first n.
func (ag *agent) truncateNatives(n int) {
	ag.natives = heap.Truncated(ag.natives, n)
}

// dropNatives drops the calls of native functions that started when there were more than
// frames frames, which an exception ended.
func (ag *agent) dropNatives(frames int) {
	n := len(ag.natives)
	for n > 0 && ag.natives[n-1].frames > frames {
		n--
		ag.natives[n] = nativeCall{}
	}
	ag.natives = ag.natives[:n]
}

// agent is an ECMAScript agent. It must not be used from more than one goroutine at a time.
type agent struct {
	// checks is the state of the checks of the interpreter in builds with the build tag
	// ekumavalidate. Being first, it changes no offset in other builds, where it is empty.
	checks execChecks

	// Hot interpreter fields kept in the first two cache lines (disp8 range).
	stack  []heap.Value
	frames []frame

	// sp is the first stack index that is not in use by the running function.
	// The fast interpreter loop synchronizes it before handing off to slow dispatch.
	sp int

	active *ExecutionContext

	// openUpvals are the upvalues that refer to stack slots, ordered by index.
	openUpvals []*heap.Upvalue

	// stackHigh is the stack index below which values may remain from the calls since the
	// outermost call into the engine started, apart from the headroom of [agent.ensureStack].
	stackHigh int

	// stackLimit is len(stack) - stackHeadroom + 1 when len(stack) >= stackHeadroom, and 0
	// otherwise, so uint(n) < stackLimit holds iff n is in [0, len(stack)-stackHeadroom].
	stackLimit uint

	// maxStackSlots is the ceiling on len(stack) in value slots.
	maxStackSlots int

	// framesHigh is the number of elements of the array of frames that may remain from the
	// calls since the outermost call into the engine started.
	framesHigh int

	// depth is the number of interpreter loops that are running.
	depth int

	// execTier selects the interpreter dispatch tier for testing.
	execTier uint8

	// disableQuietKernels bypasses quiet native fast kernels for differential testing.
	disableQuietKernels bool

	deepCall, lastCallShallow bool

	// madeHTMLDDA reports whether the agent made an object with the [[IsHTMLDDA]] internal slot.
	madeHTMLDDA bool

	// trackJobRealms selects handler realms for jobs in agents with multiple realms or global proxies.
	trackJobRealms bool

	// captureThrowSites follows the reporter of the outermost host call across realms.
	captureThrowSites bool

	// jobsRan reports whether the most recent runJobs call ran any job, notification,
	// waiter expiration, rejection report, or finalization cleanup.
	jobsRan bool

	// canSuspend is AgentCanSuspend.
	canSuspend bool

	unusable             atomic.Bool
	recoverableInterrupt atomic.Bool
	discarded            atomic.Bool

	id uint64

	// natives are the calls of native functions that are running, innermost last.
	natives []nativeCall

	// entered is the number of calls from Go code outside the engine that are running.
	entered atomic.Int32

	// awaiting reports whether AwaitJobs is active.
	awaiting atomic.Bool

	// pollDepth is the number of active host-side context-aware calls that recover interruptions.
	pollDepth int

	// failure preserves a nested failure until the outermost entry returns.
	failure atomic.Pointer[xerrors.InternalError]

	thrown   heap.Value
	thrownAt throwSite

	// space comes after the hot interpreter fields, which the interpreter loop reads most and
	// which need the offsets that fit in load instructions.
	space

	jobs jobQueue

	// entryFrames and entryNatives record len(frames) and len(natives) at each nested
	// enterBoundary call.
	entryFrames  []int
	entryNatives []int

	// rejections are the unhandled rejections, for HostPromiseRejectionTracker.
	rejections rejectionTracker

	// asyncWaiters are the waiters of Atomics.waitAsync.
	asyncWaiters asyncWaiters

	// mailbox holds waiters notified by other agents.
	mailbox mailbox

	// finalization receives the cells of FinalizationRegistry objects whose target was collected,
	// or is nil until the first registry is created.
	finalization *finalizationQueue

	// regExps caches compiled patterns by their flags and source.
	regExps regExpCache

	// callerRealm is the realm that was current when the innermost interpreter loop started.
	callerRealm *heap.RealmPart

	// timeZone is the time zone of local time, or nil for the one of the host.
	timeZone datetime.TimeZone

	defaultLocale string

	// availableDefaultLocale is the locale of [agent.SetAvailableDefaultLocale], or empty.
	availableDefaultLocale string

	// randomSource gives the numbers of Math.random, or is nil for the global source of
	// math/rand/v2.
	randomSource rand.Source

	modules moduleHost

	moduleEvaluations moduleEvaluations

	// hostContext is the host context of the running script, job or cleanup.
	hostContext

	// clock gives the current time, or is nil for time.Now. SetClock keeps HasHostClock up with it.
	clock func() time.Time

	// jsonParser caches the reusable JSON parser state for ParseJSONModule.
	jsonParser any

	// jsonDepth is the active JSON recursion depth shared across nested Stringify and Revive calls.
	jsonDepth int

	// joins are the objects that Array.prototype.join is joining, and localeJoins those that
	// Array.prototype.toLocaleString or TypedArray.prototype.toLocaleString is.
	joins, localeJoins joinGuard

	// timeZoneGen increments whenever SetDefaultTimeZone is called.
	timeZoneGen uint64

	// valueScratch is a LIFO free list of cleared []heap.Value scratch slices.
	valueScratch [][]heap.Value

	// compiledCaches tracks the agent-wide byte budget for eval and Function caches.
	compiledCaches compiledCacheBudget

	// intlHooks holds the per-agent snapshot of ECMA-402 hooks captured at Install.
	intlHooks any

	// realmExtension, when non-nil, runs after built-in installation in each new realm.
	realmExtension func(*ExecutionContext)
}

// SetIntlHooks stores the per-agent ECMA-402 hook snapshot.
func (ag *agent) SetIntlHooks(h any) {
	ag.intlHooks = h
}

// IntlHooks returns the per-agent ECMA-402 hook snapshot, or nil if none was stored.
func (ag *agent) IntlHooks() any {
	return ag.intlHooks
}

// SetRealmExtension sets a per-agent callback run after built-in installation in each new realm.
func (ag *agent) SetRealmExtension(install func(*ExecutionContext)) {
	ag.realmExtension = install
}

const (
	maxValueScratchEntries = 8
	maxValueScratchCap     = 4096
	minValueScratchShrink  = 256
)

// TakeValueScratch returns a zero-length slice with capacity at least minCap. Callers must
// return it with [ExecutionContext.PutValueScratch] and must not use it afterwards.
func (cx *ExecutionContext) TakeValueScratch(minCap int) []heap.Value {
	if int64(minCap) > heap.MaxValueSliceLen() {
		cx.ThrowRangeError("invalid array length")
	}
	if minCap >= poll.ChunkFor[heap.Value]() {
		cx.Poll()
	}
	if n := len(cx.valueScratch); n > 0 {
		buf := cx.valueScratch[n-1]
		cx.valueScratch[n-1] = nil
		cx.valueScratch = cx.valueScratch[:n-1]
		if cap(buf) >= minCap {
			if cap(buf) > minValueScratchShrink && minCap <= cap(buf)/4 {
				return make([]heap.Value, 0, minCap)
			}
			return buf[:0]
		}
	}
	return make([]heap.Value, 0, minCap)
}

// PutValueScratch releases a scratch slice obtained from [ExecutionContext.TakeValueScratch].
// The caller must not use buf afterwards.
func (cx *ExecutionContext) PutValueScratch(buf []heap.Value) {
	if cap(buf) == 0 || len(cx.valueScratch) >= maxValueScratchEntries || cap(buf) > maxValueScratchCap {
		return
	}
	total := cap(buf)
	for _, b := range cx.valueScratch {
		total += cap(b)
	}
	if total > maxValueScratchCap {
		return
	}
	clear(buf)
	cx.valueScratch = append(cx.valueScratch, buf[:0])
}

// initialStackSize is the initial number of stack slots, the size of pooled idle stacks,
// and the minimum after growth or shrinking.
const initialStackSize = 1 << 11 // On 64-bit Go, the 32 KiB backing array gets its own heap pages.

var nextAgentID atomic.Uint64

// NewExecutionContext creates an agent and returns its initial realm's context and host handle.
// The realm starts without the standard built-ins.
func NewExecutionContext(hostDefined any) (*ExecutionContext, *Host) {
	host := &Host{
		thrown:        heap.Undefined,
		maxStackSlots: limits.DefaultMaxStackSlots,
	}
	host.id = nextAgentID.Add(1)
	heap.SpaceSetHostDefined(&host.agent.space, hostDefined)
	heap.SpaceSetMaxBigIntResultBits(&host.agent.space, maxBigIntBits)
	r := host.newRealm()
	cx := &r.context
	cx.activate()
	heap.SpaceInitPrimitiveShapes(cx.space)
	cx.initRealmPrototypes()

	heap.SpaceInitWellKnownSymbols(cx.space)
	heap.SpaceInitMissHolder(cx.space, heap.RealmNullProtoShape(&r.realmPart, heap.OrdinaryRoot))
	cx.initRealmGlobals()
	return cx, host
}

// ErrorPrototypeIntrinsic returns the intrinsic that is the prototype of the native error type k.
func ErrorPrototypeIntrinsic(k ErrorKind) heap.Intrinsic {
	return heap.IntrinsicErrorPrototype + heap.Intrinsic(k)
}

// TypedArrayConstructorIntrinsic returns the intrinsic constructor for the element type t.
func TypedArrayConstructorIntrinsic(t element.Type) heap.Intrinsic {
	return heap.IntrinsicInt8Array + heap.Intrinsic(t)
}

// TypedArrayPrototypeIntrinsic returns the intrinsic prototype for the element type t.
func TypedArrayPrototypeIntrinsic(t element.Type) heap.Intrinsic {
	return heap.IntrinsicInt8ArrayPrototype + heap.Intrinsic(t)
}

// IntrinsicValue returns the intrinsic object id of the execution realm, which must be set, as a value.
func (cx *ExecutionContext) IntrinsicValue(id heap.Intrinsic) heap.Value {
	return heap.RawObjectValue(cx.Intrinsic(id))
}

// ErrorKind is a native error type.
type ErrorKind uint8

const (
	ErrorKindError ErrorKind = iota
	ErrorKindType
	ErrorKindRange
	ErrorKindReference
	ErrorKindSyntax
	ErrorKindEval
	ErrorKindURI
	ErrorKindAggregate
	ErrorKindSuppressed
	ErrorKindCount
)

// Throw throws v as a JavaScript exception. It does not return.
func (ag *agent) Throw(v heap.Value) {
	ag.recordThrow(v)
	panic(errThrow)
}

func (ag *agent) recordThrow(v heap.Value) {
	if ag.captureThrowSites {
		ag.thrownAt = throwSite{}
		if n := len(ag.frames); n > 0 {
			fr := &ag.frames[n-1]
			ag.thrownAt = throwSite{
				code: fr.fp.Func,
				pc:   fr.pc - 1,
			}
		}
	}
	ag.thrown = v
}

type throwSite struct {
	code *bytecode.Func
	pc   int
}

func (s throwSite) location(poller poll.Poller) ExceptionLocation {
	var loc ExceptionLocation
	if s.code != nil {
		loc.File = s.code.File
		if offset := s.code.SourceOffset(s.pc); offset >= 0 {
			loc.SourceLine, loc.Line, loc.Column = s.code.Lines.SourceLine(poller, offset)
		}
	}
	return loc
}

// A finally handler keeps its pending exception in a private bytecode register.
// Its source location must survive any further exceptions handled by the finalizer.
type savedException struct {
	value heap.Value
	at    throwSite
}

func (ag *agent) saveException() heap.Value {
	return heap.RawObjectValue(heap.NewMarker(&savedException{
		value: ag.thrown,
		at:    ag.thrownAt,
	}))
}

func unpackException(v heap.Value) (heap.Value, *throwSite) {
	if !v.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindHole {
		if saved, ok := heap.ObjectExtState(heap.ValueRawObject(v)).(*savedException); ok {
			return saved.value, &saved.at
		}
	}
	return v, nil
}

func (ag *agent) restoreException(v heap.Value) {
	value, site := unpackException(v)
	ag.thrown = value
	if site != nil {
		ag.thrownAt = *site
	}
}

// newError returns a new error object of the given type in the execution realm.
func (cx *ExecutionContext) newError(kind ErrorKind, msg string) *heap.Object {
	e := cx.NewErrorObject(cx.Intrinsic(ErrorPrototypeIntrinsic(kind)))
	// A message that quotes a value of the script can be longer than a string may be.
	clipped := heap.Clip(msg, limits.MaxStringLength, "")
	var poller poll.Poller
	if cx.entered.Load() > 0 {
		poller = cx
	}
	w := heap.Clip(wtf8.FromValidUTF8(poller, clipped), limits.MaxStringLength, "")
	cx.Define(e, cx.Key(heap.KeyMessage), cx.NewString(w), heap.FlagsHidden)
	heap.ObjectSetExtState(e, cx.newErrorData(e, w, len(w), len(cx.frames), len(cx.natives)))
	return e
}

func (cx *ExecutionContext) throwError(kind ErrorKind, msg string) {
	cx.Throw(heap.RawObjectValue(cx.newError(kind, msg)))
}

// ThrowTypeError throws a TypeError in the execution realm with the given message. It does not return.
func (cx *ExecutionContext) ThrowTypeError(msg string) {
	cx.throwError(ErrorKindType, msg)
}

// ThrowRangeError throws a RangeError in the execution realm with the given message. It does not return.
func (cx *ExecutionContext) ThrowRangeError(msg string) {
	cx.throwError(ErrorKindRange, msg)
}

// ThrowReferenceError throws a ReferenceError in the execution realm with the given message. It does not return.
func (cx *ExecutionContext) ThrowReferenceError(msg string) {
	cx.throwError(ErrorKindReference, msg)
}

// ThrowSyntaxError throws a SyntaxError in the execution realm with the given message. It does not return.
func (cx *ExecutionContext) ThrowSyntaxError(msg string) {
	cx.throwError(ErrorKindSyntax, msg)
}

// RecordStack records the stack trace of the new error object e, whose message is msg in WTF-8,
// as what [heap.RealmPart.ErrorStack] returns. The running native function constructs e for newTarget:
// the trace leaves out that function, and the frames up to the call of newTarget when newTarget
// is running.
func (ag *agent) RecordStack(e *heap.Object, msgVal heap.Value, newTarget *heap.Object) {
	frames, natives := len(ag.frames), max(len(ag.natives)-1, 0)
	if newTarget != nil && heap.ObjectFn(newTarget) != nil && heap.ObjectFn(newTarget).Code() != nil {
		for i := frames - 1; i >= 0; i-- {
			if ag.frames[i].cl == newTarget {
				frames = i
				for natives > 0 && ag.natives[natives-1].frames > i {
					natives--
				}
				break
			}
		}
	}
	var msg wtf8.String
	var msgBackingLen int
	if msgVal.IsString() {
		msg, msgBackingLen = heap.ValueStringWithBacking(msgVal)
	}
	heap.ObjectSetExtState(e, ag.newErrorData(e, msg, msgBackingLen, frames, natives))
}

// maxStackFrames is the number of calls that a stack trace shows.
const maxStackFrames = 16

// newErrorData returns the error data of the new error e, whose stack trace shows the first
// frames frames and the first natives calls of native functions. The names that the trace
// shows are read now, and the trace is formatted when it is first read.
func (ag *agent) newErrorData(e *heap.Object, msg wtf8.String, msgBackingLen int, frames, natives int) *heap.ErrorData {
	var poller poll.Poller
	if ag.entered.Load() > 0 {
		poller = ag
	}
	name := wtf8.String("Error")
	if v, ok := heap.DiagnosticDataProperty(e, ag.Key(heap.KeyName)); ok && v.IsString() {
		s, backingLen := heap.ValueStringWithBacking(v)
		if limits.ShouldDetach(len(s), backingLen) {
			name = wtf8.Clone(poller, s)
		} else {
			name = s
		}
	}
	if limits.ShouldDetach(len(msg), msgBackingLen) {
		msg = wtf8.Clone(poller, msg)
	}
	d := heap.NewErrorData(name, msg)
	var calls []heap.StackCall
	if n := min(frames+natives, maxStackFrames); n > 0 {
		calls = make([]heap.StackCall, 0, n)
	}
	globalThis := heap.RealmGlobalThis(heap.ObjectCreationRealm(e))
	j := natives - 1
	var pacer poll.Pacer
	for i := frames - 1; len(calls) < maxStackFrames; i-- {
		pacer.Step(poller)
		// A native function called from the frame i runs inside it.
		for ; j >= 0 && ag.natives[j].frames > i && len(calls) < maxStackFrames; j-- {
			pacer.Step(poller)
			c := &ag.natives[j]
			if !c.showsFrame() {
				continue
			}
			calls = append(calls, heap.StackCall{
				Name:  heap.ClipFrameName(poller, heap.ObjectFn(c.f).NativeName()),
				Recv:  heap.ClipFrameName(poller, ag.receiverName(globalThis, c.newTarget != nil, c.receiver)),
				IsNew: c.newTarget != nil,
			})
		}
		if i < 0 || len(calls) >= maxStackFrames {
			break
		}
		fr := &ag.frames[i]
		c := heap.StackCall{
			File:     fr.fp.File,
			Name:     heap.ClipFrameName(poller, fr.fp.Name()),
			IsScript: true,
			IsNew:    fr.newTarget != nil,
		}
		if fr.fp.File != "" {
			c.Line, c.Column = fr.fp.Position(poller, max(fr.pc-1, 0))
		}
		if fr.fp.IsEval {
			c.Name = "eval"
		} else {
			c.Recv = heap.ClipFrameName(poller, ag.receiverName(globalThis, c.IsNew, fr.this))
		}
		calls = append(calls, c)
	}
	d.SetCalls(calls)
	return d
}

// receiverName returns the type name that a stack trace shows for a call with this, or an
// empty string when the call shows no receiver.
func (ag *agent) receiverName(globalThis *heap.Object, isNew bool, this heap.Value) wtf8.String {
	if isNew || this.IsObject() && heap.ValueRawObject(this) == globalThis || this.IsNullish() {
		return ""
	}
	return ag.typeName(this)
}

// typeName returns the name of the type of v that a stack trace shows for a method called on v.
// It runs no JavaScript.
func (ag *agent) typeName(v heap.Value) wtf8.String {
	switch {
	case v.IsString():
		return "String"
	case v.IsNumber():
		return "Number"
	case v.IsBool():
		return "Boolean"
	case v.IsSymbol():
		return "Symbol"
	case v.IsBigInt():
		return "BigInt"
	}
	o := heap.ValueRawObject(v)
	if v.IsCallable() {
		if n, ok := heap.DiagnosticDataProperty(o, ag.Key(heap.KeyName)); ok && n.IsString() && n.String() != "" {
			return n.String()
		}
		return "Function"
	}
	if c, ok := heap.DiagnosticDataProperty(o, ag.Key(heap.KeyConstructor)); ok && c.IsCallable() {
		if n, ok := heap.DiagnosticDataProperty(heap.ValueRawObject(c), ag.Key(heap.KeyName)); ok && n.IsString() && n.String() != "" && n.String() != "Object" {
			return n.String()
		}
	}
	if t, ok := heap.DiagnosticDataProperty(o, ag.WellKnownSymbol(heap.SymbolToStringTag)); ok && t.IsString() && t.String() != "" {
		return t.String()
	}
	return "Object"
}

// takeException converts the pending exception to a Go error.
func (ag *agent) takeException() error {
	v := ag.thrown
	ag.thrown = heap.Undefined
	return heap.SpaceErrorOf(&ag.space, v)
}

// NewError returns a new error object of the given type in the execution realm with the message msg, which is UTF-8.
func (cx *ExecutionContext) NewError(kind ErrorKind, msg string) heap.Value {
	return heap.RawObjectValue(cx.newError(kind, msg))
}

// DisplayString describes v for messages, without running any JavaScript. A long string is
// shortened.
func (ag *agent) DisplayString(v heap.Value) string {
	return heap.DisplayString(v)
}

// protect runs f and reports whether it completed without throwing.
// When it reports false, the exception is in cx.thrown.
func (cx *ExecutionContext) protect(f func()) (ok bool) {
	frames := len(cx.frames)
	natives := len(cx.natives)
	sp := cx.sp
	depth := cx.depth
	saved := cx.active
	defer func() {
		if r := recover(); r != nil {
			if r != any(errThrow) {
				panic(r)
			}
			saved.activate()
			cx.unwindTo(frames)
			cx.truncateNatives(natives)
			cx.sp = sp
			cx.depth = depth
			ok = false
		}
	}()
	f()
	return true
}

// unwindTo drops the frames above the first n, closing their upvalues.
func (ag *agent) unwindTo(n int) {
	if len(ag.frames) <= n {
		return
	}
	if len(ag.openUpvals) > 0 {
		ag.closeUpvals(ag.frames[n].base)
	}
	for i := n; i < len(ag.frames); i++ {
		ag.frames[i] = frame{}
	}
	ag.frames = ag.frames[:n]
}

// SetRecoverableInterrupt allows context-cancelled scripts to unwind cleanly without marking the VM permanently unusable.
func (ag *agent) SetRecoverableInterrupt(enabled bool) {
	ag.recoverableInterrupt.Store(enabled)
}

func (h *Host) SetRecoverableInterrupt(enabled bool) {
	h.agent.SetRecoverableInterrupt(enabled)
}

func (h *Host) IsRecoverableInterrupt() bool {
	return h.agent.recoverableInterrupt.Load()
}
