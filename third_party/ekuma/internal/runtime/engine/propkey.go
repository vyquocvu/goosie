// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// propKey returns k as a property key.
func (cx *ExecutionContext) propKey(k heap.QueryKey) heap.PropKey {
	if k.Missing() {
		return heap.NamedKey(cx.stringKey(k.Key()))
	}
	return heap.PropKey(k)
}
