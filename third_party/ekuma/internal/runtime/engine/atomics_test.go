// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"errors"
	"math"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestNotifyDuringDiscard(t *testing.T) {
	notify := newTestContext(t)
	stopped := newTestContext(t)
	live := newTestContext(t)
	block := heap.NewSharedDataBlock(4, -1)
	wait := func(cx *engine.ExecutionContext) {
		b := cx.NewSharedArrayBufferObject(nil, block)
		a := cx.NewTypedArrayObject(nil, element.Int32, b, 0, 1)
		if _, ok := cx.Wait(heap.ObjectExtState(a).(*heap.TypedArray), 0, 0, math.Inf(1), true); !ok {
			t.Fatal("waitAsync did not register a waiter")
		}
	}
	wait(stopped)
	wait(live)
	b := heap.ObjectExtState(notify.NewSharedArrayBufferObject(nil, block)).(*heap.ArrayBuffer)
	if got := notify.NotifyWaiters(b, 0, 1); got != 1 {
		t.Errorf("delivered %d notifications, want 1", got)
	}
	stopped.Discard()

	if ran, err := live.RunJobs(); ran || err != nil {
		t.Errorf("committed notification was forwarded: %v, %v", ran, err)
	}
	if got := notify.NotifyWaiters(b, 0, 1); got != 1 {
		t.Errorf("remaining waiters = %d, want 1", got)
	}
	if _, err := live.RunJobs(); err != nil {
		t.Fatal(err)
	}
	stopped = newTestContext(t)
	wait(stopped)
	wait(live)
	done := make(chan struct{})
	go func() {
		defer close(done)
		stopped.Discard()
	}()
	got := notify.NotifyWaiters(b, 0, 1)
	<-done
	if got != 1 {
		t.Errorf("concurrent notify = %d, want 1", got)
	}

	// Either discard won and live was notified, or stopped consumed it.
	ran, err := live.RunJobs()
	if err != nil {
		t.Fatal(err)
	}
	if remaining := notify.NotifyWaiters(b, 0, 1); ran != (remaining == 0) {
		t.Errorf("ran = %v, remaining = %d", ran, remaining)
	}
}

func TestNotifyWaitersInterruptBetweenBatches(t *testing.T) {
	notify := newTestContext(t)
	filler := newTestContext(t)

	rep := newTestContext(t)

	block := heap.NewSharedDataBlock(4, -1)
	waitAsync := func(cx *engine.ExecutionContext) {
		b := cx.NewSharedArrayBufferObject(nil, block)
		a := cx.NewTypedArrayObject(nil, element.Int32, b, 0, 1)
		if _, ok := cx.Wait(heap.ObjectExtState(a).(*heap.TypedArray), 0, 0, math.Inf(1), true); !ok {
			t.Fatal("waitAsync did not register a waiter")
		}
	}

	fillerBuf := filler.NewSharedArrayBufferObject(nil, block)
	fillerTA := heap.ObjectExtState(filler.NewTypedArrayObject(nil, element.Int32, fillerBuf, 0, 1)).(*heap.TypedArray)
	for range poll.Interval - 2 {
		if _, ok := filler.Wait(fillerTA, 0, 0, math.Inf(1), true); !ok {
			t.Fatal("filler waitAsync did not register a waiter")
		}
	}
	waitAsync(notify)

	waitAsync(rep)

	nb := heap.ObjectExtState(notify.NewSharedArrayBufferObject(nil, block)).(*heap.ArrayBuffer)
	cause := errors.New("test notify interrupt")
	notify.Interrupt(cause)
	var gotErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				gotErr = notify.RecoverInterrupt(r)
			}
		}()
		notify.NotifyWaiters(nb, 0, float64(poll.Interval+1))
	}()
	if !errors.Is(gotErr, cause) {
		t.Errorf("NotifyWaiters interrupt error = %v, want %v", gotErr, cause)
	}

	if got := filler.NotifyWaiters(nb, 0, 1); got != 1 {
		t.Errorf("remaining = %d, want 1", got)
	}
	runtime.KeepAlive(rep)
}

