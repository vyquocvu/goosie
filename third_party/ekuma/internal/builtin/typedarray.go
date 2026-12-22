// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/bits"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// typedArrayNames are the names of the typed array constructors, by element type.
var typedArrayNames = [element.TypeCount]string{
	"Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array",
	"Uint32Array", "Float16Array", "Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array",
}

// validateTypedArray implements ValidateTypedArray with the access mode read: it returns this
// as a typed array and its length.
func validateTypedArray(cx *engine.ExecutionContext, this value.Value, what string) (*value.Object, *value.TypedArray, int) {
	return validateTypedArrayAccess(cx, this, false, what)
}

// validateWritableTypedArray implements ValidateTypedArray with the access mode write.
func validateWritableTypedArray(cx *engine.ExecutionContext, this value.Value, what string) (*value.Object, *value.TypedArray, int) {
	return validateTypedArrayAccess(cx, this, true, what)
}

// validateTypedArrayAccess implements ValidateTypedArray with the access mode write when write is set.
func validateTypedArrayAccess(cx *engine.ExecutionContext, this value.Value, write bool, what string) (*value.Object, *value.TypedArray, int) {
	t := value.TypedArrayData(this)
	if t == nil {
		cx.ThrowTypeError(what + ": this is not a typed array")
	}
	if write && t.ArrayBuffer().IsImmutable() {
		cx.ThrowTypeError(what + ": the typed array is backed by an immutable ArrayBuffer")
	}
	n, ok := t.Length()
	if !ok {
		cx.ThrowTypeError(what + ": the typed array is detached or out of bounds")
	}
	return this.Object(), t, n
}

// storeAt implements TypedArraySetElement for the typed array o, whose state is t, and the index i.
func storeAt(cx *engine.ExecutionContext, o *value.Object, t *value.TypedArray, i int, v value.Value) {
	cx.PollAt(int64(i))
	typ := t.ElementType()
	if v.IsNumber() && !typ.IsBigInt() {
		t.StoreElement(i, value.ElementBits(typ, v))
		return
	}
	cx.Set(o, value.IndexKey(uint32(i)), v)
}

// The bytes of a buffer are reached with Lock and Unlock, which keep the other agents from accessing
// a shared buffer in between. The helpers below run no JavaScript. Those that take cx work in runs,
// each under its own lock, and check for an interruption between runs; the others hold one lock.

// lockedRuns calls f with the bytes of the elements of t, while t is locked, and with the bounds
// i and j of each run of at most [poll.Interval] indices from start up to end, the last
// run first when backward is set. It checks for an interruption between runs, and stops when f
// reports false.
func lockedRuns(cx *engine.ExecutionContext, t *value.TypedArray, start, end int, backward bool, f func(b []byte, i, j int) bool) {
	lockedRunsStep(cx, t, start, end, poll.Interval, backward, f)
}

func lockedRunsStep(cx *engine.ExecutionContext, t *value.TypedArray, start, end, stepLimit int, backward bool, f func(b []byte, i, j int) bool) {
	if stepLimit <= 0 {
		stepLimit = 1
	}
	for off := 0; off < end-start; {
		if off > 0 {
			cx.Poll()
		}
		step := min(end-start-off, stepLimit)
		var i, j int
		if backward {
			j = end - off
			i = j - step
		} else {
			i = start + off
			j = i + step
		}
		if !lockedRun(t, i, j, f) {
			return
		}
		off += step
	}
}

// lockedRun calls f with the bytes of the elements of t, while t is locked, and with i and j.
func lockedRun(t *value.TypedArray, i, j int, f func(b []byte, i, j int) bool) bool {
	b := t.Lock()
	defer t.Unlock()
	return f(b, i, j)
}

func cloneElementBytes(cx *engine.ExecutionContext, src []byte) []byte {
	if len(src) > value.PollChunk {
		cx.Poll()
	}
	dst := make([]byte, len(src))
	engine.Copy(cx, dst, src)
	return dst
}

// elementsOf returns the bytes of the elements of t, or nil when t is out of bounds. The bytes of
// a shared buffer are a copy, as other agents may change them.
func elementsOf(cx *engine.ExecutionContext, t *value.TypedArray) []byte {
	if !t.ArrayBuffer().IsShared() {
		b := t.Lock()
		defer t.Unlock()
		return b
	}
	n, _ := t.Length()
	size := n * t.ElementType().Size()
	if size > value.PollChunk {
		cx.Poll()
	}
	out := make([]byte, size)
	for i := 0; i < size; {
		end := i + min(size-i, value.PollChunk)
		readElements(t, out[i:end], i)
		i = end
		if i < size {
			cx.Poll()
		}
	}
	return out
}

func readElements(t *value.TypedArray, dst []byte, offset int) {
	b := t.Lock()
	defer t.Unlock()
	copy(dst, b[offset:])
}

// writeElements copies src to the bytes of the elements of t from the element offset on, as far as
// they reach.
func writeElements(cx *engine.ExecutionContext, t *value.TypedArray, offset int, src []byte) {
	b := t.Lock()
	defer t.Unlock()
	if o := offset * t.ElementType().Size(); o < len(b) {
		engine.Copy(cx, b[o:], src)
	}
}

// copyElements copies the first n elements of src to the element offset in dst.
// The element types must match and both ranges must be in bounds.
func copyElements(cx *engine.ExecutionContext, dst *value.TypedArray, offset int, src *value.TypedArray, n int) {
	size := src.ElementType().Size()
	cx.CopyBufferBytes(dst.ArrayBuffer(), dst.ByteOffset()+offset*size, src.ArrayBuffer(), src.ByteOffset(), n*size)
}

// storeConverted stores the n elements of the type from in src as elements of t from the element
// offset on. t must have enough elements.
func storeConverted(cx *engine.ExecutionContext, t *value.TypedArray, offset int, src []byte, from element.Type, n int) {
	to := t.ElementType()
	ts, fs := to.Size(), from.Size()
	lockedRuns(cx, t, 0, n, false, func(b []byte, i, j int) bool {
		copyConverted(b[(offset+i)*ts:], to, src[i*fs:], from, j-i)
		return true
	})
}

// reverseFirst reverses the first n elements of t.
func reverseFirst(cx *engine.ExecutionContext, t *value.TypedArray, n int) {
	size := t.ElementType().Size()
	lockedRuns(cx, t, 0, n/2, false, func(b []byte, i, j int) bool {
		m := min(n, len(b)/size)
		end := min(j, m/2)
		if i >= end {
			return true
		}
		switch size {
		case 1:
			for k, r := i, m-1-i; k < end; k, r = k+1, r-1 {
				b[k], b[r] = b[r], b[k]
			}
		case 2:
			for k, r := i*2, (m-1-i)*2; k < end*2; k, r = k+2, r-2 {
				x := binary.LittleEndian.Uint16(b[k:])
				y := binary.LittleEndian.Uint16(b[r:])
				binary.LittleEndian.PutUint16(b[k:], y)
				binary.LittleEndian.PutUint16(b[r:], x)
			}
		case 4:
			for k, r := i*4, (m-1-i)*4; k < end*4; k, r = k+4, r-4 {
				x := binary.LittleEndian.Uint32(b[k:])
				y := binary.LittleEndian.Uint32(b[r:])
				binary.LittleEndian.PutUint32(b[k:], y)
				binary.LittleEndian.PutUint32(b[r:], x)
			}
		case 8:
			for k, r := i*8, (m-1-i)*8; k < end*8; k, r = k+8, r-8 {
				x := binary.LittleEndian.Uint64(b[k:])
				y := binary.LittleEndian.Uint64(b[r:])
				binary.LittleEndian.PutUint64(b[k:], y)
				binary.LittleEndian.PutUint64(b[r:], x)
			}
		}
		return true
	})
}

// sortFirst sorts the first n elements of t numerically.
func sortFirst(cx *engine.ExecutionContext, t *value.TypedArray, n int) {
	if n <= 1 {
		return
	}
	typ := t.ElementType()
	switch typ {
	case element.Int8, element.Uint8, element.Uint8Clamped:
		var counts [256]int
		var total int
		lockedRuns(cx, t, 0, n, false, func(b []byte, i, j int) bool {
			if j > len(b) {
				j = len(b)
			}
			for _, v := range b[i:j] {
				counts[v]++
			}
			total += j - i
			return true
		})
		cur := 0
		if typ == element.Int8 {
			cur = 128
		}
		rem := counts[cur]
		var written int
		lockedRuns(cx, t, 0, total, false, func(b []byte, i, j int) bool {
			if j > len(b) {
				j = len(b)
			}
			for k := i; k < j && written < total; {
				for rem == 0 {
					cur = (cur + 1) & 0xff
					rem = counts[cur]
				}
				take := min(rem, j-k, total-written)
				dst := b[k : k+take]
				val := byte(cur)
				for idx := range dst {
					dst[idx] = val
				}
				k += take
				rem -= take
				written += take
			}
			return true
		})
		return
	case element.Int16, element.Uint16, element.Float16:
		if n >= 4096 {
			countingSort16(cx, t, n, typ)
			return
		}
	}
	if !t.ArrayBuffer().IsShared() {
		b := t.Lock()
		defer t.Unlock()
		size := typ.Size()
		if m := len(b) / size; n > m {
			n = m
		}
		sortBytesInPlace(cx, b, n, typ)
		return
	}
	sortShared(cx, t, n, typ)
}

