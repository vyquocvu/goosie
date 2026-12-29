package style_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
	"github.com/vyquocvu/goosie/test/domtest"
)

func TestClearAndOverflowLonghands(t *testing.T) {
	for _, tc := range []struct{ decl, want string }{
		{"clear: left", "ClearLeft"},
		{"clear: right", "ClearRight"},
		{"clear: both", "ClearBoth"},
		{"clear: none", "ClearNone"},
		{"clear: all", "ClearNone"},
		{"overflow: hidden", "OverflowHidden"},
		{"overflow: scroll", "OverflowScroll"},
		{"overflow: auto", "OverflowAuto"},
		{"overflow: visible", "OverflowVisible"},
		{"overflow: clip", "OverflowClip"},
	} {
		t.Run(tc.decl, func(t *testing.T) {
			s := styleFor(t, `<html><body><div class="x">x</div></body></html>`, `.x { `+tc.decl+` }`, "div")
			got := ""
			switch {
			case strings.HasPrefix(tc.decl, "clear"):
				switch s.Clear {
				case style.ClearLeft:
					got = "ClearLeft"
				case style.ClearRight:
					got = "ClearRight"
				case style.ClearBoth:
					got = "ClearBoth"
				case style.ClearNone:
					got = "ClearNone"
				}
			default:
				switch s.Overflow {
				case style.OverflowHidden:
					got = "OverflowHidden"
				case style.OverflowScroll:
					got = "OverflowScroll"
				case style.OverflowAuto:
					got = "OverflowAuto"
				case style.OverflowVisible:
					got = "OverflowVisible"
				case style.OverflowClip:
					got = "OverflowClip"
				}
			}
			if got != tc.want {
				t.Errorf("%s -> %q, want %s", tc.decl, got, tc.want)
			}
		})
	}
}

func TestOverflowAxesSetIndependently(t *testing.T) {
	s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
		`.x { overflow-x: auto }`, "div")
	if s.OverflowX != style.OverflowAuto {
		t.Errorf("OverflowX = %v, want auto", s.OverflowX)
	}
	if s.OverflowY != style.OverflowAuto {
		t.Errorf("OverflowY = %v, want auto; a visible axis computes to auto beside a scrolling one", s.OverflowY)
	}
}

func TestFlexWrapAndFlexShorthand(t *testing.T) {
	for _, tc := range []struct {
		decl                string
		wrap                style.FlexWrap
		grow, shrink, basis float32
	}{
		{".x { flex-wrap: wrap }", style.FlexWrapValue, 0, 1, -1},
		{".x { flex-wrap: wrap-reverse }", style.FlexWrapReverse, 0, 1, -1},
		{".x { flex-wrap: nowrap }", style.FlexNowrap, 0, 1, -1},
		{".x { flex-wrap: reverse }", style.FlexNowrap, 0, 1, -1},
		{".x { flex: 1 }", style.FlexNowrap, 1, 1, 0},
		{".x { flex: none }", style.FlexNowrap, 0, 0, -1},
		{".x { flex: auto }", style.FlexNowrap, 1, 1, -1},
		{".x { flex: 1 2 10px }", style.FlexNowrap, 1, 2, 10},
		{".x { flex: 2 3 }", style.FlexNowrap, 2, 3, 0},
	} {
		t.Run(tc.decl, func(t *testing.T) {
			s := styleFor(t, `<html><body><div class="x">x</div></body></html>`, tc.decl, "div")
			if s.FlexWrap != tc.wrap {
				t.Errorf("FlexWrap = %v, want %v", s.FlexWrap, tc.wrap)
			}
			if s.FlexGrow != tc.grow || s.FlexShrink != tc.shrink || s.FlexBasis != tc.basis {
				t.Errorf("flex = (%v,%v,%v), want (%v,%v,%v)",
					s.FlexGrow, s.FlexShrink, s.FlexBasis, tc.grow, tc.shrink, tc.basis)
			}
		})
	}
}

func TestBackgroundRepeatLonghand(t *testing.T) {
	for _, tc := range []struct {
		decl string
		want style.BgRepeat
	}{
		{"background-repeat: repeat", style.BgRepeatRepeat},
		{"background-repeat: repeat-x", style.BgRepeatRepeatX},
		{"background-repeat: REPEAT-Y", style.BgRepeatRepeatY},
		{"background-repeat: no-repeat", style.BgRepeatNoRepeat},
		{"background-repeat:  repeat-x ", style.BgRepeatRepeatX},
		{"background-repeat: space", style.BgRepeatSpace},
		{"background-repeat: round", style.BgRepeatRound},
	} {
		t.Run(tc.decl, func(t *testing.T) {
			s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
				`.x { `+tc.decl+` }`, "div")
			if s.BackgroundRepeat != tc.want {
				t.Errorf("%s -> BackgroundRepeat = %v, want %v", tc.decl, s.BackgroundRepeat, tc.want)
			}
		})
	}
}

