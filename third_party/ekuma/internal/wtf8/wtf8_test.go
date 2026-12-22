// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package wtf8_test

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// samples are code unit sequences that cover ASCII, two- and three-byte code points,
// pairs, and lone surrogates in every position.
var samples = [][]uint16{
	{},
	{'a'},
	{'a', 0xE9, 0x3042, 'z'},
	{0xD83D, 0xDE00},
	{'a', 0xD83D, 0xDE00, 'b', 0xD83D, 0xDE01},
	{0xD83D},
	{0xDE00},
	{0xDE00, 0xD83D},
	{0xD83D, 0xD83D, 0xDE00, 0xDE00},
	{0xE000, 0xFFFF, 0xD800, 0xDC00},
}

func TestRoundTrip(t *testing.T) {
	for _, u := range samples {
		s := wtf8.FromUTF16(u)
		if got := wtf8.AppendUTF16(nil, s); !slices.Equal(got, u) {
			t.Errorf("AppendUTF16(FromUTF16(%x)) = %x", u, got)
		}
		if got, want := wtf8.Len(nil, s), len(u); got != want {
			t.Errorf("Len(FromUTF16(%x)) = %d, want %d", u, got, want)
		}
	}
}

// TestWordScans checks the functions that scan a word at a time with code points and lone
// surrogates at every offset from the start of a word.
func TestWordScans(t *testing.T) {
	for pad := range 17 {
		for _, u := range samples {
			units := make([]uint16, pad, pad+2*len(u))
			for i := range units {
				units[i] = 'a'
			}
			units = append(units, u...)
			units = append(units, u...)
			s := wtf8.FromUTF16(units)
			if got, want := wtf8.Len(nil, s), len(units); got != want {
				t.Errorf("Len(FromUTF16(%x)) = %d, want %d", units, got, want)
			}
			// Decode makes one rune of each pair and of each lone surrogate.
			if got, want := wtf8.CountCodePoints(s), len(utf16.Decode(units)); got != want {
				t.Errorf("CountCodePoints(FromUTF16(%x)) = %d, want %d", units, got, want)
			}
			ascii := !slices.ContainsFunc(units, func(c uint16) bool { return c >= 0x80 })
			if got := wtf8.IsASCII(s); got != ascii {
				t.Errorf("IsASCII(FromUTF16(%x)) = %t, want %t", units, got, ascii)
			}
		}
	}
}

func TestToLowerASCII(t *testing.T) {
	const s = "ÉA\xed\xa0\x80Z\xff"
	const want = "Éa\xed\xa0\x80z\xff"
	if got := wtf8.ToLowerASCII(nil, s); got != want {
		t.Errorf("ToLowerASCII(%q) = %q, want %q", s, got, want)
	}
}

func TestSeekAtSlice(t *testing.T) {
	for _, u := range samples {
		s := wtf8.FromUTF16(u)
		// Seek from every position to every position, so both directions and both halves are covered.
		for from := 0; from <= len(u); from++ {
			start := wtf8.Seek(s, wtf8.Pos{}, from)
			for i := 0; i <= len(u); i++ {
				p := wtf8.Seek(s, start, i)
				if p.Unit != i {
					t.Errorf("Seek(%x, from %d, %d).Unit = %d", u, from, i, p.Unit)
					continue
				}
				if i < len(u) {
					if got := wtf8.At(s, p); got != u[i] {
						t.Errorf("At(%x, %d) = %x, want %x (from %d)", u, i, got, u[i], from)
					}
				}
				if from <= i {
					got, _ := wtf8.Slice(s, start, p)
					if want := wtf8.FromUTF16(u[from:i]); got != want {
						t.Errorf("Slice(%x, %d, %d) = %x, want %x", u, from, i, got, want)
					}
				}
			}
		}
	}
}

func TestConcat(t *testing.T) {
	for _, a := range samples {
		for _, b := range samples {
			got := wtf8.Concat(nil, wtf8.FromUTF16(a), wtf8.FromUTF16(b))
			want := wtf8.FromUTF16(append(slices.Clone(a), b...))
			if got != want {
				t.Errorf("Concat(%x, %x) = %x, want %x", a, b, got, want)
			}
		}
	}
}