// countingSort16 sorts the first n elements of a 16-bit typed array using a fixed 65,536-bucket
// counting sort, avoiding any n-proportional temporary allocation.
func countingSort16(cx *engine.ExecutionContext, t *value.TypedArray, n int, typ element.Type) {
	var counts [65536]int
	var total int
	var pacer poll.Pacer
	lockedRuns(cx, t, 0, n, false, func(b []byte, i, j int) bool {
		if m := len(b) / 2; j > m {
			j = m
		}
		for k := i; k < j; k++ {
			pacer.Step(cx)
			counts[binary.LittleEndian.Uint16(b[k*2:])]++
		}
		total += j - i
		return true
	})
	var phase int
	var cur int
	var step int
	if typ == element.Float16 {
		cur = 0xFC00
	}
	nextBucket := func() (uint16, int) {
		switch typ {
		case element.Uint16:
			for cur < 65536 {
				pacer.Step(cx)
				c := counts[cur]
				v := uint16(cur)
				cur++
				if c > 0 {
					return v, c
				}
			}
		case element.Int16:
			for step < 65536 {
				pacer.Step(cx)
				idx := (0x8000 + step) & 0xFFFF
				step++
				if c := counts[idx]; c > 0 {
					return uint16(idx), c
				}
			}
		case element.Float16:
			for {
				pacer.Step(cx)
				switch phase {
				case 0:
					for cur >= 0x8000 {
						pacer.Step(cx)
						idx := cur
						cur--
						if c := counts[idx]; c > 0 {
							return uint16(idx), c
						}
					}
					phase = 1
					cur = 0x0000
				case 1:
					for cur <= 0x7C00 {
						pacer.Step(cx)
						idx := cur
						cur++
						if c := counts[idx]; c > 0 {
							return uint16(idx), c
						}
					}
					phase = 2
					cur = 0x7C01
				case 2:
					for cur <= 0x7FFF {
						pacer.Step(cx)
						idx := cur
						cur++
						if c := counts[idx]; c > 0 {
							return uint16(idx), c
						}
					}
					phase = 3
					cur = 0xFC01
				default:
					for cur <= 0xFFFF {
						pacer.Step(cx)
						idx := cur
						cur++
						if c := counts[idx]; c > 0 {
							return uint16(idx), c
						}
					}
					return 0, 0
				}
			}
		}
		return 0, 0
	}
	var curVal uint16
	var rem int
	var written int
	lockedRuns(cx, t, 0, total, false, func(b []byte, i, j int) bool {
		if m := len(b) / 2; j > m {
			j = m
		}
		for k := i; k < j && written < total; {
			pacer.Step(cx)
			if rem == 0 {
				curVal, rem = nextBucket()
				if rem == 0 {
					return false
				}
			}
			take := min(rem, j-k, total-written)
			for off := k; off < k+take; off++ {
				pacer.Step(cx)
				binary.LittleEndian.PutUint16(b[off*2:], curVal)
			}
			k += take
			rem -= take
			written += take
		}
		return true
	})
}

func checkSortScratch(cx *engine.ExecutionContext, n, elemSize int) {
	if n < 0 || elemSize <= 0 || n > limits.MaxBufferLength/elemSize || n > math.MaxInt/elemSize {
		cx.ThrowRangeError("typed array is too large to sort")
	}
}

func sortShared(cx *engine.ExecutionContext, t *value.TypedArray, n int, typ element.Type) {
	switch typ {
	case element.Int16, element.Uint16, element.Float16:
		checkSortScratch(cx, n, 2)
		vals := loadElements(cx, t, n, func(x uint64) uint16 {
			return uint16(x)
		})
		switch typ {
		case element.Int16:
			polledIntroSort(cx, len(vals), func(i, j int) bool {
				return int16(vals[i]) < int16(vals[j])
			}, func(i, j int) {
				vals[i], vals[j] = vals[j], vals[i]
			})
		case element.Uint16:
			polledIntroSort(cx, len(vals), func(i, j int) bool {
				return vals[i] < vals[j]
			}, func(i, j int) {
				vals[i], vals[j] = vals[j], vals[i]
			})
		case element.Float16:
			polledIntroSort(cx, len(vals), func(i, j int) bool {
				return float16SortKey(vals[i]) < float16SortKey(vals[j])
			}, func(i, j int) {
				vals[i], vals[j] = vals[j], vals[i]
			})
		}
		storeElements(cx, t, vals, func(v uint16) uint64 {
			return uint64(v)
		})
	case element.Int32, element.Uint32, element.Float32:
		checkSortScratch(cx, n, 4)
		vals := loadElements(cx, t, n, func(x uint64) uint32 {
			return uint32(x)
		})
		switch typ {
		case element.Int32:
			polledIntroSort(cx, len(vals), func(i, j int) bool {
				return int32(vals[i]) < int32(vals[j])
			}, func(i, j int) {
				vals[i], vals[j] = vals[j], vals[i]
			})
		case element.Uint32:
			polledIntroSort(cx, len(vals), func(i, j int) bool {
				return vals[i] < vals[j]
			}, func(i, j int) {
				vals[i], vals[j] = vals[j], vals[i]
			})
		case element.Float32:
			polledIntroSort(cx, len(vals), func(i, j int) bool {
				return float32SortKey(vals[i]) < float32SortKey(vals[j])
			}, func(i, j int) {
				vals[i], vals[j] = vals[j], vals[i]
			})
		}
		storeElements(cx, t, vals, func(v uint32) uint64 {
			return uint64(v)
		})
	case element.Float64, element.BigInt64, element.BigUint64:
		checkSortScratch(cx, n, 8)
		vals := loadElements(cx, t, n, func(x uint64) uint64 {
			return x
		})
		switch typ {
		case element.Float64:
			polledIntroSort(cx, len(vals), func(i, j int) bool {
				return float64SortKey(vals[i]) < float64SortKey(vals[j])
			}, func(i, j int) {
				vals[i], vals[j] = vals[j], vals[i]
			})
		case element.BigInt64:
			polledIntroSort(cx, len(vals), func(i, j int) bool {
				return int64(vals[i]) < int64(vals[j])
			}, func(i, j int) {
				vals[i], vals[j] = vals[j], vals[i]
			})
		case element.BigUint64:
			polledIntroSort(cx, len(vals), func(i, j int) bool {
				return vals[i] < vals[j]
			}, func(i, j int) {
				vals[i], vals[j] = vals[j], vals[i]
			})
		}
		storeElements(cx, t, vals, func(v uint64) uint64 {
			return v
		})
	}
}

func sortBytesInPlace(cx *engine.ExecutionContext, b []byte, n int, typ element.Type) {
	if n <= 1 {
		return
	}
	swap2 := func(i, j int) {
		a := binary.LittleEndian.Uint16(b[i*2:])
		c := binary.LittleEndian.Uint16(b[j*2:])
		binary.LittleEndian.PutUint16(b[i*2:], c)
		binary.LittleEndian.PutUint16(b[j*2:], a)
	}
	swap4 := func(i, j int) {
		a := binary.LittleEndian.Uint32(b[i*4:])
		c := binary.LittleEndian.Uint32(b[j*4:])
		binary.LittleEndian.PutUint32(b[i*4:], c)
		binary.LittleEndian.PutUint32(b[j*4:], a)
	}
	swap8 := func(i, j int) {
		a := binary.LittleEndian.Uint64(b[i*8:])
		c := binary.LittleEndian.Uint64(b[j*8:])
		binary.LittleEndian.PutUint64(b[i*8:], c)
		binary.LittleEndian.PutUint64(b[j*8:], a)
	}
	switch typ {
	case element.Int16:
		polledIntroSort(cx, n, func(i, j int) bool {
			return int16(binary.LittleEndian.Uint16(b[i*2:])) < int16(binary.LittleEndian.Uint16(b[j*2:]))
		}, swap2)
	case element.Uint16:
		polledIntroSort(cx, n, func(i, j int) bool {
			return binary.LittleEndian.Uint16(b[i*2:]) < binary.LittleEndian.Uint16(b[j*2:])
		}, swap2)
	case element.Float16:
		polledIntroSort(cx, n, func(i, j int) bool {
			return float16SortKey(binary.LittleEndian.Uint16(b[i*2:])) < float16SortKey(binary.LittleEndian.Uint16(b[j*2:]))
		}, swap2)
	case element.Int32:
		polledIntroSort(cx, n, func(i, j int) bool {
			return int32(binary.LittleEndian.Uint32(b[i*4:])) < int32(binary.LittleEndian.Uint32(b[j*4:]))
		}, swap4)
	case element.Uint32:
		polledIntroSort(cx, n, func(i, j int) bool {
			return binary.LittleEndian.Uint32(b[i*4:]) < binary.LittleEndian.Uint32(b[j*4:])
		}, swap4)
	case element.Float32:
		polledIntroSort(cx, n, func(i, j int) bool {
			return float32SortKey(binary.LittleEndian.Uint32(b[i*4:])) < float32SortKey(binary.LittleEndian.Uint32(b[j*4:]))
		}, swap4)
	case element.Float64:
		polledIntroSort(cx, n, func(i, j int) bool {
			return float64SortKey(binary.LittleEndian.Uint64(b[i*8:])) < float64SortKey(binary.LittleEndian.Uint64(b[j*8:]))
		}, swap8)
	case element.BigInt64:
		polledIntroSort(cx, n, func(i, j int) bool {
			return int64(binary.LittleEndian.Uint64(b[i*8:])) < int64(binary.LittleEndian.Uint64(b[j*8:]))
		}, swap8)
	case element.BigUint64:
		polledIntroSort(cx, n, func(i, j int) bool {
			return binary.LittleEndian.Uint64(b[i*8:]) < binary.LittleEndian.Uint64(b[j*8:])
		}, swap8)
	}
}

func float16SortKey(u uint16) uint16 {
	if u&0x7FFF > 0x7C00 {
		return 0xFFFF
	}
	if u&0x8000 != 0 {
		return ^u
	}
	return u ^ 0x8000
}

func float32SortKey(u uint32) uint32 {
	if u&0x7FFFFFFF > 0x7F800000 {
		return 0xFFFFFFFF
	}
	if u&0x80000000 != 0 {
		return ^u
	}
	return u ^ 0x80000000
}

func float64SortKey(u uint64) uint64 {
	if u&0x7FFFFFFFFFFFFFFF > 0x7FF0000000000000 {
		return 0xFFFFFFFFFFFFFFFF
	}
	if u&0x8000000000000000 != 0 {
		return ^u
	}
	return u ^ 0x8000000000000000
}

