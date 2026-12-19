package js_test

import (
	"fmt"
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestMatchMediaPreferenceFeaturesFollowChromiumDefaults(t *testing.T) {
	r := viewportRuntime(t, js.Options{URL: "https://example.test/prefers"})
	cases := []struct {
		query string
		want  bool
	}{
		{"(prefers-reduced-motion)", false},
		{"(prefers-reduced-motion: reduce)", false},
		{"(prefers-reduced-motion: no-preference)", true},
		{"(prefers-color-scheme)", true},
		{"(prefers-color-scheme: light)", true},
		{"(prefers-color-scheme: dark)", false},
		{"(prefers-contrast)", false},
		{"(prefers-contrast: no-preference)", true},
		{"(prefers-contrast: more)", false},
		{"(prefers-contrast: less)", false},
		{"(prefers-contrast: custom)", false},
		{"(forced-colors)", false},
		{"(forced-colors: none)", true},
		{"(forced-colors: active)", false},
		{"(prefers-reduced-motion: bananas)", false},
		{"(prefers-color-scheme: bananas)", false},
		{"(prefers-contrast: bananas)", false},
		{"(forced-colors: bananas)", false},
	}
	for _, tc := range cases {
		got, err := r.Evaluate(fmt.Sprintf("matchMedia(%q).matches", tc.query))
		if err != nil {
			t.Fatalf("matchMedia(%q): %v", tc.query, err)
		}
		if got != fmt.Sprint(tc.want) {
			t.Errorf("default matchMedia(%q).matches = %s, want %v", tc.query, got, tc.want)
		}
	}
}

func TestMatchMediaPreferenceFeaturesFollowExplicitSettings(t *testing.T) {
	cases := []struct {
		name string
		opts js.Options
		want map[string]bool
	}{
		{
			name: "dark",
			opts: js.Options{DarkMode: true},
			want: map[string]bool{
				"(prefers-color-scheme)":        true,
				"(prefers-color-scheme: dark)":  true,
				"(prefers-color-scheme: light)": false,
			},
		},
		{
			name: "high contrast",
			opts: js.Options{HighContrast: true},
			want: map[string]bool{
				"(prefers-contrast)":                true,
				"(prefers-contrast: more)":          true,
				"(prefers-contrast: custom)":        true,
				"(prefers-contrast: no-preference)": false,
				"(prefers-contrast: less)":          false,
			},
		},
		{
			name: "reduced motion",
			opts: js.Options{ReducedMotion: true},
			want: map[string]bool{
				"(prefers-reduced-motion)":                true,
				"(prefers-reduced-motion: reduce)":        true,
				"(prefers-reduced-motion: no-preference)": false,
			},
		},
	}
	for _, cfg := range cases {
		cfg.opts.URL = "https://example.test/prefers"
		r := viewportRuntime(t, cfg.opts)
		for query, want := range cfg.want {
			got, err := r.Evaluate(fmt.Sprintf("matchMedia(%q).matches", query))
			if err != nil {
				t.Fatalf("%s matchMedia(%q): %v", cfg.name, query, err)
			}
			if got != fmt.Sprint(want) {
				t.Errorf("%s matchMedia(%q).matches = %s, want %v", cfg.name, query, got, want)
			}
		}
	}
}
