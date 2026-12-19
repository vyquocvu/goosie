package style_test

import "testing"

func TestGridAutoFlowAndImplicitTrackSizesParse(t *testing.T) {
	s := styleFor(t, `<html><body><section class="g"></section></body></html>`,
		`.g{display:grid;grid-auto-flow:column dense;grid-auto-columns:434px;grid-auto-rows:minmax(20px, 1fr)}`, "section")
	if s == nil {
		t.Fatal("section style not found")
	}
	if s.GridAutoFlow != "column dense" {
		t.Errorf("GridAutoFlow = %q, want %q", s.GridAutoFlow, "column dense")
	}
	if s.GridAutoColumns != "434px" {
		t.Errorf("GridAutoColumns = %q, want %q", s.GridAutoColumns, "434px")
	}
	if s.GridAutoRows != "minmax(20px, 1fr)" {
		t.Errorf("GridAutoRows = %q, want %q", s.GridAutoRows, "minmax(20px, 1fr)")
	}
}

func TestGridAutoFlowDefaultsToEmptyAndRejectsUnknownValues(t *testing.T) {
	s := styleFor(t, `<html><body><section class="g"></section></body></html>`,
		`.g{display:grid;grid-auto-flow:sideways}`, "section")
	if s == nil {
		t.Fatal("section style not found")
	}
	if s.GridAutoFlow != "" {
		t.Errorf("GridAutoFlow = %q, want empty for an invalid value", s.GridAutoFlow)
	}
	if s.GridAutoColumns != "" || s.GridAutoRows != "" {
		t.Errorf("GridAutoColumns=%q GridAutoRows=%q, want empty defaults", s.GridAutoColumns, s.GridAutoRows)
	}
}
