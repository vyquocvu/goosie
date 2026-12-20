package layout

import (
	"testing"
)

func TestArenaFindViewTransitionsEmpty(t *testing.T) {
	a := NewArena()
	transitions := a.FindViewTransitions()
	if len(transitions) != 0 {
		t.Errorf("FindViewTransitions count = %d, want 0", len(transitions))
	}
}
