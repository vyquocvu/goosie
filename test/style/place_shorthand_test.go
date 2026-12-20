package style_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/style"
)

func TestPlaceShorthands(t *testing.T) {
	page := `<html><body><div class="x">x</div></body></html>`
	cases := []struct {
		name         string
		decl         string
		wantA, wantJ string
		align        func(s *style.ComputedStyle) string
		justify      func(s *style.ComputedStyle) string
	}{
		{"place-content two values", `place-content: center end`, "center", "end", func(s *style.ComputedStyle) string { return s.AlignContent }, func(s *style.ComputedStyle) string { return s.JustifyContent }},
		{"place-content one value", `place-content: center`, "center", "center", func(s *style.ComputedStyle) string { return s.AlignContent }, func(s *style.ComputedStyle) string { return s.JustifyContent }},
		{"place-items two values", `place-items: end center`, "end", "center", func(s *style.ComputedStyle) string { return s.AlignItems }, func(s *style.ComputedStyle) string { return s.JustifyItems }},
		{"place-items one value", `place-items: center`, "center", "center", func(s *style.ComputedStyle) string { return s.AlignItems }, func(s *style.ComputedStyle) string { return s.JustifyItems }},
		{"place-self two values", `place-self: end start`, "end", "start", func(s *style.ComputedStyle) string { return s.AlignSelf }, func(s *style.ComputedStyle) string { return s.JustifySelf }},
		{"place-items initial resets", `place-items: center; place-items: initial`, "", "", func(s *style.ComputedStyle) string { return s.AlignItems }, func(s *style.ComputedStyle) string { return s.JustifyItems }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cs := styleFor(t, page, `.x { `+tc.decl+` }`, "div")
			if got := tc.align(cs); got != tc.wantA {
				t.Errorf("align = %q, want %q", got, tc.wantA)
			}
			if got := tc.justify(cs); got != tc.wantJ {
				t.Errorf("justify = %q, want %q", got, tc.wantJ)
			}
		})
	}
}
