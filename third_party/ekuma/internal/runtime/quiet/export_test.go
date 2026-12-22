// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func ReplacedBuilder(q Context, b *strings.Builder, ascii bool) heap.Value {
	return replacedBuilder(q, b, ascii)
}
