package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
)

var defaultStyleTemplate = defaultStyleInit()

func DefaultStyle() ComputedStyle {
	return defaultStyleTemplate
}

func defaultStyleInit() ComputedStyle {
	return ComputedStyle{
		Display:                DisplayInline,
		Position:               PositionStatic,
		Direction:              "ltr",
		Opacity:                1.0,
		Width:                  -1,
		Height:                 -1,
		MinWidth:               0,
		MinHeight:              0,
		MaxWidth:               -1,
		MaxHeight:              -1,
		MinWidthAuto:           true,
		MinHeightAuto:          true,
		Color:                  css.Color{R: 0, G: 0, B: 0, A: 255},
		FontSize:               16,
		rootFontSize:           16,
		fontSizeScale:          1,
		fontSizeScaleSet:       true,
		FontWeight:             WeightNormal,
		LineHeight:             -1,
		FontFamily:             frame.FontTimes,
		FlexShrink:             1,
		Visibility:             "visible",
		WhiteSpace:             WhiteSpaceNormal,
		FlexBasis:              -1,
		FlexBasisIntrinsic:     IntrinsicSizeNone,
		FlexLineCount:          1,
		Content:                "normal",
		ContentRaw:             "normal",
		BackgroundOrigin:       BgBoxPadding,
		BackgroundClip:         BgBoxBorder,
		WillChange:             "auto",
		CaptionSide:            "top",
		EmptyCells:             "show",
		BorderTopWidth:         3,
		BorderRightWidth:       3,
		BorderBottomWidth:      3,
		BorderLeftWidth:        3,
		Overlay:                "none",
		ContainerType:          "normal",
		ContainerName:          "",
		ContentVisibility:      "visible",
		ContainIntrinsicWidth:  -1,
		ContainIntrinsicHeight: -1,
		TextWrap:               "wrap",
		LineClamp:              0,
		ViewTimelineAxis:       "block",
		ViewTimelineInset:      "auto",
		AnimationTimeline:      "auto",
		AnimationIterCount:     1,
		AnimationPlayState:     "running",
		TransformOrigin:        css.DefaultTransformOrigin(),
		FontPalette:            "normal",
		OffsetPath:             "none",
		OffsetDistance:         0,
		OffsetRotate:           "auto",
		ShapeOutside:           "none",
		ShapeMargin:            0,
		Quotes:                 []string{"“", "”", "‘", "’"},
		AccentColor:            css.Color{},
		AspectRatio:            0,
		ScrollSnapType:         "none",
		ScrollSnapStrictness:   "proximity",
		ScrollSnapAlign:        "none",
		ScrollSnapStop:         "normal",
		PointerEvents:          "auto",
		UserSelect:             "auto",
		CaretColor:             css.Color{},
		FillColor:              css.Color{A: 255},
		OverscrollBehaviorX:    "auto",
		OverscrollBehaviorY:    "auto",
		WordBreak:              "normal",
		OverflowWrap:           "normal",
		Hyphens:                "manual",
		TabSize:                8,
		WritingMode:            "horizontal-tb",
		ColumnGapNormal:        true,
		TextOrientation:        "mixed",
		FontVariantNumeric:     "normal",
	}
}

func (s *ComputedStyle) UsedBorderWidths() [4]float32 {
	w := [4]float32{s.BorderTopWidth, s.BorderRightWidth, s.BorderBottomWidth, s.BorderLeftWidth}
	st := [4]string{s.BorderTopStyle, s.BorderRightStyle, s.BorderBottomStyle, s.BorderLeftStyle}
	for i, t := range st {
		if t == "" || t == "none" || t == "hidden" {
			w[i] = 0
		}
	}
	return w
}

func (cs *ComputedStyle) FontSlot() frame.FontSlot {
	if cs == nil {
		return frame.FontSlot{}
	}
	fallbacks := cs.fontFallbacks
	if !cs.fontFallbacksReady {
		fallbacks = fontSlotFallbacks(cs.FontFamilyRaw)
	}
	slot := frame.FontSlot{
		Family:        cs.FontFamily,
		Bold:          cs.FontWeight >= WeightBold,
		Italic:        cs.FontStyle != FontStyleNormal,
		Light:         cs.FontWeight > 0 && cs.FontWeight < WeightNormal,
		CustomIdx:     cs.CustomFontIdx,
		Lang:          cs.Lang,
		Fallbacks:     fallbacks,
		Palette:       cs.FontPaletteUsed,
		SizeAdjust:    cs.fontSizeScale,
		SizeAdjustSet: cs.fontSizeScaleSet && (cs.CustomFontIdx != 0 || !cs.fontSizeScaleDescriptor),
	}
	if cs.Rare != nil {
		slot.Kerning = cs.Rare.FontKerning
		slot.Features = cs.Rare.FontFeatureSettings
		if cs.Rare.FontVariantPosition != "" {
			slot.VariantPosition = strings.ToLower(strings.TrimSpace(cs.Rare.FontVariantPosition))
		}
		if cs.Rare.FontVariantEmoji != "" {
			slot.VariantEmoji = strings.ToLower(strings.TrimSpace(cs.Rare.FontVariantEmoji))
		}
		if cs.Rare.FontSynthesisPosition == "none" || cs.Rare.FontSynthesis == "none" {
			slot.NoPositionSynthesis = true
		}
	}
	if slot.Palette == "" && cs.FontPalette != "" {
		switch cs.FontPalette {
		case "normal", "light", "dark":
			slot.Palette = cs.FontPalette
		default:
			lower := strings.ToLower(strings.TrimSpace(cs.FontPalette))
			if lower == "normal" || lower == "light" || lower == "dark" {
				slot.Palette = lower
			}
		}
	}
	return slot
}

