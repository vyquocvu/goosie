package layout

import (
	"testing"
)

func TestArenaNodeAndKeyLookup(t *testing.T) {
	a := NewArena()
	id, obj := a.Alloc()
	key := NewBoxKey(42, BoxKindBlock, 0)
	a.setKey(id, key)

	foundID, ok := a.ForKey(key)
	if !ok || foundID != id {
		t.Errorf("ForKey = %v, %v, want %v, true", foundID, ok, id)
	}

	got := a.Get(foundID)
	if got != obj {
		t.Error("Arena.Get via ForKey returned mismatched object")
	}
}
