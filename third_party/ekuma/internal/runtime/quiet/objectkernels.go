// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func ObjectHasOwnPropertyKernel(q Context, this, k heap.Value) (heap.Value, bool) {
	if !this.IsObject() {
		return heap.Undefined, false
	}
	has, ok := q.HasOwnPropertyPlain(this.Object(), k)
	return heap.Bool(has), ok
}