// polledIntroSort sorts n elements in place using a three-way introsort with periodic polling.
func polledIntroSort(cx *engine.ExecutionContext, n int, less func(i, j int) bool, swap func(i, j int)) {
	if n <= 1 {
		return
	}
	var pacer poll.Pacer
	insertionSort := func(lo, hi int) {
		for i := lo + 1; i < hi; i++ {
			pacer.Step(cx)
			for j := i; j > lo; j-- {
				pacer.Step(cx)
				if !less(j, j-1) {
					break
				}
				swap(j, j-1)
			}
		}
	}
	siftDown := func(lo, root, hi int) {
		for {
			pacer.Step(cx)
			child := 2*(root-lo) + 1 + lo
			if child >= hi {
				return
			}
			if child+1 < hi && less(child, child+1) {
				child++
			}
			if !less(root, child) {
				return
			}
			swap(root, child)
			root = child
		}
	}
	heapSort := func(lo, hi int) {
		for i := lo + (hi-lo)/2 - 1; i >= lo; i-- {
			pacer.Step(cx)
			siftDown(lo, i, hi)
		}
		for i := hi - 1; i > lo; i-- {
			pacer.Step(cx)
			swap(lo, i)
			siftDown(lo, lo, i)
		}
	}
	var introSort func(lo, hi, depthLimit int)
	introSort = func(lo, hi, depthLimit int) {
		for hi-lo > 16 {
			pacer.Step(cx)
			if depthLimit == 0 {
				heapSort(lo, hi)
				return
			}
			depthLimit--
			mid := lo + (hi-lo)/2
			if less(mid, lo) {
				swap(mid, lo)
			}
			if less(hi-1, lo) {
				swap(hi-1, lo)
			}
			if less(hi-1, mid) {
				swap(hi-1, mid)
			}
			swap(lo, mid)
			lt, i, gt := lo, lo+1, hi-1
			for i <= gt {
				pacer.Step(cx)
				if less(i, lt) {
					swap(lt, i)
					lt++
					i++
				} else if less(lt, i) {
					swap(i, gt)
					gt--
				} else {
					i++
				}
			}
			if lt-lo < hi-(gt+1) {
				introSort(lo, lt, depthLimit)
				lo = gt + 1
			} else {
				introSort(gt+1, hi, depthLimit)
				hi = lt
			}
		}
		insertionSort(lo, hi)
	}
	introSort(0, n, 2*bits.Len(uint(n)))
}

// loadElements returns the first n elements of t, which has them, decoded by decode.
func loadElements[E any](cx *engine.ExecutionContext, t *value.TypedArray, n int, decode func(x uint64) E) []E {
	typ := t.ElementType()
	size := typ.Size()
	if n >= poll.ChunkFor[E]() {
		cx.Poll()
	}
	vals := make([]E, n)
	lockedRuns(cx, t, 0, n, false, func(b []byte, i, j int) bool {
		for k := i; k < j; k++ {
			vals[k] = decode(element.Load(b[k*size:], typ))
		}
		return true
	})
	return vals
}

// storeElements stores vals encoded by encode as the first elements of t, which has room for them.
func storeElements[E any](cx *engine.ExecutionContext, t *value.TypedArray, vals []E, encode func(v E) uint64) {
	typ := t.ElementType()
	size := typ.Size()
	lockedRuns(cx, t, 0, len(vals), false, func(b []byte, i, j int) bool {
		for k := i; k < j; k++ {
			element.Store(b[k*size:], typ, encode(vals[k]))
		}
		return true
	})
}

// fillRange stores the encoding x in the elements of t from start up to end.
func fillRange(cx *engine.ExecutionContext, t *value.TypedArray, start, end int, x uint64) {
	typ := t.ElementType()
	size := typ.Size()
	if end-start <= poll.Interval {
		lockedRun(t, start, end, func(b []byte, i, j int) bool {
			fillElements(b[i*size:min(j*size, len(b))], typ, x)
			return true
		})
		return
	}
	// Every run is a copy of one pattern.
	pattern := make([]byte, poll.Interval*size)
	fillElements(pattern, typ, x)
	lockedRuns(cx, t, start, end, false, func(b []byte, i, j int) bool {
		copy(b[i*size:min(j*size, len(b))], pattern)
		return true
	})
}

// searchRange is searchElements on the elements of t.
func searchRange(cx *engine.ExecutionContext, t *value.TypedArray, x value.Value, from, to int, backward, sameValueZero bool) int {
	typ := t.ElementType()
	found := -1
	start, end := from, to
	if backward {
		start, end = to, from+1
	}
	lockedRuns(cx, t, start, end, backward, func(b []byte, i, j int) bool {
		if backward {
			found = searchElements(b, typ, x, j-1, i, true, sameValueZero)
		} else {
			found = searchElements(b, typ, x, i, j, false, sameValueZero)
		}
		return found < 0
	})
	return found
}

// copyBytesForward copies n bytes from srcBuf at srcOff to dstBuf at dstOff one at a time from
// the first on. dstBuf and srcBuf either share a data block or are both non-shared.
func copyBytesForward(cx *engine.ExecutionContext, dstBuf *value.ArrayBuffer, dstOff int, srcBuf *value.ArrayBuffer, srcOff, n int) {
	for i := 0; i < n; {
		if i > 0 {
			cx.Poll()
		}
		step := min(n-i, poll.Interval)
		copyBytesForwardRun(dstBuf, dstOff+i, srcBuf, srcOff+i, step)
		i += step
	}
}

// copyBytesForwardRun is copyBytesForward under one lock.
func copyBytesForwardRun(dstBuf *value.ArrayBuffer, dstOff int, srcBuf *value.ArrayBuffer, srcOff, n int) {
	if dstBuf.SameDataBlock(srcBuf) {
		data := srcBuf.Lock()
		defer srcBuf.Unlock()
		for i := range n {
			data[dstOff+i] = data[srcOff+i]
		}
		return
	}
	dstData, srcData := dstBuf.Bytes(), srcBuf.Bytes()
	for i := range n {
		dstData[dstOff+i] = srcData[srcOff+i]
	}
}

// storeNumbers stores the leading elements of src from 0 up to n that are numbers reading which
// runs no JavaScript in the elements of t from the element offset on, as far as they reach, and
// returns how many it stored.
func storeNumbers(cx *engine.ExecutionContext, t *value.TypedArray, offset int, src *value.Object, n int) int {
	return cx.Quiet().StoreTypedArrayNumbers(t, offset, src, n)
}

// storeNumberValues stores the leading numbers of vals in the elements of t from 0 on, as far as
// they reach, and returns how many it stored. It stores nothing in a typed array of BigInts.
// It checks for an interruption while it stores many numbers.
func storeNumberValues(cx *engine.ExecutionContext, t *value.TypedArray, vals []value.Value) int {
	for i, end := range poll.Ranges(cx, len(vals), poll.Interval) {
		if stored := storeNumberRange(t, vals, i, end); stored < end {
			return stored
		}
	}
	return len(vals)
}

// storeNumberRange is [storeNumberValues] for the values from start up to end, whose indices in t
// are those in vals. It returns the index of the first value that it did not store.
func storeNumberRange(t *value.TypedArray, vals []value.Value, start, end int) int {
	typ := t.ElementType()
	if typ.IsBigInt() {
		return start
	}
	b := t.Lock()
	defer t.Unlock()
	size := typ.Size()
	end = max(start, min(end, len(b)/size))
	for i, v := range vals[start:end] {
		if !v.IsNumber() {
			return start + i
		}
		element.Store(b[(start+i)*size:], typ, value.ElementBits(typ, v))
	}
	return end
}

// newTypedArray returns a new typed array of n elements of the type typ on a new ArrayBuffer.
func newTypedArray(cx *engine.ExecutionContext, proto *value.Object, typ element.Type, n int64) *value.Object {
	buf := cx.NewArrayBufferObject(cx.Intrinsic(value.IntrinsicArrayBufferPrototype), n*int64(typ.Size()), -1, false)
	return cx.NewTypedArrayObject(proto, typ, buf, 0, int(n))
}

// createFromConstructor implements TypedArrayCreateFromConstructor. The access mode is write when write is set.
func createFromConstructor(cx *engine.ExecutionContext, c *value.Object, args []value.Value, write bool) (*value.Object, *value.TypedArray) {
	r := value.ObjectValue(cx.Construct(c, args, c))
	o, t, n := validateTypedArrayAccess(cx, r, write, "typed array constructor")
	if len(args) == 1 && args[0].IsNumber() && float64(n) < args[0].Number() {
		cx.ThrowTypeError("typed array constructor returned a too short typed array")
	}
	return o, t
}

// typedArraySpeciesCreate implements TypedArraySpeciesCreate. The access mode is write when write is set.
func typedArraySpeciesCreate(cx *engine.ExecutionContext, exemplar *value.Object, t *value.TypedArray, args []value.Value, write bool) (*value.Object, *value.TypedArray) {
	c := speciesConstructor(cx, exemplar, cx.Intrinsic(engine.TypedArrayConstructorIntrinsic(t.ElementType())))
	o, r := createFromConstructor(cx, c, args, write)
	if r.ElementType().IsBigInt() != t.ElementType().IsBigInt() {
		cx.ThrowTypeError("typed array species constructor returned a typed array of a different content type")
	}
	return o, r
}

// typedArrayCreateSameType implements TypedArrayCreateSameType.
func typedArrayCreateSameType(cx *engine.ExecutionContext, t *value.TypedArray, n int) (*value.Object, *value.TypedArray) {
	typ := t.ElementType()
	o := newTypedArray(cx, cx.Intrinsic(engine.TypedArrayPrototypeIntrinsic(typ)), typ, int64(n))
	return o, value.TypedArrayData(value.ObjectValue(o))
}

// copyConverted stores the n elements of the type from in src as elements of the type to in dst.
func copyConverted(dst []byte, to element.Type, src []byte, from element.Type, n int) {
	if from == to {
		copy(dst[:n*to.Size()], src)
		return
	}
	fs, ts := from.Size(), to.Size()
	for i := range n {
		x := element.Load(src[i*fs:], from)
		element.Store(dst[i*ts:], to, element.Convert(from, to, x))
	}
}

// storePlainArrayElements copies the n elements of the plain dense array src into the newly
// created non-BigInt typed array o (with state t).
func storePlainArrayElements(cx *engine.ExecutionContext, o *value.Object, t *value.TypedArray, src *value.Object, n int) {
	i := storeNumbers(cx, t, 0, src, n)
	if i >= n {
		return
	}
	if i == n-1 {
		storeAt(cx, o, t, i, getAt(cx, src, int64(i)))
		return
	}
	// Snapshot the remaining elements before user-observable conversions can mutate src.
	rem := engine.MakeValues(cx, int64(n-i))
	for j := i; j < n; j++ {
		cx.PollAt(int64(j))
		if e, ok := value.Element(src, int64(j)); ok {
			rem[j-i] = e
		} else {
			rem[j-i] = value.Undefined
		}
	}
	for j, v := range rem {
		storeAt(cx, o, t, i+j, v)
	}
}

