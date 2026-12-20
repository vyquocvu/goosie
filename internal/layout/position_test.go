package layout

import (
	"testing"
)

func TestParseFallbackLength(t *testing.T) {
	if got := parseFallbackLength("100px"); got != 100 {
		t.Errorf("parseFallbackLength(100px) = %f, want 100", got)
	}
	if got := parseFallbackLength("invalid"); got != 0 {
		t.Errorf("parseFallbackLength(invalid) = %f, want 0", got)
	}
}
