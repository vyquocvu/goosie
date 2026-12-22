// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package element_test

import (
	"math"
	"math/big"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/element"
)

func TestEncodeBigInt(t *testing.T) {
	mask := new(big.Int).SetUint64(math.MaxUint64)
	cases := []*big.Int{
		big.NewInt(0),
		big.NewInt(1),
		big.NewInt(-1),
		big.NewInt(math.MaxInt64),
		big.NewInt(math.MinInt64),
		new(big.Int).SetUint64(math.MaxUint64),
		new(big.Int).Lsh(big.NewInt(1), 64),
		new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 64)),
		new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 100), big.NewInt(0x123456789abcdef)),
		new(big.Int).Neg(new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 100), big.NewInt(0x123456789abcdef))),
	}
	for _, x := range cases {
		want := new(big.Int).And(x, mask).Uint64()
		if got := element.EncodeBigInt(x); got != want {
			t.Errorf("EncodeBigInt(%v) = %#x, want %#x", x, got, want)
		}
	}

	largeNeg := new(big.Int).Neg(new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 200), big.NewInt(42)))
	allocs := testing.AllocsPerRun(100, func() {
		_ = element.EncodeBigInt(largeNeg)
	})
	if allocs != 0 {
		t.Errorf("EncodeBigInt(large negative) allocs = %v, want 0", allocs)
	}
}