// builtinNumberTypedArrayType returns the element type of c when c is one of the built-in
// non-BigInt TypedArray constructors of the current realm.
func builtinNumberTypedArrayType(cx *engine.ExecutionContext, c *value.Object) (element.Type, bool) {
	for typ := range element.BigInt64 {
		if c == cx.Intrinsic(engine.TypedArrayConstructorIntrinsic(typ)) {
			return typ, true
		}
	}
	return 0, false
}

// constructTypedArray implements the typed array constructors for the element type typ.
func constructTypedArray(cx *engine.ExecutionContext, typ element.Type, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	name := typedArrayNames[typ]
	if nt == nil {
		cx.ThrowTypeError("constructor " + name + " requires 'new'")
	}
	defaultProto := engine.TypedArrayPrototypeIntrinsic(typ)
	size := typ.Size()
	first := arg(args, 0)
	if !first.IsObject() {
		var n int64
		if len(args) > 0 {
			n = toIndex(cx, first)
		}
		proto := cx.GetPrototypeFromConstructor(nt, defaultProto)
		return value.ObjectValue(newTypedArray(cx, proto, typ, n))
	}
	proto := cx.GetPrototypeFromConstructor(nt, defaultProto)
	if src := value.TypedArrayData(first); src != nil {
		n, ok := src.Length()
		if !ok {
			cx.ThrowTypeError("cannot construct " + name + " from a detached or out of bounds typed array")
		}
		if src.ElementType().IsBigInt() != typ.IsBigInt() {
			cx.ThrowTypeError("cannot mix BigInt and other types, use explicit conversions")
		}
		o := newTypedArray(cx, proto, typ, int64(n))
		t := value.TypedArrayData(value.ObjectValue(o))
		if src.ArrayBuffer().IsShared() && src.ElementType() == typ {
			// The shared bytes are copied directly, without the copy that elementsOf makes.
			copyElements(cx, t, 0, src, n)
		} else {
			storeConverted(cx, t, 0, elementsOf(cx, src), src.ElementType(), n)
		}
		return value.ObjectValue(o)
	}
	if b := value.ArrayBufferData(first); b != nil {
		offset := toIndex(cx, arg(args, 1))
		if offset%int64(size) != 0 {
			cx.ThrowRangeError("start offset of " + name + " should be a multiple of " + itoa(int64(size)))
		}
		fixed := !b.IsResizable()
		length := arg(args, 2)
		var newLength int64
		if !length.IsUndefined() {
			newLength = toIndex(cx, length)
		}
		if b.IsDetached() {
			cx.ThrowTypeError("cannot construct " + name + " on a detached ArrayBuffer")
		}
		bl := int64(b.ByteLength())
		if length.IsUndefined() && !fixed {
			if offset > bl {
				cx.ThrowRangeError("start offset " + itoa(offset) + " is outside the bounds of the buffer")
			}
			return value.ObjectValue(cx.NewTypedArrayObject(proto, typ, first.Object(), int(offset), -1))
		}
		var newByteLength int64
		if length.IsUndefined() {
			if bl%int64(size) != 0 {
				cx.ThrowRangeError("byte length of " + name + " should be a multiple of " + itoa(int64(size)))
			}
			newByteLength = bl - offset
			if newByteLength < 0 {
				cx.ThrowRangeError("start offset " + itoa(offset) + " is outside the bounds of the buffer")
			}
		} else {
			newByteLength = newLength * int64(size)
			if offset+newByteLength > bl {
				cx.ThrowRangeError("invalid typed array length: " + itoa(newLength))
			}
		}
		return value.ObjectValue(cx.NewTypedArrayObject(proto, typ, first.Object(), int(offset), int(newByteLength/int64(size))))
	}
	if m := cx.GetMethod(first, cx.WellKnownSymbol(value.SymbolIterator)); m != nil {
		if !typ.IsBigInt() && m == cx.Intrinsic(value.IntrinsicArrayPrototypeValues) {
			if src, n, ok := cx.Quiet().PlainDenseArray(first); ok {
				o := newTypedArray(cx, proto, typ, int64(n))
				t := value.TypedArrayData(value.ObjectValue(o))
				storePlainArrayElements(cx, o, t, src, n)
				return value.ObjectValue(o)
			}
		}
		vals := cx.IteratorToList(first, m)
		o := newTypedArray(cx, proto, typ, int64(len(vals)))
		t := value.TypedArrayData(value.ObjectValue(o))
		for i := storeNumberValues(cx, t, vals); i < len(vals); i++ {
			storeAt(cx, o, t, i, vals[i])
		}
		return value.ObjectValue(o)
	}
	src := first.Object()
	n := cx.LengthOfArrayLike(src)
	o := newTypedArray(cx, proto, typ, n)
	t := value.TypedArrayData(value.ObjectValue(o))
	for i := range n {
		storeAt(cx, o, t, int(i), getAt(cx, src, i))
	}
	return value.ObjectValue(o)
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}

// searchElements returns the index of the first element of the type typ in b from from up to to
// (downward from from to to when backward is set) that equals x, or -1. sameValueZero selects
// SameValueZero instead of IsStrictlyEqual.
func searchElements(b []byte, typ element.Type, x value.Value, from, to int, backward, sameValueZero bool) int {
	if typ.IsBigInt() != x.IsBigInt() || !typ.IsBigInt() && !x.IsNumber() {
		return -1
	}
	if typ.IsBigInt() {
		var bits uint64
		if typ == element.BigInt64 {
			v, ok := x.BigInt64()
			if !ok {
				return -1
			}
			bits = uint64(v)
		} else {
			if v, ok := x.BigInt64(); ok {
				if v < 0 {
					return -1
				}
				bits = uint64(v)
			} else {
				v := x.BigInt()
				if !v.IsUint64() {
					return -1
				}
				bits = v.Uint64()
			}
		}
		return searchBits(b, typ, bits, from, to, backward)
	}
	isFloat := typ == element.Float16 || typ == element.Float32 || typ == element.Float64
	// A number other than NaN, and other than a zero for a floating-point type, has at
	// most one encoding, which the elements equal to it have.
	if f := x.Number(); f == f && (f != 0 || !isFloat) {
		bits := value.ElementBits(typ, x)
		if element.DecodeNumber(typ, bits) != f {
			return -1
		}
		return searchBits(b, typ, bits, from, to, backward)
	}
	size := typ.Size()
	match := func(i int) bool {
		bits := element.Load(b[i*size:], typ)
		f := element.DecodeNumber(typ, bits)
		return f == x.Number() || sameValueZero && f != f && x.Number() != x.Number()
	}
	if backward {
		for i := from; i >= to; i-- {
			if match(i) {
				return i
			}
		}
		return -1
	}
	for i := from; i < to; i++ {
		if match(i) {
			return i
		}
	}
	return -1
}

// searchBits is searchElements for the elements whose encoding is bits.
func searchBits(b []byte, typ element.Type, bits uint64, from, to int, backward bool) int {
	size := typ.Size()
	// A loaded encoding has no bits above the element size.
	bits &= 1<<(8*size) - 1
	switch size {
	case 1:
		if backward {
			if from < to {
				return -1
			}
			if i := bytes.LastIndexByte(b[to:from+1], byte(bits)); i >= 0 {
				return to + i
			}
			return -1
		}
		if from >= to {
			return -1
		}
		if i := bytes.IndexByte(b[from:to], byte(bits)); i >= 0 {
			return from + i
		}
		return -1
	case 2:
		want := uint16(bits)
		if backward {
			if from < to {
				return -1
			}
			s := b[:(from+1)*2]
			end := to * 2
			for off := from * 2; off >= end; off -= 2 {
				if binary.LittleEndian.Uint16(s[off:off+2]) == want {
					return off >> 1
				}
			}
			return -1
		}
		if from >= to {
			return -1
		}
		s := b[from*2 : to*2]
		for off := 0; len(s) >= 2; off++ {
			if binary.LittleEndian.Uint16(s) == want {
				return from + off
			}
			s = s[2:]
		}
		return -1
	case 4:
		want := uint32(bits)
		if backward {
			if from < to {
				return -1
			}
			s := b[:(from+1)*4]
			end := to * 4
			for off := from * 4; off >= end; off -= 4 {
				if binary.LittleEndian.Uint32(s[off:off+4]) == want {
					return off >> 2
				}
			}
			return -1
		}
		if from >= to {
			return -1
		}
		s := b[from*4 : to*4]
		for off := 0; len(s) >= 4; off++ {
			if binary.LittleEndian.Uint32(s) == want {
				return from + off
			}
			s = s[4:]
		}
		return -1
	case 8:
		if backward {
			if from < to {
				return -1
			}
			s := b[:(from+1)*8]
			end := to * 8
			for off := from * 8; off >= end; off -= 8 {
				if binary.LittleEndian.Uint64(s[off:off+8]) == bits {
					return off >> 3
				}
			}
			return -1
		}
		if from >= to {
			return -1
		}
		s := b[from*8 : to*8]
		for off := 0; len(s) >= 8; off++ {
			if binary.LittleEndian.Uint64(s) == bits {
				return from + off
			}
			s = s[8:]
		}
		return -1
	}
	return -1
}

// fillElements stores the encoding x of an element of the type typ in every element of b.
func fillElements(b []byte, typ element.Type, x uint64) {
	size := typ.Size()
	if len(b) < size {
		return
	}
	element.Store(b, typ, x)
	for n := size; n < len(b); n *= 2 {
		copy(b[n:], b[:n])
	}
}

func requireTypedArray(cx *engine.ExecutionContext, t *value.TypedArray, what string) {
	if t == nil {
		throwNotTypedArray(cx, what)
	}
}

func throwNotTypedArray(cx *engine.ExecutionContext, what string) {
	cx.ThrowTypeError("%TypedArray%.prototype." + what + ": this is not a typed array")
}

