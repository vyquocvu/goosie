// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package xstrings_test

import (
	"math/bits"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xstrings"
)

func TestIndex(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	random := func(n int, alphabet string) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		return string(b)
	}
	for range 2000 {
		// Periodic strings over small alphabets make many candidates fail late.
		unit := random(1+r.IntN(4), "ab")
		s := strings.Repeat(unit, r.IntN(400)) + random(r.IntN(8), "ab")
		s = s[:r.IntN(len(s)+1)]
		sub := strings.Repeat(unit, r.IntN(40)) + random(r.IntN(4), "ab")
		if r.IntN(4) == 0 && len(s) > 0 {
			i := r.IntN(len(s))
			sub = s[i:min(len(s), i+r.IntN(120))]
		}
		if sub == "" {
			continue
		}
		if got, want := xstrings.Index(nil, wtf8.String(s), wtf8.String(sub)), strings.Index(s, sub); got != want {
			t.Errorf("Index(%q, %q) = %d, want %d", s, sub, got, want)
		}
		if got, want := xstrings.LastIndex(nil, wtf8.String(s), wtf8.String(sub)), strings.LastIndex(s, sub); got != want {
			t.Errorf("LastIndex(%q, %q) = %d, want %d", s, sub, got, want)
		}
	}
}

// TestIndexCollisions searches for a needle that collides with every window of the haystack in
// the rolling hash of strings.Index, which then takes time quadratic in the lengths.
func TestIndexCollisions(t *testing.T) {
	var thueMorse strings.Builder
	for i := range 128 {
		if bits.OnesCount(uint(i))%2 == 0 {
			thueMorse.WriteByte('a')
		} else {
			thueMorse.WriteByte('c')
		}
	}
	sub := strings.Repeat("b", 1<<16-128) + thueMorse.String()
	s := strings.Repeat("b", 1<<23)
	polls := 0
	p := poll.Func(func() { polls++ })
	if got := xstrings.Index(p, wtf8.String(s), wtf8.String(sub)); got != -1 {
		t.Errorf("Index = %d, want -1", got)
	}
	if got := xstrings.LastIndex(p, wtf8.String(s), wtf8.String(sub)); got != -1 {
		t.Errorf("LastIndex = %d, want -1", got)
	}
	if polls == 0 {
		t.Errorf("no polls during the searches of a long string")
	}
}

func TestIndexAcrossChunks(t *testing.T) {
	const boundary = 1 << 20
	s := wtf8.String(strings.Repeat("a", boundary-1) + "xyz")
	if got := xstrings.Index(nil, s, "xyz"); got != boundary-1 {
		t.Errorf("Index across chunks = %d, want %d", got, boundary-1)
	}
}

func TestIndexPolls(t *testing.T) {
	s := strings.Repeat("é", 1<<22)
	for _, sub := range []string{"éz", "z" + strings.Repeat("é", 40)} {
		polls := 0
		p := poll.Func(func() { polls++ })
		xstrings.Index(p, wtf8.String(s), wtf8.String(sub))
		xstrings.LastIndex(p, wtf8.String(s), wtf8.String(sub))
		if polls == 0 {
			t.Errorf("no polls while searching for %q", sub[:min(len(sub), 8)])
		}
	}
	// Long needle (> poll.Interval) with matching prefix/suffix must poll during equality comparison.
	longNeedle := wtf8.String(strings.Repeat("a", poll.Interval*2) + "b")
	longHay := wtf8.String(strings.Repeat("a", poll.Interval*2+4) + "c")
	var eqPolls int
	p := poll.Func(func() { eqPolls++ })
	if got := xstrings.Index(p, longHay, longNeedle); got != -1 {
		t.Errorf("Index(longNeedle) = %d, want -1", got)
	}
	if eqPolls == 0 {
		t.Error("Index did not poll during long needle equality comparison")
	}
	eqPolls = 0
	longHayLast := wtf8.String(strings.Repeat("a", poll.Interval*2+4) + "caa")
	longNeedleLast := wtf8.String(strings.Repeat("a", poll.Interval*2) + "baa")
	if got := xstrings.LastIndex(p, longHayLast, longNeedleLast); got != -1 {
		t.Errorf("LastIndex(longNeedle) = %d, want -1", got)
	}
	if eqPolls == 0 {
		t.Error("LastIndex did not poll during long needle equality comparison")
	}
}
