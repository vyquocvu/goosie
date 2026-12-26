package style_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/style"
)

func TestFitContentOnMinAndMaxSizes(t *testing.T) {
	s := styleFor(t, `<html><body><main class="p"></main></body></html>`,
		`.p{min-width:10px;min-height:10px;max-width:10px;max-height:10px;min-width:fit-content;min-height:fit-content;max-width:fit-content;max-height:fit-content}`, "main")
	if s == nil {
		t.Fatal("main style not found")
	}
	if s.MaxWidth != -1 {
		t.Errorf("MaxWidth = %v, want -1 (fit-content behaves as max-content on max-*)", s.MaxWidth)
	}
	if s.MaxHeight != -1 {
		t.Errorf("MaxHeight = %v, want -1 (fit-content behaves as max-content on max-*)", s.MaxHeight)
	}
	if s.MinWidth != 0 || s.MinWidthAuto || s.MinWidthIntrinsic != style.IntrinsicSizeFitContent {
		t.Errorf("MinWidth=%v MinWidthAuto=%v MinWidthIntrinsic=%v, want 0, false, fit-content", s.MinWidth, s.MinWidthAuto, s.MinWidthIntrinsic)
	}
	if s.MinHeight != 0 || !s.MinHeightAuto {
		t.Errorf("MinHeight=%v MinHeightAuto=%v, want 0 and true (fit-content behaves as min-content on min-*)", s.MinHeight, s.MinHeightAuto)
	}
}

func TestMaxHeightStillAcceptsLengthsAfterFitContent(t *testing.T) {
	s := styleFor(t, `<html><body><main class="p"></main></body></html>`,
		`.p{max-height:fit-content;max-height:240px;max-width:fit-content;max-width:120px}`, "main")
	if s == nil {
		t.Fatal("main style not found")
	}
	if s.MaxHeight != 240 {
		t.Errorf("MaxHeight = %v, want 240", s.MaxHeight)
	}
	if s.MaxWidth != 120 {
		t.Errorf("MaxWidth = %v, want 120", s.MaxWidth)
	}
}
