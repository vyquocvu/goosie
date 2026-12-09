package surface

import (
	"testing"
)

func TestEventKindStrings(t *testing.T) {
	if EvVsync.String() != "vsync" {
		t.Errorf("EvVsync.String() = %q", EvVsync.String())
	}
	if EvScroll.String() != "scroll" {
		t.Errorf("EvScroll.String() = %q", EvScroll.String())
	}
	if EvPointer.String() != "pointer" {
		t.Errorf("EvPointer.String() = %q", EvPointer.String())
	}
	if EvKey.String() != "key" {
		t.Errorf("EvKey.String() = %q", EvKey.String())
	}
	if EvResize.String() != "resize" {
		t.Errorf("EvResize.String() = %q", EvResize.String())
	}
	if EventKind(255).String() != "unknown" {
		t.Errorf("Unknown EventKind.String() = %q", EventKind(255).String())
	}
}
