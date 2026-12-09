package layout

import (
	"testing"
)

func TestGridSpanAndNormalizeAxis(t *testing.T) {
	if got := parseGridSpanValue("span 3"); got != 3 {
		t.Errorf("parseGridSpanValue = %d, want 3", got)
	}
	if got := parseGridSpanValue("5"); got != 5 {
		t.Errorf("parseGridSpanValue = %d, want 5", got)
	}

	if got := normalizeAxis("  START  "); got != "flex-start" {
		t.Errorf("normalizeAxis = %q, want 'flex-start'", got)
	}
	if got := gapsOf(10, 3); got != 20 {
		t.Errorf("gapsOf = %f, want 20", got)
	}
}

func TestAutoTracks(t *testing.T) {
	tracks := autoTracks(3)
	if len(tracks) != 3 {
		t.Errorf("autoTracks len = %d, want 3", len(tracks))
	}
}