func TestBuilderSnapshot(t *testing.T) {
	var b wtf8.Builder
	b.WriteString("x")
	b.WriteRune(0xD83D)
	snapshot := b.String()
	b.WriteRune(0xDE00)
	if got, want := b.String(), wtf8.String("x😀"); got != want {
		t.Errorf("String() after the low surrogate = %q, want %q", got, want)
	}
	if want := wtf8.String("x\xed\xa0\xbd"); snapshot != want {
		t.Errorf("snapshot = %q, want %q", snapshot, want)
	}
}

func TestBuilderWriteString(t *testing.T) {
	for _, a := range samples {
		for _, s := range samples {
			var b wtf8.Builder
			b.WriteString(wtf8.FromUTF16(a))
			b.WriteString(wtf8.FromUTF16(s))
			if got, want := b.String(), wtf8.FromUTF16(slices.Concat(a, s)); got != want {
				t.Errorf("WriteString(%x) after %x = %x, want %x", s, a, got, want)
			}
		}
	}
}

func TestWriteRepeated(t *testing.T) {
	for _, a := range samples {
		for _, s := range samples {
			for _, count := range []int{1, 5} {
				b := wtf8.LimitedBuffer{Limit: limits.MaxStringLength}
				b.WriteString(wtf8.FromUTF16(a))
				if !b.TryWriteRepeated(nil, wtf8.FromUTF16(s), count) {
					t.Fatalf("TryWriteRepeated(%x, %d) after %x returned false", s, count, a)
				}
				want := slices.Clone(a)
				for range count {
					want = append(want, s...)
				}
				if got := b.String(); got != wtf8.FromUTF16(want) {
					t.Errorf("TryWriteRepeated(%x, %d) after %x = %x, want %x", s, count, a, got, wtf8.FromUTF16(want))
				}
			}
		}
	}
}

func TestCompare(t *testing.T) {
	// A common prefix longer than the chunks that Compare skips, which ends inside one.
	var long []uint16
	for i := range 35 {
		long = append(long, 'a'+uint16(i%3), 0x3042)
	}
	for _, prefix := range [][]uint16{nil, long} {
		for _, a := range samples {
			for _, b := range samples {
				a, b := slices.Concat(prefix, a), slices.Concat(prefix, b)
				got := wtf8.Compare(nil, wtf8.FromUTF16(a), wtf8.FromUTF16(b))
				want := slices.CompareFunc(a, b, cmp.Compare[uint16])
				if got != want {
					t.Errorf("Compare(%x, %x) = %d, want %d", a, b, got, want)
				}
			}
		}
	}
}

func TestToValidUTF8(t *testing.T) {
	// The last two lone surrogates are in a row, and each becomes a U+FFFD of its own.
	got := wtf8.ToValidUTF8(nil, wtf8.FromUTF16([]uint16{'a', 0xD83D, 'b', 0xD83D, 0xDE00, 0xDE00, 0xD83D}))
	want := "a�b\U0001F600��"
	if got != want {
		t.Errorf("ToValidUTF8 = %q, want %q", got, want)
	}
}

func TestWriteStringBytes(t *testing.T) {
	for _, tc := range []struct {
		prefix wtf8.String
		want   wtf8.String
	}{
		{
			prefix: "\xed\xa0\xbd",
			want:   "😀x",
		},
		{
			prefix: "a",
			want:   "a\xed\xb8\x80x",
		},
	} {
		var b wtf8.Buffer
		b.WriteString(tc.prefix)
		b.WriteStringBytes([]byte("\xed\xb8\x80x"))
		if got := b.String(); got != tc.want {
			t.Errorf("WriteStringBytes after %q = %q, want %q", tc.prefix, got, tc.want)
		}
	}
}

func TestBufferRelease(t *testing.T) {
	var b wtf8.Buffer
	b.Grow(1024)
	b.WriteString("short")
	b.Reset()
	if b.Len() != 0 || b.Cap() < 1024 {
		t.Fatalf("unexpected pre-Release state: len=%d cap=%d", b.Len(), b.Cap())
	}
	b.Release(256)
	if b.Len() != 0 || b.Cap() != 0 {
		t.Errorf("Release(256) retained oversized cap: len=%d cap=%d", b.Len(), b.Cap())
	}
	b.Grow(64)
	b.WriteString("keep")
	b.Release(256)
	if b.Len() != 0 || b.Cap() < 64 {
		t.Errorf("Release(256) dropped small buffer: len=%d cap=%d", b.Len(), b.Cap())
	}
}

