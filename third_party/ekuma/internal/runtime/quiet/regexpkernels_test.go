// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet_test

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
)

func TestReplacedBuilderSlackCloning(t *testing.T) {
	var r heap.RealmPart
	q := quiet.ContextOf(&r)

	t.Run("LargeBuilderSmallOutputDetached", func(t *testing.T) {
		var b strings.Builder
		b.Grow(60000)
		b.WriteString("0123456789")
		bufPtr := unsafe.StringData(b.String())

		v := quiet.ReplacedBuilder(q, &b, true)
		got := string(v.String())
		if got != "0123456789" {
			t.Errorf("got %q, want %q", got, "0123456789")
		}
		if unsafe.StringData(got) == bufPtr {
			t.Error("10-byte output retained 64 KiB builder buffer")
		}
	})

	t.Run("Under4KBuilderSmallOutputDetached", func(t *testing.T) {
		var b strings.Builder
		b.Grow(3456)
		want := strings.Repeat("a", 100)
		b.WriteString(want)
		bufPtr := unsafe.StringData(b.String())

		v := quiet.ReplacedBuilder(q, &b, true)
		got := string(v.String())
		if got != want {
			t.Errorf("got len=%d, want len=%d", len(got), len(want))
		}
		if unsafe.StringData(got) == bufPtr {
			t.Error("100-byte output retained 3456-byte builder buffer")
		}
		// Slicing the detached 100-byte result shares the 100-byte cloned buffer, not bufPtr.
		sub := r.Substring(v, 10, 80)
		subStr := string(sub.String())
		if unsafe.Pointer(unsafe.StringData(subStr)) == unsafe.Add(unsafe.Pointer(bufPtr), 10) {
			t.Error("slice of shrunk <4 KiB result retained original builder buffer")
		}
	})

	t.Run("BoundedSlackNotCloned", func(t *testing.T) {
		var b strings.Builder
		b.Grow(3456)
		want := strings.Repeat("a", 2000)
		b.WriteString(want)
		bufPtr := unsafe.StringData(b.String())

		v := quiet.ReplacedBuilder(q, &b, true)
		got := string(v.String())
		if got != want {
			t.Errorf("got len=%d, want len=%d", len(got), len(want))
		}
		if unsafe.StringData(got) != bufPtr {
			t.Error("output with bounded slack was unexpectedly cloned")
		}
	})
}
