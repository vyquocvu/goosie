// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"slices"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// promiseState is a value of [[promiseState]].
type promiseState uint8

const (
	promisePending promiseState = iota
	PromiseFulfilled
	PromiseRejected
)

// promiseData holds the internal slots of a Promise object.
type promiseData struct {
	state     promiseState
	isHandled bool

	// result is the [[PromiseResult]].
	result heap.Value

	// reactions are the pairs of [[PromiseFulfillReactions]] and [[PromiseRejectReactions]]
	// that PerformPromiseThen appends together, in order.
	reactions []pendingReaction
	detached  int
}

type reactionKind uint8

const (
	// reactionHandlers calls onFulfilled or onRejected and settles the capability with the result.
	reactionHandlers reactionKind = iota

	// reactionAwait resumes the suspended async function or async generator gen with
	// the value, or throws the reason into it.
	reactionAwait

	// reactionAwaitReturn resumes the async generator gen with a return of the value,
	// or throws the reason into it.
	reactionAwaitReturn

	// reactionAsyncGeneratorReturn completes the request at the front of the queue of
	// the async generator gen, as AsyncGeneratorAwaitReturn does.
	reactionAsyncGeneratorReturn

	// reactionUnwrap resolves the capability with an iterator result of the value with done,
	// as AsyncFromSyncIteratorContinuation does. A rejection first closes iterator if present.
	reactionUnwrap

	// reactionNative calls native.
	reactionNative

	// reactionModule settles an async module evaluation after its body settles.
	reactionModule

	reactionDetached
)

// pendingReaction pairs the fulfill and reject reactions registered by PerformPromiseThen.
type pendingReaction struct {
	action                  reactionAction
	onFulfilled, onRejected *heap.Object
	handle                  *reactionHandle
	env                     jobEnvelope
}

// reactionAction describes what the selected reaction does with its argument.
type reactionAction struct {
	kind reactionKind
	done bool

	// capability is the [[Capability]], or nil when it is undefined.
	capability *PromiseCapability

	// target holds the kind-specific target (*generator, *Module, awaitHandler, or *heap.Object).
	target any
}

// awaitHandler continues a built-in async function after an Await: v is the value of
// the awaited promise, or its rejection reason when rejected is set.
type awaitHandler func(cx *ExecutionContext, v heap.Value, rejected bool)

// promiseResolvingState holds the mutable state shared by an intrinsic promise's resolving functions.
type promiseResolvingState struct {
	promise         *heap.Object
	realm           *heap.RealmPart
	alreadyResolved bool

	// Only the element handlers need the accumulated results. A constructor
	// can reuse this pair of resolving functions across many combinators.
	firstCombinator weak.Pointer[PromiseCapability]
	combinators     []weak.Pointer[PromiseCapability]
}

func (s *promiseResolvingState) watch(c *PromiseCapability) {
	if s.firstCombinator.Value() == nil {
		s.firstCombinator = weak.Make(c)
		return
	}
	if len(s.combinators) == cap(s.combinators) {
		var live int
		for i, wp := range s.combinators {
			heap.PollerPollAtIndex(&s.realm.Space.Poller, int64(i))
			if wp.Value() != nil {
				s.combinators[live] = wp
				live++
			}
		}
		poll.Clear(&s.realm.Space.Poller, s.combinators[live:])
		s.combinators = poll.ShrinkSlice(&s.realm.Space.Poller, s.combinators[:live], 16)
	}
	s.combinators = append(s.combinators, weak.Make(c))
}

func (s *promiseResolvingState) claim() (*heap.Object, *heap.RealmPart, bool) {
	if s.alreadyResolved {
		return nil, nil, false
	}
	s.alreadyResolved = true
	p, realm, combinators := s.promise, s.realm, s.combinators
	s.promise = nil
	s.realm = nil
	s.combinators = nil
	if c := s.firstCombinator.Value(); c != nil {
		c.releaseCombinator(&realm.Space.Poller)
	}
	s.firstCombinator = weak.Pointer[PromiseCapability]{}
	for i, wp := range combinators {
		heap.PollerPollAtIndex(&realm.Space.Poller, int64(i))
		if c := wp.Value(); c != nil {
			c.releaseCombinator(&realm.Space.Poller)
		}
	}
	return p, realm, true
}

// PromiseCapability is a PromiseCapability Record.
type PromiseCapability struct {
	promise *heap.Object

	// resolve and reject are the [[Resolve]] and [[Reject]] functions. In a capability of
	// newIntrinsicCapability, they are nil until something asks for them.
	resolve, reject *heap.Object

	onSettle func()
	pending  *combinatorReaction

	// intrinsic is set when the agent created the promise and its resolving functions are
	// the ones of CreateResolvingFunctions, which then share alreadyResolved.
	intrinsic       bool
	alreadyResolved bool
}

// intrinsicState returns the shared state once the intrinsic functions exist.
func (c *PromiseCapability) intrinsicState() *promiseResolvingState {
	if !c.intrinsic || c.resolve == nil {
		return nil
	}
	return heap.ObjectExtState(c.resolve).(*promiseResolvingState)
}

func isIntrinsicNative(o *heap.Object, n heap.Native) bool {
	if o == nil {
		return false
	}
	fn := heap.ObjectFn(o)
	return fn != nil && fn.Info() != nil && fn.Info().Native().Index() == n.Index()
}

func resolvingState(f *heap.Object) *promiseResolvingState {
	if !isIntrinsicNative(f, nativePromiseResolveFunction) && !isIntrinsicNative(f, nativePromiseRejectFunction) {
		return nil
	}
	return heap.ObjectExtState(f).(*promiseResolvingState)
}

// SetOnSettle registers cleanup for the function that consumes the collected elements.
// reject selects [[Reject]] for Promise.any and [[Resolve]] otherwise.
func (c *PromiseCapability) SetOnSettle(reject bool, f func()) {
	s := c.intrinsicState()
	if !c.intrinsic {
		sink := c.resolve
		if reject {
			sink = c.reject
		}
		s = resolvingState(sink)
		if s == nil {
			return
		}
	}
	if c.alreadyResolved || (s != nil && s.alreadyResolved) {
		f()
		return
	}
	c.onSettle = f
	if s != nil {
		s.watch(c)
	}
}

