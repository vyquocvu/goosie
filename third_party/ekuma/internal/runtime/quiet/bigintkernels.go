// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func BigIntConstructorKernel(q Context, this, x heap.Value) (heap.Value, bool) {
	if x.IsNumber() && heap.SpaceMaxBigIntResultBits(q.realm.Space) >= heap.MaxBigInt64Bits {
		if i, ok := numconv.ExactInt64(x.Number()); ok {
			return heap.BigIntFromInt64(i), true
		}
	}
	return heap.Undefined, false
}
