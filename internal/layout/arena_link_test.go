package layout

import (
	"testing"
)

func TestArenaLink(t *testing.T) {
	a := NewArena()
	parentID, parentObj := a.Alloc()
	kidID, _ := a.Alloc()

	a.Link(parentID, kidID)

	if parentObj.FirstKid != kidID || parentObj.LastKid != kidID {
		t.Errorf("Link failed: FirstKid=%v, LastKid=%v, want %v", parentObj.FirstKid, parentObj.LastKid, kidID)
	}
}