func (c *PromiseCapability) releaseCombinator(p poll.Poller) {
	var pacer poll.Pacer
	for c.pending != nil {
		pacer.Step(p)
		c.pending.detach(p)
		c.pending = c.pending.next
	}
	if f := c.onSettle; f != nil {
		c.onSettle = nil
		f()
	}
}

func (c *PromiseCapability) isAlreadyResolved() bool {
	s := c.intrinsicState()
	return c.alreadyResolved || (s != nil && s.alreadyResolved)
}

func (c *PromiseCapability) markResolved() (*heap.Object, *heap.RealmPart, bool) {
	if s := c.intrinsicState(); s != nil {
		return s.claim()
	}
	if c.alreadyResolved {
		return nil, nil, false
	}
	c.alreadyResolved = true
	realm := heap.ObjectCreationRealm(c.promise)
	c.releaseCombinator(&realm.Space.Poller)
	return c.promise, realm, true
}

// Promise returns the [[Promise]] of c.
func (c *PromiseCapability) Promise() heap.Value {
	return heap.RawObjectValue(c.promise)
}

type jobKind uint8

const (
	jobReaction jobKind = iota
	jobThenable
	jobResolve
	jobCallback
)

// job is a pending microtask.
type job struct {
	kind jobKind

	// rejected is set for a rejection reaction.
	rejected bool

	env      jobEnvelope
	reaction reactionAction

	// argument is the settlement value, rejection reason or thenable.
	argument heap.Value

	// promise is the promise to resolve in a thenable or resolve job.
	promise *heap.Object

	// callback is the selected reaction handler, the then method, or the callback of
	// [ExecutionContext.QueueMicrotask].
	callback *heap.Object
}

// IsPromise implements IsPromise.
func IsPromise(v heap.Value) bool {
	return v.IsObject() && heap.ObjectClass(heap.ValueRawObject(v)) == heap.ClassPromise
}

// PromiseStateOf returns the [[promiseState]] and the [[PromiseResult]] of the promise p.
func PromiseStateOf(p heap.Value) (promiseState, heap.Value) {
	d := promiseOf(heap.ValueRawObject(p))
	return d.state, d.result
}

func promiseOf(o *heap.Object) *promiseData {
	return heap.ObjectExtState(o).(*promiseData)
}

// NewPromiseObject returns a pending Promise object with the prototype proto.
func (cx *ExecutionContext) NewPromiseObject(proto *heap.Object) *heap.Object {
	return newPromiseObject(heap.RealmShapeFor(cx.realmPart, proto))
}

func newPromiseObject(s *heap.Shape) *heap.Object {
	w := &promiseObject{
		state: promiseData{
			result: heap.Undefined,
		},
	}
	return w.InitWithState(s, heap.ClassPromise, &w.state)
}

// promiseObject is a Promise object together with its state, so that creating one is a single
// allocation.
type promiseObject struct {
	propertyObject
	state promiseData
}

// NewIntrinsicPromiseCapability returns the capability of a new promise of %Promise%.
func (cx *ExecutionContext) NewIntrinsicPromiseCapability() *PromiseCapability {
	return cx.newIntrinsicCapability()
}

// newIntrinsicCapability returns the capability of a new promise of %Promise%,
// as NewPromiseCapability(%Promise%) does.
func (cx *ExecutionContext) newIntrinsicCapability() *PromiseCapability {
	proto := cx.Intrinsic(heap.IntrinsicPromisePrototype)
	return &PromiseCapability{
		promise:   newPromiseObject(heap.SpaceShapeForRealm(cx.space, proto, cx.realmPart)),
		intrinsic: true,
	}
}

// CreateResolvingFunctions implements CreateResolvingFunctions for the promise p.
// The result is a capability whose resolving functions are those functions.
func (cx *ExecutionContext) CreateResolvingFunctions(p *heap.Object) *PromiseCapability {
	c := &PromiseCapability{
		promise:   p,
		intrinsic: true,
	}
	cx.createResolvingFunctions(c)
	return c
}

func (cx *ExecutionContext) createResolvingFunctions(c *PromiseCapability) {
	s := &promiseResolvingState{
		alreadyResolved: c.alreadyResolved,
	}
	if !c.alreadyResolved {
		s.promise = c.promise
		s.realm = cx.realmPart
		if c.onSettle != nil || c.pending != nil {
			s.watch(c)
		}
	}
	c.resolve = cx.NewNativeWithState("", 1, nativePromiseResolveFunction, s)
	c.reject = cx.NewNativeWithState("", 1, nativePromiseRejectFunction, s)
}

// promiseResolveFunction is the code of the promise resolve functions. Their state is a
// *promiseResolvingState.
func promiseResolveFunction(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	s := cx.ActiveNativeState().(*promiseResolvingState)
	if p, realm, ok := s.claim(); ok {
		cx.resolvePromise(realm, p, argAt(args, 0))
	}
	return heap.Undefined
}

// promiseRejectFunction is the code of the promise reject functions. Their state is a
// *promiseResolvingState.
func promiseRejectFunction(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	s := cx.ActiveNativeState().(*promiseResolvingState)
	if p, _, ok := s.claim(); ok {
		cx.rejectPromise(p, argAt(args, 0))
	}
	return heap.Undefined
}

func argAt(args []heap.Value, i int) heap.Value {
	if i < len(args) {
		return args[i]
	}
	return heap.Undefined
}

// NewPromiseCapability implements NewPromiseCapability.
func (cx *ExecutionContext) NewPromiseCapability(c heap.Value) *PromiseCapability {
	ctor := heap.ValueRawObject(c)
	if ctor != nil && ctor == heap.RealmIntrinsic(cx.realmPart, heap.IntrinsicPromise) {
		return cx.newIntrinsicCapability()
	}
	if !c.IsObject() || !cx.IsConstructor(ctor) {
		cx.ThrowTypeError(cx.DisplayString(c) + " is not a constructor")
	}
	return cx.constructPromiseCapability(ctor)
}