func TestBorderShorthandPartsInAnyOrder(t *testing.T) {
	for _, tc := range []struct {
		name, decl string
		width      float32
		styleStr   string
		r, g, b, a uint8
	}{
		{"canonical", "border: 2px solid red", 2, "solid", 255, 0, 0, 255},
		{"style last", "border: 2px red solid", 2, "solid", 255, 0, 0, 255},
		{"width last", "border: solid red 2px", 2, "solid", 255, 0, 0, 255},
		{"explicit zero width", "border: 0 solid red", 0, "solid", 255, 0, 0, 255},
		{"explicit zero length", "border: 0px solid red", 0, "solid", 255, 0, 0, 255},
		{"style only", "border: solid", 3, "solid", 0, 0, 0, 255},
		{"none width stays zero", "border: none", 0, "none", 0, 0, 0, 255},
		{"width only", "border: 4px", 4, "", 0, 0, 0, 255},
		{"hex colour", "border: 1px dashed #0088ee", 1, "dashed", 0, 136, 238, 255},
		{"rgb with spaces", "border: 1px solid rgb(0, 136, 238)", 1, "solid", 0, 136, 238, 255},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
				`.x { `+tc.decl+` }`, "div")
			if s.BorderTopWidth != tc.width || s.BorderRightWidth != tc.width ||
				s.BorderBottomWidth != tc.width || s.BorderLeftWidth != tc.width {
				t.Errorf("%s widths = (%v,%v,%v,%v), want all %v", tc.decl,
					s.BorderTopWidth, s.BorderRightWidth, s.BorderBottomWidth, s.BorderLeftWidth, tc.width)
			}
			if s.BorderTopStyle != tc.styleStr {
				t.Errorf("%s BorderTopStyle = %q, want %q", tc.decl, s.BorderTopStyle, tc.styleStr)
			}
			if c := s.BorderTopColor; c.R != tc.r || c.G != tc.g || c.B != tc.b || c.A != tc.a {
				t.Errorf("%s BorderTopColor = %+v, want {%v %v %v %v}: a border shorthand with no colour token resets the colour to its initial value currentcolor, which computes to this element's own colour", tc.decl, c, tc.r, tc.g, tc.b, tc.a)
			}
		})
	}
}

func TestPerSideBorderShorthand(t *testing.T) {
	s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
		`.x { border-top: 3px dotted blue; border-left: 5px }`, "div")
	if s.BorderTopWidth != 3 || s.BorderTopStyle != "dotted" {
		t.Errorf("border-top = (%v,%q), want (3,dotted)", s.BorderTopWidth, s.BorderTopStyle)
	}
	if s.BorderTopColor.B != 255 {
		t.Errorf("BorderTopColor = %+v, want blue", s.BorderTopColor)
	}
	if s.BorderLeftWidth != 5 {
		t.Errorf("BorderLeftWidth = %v, want 5", s.BorderLeftWidth)
	}
	if used := s.UsedBorderWidths(); used[1] != 0 || used[2] != 0 {
		t.Errorf("untouched used sides = (%v,%v), want both 0", used[1], used[2])
	}
}

