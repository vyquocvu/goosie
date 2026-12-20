package media

import (
	"math"
	"testing"
)

func TestMediaStateAndLimits(t *testing.T) {
	if StateEmpty.String() != "empty" {
		t.Errorf("StateString = %q", StateEmpty.String())
	}
	if State(255).String() != "unknown" {
		t.Errorf("Unknown StateString = %q", State(255).String())
	}

	if !UnknownDuration(math.NaN()) {
		t.Error("expected NaN duration to be unknown")
	}

	limits := DefaultLimits()
	if limits.MaxWidth <= 0 || limits.MaxHeight <= 0 {
		t.Errorf("invalid default limits: %+v", limits)
	}
}