func (cx *ExecutionContext) constructPromiseCapability(ctor *heap.Object) *PromiseCapability {
	fs := &resolvingFunctions{
		resolve: heap.Undefined,
		reject:  heap.Undefined,
	}
	defer fs.release()
	executor := cx.NewNativeWithState("", 2, nativeCapabilityExecutor, fs)
	p := cx.Construct(ctor, []heap.Value{heap.RawObjectValue(executor)}, ctor)
	if !fs.resolve.IsCallable() {
		cx.ThrowTypeError("promise capability resolve function is not callable")
	}
	if !fs.reject.IsCallable() {
		cx.ThrowTypeError("promise capability reject function is not callable")
	}
	return &PromiseCapability{
		promise: p,
		resolve: heap.ValueRawObject(fs.resolve),
		reject:  heap.ValueRawObject(fs.reject),
	}
}

// resolvingFunctions is the Record that NewPromiseCapability collects the resolving functions in.
type resolvingFunctions struct {
	resolve, reject heap.Value
	done            bool
}

// A saved executor only needs to remember which arguments were defined.
func (fs *resolvingFunctions) release() {
	fs.done = true
	if !fs.resolve.IsUndefined() {
		fs.resolve = heap.True
	}
	if !fs.reject.IsUndefined() {
		fs.reject = heap.True
	}
}

// capabilityExecutor is the code of the executors of NewPromiseCapability. Their state is a
// *resolvingFunctions.
func capabilityExecutor(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	fs := cx.ActiveNativeState().(*resolvingFunctions)
	if !fs.resolve.IsUndefined() {
		cx.ThrowTypeError("promise capability resolve function is already set")
	}
	if !fs.reject.IsUndefined() {
		cx.ThrowTypeError("promise capability reject function is already set")
	}
	fs.resolve, fs.reject = argAt(args, 0), argAt(args, 1)
	if fs.done {
		fs.release()
	}
	return heap.Undefined
}

// ensureResolvingFunctions materializes the deferred functions of an intrinsic capability.
func (ag *agent) ensureResolvingFunctions(c *PromiseCapability) {
	if c.resolve == nil {
		CreationContext(c.promise).createResolvingFunctions(c)
	}
}

// CapabilityResolve returns the [[Resolve]] function of c.
func (ag *agent) CapabilityResolve(c *PromiseCapability) heap.Value {
	ag.ensureResolvingFunctions(c)
	return heap.RawObjectValue(c.resolve)
}

// CapabilityReject returns the [[Reject]] function of c.
func (ag *agent) CapabilityReject(c *PromiseCapability) heap.Value {
	ag.ensureResolvingFunctions(c)
	return heap.RawObjectValue(c.reject)
}

// resolvingRealm returns the realm of an intrinsic capability's resolving functions.
func (c *PromiseCapability) resolvingRealm() *heap.RealmPart {
	if c.resolve != nil {
		// A thenable job creates its own resolving functions in the job's realm.
		return heap.ObjectFn(c.resolve).Info().Realm()
	}
	return heap.ObjectCreationRealm(c.promise)
}

// canSettleDirectly reports whether the intrinsic resolving functions run in the current realm.
func (c *PromiseCapability) canSettleDirectly(cx *ExecutionContext) bool {
	return c.intrinsic && (!cx.trackJobRealms || c.resolvingRealm() == cx.realmPart)
}

// ResolveCapability calls the [[Resolve]] function of c with v and returns its result.
func (cx *ExecutionContext) ResolveCapability(c *PromiseCapability, v heap.Value) heap.Value {
	if c.canSettleDirectly(cx) {
		if p, realm, ok := c.markResolved(); ok {
			cx.resolvePromise(realm, p, v)
		}
		return heap.Undefined
	}
	return cx.Call(heap.ValueRawObject(cx.CapabilityResolve(c)), heap.Undefined, v)
}

// CallCapabilityResolve calls the [[Resolve]] function of c with v and returns its result, as
// [ExecutionContext.ResolveCapability] does, and shows the frame of the function where the call
// can be observed.
func (cx *ExecutionContext) CallCapabilityResolve(c *PromiseCapability, v heap.Value) heap.Value {
	if c.canSettleDirectly(cx) {
		if c.isAlreadyResolved() {
			return heap.Undefined
		}
		if then, ok := cx.Quiet().ResolutionThen(c.promise, v); ok {
			if p, _, claimed := c.markResolved(); claimed {
				cx.resolvePromiseWithThen(p, v, then)
			}
			return heap.Undefined
		}
	}
	return cx.Call(heap.ValueRawObject(cx.CapabilityResolve(c)), heap.Undefined, v)
}

// RejectCapability calls the [[Reject]] function of c with v and returns its result.
func (cx *ExecutionContext) RejectCapability(c *PromiseCapability, v heap.Value) heap.Value {
	if c.canSettleDirectly(cx) {
		if p, _, ok := c.markResolved(); ok {
			cx.rejectPromise(p, v)
		}
		return heap.Undefined
	}
	return cx.Call(heap.ValueRawObject(cx.CapabilityReject(c)), heap.Undefined, v)
}

// IfAbruptRejectPromise implements IfAbruptRejectPromise for what f does: when f throws,
// it rejects c with the exception and reports false.
func (cx *ExecutionContext) IfAbruptRejectPromise(c *PromiseCapability, f func()) bool {
	if cx.protect(f) {
		return true
	}
	e := cx.thrown
	cx.thrown = heap.Undefined
	cx.RejectCapability(c, e)
	return false
}

// resolvePromise is what a promise resolve function does with resolution once it was not
// already resolved: the promise resolution procedure.
func (cx *ExecutionContext) resolvePromise(resolverRealm *heap.RealmPart, p *heap.Object, resolution heap.Value) {
	if heap.ValueRawObject(resolution) == p {
		cx.rejectPromise(p, executionContextOf(resolverRealm).NewError(ErrorKindType, "chaining cycle detected for promise"))
		return
	}
	if !resolution.IsObject() {
		cx.fulfillPromise(p, resolution)
		return
	}
	var then heap.Value
	if !cx.protect(func() {
		then = cx.GetV(resolution, cx.Key(heap.KeyThen))
	}) {
		e := cx.thrown
		cx.thrown = heap.Undefined
		cx.rejectPromise(p, e)
		return
	}
	cx.resolvePromiseWithThen(p, resolution, then)
}

