package js

import (
	"bytes"
	"testing"
)

func TestParseCanvasFontShorthand(t *testing.T) {
	cases := []struct {
		font   string
		size   float64
		family string
		bold   bool
		italic bool
		mono   bool
	}{
		{"", 10, "", false, false, false},
		{"36px sans-serif", 36, "sans-serif", false, false, false},
		{"bold 36px sans-serif", 36, "sans-serif", true, false, false},
		{"italic 12pt Arial, Helvetica", 16, "arial", false, true, false},
		{"700 20px monospace", 20, "monospace", true, false, true},
		{"10px 'Times New Roman'", 10, "times new roman", false, false, false},
		{"oblique 300 12px Courier New", 12, "courier new", false, true, true},
	}
	for _, tc := range cases {
		spec := parseCanvasFont(tc.font)
		if spec.size != tc.size || spec.family != tc.family || spec.bold != tc.bold || spec.italic != tc.italic || spec.mono != tc.mono {
			t.Errorf("parseCanvasFont(%q) = size %v family %q bold %v italic %v mono %v, want size %v family %q bold %v italic %v mono %v",
				tc.font, spec.size, spec.family, spec.bold, spec.italic, spec.mono,
				tc.size, tc.family, tc.bold, tc.italic, tc.mono)
		}
	}
}

func TestCanvasSystemFontFileName(t *testing.T) {
	cases := []struct {
		family string
		bold   bool
		italic bool
		want   string
	}{
		{"Arial", false, false, "Arial.ttf"},
		{"Arial", true, false, "Arial Bold.ttf"},
		{"Arial", false, true, "Arial Italic.ttf"},
		{"Arial", true, true, "Arial Bold Italic.ttf"},
		{"Times New Roman", true, false, "Times New Roman Bold.ttf"},
	}
	for _, tc := range cases {
		if got := canvasSystemFontFileName(tc.family, tc.bold, tc.italic); got != tc.want {
			t.Errorf("canvasSystemFontFileName(%q, %v, %v) = %q, want %q", tc.family, tc.bold, tc.italic, got, tc.want)
		}
	}
}

func TestCanvasTextSpaceNormalizesASCIIWhitespace(t *testing.T) {
	for _, r := range []rune{'\t', '\n', '\r', '\f'} {
		if got := canvasTextSpace(r); got != ' ' {
			t.Errorf("canvasTextSpace(%q) = %q, want space", r, got)
		}
	}
	for _, r := range []rune{'A', ' ', 'é'} {
		if got := canvasTextSpace(r); got != r {
			t.Errorf("canvasTextSpace(%q) = %q, want unchanged", r, got)
		}
	}
}

type canvasTextInk struct {
	minX, minY, maxX, maxY int
	count                  int
}

func renderCanvasText(t *testing.T, fontString, text string, x, y, maxWidth float64, align, baseline string, stroke bool, lineWidth float64) []byte {
	t.Helper()
	const width, height = 240, 120
	pixels := make([]byte, width*height*4)
	canvasDrawTextPixels(pixels, width, height, []float64{0, 0, 0, 255}, 1, []float64{1, 0, 0, 1, 0, 0}, fontString, text, x, y, maxWidth, align, baseline, stroke, lineWidth, nil, nil)
	return pixels
}

func canvasTextInkBounds(pixels []byte) canvasTextInk {
	const width, height = 240, 120
	ink := canvasTextInk{minX: -1, minY: -1}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if pixels[(y*width+x)*4+3] == 0 {
				continue
			}
			if ink.minX < 0 || x < ink.minX {
				ink.minX = x
			}
			if ink.minY < 0 || y < ink.minY {
				ink.minY = y
			}
			if x > ink.maxX {
				ink.maxX = x
			}
			if y > ink.maxY {
				ink.maxY = y
			}
			ink.count++
		}
	}
	return ink
}

