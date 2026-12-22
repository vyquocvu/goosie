// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package collate_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/collate"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func poisonCollateStrings() []wtf8.String {
	return []wtf8.String{
		wtf8.String(""),
		wtf8.String("a"),
		wtf8.String("A"),
		wtf8.String("b"),
		wtf8.String("2"),
		wtf8.String("10"),
		wtf8.String("a-b"),
		wtf8.String("ab"),
		wtf8.String("e\u0301"),
		wtf8.String("\u00e9"),
		wtf8.String("ch"),
		wtf8.String("ll"),
		wtf8.String("ö"),
		wtf8.String("日本"),
		wtf8.String("あ"),
		wtf8.String("😀"),
		wtf8.String("👨‍👩‍👧‍👦"),
		wtf8.FromUTF16([]uint16{0xD800}),
		wtf8.FromUTF16([]uint16{0xDC00}),
		wtf8.FromUTF16([]uint16{0xD800, 'a'}),
		wtf8.FromUTF16([]uint16{'a', 0xD800}),
		wtf8.FromUTF16([]uint16{0xDC00, 0xD800}),
	}
}

func checkStrictWeakOrder(t *testing.T, label string, items []wtf8.String, cmp func(a, b wtf8.String) int) {
	t.Helper()
	n := len(items)
	mat := make([][]int, n)
	for i := range n {
		mat[i] = make([]int, n)
		for j := range n {
			v := cmp(items[i], items[j])
			if v < -1 || v > 1 {
				t.Fatalf("%s: Compare(%q, %q) = %d, want -1, 0, or 1", label, items[i], items[j], v)
			}
			mat[i][j] = v
		}
	}

	for i := range n {
		if mat[i][i] != 0 {
			t.Errorf("%s: reflexivity failed for %q: got %d", label, items[i], mat[i][i])
		}
		for j := i + 1; j < n; j++ {
			if mat[i][j] != -mat[j][i] {
				t.Errorf("%s: antisymmetry failed for (%q, %q): %d vs %d", label, items[i], items[j], mat[i][j], mat[j][i])
			}
		}
	}

	for i := range n {
		for j := range n {
			ij := mat[i][j]
			if ij > 0 {
				continue
			}
			for k := range n {
				jk := mat[j][k]
				if jk > 0 {
					continue
				}
				ik := mat[i][k]
				if ij == 0 && jk == 0 {
					if ik != 0 {
						t.Errorf("%s: equivalence transitivity failed for (%q, %q, %q): %d, %d -> %d",
							label, items[i], items[j], items[k], ij, jk, ik)
					}
				} else if ik >= 0 {
					t.Errorf("%s: strict transitivity failed for (%q, %q, %q): %d, %d -> %d",
						label, items[i], items[j], items[k], ij, jk, ik)
				}
			}
		}
	}
}

func TestCollateStrictWeakOrderInvariants(t *testing.T) {
	items := poisonCollateStrings()
	locales := []locale.CLDR{"en", "sv", "es", "de", "ja", "zh", "ar", "pl", "th"}
	optionSets := []struct {
		name string
		opts collate.Options
	}{
		{name: "base", opts: collate.Options{Strength: 1}},
		{name: "accent", opts: collate.Options{Strength: 2}},
		{name: "case", opts: collate.Options{Strength: 1, CaseLevel: true}},
		{name: "variant", opts: collate.Options{Strength: 3}},
		{name: "numeric", opts: collate.Options{Strength: 3, Numeric: true}},
		{name: "ignorePunct", opts: collate.Options{Strength: 3, IgnorePunctuation: true}},
		{name: "upperFirst", opts: collate.Options{Strength: 3, CaseFirst: "upper"}},
		{name: "lowerFirst", opts: collate.Options{Strength: 3, CaseFirst: "lower"}},
	}

	for _, loc := range locales {
		for _, os := range optionSets {
			c := collate.New(loc, "sort", os.opts)
			checkStrictWeakOrder(t, string(loc)+"/"+os.name, items, func(a, b wtf8.String) int {
				return c.Compare(nil, a, b)
			})
		}
	}

	checkStrictWeakOrder(t, "root-shifted-quaternary", items, collate.CompareRootShiftedQuaternary)
}