func TestLimitedBuffer(t *testing.T) {
	// Multi-byte fill that exceeds byte limit even when code-unit count is small.
	b := wtf8.LimitedBuffer{Limit: 10}
	if !b.TryWriteString("ab") {
		t.Fatal("TryWriteString failed within limit")
	}
	if b.TryWriteRepeated(nil, "😀", 3) {
		t.Fatal("TryWriteRepeated succeeded past byte limit")
	}
	if got := b.String(); got != "ab" {
		t.Errorf("buffer modified on rejected write: %q", got)
	}
	if !b.TryWriteRepeated(nil, "😀", 2) {
		t.Fatal("TryWriteRepeated failed at exact byte limit")
	}
	if got := b.String(); got != "ab😀😀" {
		t.Errorf("got %q, want %q", got, "ab😀😀")
	}

	// Surrogate pair merge across boundary reduces length by 2 bytes (3+3 -> 4).
	b2 := wtf8.LimitedBuffer{Limit: 4}
	if !b2.TryWriteString("\xed\xa0\xbd") {
		t.Fatal("writing high surrogate failed")
	}
	if !b2.TryWriteString("\xed\xb8\x80") {
		t.Fatal("writing joining low surrogate failed at exact limit")
	}
	if got := b2.String(); got != "😀" {
		t.Errorf("got %q, want %q", got, "😀")
	}

	b3 := wtf8.LimitedBuffer{Limit: 4}
	if !b3.TryWriteStringBytes([]byte("\xed\xa0\xbd")) {
		t.Fatal("TryWriteStringBytes high surrogate failed")
	}
	if b3.TryWriteStringBytes([]byte("ab")) {
		t.Fatal("TryWriteStringBytes succeeded past limit")
	}
	if !b3.TryWriteStringBytes([]byte("\xed\xb8\x80")) {
		t.Fatal("TryWriteStringBytes joining low surrogate failed at exact limit")
	}
	if got := b3.String(); got != "😀" {
		t.Errorf("got %q, want %q", got, "😀")
	}

	// Grow must clamp capacity to Limit and never panic or allocate past Limit.
	b4 := wtf8.LimitedBuffer{Limit: 16}
	b4.Grow(1 << 20)
	if b4.Cap() > b4.Limit {
		t.Errorf("LimitedBuffer.Grow exceeded Limit: cap=%d, limit=%d", b4.Cap(), b4.Limit)
	}
}

func TestLimitedBuilderPollAcrossWrites(t *testing.T) {
	var polls int
	p := poll.Func(func() { polls++ })
	b := wtf8.LimitedBuilder{
		Limit: poll.Interval + 4,
	}
	prefix := wtf8.String(strings.Repeat("a", poll.Interval-2))
	if !b.TryWriteString(p, prefix) || !b.TryWriteByte(p, 'b') || !b.TryWriteString(p, "😀c") {
		t.Fatal("write within byte limit failed")
	}
	if polls != 1 {
		t.Errorf("polls = %d, want 1", polls)
	}
	if got := b.String()[len(prefix):]; got != "b😀c" {
		t.Errorf("suffix = %q, want b😀c", got)
	}
}

func TestLimitedBuilder(t *testing.T) {
	b := wtf8.LimitedBuilder{Limit: 10}
	b.Grow(1 << 20) // Must clamp to Limit - Len() without huge allocation.
	if !b.TryWriteString(nil, "ab") {
		t.Fatal("TryWriteString failed within limit")
	}
	if b.TryWriteString(nil, "😀😀😀") {
		t.Fatal("TryWriteString succeeded past byte limit")
	}
	if got := b.String(); got != "ab" {
		t.Errorf("builder modified on rejected write: %q", got)
	}
	if !b.TryWriteString(nil, "😀😀") {
		t.Fatal("TryWriteString failed at exact byte limit")
	}
	if b.TryWriteString(nil, "x") {
		t.Fatal("TryWriteString succeeded past exact limit")
	}
	if got := b.String(); got != "ab😀😀" {
		t.Errorf("got %q, want %q", got, "ab😀😀")
	}

	// Surrogate pair merge across TryWriteString boundary (3+3 -> 4 bytes).
	b2 := wtf8.LimitedBuilder{Limit: 4}
	if !b2.TryWriteString(nil, "\xed\xa0\xbd") {
		t.Fatal("writing high surrogate failed")
	}
	if b2.TryWriteString(nil, "ab") {
		t.Fatal("writing 2 ASCII bytes past limit succeeded")
	}
	if !b2.TryWriteString(nil, "\xed\xb8\x80") {
		t.Fatal("writing joining low surrogate failed at exact limit")
	}
	if got := b2.String(); got != "😀" {
		t.Errorf("got %q, want %q", got, "😀")
	}

	// Surrogate pair merge with trailing bytes after the low surrogate.
	b3 := wtf8.LimitedBuilder{Limit: 6}
	if !b3.TryWriteString(nil, "a\xed\xa0\xbd") {
		t.Fatal("writing prefix + high surrogate failed")
	}
	if b3.TryWriteString(nil, "\xed\xb8\x80xy") {
		t.Fatal("writing low surrogate + 2 bytes past limit succeeded")
	}
	if !b3.TryWriteString(nil, "\xed\xb8\x80x") {
		t.Fatal("writing low surrogate + 1 byte failed at exact limit")
	}
	if got := b3.String(); got != "a😀x" {
		t.Errorf("got %q, want %q", got, "a😀x")
	}

	// TryWriteRune with surrogate pair merge (3 -> 4 bytes, net +1).
	b4 := wtf8.LimitedBuilder{Limit: 4}
	if !b4.TryWriteRune(0xD83D) {
		t.Fatal("TryWriteRune high surrogate failed")
	}
	if b4.TryWriteRune(0x00E9) {
		t.Fatal("TryWriteRune 2-byte rune past limit succeeded")
	}
	if !b4.TryWriteRune(0xDE00) {
		t.Fatal("TryWriteRune joining low surrogate failed at exact limit")
	}
	if got := b4.String(); got != "😀" {
		t.Errorf("got %q, want %q", got, "😀")
	}
}

