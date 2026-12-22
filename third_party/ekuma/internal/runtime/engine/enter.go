// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"crypto/subtle"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/xerrors"
)

// hostContext is the host state in effect during an entry into the agent.
type hostContext struct {
	continuationData any

	// enteredRealm stays fixed across ordinary cross-realm calls.
	enteredRealm *realm
}

// jobEnvelope bundles the execution realm and captured continuation data for an asynchronous
// job, cleanup callback, or module resumption.
type jobEnvelope struct {
	context          *ExecutionContext
	continuationData any
}

func (cx *ExecutionContext) currentJobEnvelope() jobEnvelope {
	return jobEnvelope{
		context:          cx,
		continuationData: cx.continuationData,
	}
}

func (cx *ExecutionContext) contextJobEnvelope(target *ExecutionContext) jobEnvelope {
	return jobEnvelope{
		context:          target,
		continuationData: cx.continuationData,
	}
}

func (cx *ExecutionContext) promiseJobEnvelope(callback *heap.Object) jobEnvelope {
	return jobEnvelope{
		context:          cx.promiseJobContext(callback),
		continuationData: cx.continuationData,
	}
}

func (e jobEnvelope) withContext(target *ExecutionContext) jobEnvelope {
	return jobEnvelope{
		context:          target,
		continuationData: e.continuationData,
	}
}

func (e jobEnvelope) forCallback(callback *heap.Object) jobEnvelope {
	return e.withContext(e.context.promiseJobContext(callback))
}

func (e jobEnvelope) hasDetachedGlobal() bool {
	return e.context.trackJobRealms && e.context.hasDetachedGlobal(e.context.realm)
}

// enter installs the envelope's host state across calls in its execution realm.
func (e jobEnvelope) enter(f func(cx *ExecutionContext)) {
	cx := e.context
	// The outer host call already entered the only realm in a single-realm agent.
	if cx.trackJobRealms {
		caller := cx.activate()
		entered := cx.enteredRealm
		cx.enteredRealm = cx.realm
		defer func() {
			cx.enteredRealm = entered
			caller.activate()
		}()
	}
	previous := cx.continuationData
	cx.continuationData = e.continuationData
	defer cx.SetContinuationData(previous)
	f(cx)
}

// runIfAttached runs f inside e when its realm is attached, and reports whether f ran.
func (e jobEnvelope) runIfAttached(f func(cx *ExecutionContext)) bool {
	if e.hasDetachedGlobal() {
		return false
	}
	e.enter(f)
	return true
}

// enter runs f as a call from Go and drains jobs at the outermost boundary, including
// after a JavaScript exception.
//
// An interruption or internal failure stops the entire chain of calls.
func (cx *ExecutionContext) enter(f func() heap.Value) (result heap.Value, err error) {
	return cx.enterWithJobs(f, true)
}

// enterNoJobs runs f as a call from Go without draining jobs or reporting uncaught exceptions.
func (cx *ExecutionContext) enterNoJobs(f func() heap.Value) (result heap.Value, err error) {
	return cx.enterWithJobs(f, false)
}

func (cx *ExecutionContext) enterWithJobs(f func() heap.Value, drainJobs bool) (result heap.Value, err error) {
	if previous := cx.activate(); previous != cx {
		defer previous.activate()
	}
	if cx.entered.Load() > 0 {
		return cx.enterBoundary(f, drainJobs)
	}
	cx.enteredRealm = cx.realm
	cx.captureThrowSites = drainJobs && cx.realm.exceptionReporter != nil
	defer func() {
		cx.enteredRealm = nil
		cx.captureThrowSites = false
		cx.thrownAt = throwSite{}
	}()
	// Data independent timing stays enabled for the goroutine across rescheduling, so the
	// nested calls need nothing more.
	subtle.WithDataIndependentTiming(func() {
		result, err = cx.enterBoundary(f, drainJobs)
	})
	return result, err
}

// parsePoll returns the poller of a parse, which calls poller. While JavaScript is running,
// it also stops the parse at an interruption.
func (cx *ExecutionContext) parsePoll(poller poll.Poller) poll.Poller {
	if !cx.Running() {
		// An interruption ends a call from Go, and there is none outside running JavaScript.
		return poller
	}
	if poller == nil {
		return cx
	}
	return poll.Func(func() {
		cx.Poll()
		poller.Poll()
	})
}

