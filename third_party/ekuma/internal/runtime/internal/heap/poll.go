// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"sync/atomic"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// InterruptSignal is what an interruption unwinds Go frames with. No JavaScript code can catch it.
type InterruptSignal struct {
	// Cause is the cause of the interruption.
	Cause error
}

// Poller is what a long operation needs to stop at an interruption.
type Poller struct {
	interruptFlag interruptFlag

	// interruptCause is the cause of the pending interruption.
	interruptCause atomic.Pointer[error]

	// raised is the interruption that is unwinding to the outermost call from Go.
	raised atomic.Pointer[InterruptSignal]

	// watchdog holds test-only poll and allocation-gap watchdog state when enabled.
	watchdog *pollWatchdog
}

// PollAllocCounter reads cumulative heap allocation bytes for the test poll watchdog.
type PollAllocCounter interface {
	AllocsBytes() uint64
}

type pollWatchdog struct {
	pollCount    uint64
	lastAlloc    uint64
	maxAllocGap  uint64
	pollLimit    uint64
	allocCounter PollAllocCounter
}

func PollerInterrupted(p *Poller) bool                { return p.interruptFlag.Load() }
func PollerSetInterrupted(p *Poller, v bool)          { p.interruptFlag.Store(v) }
func PollerPendingInterruptCause(p *Poller) *error    { return p.interruptCause.Load() }
func PollerSetInterruptCause(p *Poller, cause *error) { p.interruptCause.Store(cause) }
func PollerClearRaised(p *Poller)                     { p.raised.Store(nil) }
func PollerHasRaised(p *Poller) bool                  { return p.raised.Load() != nil }

// PollerOwnsInterrupt reports whether sig is the pending interruption raised by p.
func PollerOwnsInterrupt(p *Poller, sig *InterruptSignal) bool {
	return sig != nil && p.raised.Load() == sig
}

// PollerRecordPollIfTracking records a poll when watchdog tracking is enabled.
func PollerRecordPollIfTracking(p *Poller) {
	if p.watchdog != nil {
		p.recordPoll()
	}
}

// Poll resumes a raised interruption or raises a pending request.
func (p *Poller) Poll() {
	PollerRecordPollIfTracking(p)
	PollerPollYield(p)
	PollerResumeInterruption(p)
	if p.interruptFlag.Load() {
		PollerRaise(p)
	}
}

//go:noinline
func (p *Poller) recordPoll() {
	w := p.watchdog
	w.pollCount++
	if w.allocCounter != nil {
		cur := w.allocCounter.AllocsBytes()
		if cur > w.lastAlloc {
			if gap := cur - w.lastAlloc; gap > w.maxAllocGap {
				w.maxAllocGap = gap
			}
		}
		w.lastAlloc = cur
	}
	if w.pollLimit > 0 && w.pollCount >= w.pollLimit {
		p.interruptFlag.Store(true)
	}
}

// PollerStartPollWatchdog enables deterministic poll counting and optional between-poll allocation-gap
// tracking on p. If limit > 0, the poller sets its interrupt flag on reaching limit polls.
func PollerStartPollWatchdog(p *Poller, limit uint64, allocCounter PollAllocCounter) {
	var last uint64
	if allocCounter != nil {
		last = allocCounter.AllocsBytes()
	}
	p.watchdog = &pollWatchdog{
		lastAlloc:    last,
		pollLimit:    limit,
		allocCounter: allocCounter,
	}
}

// PollerStopPollWatchdog disables poll tracking on p, incorporates the final tail allocation gap,
// and returns the recorded poll count and maximum between-poll allocation gap in bytes.
func PollerStopPollWatchdog(p *Poller) (pollCount, maxAllocGap uint64) {
	w := p.watchdog
	if w == nil {
		return 0, 0
	}
	if w.allocCounter != nil {
		cur := w.allocCounter.AllocsBytes()
		if cur > w.lastAlloc {
			if gap := cur - w.lastAlloc; gap > w.maxAllocGap {
				w.maxAllocGap = gap
			}
		}
	}
	pollCount = w.pollCount
	maxAllocGap = w.maxAllocGap
	p.watchdog = nil
	return pollCount, maxAllocGap
}

