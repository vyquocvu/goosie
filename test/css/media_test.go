package css_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
)

func rulesTextAt(t *testing.T, width float32, src string) []string {
	t.Helper()
	sheet := css.ParseForViewport(src, width)
	var out []string
	for _, r := range sheet.Rules {
		for _, s := range r.SelectorStrs {
			out = append(out, s)
		}
	}
	return out
}

func rulesText(t *testing.T, src string) []string {
	t.Helper()
	return rulesTextAt(t, 1280, src)
}

func TestMediaWidthTravelsWithTheParseCall(t *testing.T) {
	const src = `@media (max-width: 600px) { .narrow{} } @media (min-width: 601px) { .wide{} }`
	for _, order := range []struct {
		name   string
		widths []float32
	}{
		{name: "narrow first", widths: []float32{500, 1280}},
		{name: "wide first", widths: []float32{1280, 500}},
	} {
		var got []string
		for _, w := range order.widths {
			got = append(got, strings.Join(rulesTextAt(t, w, src), ","))
		}
		want := ".narrow,.wide"
		if order.widths[0] == 1280 {
			want = ".wide,.narrow"
		}
		if strings.Join(got, ",") != want {
			t.Errorf("%s: two parses of the same sheet gave %q, want %q", order.name, strings.Join(got, ","), want)
		}
	}
}

func TestMediaRulesGateOnViewport(t *testing.T) {
	src := `
		a{}
		@media (max-width: 600px) { .mobile{} }
		@media screen and (min-width: 1200px) { .wide{} }
		@media print { .paper{} }
		@media (min-width: 30em) { .emwide{} }
		@media (orientation: portrait) { .portrait{} }
		@media not all and (max-width: 600px) { .notmobile{} }
	`
	got := rulesText(t, src)
	want := []string{"a", ".wide", ".emwide", ".notmobile"}
	if len(got) != len(want) {
		t.Fatalf("got rules %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got rules %v, want %v", got, want)
		}
	}
}

func TestMediaNestedInsideMedia(t *testing.T) {
	got := rulesText(t, `@media screen { @media (min-width: 100px) { .deep{} } }`)
	if len(got) != 1 || got[0] != ".deep" {
		t.Fatalf("got %v, want [.deep]", got)
	}
}

func TestMediaOrderPreserved(t *testing.T) {
	got := rulesText(t, `.before{} @media all { .mid{} } .after{}`)
	if len(got) != 3 || got[0] != ".before" || got[1] != ".mid" || got[2] != ".after" {
		t.Fatalf("got %v, want [.before .mid .after]", got)
	}
}

func TestMediaRangeSyntaxAndOr(t *testing.T) {
	src := `
		@media (width <= 769px) { .narrow{} }
		@media (width < calc(1rem * 2 + 15rem + 2rem + 31rem)) { .under800{} }
		@media (width <= 769px) or (width >= 1000px) { .either{} }
		@media (400px <= width < 1200px) { .band{} }
		@media (769px >= width) { .reversed{} }
		@media (width >= 1280px) { .atleast{} }
	`
	got := rulesText(t, src)
	want := []string{".either", ".atleast"}
	if len(got) != len(want) {
		t.Fatalf("got rules %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got rules %v, want %v", got, want)
		}
	}
}

func TestMediaPreferenceFeatures(t *testing.T) {
	src := `
		@media (prefers-color-scheme: dark) { .dark{} }
		@media (prefers-color-scheme: light) { .light{} }
		@media (prefers-color-scheme) { .any{} }
		@media (prefers-reduced-motion: reduce) { .motion{} }
		@media (prefers-reduced-motion: no-preference) { .still{} }
		@media (prefers-contrast: more) { .contrast{} }
		@media (min-device-pixel-ratio: 2) { .retina{} }
		@media (-webkit-min-device-pixel-ratio: 1.5) { .webkit2x{} }
		@media (min-device-pixel-ratio: 1) { .onex{} }
	`
	got := rulesText(t, src)
	want := []string{".light", ".any", ".still", ".onex"}
	if len(got) != len(want) {
		t.Fatalf("got rules %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got rules %v, want %v", got, want)
		}
	}
}

func TestMatchMedia(t *testing.T) {
	if !css.MatchMedia("", 1280) {
		t.Error("expected empty media to match")
	}
	if !css.MatchMedia("all", 1280) {
		t.Error("expected 'all' to match")
	}
	if !css.MatchMedia("screen", 1280) {
		t.Error("expected 'screen' to match")
	}
	if css.MatchMedia("print", 1280) {
		t.Error("expected 'print' to not match on screen")
	}
	if css.MatchMedia("only print", 1280) {
		t.Error("expected 'only print' to not match on screen")
	}
	if !css.MatchMedia("not print", 1280) {
		t.Error("expected 'not print' to match on screen")
	}
}

func TestMediaPreferenceBooleanContext(t *testing.T) {
	cases := []struct {
		query string
		opts  css.MediaOptions
		want  bool
	}{
		{"(prefers-reduced-motion)", css.MediaOptions{}, false},
		{"(prefers-reduced-motion: reduce)", css.MediaOptions{}, false},
		{"(prefers-reduced-motion: no-preference)", css.MediaOptions{}, true},
		{"(prefers-color-scheme)", css.MediaOptions{}, true},
		{"(prefers-color-scheme: light)", css.MediaOptions{}, true},
		{"(prefers-color-scheme: dark)", css.MediaOptions{}, false},
		{"(prefers-color-scheme)", css.MediaOptions{DarkMode: true}, true},
		{"(prefers-color-scheme: dark)", css.MediaOptions{DarkMode: true}, true},
		{"(prefers-color-scheme: light)", css.MediaOptions{DarkMode: true}, false},
		{"(prefers-contrast)", css.MediaOptions{}, false},
		{"(prefers-contrast: no-preference)", css.MediaOptions{}, true},
		{"(prefers-contrast: more)", css.MediaOptions{}, false},
		{"(prefers-contrast)", css.MediaOptions{HighContrast: true}, true},
		{"(prefers-contrast: more)", css.MediaOptions{HighContrast: true}, true},
		{"(prefers-contrast: no-preference)", css.MediaOptions{HighContrast: true}, false},
		{"(forced-colors)", css.MediaOptions{}, false},
		{"(forced-colors: none)", css.MediaOptions{}, true},
		{"(forced-colors: active)", css.MediaOptions{}, false},
		{"(prefers-reduced-motion: bananas)", css.MediaOptions{}, false},
		{"(prefers-color-scheme: bananas)", css.MediaOptions{}, false},
		{"(prefers-contrast: bananas)", css.MediaOptions{}, false},
		{"(forced-colors: bananas)", css.MediaOptions{}, false},
	}
	for _, tc := range cases {
		tc.opts.ViewportWidth = 1280
		if got := css.MatchMediaWithOptions(tc.query, tc.opts); got != tc.want {
			t.Errorf("MatchMediaWithOptions(%q, %+v) = %v, want %v", tc.query, tc.opts, got, tc.want)
		}
	}
}
