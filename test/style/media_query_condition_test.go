package style_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/style"
	"github.com/vyquocvu/goosie/test/domtest"
)

func mediaMatchesWidth(cond string, width float32) bool {
	return css.MatchMediaWithOptions(cond, css.MediaOptions{ViewportWidth: width})
}

func TestMediaQuerySpacelessAndSeparatorMatchesChromium(t *testing.T) {
	cases := []struct {
		cond  string
		width float32
		want  bool
	}{
		{"(min-width:735px)and (max-width:1068px)", 700, false},
		{"(min-width:735px)and (max-width:1068px)", 800, true},
		{"(min-width:735px)and (max-width:1068px)", 1280, false},
		{"(min-width:735px)and (max-width:1068px)and (min-height:734px)", 700, false},
		{"(min-width:735px)and (max-width:1068px)and (min-height:734px)", 800, true},
		{"(min-width:735px)and (max-width:1068px)and (min-height:734px)", 1280, false},
		{"(min-width:735px)and (max-width:1068px)and (min-height:734px)and (max-width:999px)", 700, false},
		{"(min-width:735px)and (max-width:1068px)and (min-height:734px)and (max-width:999px)", 800, true},
		{"(min-width:735px)and (max-width:1068px)and (min-height:734px)and (max-width:999px)", 1280, false},
		{"(min-width:735px)and(max-width:1068px)", 800, false},
		{"(min-width:735px)or (max-width:1068px)", 800, true},
	}
	for _, tc := range cases {
		if got := mediaMatchesWidth(tc.cond, tc.width); got != tc.want {
			t.Errorf("MatchMedia(%q, %v) = %v, want %v", tc.cond, tc.width, got, tc.want)
		}
	}
}

func TestMediaQuerySpacingDoesNotChangeSpacelessResult(t *testing.T) {
	pairs := [][2]string{
		{"(min-width:735px)and (max-width:1068px)", "(min-width:735px) and (max-width:1068px)"},
		{"(min-width:735px)and (max-width:1068px)and (min-height:734px)", "(min-width:735px) and (max-width:1068px) and (min-height:734px)"},
		{"(min-width:735px)and (max-width:1068px)and (min-height:734px)and (orientation:landscape)", "(min-width:735px) and (max-width:1068px) and (min-height:734px) and (orientation:landscape)"},
	}
	for _, pair := range pairs {
		for _, width := range []float32{700, 800, 1280} {
			spaceless := mediaMatchesWidth(pair[0], width)
			spaced := mediaMatchesWidth(pair[1], width)
			if spaceless != spaced {
				t.Errorf("%q = %v but %q = %v at width %v", pair[0], spaceless, pair[1], spaced, width)
			}
		}
	}
}

func TestMalformedMediaConditionsNeverMatch(t *testing.T) {
	conds := []string{
		"(min-width:735px)and",
		"and (min-width:735px)",
		"(garbage",
		"(min-width:735px) and",
		"(min-width:)",
		"(min-width:735px) and (garbage)",
		"not (garbage)",
		"(min-width:735px) and (max-width:1068px) or (min-width:2000px)",
		"(min-width:735px)and (max-width:1068px)and (min-height:734px)and",
		"screen and(min-width:735px)",
		"not(min-width:735px)",
	}
	for _, cond := range conds {
		for _, width := range []float32{700, 800, 1280} {
			if mediaMatchesWidth(cond, width) {
				t.Errorf("malformed condition %q matched at width %v, want not all", cond, width)
			}
		}
	}
}

func TestMediaConditionOrWithInvalidAlternativeKeepsValidMatch(t *testing.T) {
	if !mediaMatchesWidth("(min-width:735px) or (garbage)", 800) {
		t.Error("a valid matching alternative was lost next to an invalid one")
	}
	if mediaMatchesWidth("(min-width:735px) or (garbage)", 700) {
		t.Error("a non-matching alternative matched at width 700")
	}
}

func TestAppleCompoundMediaQueryKeepsBodyWhiteAt1280(t *testing.T) {
	html := `<html><body><p>hero</p></body></html>`
	sheetText := `body{background:#fff} @media(min-width:735px)and (max-width:1068px)and (min-height:734px){ body{background:#000} }`
	cases := []struct {
		width float32
		want  css.Color
	}{
		{700, css.Color{R: 255, G: 255, B: 255, A: 255}},
		{800, css.Color{R: 0, G: 0, B: 0, A: 255}},
		{1280, css.Color{R: 255, G: 255, B: 255, A: 255}},
	}
	for _, tc := range cases {
		doc := domtest.Parse(html)
		sheet := css.ParseWithOptions(sheetText, css.MediaOptions{ViewportWidth: tc.width})
		res := style.ResolveViewport(doc, []*css.Stylesheet{sheet}, style.Viewport{W: tc.width, H: 1024}, nil)
		bodyStyle := res[doc.Body.ID]
		if bodyStyle == nil {
			t.Fatalf("no body style at width %v", tc.width)
		}
		if bodyStyle.BackgroundColor != tc.want {
			t.Errorf("body background at width %v = %v, want %v", tc.width, bodyStyle.BackgroundColor, tc.want)
		}
	}
}
