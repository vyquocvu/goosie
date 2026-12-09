package layout

import (
	"testing"
)

func TestBoxKeyCreationAndAccessors(t *testing.T) {
	key := NewBoxKey(123, BoxKindBlock, 5)
	if key.NodeID() != 123 {
		t.Errorf("NodeID = %d, want 123", key.NodeID())
	}
	if key.Kind() != BoxKindBlock {
		t.Errorf("Kind = %v, want BoxKindBlock", key.Kind())
	}
	if key.Ordinal() != 5 {
		t.Errorf("Ordinal = %d, want 5", key.Ordinal())
	}
}