func TestToValidUTF8Runs(t *testing.T) {
	hi := wtf8.String("\xed\xa0\x80")
	lo := wtf8.String("\xed\xb0\x80")
	// Hangul '한' (U+D55C) starts with 0xED 0x95 (valid UTF-8, not a surrogate).
	hangul := wtf8.String("한")
	cases := []struct {
		in   wtf8.String
		want string
	}{
		{"plain ascii", "plain ascii"},
		{hangul + "ok", "한ok"},
		{hi, "\uFFFD"},
		{hi + "abc" + lo, "\uFFFDabc\uFFFD"},
		{"prefix" + hangul + hi + "mid" + lo + "suffix", "prefix한\uFFFDmid\uFFFDsuffix"},
		{lo + hi, "\uFFFD\uFFFD"},
	}
	for _, tc := range cases {
		if got := wtf8.ToValidUTF8(nil, tc.in); got != tc.want {
			t.Errorf("ToValidUTF8(%x) = %q, want %q", string(tc.in), got, tc.want)
		}
	}
}

func TestMapWellFormedSkipsEmptyRuns(t *testing.T) {
	hi := wtf8.String("\xed\xa0\x80")
	lo := wtf8.String("\xed\xb0\x80")
	in := lo + hi + "abc" + hi + hi + "def" + lo
	var seen []string
	got := wtf8.MapWellFormed(nil, in, func(_ poll.Poller, s string) string {
		seen = append(seen, s)
		return strings.ToUpper(s)
	})
	want := lo + hi + "ABC" + hi + hi + "DEF" + lo
	if got != want {
		t.Errorf("MapWellFormed = %x, want %x", string(got), string(want))
	}
	if len(seen) != 2 || seen[0] != "abc" || seen[1] != "def" {
		t.Errorf("runs passed to f = %q, want [\"abc\" \"def\"]", seen)
	}
}

func BenchmarkToValidUTF8(b *testing.B) {
	s := wtf8.String(strings.Repeat("hello world ", 1000) + "\xed\xa0\x80" + strings.Repeat("tail ", 100))
	b.ReportAllocs()
	for b.Loop() {
		if got := wtf8.ToValidUTF8(nil, s); len(got) != len(s) {
			b.Fatalf("len = %d, want %d", len(got), len(s))
		}
	}
}

