// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// PollAt calls [agent.Poll] when i ends a run of [poll.Interval] indices, so that a loop over
// consecutive indices checks for an interruption regularly.
func (ag *agent) PollAt(i int64) {
	if i&(poll.Interval-1) == poll.Interval-1 {
		ag.Poll()
	}
}

// PollStep calls [agent.Poll] when an interruption may be pending. It is for every step of a loop
// whose steps can be long, such as looking up a property in a long prototype chain.
func (ag *agent) PollStep() {
	if heap.PollerInterrupted(&ag.space.Poller) {
		ag.Poll()
	}
}

// Copy is copy for slices that do not overlap, checking for an interruption while it
// copies many elements.
func Copy[T any](cx *ExecutionContext, dst, src []T) int {
	return heap.Copy(&cx.Poller, dst, src)
}

// The large exec loop has a smaller inlining budget. Keep the slow calls
// outside these two helpers so the tail call can move short argument lists inline.
func tryCopyArgs(dst, src []heap.Value) bool {
	if len(src) >= poll.Interval {
		return false
	}
	copy(dst, src)
	return true
}

func tryClearArgs(s []heap.Value) bool {
	if len(s) >= poll.Interval {
		return false
	}
	clear(s)
	return true
}

// CopyWithin copies src into an equally long dst, polling during large copies.
// Set backward when dst starts after src in the same slice.
func CopyWithin[T heap.Value | int32 | float64](cx *ExecutionContext, dst, src []T, backward bool) {
	if len(src) < poll.Interval {
		copy(dst, src)
	} else {
		copyWithinSlow(cx, dst, src, backward)
	}
}

//go:noinline
func copyWithinSlow[T any](cx *ExecutionContext, dst, src []T, backward bool) {
	chunk := poll.ChunkFor[T]()
	for len(src) > 0 {
		cx.Poll()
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
func Clear[T any](cx *ExecutionContext, s []T) {
	heap.Clear(&cx.Poller, s)
}

// MakeValues allocates a []heap.Value of length n, throwing a RangeError when n exceeds
// heap.MaxValueSliceLen.
func MakeValues(cx *ExecutionContext, n int64) []heap.Value {
	if n >= poll.Interval {
		cx.Poll()
	}
	vals, ok := heap.MakeValues(n)
	if !ok {
		cx.ThrowRangeError("invalid array length")
	}
	return vals
}

func cloneValues(cx *ExecutionContext, src []heap.Value) []heap.Value {
	dst := MakeValues(cx, int64(len(src)))
	Copy(cx, dst, src)
	return dst
}

// MakeValuesCap allocates a zero-length []heap.Value with capacity n, throwing a RangeError
// when n exceeds heap.MaxValueSliceLen.
func MakeValuesCap(cx *ExecutionContext, n int64) []heap.Value {
	if n >= poll.Interval {
		cx.Poll()
	}
	vals, ok := heap.MakeValuesCap(n)
	if !ok {
		cx.ThrowRangeError("invalid array length")
	}
	return vals
}

// MakeValuesInitialCap allocates a zero-length []heap.Value with a bounded initial capacity
// for incremental filling, avoiding upfront allocations larger than InitialArrayLikeCap.
func MakeValuesInitialCap(n int64) []heap.Value {
	capHint := InitialArrayLikeCap(min(n, heap.MaxValueSliceLen()))
	if capHint == 0 {
		return nil
	}
	vals, _ := heap.MakeValuesCap(int64(capHint))
	return vals
}

// GrowList gives a full list room for another item or throws if it has reached limit.
func GrowList[S any](cx *ExecutionContext, list []S, limit int64) []S {
	n := int64(len(list))
	if n >= limit {
		cx.ThrowRangeError("invalid array length")
	}
	room := min(limit, max(8, n+n/2))
	poll.BeforeAlloc(cx, room)
	grown := make([]S, len(list), room)
	Copy(cx, grown, list)
	return grown
}

// KnownASCII reports whether the string value v is already known to be pure ASCII without
// scanning its bytes.
func KnownASCII(v heap.Value) bool {
	if heap.ObjectIsKnownASCII(heap.ValueRawObject(v)) {
		return true
	}
	return heap.ValueIsShortString(v) && v.IsASCII()
}