func TestBorderWidthAndStyleAndColorShorthands(t *testing.T) {
	t.Run("border-width", func(t *testing.T) {
		s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
			`.x { border-width: 1px 2px 3px 4px }`, "div")
		if s.BorderTopWidth != 1 || s.BorderRightWidth != 2 || s.BorderBottomWidth != 3 || s.BorderLeftWidth != 4 {
			t.Errorf("border-width 4 = (%v,%v,%v,%v), want (1,2,3,4)",
				s.BorderTopWidth, s.BorderRightWidth, s.BorderBottomWidth, s.BorderLeftWidth)
		}
		three := styleFor(t, `<html><body><div class="y">y</div></body></html>`,
			`.y { border-width: 1px 2px 3px }`, "div")
		if three.BorderTopWidth != 1 || three.BorderRightWidth != 2 || three.BorderBottomWidth != 3 || three.BorderLeftWidth != 2 {
			t.Errorf("border-width 3 = (%v,%v,%v,%v), want (1,2,3,2)",
				three.BorderTopWidth, three.BorderRightWidth, three.BorderBottomWidth, three.BorderLeftWidth)
		}
		two := styleFor(t, `<html><body><div class="z">z</div></body></html>`,
			`.z { border-width: 1px 2px }`, "div")
		if two.BorderTopWidth != 1 || two.BorderRightWidth != 2 || two.BorderBottomWidth != 1 || two.BorderLeftWidth != 2 {
			t.Errorf("border-width 2 = (%v,%v,%v,%v), want (1,2,1,2)",
				two.BorderTopWidth, two.BorderRightWidth, two.BorderBottomWidth, two.BorderLeftWidth)
		}
		one := styleFor(t, `<html><body><div class="w">w</div></body></html>`,
			`.w { border-width: 6px }`, "div")
		if one.BorderTopWidth != 6 || one.BorderLeftWidth != 6 {
			t.Errorf("border-width 1 = (%v,%v), want both 6", one.BorderTopWidth, one.BorderLeftWidth)
		}
	})

	t.Run("border-style", func(t *testing.T) {
		s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
			`.x { border-style: solid dashed dotted double }`, "div")
		if s.BorderTopStyle != "solid" || s.BorderRightStyle != "dashed" ||
			s.BorderBottomStyle != "dotted" || s.BorderLeftStyle != "double" {
			t.Errorf("border-style 4 = (%q,%q,%q,%q), want (solid,dashed,dotted,double)",
				s.BorderTopStyle, s.BorderRightStyle, s.BorderBottomStyle, s.BorderLeftStyle)
		}
		two := styleFor(t, `<html><body><div class="y">y</div></body></html>`,
			`.y { border-style: solid dashed }`, "div")
		if two.BorderTopStyle != "solid" || two.BorderRightStyle != "dashed" ||
			two.BorderBottomStyle != "solid" || two.BorderLeftStyle != "dashed" {
			t.Errorf("border-style 2 = (%q,%q,%q,%q), want (solid,dashed,solid,dashed)",
				two.BorderTopStyle, two.BorderRightStyle, two.BorderBottomStyle, two.BorderLeftStyle)
		}
	})

	t.Run("border-color", func(t *testing.T) {
		s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
			`.x { border-color: rgb(255, 0, 0) blue }`, "div")
		if s.BorderTopColor.R != 255 || s.BorderTopColor.B != 0 {
			t.Errorf("BorderTopColor = %+v, want red with its spaces kept together", s.BorderTopColor)
		}
		if s.BorderRightColor.B != 255 {
			t.Errorf("BorderRightColor = %+v, want blue", s.BorderRightColor)
		}
		if s.BorderBottomColor.R != 255 {
			t.Errorf("BorderBottomColor = %+v, want the first value repeated for top/bottom", s.BorderBottomColor)
		}
		three := styleFor(t, `<html><body><div class="y">y</div></body></html>`,
			`.y { border-color: red green blue }`, "div")
		if three.BorderTopColor.R != 255 || three.BorderRightColor.G != 128 ||
			three.BorderBottomColor.B != 255 || three.BorderLeftColor.G != 128 {
			t.Errorf("border-color 3 = (%+v,%+v,%+v,%+v), want left to mirror right",
				three.BorderTopColor, three.BorderRightColor, three.BorderBottomColor, three.BorderLeftColor)
		}
	})
}

func TestCornerRadiusIncludingElliptical(t *testing.T) {
	s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
		`.x { border-top-left-radius: 10px 20px }`, "div")
	if got := s.BorderRadius[0]; got[0] != 10 || got[1] != 20 {
		t.Errorf("border-top-left-radius = %v, want [10 20]", got)
	}
	if got := s.BorderRadius[2]; got[0] != 0 || got[1] != 0 {
		t.Errorf("bottom-right corner = %v, want untouched", got)
	}

	s = styleFor(t, `<html><body><div class="y">y</div></body></html>`,
		`.y { border-bottom-right-radius: 50% }`, "div")
	if got := s.BorderRadius[2][0]; got != -10050 {
		t.Errorf("bottom-right radius = %v, want -52 (the 50%% sentinel encoding), not a dropped or literal 50", got)
	}
}

func TestGridLineFormsReduceToSpan(t *testing.T) {
	for _, tc := range []struct {
		decl string
		want int
	}{
		{"grid-column: span 2", 2},
		{"grid-column: SPAN 3", 3},
		{"grid-column: 1 / 4", 3},
		{"grid-column: auto", 1},
		{"grid-column: 3", 1},
		{"grid-column: header / main", 1},
		{"grid-column: span", 1},
		{"grid-column: span x", 1},
		{"grid-column: 4 / 2", 1},
	} {
		t.Run(tc.decl, func(t *testing.T) {
			s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
				`.x { `+tc.decl+` }`, "div")
			if got := s.GridColumnSpan; got != tc.want {
				t.Errorf("%s -> GridColumnSpan = %d, want %d", tc.decl, got, tc.want)
			}
		})
	}
	row := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
		`.x { grid-row: span 2 }`, "div")
	if row.GridRowSpan != 2 {
		t.Errorf("grid-row: span 2 -> GridRowSpan = %d, want 2", row.GridRowSpan)
	}
	if row.GridColumnSpan != 0 {
		t.Errorf("grid-row set GridColumnSpan = %d; the two properties are independent", row.GridColumnSpan)
	}
}

func TestInlineStyleAttributeReachesComputedFields(t *testing.T) {
	s := styleFor(t,
		`<html><body><div style="clear: both; border-top: 2px dashed red; background-repeat: repeat-x">x</div></body></html>`,
		"", "div")
	if s.Clear != style.ClearBoth {
		t.Errorf("Clear = %v, want both", s.Clear)
	}
	if s.BorderTopWidth != 2 || s.BorderTopStyle != "dashed" || s.BorderTopColor.R != 255 {
		t.Errorf("inline border-top = (%v,%q,%+v), want (2,dashed,red)",
			s.BorderTopWidth, s.BorderTopStyle, s.BorderTopColor)
	}
	if s.BackgroundRepeat != style.BgRepeatRepeatX {
		t.Errorf("BackgroundRepeat = %v, want repeat-x", s.BackgroundRepeat)
	}
}