func TestFromValidUTF8Poll(t *testing.T) {
	const chunk = 64 * 1024

	cases := []struct {
		name string
		in   string
	}{
		{"small valid", "hello 世界 😀"},
		{"small invalid", "a\xff\xfe" + "b\xed\xa0\x80c"},
		{"large ascii", strings.Repeat("a", chunk*3+17)},
		{"large utf8 2-byte across boundary", strings.Repeat("a", chunk-1) + "é" + strings.Repeat("b", chunk)},
		{"large utf8 3-byte across boundary", strings.Repeat("a", chunk-2) + "한" + strings.Repeat("b", chunk)},
		{"large utf8 4-byte across boundary", strings.Repeat("a", chunk-3) + "😀" + strings.Repeat("b", chunk)},
		{"large invalid run across boundary", strings.Repeat("a", chunk-2) + "\xff\xfe\xfd\xfc" + strings.Repeat("b", chunk) + "\x80\x81"},
		{"large invalid early then boundary", "\xff" + strings.Repeat("a", chunk-2) + "\xff\xfe\xfd\xfc" + strings.Repeat("😀", chunk/4) + "\x80"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var polls int
			got := wtf8.FromValidUTF8(poll.Func(func() { polls++ }), tc.in)
			want := wtf8.FromValidUTF8(nil, tc.in)
			if got != want {
				t.Errorf("FromValidUTF8Poll mismatch (len got=%d want=%d)", len(got), len(want))
			}
			if len(tc.in) > chunk && polls == 0 {
				t.Errorf("expected poll to be called for len=%d", len(tc.in))
			}
		})
	}

	t.Run("stops on poll panic", func(t *testing.T) {
		type stop struct{}
		inputs := []struct {
			name string
			in   string
		}{
			{"ascii", strings.Repeat("a", chunk*4)},
			{"valid utf8", strings.Repeat("😀", chunk)},
			{"invalid utf8", strings.Repeat("\xffa", chunk*2)},
		}
		for _, tc := range inputs {
			t.Run(tc.name, func(t *testing.T) {
				var polls int
				var stopped bool
				func() {
					defer func() {
						if r := recover(); r == (stop{}) {
							stopped = true
						} else if r != nil {
							panic(r)
						}
					}()
					_ = wtf8.FromValidUTF8(poll.Func(func() {
						polls++
						if polls == 2 {
							panic(stop{})
						}
					}), tc.in)
				}()
				if !stopped {
					t.Errorf("FromValidUTF8Poll did not stop on poll panic (polls=%d)", polls)
				}
			})
		}
	})
}

func TestLimitedBufferTryWriteRepeated(t *testing.T) {
	fills := []wtf8.String{
		"a",
		"ab",
		"abc",
		"abcd",
		"abcde",
		"abcdef",
		"abcdefg",
		"abcdefgh",
		"abcdefghi",
		"\xed\xa0\x80", // lone high surrogate U+D800
	}
	boundaries := []int{1 << 16, 1 << 17, 1<<17 + 1<<15}
	for _, fill := range fills {
		for _, target := range boundaries {
			base := target / len(fill)
			for _, count := range []int{base - 1, base, base + 1, base + 2} {
				if count <= 0 {
					continue
				}
				var polls int
				b := wtf8.LimitedBuffer{Limit: count*len(fill) + 16}
				ok := b.TryWriteRepeated(poll.Func(func() {
					polls++
				}), fill, count)
				if !ok {
					t.Errorf("TryWriteRepeated(len=%d, count=%d) returned false", len(fill), count)
					continue
				}
				want := wtf8.String(strings.Repeat(string(fill), count))
				if got := b.String(); got != want {
					t.Errorf("TryWriteRepeated(len=%d, count=%d) content mismatch (got len=%d, want len=%d)", len(fill), count, len(got), len(want))
					break
				}
				if count*len(fill) >= 1<<17 && polls == 0 {
					t.Errorf("TryWriteRepeated(len=%d, count=%d) did not poll", len(fill), count)
				}
			}
		}
	}
}