// PollerRaise panics with the pending interruption, if there is one.
func PollerRaise(p *Poller) {
	if c := p.interruptCause.Swap(nil); c != nil {
		sig := &InterruptSignal{
			Cause: *c,
		}
		p.raised.Store(sig)
		panic(sig)
	}
}

// PollerResumeInterruption propagates an interruption raised by an earlier poll.
func PollerResumeInterruption(p *Poller) {
	if sig := p.raised.Load(); sig != nil {
		panic(sig)
	}
}

// PollChunk is the number of bytes processed between interruption checks.
const PollChunk = poll.Chunk

// compareBudget is the number of bytes that comparisons with one value read between two checks
// for an interruption. A single comparison can read more.
const compareBudget = 1 << 22

// maxQuickCompare is the largest number of bytes whose comparison counts as one step.
const maxQuickCompare = compareBudget / poll.Interval

// PollerPollAtIndex is agent.PollAt with [Poller.Poll].
func PollerPollAtIndex(p *Poller, i int64) {
	if i&(poll.Interval-1) == poll.Interval-1 {
		p.Poll()
	}
}

// comparedBytes returns the largest number of bytes that a comparison of v with another value by
// [IsStrictlyEqual] reads, or 0 when that is a small constant.
func comparedBytes(v Value) int {
	if v.o == nil {
		return 0
	}
	switch v.o.kind {
	case KindString:
		// Only strings of the same length are compared.
		return len(ObjectRawString(v.o))
	case KindBigInt:
		if v.o != bigInt64Object {
			return v.o.heapBigInt().BitLen() / 8
		}
	}
	return 0
}

// appendSlice returns append(dst, src...), checking for an interruption while it copies many
// elements. src must not overlap the storage of dst past its length. When the call stops, dst is
// unchanged except there.
func appendSlice[T Value | int32 | float64](p *Poller, dst, src []T) []T {
	if len(src) <= poll.Interval-len(dst) {
		return append(dst, src...)
	}
	return appendSliceSlow(p, dst, src)
}

func appendSliceSlow[T Value | int32 | float64](p *Poller, dst, src []T) []T {
	n := len(dst)
	if cap(dst)-n < len(src) {
		grown := poll.MakeSliceCap[T](p, n, min(denseSliceLimit(), max(n+len(src), cap(dst)+cap(dst)/4)))
		Copy(p, grown, dst)
		dst = grown
	} else {
		p.Poll()
	}
	dst = dst[:n+len(src)]
	Copy(p, dst[n:], src)
	return dst
}

// Copy is copy for slices that do not overlap, checking for an interruption while it
// copies many elements.
func Copy[T any](p *Poller, dst, src []T) int {
	return poll.Copy(p, dst, src)
}

// copySliceWithin copies src into an equally long dst, polling during large copies.
// Set backward when dst starts after src in the same slice.
func copySliceWithin[T Value | int32 | float64](p *Poller, dst, src []T, backward bool) {
	if len(src) < poll.Interval {
		copy(dst, src)
	} else {
		copySliceWithinSlow(p, dst, src, backward)
	}
}

//go:noinline
func copySliceWithinSlow[T any](p *Poller, dst, src []T, backward bool) {
	chunk := poll.ChunkFor[T]()
	for len(src) > 0 {
		p.Poll()
		n := min(len(src), chunk)
		if backward {
			i := len(src) - n
			copy(dst[i:], src[i:])
			dst, src = dst[:i], src[:i]
		} else {
			copy(dst, src[:n])
			dst, src = dst[n:], src[n:]
		}
	}
}

// Clear is clear, checking for an interruption while it clears many elements.
func Clear[T any](p *Poller, s []T) {
	poll.Clear(p, s)
}