func fontSlotFallbacks(raw string) string {
	if raw == "" || strings.TrimSpace(raw) == "" {
		return ""
	}
	if !strings.ContainsRune(raw, ',') {
		return normalizeFontName(raw)
	}
	var buf [8]string
	out := buf[:0]
	var quote byte
	start := 0
	flush := func(end int) {
		name := normalizeFontName(raw[start:end])
		if name != "" && len(out) < 8 {
			out = append(out, name)
		}
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if quote != 0 {
			if c == quote && (i == 0 || raw[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case ',':
			flush(i)
			start = i + 1
		}
	}
	flush(len(raw))
	joined := strings.Join(out, ",")
	if len(joined) > 256 {
		joined = joined[:256]
	}
	return joined
}

func primaryLangTag(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if i := strings.IndexAny(value, "-_"); i > 0 {
		value = value[:i]
	}
	if i := strings.IndexByte(value, ';'); i > 0 {
		value = value[:i]
	}
	return strings.TrimSpace(value)
}

func elementLangValue(n *dom.Node) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == dom.NSXML && strings.EqualFold(a.Name, "xml:lang") {
			return a.Value, true
		}
	}
	if n.HasAttribute("lang") {
		return n.GetAttribute("lang"), true
	}
	return "", false
}

func hasLangAttribute(n *dom.Node) bool {
	_, ok := elementLangValue(n)
	return ok
}

func UserAgentStylesheet() *css.Stylesheet { return uaSheet }

var uaSheet = css.Parse(uaCSS)

