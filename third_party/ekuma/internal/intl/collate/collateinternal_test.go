// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package collate

import (
	"slices"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

func TestMatchComplexPrefersLongerRestOnSamePrefix(t *testing.T) {
	shortCE := []ce{ce(1)}
	longCE := []ce{ce(2)}
	es := &complexEntries{
		// Tailoring data orders shorter rest before longer rest for the same prefix.
		prefixed: []complexEntry{
			{prefix: []rune{'a'}, rest: nil, ces: shortCE},
			{prefix: []rune{'a'}, rest: []rune{'c'}, ces: longCE},
		},
	}
	var buf []rune
	var run ccRun
	var p poll.Pacer
	got, consumed, _ := matchComplex(nil, es, []rune{'a', 'b', 'c'}, 1, &buf, &run, &p)
	if !slices.Equal(got, longCE) || consumed != 2 {
		t.Errorf("matchComplex = (%v, %d), want (%v, 2)", got, consumed, longCE)
	}
}
