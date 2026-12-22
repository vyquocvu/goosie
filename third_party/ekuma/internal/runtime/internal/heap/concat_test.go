// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap_test

import (
	"bytes"
	"strings"
	"testing"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestStringBufDoublingGrowth(t *testing.T) {
	t.Run("WriteString", func(t *testing.T) {
		var sb heap.StringBuf
		sb.Grow(nil, 64)
		prevCap := sb.Room()
		var growths int
		for range 20000 {
			sb.WriteString(nil, "abcdef")
			if c := sb.Room(); c != prevCap {
				if c < prevCap*2 {
					t.Errorf("growth %d: cap = %d, want at least %d (2x %d)", growths+1, c, prevCap*2, prevCap)
				}
				prevCap = c
				growths++
			}
		}
		if sb.Len() != 120000 {
			t.Errorf("Len() = %d, want 120000", sb.Len())
		}
		if growths > 11 {
			t.Errorf("growths = %d, want <= 11", growths)
		}
	})

	t.Run("Write", func(t *testing.T) {
		var sb heap.StringBuf
		sb.Grow(nil, 512)
		sb.Write(nil, bytes.Repeat([]byte{'a'}, 512))
		prevCap := sb.Room()
		sb.Write(nil, []byte("bc"))
		if got := sb.Room(); got < prevCap*2 {
			t.Errorf("Write after full 512-byte buffer: cap = %d, want at least %d", got, prevCap*2)
		}
		if got := sb.String(); got != strings.Repeat("a", 512)+"bc" {
			t.Errorf("String() mismatch: len=%d", len(got))
		}
	})

	t.Run("WriteByte", func(t *testing.T) {
		var sb heap.StringBuf
		sb.Grow(nil, 512)
		sb.WriteString(nil, strings.Repeat("a", 512))
		prevCap := sb.Room()
		if err := sb.WriteByte('z'); err != nil {
			t.Fatalf("WriteByte: %v", err)
		}
		if got := sb.Room(); got < prevCap*2 {
			t.Errorf("WriteByte after full 512-byte buffer: cap = %d, want at least %d", got, prevCap*2)
		}
		if got := sb.String(); got != strings.Repeat("a", 512)+"z" {
			t.Errorf("String() mismatch: len=%d", len(got))
		}
	})

	t.Run("StopDoublingAt1MiB", func(t *testing.T) {
		const limit = 1 << 20
		fill := bytes.Repeat([]byte{'a'}, limit)
		cases := []struct {
			name  string
			write func(*heap.StringBuf)
		}{
			{
				name: "WriteString",
				write: func(sb *heap.StringBuf) {
					sb.WriteString(nil, "bc")
				},
			},
			{
				name: "Write",
				write: func(sb *heap.StringBuf) {
					sb.Write(nil, []byte("bc"))
				},
			},
			{
				name: "WriteByte",
				write: func(sb *heap.StringBuf) {
					if err := sb.WriteByte('z'); err != nil {
						t.Errorf("WriteByte: %v", err)
					}
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var sb heap.StringBuf
				sb.Grow(nil, limit)
				sb.Write(nil, fill)
				prevCap := sb.Room()
				if prevCap < limit {
					t.Fatalf("Room() = %d, want >= %d", prevCap, limit)
				}
				if slack := prevCap - sb.Len(); slack > 0 {
					sb.Write(nil, make([]byte, slack))
				}
				tc.write(&sb)
				if got := sb.Room(); got <= prevCap || got >= prevCap*2 {
					t.Errorf("cap after growth from %d = %d, want in (%d, %d)", prevCap, got, prevCap, prevCap*2)
				}
			})
		}
	})
}

func TestStringBufSurrogateSeam(t *testing.T) {
	hi := wtf8.FromUTF16([]uint16{0xD83D})
	lo := wtf8.FromUTF16([]uint16{0xDE00})
	emoji := wtf8.FromUTF16([]uint16{0xD83D, 0xDE00})

	// Test wtf8.JoinPairBytes and wtf8.AppendJoinedPair directly.
	var joined [4]byte
	wtf8.JoinPairBytes(&joined, [3]byte{hi[0], hi[1], hi[2]}, [3]byte{lo[0], lo[1], lo[2]})
	if got := wtf8.String(joined[:]); got != emoji {
		t.Errorf("JoinPairBytes = %x, want %x", got, emoji)
	}
	dst := append([]byte("ab"), hi...)
	dst = wtf8.AppendJoinedPair(dst, lo+"cd")
	if got, want := wtf8.String(dst), "ab"+emoji+"cd"; got != want {
		t.Errorf("AppendJoinedPair = %q, want %q", got, want)
	}

	// Test StringBuf.MarkShared, CanRewriteTail, WriteJoinedPair:
	// an earlier shared snapshot ending at a high surrogate cannot be rewritten in place,
	// while an exclusive tail past sharedLen can be rewritten without mutating the snapshot.
	var sb heap.StringBuf
	sb.Grow(nil, 64)
	sb.WriteString(nil, "prefix")
	sb.WriteString(nil, string(hi))
	snap := sb.String()
	sb.MarkShared(len(snap))
	if sb.CanRewriteTail(3) {
		t.Error("CanRewriteTail(3) = true immediately after MarkShared, want false")
	}
	sb.WriteString(nil, "mid")
	sb.WriteString(nil, string(hi))
	if !sb.CanRewriteTail(3) {
		t.Error("CanRewriteTail(3) = false after extending past sharedLen, want true")
	}
	sb.WriteJoinedPair(nil, lo+"end")
	if snap != "prefix"+string(hi) {
		t.Errorf("shared snapshot mutated: got %x, want %x", snap, "prefix"+string(hi))
	}
	if got, want := wtf8.String(sb.String()), "prefix"+hi+"mid"+emoji+"end"; got != want {
		t.Errorf("StringBuf after WriteJoinedPair = %q, want %q", got, want)
	}

	// Test DequeBuf.MarkShared, CanRewriteFront, PrependJoinedPair.
	d := heap.NewPrependBuf(nil, 64)
	d.Prepend(nil, "suffix")
	d.Prepend(nil, lo)
	heap.MarkDequeShared(d, d.Start(), d.End())
	if d.CanRewriteFront(3) {
		t.Error("CanRewriteFront(3) = true immediately after MarkShared, want false")
	}
	d.Prepend(nil, "mid")
	d.Prepend(nil, lo)
	if !d.CanRewriteFront(3) {
		t.Error("CanRewriteFront(3) = false after extending past sharedStart, want true")
	}
	d.PrependJoinedPair(nil, "start"+hi)
	if got, want := wtf8.String(d.Buf()[d.Start():d.End()]), "start"+emoji+"mid"+lo+"suffix"; got != want {
		t.Errorf("DequeBuf after PrependJoinedPair = %q, want %q", got, want)
	}
}

func TestOversizedBuilderDetachment(t *testing.T) {
	var r heap.RealmPart

	t.Run("NewASCIIBuilderString64KTo16K", func(t *testing.T) {
		var b strings.Builder
		b.Grow(64000)
		want := strings.Repeat("0", 16000)
		b.WriteString(want)
		bufPtr := unsafe.StringData(b.String())

		v := r.NewASCIIBuilderString(&b)
		got := string(v.String())
		if got != want {
			t.Errorf("got len=%d, want len=%d", len(got), len(want))
		}
		if unsafe.StringData(got) == bufPtr {
			t.Error("16000-byte output retained 64 KiB builder buffer")
		}
	})

	t.Run("NewConcatenatedBuilderString64KTo16K", func(t *testing.T) {
		var b strings.Builder
		b.Grow(64000)
		want := strings.Repeat("0", 16000)
		b.WriteString(want)
		bufPtr := unsafe.StringData(b.String())

		v := heap.RealmNewConcatenatedBuilderString(&r, &b, 1)
		got := string(v.String())
		if got != want {
			t.Errorf("got len=%d, want len=%d", len(got), len(want))
		}
		if unsafe.StringData(got) == bufPtr {
			t.Error("16000-byte concatenated output retained 64 KiB builder buffer")
		}
	})
}
