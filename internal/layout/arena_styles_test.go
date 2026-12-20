package layout

import (
	"testing"
)

func TestArenaRefreshComputedStylesEmpty(t *testing.T) {
	a := NewArena()
	// With an empty arena, refreshing styles with empty map returns true (no mismatch)
	changed := a.RefreshComputedStyles(nil)
	if !changed {
		t.Error("RefreshComputedStyles on empty arena should return true")
	}
}