var (
	nativeTypedArrayConstructor    = engine.RegisterNative(typedArrayConstructor)
	nativeTypedArrayFrom           = engine.RegisterNative(typedArrayFrom)
	nativeTypedArrayOf             = engine.RegisterNative(typedArrayOf)
	nativeTypedArrayBuffer         = engine.RegisterNative(typedArrayBuffer)
	nativeTypedArrayByteLength     = engine.RegisterNative(typedArrayByteLength)
	nativeTypedArrayByteOffset     = engine.RegisterNative(typedArrayByteOffset)
	nativeTypedArrayLengthGetter   = engine.RegisterNative(typedArrayLengthGetter)
	nativeTypedArrayToStringTag    = engine.RegisterNative(typedArrayToStringTag)
	nativeTypedArrayAt             = engine.RegisterNative(typedArrayAt)
	nativeTypedArrayCopyWithin     = engine.RegisterNative(typedArrayCopyWithin)
	nativeTypedArrayEvery          = engine.RegisterNative(typedArrayEvery)
	nativeTypedArrayForEach        = engine.RegisterNative(typedArrayForEach)
	nativeTypedArrayFill           = engine.RegisterNative(typedArrayFill)
	nativeTypedArrayFilter         = engine.RegisterNative(typedArrayFilter)
	nativeTypedArrayJoin           = engine.RegisterNative(typedArrayJoin)
	nativeTypedArrayMap            = engine.RegisterNative(typedArrayMap)
	nativeTypedArrayReverse        = engine.RegisterNative(typedArrayReverse)
	nativeTypedArraySet            = engine.RegisterNative(typedArraySet)
	nativeTypedArraySlice          = engine.RegisterNative(typedArraySlice)
	nativeTypedArraySort           = engine.RegisterNative(typedArraySort)
	nativeTypedArraySubarray       = engine.RegisterNative(typedArraySubarray)
	nativeTypedArrayToLocaleString = engine.RegisterNative(typedArrayToLocaleString)
	nativeTypedArrayToReversed     = engine.RegisterNative(typedArrayToReversed)
	nativeTypedArrayToSorted       = engine.RegisterNative(typedArrayToSorted)
	nativeTypedArrayWith           = engine.RegisterNative(typedArrayWith)
)

func initTypedArrays(cx *engine.ExecutionContext) {
	proto := cx.NewOrdinaryObject()
	ctor := cx.NewNativeConstructor("TypedArray", 0, nativeTypedArrayConstructor)
	cx.Define(ctor, cx.Key(value.KeyPrototype), value.ObjectValue(proto), 0)
	cx.Define(proto, cx.Key(value.KeyConstructor), value.ObjectValue(ctor), value.FlagsHidden)
	speciesGetter(cx, ctor)

	method(cx, ctor, "from", 1, nativeTypedArrayFrom)
	method(cx, ctor, "of", 0, nativeTypedArrayOf)

	getter(cx, proto, cx.InternUnpolled("buffer"), "buffer", nativeTypedArrayBuffer)
	getter(cx, proto, cx.InternUnpolled("byteLength"), "byteLength", nativeTypedArrayByteLength)
	getter(cx, proto, cx.InternUnpolled("byteOffset"), "byteOffset", nativeTypedArrayByteOffset)
	lengthGetter := cx.NewNative("get length", 0, nativeTypedArrayLengthGetter)
	cx.SetIntrinsic(value.IntrinsicTypedArrayPrototypeLengthGetter, lengthGetter)
	cx.DefineAccessor(proto, cx.Key(value.KeyLength), lengthGetter, nil, value.FlagConfigurable)
	getter(cx, proto, cx.WellKnownSymbol(value.SymbolToStringTag), "[Symbol.toStringTag]", nativeTypedArrayToStringTag)

	method(cx, proto, "at", 1, nativeTypedArrayAt)
	method(cx, proto, "copyWithin", 2, nativeTypedArrayCopyWithin)
	method(cx, proto, "entries", 0, nativeTypedArrayEntries)
	method(cx, proto, "keys", 0, nativeTypedArrayKeys)
	values := method(cx, proto, "values", 0, nativeTypedArrayValues)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolIterator), value.ObjectValue(values), value.FlagsHidden)

	method(cx, proto, "find", 1, nativeTypedArrayFind)
	method(cx, proto, "findIndex", 1, nativeTypedArrayFindIndex)
	method(cx, proto, "findLast", 1, nativeTypedArrayFindLast)
	method(cx, proto, "findLastIndex", 1, nativeTypedArrayFindLastIndex)
	method(cx, proto, "some", 1, nativeTypedArraySome)
	method(cx, proto, "every", 1, nativeTypedArrayEvery)
	method(cx, proto, "forEach", 1, nativeTypedArrayForEach)
	method(cx, proto, "fill", 1, nativeTypedArrayFill)
	method(cx, proto, "filter", 1, nativeTypedArrayFilter)
	method(cx, proto, "includes", 1, nativeTypedArrayIncludes)
	method(cx, proto, "indexOf", 1, nativeTypedArrayIndexOf)
	method(cx, proto, "lastIndexOf", 1, nativeTypedArrayLastIndexOf)
	method(cx, proto, "join", 1, nativeTypedArrayJoin)
	method(cx, proto, "map", 1, nativeTypedArrayMap)
	method(cx, proto, "reduce", 1, nativeTypedArrayReduce)
	method(cx, proto, "reduceRight", 1, nativeTypedArrayReduceRight)
	method(cx, proto, "reverse", 0, nativeTypedArrayReverse)
	method(cx, proto, "set", 1, nativeTypedArraySet)
	method(cx, proto, "slice", 2, nativeTypedArraySlice)
	method(cx, proto, "sort", 1, nativeTypedArraySort)
	method(cx, proto, "subarray", 2, nativeTypedArraySubarray)
	toLocaleString := nativeTypedArrayToLocaleString
	if h := intlHooksOf(cx); h.TypedArrayToLocaleString != (value.Native{}) {
		toLocaleString = h.TypedArrayToLocaleString
	}
	method(cx, proto, "toLocaleString", 0, toLocaleString)
	method(cx, proto, "toReversed", 0, nativeTypedArrayToReversed)
	method(cx, proto, "toSorted", 1, nativeTypedArrayToSorted)
	method(cx, proto, "with", 2, nativeTypedArrayWith)
	cx.Define(proto, cx.Key(value.KeyToString), cx.IntrinsicValue(value.IntrinsicArrayPrototypeToString), value.FlagsHidden)

	for typ := range element.TypeCount {
		name := typedArrayNames[typ]
		p := cx.NewObject(proto)
		cx.SetIntrinsic(engine.TypedArrayPrototypeIntrinsic(typ), p)
		c := cx.NewNativeConstructorWithProtoAndState(ctor, wtf8.String(name), 3, nativeTypedArraySubtypeConstructor, typ)
		cx.SetIntrinsic(engine.TypedArrayConstructorIntrinsic(typ), c)
		cx.DefineConstructorPrototype(c, engine.TypedArrayPrototypeIntrinsic(typ))
		cx.Define(p, cx.Key(value.KeyConstructor), value.ObjectValue(c), value.FlagsHidden)
		cx.FillBinaryGlobal(wtf8.String(name), c)
		bpe := value.Number(float64(typ.Size()))
		constant(cx, c, "BYTES_PER_ELEMENT", bpe)
		constant(cx, p, "BYTES_PER_ELEMENT", bpe)
	}
	initUint8ArrayBase64(cx)
}

func typedArrayConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cx.ThrowTypeError("abstract class TypedArray not directly constructable")
	return value.Undefined
}

func typedArrayFrom(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if !this.IsCallable() || !cx.IsConstructor(this.Object()) {
		cx.ThrowTypeError(cx.DisplayString(this) + " is not a constructor")
	}
	c := this.Object()
	source, mapFn, thisArg := arg(args, 0), arg(args, 1), arg(args, 2)
	if !mapFn.IsUndefined() && !mapFn.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(mapFn) + " is not a function")
	}
	mapped := func(v value.Value, i int) value.Value {
		if mapFn.IsUndefined() {
			return v
		}
		return cx.Call(mapFn.Object(), thisArg, v, value.Number(float64(i)))
	}
	if m := cx.GetMethod(source, cx.WellKnownSymbol(value.SymbolIterator)); m != nil {
		if mapFn.IsUndefined() && m == cx.Intrinsic(value.IntrinsicArrayPrototypeValues) {
			if typ, ok := builtinNumberTypedArrayType(cx, c); ok {
				if src, n, ok := cx.Quiet().PlainDenseArray(source); ok {
					o := newTypedArray(cx, cx.Intrinsic(engine.TypedArrayPrototypeIntrinsic(typ)), typ, int64(n))
					t := value.TypedArrayData(value.ObjectValue(o))
					storePlainArrayElements(cx, o, t, src, n)
					return value.ObjectValue(o)
				}
			}
		}
		vals := cx.IteratorToList(source, m)
		o, t := createFromConstructor(cx, c, []value.Value{value.Number(float64(len(vals)))}, true)
		var i int
		if mapFn.IsUndefined() {
			i = storeNumberValues(cx, t, vals)
		}
		for ; i < len(vals); i++ {
			storeAt(cx, o, t, i, mapped(vals[i], i))
		}
		return value.ObjectValue(o)
	}
	src := cx.ToObject(source)
	n := cx.LengthOfArrayLike(src)
	o, t := createFromConstructor(cx, c, []value.Value{value.Number(float64(n))}, true)
	for i := range n {
		storeAt(cx, o, t, int(i), mapped(getAt(cx, src, i), int(i)))
	}
	return value.ObjectValue(o)
}

func typedArrayOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if !this.IsCallable() || !cx.IsConstructor(this.Object()) {
		cx.ThrowTypeError(cx.DisplayString(this) + " is not a constructor")
	}
	o, t := createFromConstructor(cx, this.Object(), []value.Value{value.Number(float64(len(args)))}, true)
	for i, v := range args {
		storeAt(cx, o, t, i, v)
	}
	return value.ObjectValue(o)
}

func typedArrayBuffer(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := value.TypedArrayData(this)
	requireTypedArray(cx, t, "buffer")
	return value.ObjectValue(t.Buffer())
}

