package css

import "testing"

func TestTouchAndCoarsePointerMediaFeaturesDoNotMatchADesktopHost(t *testing.T) {
	for _, cond := range []string{
		"(pointer: coarse)",
		"(any-pointer: coarse)",
		"(hover: none)",
		"(any-hover: none)",
		"(-moz-touch-enabled: 1)",
	} {
		if MatchMedia(cond, 1280) {
			t.Errorf("%s matched on a mouse-driven desktop", cond)
		}
	}
}

func TestFinePointerMediaFeaturesStillMatch(t *testing.T) {
	for _, cond := range []string{
		"(pointer: fine)",
		"(hover: hover)",
		"(any-pointer: fine)",
		"(any-hover: hover)",
	} {
		if !MatchMedia(cond, 1280) {
			t.Errorf("%s did not match on a mouse-driven desktop", cond)
		}
	}
}

func TestMediaCommaListAcceptsTheFinePointerGroup(t *testing.T) {
	if MatchMedia("(-moz-touch-enabled: 1), (pointer: coarse)", 1280) {
		t.Error("a touch-or-coarse-pointer list matched on a mouse-driven desktop")
	}
	if !MatchMedia("(-moz-touch-enabled: 1), (pointer: fine)", 1280) {
		t.Error("a list whose fine-pointer group matches was rejected")
	}
}
