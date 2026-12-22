// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package unorm_test

import (
	"math"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/unorm"
)

func TestStringInSteps(t *testing.T) {
	// Each repetition starts with a starter, so its expected form is independent
	// of its neighbors even when a chunk boundary falls in the middle of it.
	const count = 1 << 14
	s := strings.Repeat("e\u0301가ﬁḋ\u0323", count)
	for _, tc := range []struct {
		form unorm.Form
		want string
	}{
		{
			form: unorm.NFC,
			want: "é가ﬁḍ\u0307",
		},
		{
			form: unorm.NFD,
			want: "e\u0301가ﬁd\u0323\u0307",
		},
		{
			form: unorm.NFKC,
			want: "é가fiḍ\u0307",
		},
		{
			form: unorm.NFKD,
			want: "e\u0301가fid\u0323\u0307",
		},
	} {
		if got := unorm.String(nil, tc.form, s); got != strings.Repeat(tc.want, count) {
			t.Errorf("form %v: incorrect normalization across chunks", tc.form)
		}
	}
}

func TestStringLongRun(t *testing.T) {
	// A run of non-starters without any boundary is sorted by combining class.
	const n = 1 << 16
	s := "a" + strings.Repeat("̧̨́", n)
	for _, tc := range []struct {
		form unorm.Form
		want string
	}{
		{
			form: unorm.NFD,
			want: "a" + strings.Repeat("̧̨", n) + strings.Repeat("́", n),
		},
		{
			form: unorm.NFC,
			want: "á" + strings.Repeat("̧̨", n) + strings.Repeat("́", n-1),
		},
	} {
		var polls int
		got := unorm.String(poll.Func(func() { polls++ }), tc.form, s+"b")
		if got != tc.want+"b" {
			t.Errorf("form %v: got %d bytes, want %d", tc.form, len(got), len(tc.want)+1)
		}
		if polls < 8 {
			t.Errorf("form %v: got %d polls, want at least 8", tc.form, polls)
		}
	}
}

func TestCombiningMarkAtChunkBoundary(t *testing.T) {
	// U+1ACF has combining class 230. The following dot
	// below moves across the chunk boundary and composes with the A.
	const end = "A\u0315\u1acf"
	prefix := strings.Repeat("x", (1<<16)-len(end))
	got := unorm.String(nil, unorm.NFC, prefix+end+"\u0323")
	if want := prefix + "Ạ\u1acf\u0315"; got != want {
		t.Errorf("normalized suffix = %+q, want %+q", strings.TrimPrefix(got, prefix), strings.TrimPrefix(want, prefix))
	}
}

func TestLastBoundaryWindow(t *testing.T) {
	// A starter placed exactly boundaryWindow (256) bytes from the end followed by 255 bytes of
	// combining marks (126 * 2-byte U+0301 + 3-byte U+1ACF) must be found by LastBoundary.
	tail := "b" + strings.Repeat("\u0301", 126) + "\u1acf"
	if len(tail) != 256 {
		t.Fatalf("len(tail) = %d, want 256", len(tail))
	}
	s := "xxxxxxxxxx" + tail
	if got, want := unorm.LastBoundary(unorm.NFD, s), 10; got != want {
		t.Errorf("LastBoundary = %d, want %d", got, want)
	}
}

func TestStringExpandingMultiChunk(t *testing.T) {
	const count = 100_000
	s := strings.Repeat("é", count)
	want := strings.Repeat("e\u0301", count)
	if got := unorm.String(nil, unorm.NFD, s); got != want {
		t.Errorf("NFD expanding multi-chunk mismatch: got %d bytes, want %d", len(got), len(want))
	}
	if got := unorm.String(nil, unorm.NFKD, s); got != want {
		t.Errorf("NFKD expanding multi-chunk mismatch: got %d bytes, want %d", len(got), len(want))
	}
}

func TestOrderCanonicallyPollsWithoutBoundary(t *testing.T) {
	// Hangul V (U+1161) has CCC=0 and NFC_QC=Maybe, so cut() finds no boundary; orderCanonically
	// must still poll across the starters and short combining runs.
	s := strings.Repeat("\u1161\u0301\u0323", 1<<14)
	var polls int
	got := unorm.String(poll.Func(func() { polls++ }), unorm.NFC, s)
	want := strings.Repeat("\u1161\u0323\u0301", 1<<14)
	if got != want {
		t.Fatalf("normalized string mismatch: got %d bytes, want %d", len(got), len(want))
	}
	if polls == 0 {
		t.Error("expected poll calls during orderCanonically")
	}
}