func TestInlineStyleLosesToImportantAndBeatsRules(t *testing.T) {
	s := styleFor(t,
		`<html><body><div class="x" style="clear: both">x</div></body></html>`,
		`.x { clear: right !important }`, "div")
	if s.Clear != style.ClearRight {
		t.Errorf("Clear = %v, want right; !important must outrank the style attribute", s.Clear)
	}
	s = styleFor(t,
		`<html><body><div class="x" style="clear: both">x</div></body></html>`,
		`.x { clear: right }`, "div")
	if s.Clear != style.ClearBoth {
		t.Errorf("Clear = %v, want both; the style attribute must outrank a plain rule", s.Clear)
	}
}

func TestInheritedTextAlignFlowsThroughTable(t *testing.T) {
	fromParent := styleFor(t, `<!doctype html><html><body><table><tbody><tr><td>x</td></tr></tbody></table></body></html>`,
		`body { text-align: center }`, "table")
	if fromParent.TextAlign != style.TextAlignCenter {
		t.Errorf("inherited centre: table TextAlign = %v, want center (Chromium keeps the inherited value and centres cell content)", fromParent.TextAlign)
	}
	own := styleFor(t, `<html><body><table><tbody><tr><td>x</td></tr></tbody></table></body></html>`,
		`table { text-align: center }`, "table")
	if own.TextAlign != style.TextAlignCenter {
		t.Errorf("own declaration: table TextAlign = %v, want center", own.TextAlign)
	}
	viaInline := styleFor(t, `<!doctype html><html><body><table style="text-align: center"><tbody><tr><td>x</td></tr></tbody></table></body></html>`,
		"", "table")
	if viaInline.TextAlign != style.TextAlignCenter {
		t.Errorf("style attribute: table TextAlign = %v, want center; an inline declaration is the table's own", viaInline.TextAlign)
	}
}

func TestMalformedPropertyValuesNeverPanic(t *testing.T) {
	props := []string{
		"clear", "overflow", "overflow-x", "overflow-y", "flex-wrap", "flex",
		"background-repeat", "background", "background-image", "background-size",
		"background-position", "border", "border-top", "border-width", "border-style",
		"border-color", "border-radius", "border-top-left-radius", "grid-column", "grid-row",
		"grid-template-columns", "grid-template-areas", "margin", "padding", "font",
		"font-family", "font-size", "line-height", "text-align", "text-decoration",
		"white-space", "display", "position", "float", "box-sizing", "width", "height",
		"top", "left", "opacity", "z-index", "clip", "color", "list-style-type",
	}
	values := []string{"", " ", ";", "---", "()", ")", "(", "1/", "/", "rgb(", "rgb()",
		"span", "1 /", "solid solid solid solid solid", "calc(", "calc()", "var(",
		"url(", "url()", ",", ",,,", "1px 1px 1px 1px 1px", strings.Repeat("a", 512)}
	for _, prop := range props {
		for _, value := range values {
			decl := prop + ": " + value
			t.Run(decl, func(t *testing.T) {
				sheet := ".x { " + decl + " }"
				resolveSurvives(t, func() { styleFor(t, `<html><body><div class="x">x</div></body></html>`, sheet, "div") })
				inlineHTML := `<html><body><div style="` + decl + `">x</div></body></html>`
				resolveSurvives(t, func() { styleFor(t, inlineHTML, "", "div") })
			})
		}
	}
}

func resolveSurvives(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("resolving %q panicked: %v", t.Name(), r)
		}
	}()
	f()
}

func TestInlineDataURIBackgroundSurvivesSemicolons(t *testing.T) {
	s := styleFor(t,
		`<html><body><div style="background-image:url('data:image/png;base64,iVBORw0KGgo=');background-size:50px">x</div></body></html>`,
		"", "div")
	if s.BackgroundImage != "data:image/png;base64,iVBORw0KGgo=" {
		t.Errorf("BackgroundImage = %q, want the data URI intact", s.BackgroundImage)
	}
	if s.BackgroundSize != style.BgSizeLength || s.BgSizeW != 50 || s.BgSizeH != -1 {
		t.Errorf("BackgroundSize = (%v,%v,%v), want (Length,50,auto)", s.BackgroundSize, s.BgSizeW, s.BgSizeH)
	}
}

func TestBackgroundRepeatTwoAxes(t *testing.T) {
	for _, c := range []struct {
		decl string
		x, y style.BgRepeat
	}{
		{"background-repeat: repeat round", style.BgRepeatRepeat, style.BgRepeatRound},
		{"background-repeat: round repeat", style.BgRepeatRound, style.BgRepeatRepeat},
		{"background-repeat: space no-repeat", style.BgRepeatSpace, style.BgRepeatNoRepeat},
		{"background-repeat: repeat-x", style.BgRepeatRepeatX, style.BgRepeatRepeatX},
	} {
		s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
			`.x { `+c.decl+` }`, "div")
		if s.BackgroundRepeat != c.x || s.BackgroundRepeatY != c.y {
			t.Errorf("%s -> (%v,%v), want (%v,%v)", c.decl, s.BackgroundRepeat, s.BackgroundRepeatY, c.x, c.y)
		}
	}
}