// runningPoll returns cx while JavaScript is running, or nil otherwise.
func (cx *ExecutionContext) runningPoll() poll.Poller {
	if cx.Running() {
		return cx
	}
	return nil
}

// enterBoundary implements [ExecutionContext.enter] and [ExecutionContext.enterNoJobs].
func (cx *ExecutionContext) enterBoundary(f func() heap.Value, drainJobs bool) (result heap.Value, err error) {
	wasRunning := cx.Running()
	outermost := cx.entered.Add(1) == 1
	if !outermost {
		cx.entryFrames = append(cx.entryFrames, len(cx.frames))
		cx.entryNatives = append(cx.entryNatives, len(cx.natives))
	}
	var completed bool
	defer func() {
		if !outermost {
			cx.entryFrames = cx.entryFrames[:len(cx.entryFrames)-1]
			cx.entryNatives = cx.entryNatives[:len(cx.entryNatives)-1]
		}
		if !completed {
			cx.activate()
			r := recover()
			var finalize func() error
			if !wasRunning {
				finalize = cx.prepareOutermostFailure(r)
			} else {
				cx.prepareNestedFailure(r)
			}
			cx.entered.Add(-1)
			if !wasRunning {
				result, err = heap.Undefined, finalize()
				return
			}
			if r != nil {
				panic(r)
			}
			return
		}
		// The cache sweep can poll and interrupt an otherwise completed call.
		defer func() {
			cx.entered.Add(-1)
			if !wasRunning && cx.unusable.Load() {
				cx.Discard()
			}
		}()
		if outermost {
			heap.SpaceClearKeptObjects(cx.space)
			heap.SpaceReleaseTransCache(cx.space)
			cx.clearStale()
			cx.releaseFrames()
			cx.releaseStack()
			if cx.jobs.isEmpty() {
				heap.SpaceSweepStale(cx.space)
				if !cx.unusable.Load() && cx.compiledCaches.needsEpochSweep() {
					cx.protect(func() {
						cx.compiledCaches.sweep(cx)
					})
				}
			}
		}
	}()
	// A nested call cannot resume a stopped execution.
	cx.ResumeInterruption()
	if !drainJobs {
		if !cx.protect(func() {
			result = f()
		}) {
			result, err = heap.Undefined, cx.takeException()
		}
		cx.ResumeInterruption()
		completed = true
		return result, err
	}
	ok := cx.protect(func() {
		result = f()
	})
	cx.ResumeInterruption()
	var thrown heap.Value
	if !ok {
		thrown = cx.takeThrown()
		if outermost {
			cx.reportUncaughtException(thrown, cx.thrownAt)
		}
	}
	if outermost {
		heap.SpaceClearKeptObjects(cx.space)
		cx.clearStale()
		if !cx.protect(func() {
			cx.runJobs()
		}) {
			cx.ResumeInterruption()
			result, err = heap.Undefined, cx.takeException()
			completed = true
			return result, err
		}
		cx.ResumeInterruption()
	}
	if !ok {
		result, err = heap.Undefined, heap.SpaceErrorOf(cx.space, thrown)
	}
	completed = true
	return result, err
}

// EnterPoll marks a host-side context-aware call that recovers interruption signals.
func (h *Host) EnterPoll() {
	h.pollDepth++
}

// LeavePoll ends a host-side context-aware call started with [Host.EnterPoll].
func (h *Host) LeavePoll() {
	h.pollDepth--
}

// canPoll reports whether interruption polling is active for cx.
func (cx *ExecutionContext) canPoll() bool {
	return cx.pollDepth > 0
}

// prepareNestedFailure records a nested failure before decrementing entered.
func (ag *agent) prepareNestedFailure(r any) {
	switch v := r.(type) {
	case *heap.InterruptSignal:
		if heap.PollerOwnsInterrupt(&ag.space.Poller, v) {
			return
		}
	case *xerrors.InternalError:
		if v.Claim(ag.id) {
			ag.failure.Store(v)
			return
		}
	}
	ag.unusable.Store(true)
	ag.mailbox.poke()
}

