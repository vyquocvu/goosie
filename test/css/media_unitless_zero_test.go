package css_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
)

func TestMediaFeatureAcceptsUnitlessZeroLength(t *testing.T) {
	cases := []struct {
		cond  string
		width float32
	}{
		{"screen and (min-width: 0)", 1280},
		{"(min-width: 0)", 1280},
		{"(width >= 0)", 1280},
		{"(0 <= width)", 1280},
		{"(0px <= width)", 1280},
	}
	for _, tc := range cases {
		if !css.MatchMedia(tc.cond, tc.width) {
			t.Errorf("%q did not match a %vpx viewport", tc.cond, tc.width)
		}
	}
}

func TestMediaFeatureRejectsNonZeroUnitlessLength(t *testing.T) {
	for _, cond := range []string{
		"(min-width: 10)",
		"(max-width: 10)",
		"(width >= 10)",
		"(10 <= width)",
	} {
		if css.MatchMedia(cond, 1280) {
			t.Errorf("%q matched with a unitless non-zero length", cond)
		}
	}
}

func TestUnitlessZeroMediaRuleApplies(t *testing.T) {
	const sheet = `@media screen and (min-width: 0) { .ld_BG { width: 25%; } }`
	classes := ruleClasses(css.ParseForViewport(sheet, 1280))
	if !classes[".ld_BG"] {
		t.Errorf("rule inside (min-width: 0) was dropped: %v", classes)
	}
}