func TestBackgroundOriginClipBoxes(t *testing.T) {
	s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
		`.x { background-origin: content-box; background-clip: text; }`, "div")
	if s.BackgroundOrigin != style.BgBoxContent {
		t.Errorf("BackgroundOrigin = %v, want content-box", s.BackgroundOrigin)
	}
	if s.BackgroundClip != style.BgBoxText {
		t.Errorf("BackgroundClip = %v, want text", s.BackgroundClip)
	}
	d := styleFor(t, `<html><body><div>x</div></body></html>`, "", "div")
	if d.BackgroundOrigin != style.BgBoxPadding || d.BackgroundClip != style.BgBoxBorder {
		t.Errorf("initials = (%v,%v), want (padding,border)", d.BackgroundOrigin, d.BackgroundClip)
	}
}

func TestBackgroundPositionThreeFourValues(t *testing.T) {
	s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
		`.x { background-position: left 50px center; }`, "div")
	if s.BackgroundPosXMode != style.BgPosStartOffset || s.BackgroundPosX != 50 {
		t.Errorf("x = (%v,%v), want (start-offset,50)", s.BackgroundPosXMode, s.BackgroundPosX)
	}
	if s.BackgroundPosYMode != style.BgPosCenter {
		t.Errorf("y = %v, want center", s.BackgroundPosYMode)
	}
	s = styleFor(t, `<html><body><div class="x">x</div></body></html>`,
		`.x { background-position: right 25px top 75%; }`, "div")
	if s.BackgroundPosXMode != style.BgPosEndOffset || s.BackgroundPosX != 25 {
		t.Errorf("x = (%v,%v), want (end-offset,25)", s.BackgroundPosXMode, s.BackgroundPosX)
	}
	if s.BackgroundPosYMode != style.BgPosStartOffset || s.BackgroundPosY != 0.75 || !s.BgPosYPct {
		t.Errorf("y = (%v,%v,%v), want (start-offset,0.75,pct)", s.BackgroundPosYMode, s.BackgroundPosY, s.BgPosYPct)
	}
}

func TestBackgroundShorthandKeepsFirstLayer(t *testing.T) {
	s := styleFor(t, `<html><body><div class="x">x</div></body></html>`,
		`.x { background: linear-gradient(to right, yellow 50%, blue 50%) 0 0 / 100% 100% no-repeat, radial-gradient(farthest-side at 0 50%, black, transparent) 0 0 / 20px 100% no-repeat; }`, "div")
	if s.BackgroundRepeat != style.BgRepeatNoRepeat || s.BackgroundRepeatY != style.BgRepeatNoRepeat {
		t.Errorf("repeat = (%v,%v), want (no-repeat,no-repeat)", s.BackgroundRepeat, s.BackgroundRepeatY)
	}
	if s.BgSizeW != 1 || !s.BgSizeWPct || s.BgSizeH != 1 || !s.BgSizeHPct {
		t.Errorf("size = (%v,%v,%v,%v), want (1,pct,1,pct)", s.BgSizeW, s.BgSizeWPct, s.BgSizeH, s.BgSizeHPct)
	}
	if s.BackgroundPosXMode != style.BgPosLength || s.BackgroundPosX != 0 || s.BackgroundPosYMode != style.BgPosLength || s.BackgroundPosY != 0 {
		t.Errorf("pos = (%v,%v,%v,%v), want lengths 0,0", s.BackgroundPosXMode, s.BackgroundPosX, s.BackgroundPosYMode, s.BackgroundPosY)
	}
}

func TestBoxShadowCurrentColorResolvesAgainstOwnColor(t *testing.T) {
	s := styleFor(t, `<html><body><span>x</span></body></html>`,
		`span { color: limegreen; box-shadow: -3em 0em; }`, "span")
	if len(s.BoxShadow) != 1 {
		t.Fatalf("expected 1 shadow, got %v", s.BoxShadow)
	}
	if !s.BoxShadow[0].ColorIsCurrent {
		t.Errorf("omitted shadow color should stay flagged, got %+v", s.BoxShadow[0])
	}
	s2 := styleFor(t, `<html><body><span>x</span></body></html>`,
		`span { color: limegreen; box-shadow: 10px 5px 5px red; }`, "span")
	if len(s2.BoxShadow) != 1 || s2.BoxShadow[0].ColorIsCurrent || s2.BoxShadow[0].Color.R != 255 {
		t.Errorf("explicit shadow color should survive, got %+v", s2.BoxShadow)
	}
}