func typedArrayByteLength(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := value.TypedArrayData(this)
	requireTypedArray(cx, t, "byteLength")
	n, _ := t.Length()
	return value.Number(float64(n * t.ElementType().Size()))
}

func typedArrayByteOffset(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := value.TypedArrayData(this)
	requireTypedArray(cx, t, "byteOffset")
	if _, ok := t.Length(); !ok {
		return value.Number(0)
	}
	return value.Number(float64(t.ByteOffset()))
}

func typedArrayLengthGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := value.TypedArrayData(this)
	requireTypedArray(cx, t, "length")
	n, _ := t.Length()
	return value.Number(float64(n))
}

func typedArrayToStringTag(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := value.TypedArrayData(this)
	if t == nil {
		return value.Undefined
	}
	return cx.NewString(wtf8.String(typedArrayNames[t.ElementType()]))
}

func typedArrayAt(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, _, n := validateTypedArray(cx, this, "%TypedArray%.prototype.at")
	i := cx.ToIntegerOrInfinity(arg(args, 0))
	if i < 0 {
		i += float64(n)
	}
	if i < 0 || i >= float64(n) {
		return value.Undefined
	}
	return getAt(cx, o, int64(i))
}

func typedArrayCopyWithin(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, t, n := validateWritableTypedArray(cx, this, "%TypedArray%.prototype.copyWithin")
	target := numconv.RelativeIndex(cx.ToIntegerOrInfinity(arg(args, 0)), n)
	start, end := relativeRange(cx, arg(args, 1), arg(args, 2), n)
	count := min(end-start, n-target)
	if count > 0 {
		n, ok := t.Length()
		if !ok {
			cx.ThrowTypeError("%TypedArray%.prototype.copyWithin: the typed array is detached or out of bounds")
		}
		size := t.ElementType().Size()
		limit := n * size
		from, to := start*size, target*size
		if c := min(count*size, limit-from, limit-to); c > 0 {
			buf := t.ArrayBuffer()
			cx.CopyBufferBytes(buf, t.ByteOffset()+to, buf, t.ByteOffset()+from, c)
		}
	}
	return value.ObjectValue(o)
}

var (
	nativeTypedArrayEntries = engine.RegisterNative(typedArrayIterationNative("entries", quiet.IterateEntries))
	nativeTypedArrayKeys    = engine.RegisterNative(typedArrayIterationNative("keys", quiet.IterateKeys))
	nativeTypedArrayValues  = engine.RegisterNative(typedArrayIterationNative("values", quiet.IterateValues))
)

// typedArrayIterationNative returns the method name of %TypedArray%.prototype, which returns an
// Array Iterator of kind.
//
//go:noinline
func typedArrayIterationNative(name string, kind quiet.IterationKind) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		o, _, _ := validateTypedArray(cx, this, "%TypedArray%.prototype."+name)
		return value.ObjectValue(cx.NewArrayIterator(o, kind))
	}
}

var (
	nativeTypedArrayFind          = engine.RegisterNative(typedArrayFindNative("find", false, foundElement))
	nativeTypedArrayFindIndex     = engine.RegisterNative(typedArrayFindNative("findIndex", false, foundIndex))
	nativeTypedArrayFindLast      = engine.RegisterNative(typedArrayFindNative("findLast", true, foundElement))
	nativeTypedArrayFindLastIndex = engine.RegisterNative(typedArrayFindNative("findLastIndex", true, foundIndex))
	nativeTypedArraySome          = engine.RegisterNative(typedArrayFindNative("some", false, foundAny))
)

// typedArrayFindNative returns the method name of %TypedArray%.prototype, which calls a callback for
// the elements in order until it returns true, and returns result for that element. With backward,
// the method starts at the last element.
//
//go:noinline
func typedArrayFindNative(name string, backward bool, result func(found bool, i int, v value.Value) value.Value) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		o, _, n := validateTypedArray(cx, this, "%TypedArray%.prototype."+name)
		f := callback(cx, args, name)
		thisArg := arg(args, 1)
		for j := range n {
			i := j
			if backward {
				i = n - 1 - j
			}
			v := getAt(cx, o, int64(i))
			if value.ToBoolean(cx.Call(f, thisArg, v, value.Number(float64(i)), value.ObjectValue(o))) {
				return result(true, i, v)
			}
		}
		return result(false, -1, value.Undefined)
	}
}

func foundElement(found bool, i int, v value.Value) value.Value {
	return v
}

func foundIndex(found bool, i int, v value.Value) value.Value {
	return value.Number(float64(i))
}

func foundAny(found bool, i int, v value.Value) value.Value {
	return value.Bool(found)
}

// typedArrayEvery implements %TypedArray%.prototype.every.
func typedArrayEvery(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, _, n := validateTypedArray(cx, this, "%TypedArray%.prototype.every")
	f := callback(cx, args, "every")
	thisArg := arg(args, 1)
	for i := range n {
		v := getAt(cx, o, int64(i))
		if !value.ToBoolean(cx.Call(f, thisArg, v, value.Number(float64(i)), value.ObjectValue(o))) {
			return value.False
		}
	}
	return value.True
}

func typedArrayForEach(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, _, n := validateTypedArray(cx, this, "%TypedArray%.prototype.forEach")
	f := callback(cx, args, "forEach")
	thisArg := arg(args, 1)
	for i := range n {
		cx.Call(f, thisArg, getAt(cx, o, int64(i)), value.Number(float64(i)), value.ObjectValue(o))
	}
	return value.Undefined
}

func typedArrayFill(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, t, n := validateWritableTypedArray(cx, this, "%TypedArray%.prototype.fill")
	typ := t.ElementType()
	v := cx.ToElementValue(typ, arg(args, 0))
	start, end := relativeRange(cx, arg(args, 1), arg(args, 2), n)
	cur, ok := t.Length()
	if !ok {
		cx.ThrowTypeError("%TypedArray%.prototype.fill: the typed array is detached or out of bounds")
	}
	end = min(end, cur)
	if start < end {
		fillRange(cx, t, start, end, value.ElementBits(typ, v))
	}
	return value.ObjectValue(o)
}

func typedArrayFilter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, t, n := validateTypedArray(cx, this, "%TypedArray%.prototype.filter")
	f := callback(cx, args, "filter")
	thisArg := arg(args, 1)
	var kept []value.Value
	for i := range n {
		v := getAt(cx, o, int64(i))
		if value.ToBoolean(cx.Call(f, thisArg, v, value.Number(float64(i)), value.ObjectValue(o))) {
			kept = cx.AppendListValue(kept, v)
		}
	}
	a, at := typedArraySpeciesCreate(cx, o, t, []value.Value{value.Number(float64(len(kept)))}, true)
	for i, v := range kept {
		storeAt(cx, a, at, i, v)
	}
	return value.ObjectValue(a)
}

var (
	nativeTypedArrayIncludes    = engine.RegisterNative(typedArraySearchNative("includes", false, true))
	nativeTypedArrayIndexOf     = engine.RegisterNative(typedArraySearchNative("indexOf", false, false))
	nativeTypedArrayLastIndexOf = engine.RegisterNative(typedArraySearchNative("lastIndexOf", true, false))
)

// typedArraySearchNative returns the method name of %TypedArray%.prototype, which searches a typed
// array for a value. With backward, the method goes from the end of the array to its start. With
// sameValueZero, it compares by SameValueZero and returns whether it finds the value. Otherwise, it
// compares by IsStrictlyEqual and returns the index.
//
//go:noinline
func typedArraySearchNative(name string, backward, sameValueZero bool) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		notFound := value.Number(-1)
		if sameValueZero {
			notFound = value.False
		}
		_, t, n := validateTypedArray(cx, this, "%TypedArray%.prototype."+name)
		if n == 0 {
			return notFound
		}
		x := arg(args, 0)
		var from, to int
		if backward {
			from = n - 1
			if len(args) > 1 {
				f := cx.ToIntegerOrInfinity(args[1])
				if math.IsInf(f, -1) {
					return notFound
				}
				if f >= 0 {
					from = int(min(f, float64(n-1)))
				} else if float64(n)+f < 0 {
					return notFound
				} else {
					from = int(float64(n) + f)
				}
			}
			to = 0
		} else {
			f := cx.ToIntegerOrInfinity(arg(args, 1))
			if math.IsInf(f, 1) {
				return notFound
			}
			from = numconv.RelativeIndex(f, n)
			to = n
		}
		// The conversion of the index may have shrunk the buffer: the elements beyond its end are undefined.
		cur, _ := t.Length()
		if sameValueZero && x.IsUndefined() && from < to && to > cur {
			return value.True
		}
		if backward {
			from = min(from, cur-1)
		} else {
			to = min(to, cur)
		}
		i := searchRange(cx, t, x, from, to, backward, sameValueZero)
		if sameValueZero {
			return value.Bool(i >= 0)
		}
		return value.Number(float64(i))
	}
}

func typedArrayJoin(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, t, n := validateTypedArray(cx, this, "%TypedArray%.prototype.join")
	sep := wtf8.String(",")
	sepASCII := true
	if s := arg(args, 0); !s.IsUndefined() {
		sv := cx.ToStringValue(s)
		sep = sv.String()
		sepASCII = sv.IsASCII()
	}
	if n == 0 {
		return cx.NewString("")
	}
	cur, ok := t.Length()
	live := 0
	if ok {
		live = min(n, cur)
	}
	if typedArrayJoinOverflows(n, live, sep) {
		cx.ThrowRangeError("invalid string length")
	}
	if sepASCII {
		switch t.ElementType() {
		case element.Int8, element.Uint8, element.Uint8Clamped,
			element.Int16, element.Uint16, element.Int32, element.Uint32:
			return joinIntTypedArray(cx, t, n, live, string(sep))
		}
	}
	b := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
	for i := range n {
		cx.PollAt(int64(i))
		if i > 0 {
			if !b.TryWriteString(cx, sep) {
				cx.ThrowRangeError("invalid string length")
			}
		}
		if e := getAt(cx, o, int64(i)); !e.IsUndefined() {
			if !tryWriteString(cx, &b, e) {
				cx.ThrowRangeError("invalid string length")
			}
		}
	}
	return cx.NewBuilderString(&b.Builder)
}

