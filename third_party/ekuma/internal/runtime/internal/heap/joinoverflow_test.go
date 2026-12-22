// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap_test

import (
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestJoinWouldOverflowFromLowSurrogate(t *testing.T) {
	r := heap.NewTestArrayRealm()

	t.Run("packed_short_string", func(t *testing.T) {
		arr := r.NewArray([]heap.Value{
			r.UnitString(0xD800),
			r.UnitString(0xDC00),
		})
		if heap.RealmJoinWouldOverflowFrom(r, arr, 2, 0, limits.MaxStringLength-5, "") {
			t.Errorf("JoinWouldOverflowFrom(written=MaxStringLength-5) = true, want false")
		}
		if !heap.RealmJoinWouldOverflowFrom(r, arr, 2, 0, limits.MaxStringLength-3, "") {
			t.Errorf("JoinWouldOverflowFrom(written=MaxStringLength-3) = false, want true")
		}
	})

	t.Run("deque_string", func(t *testing.T) {
		var buf wtf8.Buffer
		buf.WriteRune(0xDC00)
		buf.WriteString("aaaaaaaaa")
		content := buf.String()

		d := heap.NewPrependBuf(nil, len(content))
		d.Prepend(nil, content)
		dq := heap.RealmNewDequeString(r, d, false)
		arr := r.NewArray([]heap.Value{dq})

		// A leading low surrogate can merge with a preceding high surrogate, saving 2 bytes.
		minBytes := int64(len(content) - 2)
		if heap.RealmJoinWouldOverflowFrom(r, arr, 1, 0, limits.MaxStringLength-minBytes, "") {
			t.Errorf("JoinWouldOverflowFrom(written=MaxStringLength-%d) = true, want false", minBytes)
		}
		if !heap.RealmJoinWouldOverflowFrom(r, arr, 1, 0, limits.MaxStringLength-minBytes+1, "") {
			t.Errorf("JoinWouldOverflowFrom(written=MaxStringLength-%d) = false, want true", minBytes-1)
		}
	})
}

func TestJoinStringsDeclinesNonStringBeforeLaterSeparatorOverflow(t *testing.T) {
	r := heap.NewTestArrayRealm()
	sep := wtf8.String(strings.Repeat("a", 1<<20))
	n := limits.MaxStringLength/len(sep) + 3
	elems := make([]heap.Value, n)
	x := r.NewString("x")
	for i := range elems {
		elems[i] = x
	}
	elems[1] = heap.Number(1)
	arr := r.NewArray(elems)
	if _, res := heap.RealmJoinStrings(r, arr, int64(n), sep); res != heap.FastDeclined {
		t.Errorf("JoinStrings = %v, want FastDeclined", res)
	}
}
