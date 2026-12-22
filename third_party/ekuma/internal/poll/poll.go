// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package poll defines the cooperative interruption polling interface used by
// long-running operations across Ekuma.
package poll

import (
	"iter"
	"unsafe"
)

// Poller checks whether a long-running operation should stop.
// Poll may panic with an interruption signal.
type Poller interface {
	Poll()
}

// Func adapts a function to [Poller]. A nil Func is a no-op.
type Func func()

// Poll calls f when f is non-nil.
func (f Func) Poll() {
	if f != nil {
		f()
	}
}

// Interval is the number of steps between two polls of a [Pacer].
const Interval = 1 << 16

// Chunk is the number of elements that a bulk copy or clear processes between two polls
// for 1-byte element types.
const Chunk = 1 << 20

// maxChunkBytes caps the bytes processed between polls for wider element types.
const maxChunkBytes = 4 << 20

// ChunkFor returns the number of elements of type T to process between polls.
func ChunkFor[T any]() int {
	var zero T
	size := int(unsafe.Sizeof(zero))
	if size <= 1 {
		return Chunk
	}
	return min(Chunk, max(1, maxChunkBytes/size))
}

// BeforeAlloc polls before reserving more than [Interval] entries.
// A nil poller is ignored.
func BeforeAlloc[N ~int | ~int64 | ~uint32](p Poller, n N) {
	if n > Interval && p != nil {
		p.Poll()
	}
}

// allocLimit is the largest element count that needs no allocation poll.
func allocLimit[T any]() int {
	// Divide to avoid overflow. Zero-sized elements keep the entry-count limit.
	return Interval / max(1, int(unsafe.Sizeof(*new(T))))
}

// Keep the allocation fast path inlineable.
//
//go:noinline
func pollAlloc(p Poller) {
	if p != nil {
		p.Poll()
	}
}

// MakeSlice allocates n elements, polling before large allocations.
func MakeSlice[T any, N ~int | ~int64 | ~uint32](p Poller, n N) []T {
	if n > N(allocLimit[T]()) {
		pollAlloc(p)
	}
	return make([]T, n)
}

// MakeSliceCap allocates n elements with room for capacity, polling before large allocations.
func MakeSliceCap[T any](p Poller, n, capacity int) []T {
	if capacity > allocLimit[T]() {
		pollAlloc(p)
	}
	return make([]T, n, capacity)
}

// ShrinkSlice releases empty slices and trims slices using at most a quarter
// of a capacity greater than minCap.
func ShrinkSlice[T any](p Poller, s []T, minCap int) []T {
	if len(s) == 0 {
		return nil
	}
	if cap(s) <= minCap || len(s) > cap(s)/4 {
		return s
	}
	dst := MakeSlice[T](p, len(s))
	Copy(p, dst, s)
	return dst
}

// MakeMap allocates a map with room for n entries, polling before large allocations.
func MakeMap[K comparable, V any](p Poller, n int) map[K]V {
	if n > allocLimit[struct {
		key   K
		value V
	}]() {
		pollAlloc(p)
	}
	return make(map[K]V, n)
}

// ShouldShrinkMap reports whether ShrinkMap will release or rebuild a map of size n.
func ShouldShrinkMap(n, peak, minCap int) bool {
	return n == 0 || peak > minCap && n <= (peak-1)/4
}

// ShrinkMap returns nil for an empty map and rebuilds a map below a quarter
// of a peak greater than minCap.
func ShrinkMap[K comparable, V any](p Poller, m map[K]V, peak, minCap int) map[K]V {
	if len(m) == 0 {
		return nil
	}
	if !ShouldShrinkMap(len(m), peak, minCap) {
		return m
	}
	dst := MakeMap[K, V](p, len(m))
	var pacer Pacer
	for k, v := range m {
		pacer.Step(p)
		dst[k] = v
	}
	return dst
}

// Copy is copy for non-overlapping slices, polling poller every [ChunkFor] elements.
// A nil poller is ignored.
func Copy[T any](poller Poller, dst, src []T) int {
	// This conservative bound keeps the common case within the inlining budget.
	if len(src) <= Interval && unsafe.Sizeof(src[0]) <= maxChunkBytes/Interval {
		return copy(dst, src)
	}
	return copySlow(poller, dst, src)
}

//go:noinline
func copySlow[T any](poller Poller, dst, src []T) int {
	n := min(len(dst), len(src))
	chunk := ChunkFor[T]()
	if poller == nil || n <= chunk {
		return copy(dst, src)
	}
	for len(src) > chunk && len(dst) > chunk {
		copy(dst, src[:chunk])
		dst, src = dst[chunk:], src[chunk:]
		poller.Poll()
	}
	copy(dst, src)
	return n
}

// CopyString copies bytes from src into dst, polling poller every [Chunk] bytes.
// A nil poller is ignored.
func CopyString[S ~string](poller Poller, dst []byte, src S) int {
	n := min(len(dst), len(src))
	if poller == nil || n <= Chunk {
		return copy(dst, src)
	}
	for len(src) > Chunk && len(dst) > Chunk {
		copy(dst, src[:Chunk])
		dst, src = dst[Chunk:], src[Chunk:]
		poller.Poll()
	}
	copy(dst, src)
	return n
}

func chunkEnd(i, chunk, n int) int {
	return i + min(chunk, n-i)
}

// Ranges yields [start, end) index ranges covering [0, n) in steps of at most chunk,
// calling p.Poll() between chunks when p is non-nil.
func Ranges(p Poller, n, chunk int) iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		if chunk <= 0 {
			chunk = 1
		}
		for start := 0; start < n; {
			if start > 0 && p != nil {
				p.Poll()
			}
			rem := n - start
			step := min(rem, chunk)
			end := start + step
			if !yield(start, end) {
				return
			}
			start = end
		}
	}
}

// Clear is clear, polling poller every [ChunkFor] elements.
// A nil poller is ignored.
func Clear[T any](poller Poller, s []T) {
	if len(s) <= Interval && unsafe.Sizeof(s[0]) <= maxChunkBytes/Interval {
		clear(s)
		return
	}
	clearSlow(poller, s)
}

//go:noinline
func clearSlow[T any](poller Poller, s []T) {
	if poller == nil {
		clear(s)
		return
	}
	chunk := ChunkFor[T]()
	for i := 0; i < len(s); {
		if i > 0 {
			poller.Poll()
		}
		end := chunkEnd(i, chunk, len(s))
		clear(s[i:end])
		i = end
	}
}

// Pacer counts steps of a loop and polls every [Interval] steps.
// The zero value is ready to use.
type Pacer struct {
	steps int
}

// Step counts one step and polls poller when a check is due.
// A nil poller is ignored.
func (p *Pacer) Step(poller Poller) {
	p.steps++
	if p.steps >= Interval {
		p.steps = 0
		if poller != nil {
			poller.Poll()
		}
	}
}

// Steps counts n steps and polls poller when a check is due.
// A nil poller is ignored.
func (p *Pacer) Steps(poller Poller, n int) {
	if n <= 0 {
		return
	}
	if n >= Interval-p.steps {
		p.steps = 0
		if poller != nil {
			poller.Poll()
		}
		return
	}
	p.steps += n
}