func TestBoxShadowInheritCopiesParentLayers(t *testing.T) {
	doc := domtest.Parse(`<html><body><div><p>x</p></div></body></html>`)
	sheets := []*css.Stylesheet{css.Parse(`
		div { box-shadow: 10px 5px 5px red; }
		p { box-shadow: inherit; }`)}
	styles := style.Resolve(doc, sheets, nil)
	var divS, pS *style.ComputedStyle
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		for c := n; c != nil; c = c.NextSibling {
			if c.Element() {
				if c.Data == "div" {
					divS = styles[c.ID]
				}
				if c.Data == "p" {
					pS = styles[c.ID]
				}
			}
			walk(c.FirstChild)
		}
	}
	walk(&doc.Node)
	if divS == nil || pS == nil {
		t.Fatalf("missing styles: div=%v p=%v", divS != nil, pS != nil)
	}
	if len(pS.BoxShadow) != 1 || pS.BoxShadow[0].OffsetX != 10 || pS.BoxShadow[0].OffsetY != 5 {
		t.Errorf("inherited shadow = %+v, want parent's 10px/5px layer", pS.BoxShadow)
	}
	if pS.BoxShadow[0].Color.R != 255 || pS.BoxShadow[0].ColorIsCurrent {
		t.Errorf("inherited shadow color = %+v, want resolved red", pS.BoxShadow[0])
	}
}

func TestBoxShadowInheritKeepsCurrentColorFlag(t *testing.T) {
	doc := domtest.Parse(`<html><body><div><p>x</p></div></body></html>`)
	sheets := []*css.Stylesheet{css.Parse(`
		div { color: transparent; box-shadow: 10px 5px 5px currentcolor; }
		p { color: limegreen; box-shadow: inherit; }`)}
	styles := style.Resolve(doc, sheets, nil)
	var pS *style.ComputedStyle
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		for c := n; c != nil; c = c.NextSibling {
			if c.Element() && c.Data == "p" {
				pS = styles[c.ID]
			}
			walk(c.FirstChild)
		}
	}
	walk(&doc.Node)
	if pS == nil || len(pS.BoxShadow) != 1 {
		t.Fatalf("expected 1 inherited shadow, got %+v", pS)
	}
	if !pS.BoxShadow[0].ColorIsCurrent {
		t.Errorf("inherited currentcolor layer should stay flagged, got %+v", pS.BoxShadow[0])
	}
}