// tryResolvePromise resolves p with v, or leaves p pending when resolution needs its caller's frame.
func (q quietJobs) tryResolvePromise(p *heap.Object, v heap.Value) bool {
	then, ok := q.cx.Quiet().ResolutionThen(p, v)
	if ok {
		q.cx.resolvePromiseWithThen(p, v, then)
	}
	return ok
}

// resolvePromiseWithThen is the part of resolvePromise after the read of then from resolution.
func (cx *ExecutionContext) resolvePromiseWithThen(p *heap.Object, resolution, then heap.Value) {
	if !then.IsCallable() {
		cx.fulfillPromise(p, resolution)
		return
	}
	cx.enqueueThenableJob(p, resolution, then)
}

// enqueueThenableJob enqueues NewPromiseResolveThenableJob with the current continuation data.
func (cx *ExecutionContext) enqueueThenableJob(p *heap.Object, thenable, then heap.Value) {
	cx.enqueuePromiseJob(job{
		kind:     jobThenable,
		env:      cx.promiseJobEnvelope(heap.ValueRawObject(then)),
		argument: thenable,
		promise:  p,
		callback: heap.ValueRawObject(then),
	})
}

func (d *promiseData) takeReactions() []pendingReaction {
	reactions := d.reactions
	d.reactions = nil
	d.detached = 0
	return reactions
}

// fulfillPromise implements FulfillPromise.
func (cx *ExecutionContext) fulfillPromise(p *heap.Object, v heap.Value) {
	d := promiseOf(p)
	reactions := d.takeReactions()
	d.result = v
	d.state = PromiseFulfilled
	cx.triggerPromiseReactions(reactions, v, false)
}

// rejectPromise implements RejectPromise.
func (cx *ExecutionContext) rejectPromise(p *heap.Object, reason heap.Value) {
	d := promiseOf(p)
	reactions := d.takeReactions()
	d.result = reason
	d.state = PromiseRejected
	if !d.isHandled {
		cx.hostPromiseRejectionTracker(p, false)
	}
	cx.triggerPromiseReactions(reactions, reason, true)
}

// triggerPromiseReactions implements TriggerPromiseReactions.
func (cx *ExecutionContext) triggerPromiseReactions(reactions []pendingReaction, arg heap.Value, rejected bool) {
	for i := range reactions {
		cx.PollAt(int64(i))
		if reactions[i].action.kind != reactionDetached {
			cx.enqueueReactionJob(&reactions[i], arg, rejected)
		}
	}
}

type combinatorReaction struct {
	reactionHandle
	// Promise.race handlers retain only the resolving functions. Keep the
	// weakly watched capability alive while an input can still react.
	owner *PromiseCapability
	next  *combinatorReaction
}

// InvokeCombinatorThen invokes then with the two handlers of a promise combinator.
func (cx *ExecutionContext) InvokeCombinatorThen(c *PromiseCapability, input, fulfilled, rejected heap.Value,
	nativeThen heap.Native, speciesConstructor func(*ExecutionContext, *heap.Object, *heap.Object) *heap.Object) {
	then := cx.GetV(input, cx.Key(heap.KeyThen))
	p, f := heap.ValueRawObject(input), heap.ValueRawObject(then)
	if !IsPromise(input) || !then.IsCallable() || !isIntrinsicNative(f, nativeThen) ||
		heap.ObjectFn(f).Info().Realm() != cx.realmPart || heap.PollerInterrupted(&cx.space.Poller) {
		cx.CallValue(then, input, fulfilled, rejected)
		return
	}

	// Only a shared intrinsic pair makes both handlers inert on the first call.
	var state *promiseResolvingState
	if !c.intrinsic {
		state = resolvingState(c.resolve)
		if state == nil || state != resolvingState(c.reject) {
			cx.CallValue(then, input, fulfilled, rejected)
			return
		}
	}

	// SpeciesConstructor can run user code, including settling either promise.
	cx.pushNative(f, input, nil)
	ctor := cx.Intrinsic(heap.IntrinsicPromise)
	species := speciesConstructor(cx, p, ctor)
	switch {
	case species != ctor:
		derived := cx.NewPromiseCapability(heap.RawObjectValue(species))
		cx.PerformPromiseThen(input, fulfilled, rejected, derived)
	case promiseOf(p).state != promisePending:
		// Settled inputs enqueue a job immediately and need no detachable handle.
		cx.PerformPromiseThen(input, fulfilled, rejected, cx.newIntrinsicCapability())
	default:
		if c.intrinsic {
			state = c.intrinsicState()
		}
		cx.addCombinatorReaction(c, state, p, fulfilled, rejected)
	}
	cx.popNative()
}

func (cx *ExecutionContext) addCombinatorReaction(c *PromiseCapability, state *promiseResolvingState, p *heap.Object, fulfilled, rejected heap.Value) {
	if c.alreadyResolved || (state != nil && state.alreadyResolved) {
		promiseOf(p).isHandled = true
		return
	}
	if state != nil && c.onSettle == nil && c.pending == nil {
		state.watch(c)
	}
	h := &combinatorReaction{
		owner: c,
		next:  c.pending,
	}
	c.pending = h
	cx.addHandlerReaction(p, fulfilled, rejected, nil, &h.reactionHandle)
}

// PerformPromiseThen implements PerformPromiseThen for the promise p. c is nil when
// the result capability is undefined, and the result is then undefined.
func (cx *ExecutionContext) PerformPromiseThen(p heap.Value, onFulfilled, onRejected heap.Value, c *PromiseCapability) heap.Value {
	cx.addHandlerReaction(heap.ValueRawObject(p), onFulfilled, onRejected, c, nil)
	if c == nil {
		return heap.Undefined
	}
	return heap.RawObjectValue(c.promise)
}

func (cx *ExecutionContext) addHandlerReaction(p *heap.Object, onFulfilled, onRejected heap.Value, c *PromiseCapability, handle *reactionHandle) {
	r := pendingReaction{
		handle: handle,
		action: reactionAction{
			kind:       reactionHandlers,
			capability: c,
		},
		env: jobEnvelope{
			continuationData: cx.continuationData,
		},
	}
	if onFulfilled.IsCallable() {
		r.onFulfilled = heap.ValueRawObject(onFulfilled)
	}
	if onRejected.IsCallable() {
		r.onRejected = heap.ValueRawObject(onRejected)
	}
	cx.addReaction(p, &r)
}

