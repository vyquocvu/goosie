// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func ArrayIsArrayKernel(q Context, this, v heap.Value) (heap.Value, bool) {
	is, ok := q.isArrayPlain(v)
	return heap.Bool(is), ok
}

func ArrayPopKernel(q Context, this heap.Value) (heap.Value, bool) {
	if !this.IsObject() {
		return heap.Undefined, false
	}
	return heap.ObjectRemoveLastElementInPlace(this.Object())
}

func ArrayShiftKernel(q Context, this heap.Value) (heap.Value, bool) {
	if !this.IsObject() {
		return heap.Undefined, false
	}
	return heap.ObjectRemoveFirstElementInPlace(this.Object())
}

func ArrayAtKernel(q Context, this, index heap.Value) (heap.Value, bool) {
	o := this.Object()
	if o == nil || heap.ObjectKind(o) != heap.KindArray {
		return heap.Undefined, false
	}
	var i float64
	if !index.IsUndefined() {
		if !index.IsNumber() {
			return heap.Undefined, false
		}
		i = numconv.ToIntegerOrInfinity(index.Number())
	}
	n := float64(heap.ObjectLength(o))
	if i < 0 {
		i += n
	}
	if i < 0 || i >= n {
		return heap.Undefined, true
	}
	return heap.Element(o, int64(i))
}

func ArrayIndexOfKernel(q Context, this, target heap.Value) (heap.Value, bool) {
	found, ok := q.searchArray(this, target, false)
	return heap.Number(float64(found)), ok
}

func ArrayLastIndexOfKernel(q Context, this, target heap.Value) (heap.Value, bool) {
	found, ok := q.searchArrayBackward(this, target)
	return heap.Number(float64(found)), ok
}

func ArrayIncludesKernel(q Context, this, target heap.Value) (heap.Value, bool) {
	found, ok := q.searchArray(this, target, true)
	return heap.Bool(found >= 0), ok
}

func ArraySliceKernel0(q Context, this heap.Value) (heap.Value, bool) {
	return ArraySliceKernel2(q, this, heap.Undefined, heap.Undefined)
}

func ArraySliceKernel1(q Context, this, start heap.Value) (heap.Value, bool) {
	return ArraySliceKernel2(q, this, start, heap.Undefined)
}

func ArraySliceKernel2(q Context, this, start, end heap.Value) (heap.Value, bool) {
	o := this.Object()
	if o == nil || heap.ObjectKind(o) != heap.KindArray {
		return heap.Undefined, false
	}
	n := int64(heap.ObjectLength(o))
	var i int64
	if !start.IsUndefined() {
		if !start.IsNumber() {
			return heap.Undefined, false
		}
		i = numconv.ClampRelativeIndex(numconv.ToIntegerOrInfinity(start.Number()), n)
	}
	j := n
	if !end.IsUndefined() {
		if !end.IsNumber() {
			return heap.Undefined, false
		}
		j = numconv.ClampRelativeIndex(numconv.ToIntegerOrInfinity(end.Number()), n)
	}
	if j-i > poll.Interval {
		return heap.Undefined, false
	}
	a, ok := q.CopyElementRange(o, i, j)
	return heap.ObjectValue(a), ok
}

func ArrayReverseKernel(q Context, this heap.Value) (heap.Value, bool) {
	o := this.Object()
	if o == nil || heap.ObjectKind(o) != heap.KindArray {
		return heap.Undefined, false
	}
	if !q.ReverseElements(o) {
		return heap.Undefined, false
	}
	return this, true
}

func ArrayFillKernel0(q Context, this heap.Value) (heap.Value, bool) {
	return ArrayFillKernel1(q, this, heap.Undefined)
}

func ArrayFillKernel1(q Context, this, v heap.Value) (heap.Value, bool) {
	o := this.Object()
	if o == nil || heap.ObjectKind(o) != heap.KindArray {
		return heap.Undefined, false
	}
	n := int64(heap.ObjectLength(o))
	if ok, _ := q.FillElements(o, n, 0, n, v); !ok {
		return heap.Undefined, false
	}
	return this, true
}

func ArrayFillKernel2(q Context, this, v, start heap.Value) (heap.Value, bool) {
	o := this.Object()
	if o == nil || heap.ObjectKind(o) != heap.KindArray {
		return heap.Undefined, false
	}
	n := int64(heap.ObjectLength(o))
	var s int64
	if !start.IsUndefined() {
		if !start.IsNumber() {
			return heap.Undefined, false
		}
		s = numconv.ClampRelativeIndex(numconv.ToIntegerOrInfinity(start.Number()), n)
	}
	if ok, _ := q.FillElements(o, n, s, n, v); !ok {
		return heap.Undefined, false
	}
	return this, true
}
