package layout

import (
	"testing"
)

func TestBidiHelpers(t *testing.T) {
	levels := []int{0, 1, 1, 0}
	perm := bidiVisualPermutation(levels)
	if len(perm) != 4 {
		t.Errorf("bidiVisualPermutation len = %d, want 4", len(perm))
	}

	if isBidiRTLChar('ש') != true {
		t.Error("expected Hebrew rune to be recognized as RTL")
	}
	if isBidiENChar('5') != true {
		t.Error("expected digit 5 to be recognized as European Number")
	}
}