// addReaction returns the pending slot or -1 if the job was queued immediately.
func (cx *ExecutionContext) addReaction(p *heap.Object, r *pendingReaction) int {
	d := promiseOf(p)
	switch d.state {
	case promisePending:
		if r.handle != nil {
			r.handle.data = weak.Make(d)
			r.handle.index = len(d.reactions)
		}
		d.reactions = append(d.reactions, *r)
		d.isHandled = true
		return len(d.reactions) - 1
	case PromiseFulfilled:
		cx.enqueueReactionJob(r, d.result, false)
	case PromiseRejected:
		if !d.isHandled {
			cx.hostPromiseRejectionTracker(p, true)
		}
		cx.enqueueReactionJob(r, d.result, true)
	}
	d.isHandled = true
	return -1
}

func (cx *ExecutionContext) addNativeReaction(p *heap.Object, handler awaitHandler) int {
	return cx.addReaction(p, &pendingReaction{
		action: reactionAction{
			kind:   reactionNative,
			target: handler,
		},
		env: cx.currentJobEnvelope(),
	})
}

// A detachable reaction points back to its handle so compaction can move it.
// The waiter must not keep a completed input and its result alive.
type reactionHandle struct {
	data  weak.Pointer[promiseData]
	index int
}

func (h *reactionHandle) detach(p poll.Poller) {
	d := h.data.Value()
	h.data = weak.Pointer[promiseData]{}
	if d == nil || d.state != promisePending {
		return
	}
	d.reactions[h.index] = pendingReaction{
		action: reactionAction{
			kind: reactionDetached,
		},
	}
	d.detached++
	var pacer poll.Pacer
	for len(d.reactions) > 0 && d.reactions[len(d.reactions)-1].action.kind == reactionDetached {
		pacer.Step(p)
		d.reactions = d.reactions[:len(d.reactions)-1]
		d.detached--
	}
	if n := len(d.reactions); n >= 8 && d.detached >= n-d.detached {
		d.compactReactions(p)
	}
	d.reactions = poll.ShrinkSlice(p, d.reactions, 16)
}

func (d *promiseData) compactReactions(p poll.Poller) {
	var pacer poll.Pacer
	var live int
	for i := range d.reactions {
		pacer.Step(p)
		r := &d.reactions[i]
		if r.action.kind == reactionDetached {
			continue
		}
		if r.handle != nil {
			r.handle.index = live
		}
		d.reactions[live] = *r
		live++
	}
	poll.Clear(p, d.reactions[live:])
	d.reactions = d.reactions[:live]
	d.detached = 0
}

type promiseWaiter struct {
	capability *PromiseCapability
	remaining  int
	pending    []reactionHandle
}

func (cx *ExecutionContext) waitForAll(c *PromiseCapability, promises []*heap.Object) {
	w := &promiseWaiter{
		capability: c,
		remaining:  len(promises),
		// Each reaction needs a stable address for its handle.
		pending: make([]reactionHandle, len(promises)),
	}
	handler := w.settle
	for i, p := range promises {
		cx.PollAt(int64(i))
		if index := cx.addNativeReaction(p, handler); index >= 0 {
			d := promiseOf(p)
			w.pending[i] = reactionHandle{
				data:  weak.Make(d),
				index: index,
			}
			d.reactions[index].handle = &w.pending[i]
		}
	}
}

func (w *promiseWaiter) settle(cx *ExecutionContext, v heap.Value, rejected bool) {
	c := w.capability
	if c == nil {
		// This reaction was already queued when another input rejected.
		return
	}
	w.remaining--
	if !rejected && w.remaining != 0 {
		return
	}
	w.capability = nil
	if rejected {
		for i := len(w.pending) - 1; i >= 0; i-- {
			cx.PollStep()
			w.pending[i].detach(cx)
		}
	}
	w.pending = nil
	if rejected {
		cx.RejectCapability(c, v)
	} else {
		cx.ResolveCapability(c, heap.Undefined)
	}
}

// enqueueReactionJob implements NewPromiseReactionJob and HostEnqueuePromiseJob.
func (cx *ExecutionContext) enqueueReactionJob(r *pendingReaction, arg heap.Value, rejected bool) {
	handler, other := r.onFulfilled, r.onRejected
	if rejected {
		handler, other = other, handler
	}
	env := r.env
	if r.action.kind == reactionHandlers {
		// The host uses the other handler's realm for an absent handler,
		// falling back to the enqueueing realm when both are absent.
		callback := handler
		if callback == nil {
			callback = other
		}
		env = env.withContext(cx.promiseJobContext(callback))
	}
	cx.enqueuePromiseJob(job{
		kind:     jobReaction,
		env:      env,
		reaction: r.action,
		rejected: rejected,
		argument: arg,
		callback: handler,
	})
}

// PromiseResolve implements PromiseResolve for the constructor c.
func (cx *ExecutionContext) PromiseResolve(c *heap.Object, x heap.Value) heap.Value {
	if IsPromise(x) {
		if ctor := cx.GetV(x, cx.Key(heap.KeyConstructor)); heap.ValueRawObject(ctor) == c {
			return x
		}
	}
	pc := cx.NewPromiseCapability(heap.RawObjectValue(c))
	cx.CallCapabilityResolve(pc, x)
	return heap.RawObjectValue(pc.promise)
}

// Await implements Await for a built-in async function: k continues the function in
// a later job with the value that v settles to. An exception that PromiseResolve throws
// propagates, and k is not called then.
func (cx *ExecutionContext) Await(v heap.Value, k awaitHandler) {
	cx.awaitValue(v, reactionAction{
		kind:   reactionNative,
		target: k,
	})
}

// tryAwait suspends g in its own realm on v, or leaves the exception pending if PromiseResolve
// throws.
func (g *generator) tryAwait(v heap.Value, kind reactionKind) bool {
	cx := g.bodyContext()
	action := reactionAction{
		kind:   kind,
		target: g,
	}
	if cx.quietJobs().tryAwait(v, action) {
		return true
	}
	// A property read sees the suspended function, including when a return
	// request resumes an async generator at yield.
	return cx.protect(func() {
		g.underFrame(func() {
			cx.awaitValue(v, action)
		})
	})
}

