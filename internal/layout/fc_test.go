package layout

import (
	"testing"
)

func TestFCKindConstants(t *testing.T) {
	if FCBlockFlow != 0 {
		t.Errorf("FCBlockFlow = %d, want 0", FCBlockFlow)
	}
	if FCFlexRow != FCFlexColumn-1 {
		t.Error("expected FCFlexRow and FCFlexColumn to be sequential")
	}
}