// prepareOutermostFailure cleans up the agent stack while entered > 0 so it cannot race with a
// concurrent Discard, and returns a finalizer to run after entered is decremented.
func (ag *agent) prepareOutermostFailure(r any) func() error {
	ag.discardStack(true)
	switch v := r.(type) {
	case *heap.InterruptSignal:
		if heap.PollerOwnsInterrupt(&ag.space.Poller, v) {
			heap.PollerClearRaised(&ag.space.Poller)
			if ag.recoverableInterrupt.Load() {
				return func() error {
					return &InterruptedError{
						Cause: v.Cause,
					}
				}
			}
			ag.unusable.Store(true)
			return func() error {
				ag.Discard()
				return &InterruptedError{
					Cause: v.Cause,
				}
			}
		}
	case *xerrors.InternalError:
		if v.Claim(ag.id) {
			ag.failure.Store(nil)
			ag.unusable.Store(true)
			return func() error {
				ag.Discard()
				return v
			}
		}
	}
	ag.unusable.Store(true)
	return func() error {
		ag.Discard()
		if r != nil {
			panic(r)
		}
		return nil
	}
}

// During a nested failure, the enclosing defers still refer to the stack.
func (ag *agent) discardStack(force bool) {
	if !force && ag.Running() {
		return
	}
	ag.closeUpvals(0)
	ag.openUpvals = nil
	if ag.recoverableInterrupt.Load() && !ag.unusable.Load() {
		clear(ag.stack[:min(ag.stackHigh, len(ag.stack))])
		clear(ag.frames[:min(ag.framesHigh, len(ag.frames))])
		ag.frames = ag.frames[:0]
		ag.natives = ag.natives[:0]
		ag.entryFrames = ag.entryFrames[:0]
		ag.entryNatives = ag.entryNatives[:0]
	} else {
		ag.stack, ag.frames, ag.natives, ag.entryFrames, ag.entryNatives = nil, nil, nil, nil, nil
	}
	ag.sp, ag.stackHigh, ag.framesHigh, ag.depth = 0, 0, 0, 0
	ag.callerRealm = nil
	ag.thrown = heap.Undefined
	heap.SpaceClearKeptObjects(&ag.space)
	heap.SpaceReleaseTransCache(&ag.space)
}

// RecoverInterrupt returns the failure of this call and propagates other panics.
// A nested failure stays raised until the outermost call leaves the agent.
func (ag *agent) RecoverInterrupt(r any) error {
	switch v := r.(type) {
	case *heap.InterruptSignal:
		if heap.PollerOwnsInterrupt(&ag.space.Poller, v) {
			if !ag.Running() {
				heap.PollerClearRaised(&ag.space.Poller)
				if ag.recoverableInterrupt.Load() {
					ag.discardStack(false)
				} else {
					ag.Discard()
				}
			}
			return &InterruptedError{
				Cause: v.Cause,
			}
		}
	case *xerrors.InternalError:
		if v.Claim(ag.id) {
			if ag.Running() {
				ag.failure.Store(v)
			} else {
				ag.failure.Store(nil)
				ag.Discard()
			}
			return v
		}
	}
	panic(r)
}

// Discard permanently stops the agent and unregisters its asynchronous waiters.
func (ag *agent) Discard() {
	ag.unusable.Store(true)
	ag.mailbox.poke()
	if ag.Running() {
		return
	}
	if ag.discarded.Swap(true) {
		return
	}
	ag.discardStack(false)
	for w := range ag.asyncWaiters.all {
		unlist(w)
	}
	ag.mailbox.close()
	ag.asyncWaiters.clearCleanup()
	ag.asyncWaiters = asyncWaiters{}
	ag.jobs = jobQueue{}
	ag.rejections = rejectionTracker{}
	if ag.finalization != nil {
		ag.finalization.discard()
		ag.finalization = nil
	}
}

func (cx *ExecutionContext) reportUncaughtException(thrown heap.Value, site throwSite) {
	if cx.realm.exceptionReporter != nil {
		cx.protect(func() {
			cx.realm.exceptionReporter(thrown, site.location(cx))
		})
		cx.thrown = heap.Undefined
	}
}