// tryAwait registers action for v, or does nothing and returns false when a property read can run code.
func (q quietJobs) tryAwait(v heap.Value, action reactionAction) bool {
	cx := q.cx
	r := pendingReaction{
		action: action,
		env:    cx.currentJobEnvelope(),
	}
	if IsPromise(v) {
		ctor := heap.RealmLookupDataSlot(cx.realmPart, heap.ValueRawObject(v), cx.Key(heap.KeyConstructor))
		if ctor.Holder() == nil {
			return false
		}
		promiseCtor := heap.RealmIntrinsic(cx.realmPart, heap.IntrinsicPromise)
		if promiseCtor != nil && heap.ValueRawObject(ctor.Value()) == promiseCtor {
			cx.addReaction(heap.ValueRawObject(v), &r)
			return true
		}
	}
	then, ok := cx.Quiet().PromiseThen(v)
	if !ok {
		return false
	}
	if then.IsCallable() {
		proto := heap.RealmIntrinsic(cx.realmPart, heap.IntrinsicPromisePrototype)
		if proto == nil {
			// awaitValue can initialize the Promise family.
			return false
		}
		p := cx.NewPromiseObject(proto)
		cx.enqueueThenableJob(p, v, then)
		cx.addReaction(p, &r)
	} else {
		// PromiseResolve would immediately fulfill with v.
		cx.enqueueReactionJob(&r, v, false)
	}
	return true
}

// awaitValue performs PromiseResolve and registers the implicit handlers for an await.
func (cx *ExecutionContext) awaitValue(v heap.Value, action reactionAction) {
	var p *heap.Object
	var rejected bool
	switch {
	case IsPromise(v):
		if ctor := cx.GetV(v, cx.Key(heap.KeyConstructor)); heap.ValueRawObject(ctor) == cx.Intrinsic(heap.IntrinsicPromise) {
			p = heap.ValueRawObject(v)
		} else {
			p = cx.NewPromiseObject(cx.Intrinsic(heap.IntrinsicPromisePrototype))
			cx.resolvePromise(cx.realmPart, p, v)
		}
	case v.IsObject():
		var then heap.Value
		if e, ok := cx.Completion(func() {
			then = cx.GetV(v, cx.Key(heap.KeyThen))
		}); !ok {
			v, rejected = e, true
		} else if then.IsCallable() {
			p = cx.NewPromiseObject(cx.Intrinsic(heap.IntrinsicPromisePrototype))
			cx.enqueueThenableJob(p, v, then)
		}
	}
	r := pendingReaction{
		action: action,
		env:    cx.currentJobEnvelope(),
	}
	if p != nil {
		cx.addReaction(p, &r)
		return
	}
	// PromiseResolve would have settled immediately with v.
	cx.enqueueReactionJob(&r, v, rejected)
}

// hostPromiseRejectionTracker implements HostPromiseRejectionTracker. handle selects
// the "handle" operation, and the "reject" operation otherwise.
//
// The promises that are rejected without a handler when the job queue is drained are
// the unhandled rejections, which notifyRejectedPromises reports.
func (ag *agent) hostPromiseRejectionTracker(p *heap.Object, handle bool) {
	if !handle {
		ag.rejections.add(p)
		return
	}
	ag.rejections.remove(ag, p)
}

// unhandledRejectionFunc is the type of the function that is told about a promise that was
// rejected with reason and has no handler.
type unhandledRejectionFunc func(cx *ExecutionContext, promise, reason heap.Value)

// SetHostUnhandledRejection sets f as the function that is told about the unhandled
// rejections, in the order of rejection, after the jobs ran. f may call into ag. Without
// one, the unhandled rejections are discarded.
func (ag *agent) SetHostUnhandledRejection(f unhandledRejectionFunc) {
	ag.rejections.setNotify(f)
}

// DeferUnhandledRejections postpones rejection reports across job checkpoints.
func (ag *agent) DeferUnhandledRejections() {
	ag.rejections.deferReports()
}

// TakeUnhandledRejection ends deferral, returning the first unhandled reason and clearing all reports.
func (ag *agent) TakeUnhandledRejection() (heap.Value, bool) {
	p := ag.rejections.endDeferral(ag)
	if p == nil {
		return heap.Undefined, false
	}
	return promiseOf(p).result, true
}

// smallRejections is the number of tracked rejected promises up to which removal scans linearly
// without allocating an index map.
const smallRejections = 8

// maxIdleRejections is the slice capacity up to which rejectionTracker keeps its backing array on reset.
const maxIdleRejections = 1024

// rejectionTracker holds the rejected promises without a handler.
type rejectionTracker struct {
	// promises are the rejected promises without a handler, in the order of rejection, among
	// nil entries left by removals.
	promises []*heap.Object

	// live is the number of non-nil entries in promises.
	live int

	// index maps each live promise to its index in promises once len(promises) exceeds smallRejections.
	index map[*heap.Object]int

	// notify is the function that is told about the unhandled rejections, or nil.
	notify unhandledRejectionFunc

	// generation is incremented whenever notify is cleared to nil, invalidating in-flight batches.
	generation uint64

	// deferred keeps pending rejections across job checkpoints.
	deferred bool
}

func (t *rejectionTracker) setNotify(f unhandledRejectionFunc) {
	t.notify = f
	if f == nil {
		t.generation++
		if !t.deferred {
			t.reset()
		}
	}
}

func (t *rejectionTracker) add(p *heap.Object) {
	idx := len(t.promises)
	t.promises = append(t.promises, p)
	t.live++
	if t.index != nil {
		t.index[p] = idx
	} else if len(t.promises) > smallRejections {
		t.index = make(map[*heap.Object]int, len(t.promises))
		for i, q := range t.promises {
			if q != nil {
				t.index[q] = i
			}
		}
	}
}

