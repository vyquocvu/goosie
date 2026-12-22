// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package poll_test

import (
	"cmp"
	"math"
	"slices"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

func TestSort(t *testing.T) {
	cases := []struct {
		name string
		n    int
		run  int
	}{
		{
			name: "within run",
			n:    4,
			run:  8,
		},
		{
			name: "one merge pass",
			n:    15,
			run:  8,
		},
		{
			name: "two merge passes",
			n:    30,
			run:  8,
		},
		{
			name: "three merge passes",
			n:    50,
			run:  8,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := make([]int, tc.n)
			for i := range in {
				in[i] = (i*37 + 13) % tc.n
			}
			want := slices.Clone(in)
			slices.Sort(want)

			var polls int
			p := poll.Func(func() { polls++ })
			got := slices.Clone(in)
			poll.Sort(p, got, tc.run)
			if !slices.Equal(got, want) {
				t.Errorf("Sort = %v, want %v", got, want)
			}
			if tc.n > tc.run && polls == 0 {
				t.Error("expected at least one poll for slice longer than run")
			}

			gotNil := slices.Clone(in)
			poll.Sort(nil, gotNil, tc.run)
			if !slices.Equal(gotNil, want) {
				t.Errorf("Sort(nil) = %v, want %v", gotNil, want)
			}
		})
	}
}

func TestSortRunsStable(t *testing.T) {
	type item struct {
		key int
		seq int
	}
	cmpKey := func(a, b item) int {
		return cmp.Compare(a.key, b.key)
	}
	stableRun := func(s []item) {
		slices.SortStableFunc(s, cmpKey)
	}

	for _, n := range []int{15, 30} {
		in := make([]item, n)
		for i := range in {
			in[i] = item{
				key: (n - i) % 5,
				seq: i,
			}
		}
		want := slices.Clone(in)
		slices.SortStableFunc(want, cmpKey)

		var polls int
		poll.SortRuns(poll.Func(func() { polls++ }), in, 8, stableRun, cmpKey)
		if !slices.Equal(in, want) {
			t.Errorf("n=%d: SortRuns = %v, want %v", n, in, want)
		}
		if polls == 0 {
			t.Errorf("n=%d: expected polls", n)
		}
	}
}

func TestSortFuncInterrupt(t *testing.T) {
	type stopSignal struct{}
	in := make([]int, 64)
	for i := range in {
		in[i] = len(in) - i
	}

	var calls int
	p := poll.Func(func() {
		calls++
		if calls == 2 {
			panic(stopSignal{})
		}
	})

	var caught bool
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stopSignal); ok {
					caught = true
					return
				}
				panic(r)
			}
		}()
		poll.SortFunc(p, in, 8, cmp.Compare[int])
	}()
	if !caught {
		t.Error("expected poller panic to interrupt SortFunc")
	}
}

func TestMergeChunkBoundsNoOverflow(t *testing.T) {
	n := math.MaxInt
	w := math.MaxInt/2 + 1
	mid, end := poll.MergeChunkBounds(0, w, n)
	if mid != w || end != n {
		t.Errorf("MergeChunkBounds(0, %d, %d) = (%d, %d), want (%d, %d)", w, n, mid, end, w, n)
	}
	mid, end = poll.MergeChunkBounds(n-3, 10, n)
	if mid != n || end != n {
		t.Errorf("MergeChunkBounds(%d, 10, %d) = (%d, %d), want (%d, %d)", n-3, n, mid, end, n, n)
	}
}
