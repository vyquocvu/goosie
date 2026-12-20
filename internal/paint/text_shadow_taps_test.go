package paint

import (
	"math"
	"sort"
	"testing"
)

func TestTextShadowTapsAreALiftedGaussian(t *testing.T) {
	for _, sigma := range []float32{0.5, 1, 2, 4, 10} {
		taps := textShadowTaps(sigma, 8)
		if len(taps) != 25 {
			t.Fatalf("sigma %v: %d taps, want the full 5x5 grid", sigma, len(taps))
		}
		total := float32(0)
		center := textShadowTap{}
		for _, tap := range taps {
			total += tap.Weight
			if tap.X == 0 && tap.Y == 0 {
				center = tap
			}
		}
		if math.Abs(float64(total)-textShadowStackLift) > 1e-5 {
			t.Fatalf("sigma %v: weights sum to %v, want %v", sigma, total, textShadowStackLift)
		}
		for _, tap := range taps {
			if tap.Weight < 0 || tap.Weight > center.Weight+1e-6 {
				t.Fatalf("sigma %v: tap (%d,%d) weight %v is outside [0, centre %v]", sigma, tap.X, tap.Y, tap.Weight, center.Weight)
			}
		}
	}
}

func TestTextShadowTapsAreSymmetricAndRadial(t *testing.T) {
	taps := textShadowTaps(3, 8)
	byOffset := make(map[[2]int32]float32, len(taps))
	for _, tap := range taps {
		byOffset[[2]int32{tap.X, tap.Y}] = tap.Weight
	}
	for _, tap := range taps {
		if got, want := byOffset[[2]int32{-tap.X, -tap.Y}], tap.Weight; got != want {
			t.Fatalf("tap (%d,%d) weight %v but its mirror has %v", tap.X, tap.Y, tap.Weight, got)
		}
		if got, want := byOffset[[2]int32{tap.Y, tap.X}], tap.Weight; got != want {
			t.Fatalf("tap (%d,%d) weight %v but its transpose has %v", tap.X, tap.Y, tap.Weight, got)
		}
	}
	prev := float32(math.Inf(1))
	sorted := append([]textShadowTap(nil), taps...)
	sort.Slice(sorted, func(i, j int) bool {
		di := sorted[i].X*sorted[i].X + sorted[i].Y*sorted[i].Y
		dj := sorted[j].X*sorted[j].X + sorted[j].Y*sorted[j].Y
		return di < dj
	})
	for _, tap := range sorted {
		if tap.Weight > prev {
			t.Fatalf("tap (%d,%d) weight %v rises with distance", tap.X, tap.Y, tap.Weight)
		}
		prev = tap.Weight
	}
}

func TestTextShadowTapsReachTheGaussianTail(t *testing.T) {
	for _, sigma := range []float32{2, 5} {
		taps := textShadowTaps(sigma, 8)
		var maxX, maxY int32
		for _, tap := range taps {
			maxX = max(maxX, tap.X)
			maxY = max(maxY, tap.Y)
		}
		if float32(maxX) < 2*sigma || float32(maxY) < 2*sigma {
			t.Fatalf("sigma %v: taps reach only (%d,%d), want at least 2 sigma", sigma, maxX, maxY)
		}
		if float32(maxX) > 3*sigma+1 || float32(maxY) > 3*sigma+1 {
			t.Fatalf("sigma %v: taps reach (%d,%d), past the 3 sigma tail", sigma, maxX, maxY)
		}
	}
}

func TestTextShadowTapsShrinkUnderTheRuneBudget(t *testing.T) {
	full := textShadowTaps(2, 8)
	runes := textShadowTapBudget + 1
	shrunk := textShadowTaps(2, runes)
	if len(shrunk) >= len(full) {
		t.Fatalf("a %d-rune run kept %d taps, want fewer than the full %d", runes, len(shrunk), len(full))
	}
	total := float32(0)
	for _, tap := range shrunk {
		total += tap.Weight
	}
	if math.Abs(float64(total)-textShadowStackLift) > 1e-5 {
		t.Fatalf("shrunk weights sum to %v, want %v", total, textShadowStackLift)
	}
}

func TestTextShadowTapsKeepWholePixelSteps(t *testing.T) {
	taps := textShadowTaps(0.2, 8)
	for _, tap := range taps {
		if tap.X == 0 && tap.Y == 0 {
			continue
		}
		if tap.X%1 != 0 || tap.Y%1 != 0 {
			t.Fatalf("tap (%d,%d) is not on the device pixel grid", tap.X, tap.Y)
		}
	}
}