func TestCanvasFillTextAlignmentAndBaseline(t *testing.T) {
	const text = "Align"
	start := canvasTextInkBounds(renderCanvasText(t, "24px sans-serif", text, 100, 60, 0, "start", "alphabetic", false, 1))
	if start.count == 0 {
		t.Fatal("start-aligned text drew no ink")
	}
	if start.minX < 100 || start.minX > 103 {
		t.Errorf("start ink min x = %d, want at the anchor 100", start.minX)
	}
	center := canvasTextInkBounds(renderCanvasText(t, "24px sans-serif", text, 100, 60, 0, "center", "alphabetic", false, 1))
	if center.count == 0 {
		t.Fatal("center-aligned text drew no ink")
	}
	centerMid := float64(center.minX+center.maxX) / 2
	if centerMid < 97 || centerMid > 103 {
		t.Errorf("center ink midpoint = %v, want near the anchor 100", centerMid)
	}
	end := canvasTextInkBounds(renderCanvasText(t, "24px sans-serif", text, 100, 60, 0, "right", "alphabetic", false, 1))
	if end.count == 0 {
		t.Fatal("right-aligned text drew no ink")
	}
	if end.maxX < 97 || end.maxX > 100 {
		t.Errorf("right ink max x = %d, want at the anchor 100", end.maxX)
	}
	alphabetic := canvasTextInkBounds(renderCanvasText(t, "24px sans-serif", text, 20, 60, 0, "start", "alphabetic", false, 1))
	top := canvasTextInkBounds(renderCanvasText(t, "24px sans-serif", text, 20, 60, 0, "start", "top", false, 1))
	middle := canvasTextInkBounds(renderCanvasText(t, "24px sans-serif", text, 20, 60, 0, "start", "middle", false, 1))
	bottom := canvasTextInkBounds(renderCanvasText(t, "24px sans-serif", text, 20, 60, 0, "start", "bottom", false, 1))
	if top.minY < 60 || top.minY <= alphabetic.minY {
		t.Errorf("top baseline ink = %d..%d, want starting at the anchor 60 and below the alphabetic ink %d..%d", top.minY, top.maxY, alphabetic.minY, alphabetic.maxY)
	}
	if middle.minY <= alphabetic.minY || middle.minY >= top.minY || middle.maxY <= alphabetic.maxY || middle.maxY >= top.maxY {
		t.Errorf("middle baseline ink = %d..%d, want between alphabetic %d..%d and top %d..%d", middle.minY, middle.maxY, alphabetic.minY, alphabetic.maxY, top.minY, top.maxY)
	}
	if bottom.maxY > 60 || bottom.minY >= alphabetic.minY {
		t.Errorf("bottom baseline ink = %d..%d, want ending at the anchor 60 and above the alphabetic ink %d..%d", bottom.minY, bottom.maxY, alphabetic.minY, alphabetic.maxY)
	}
}

func TestCanvasFillTextWhitespaceNormalization(t *testing.T) {
	for _, whitespace := range []string{"\n", "\r", "\t", "\f"} {
		normalized := renderCanvasText(t, "24px sans-serif", "A"+whitespace+"B", 10, 60, 0, "start", "alphabetic", false, 1)
		spaced := renderCanvasText(t, "24px sans-serif", "A B", 10, 60, 0, "start", "alphabetic", false, 1)
		if !bytes.Equal(normalized, spaced) {
			t.Errorf("text with %q differs from a space", whitespace)
		}
	}
}

func TestCanvasFillTextMaxWidthCompresses(t *testing.T) {
	full := canvasTextInkBounds(renderCanvasText(t, "24px sans-serif", "WWWWWWWW", 10, 60, 0, "start", "alphabetic", false, 1))
	compressed := canvasTextInkBounds(renderCanvasText(t, "24px sans-serif", "WWWWWWWW", 10, 60, 60, "start", "alphabetic", false, 1))
	if full.count == 0 || compressed.count == 0 {
		t.Fatal("maxWidth text drew no ink")
	}
	if width := compressed.maxX - compressed.minX; width > 62 {
		t.Errorf("maxWidth ink width = %d, want at most the 60px limit", width)
	}
	if compressed.maxX >= full.maxX {
		t.Errorf("maxWidth ink max x = %d, want left of the uncompressed %d", compressed.maxX, full.maxX)
	}
}

func TestCanvasStrokeTextDrawsOutline(t *testing.T) {
	filled := canvasTextInkBounds(renderCanvasText(t, "32px sans-serif", "OO", 10, 60, 0, "start", "alphabetic", false, 1))
	thin := canvasTextInkBounds(renderCanvasText(t, "32px sans-serif", "OO", 10, 60, 0, "start", "alphabetic", true, 1))
	thick := canvasTextInkBounds(renderCanvasText(t, "32px sans-serif", "OO", 10, 60, 0, "start", "alphabetic", true, 4))
	if thin.count == 0 || thick.count == 0 {
		t.Fatal("strokeText drew no ink")
	}
	if thin.minX > filled.minX+1 || thin.maxX < filled.maxX-1 {
		t.Errorf("strokeText ink x = %d..%d, want spanning the filled ink %d..%d", thin.minX, thin.maxX, filled.minX, filled.maxX)
	}
	if thick.count <= thin.count {
		t.Errorf("strokeText ink = %d at lineWidth 4, want more than %d at lineWidth 1", thick.count, thin.count)
	}
}

func TestCanvasBoldFontDiffersFromRegular(t *testing.T) {
	regular := canvasTextInkBounds(renderCanvasText(t, "32px sans-serif", "HELLO", 10, 60, 0, "start", "alphabetic", false, 1))
	bold := canvasTextInkBounds(renderCanvasText(t, "bold 32px sans-serif", "HELLO", 10, 60, 0, "start", "alphabetic", false, 1))
	if regular.count == 0 || bold.count == 0 {
		t.Fatal("text drew no ink")
	}
	if bold.maxX <= regular.maxX {
		t.Errorf("bold ink max x = %d, want wider than regular %d", bold.maxX, regular.maxX)
	}
}
