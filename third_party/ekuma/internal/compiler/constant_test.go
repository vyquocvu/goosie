// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"math"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/compiler"
)

func TestConstantPoolZeroAndNaN(t *testing.T) {
	run := func(t *testing.T, preload int) {
		p := compiler.NewConstPoolForTest()
		defer p.Release()
		for i := range preload {
			p.ConstNum(float64(i + 1))
		}
		posZero := p.ConstNum(0)
		negZero := p.ConstNum(math.Copysign(0, -1))
		nan1 := p.ConstNum(math.NaN())
		nan2Bits := uint64(0x7ff8000000000002)
		if math.Float64bits(math.NaN()) == nan2Bits {
			nan2Bits = 0x7ff8000000000003
		}
		nan2 := p.ConstNum(math.Float64frombits(nan2Bits))

		if got := p.ConstNum(0); got != posZero {
			t.Errorf("+0 did not deduplicate: got %d, want %d", got, posZero)
		}
		if got := p.ConstNum(math.Copysign(0, -1)); got != negZero {
			t.Errorf("-0 did not deduplicate: got %d, want %d", got, negZero)
		}
		if posZero == negZero {
			t.Errorf("+0 and -0 collided at index %d", posZero)
		}
		if got := p.ConstNum(math.NaN()); got != nan1 {
			t.Errorf("NaN did not deduplicate: got %d, want %d", got, nan1)
		}
		if got := p.ConstNum(math.Float64frombits(nan2Bits)); got != nan2 {
			t.Errorf("second NaN bit pattern did not deduplicate: got %d, want %d", got, nan2)
		}
		if nan1 == nan2 {
			t.Errorf("distinct NaN bit patterns collided at index %d", nan1)
		}

		bf := p.Finish()
		if got := math.Float64bits(bf.Consts[posZero].Num); got != math.Float64bits(0) {
			t.Errorf("+0 bits: got %#x, want %#x", got, math.Float64bits(0))
		}
		if got := math.Float64bits(bf.Consts[negZero].Num); got != math.Float64bits(math.Copysign(0, -1)) {
			t.Errorf("-0 bits: got %#x, want %#x", got, math.Float64bits(math.Copysign(0, -1)))
		}
		if got := math.Float64bits(bf.Consts[nan1].Num); got != math.Float64bits(math.NaN()) {
			t.Errorf("NaN bits: got %#x, want %#x", got, math.Float64bits(math.NaN()))
		}
		if got := math.Float64bits(bf.Consts[nan2].Num); got != nan2Bits {
			t.Errorf("second NaN bits: got %#x, want %#x", got, nan2Bits)
		}
	}
	t.Run("scanned", func(t *testing.T) {
		run(t, 0)
	})
	t.Run("mapped", func(t *testing.T) {
		run(t, compiler.MaxScanned+4)
	})
}