// remove removes p, if it is there.
func (t *rejectionTracker) remove(poller poll.Poller, p *heap.Object) {
	if t.live == 0 {
		return
	}
	if last := len(t.promises) - 1; t.promises[last] == p {
		t.promises = heap.WithoutLast(t.promises)
	} else if t.index != nil {
		i, ok := t.index[p]
		if !ok {
			return
		}
		t.promises[i] = nil
	} else {
		i := slices.Index(t.promises, p)
		if i < 0 {
			return
		}
		t.promises[i] = nil
	}
	delete(t.index, p)
	t.live--
	// Tail removals reduce the length while retaining both the array and the index.
	if t.live == 0 {
		t.reset()
	} else if (cap(t.promises) > smallRejections && t.live <= cap(t.promises)/4) ||
		(len(t.promises) >= maxIdleRejections && t.live <= len(t.promises)/2) {
		t.compact(poller)
	}
}

func (t *rejectionTracker) compact(poller poll.Poller) {
	compacted := poll.MakeSliceCap[*heap.Object](poller, 0, t.live)
	var index map[*heap.Object]int
	if t.index != nil {
		index = poll.MakeMap[*heap.Object, int](poller, t.live)
	}
	var pacer poll.Pacer
	for _, p := range t.promises {
		pacer.Step(poller)
		if p != nil {
			if index != nil {
				index[p] = len(compacted)
			}
			compacted = append(compacted, p)
		}
	}
	t.promises = compacted
	t.index = index
}

// reset removes all the promises.
func (t *rejectionTracker) reset() {
	t.promises = heap.Truncated(t.promises, 0)
	t.live = 0
	t.index = nil
	if cap(t.promises) > maxIdleRejections {
		t.promises = nil
	}
}

// deferReports keeps the promises from takeForReport until endDeferral.
func (t *rejectionTracker) deferReports() {
	t.deferred = true
}

// endDeferral ends the deferral of the reports and removes all the promises. It returns the first
// one, or nil when there is none.
func (t *rejectionTracker) endDeferral(poller poll.Poller) *heap.Object {
	if t.live == 0 {
		t.deferred = false
		t.reset()
		return nil
	}
	var p *heap.Object
	var pacer poll.Pacer
	for _, q := range t.promises {
		pacer.Step(poller)
		if q != nil {
			p = q
			break
		}
	}
	t.deferred = false
	t.reset()
	return p
}

func (t *rejectionTracker) hasReportable() bool {
	return t.live > 0 && !t.deferred && t.notify != nil
}

// takeForReport removes and returns the promises to report, in the order of rejection. There is
// none while the reports are deferred. Without a function to tell, the promises are discarded.
func (t *rejectionTracker) takeForReport(poller poll.Poller) []*heap.Object {
	if t.live == 0 || t.deferred {
		return nil
	}
	if t.notify == nil {
		t.reset()
		return nil
	}
	t.index = nil
	if t.live < len(t.promises) {
		t.compact(poller)
	}
	promises := t.promises
	t.promises = nil
	t.live = 0
	return promises
}

// maxIdleJobs is the number of jobs that the storage of the job queue keeps room for when the
// queue drains.
const maxIdleJobs = 1024

// jobQueue is a queue of pending microtasks.
type jobQueue struct {
	// jobs holds the pending jobs from head on.
	jobs []job
	head int
}

func (q *jobQueue) isEmpty() bool {
	return q.head >= len(q.jobs)
}

func (q *jobQueue) enqueue(j job) {
	q.jobs = append(q.jobs, j)
}

// dequeue removes and returns the oldest job. The queue must not be empty.
func (q *jobQueue) dequeue(p *heap.Poller) job {
	if q.head >= maxIdleJobs && q.head*2 >= len(q.jobs) {
		n := len(q.jobs) - q.head
		if n < cap(q.jobs)/4 {
			jobs := poll.MakeSliceCap[job](p, n, 2*n)
			heap.Copy(p, jobs, q.jobs[q.head:])
			q.jobs = jobs
			q.head = 0
		} else {
			heap.Copy(p, q.jobs[:n], q.jobs[q.head:])
			old := q.jobs[n:]
			q.jobs = q.jobs[:n]
			q.head = 0
			heap.Clear(p, old)
		}
	}
	j := q.jobs[q.head]
	q.jobs[q.head] = job{}
	q.head++
	if q.isEmpty() {
		if cap(q.jobs) > maxIdleJobs {
			q.jobs = nil
		} else {
			q.jobs = q.jobs[:0]
		}
		q.head = 0
	}
	return j
}

// promiseJobContext implements the GetFunctionRealm step of both promise job constructors.
func (cx *ExecutionContext) promiseJobContext(callback *heap.Object) *ExecutionContext {
	if cx.trackJobRealms && callback != nil {
		if r := cx.functionRealmOrNil(callback); r != nil {
			return executionContextOf(r)
		}
		// A revoked proxy gets its TypeError from the realm creating the job.
	}
	return cx
}

func (ag *agent) enqueuePromiseJob(j job) {
	if j.env.hasDetachedGlobal() {
		return
	}
	ag.jobs.enqueue(j)
}

// QueueMicrotask queues a call to callback with no arguments and reports an exception
// in the callback's creation realm.
// It throws a TypeError if callback is not callable.
func (cx *ExecutionContext) QueueMicrotask(callback heap.Value) {
	if !callback.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(callback) + " is not a function")
	}
	if cx.hasDetachedGlobal(cx.realm) {
		return
	}
	cx.jobs.enqueue(job{
		kind:     jobCallback,
		env:      cx.contextJobEnvelope(CreationContext(heap.ValueRawObject(callback))),
		callback: heap.ValueRawObject(callback),
	})
}

