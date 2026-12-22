// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package regexp_test

import (
	"slices"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/regexp"
)

// TestBuiltInClassSetsFoldClosed verifies that the built-in class escape sets used without
// calling foldClosure are exact fixed points of foldClosure in their respective modes.
func TestBuiltInClassSetsFoldClosed(t *testing.T) {
	cases := []struct {
		name        string
		set         regexp.CharSet
		unicodeMode bool
	}{
		{"digitSet/ucs2", regexp.DigitSet, false},
		{"digitSet/unicode", regexp.DigitSet, true},
		{"spaceSet/ucs2", regexp.SpaceSet, false},
		{"spaceSet/unicode", regexp.SpaceSet, true},
		{"wordSet/ucs2", regexp.WordSet, false},
		{"wordSetUnicodeFold/unicode", regexp.WordSetUnicodeFold, true},
	}
	for _, tc := range cases {
		if got := regexp.FoldClosure(tc.set, tc.unicodeMode); !slices.Equal(got, tc.set) {
			t.Errorf("%s: foldClosure changed set: got %v, want %v", tc.name, got, tc.set)
		}
	}
}