func TestAsyncWaitersShrinkAfterBurst(t *testing.T) {
	const burst = 300

	t.Run("AllNotified", func(t *testing.T) {
		cx := newTestContext(t)
		notifier := newTestContext(t)
		block := heap.NewSharedDataBlock(4, -1)
		b := cx.NewSharedArrayBufferObject(nil, block)
		ta := heap.ObjectExtState(cx.NewTypedArrayObject(nil, element.Int32, b, 0, 1)).(*heap.TypedArray)
		nb := heap.ObjectExtState(notifier.NewSharedArrayBufferObject(nil, block)).(*heap.ArrayBuffer)

		for range burst {
			if _, ok := cx.Wait(ta, 0, 0, 10_000, true); !ok {
				t.Fatal("waitAsync did not register a waiter")
			}
		}
		if got := notifier.NotifyWaiters(nb, 0, math.Inf(1)); got != burst {
			t.Errorf("NotifyWaiters = %d, want %d", got, burst)
		}
		if _, err := cx.RunJobs(); err != nil {
			t.Fatal(err)
		}

		allLen, allPeak, timedLen, timedCap, hasAllMap := engine.AsyncWaitersStats(cx)
		if allLen != 0 || allPeak != 0 || hasAllMap {
			t.Errorf("after draining all: allLen=%d allPeak=%d hasAllMap=%v, want 0, 0, false", allLen, allPeak, hasAllMap)
		}
		if timedLen != 0 || timedCap != 0 {
			t.Errorf("after draining all: timedLen=%d timedCap=%d, want 0, 0", timedLen, timedCap)
		}
	})

	t.Run("OneLongLivedRemains", func(t *testing.T) {
		now := time.Unix(1_000_000, 0)
		cx := newTestContext(t)
		cx.SetClock(func() time.Time { return now })
		notifier := newTestContext(t)
		block := heap.NewSharedDataBlock(4, -1)
		b := cx.NewSharedArrayBufferObject(nil, block)
		ta := heap.ObjectExtState(cx.NewTypedArrayObject(nil, element.Int32, b, 0, 1)).(*heap.TypedArray)
		nb := heap.ObjectExtState(notifier.NewSharedArrayBufferObject(nil, block)).(*heap.ArrayBuffer)

		// One long-timeout waiter plus a burst of short-timeout waiters.
		if _, ok := cx.Wait(ta, 0, 0, 60_000, true); !ok {
			t.Fatal("long waitAsync did not register a waiter")
		}
		for range burst {
			if _, ok := cx.Wait(ta, 0, 0, 10, true); !ok {
				t.Fatal("short waitAsync did not register a waiter")
			}
		}

		// Expire all short-timeout waiters while the long-lived waiter remains.
		now = now.Add(time.Second)
		if _, err := cx.RunJobs(); err != nil {
			t.Fatal(err)
		}

		allLen, allPeak, timedLen, timedCap, hasAllMap := engine.AsyncWaitersStats(cx)
		if allLen != 1 || !hasAllMap {
			t.Errorf("with one survivor: allLen=%d hasAllMap=%v, want 1, true", allLen, hasAllMap)
		}
		if allPeak >= 64 {
			t.Errorf("with one survivor: allPeak=%d, want < 64", allPeak)
		}
		if timedLen != 1 {
			t.Errorf("with one survivor: timedLen=%d, want 1", timedLen)
		}
		if timedCap >= 64 {
			t.Errorf("with one survivor: timedCap=%d, want < 64", timedCap)
		}

		// Notify the last waiter and verify full release.
		if got := notifier.NotifyWaiters(nb, 0, 1); got != 1 {
			t.Errorf("NotifyWaiters(last) = %d, want 1", got)
		}
		if _, err := cx.RunJobs(); err != nil {
			t.Fatal(err)
		}
		allLen, allPeak, timedLen, timedCap, hasAllMap = engine.AsyncWaitersStats(cx)
		if allLen != 0 || allPeak != 0 || hasAllMap || timedLen != 0 || timedCap != 0 {
			t.Errorf("after final notify: allLen=%d allPeak=%d hasAllMap=%v timedLen=%d timedCap=%d, want all zero/false",
				allLen, allPeak, hasAllMap, timedLen, timedCap)
		}
	})
}

func TestWaitAsyncOrphanAndNotifyRace(t *testing.T) {
	cx := newTestContext(t)
	notifier := newTestContext(t)

	const rounds = 32
	notifyCh := make(chan *heap.SharedDataBlock, rounds)
	var wg sync.WaitGroup
	wg.Go(func() {
		for blk := range notifyCh {
			nb := heap.ObjectExtState(notifier.NewSharedArrayBufferObject(nil, blk)).(*heap.ArrayBuffer)
			notifier.NotifyWaiters(nb, 0, 1)
		}
	})

	for i := range rounds {
		blk := heap.NewSharedDataBlock(4, -1)
		b := cx.NewSharedArrayBufferObject(nil, blk)
		ta := heap.ObjectExtState(cx.NewTypedArrayObject(nil, element.Int32, b, 0, 1)).(*heap.TypedArray)
		if _, ok := cx.Wait(ta, 0, 0, math.Inf(1), true); !ok {
			t.Fatal("waitAsync did not register an indefinite waiter")
		}
		if i%2 == 0 {
			notifyCh <- blk
		}
		if i%4 == 0 {
			runtime.GC()
			if _, err := cx.RunJobs(); err != nil {
				t.Fatal(err)
			}
		}
	}
	close(notifyCh)
	wg.Wait()

	deadline := time.Now().Add(10 * time.Second)
	for {
		runtime.GC()
		if _, err := cx.RunJobs(); err != nil {
			t.Fatal(err)
		}
		allLen, _, _, _, _ := engine.AsyncWaitersStats(cx)
		if allLen == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("asyncWaiters not drained after orphan/notify race: allLen = %d, want 0", allLen)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestIndefiniteWaitersShrinkWithinBlock(t *testing.T) {
	cx := newTestContext(t)
	block := heap.NewSharedDataBlock(4, -1)
	b := cx.NewSharedArrayBufferObject(nil, block)
	ta := heap.ObjectExtState(cx.NewTypedArrayObject(nil, element.Int32, b, 0, 1)).(*heap.TypedArray)
	for range 256 {
		if _, ok := cx.Wait(ta, 0, 0, math.Inf(1), true); !ok {
			t.Fatal("waitAsync did not register a waiter")
		}
	}
	if n := cx.NotifyWaiters(heap.ObjectExtState(b).(*heap.ArrayBuffer), 0, 255); n != 255 {
		t.Fatalf("notified %d waiters, want 255", n)
	}
	if _, err := cx.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if peak := engine.IndefiniteWaiterPeak(cx, block); peak != 64 {
		t.Errorf("peak after partial drain = %d, want 64", peak)
	}
}