func TestBackgroundClipBorderAreaParses(t *testing.T) {
	s := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { background-clip: border-area; }`, "div")
	if s.BackgroundClip != style.BgBoxBorderArea {
		t.Errorf("BackgroundClip = %v, want BgBoxBorderArea", s.BackgroundClip)
	}
}

func TestUsedBorderWidthsZeroesStylelessSides(t *testing.T) {
	s := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { border: red 100px; }`, "div")
	if got := s.UsedBorderWidths(); got != [4]float32{0, 0, 0, 0} {
		t.Errorf("used = %v, want zeros (no border style)", got)
	}
	if s.BorderTopWidth != 100 {
		t.Errorf("declared width = %v, want 100 (computed value preserved)", s.BorderTopWidth)
	}
	s2 := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { border: solid red 100px; }`, "div")
	if got := s2.UsedBorderWidths(); got != [4]float32{100, 100, 100, 100} {
		t.Errorf("used = %v, want 100s (solid style)", got)
	}
}

func TestQuirksModeTableResetsInheritedTextAlign(t *testing.T) {
	fromParent := styleFor(t, `<html><body><table><tbody><tr><td>x</td></tr></tbody></table></body></html>`,
		`body { text-align: center }`, "table")
	if fromParent.TextAlign != style.TextAlignStart {
		t.Errorf("quirks table TextAlign = %v, want start (Chromium resets inherited alignment on tables in quirks mode)", fromParent.TextAlign)
	}
	own := styleFor(t, `<html><body><table style="text-align: center"><tbody><tr><td>x</td></tr></tbody></table></body></html>`,
		"", "table")
	if own.TextAlign != style.TextAlignCenter {
		t.Errorf("quirks table with its own declaration TextAlign = %v, want center", own.TextAlign)
	}
}

func TestBorderShorthandsWideKeywords(t *testing.T) {
	inh := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { border: 4px dashed rgb(255, 0, 0) } div { border: inherit }`, "div")
	if got := inh.UsedBorderWidths(); got != [4]float32{4, 4, 4, 4} {
		t.Errorf("border: inherit widths = %v, want [4 4 4 4]", got)
	}
	if inh.BorderTopStyle != "dashed" || inh.BorderRightStyle != "dashed" || inh.BorderBottomStyle != "dashed" || inh.BorderLeftStyle != "dashed" {
		t.Errorf("border: inherit styles = (%q,%q,%q,%q), want dashed", inh.BorderTopStyle, inh.BorderRightStyle, inh.BorderBottomStyle, inh.BorderLeftStyle)
	}
	if inh.BorderTopColor.R != 255 || inh.BorderTopColor.G != 0 || inh.BorderTopColor.B != 0 {
		t.Errorf("border: inherit color = %+v, want red", inh.BorderTopColor)
	}

	top := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { border: 4px dashed rgb(255, 0, 0) } div { border-top: inherit }`, "div")
	if got := top.UsedBorderWidths(); got != [4]float32{4, 0, 0, 0} {
		t.Errorf("border-top: inherit widths = %v, want [4 0 0 0]", got)
	}
	if top.BorderTopStyle != "dashed" || top.BorderTopColor.R != 255 {
		t.Errorf("border-top: inherit style/color = %q/%+v, want dashed/red", top.BorderTopStyle, top.BorderTopColor)
	}

	ini := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`div { border: 4px solid rgb(0, 0, 255); border: initial }`, "div")
	if got := ini.UsedBorderWidths(); got != [4]float32{0, 0, 0, 0} {
		t.Errorf("border: initial widths = %v, want [0 0 0 0]", got)
	}
	if (ini.BorderTopStyle != "none" && ini.BorderTopStyle != "") || (ini.BorderRightStyle != "none" && ini.BorderRightStyle != "") || (ini.BorderBottomStyle != "none" && ini.BorderBottomStyle != "") || (ini.BorderLeftStyle != "none" && ini.BorderLeftStyle != "") {
		t.Errorf("border: initial styles = (%q,%q,%q,%q), want none or empty", ini.BorderTopStyle, ini.BorderRightStyle, ini.BorderBottomStyle, ini.BorderLeftStyle)
	}
}

func TestOutlineAndLogicalBorderWideKeywords(t *testing.T) {
	inh := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { outline: 3px dotted rgb(0, 128, 0); outline-offset: 4px } div { outline: inherit; outline-offset: inherit }`, "div")
	if inh.OutlineWidth != 3 || inh.OutlineStyle != "dotted" || inh.OutlineColor.G != 128 || inh.OutlineOffset != 4 {
		t.Errorf("outline inherit = (w=%v s=%q c=%+v off=%v), want (3 dotted green 4)", inh.OutlineWidth, inh.OutlineStyle, inh.OutlineColor, inh.OutlineOffset)
	}

	ini := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { outline: 3px solid rgb(255, 0, 0); outline-offset: 5px; outline: initial; outline-offset: initial }`, "div")
	if ini.OutlineWidth != 0 || (ini.OutlineStyle != "" && ini.OutlineStyle != "none") || ini.OutlineOffset != 0 {
		t.Errorf("outline initial = (w=%v s=%q off=%v), want (0 none/empty 0)", ini.OutlineWidth, ini.OutlineStyle, ini.OutlineOffset)
	}

	blk := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { border: 2px solid rgb(1, 2, 3) } div { border-block: inherit }`, "div")
	if got := blk.UsedBorderWidths(); got != [4]float32{2, 0, 2, 0} {
		t.Errorf("border-block: inherit widths = %v, want [2 0 2 0]", got)
	}

	inl := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { border: 5px solid rgb(4, 5, 6) } div { border-inline: inherit }`, "div")
	if got := inl.UsedBorderWidths(); got != [4]float32{0, 5, 0, 5} {
		t.Errorf("border-inline: inherit widths = %v, want [0 5 0 5]", got)
	}
}

func TestTransitionGridAndMaskWideKeywords(t *testing.T) {
	tr := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { transition: opacity 0.5s ease-in } div { transition: inherit }`, "div")
	if len(tr.Transitions) != 1 || tr.Transitions[0].Property != "opacity" {
		t.Errorf("transition: inherit = %+v, want opacity 0.5s", tr.Transitions)
	}
	trInit := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { transition: opacity 0.5s; transition: initial }`, "div")
	if len(trInit.Transitions) != 0 {
		t.Errorf("transition: initial = %+v, want empty", trInit.Transitions)
	}

	grid := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { grid-column: span 2; grid-row: 1 / 3; grid-gap: 12px 24px } div { grid-column: inherit; grid-row: inherit; grid-gap: inherit }`, "div")
	if grid.GridColumn != "span 2" || grid.GridColumnSpan != 2 || grid.GridRow != "1 / 3" || grid.RowGap != 12 || grid.ColumnGap != 24 {
		t.Errorf("grid-* inherit = (col=%q span=%d row=%q gap=%v/%v), want (span 2, 2, 1 / 3, 12/24)",
			grid.GridColumn, grid.GridColumnSpan, grid.GridRow, grid.RowGap, grid.ColumnGap)
	}

	area := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { grid-area: 2 / 1 / 4 / 3 } div { grid-area: inherit }`, "div")
	if area.GridRow != "2 / 4" || area.GridColumn != "1 / 3" {
		t.Errorf("grid-area: inherit = (row=%q col=%q), want (2 / 4, 1 / 3)", area.GridRow, area.GridColumn)
	}

	mask := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { mask: url(a.png) } div { mask: inherit }`, "div")
	if mask.MaskImage != "a.png" {
		t.Errorf("mask: inherit MaskImage = %q, want a.png", mask.MaskImage)
	}
}

