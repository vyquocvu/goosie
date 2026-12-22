// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package poll

import (
	"cmp"
	"slices"
)

// Sort sorts s in ascending order, polling poller periodically for slices longer than run.
// A nil poller skips polling.
func Sort[E cmp.Ordered](poller Poller, s []E, run int) {
	SortRuns(poller, s, run, slices.Sort[[]E, E], cmp.Compare[E])
}

// SortFunc sorts s in ascending order as determined by compare, polling poller periodically for
// slices longer than run. A nil poller skips polling.
func SortFunc[E any](poller Poller, s []E, run int, compare func(a, b E) int) {
	SortRuns(poller, s, run, func(chunk []E) {
		slices.SortFunc(chunk, compare)
	}, compare)
}

// SortRuns sorts s, stably when sortRun is stable, polling poller periodically for slices longer
// than run. sortRun sorts a slice of up to run elements in the order of compare. A nil poller
// skips polling and sorts s directly with sortRun.
func SortRuns[E any](poller Poller, s []E, run int, sortRun func(s []E), compare func(a, b E) int) {
	if run <= 0 {
		run = Interval
	}
	n := len(s)
	if poller == nil || n <= run {
		sortRun(s)
		return
	}
	for i := 0; i < n; {
		poller.Poll()
		end := i + min(run, n-i)
		sortRun(s[i:end])
		i = end
	}
	src, dst := s, make([]E, n)
	var inBuf bool
	for w := run; w < n; {
		for i := 0; i < n; {
			mid, end := mergeChunkBounds(i, w, n)
			mergeRuns(poller, dst[i:end], src[i:mid], src[mid:end], compare)
			if end == n {
				break
			}
			i = end
		}
		src, dst = dst, src
		inBuf = !inBuf
		if w >= n-w {
			break
		}
		w *= 2
	}
	if inBuf {
		Copy(poller, s, src)
	}
}

func mergeChunkBounds(i, w, n int) (mid, end int) {
	mid = i + min(w, n-i)
	end = mid + min(w, n-mid)
	return mid, end
}

// mergeRuns merges the sorted a and b into dst, taking elements of a first among equal ones,
// polling poller every [Interval] elements.
func mergeRuns[E any](poller Poller, dst, a, b []E, compare func(a, b E) int) {
	for len(a) > 0 && len(b) > 0 {
		var k int
		k, a, b = mergeSome(dst, a, b, Interval, compare)
		dst = dst[k:]
		poller.Poll()
	}
	k := Copy(poller, dst, a)
	Copy(poller, dst[k:], b)
}

// mergeSome merges up to max elements of the sorted a and b into dst as mergeRuns does, returning
// the count merged and the remaining suffixes of a and b.
func mergeSome[E any](dst, a, b []E, max int, compare func(a, b E) int) (int, []E, []E) {
	var k int
	for ; k < max && len(a) > 0 && len(b) > 0; k++ {
		if compare(b[0], a[0]) < 0 {
			dst[k] = b[0]
			b = b[1:]
		} else {
			dst[k] = a[0]
			a = a[1:]
		}
	}
	return k, a, b
}