// typedArrayJoinOverflows reports whether joining a typed array of length n with live non-undefined
// elements and separator sep is guaranteed to exceed limits.MaxStringLength bytes.
func typedArrayJoinOverflows(n, live int, sep wtf8.String) bool {
	if n <= 0 {
		return false
	}
	if live > limits.MaxStringLength {
		return true
	}
	if n == 1 || len(sep) == 0 {
		return false
	}
	// Each live element formats to at least one ASCII byte, and any adjacent separators around
	// undefined elements can merge at most one surrogate pair (2 bytes) per boundary.
	step := len(sep)
	if wtf8.JoinsPair(sep, sep) {
		step -= 2
	}
	rem := int64(limits.MaxStringLength) - int64(live)
	if int64(len(sep)) > rem {
		return true
	}
	return int64(n-2) > (rem-int64(len(sep)))/int64(step)
}

func appendUint8Digits(dst []byte, v byte) []byte {
	if v >= 100 {
		return append(dst, '0'+v/100, '0'+(v/10)%10, '0'+v%10)
	}
	if v >= 10 {
		return append(dst, '0'+v/10, '0'+v%10)
	}
	return append(dst, '0'+v)
}

func appendIntElem(dst, b []byte, typ element.Type, k int) []byte {
	switch typ {
	case element.Uint8, element.Uint8Clamped:
		return appendUint8Digits(dst, b[k])
	case element.Int8:
		return strconv.AppendInt(dst, int64(int8(b[k])), 10)
	case element.Uint16:
		return strconv.AppendUint(dst, uint64(binary.LittleEndian.Uint16(b[k*2:])), 10)
	case element.Int16:
		return strconv.AppendInt(dst, int64(int16(binary.LittleEndian.Uint16(b[k*2:]))), 10)
	case element.Uint32:
		return strconv.AppendUint(dst, uint64(binary.LittleEndian.Uint32(b[k*4:])), 10)
	case element.Int32:
		return strconv.AppendInt(dst, int64(int32(binary.LittleEndian.Uint32(b[k*4:]))), 10)
	default:
		panic("unexpected typed array element type")
	}
}

// joinIntTypedArray joins the first n elements of a non-BigInt integer typed array with an ASCII separator.
func joinIntTypedArray(cx *engine.ExecutionContext, t *value.TypedArray, n, live int, sep string) value.Value {
	sepTotal := (n - 1) * len(sep)
	sepLen := int64(len(sep))
	typ := t.ElementType()
	size := typ.Size()
	maxDigits := 11
	switch typ {
	case element.Uint8, element.Uint8Clamped:
		maxDigits = 3
	case element.Int8:
		maxDigits = 4
	case element.Uint16:
		maxDigits = 5
	case element.Int16:
		maxDigits = 6
	case element.Uint32:
		maxDigits = 10
	}
	if int64(sepTotal)+int64(live)*int64(maxDigits) <= 256 {
		return joinIntTypedArrayShort(cx, t, n, live, sep, typ, size)
	}
	perElem := 4
	if typ == element.Uint8 || typ == element.Uint8Clamped {
		perElem = 3
	}
	est := min(sepTotal+min(live, limits.MaxStringLength/perElem)*perElem, limits.MaxStringLength)
	var sb strings.Builder
	sb.Grow(min(est, poll.Interval))
	var numBuf [16]byte
	writeSep := func() {
		if sb.Len()+len(sep) > limits.MaxStringLength {
			cx.ThrowRangeError("invalid string length")
		}
		if len(sep) <= poll.Interval {
			sb.WriteString(sep)
			return
		}
		for off, end := range poll.Ranges(cx, len(sep), poll.Interval) {
			sb.WriteString(sep[off:end])
		}
	}
	appendNum := func(k int, num []byte) {
		if k > 0 {
			writeSep()
		}
		if sb.Len()+len(num) > limits.MaxStringLength {
			cx.ThrowRangeError("invalid string length")
		}
		sb.Write(num)
	}
	if live > 0 {
		if len(sep) > poll.Interval {
			for k := range live {
				if k > 0 {
					cx.Poll()
				}
				var elem []byte
				lockedRun(t, k, k+1, func(b []byte, i, _ int) bool {
					if i < len(b)/size {
						elem = appendIntElem(numBuf[:0], b, typ, i)
					}
					return true
				})
				if elem != nil {
					appendNum(k, elem)
				} else if k > 0 {
					writeSep()
				}
			}
		} else {
			stepLimit := poll.Interval
			if len(sep) > 1 {
				stepLimit = max(1, poll.Interval/max(1, len(sep)+11))
			}
			lockedRunsStep(cx, t, 0, live, stepLimit, false, func(b []byte, i, j int) bool {
				end := min(j, len(b)/size)
				if i < end && int64(sb.Len())+int64(end-i)*(sepLen+11) <= limits.MaxStringLength {
					if (typ == element.Uint8 || typ == element.Uint8Clamped) && len(sep) <= 1 {
						var chunk [256]byte
						buf := chunk[:0]
						hasSep := len(sep) == 1
						var sepByte byte
						if hasSep {
							sepByte = sep[0]
						}
						for k := i; k < end; k++ {
							if len(buf) > len(chunk)-5 {
								sb.Write(buf)
								buf = chunk[:0]
							}
							if k > 0 && hasSep {
								buf = append(buf, sepByte)
							}
							buf = appendUint8Digits(buf, b[k])
						}
						if len(buf) > 0 {
							sb.Write(buf)
						}
					} else {
						for k := i; k < end; k++ {
							if k > 0 {
								sb.WriteString(sep)
							}
							sb.Write(appendIntElem(numBuf[:0], b, typ, k))
						}
					}
				} else {
					for k := i; k < end; k++ {
						appendNum(k, appendIntElem(numBuf[:0], b, typ, k))
					}
				}
				for k := max(i, end); k < j; k++ {
					if k > 0 {
						writeSep()
					}
				}
				return true
			})
		}
	}
	if len(sep) > 0 {
		var pace poll.Pacer
		for k := max(live, 1); k < n; k++ {
			pace.Steps(cx, len(sep))
			writeSep()
		}
	}
	return cx.NewASCIIBuilderString(&sb)
}

func joinIntTypedArrayShort(cx *engine.ExecutionContext, t *value.TypedArray, n, live int, sep string, typ element.Type, size int) value.Value {
	var chunk [256]byte
	buf := chunk[:0]
	if live > 0 {
		lockedRuns(cx, t, 0, live, false, func(b []byte, i, j int) bool {
			end := min(j, len(b)/size)
			for k := i; k < end; k++ {
				if k > 0 {
					buf = append(buf, sep...)
				}
				buf = appendIntElem(buf, b, typ, k)
			}
			for k := max(i, end); k < j; k++ {
				if k > 0 {
					buf = append(buf, sep...)
				}
			}
			return true
		})
	}
	if len(sep) > 0 {
		for k := live; k < n; k++ {
			if k > 0 {
				buf = append(buf, sep...)
			}
		}
	}
	return cx.NewASCIIStringBytes(buf)
}

func typedArrayMap(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, t, n := validateTypedArray(cx, this, "%TypedArray%.prototype.map")
	f := callback(cx, args, "map")
	thisArg := arg(args, 1)
	a, at := typedArraySpeciesCreate(cx, o, t, []value.Value{value.Number(float64(n))}, true)
	for i := range n {
		v := cx.Call(f, thisArg, getAt(cx, o, int64(i)), value.Number(float64(i)), value.ObjectValue(o))
		storeAt(cx, a, at, i, v)
	}
	return value.ObjectValue(a)
}

var (
	nativeTypedArrayReduce      = engine.RegisterNative(typedArrayReduceNative("reduce", false))
	nativeTypedArrayReduceRight = engine.RegisterNative(typedArrayReduceNative("reduceRight", true))
)

// typedArrayReduceNative returns the method name of %TypedArray%.prototype, which reduces a typed
// array. With backward, the method goes from the end of the array to its start.
//
//go:noinline
func typedArrayReduceNative(name string, backward bool) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		o, _, n := validateTypedArray(cx, this, "%TypedArray%.prototype."+name)
		f := callback(cx, args, name)
		index := func(j int) int {
			if backward {
				return n - 1 - j
			}
			return j
		}
		j := 0
		var acc value.Value
		if len(args) > 1 {
			acc = args[1]
		} else {
			if n == 0 {
				cx.ThrowTypeError("reduce of empty array with no initial value")
			}
			acc = getAt(cx, o, int64(index(0)))
			j = 1
		}
		for ; j < n; j++ {
			i := index(j)
			acc = cx.Call(f, value.Undefined, acc, getAt(cx, o, int64(i)), value.Number(float64(i)), value.ObjectValue(o))
		}
		return acc
	}
}

func typedArrayReverse(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, t, n := validateWritableTypedArray(cx, this, "%TypedArray%.prototype.reverse")
	reverseFirst(cx, t, n)
	return value.ObjectValue(o)
}

func typedArraySet(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := value.TypedArrayData(this)
	if t == nil {
		cx.ThrowTypeError("%TypedArray%.prototype.set: this is not a typed array")
	}
	if t.ArrayBuffer().IsImmutable() {
		cx.ThrowTypeError("%TypedArray%.prototype.set: the typed array is backed by an immutable ArrayBuffer")
	}
	offset := cx.ToIntegerOrInfinity(arg(args, 1))
	if offset < 0 {
		cx.ThrowRangeError("offset is out of bounds")
	}
	setTypedArrayFrom(cx, this.Object(), t, offset, arg(args, 0))
	return value.Undefined
}

