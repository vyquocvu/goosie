package layout

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/style"
)

func TestClampReplaced(t *testing.T) {
	if got := clampReplaced(50, 10, 100); got != 50 {
		t.Errorf("clampReplaced(50, 10, 100) = %f, want 50", got)
	}
	if got := clampReplaced(150, 10, 100); got != 100 {
		t.Errorf("clampReplaced(150, 10, 100) = %f, want 100", got)
	}
	if got := clampReplaced(5, 10, 100); got != 10 {
		t.Errorf("clampReplaced(5, 10, 100) = %f, want 10", got)
	}
}

func TestFlexMarginHelpers(t *testing.T) {
	if got := flexMargin(-5); got != -5 {
		t.Errorf("flexMargin(-5) = %f, want -5", got)
	}
}

func TestCollapseMargin(t *testing.T) {
	if got := collapseMargin(10, 20); got != 20 {
		t.Errorf("collapseMargin(10, 20) = %f, want 20", got)
	}
	if got := collapseMargin(-10, -20); got != -20 {
		t.Errorf("collapseMargin(-10, -20) = %f, want -20", got)
	}
	if got := collapseMargin(10, -15); got != -5 {
		t.Errorf("collapseMargin(10, -15) = %f, want -5", got)
	}
	if got := carryMargin(10); got != 10 {
		t.Errorf("carryMargin(10) = %f, want 10", got)
	}
	if got := carryMargin(-16); got != -16 {
		t.Errorf("carryMargin(-16) = %f, want -16 (a negative margin is not the auto sentinel)", got)
	}
	if got := carryMargin(style.MarginAuto); got != 0 {
		t.Errorf("carryMargin(auto) = %f, want 0", got)
	}
}

func TestIsReplacedElementEmpty(t *testing.T) {
	if isReplacedElement(&Object{}) {
		t.Error("expected empty object not to be considered a replaced element")
	}
}
