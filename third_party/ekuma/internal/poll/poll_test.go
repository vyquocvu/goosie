// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package poll_test

import (
	"math"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

func TestFuncPoll(t *testing.T) {
	t.Parallel()
	var nilFn poll.Func
	nilFn.Poll()

	var called int
	fn := poll.Func(func() {
		called++
	})
	fn.Poll()
	if called != 1 {
		t.Errorf("called = %d, want 1", called)
	}
}

func TestChunkFor(t *testing.T) {
	t.Parallel()
	if got := poll.ChunkFor[byte](); got != poll.Chunk {
		t.Errorf("ChunkFor[byte]() = %d, want %d", got, poll.Chunk)
	}
	if got := poll.ChunkFor[struct{}](); got != poll.Chunk {
		t.Errorf("ChunkFor[struct{}]() = %d, want %d", got, poll.Chunk)
	}
	if got := poll.ChunkFor[uint64](); got <= 0 || got > poll.Chunk {
		t.Errorf("ChunkFor[uint64]() = %d, want in (0, %d]", got, poll.Chunk)
	}
	if got := poll.ChunkFor[[8 << 20]byte](); got != 1 {
		t.Errorf("ChunkFor[[8<<20]byte]() = %d, want 1", got)
	}
}

func TestClear(t *testing.T) {
	t.Parallel()
	type block [64 << 10]byte
	chunk := poll.ChunkFor[block]()
	if chunk <= 0 {
		t.Fatalf("ChunkFor[block]() = %d, want > 0", chunk)
	}

	t.Run("nil poller", func(t *testing.T) {
		s := make([]int, 8)
		for i := range s {
			s[i] = i + 1
		}
		poll.Clear(nil, s)
		for i, v := range s {
			if v != 0 {
				t.Errorf("s[%d] = %d, want 0", i, v)
			}
		}
	})

	t.Run("chunked polling", func(t *testing.T) {
		s := make([]block, chunk*2+1)
		s[0][0] = 1
		s[chunk][0] = 2
		s[len(s)-1][0] = 3

		var polls int
		poll.Clear(poll.Func(func() {
			polls++
		}), s)

		if polls != 2 {
			t.Errorf("polls = %d, want 2", polls)
		}
		if s[0][0] != 0 || s[chunk][0] != 0 || s[len(s)-1][0] != 0 {
			t.Errorf("elements not cleared: %d, %d, %d", s[0][0], s[chunk][0], s[len(s)-1][0])
		}
	})
}

func TestPacerSteps(t *testing.T) {
	t.Parallel()
	var p poll.Pacer
	var polls int
	poller := poll.Func(func() {
		polls++
	})

	// Non-positive steps must be ignored.
	p.Steps(poller, 0)
	p.Steps(poller, -1)
	p.Steps(poller, math.MinInt)
	if polls != 0 {
		t.Errorf("polls after non-positive Steps = %d, want 0", polls)
	}

	// Just below Interval does not poll.
	p.Steps(poller, poll.Interval-1)
	if polls != 0 {
		t.Errorf("polls at Interval-1 = %d, want 0", polls)
	}

	// One more step triggers a poll and resets the counter.
	p.Step(poller)
	if polls != 1 {
		t.Errorf("polls at Interval = %d, want 1", polls)
	}

	// Huge step near MaxInt must not overflow and must trigger a poll.
	p.Steps(poller, poll.Interval/2)
	p.Steps(poller, math.MaxInt)
	if polls != 2 {
		t.Errorf("polls after MaxInt Steps = %d, want 2", polls)
	}

	// Nil poller is safe even when crossing Interval.
	p.Steps(nil, poll.Interval)
	if polls != 2 {
		t.Errorf("polls after nil poller = %d, want 2", polls)
	}
}

func TestShrinkMap(t *testing.T) {
	const n = poll.Interval
	m := make(map[int]int, n)
	for i := range n {
		m[i] = i + 1
	}
	var polls int
	p := poll.Func(func() { polls++ })
	got := poll.ShrinkMap(p, m, 4*n+1, 64)
	if polls < 2 {
		t.Errorf("polls = %d, want checks before allocation and during copying", polls)
	}
	if len(got) != n || got[n-1] != n {
		t.Error("rebuilt map lost entries")
	}
}