func TestIsCanonical(t *testing.T) {
	hi := wtf8.String("\xed\xa0\x80")    // U+D800
	hiMax := wtf8.String("\xed\xaf\xbf") // U+DBFF
	lo := wtf8.String("\xed\xb0\x80")    // U+DC00
	loMax := wtf8.String("\xed\xbf\xbf") // U+DFFF

	cases := []struct {
		name string
		in   wtf8.String
		want bool
	}{
		{
			name: "empty",
			in:   "",
			want: true,
		},
		{
			name: "short ascii",
			in:   "hello",
			want: true,
		},
		{
			name: "long ascii word scan",
			in:   wtf8.String(strings.Repeat("abcdefgh", 4) + "xyz"),
			want: true,
		},
		{
			name: "valid utf8 multi-byte boundaries",
			in:   "\u0080\u07ff\u0800\ud7ff\ue000\uffff\U00010000\U0010ffff",
			want: true,
		},
		{
			name: "lone high surrogate",
			in:   hi,
			want: true,
		},
		{
			name: "lone low surrogate",
			in:   lo,
			want: true,
		},
		{
			name: "high followed by high",
			in:   hi + hiMax,
			want: true,
		},
		{
			name: "low followed by high",
			in:   loMax + hi,
			want: true,
		},
		{
			name: "high separated from low by ascii",
			in:   hi + "a" + lo,
			want: true,
		},
		{
			name: "high separated from low by non-surrogate",
			in:   hi + "한" + lo,
			want: true,
		},
		{
			name: "unmerged high then low pair",
			in:   hi + lo,
			want: false,
		},
		{
			name: "high high low unmerged at end",
			in:   hi + hiMax + loMax,
			want: false,
		},
		{
			name: "leading continuation byte",
			in:   "\x80",
			want: false,
		},
		{
			name: "trailing continuation byte",
			in:   "a\xbf",
			want: false,
		},
		{
			name: "truncated 2-byte",
			in:   "\xc2",
			want: false,
		},
		{
			name: "truncated 3-byte",
			in:   "\xe0\xa0",
			want: false,
		},
		{
			name: "truncated 4-byte",
			in:   "\xf0\x90\x80",
			want: false,
		},
		{
			name: "overlong 2-byte lead 0xc0",
			in:   "\xc0\x80",
			want: false,
		},
		{
			name: "overlong 2-byte lead 0xc1",
			in:   "\xc1\xbf",
			want: false,
		},
		{
			name: "overlong 3-byte 0xe0 0x9f",
			in:   "\xe0\x9f\xbf",
			want: false,
		},
		{
			name: "overlong 4-byte 0xf0 0x8f",
			in:   "\xf0\x8f\xbf\xbf",
			want: false,
		},
		{
			name: "above U+10FFFF 0xf4 0x90",
			in:   "\xf4\x90\x80\x80",
			want: false,
		},
		{
			name: "invalid lead 0xf5",
			in:   "\xf5\x80\x80\x80",
			want: false,
		},
		{
			name: "non-continuation byte in surrogate",
			in:   "\xed\xa0\x7f",
			want: false,
		},
		{
			name: "non-continuation second byte in 3-byte",
			in:   "\xe1\x7f\x80",
			want: false,
		},
		{
			name: "non-continuation third byte in 4-byte",
			in:   "\xf1\x80\x7f\x80",
			want: false,
		},
	}

	for _, tc := range cases {
		if got := wtf8.IsCanonical(tc.in); got != tc.want {
			t.Errorf("IsCanonical(%s, %x) = %t, want %t", tc.name, string(tc.in), got, tc.want)
		}
	}
}

func TestChunkEnd(t *testing.T) {
	// "a" (1 byte) + "é" (2 bytes) + "\xed\xa0\x80" (3 bytes) + "😀" (4 bytes) = 10 bytes.
	s := wtf8.String("aé\xed\xa0\x80😀")
	cases := []struct {
		stop int
		want int
	}{
		{
			stop: -5,
			want: 0,
		},
		{
			stop: 0,
			want: 0,
		},
		{
			stop: 1,
			want: 1,
		},
		{
			stop: 2, // inside 2-byte "é"
			want: 3,
		},
		{
			stop: 3,
			want: 3,
		},
		{
			stop: 4, // inside 3-byte lone surrogate
			want: 6,
		},
		{
			stop: 5, // inside 3-byte lone surrogate
			want: 6,
		},
		{
			stop: 6,
			want: 6,
		},
		{
			stop: 7, // inside 4-byte "😀"
			want: 10,
		},
		{
			stop: 9, // last byte of 4-byte "😀"
			want: 10,
		},
		{
			stop: 10,
			want: 10,
		},
		{
			stop: 99,
			want: 10,
		},
	}
	for _, tc := range cases {
		if got := wtf8.ChunkEnd(s, tc.stop); got != tc.want {
			t.Errorf("ChunkEnd(%q, %d) = %d, want %d", s, tc.stop, got, tc.want)
		}
	}
}

func TestMapWellFormedLimitedZeroRemaining(t *testing.T) {
	// Lone surrogate fills the exact limit; the following non-empty well-formed suffix must fail
	// without calling f with remaining == 0.
	s := wtf8.String("aaa\xed\xa0\x80" + strings.Repeat("\u0344", 1<<14))
	var calls int
	_, ok := wtf8.MapWellFormedLimited(nil, s, 6, func(_ poll.Poller, part string, remaining int) (string, bool) {
		calls++
		if remaining <= 0 {
			t.Errorf("callback invoked with remaining = %d", remaining)
		}
		return part, true
	})
	if ok {
		t.Errorf("MapWellFormedLimited succeeded past exact limit")
	}
	if calls != 1 {
		t.Errorf("callback called %d times, want 1", calls)
	}
}