func typedArraySlice(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, t, n := validateTypedArray(cx, this, "%TypedArray%.prototype.slice")
	start, end := relativeRange(cx, arg(args, 0), arg(args, 1), n)
	count := max(end-start, 0)
	a, at := typedArraySpeciesCreate(cx, o, t, []value.Value{value.Number(float64(count))}, true)
	if count == 0 {
		return value.ObjectValue(a)
	}
	cur, ok := t.Length()
	if !ok {
		cx.ThrowTypeError("%TypedArray%.prototype.slice: the typed array is detached or out of bounds")
	}
	end = min(end, cur)
	count = max(end-start, 0)
	if count == 0 {
		return value.ObjectValue(a)
	}
	typ := t.ElementType()
	if typ != at.ElementType() {
		for i := range count {
			storeAt(cx, a, at, i, getAt(cx, o, int64(start+i)))
		}
		return value.ObjectValue(a)
	}
	size := typ.Size()
	src, dst := start*size+t.ByteOffset(), at.ByteOffset()
	from, to := t.ArrayBuffer(), at.ArrayBuffer()
	if to.SameDataBlock(from) && src < dst && dst < src+count*size ||
		from.HasDetachKey() && to.HasDetachKey() {
		// The bytes are copied one at a time from the first on, as the specification says.
		// Host-backed buffers have a detach key and may alias the same Go slice.
		copyBytesForward(cx, to, dst, from, src, count*size)
	} else {
		cx.CopyBufferBytes(to, dst, from, src, count*size)
	}
	return value.ObjectValue(a)
}

func typedArraySort(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cmp := arg(args, 0)
	if !cmp.IsUndefined() && !cmp.IsCallable() {
		cx.ThrowTypeError("the comparison function must be either a function or undefined")
	}
	o, t, n := validateWritableTypedArray(cx, this, "%TypedArray%.prototype.sort")
	if cmp.IsUndefined() {
		sortFirst(cx, t, n)
		return value.ObjectValue(o)
	}
	vals := cx.TakeValueScratch(n)[:n]
	defer cx.PutValueScratch(vals)
	for i := range vals {
		vals[i] = getAt(cx, o, int64(i))
	}
	sortValues(cx, vals, cmp)
	for i, v := range vals {
		storeAt(cx, o, t, i, v)
	}
	return value.ObjectValue(o)
}

func typedArraySubarray(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := value.TypedArrayData(this)
	if t == nil {
		cx.ThrowTypeError("%TypedArray%.prototype.subarray: this is not a typed array")
	}
	n, _ := t.Length()
	start := numconv.RelativeIndex(cx.ToIntegerOrInfinity(arg(args, 0)), n)
	size := t.ElementType().Size()
	beginByteOffset := t.ByteOffset() + start*size
	bufObj := t.Buffer()
	end := arg(args, 1)
	tracking := t.IsLengthTracking() && end.IsUndefined()
	var newLen int
	if !tracking {
		e := n
		if !end.IsUndefined() {
			e = numconv.RelativeIndex(cx.ToIntegerOrInfinity(end), n)
		}
		newLen = max(e-start, 0)
	}
	typ := t.ElementType()
	defaultCtor := cx.Intrinsic(engine.TypedArrayConstructorIntrinsic(typ))
	c := speciesConstructor(cx, this.Object(), defaultCtor)
	if c == defaultCtor {
		b := value.ArrayBufferData(value.ObjectValue(bufObj))
		if b.IsDetached() {
			cx.ThrowTypeError("cannot construct " + typedArrayNames[typ] + " on a detached ArrayBuffer")
		}
		bl := b.ByteLength()
		proto := cx.Intrinsic(engine.TypedArrayPrototypeIntrinsic(typ))
		if tracking {
			if beginByteOffset > bl {
				cx.ThrowRangeError("start offset " + itoa(int64(beginByteOffset)) + " is outside the bounds of the buffer")
			}
			return value.ObjectValue(cx.NewTypedArrayObject(proto, typ, bufObj, beginByteOffset, -1))
		}
		if beginByteOffset+newLen*size > bl {
			cx.ThrowRangeError("invalid typed array length: " + itoa(int64(newLen)))
		}
		return value.ObjectValue(cx.NewTypedArrayObject(proto, typ, bufObj, beginByteOffset, newLen))
	}
	buf := value.ObjectValue(bufObj)
	begin := value.Number(float64(beginByteOffset))
	var speciesArgs []value.Value
	if tracking {
		speciesArgs = []value.Value{buf, begin}
	} else {
		speciesArgs = []value.Value{buf, begin, value.Number(float64(newLen))}
	}
	a, r := createFromConstructor(cx, c, speciesArgs, false)
	if r.ElementType().IsBigInt() != typ.IsBigInt() {
		cx.ThrowTypeError("typed array species constructor returned a typed array of a different content type")
	}
	return value.ObjectValue(a)
}

func typedArrayToLocaleString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, _, n := validateTypedArray(cx, this, "%TypedArray%.prototype.toLocaleString")
	if !cx.EnterLocaleJoin(o) {
		return cx.NewString("")
	}
	defer cx.LeaveLocaleJoin()
	overflow := n-1 > limits.MaxStringLength
	b := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
	var length int64
	for i := range n {
		cx.PollStep()
		if i > 0 {
			if overflow {
				if length >= int64(limits.MaxStringLength) {
					cx.ThrowRangeError("invalid string length")
				}
				length++
			} else if !b.TryWriteString(cx, ",") {
				cx.ThrowRangeError("invalid string length")
			}
		}
		if e := getAt(cx, o, int64(i)); !e.IsNullish() {
			s := cx.ToString(cx.CallValue(cx.GetV(e, cx.Key(value.KeyToLocaleString)), e))
			if overflow {
				if int64(len(s)) > int64(limits.MaxStringLength)-length {
					cx.ThrowRangeError("invalid string length")
				}
				length += int64(len(s))
			} else if !b.TryWriteString(cx, s) {
				cx.ThrowRangeError("invalid string length")
			}
		}
	}
	if overflow {
		cx.ThrowRangeError("invalid string length")
	}
	return cx.NewBuilderString(&b.Builder)
}

func typedArrayToReversed(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	_, t, n := validateTypedArray(cx, this, "%TypedArray%.prototype.toReversed")
	a, at := typedArrayCreateSameType(cx, t, n)
	copyElements(cx, at, 0, t, n)
	reverseFirst(cx, at, n)
	return value.ObjectValue(a)
}

func typedArrayToSorted(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cmp := arg(args, 0)
	if !cmp.IsUndefined() && !cmp.IsCallable() {
		cx.ThrowTypeError("the comparison function must be either a function or undefined")
	}
	o, t, n := validateTypedArray(cx, this, "%TypedArray%.prototype.toSorted")
	a, at := typedArrayCreateSameType(cx, t, n)
	if cmp.IsUndefined() {
		copyElements(cx, at, 0, t, n)
		sortFirst(cx, at, n)
		return value.ObjectValue(a)
	}
	vals := cx.TakeValueScratch(n)[:n]
	defer cx.PutValueScratch(vals)
	for i := range vals {
		vals[i] = getAt(cx, o, int64(i))
	}
	sortValues(cx, vals, cmp)
	for i, v := range vals {
		storeAt(cx, a, at, i, v)
	}
	return value.ObjectValue(a)
}

func typedArrayWith(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o, t, n := validateTypedArray(cx, this, "%TypedArray%.prototype.with")
	rel := cx.ToIntegerOrInfinity(arg(args, 0))
	idx := rel
	if rel < 0 {
		idx = float64(n) + rel
	}
	typ := t.ElementType()
	v := cx.ToElementValue(typ, arg(args, 1))
	cur, _ := t.Length()
	if idx < 0 || idx >= float64(cur) {
		cx.ThrowRangeError("invalid typed array index")
	}
	a, at := typedArrayCreateSameType(cx, t, n)
	copied := min(n, cur)
	copyElements(cx, at, 0, t, copied)
	for i := copied; i < n; i++ {
		storeAt(cx, a, at, i, getAt(cx, o, int64(i)))
	}
	storeAt(cx, a, at, int(idx), v)
	return value.ObjectValue(a)
}

var nativeTypedArraySubtypeConstructor = engine.RegisterNative(typedArraySubtypeConstructor)

// typedArraySubtypeConstructor is the constructor of the concrete typed array types. Its state is
// an element.Type.
func typedArraySubtypeConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return constructTypedArray(cx, cx.ActiveNativeState().(element.Type), args)
}

// setTypedArrayFrom implements the part of %TypedArray%.prototype.set after the offset is converted.
func setTypedArrayFrom(cx *engine.ExecutionContext, target *value.Object, t *value.TypedArray, offset float64, source value.Value) {
	typ := t.ElementType()
	if src := value.TypedArrayData(source); src != nil {
		targetLen, ok := t.Length()
		if !ok {
			cx.ThrowTypeError("%TypedArray%.prototype.set: the typed array is detached or out of bounds")
		}
		srcLen, ok := src.Length()
		if !ok {
			cx.ThrowTypeError("%TypedArray%.prototype.set: the source typed array is detached or out of bounds")
		}
		if math.IsInf(offset, 1) || float64(srcLen)+offset > float64(targetLen) {
			cx.ThrowRangeError("offset is out of bounds")
		}
		srcType := src.ElementType()
		if typ.IsBigInt() != srcType.IsBigInt() {
			cx.ThrowTypeError("cannot mix BigInt and other types, use explicit conversions")
		}
		from, to := src.ArrayBuffer(), t.ArrayBuffer()
		mayAlias := from.SameDataBlock(to) || from.HasDetachKey() && to.HasDetachKey()
		if srcType == typ {
			copyElements(cx, t, int(offset), src, srcLen)
			return
		}
		sb := elementsOf(cx, src)
		if mayAlias && !from.IsShared() {
			// Conversion needs the original elements when the views overlap.
			sb = cloneElementBytes(cx, sb)
		}
		storeConverted(cx, t, int(offset), sb, srcType, srcLen)
		return
	}
	targetLen, ok := t.Length()
	if !ok {
		cx.ThrowTypeError("%TypedArray%.prototype.set: the typed array is detached or out of bounds")
	}
	src := cx.ToObject(source)
	srcLen := cx.LengthOfArrayLike(src)
	if math.IsInf(offset, 1) || float64(srcLen)+offset > float64(targetLen) {
		cx.ThrowRangeError("offset is out of bounds")
	}
	off := int(offset)
	n := int(srcLen)
	if !typ.IsBigInt() {
		// The elements that are numbers that reading runs no JavaScript for are stored directly.
		i := storeNumbers(cx, t, off, src, n)
		for ; i < n; i++ {
			storeAt(cx, target, t, off+i, getAt(cx, src, int64(i)))
		}
		return
	}
	for i := range n {
		storeAt(cx, target, t, off+i, getAt(cx, src, int64(i)))
	}
}