var uaCSS = `
table {
	box-sizing: border-box;
}
html { display: block; color: light-dark(#000000, #ffffff); }
:focus-visible { outline-style: auto; }
head { display: none; }
style, script, title, meta, link, template, noscript { display: none; }
slot { display: contents; }
[hidden] { display: none; }
body { display: block; margin: 8px; }
div { display: block; }
hgroup { display: block; }
center { display: block; text-align: center; }
mark { background-color: #ffff00; color: #000000; }
nobr { white-space: nowrap; }
xmp, plaintext { display: block; font-family: monospace; white-space: pre; margin: 1em 0; }
span { display: inline; }
p { display: block; margin-top: 1em; margin-bottom: 1em; }
h1 { display: block; font-size: 2em; font-weight: 700; margin-top: 0.67em; margin-bottom: 0.67em; }
article h1, aside h1, nav h1, section h1 { font-size: 1.5em; margin-top: 0.83em; margin-bottom: 0.83em; }
h2 { display: block; font-size: 1.5em; font-weight: 700; margin-top: 0.83em; margin-bottom: 0.83em; }
h3 { display: block; font-size: 1.17em; font-weight: 700; margin-top: 1em; margin-bottom: 1em; }
h4 { display: block; font-weight: 700; margin-top: 1.33em; margin-bottom: 1.33em; }
h5 { display: block; font-size: 0.83em; font-weight: 700; margin-top: 1.67em; margin-bottom: 1.67em; }
h6 { display: block; font-size: 0.67em; font-weight: 700; margin-top: 2.33em; margin-bottom: 2.33em; }
ul, ol { display: block; margin-top: 1em; margin-bottom: 1em; padding-left: 40px; }
ul { list-style-type: disc; }
ol { list-style-type: decimal; }
li { display: list-item; }
a { color: light-dark(#0000ee, #9ecbff); text-decoration: underline; }
table { display: table; border-collapse: separate; border-spacing: 2px; }
thead { display: table-header-group; vertical-align: middle; }
tbody { display: table-row-group; vertical-align: middle; }
tfoot { display: table-footer-group; vertical-align: middle; }
tr { display: table-row; vertical-align: middle; }
td { display: table-cell; padding: 1px; }
th { display: table-cell; padding: 1px; font-weight: 700; }
caption { display: table-caption; text-align: center; }
colgroup { display: table-column-group; }
col { display: table-column; }
pre { display: block; white-space: pre; font-family: monospace; margin: 1em 0; }
code, kbd, samp, tt { font-family: monospace; }
blockquote { display: block; margin: 1em 40px; }
hr { display: block; margin-top: 0.5em; margin-bottom: 0.5em; border-top: 1px solid; }
br { display: inline; }
img { display: inline; }
svg { overflow: hidden; }
b, strong { font-weight: 700; }
i, em { font-style: italic; }
u { text-decoration: underline; }
small { font-size: 0.83em; }
sub { font-size: 0.83em; vertical-align: sub; }
sup { font-size: 0.83em; vertical-align: super; }
header, footer { display: block; }
nav { display: block; }
main { display: block; }
search { display: block; }
section { display: block; }
article { display: block; }
aside { display: block; }
figure { display: block; margin: 1em 40px; }
figcaption { display: block; }
details { display: block; }
summary { display: block; }
/* A closed <details> hides its remaining content without removing its layout
   boxes: CSSOM geometry APIs must still report the closed subtree's box sizes. */
details:not([open]) > *:not(summary) { content-visibility: hidden; }
dialog { display: none; position: absolute; left: 0; right: 0; margin: auto; border: solid 1px; padding: 1em; background: white; color: black; }
dialog[open] { display: block; }
[popover] { display: none; position: fixed; inset: auto; margin: auto; border: solid 1px; padding: 0.25em; background: white; color: black; }
[popover]:popover-open { display: block; }
fieldset { display: block; margin: 0 2px; padding: 0.35em 0.75em 0.625em; border: 2px groove; }
legend { display: block; padding: 0 0.25em; }
form { display: block; }
label { display: inline; }
select { display: inline-block; }
progress { display: inline-block; width: 10em; height: 1em; vertical-align: -0.2em; }
meter { display: inline-block; width: 5em; height: 1em; vertical-align: -0.2em; }
datalist { display: none; }
/* A select is a replaced control: its option list is widget data, not content.
   Without this every option paints into the page's normal flow. */
option, optgroup { display: none; }
ruby { display: inline; }
rt { display: inline-block; font-size: 50%; line-height: 1; vertical-align: super; }
rp { display: none; }
picture { display: inline; }
source { display: none; }
/* MathML Core Foundation - basic display rules for MathML elements */
math { display: inline-block; }
mrow { display: inline; }
mfrac { display: inline-flex; flex-direction: column; vertical-align: middle; text-align: center; }
msup, msub { display: inline; font-size: 0.8em; }
msqrt { display: inline-block; }

/* A text or tick control is a replaced box: Chrome gives it a box of its own
   whose size comes from the control rather than from content. The date, time
   and colour controls are replaced boxes too even though the engine has no
   picker behind them: keeping them inline collapsed each one to 0x0, so the
   border and padding a page sets on it painted nothing and the row it sat in
   lost its height (five blank bands in forms/04-advanced-inputs). */
input { display: inline-block; background-color: light-dark(#ffffff, #1c1c1c); }
/* Chromium lays every control out in its own font rather than the document's.
   Measured with getComputedStyle 2026-11-12 (standards mode, body at 16px
   sans-serif): 13.3333px weight 400 in Arial for the fields, buttons,
   selects and the colour swatch, the same size in monospace for textarea and
   the date family, and line-height normal for all of them. It belongs in the
   cascade, not in a magic height in layout, because that is the only origin an
   author can beat: a declared font-size wins here exactly as it does in the
   reference (measured 24px on a field: 258x34 there, 153x34 here - the width
   is GOOSIE-CONTROLWIDTH-001). A CSS-wide keyword in the shorthand does not
   win yet, which is GOOSIE-FONTSHORTHANDWIDE-001. */
input, select, button { font: 400 13.3333px Arial; font-style: normal; }
textarea, input[type=date], input[type=time], input[type=month],
input[type=week], input[type=datetime-local] { font: 400 13.3333px monospace; font-style: normal; }
/* The chrome each control carries: measured 2026-11-12 with getComputedStyle,
   the style, the width and the box-sizing of every side plus the background, and
   it is what turns one line of the control font into the box the reference
   draws. A text field's 21px is a 15px line with 1px of padding and a 2px
   border either side; a select's 19px is its own 17px interior inside a 1px
   solid frame; a file, tick or range control carries no border and no padding,
   and the tick and file controls are transparent because the reference is.
   inset and outset are the reference's styles, and Goosie paints both as a
   solid strip in the border colour (GOOSIE-BEVELPAINT-001): the field frame's
   rgb(118,118,118) is what the reference computes and so reads correctly as a
   flat strip, while a button's border computes to currentColor because the
   reference derives its bevel from the face colour - so the #767676 below is
   the mid-grey Goosie has always painted a button frame with, standing in for
   a bevel, not a measured colour. */
input { box-sizing: content-box; border: 2px inset rgb(118, 118, 118); padding: 1px 2px; }
input[type=date], input[type=time], input[type=month],
input[type=week], input[type=datetime-local] { border: 2px inset rgb(118, 118, 118); padding: 0 0 0 1px; }
input[type=search], input[type=button], input[type=submit], input[type=reset],
input[type=checkbox], input[type=radio], input[type=color], select, button { box-sizing: border-box; }
input[type=file], input[type=range], input[type=checkbox],
input[type=radio], input[type=image] { border: 0; padding: 0; }
input[type=file], input[type=checkbox], input[type=radio], input[type=image] { background-color: transparent; }
input[type=button], input[type=submit], input[type=reset], button { background-color: light-dark(#efefef, #3b3b3b); padding: 1px 6px; border: 2px outset #767676; }
input[type=color] { background-color: light-dark(#efefef, #3b3b3b); border: 1px solid; padding: 1px 2px; }
textarea { display: inline-block; background-color: light-dark(#ffffff, #1c1c1c); border: 1px solid rgb(118, 118, 118); padding: 2px; white-space: pre-wrap; }
textarea[wrap="off" i] { white-space: pre; }
select { display: inline-block; background-color: light-dark(#ffffff, #1c1c1c); border: 1px solid rgb(118, 118, 118); padding: 0; }
/* Chrome lays button-like inputs out as inline-level boxes that shrink-wrap
   their value label. display:inline would send them down the generic inline
   descent with no children to measure, collapsing every submit button to 0x0,
   so they are inline-block like <button> below and sized by replacedSize. */
input[type=submit], input[type=reset], input[type=button] { display: inline-block; }
input[type=hidden] { display: none; }
::-webkit-inner-spin-button, ::-webkit-outer-spin-button, ::-webkit-slider-thumb, ::-webkit-slider-runnable-track { display: inline-block; }
/* The appearance-only widgets carry UA margins, and they are not decoration:
   a checkbox's baseline sits on its bottom *border* edge, so the 3px above and
   3px below are what lift a 13px box out of a 16px strut into a 20px line at
   offset 3 (Chromium computed margins, measured 2026-11-12: checkbox 3/3/3/4,
   radio 3/3/0/5, range 2 all round). They live in the cascade rather than in
   layout because an author margin: 0 has to win, as it does in the reference. */
input[type=checkbox] { margin: 3px 3px 3px 4px; }
input[type=radio] { margin: 3px 3px 0 5px; }
input[type=range] { margin: 2px; }
/* Chrome lays a button out as an inline-level box that shrinks to its label, so
   a row of buttons sits side by side and the label centres in it. The control
   font and the platform chrome it draws that box with are the shared rules
   above, where an author font-size or border can beat them. */
button { display: inline-block; text-align: center; }
dl { display: block; margin-top: 1em; margin-bottom: 1em; }
dt { display: block; font-weight: 700; }
dd { display: block; margin-left: 40px; }
address { display: block; font-style: italic; }
/* A list hanging off another list loses its block-axis margins: the parent's
   indentation survives, only the blank line around the child goes. */
dir dir, dir dl, dir menu, dir ol, dir ul,
dl dir, dl dl, dl menu, dl ol, dl ul,
menu dir, menu dl, menu menu, menu ol, menu ul,
ol dir, ol dl, ol menu, ol ol, ol ul,
ul dir, ul dl, ul menu, ul ol, ul ul { margin-top: 0; margin-bottom: 0; }
video, canvas { display: inline-block; }
iframe { display: inline-block; }
audio { display: inline-block; }
audio:not([controls]) { display: none; }
/* SVG elements: <svg> is a replaced inline box; container and definition elements
   are not rendered directly; shape and text elements are inline within the SVG
   coordinate system. */
svg { display: inline-block; overflow: hidden; }
g, defs, symbol, clipPath, mask, pattern, marker { display: none; }
linearGradient, radialGradient, stop, filter,
feBlend, feColorMatrix, feComponentTransfer, feComposite,
feConvolveMatrix, feDiffuseLighting, feDisplacementMap, feFlood,
feGaussianBlur, feImage, feMerge, feMergeNode, feMorphology,
feOffset, feSpecularLighting, feTile, feTurbulence,
animate, animateTransform, animateMotion, set, mpath,
title, desc, metadata { display: none; }
rect, circle, ellipse, line, polyline, polygon, path { display: inline; }
text, tspan, textPath { display: inline; }
foreignObject { display: block; }
image { display: inline; }
q::before { content: open-quote; }
q::after { content: close-quote; }
`