func TestBackgroundShorthandWideKeywords(t *testing.T) {
	inh := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { background: rgb(12, 34, 56) url(bg.png) no-repeat center } div { background: inherit }`, "div")
	if inh.BackgroundColor.R != 12 || inh.BackgroundColor.G != 34 || inh.BackgroundColor.B != 56 || inh.BackgroundColor.A != 255 {
		t.Errorf("background: inherit color = %+v, want rgb(12,34,56)", inh.BackgroundColor)
	}
	if inh.BackgroundImage != "bg.png" {
		t.Errorf("background: inherit image = %q, want bg.png", inh.BackgroundImage)
	}

	ini := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { background: rgb(255, 0, 0) url(bg.png) no-repeat; background: initial }`, "div")
	if ini.BackgroundColor.A != 0 || ini.BackgroundImage != "" || ini.BackgroundImageRaw != "" {
		t.Errorf("background: initial = (color=%+v img=%q raw=%q), want transparent/empty", ini.BackgroundColor, ini.BackgroundImage, ini.BackgroundImageRaw)
	}

	uns := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { background: rgb(90, 100, 110) } div { background: rgb(1, 2, 3); background: unset }`, "div")
	if uns.BackgroundColor.A != 0 {
		t.Errorf("background: unset color = %+v, want transparent", uns.BackgroundColor)
	}
}

func TestImageSetBackgroundExtraction(t *testing.T) {
	urlSet := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { background-image: image-set(url("hero-1x.png") 1x, url("hero-2x.png") 2x) }`, "div")
	if urlSet.BackgroundImage != "hero-1x.png" {
		t.Errorf("image-set url() BackgroundImage = %q, want hero-1x.png", urlSet.BackgroundImage)
	}

	strSet := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { background-image: -webkit-image-set("retina.webp" 2x) }`, "div")
	if strSet.BackgroundImage != "retina.webp" {
		t.Errorf("-webkit-image-set string BackgroundImage = %q, want retina.webp", strSet.BackgroundImage)
	}
}

func TestBackgroundShorthandWideKeywordsWithImageReset(t *testing.T) {
	inh := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { background: url(a.png) rgb(1, 2, 3) } div { background: inherit }`, "div")
	if inh.BackgroundColor != (css.Color{R: 1, G: 2, B: 3, A: 255}) || inh.BackgroundImage != "a.png" {
		t.Errorf("background: inherit = (color=%+v image=%q), want rgb(1,2,3) + a.png", inh.BackgroundColor, inh.BackgroundImage)
	}
	init := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { background: url(a.png) red; background: initial }`, "div")
	if init.BackgroundColor.A != 0 || init.BackgroundImage != "" {
		t.Errorf("background: initial = (color=%+v image=%q), want transparent + empty", init.BackgroundColor, init.BackgroundImage)
	}
	unset := styleFor(t, `<html><body><section><div>x</div></section></body></html>`,
		`section { background: url(a.png) rgb(1, 2, 3) } div { background: unset }`, "div")
	if unset.BackgroundColor.A != 0 || unset.BackgroundImage != "" {
		t.Errorf("background: unset = (color=%+v image=%q), want initial (transparent + empty)", unset.BackgroundColor, unset.BackgroundImage)
	}
}

func TestGridAreaShorthandValueForms(t *testing.T) {
	oneIdent := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { grid-area: header }`, "div")
	if oneIdent.GridRow != "header / header" || oneIdent.GridColumn != "header / header" {
		t.Errorf("grid-area: header = (row=%q col=%q), want (header / header, header / header)", oneIdent.GridRow, oneIdent.GridColumn)
	}

	oneNonIdent := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { grid-area: 2 }`, "div")
	if oneNonIdent.GridRow != "2" || oneNonIdent.GridColumn != "auto" {
		t.Errorf("grid-area: 2 = (row=%q col=%q), want (2, auto)", oneNonIdent.GridRow, oneNonIdent.GridColumn)
	}

	two := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { grid-area: foo / bar }`, "div")
	if two.GridRow != "foo / foo" || two.GridColumn != "bar / bar" {
		t.Errorf("grid-area: foo / bar = (row=%q col=%q), want (foo / foo, bar / bar)", two.GridRow, two.GridColumn)
	}

	three := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { grid-area: 1 / 2 / 3 }`, "div")
	if three.GridRow != "1 / 3" || three.GridColumn != "2" {
		t.Errorf("grid-area: 1 / 2 / 3 = (row=%q col=%q), want (1 / 3, 2)", three.GridRow, three.GridColumn)
	}

	threeIdent := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { grid-area: foo / bar / baz }`, "div")
	if threeIdent.GridRow != "foo / baz" || threeIdent.GridColumn != "bar / bar" {
		t.Errorf("grid-area: foo / bar / baz = (row=%q col=%q), want (foo / baz, bar / bar)", threeIdent.GridRow, threeIdent.GridColumn)
	}

	four := styleFor(t, `<html><body><div>x</div></body></html>`,
		`div { grid-area: 2 / 1 / 4 / 3 }`, "div")
	if four.GridRow != "2 / 4" || four.GridColumn != "1 / 3" {
		t.Errorf("grid-area: 2 / 1 / 4 / 3 = (row=%q col=%q), want (2 / 4, 1 / 3)", four.GridRow, four.GridColumn)
	}
}
