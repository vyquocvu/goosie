package layout

import (
	"testing"
)

func TestArenaAllocAndGet(t *testing.T) {
	a := NewArena()
	id, obj := a.Alloc()
	if id == 0 {
		t.Error("expected non-zero ObjectID")
	}
	got := a.Get(id)
	if got != obj {
		t.Error("Arena.Get did not return the allocated object")
	}
}