func (j *job) run(cx *ExecutionContext) {
	switch j.kind {
	case jobCallback:
		if thrown, ok := cx.Completion(func() {
			cx.Call(j.callback, heap.Undefined)
		}); !ok {
			cx.reportUncaughtException(thrown, cx.thrownAt)
		}
		return
	case jobResolve:
		cx.resolvePromise(cx.realmPart, j.promise, j.argument)
		return
	case jobThenable:
		cx.protect(func() {
			cx.promiseResolveThenableJob(j.promise, j.argument, j.callback)
		})
		cx.thrown = heap.Undefined
		return
	}
	r := &j.reaction
	switch r.kind {
	case reactionAwait:
		mode := ResumeNext
		if j.rejected {
			mode = ResumeThrow
		}
		r.target.(*generator).resumeAfterAwait(cx, mode, j.argument)
		return
	case reactionAwaitReturn:
		mode := ResumeReturn
		if j.rejected {
			mode = ResumeThrow
		}
		r.target.(*generator).resumeAfterAwait(cx, mode, j.argument)
		return
	case reactionAsyncGeneratorReturn:
		g := r.target.(*generator)
		// A completed return resumes the handler created by the draining context.
		g.completeAsyncStep(cx, j.argument, j.rejected, true)
		g.drainAsyncQueue(cx)
		return
	}
	cx.protect(func() {
		cx.promiseReactionJob(j)
	})
	cx.thrown = heap.Undefined
}

// promiseReactionJob is the job of NewPromiseReactionJob.
func (cx *ExecutionContext) promiseReactionJob(j *job) {
	r, arg, rejected := &j.reaction, j.argument, j.rejected
	switch r.kind {
	case reactionNative:
		r.target.(awaitHandler)(cx, arg, rejected)
		return
	case reactionModule:
		m := r.target.(*Module)
		if rejected {
			cx.asyncModuleExecutionRejected(m, arg)
			return
		}
		cx.asyncModuleExecutionFulfilled(m)
		return
	case reactionUnwrap:
		if !rejected {
			cx.CallCapabilityResolve(r.capability, cx.CreateIterResultObject(arg, r.done))
			return
		}
		if it, ok := r.target.(*heap.Object); ok && it != nil {
			cx.iteratorClose(heap.RawObjectValue(it), true)
		}
		cx.RejectCapability(r.capability, arg)
		return
	}
	result := arg
	abrupt := rejected
	if j.callback != nil {
		abrupt = !cx.protect(func() {
			result = cx.Call(j.callback, heap.Undefined, arg)
		})
		if abrupt {
			result = cx.thrown
			cx.thrown = heap.Undefined
		}
	}
	if r.capability == nil {
		return
	}
	if abrupt {
		cx.RejectCapability(r.capability, result)
	} else {
		cx.CallCapabilityResolve(r.capability, result)
	}
}

// promiseResolveThenableJob is the job of NewPromiseResolveThenableJob.
func (cx *ExecutionContext) promiseResolveThenableJob(p *heap.Object, thenable heap.Value, then *heap.Object) {
	c := cx.CreateResolvingFunctions(p)
	if !cx.protect(func() {
		cx.Call(then, thenable, heap.RawObjectValue(c.resolve), heap.RawObjectValue(c.reject))
	}) {
		cx.RejectCapability(c, cx.takeThrown())
	}
}

// runJobs runs the pending jobs, the timeout jobs of the expired waiters and the resolve jobs of
// the waiters that other agents notified until none is left, and then the cleanup callbacks of
// FinalizationRegistry objects. It does nothing unless it is called by the outermost call
// into the engine, as jobs only run when no other JavaScript is running.
func (cx *ExecutionContext) runJobs() {
	if cx.entered.Load() != 1 || cx.awaiting.Load() {
		return
	}
	for {
		ready := cx.asyncWorkReadiness()
		if !ready.hasImmediateWork() && !ready.hasDeadline {
			return
		}
		for {
			const expireWaitersInterval = 64
			var jobCount int
			for !cx.jobs.isEmpty() {
				if heap.PollerInterrupted(&cx.space.Poller) {
					cx.Poll()
				}
				j := cx.jobs.dequeue(&cx.Poller)
				cx.jobsRan = true
				// Detachment drops microtasks even if they were already queued.
				if j.kind == jobResolve {
					j.env.enter(j.run)
				} else {
					j.env.runIfAttached(j.run)
				}
				heap.SpaceClearKeptObjects(cx.space)
				cx.clearStale()
				// Notifications and timeouts run as soon as they are ready, even while promise
				// jobs keep queuing more. Notifications are taken before timeouts so an arrived
				// notification is delivered before a later timeout.
				cx.receiveNotifications()
				cx.pruneOrphanWaiters()
				jobCount++
				if cx.asyncWaiters.hasDeadline() && (heap.SpaceHasHostClock(cx.space) || jobCount&(expireWaitersInterval-1) == 0) {
					cx.expireWaiters()
				}
			}
			cx.receiveNotifications()
			if cx.asyncWaiters.hasDeadline() {
				cx.expireWaiters()
				cx.receiveNotifications()
			}
			if cx.jobs.isEmpty() && cx.mailbox.isEmpty() {
				break
			}
		}
		ready = cx.asyncWorkReadiness()
		// The reports can queue jobs and reject promises.
		if ready.hasRejections && cx.notifyRejectedPromises() {
			cx.jobsRan = true
			heap.SpaceClearKeptObjects(cx.space)
			cx.clearStale()
			continue
		}
		heap.SpaceClearKeptObjects(cx.space)
		cx.clearStale()
		if !ready.hasFinalizations || !cx.runFinalizationCleanups() {
			if !cx.asyncWorkReadiness().hasImmediateWork() {
				return
			}
			continue
		}
		cx.jobsRan = true
	}
}

// notifyRejectedPromises reports the unhandled rejections and removes them, the way the
// HTML standard notifies about rejected promises. It reports whether there were any to
// report.
func (cx *ExecutionContext) notifyRejectedPromises() bool {
	t := &cx.rejections
	if t.live == 0 {
		return false
	}
	// Promises rejected by the reports are added to a new list, and reported next.
	gen := t.generation
	promises := t.takeForReport(cx)
	for i, p := range promises {
		cx.PollAt(int64(i))
		// An earlier report can handle p.
		d := promiseOf(p)
		if d.isHandled {
			continue
		}
		// An earlier report can also remove the function.
		if t.notify == nil || t.generation != gen {
			break
		}
		if heap.PollerInterrupted(&cx.space.Poller) {
			cx.Poll()
		}
		t.notify(cx, heap.RawObjectValue(p), d.result)
		cx.ResumeInterruption()
		if heap.PollerInterrupted(&cx.space.Poller) {
			cx.Poll()
		}
	}
	return len(promises) != 0
}
