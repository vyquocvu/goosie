// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// PollAllocCounter returns cumulative allocated bytes for poll watchdog measurements.
type PollAllocCounter = heap.PollAllocCounter

// Interrupted reports whether the host's interrupt flag is currently set.
func (h *Host) Interrupted() bool {
	return heap.PollerInterrupted(&h.space.Poller)
}

// RunWithPollWatchdog runs fn under the host's poll watchdog and returns the poll count and
// maximum between-poll allocation gap. When limit > 0, the host is interrupted with cause on
// the limit-th poll and the interrupt state is cleared on return.
func (h *Host) RunWithPollWatchdog(limit uint64, cause error, counter PollAllocCounter, fn func()) (pollCount, maxAllocGap uint64) {
	p := &h.space.Poller
	if limit > 0 {
		c := cause
		heap.PollerSetInterruptCause(p, &c)
	}
	heap.PollerStartPollWatchdog(p, limit, counter)
	defer func() {
		pollCount, maxAllocGap = heap.PollerStopPollWatchdog(p)
		if limit > 0 {
			heap.PollerSetInterrupted(p, false)
			heap.PollerSetInterruptCause(p, nil)
			heap.PollerClearRaised(p)
		}
	}()
	fn()
	return pollCount, maxAllocGap
}

// WatchdogPoller wraps a standalone heap.Poller for measuring parse/compile poll density.
type WatchdogPoller struct {
	p heap.Poller
}

// NewWatchdogPoller creates a standalone poller with a poll watchdog enabled.
func NewWatchdogPoller(limit uint64, counter PollAllocCounter) *WatchdogPoller {
	w := &WatchdogPoller{}
	heap.PollerStartPollWatchdog(&w.p, limit, counter)
	return w
}

// Poll implements poll.Poller.
func (w *WatchdogPoller) Poll() {
	w.p.Poll()
}

// Interrupted reports whether the watchdog hit its poll limit.
func (w *WatchdogPoller) Interrupted() bool {
	return heap.PollerInterrupted(&w.p)
}

// Stop stops the watchdog and returns the poll count and maximum between-poll allocation gap.
func (w *WatchdogPoller) Stop() (pollCount, maxAllocGap uint64) {
	return heap.PollerStopPollWatchdog(&w.p)
}

var _ poll.Poller = (*WatchdogPoller)(nil)

// RunBuiltinInstall runs fn within a StartBuiltins/FinishBuiltins scope on cx.
func (cx *ExecutionContext) RunBuiltinInstall(fn func()) {
	if heap.SpaceStartBuiltins(cx.space) {
		defer heap.SpaceFinishBuiltins(cx.space)
	}
	fn()
}

// Global returns the global object of cx's realm.
func (cx *ExecutionContext) Global() *heap.Object {
	return heap.RealmGlobal(cx.realmPart)
}

// ArrayPacking reports whether o uses packed, packed-int, or packed-number element storage.
func ArrayPacking(o *heap.Object) (packed, packedInts, packedNums bool) {
	return heap.ArrayPacking(o)
}

// MaterializeString returns the heap *Object backing a string value v.
func MaterializeString(v heap.Value) *heap.Object {
	return heap.ValueMaterializeString(v)
}