func TestStringLimitedExactBudgetBeforeSuffix(t *testing.T) {
	// Chunk 1 normalizes to exactly maxBytes, leaving a large boundary-free \u0344 suffix.
	// StringLimited must fail immediately without scanning or normalizing the suffix with
	// rem == 0 (unbounded).
	prefix := strings.Repeat("a", (1<<16)-1)
	suffix := "b" + strings.Repeat("\u0344", 1<<17)
	var polls int
	if _, ok := unorm.StringLimited(poll.Func(func() { polls++ }), unorm.NFD, prefix+suffix, len(prefix)); ok {
		t.Errorf("StringLimited succeeded when suffix exceeded maxBytes")
	}
	if polls > 4 {
		t.Errorf("StringLimited polled %d times, want <= 4 (suffix should not be scanned or normalized)", polls)
	}

	// Exact maxBytes with no remaining suffix must still succeed.
	got, ok := unorm.StringLimited(nil, unorm.NFD, prefix+"b", len(prefix)+1)
	if !ok {
		t.Errorf("StringLimited failed at exact maxBytes")
	}
	if got != prefix+"b" {
		t.Errorf("StringLimited output length = %d, want %d", len(got), len(prefix)+1)
	}
}

func TestStringLimitedStrictBounds(t *testing.T) {
	large := strings.Repeat("é", 1<<17)

	// Negative maxBytes must fail immediately even for empty input.
	if got, ok := unorm.StringLimited(nil, unorm.NFC, "", -1); ok || got != "" {
		t.Errorf("StringLimited(NFC, \"\", -1) = (%q, %v), want (\"\", false)", got, ok)
	}
	var polls int
	if got, ok := unorm.StringLimited(poll.Func(func() { polls++ }), unorm.NFD, large, -1); ok || got != "" {
		t.Errorf("StringLimited(NFD, large, -1) = (%d bytes, %v), want (0, false)", len(got), ok)
	}
	if polls != 0 {
		t.Errorf("StringLimited with maxBytes=-1 polled %d times, want 0", polls)
	}

	// Zero maxBytes accepts only the empty string and rejects non-empty inputs in O(1).
	if got, ok := unorm.StringLimited(nil, unorm.NFC, "", 0); !ok || got != "" {
		t.Errorf("StringLimited(NFC, \"\", 0) = (%q, %v), want (\"\", true)", got, ok)
	}
	polls = 0
	if got, ok := unorm.StringLimited(poll.Func(func() { polls++ }), unorm.NFD, large, 0); ok || got != "" {
		t.Errorf("StringLimited(NFD, large, 0) = (%d bytes, %v), want (0, false)", len(got), ok)
	}
	if polls != 0 {
		t.Errorf("StringLimited with maxBytes=0 polled %d times, want 0", polls)
	}

	// math.MaxInt behaves as effectively unbounded without signed-int overflow.
	if got, ok := unorm.StringLimited(nil, unorm.NFD, "é", math.MaxInt); !ok || got != "e\u0301" {
		t.Errorf("StringLimited(NFD, \"é\", math.MaxInt) = (%q, %v), want (%q, true)", got, ok, "e\u0301")
	}
}

func TestCombiningMarkRunOrderingAndPoll(t *testing.T) {
	// Combine marks with different CCCs (U+0316 CCC=220 vs U+0301/U+0302/U+0300 CCC=230) across a
	// run longer than orderSortBlock (4096) to verify canonical ordering, stability within equal
	// CCCs, and polling.
	const reps = 2000
	input := "a" + strings.Repeat("\u0301\u0316\u0302\u0300", reps)
	want := "a" + strings.Repeat("\u0316", reps) + strings.Repeat("\u0301\u0302\u0300", reps)

	var polls int
	got, ok := unorm.StringLimited(poll.Func(func() { polls++ }), unorm.NFD, input, len(want))
	if !ok {
		t.Fatalf("StringLimited(NFD) returned ok=false")
	}
	if got != want {
		t.Errorf("StringLimited(NFD) output mismatch (got len %d, want len %d)", len(got), len(want))
	}
	if polls == 0 {
		t.Errorf("StringLimited(NFD) polls = 0, want > 0")
	}

	// Verify cancellation interrupts a long combining-mark run promptly.
	const stopSentinel = "unorm-cancel"
	var count int
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		_, _ = unorm.StringLimited(poll.Func(func() {
			count++
			if count >= 2 {
				panic(stopSentinel)
			}
		}), unorm.NFD, input, len(want))
	}()
	if recovered != stopSentinel {
		t.Errorf("cancellation recover = %v, want %v", recovered, stopSentinel)
	}
}

func TestQuickCheckRunes(t *testing.T) {
	rs := make([]rune, 20000)
	for i := range rs {
		rs[i] = 'あ'
	}
	var polls int
	if !unorm.QuickCheckRunes(poll.Func(func() { polls++ }), unorm.NFKC, rs) {
		t.Error("QuickCheckRunes returned false for already-NFKC runes")
	}
	if polls == 0 {
		t.Error("QuickCheckRunes did not poll on long rune slice")
	}
	rs[len(rs)-1] = '\u3300' // compatibility character, not NFKC
	if unorm.QuickCheckRunes(nil, unorm.NFKC, rs) {
		t.Error("QuickCheckRunes returned true for non-NFKC rune")
	}
}

func BenchmarkStringExpanding(b *testing.B) {
	// 100,000 copies of "é" (200,000 UTF-8 bytes) expands to 300,000 bytes in NFD across ~4 chunks.
	s := strings.Repeat("é", 100_000)
	b.ReportAllocs()
	for b.Loop() {
		_ = unorm.String(nil, unorm.NFD, s)
	}
}