func TestMapWellFormedLimitedStrictBounds(t *testing.T) {
	hi := wtf8.String("\xed\xa0\x80")
	identity := func(_ poll.Poller, part string, remaining int) (string, bool) {
		if len(part) > remaining {
			return "", false
		}
		return part, true
	}

	// Negative limit rejects empty, well-formed, and lone-surrogate inputs without calling f.
	for _, in := range []wtf8.String{"", "abc", hi, "a" + hi} {
		var calls int
		got, ok := wtf8.MapWellFormedLimited(nil, in, -1, func(_ poll.Poller, part string, remaining int) (string, bool) {
			calls++
			return part, true
		})
		if ok || got != "" {
			t.Errorf("MapWellFormedLimited(%q, -1) = (%q, %v), want (\"\", false)", in, got, ok)
		}
		if calls != 0 {
			t.Errorf("MapWellFormedLimited(%q, -1) called f %d times, want 0", in, calls)
		}
	}

	// Zero limit accepts empty input and well-formed input mapped to empty, and rejects non-empty outputs and lone surrogates.
	if got, ok := wtf8.MapWellFormedLimited(nil, "", 0, identity); !ok || got != "" {
		t.Errorf("MapWellFormedLimited(\"\", 0) = (%q, %v), want (\"\", true)", got, ok)
	}
	if got, ok := wtf8.MapWellFormedLimited(nil, "abc", 0, func(poll.Poller, string, int) (string, bool) { return "", true }); !ok || got != "" {
		t.Errorf("MapWellFormedLimited(\"abc\", 0, drop) = (%q, %v), want (\"\", true)", got, ok)
	}
	if got, ok := wtf8.MapWellFormedLimited(nil, "abc", 0, func(_ poll.Poller, part string, _ int) (string, bool) { return part, true }); ok || got != "" {
		t.Errorf("MapWellFormedLimited(\"abc\", 0, copy) = (%q, %v), want (\"\", false)", got, ok)
	}
	var calls int
	if got, ok := wtf8.MapWellFormedLimited(nil, "a"+hi, 2, func(_ poll.Poller, part string, remaining int) (string, bool) {
		calls++
		return part, true
	}); ok || got != "" {
		t.Errorf("MapWellFormedLimited(a+hi, 2) = (%q, %v), want (\"\", false)", got, ok)
	}
	if calls != 0 {
		t.Errorf("MapWellFormedLimited(a+hi, 2) called f %d times, want 0", calls)
	}

	// math.MaxInt succeeds without signed-int overflow.
	if got, ok := wtf8.MapWellFormedLimited(nil, "a"+hi+"b", math.MaxInt, identity); !ok || got != "a"+hi+"b" {
		t.Errorf("MapWellFormedLimited(a+hi+b, math.MaxInt) = (%q, %v), want (%q, true)", got, ok, "a"+hi+"b")
	}
}

