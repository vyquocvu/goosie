package css_test

import "testing"

func TestSupportsGateOnFeature(t *testing.T) {
	got := rulesText(t, `
		a{}
		@supports (display: grid) { .gridcards{} }
		@supports (display: subgrid) { .subgrid{} }
		@supports (display: flex) { .flexcards{} }
		@supports not (display: grid) { .nogrid{} }
		@supports (backdrop-filter: blur(4px)) { .blur{} }
		@supports selector(:has(*)) { .has{} }
		@supports (display: grid) and (display: flex) { .both{} }
		@supports (display: subgrid) or (display: grid) { .either{} }
	`)
	want := []string{"a", ".gridcards", ".flexcards", ".blur", ".has", ".both", ".either"}
	if len(got) != len(want) {
		t.Fatalf("got rules %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got rules %v, want %v", got, want)
		}
	}
}

// qc:BR-328
func TestSupportsColorLightDark(t *testing.T) {
	got := rulesText(t, `
		@supports (color: light-dark(red, blue)) { .modern{} }
		@supports not (color: light-dark(tan, tan)) { .fallback{} }
		@supports (color: definitely-not-a-color) { .invalid{} }
	`)
	want := []string{".modern"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("got rules %v, want %v", got, want)
	}
}

func TestSupportsOrderPreserved(t *testing.T) {
	got := rulesText(t, `.before{} @supports (display: grid) { .mid{} } .after{}`)
	if len(got) != 3 || got[0] != ".before" || got[1] != ".mid" || got[2] != ".after" {
		t.Fatalf("got %v, want [.before .mid .after]", got)
	}
}

func TestLayerRulesAreParsedInSourceOrder(t *testing.T) {
	got := rulesText(t, `@layer reset, components, utilities; @layer base { h1{} } @layer utilities { .text{} } .outside{}`)
	want := []string{"h1", ".text", ".outside"}
	if len(got) != len(want) {
		t.Fatalf("got rules %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got rules %v, want %v", got, want)
		}
	}
}
