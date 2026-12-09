package layout

import (
	"testing"
)

func TestArenaFCCount(t *testing.T) {
	a := NewArena()
	if count := a.FCCount(FCBlockFlow); count != 0 {
		t.Errorf("FCCount = %d, want 0", count)
	}
}