func TestBuilderOwnString(t *testing.T) {
	t.Run("LargeDetachmentPolls", func(t *testing.T) {
		var b wtf8.Builder
		b.Grow(4 * (poll.Chunk + 1))
		b.WriteString(wtf8.String(strings.Repeat("a", poll.Chunk+1)))
		var polls int
		b.OwnString(poll.Func(func() { polls++ }))
		if polls == 0 {
			t.Error("detaching a large builder result did not poll")
		}
	})

	t.Run("BoundedSlackRetainsBuffer", func(t *testing.T) {
		var b wtf8.Builder
		b.Grow(4096)
		want := wtf8.String(strings.Repeat("a", 2000))
		b.WriteString(want)

		s1, c1 := b.OwnString(nil)
		s2, _ := b.OwnString(nil)
		if s1 != want {
			t.Errorf("got len=%d, want len=%d", len(s1), len(want))
		}
		if c1 != b.Cap() || c1 < 4096 {
			t.Errorf("cap = %d, want b.Cap() = %d (>= 4096)", c1, b.Cap())
		}
		if unsafe.StringData(string(s1)) != unsafe.StringData(string(s2)) {
			t.Error("bounded-slack OwnString unexpectedly detached from builder buffer")
		}
	})

	t.Run("ExcessSlackDetaches", func(t *testing.T) {
		var b wtf8.Builder
		b.Grow(4096)
		want := wtf8.String("é" + strings.Repeat("a", 200))
		b.WriteString(want)

		s1, c1 := b.OwnString(nil)
		s2, _ := b.OwnString(nil)
		if s1 != want {
			t.Errorf("got %q, want %q", s1, want)
		}
		if c1 != len(want) {
			t.Errorf("cap = %d, want %d", c1, len(want))
		}
		if unsafe.StringData(string(s1)) == unsafe.StringData(string(s2)) {
			t.Error("excess-slack OwnString retained builder buffer")
		}
	})

	t.Run("TrailingHighSurrogateRetainsBuffer", func(t *testing.T) {
		var b wtf8.Builder
		b.Grow(4096)
		b.WriteString(wtf8.String(strings.Repeat("a", 2000)))
		b.WriteRune(0xD800)

		s1, c1 := b.OwnString(nil)
		s2, _ := b.OwnString(nil)
		want := wtf8.String(strings.Repeat("a", 2000) + "\xed\xa0\x80")
		if s1 != want {
			t.Errorf("got len=%d, want len=%d", len(s1), len(want))
		}
		if c1 != b.Cap() || c1 < 4096 {
			t.Errorf("cap = %d, want b.Cap() = %d (>= 4096)", c1, b.Cap())
		}
		if unsafe.StringData(string(s1)) != unsafe.StringData(string(s2)) {
			t.Error("trailing-high OwnString unexpectedly detached from builder buffer")
		}
	})

	t.Run("OnlyHighSurrogateDetaches", func(t *testing.T) {
		var b wtf8.Builder
		b.Grow(4096)
		b.WriteRune(0xD800)

		s1, c1 := b.OwnString(nil)
		s2, _ := b.OwnString(nil)
		want := wtf8.String("\xed\xa0\x80")
		if s1 != want {
			t.Errorf("got %q, want %q", s1, want)
		}
		if c1 != len(want) {
			t.Errorf("cap = %d, want %d", c1, len(want))
		}
		if unsafe.StringData(string(s1)) == unsafe.StringData(string(s2)) {
			t.Error("only-high OwnString retained builder buffer")
		}
	})
}

func TestClone(t *testing.T) {
	if got := wtf8.Clone(nil, ""); got != "" {
		t.Errorf("Clone empty = %q, want empty", got)
	}

	// Small string detaches backing storage without polling.
	var smallPolls int
	smallPoller := poll.Func(func() { smallPolls++ })
	parent := wtf8.String("prefix_" + strings.Repeat("a", 512))
	sub := parent[:300]
	cloned := wtf8.Clone(smallPoller, sub)
	if cloned != sub {
		t.Errorf("Clone small mismatch: len=%d, want %d", len(cloned), len(sub))
	}
	if unsafe.StringData(string(cloned)) == unsafe.StringData(string(sub)) {
		t.Error("Clone small did not detach from parent")
	}
	if smallPolls != 0 {
		t.Errorf("Clone small polls = %d, want 0", smallPolls)
	}

	// Large string (> poll.Chunk) polls before allocating and between chunks, and detaches.
	var largePolls int
	largePoller := poll.Func(func() { largePolls++ })
	large := wtf8.String(strings.Repeat("x", 2*poll.Chunk+123))
	largeCloned := wtf8.Clone(largePoller, large)
	if largeCloned != large {
		t.Errorf("Clone large mismatch: len=%d, want %d", len(largeCloned), len(large))
	}
	if unsafe.StringData(string(largeCloned)) == unsafe.StringData(string(large)) {
		t.Error("Clone large did not detach from parent")
	}
	if largePolls < 3 {
		t.Errorf("Clone large polls = %d, want >= 3", largePolls)
	}
}

func TestSurrogateConversionAllocation(t *testing.T) {
	s := wtf8.String(strings.Repeat("\xed\xa0\x80", poll.Interval) + strings.Repeat("a", 3*poll.Interval))
	for _, convert := range []func(poll.Poller, wtf8.String) string{wtf8.ToValidUTF8, wtf8.ToClonedValidUTF8} {
		var polls int
		p := poll.Func(func() { polls++ })
		var got string
		if n := testing.AllocsPerRun(30, func() { polls = 0; got = convert(p, s) }); n != 1 {
			t.Errorf("allocations = %v, want one output buffer", n)
		}
		if len(got) != len(s) || polls < 5 {
			t.Errorf("converted %d bytes with %d polls", len(got), polls)
		}
	}
}
