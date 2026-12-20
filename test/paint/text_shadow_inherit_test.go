package paint_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
)

func tsCount(with, without *frame.Bitmap, x0, y0, x1, y1 int) (green, red, blue, other int) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			a, b := with.At(x, y), without.At(x, y)
			d := tsAbs(int(a.R())-int(b.R())) + tsAbs(int(a.G())-int(b.G())) + tsAbs(int(a.B())-int(b.B()))
			if d <= 24 {
				continue
			}
			switch {
			case int(a.G())-max(int(a.R()), int(a.B())) > 20:
				green++
			case int(a.R())-max(int(a.G()), int(a.B())) > 20:
				red++
			case int(a.B())-max(int(a.R()), int(a.G())) > 20:
				blue++
			default:
				other++
			}
		}
	}
	return
}

func tsAbs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// qc:BR-278
func TestInheritedTextShadowPaintsChildGlyphs(t *testing.T) {
	const withTS = `.box{width:300px;height:60px;margin:20px;text-shadow:2px 2px 0 rgb(0,0,255)}`
	const without = `.box{width:300px;height:60px;margin:20px}`
	const body = `<div class="box">one two<span>three four five</span>six seven eight</div>`

	w, o := apRaster(t, withTS, body), apRaster(t, without, body)

	_, _, blueInSpan, _ := tsCount(w, o, 71, 20, 162, 38)
	totalBlue := 0
	for y := 0; y < 120; y++ {
		for x := 0; x < 340; x++ {
			c := w.At(x, y)
			if int(c.B())-int(c.R()) > 20 {
				totalBlue++
			}
		}
	}
	t.Logf("goosie: %d changed-blue px inside the span rect, %d blue px in the frame (Chromium 468 and 1,093)", blueInSpan, totalBlue)

	if blueInSpan < 300 {
		t.Errorf("%d changed blue-tinted px inside the span's rect (71,20)-(162,38), want >=300: Chromium measured 468 there and Goosie measured 0 before text-shadow inherited, so the child's glyphs are still losing the ancestor's layer", blueInSpan)
	}
	for y := 20; y < 38; y++ {
		for x := 71; x < 162; x++ {
			if c := o.At(x, y); int(c.B())-int(c.R()) > 20 {
				t.Fatalf("pixel (%d,%d) of the no-declaration control is blue-tinted %v: the count above would not be measuring the inherited declaration", x, y, ibColorName(c))
			}
		}
	}
	if totalBlue < 900 {
		t.Errorf("%d blue px in the frame, want >=900 (Chromium 1,093): the declaring element's own runs must keep painting", totalBlue)
	}
}

// qc:BR-278
func TestInheritedTextShadowResolvesCurrentColorPerUsingElement(t *testing.T) {
	const withTS = `.cc{width:300px;margin:20px;color:rgb(0,150,0);text-shadow:4px 4px}.rr{color:rgb(200,0,0)}`
	const without = `.cc{width:300px;margin:20px;color:rgb(0,150,0)}.rr{color:rgb(200,0,0)}`
	const body = `<div class="cc">green run text <span class="rr">red child text here</span> tail green</div>`

	w, o := apRaster(t, withTS, body), apRaster(t, without, body)

	spanGreen, spanRed, _, spanOther := tsCount(w, o, 117, 24, 233, 42)
	headGreen, headRed, _, _ := tsCount(w, o, 24, 24, 117, 42)
	t.Logf("goosie: span rect green=%d red=%d other=%d; parent run green=%d red=%d (Chromium 0/544/45 and 419/1)", spanGreen, spanRed, spanOther, headGreen, headRed)

	if spanRed < 300 {
		t.Errorf("%d changed red-tinted px inside the shifted span rect (117,24)-(233,42), want >=300: Chromium measured 544, and an inherited layer that never reached the child measures 0 there", spanRed)
	}
	if spanRed <= spanGreen {
		t.Errorf("span rect ink is green %d vs red %d: the inherited currentcolor layer must resolve against the USING element's colour (rgb(200,0,0) in Chromium), not the declaring element's rgb(0,150,0)", spanGreen, spanRed)
	}
	if headGreen < 200 {
		t.Errorf("%d changed green-tinted px on the parent's own first run, want >=200 (Chromium 419): the declaring element keeps its own colour", headGreen)
	}
	if headRed > headGreen/4 {
		t.Errorf("parent run ink reads green %d / red %d: the parent has no red declaration, so its shadow must not pick the child's colour up", headGreen, headRed)
	}
}

func TestTextShadowFirstLayerPaintsOnTop(t *testing.T) {
	const box = `.box{width:300px;height:60px;margin:20px}`
	const body = `<div class="box">Hamburge</div>`
	control := apRaster(t, box, body)

	redFirst := apRaster(t, box+`.box{text-shadow:4px 4px 0 rgb(255,0,0), 4px 4px 0 rgb(0,0,255)}`, body)
	_, red, blue, _ := tsCount(redFirst, control, 0, 0, 340, 120)
	t.Logf("red declared first: red=%d blue=%d", red, blue)
	if red == 0 {
		t.Fatalf("the first layer painted no red ink at all")
	}
	if blue > red/8 {
		t.Errorf("red declared first leaves red=%d blue=%d: the LAST layer is on top, but css-text-decor-3 puts the FIRST shadow on top (Chromium paints the first layer over the second)", red, blue)
	}

	blueFirst := apRaster(t, box+`.box{text-shadow:4px 4px 0 rgb(0,0,255), 4px 4px 0 rgb(255,0,0)}`, body)
	_, red, blue, _ = tsCount(blueFirst, control, 0, 0, 340, 120)
	t.Logf("blue declared first: red=%d blue=%d", red, blue)
	if blue == 0 {
		t.Fatalf("the first layer painted no blue ink at all")
	}
	if red > blue/8 {
		t.Errorf("blue declared first leaves red=%d blue=%d: the declaration order must decide the stack", red, blue)
	}
}

func TestTextShadowCoversDecorationInShadowColor(t *testing.T) {
	const deco = `.box{width:300px;height:80px;margin:20px;font-size:40px;text-decoration:underline;text-decoration-color:rgb(0,0,255);text-underline-offset:30px}`
	const body = `<div class="box">IIIIIIIIII</div>`
	control := apRaster(t, deco, body)

	underlineBottom, underlineLeft, underlineRight := 0, 340, 0
	for y := 0; y < 120; y++ {
		for x := 0; x < 340; x++ {
			c := control.At(x, y)
			if int(c.B())-max(int(c.R()), int(c.G())) > 40 {
				underlineBottom = y
				underlineLeft = min(underlineLeft, x)
				underlineRight = max(underlineRight, x)
			}
		}
	}
	if underlineBottom == 0 || underlineRight <= underlineLeft {
		t.Fatalf("control render has no blue underline to shadow")
	}

	shadowed := apRaster(t, deco+`.box{text-shadow:8px 8px 0 rgb(255,0,0)}`, body)
	width := underlineRight - underlineLeft + 1
	barRow, barWidth := 0, 0
	for y := underlineBottom + 1; y < 120; y++ {
		n := 0
		for x := underlineLeft; x <= underlineRight; x++ {
			c := shadowed.At(x, y)
			if int(c.R())-max(int(c.G()), int(c.B())) > 40 {
				n++
			}
		}
		if n > barWidth {
			barRow, barWidth = y, n
		}
	}
	_, _, blue, _ := tsCount(shadowed, control, 0, underlineBottom+1, 340, 120)
	t.Logf("underline x=%d..%d bottom=%d; widest red row below it: y=%d %d/%d px; blue below=%d",
		underlineLeft, underlineRight, underlineBottom, barRow, barWidth, width, blue)
	if barWidth < width*3/4 {
		t.Errorf("widest red row below the underline is %d/%d px at y=%d: text-shadow does not shadow the text decoration, while Chromium paints a shifted copy of it", barWidth, width, barRow)
	}
	if blue > 0 {
		t.Errorf("%d blue px below the underline: the decoration's shadow keeps text-decoration-color instead of the shadow colour", blue)
	}
}

func TestTextShadowBlurSpreadsTheCopies(t *testing.T) {
	const box = `.box{width:300px;height:60px;margin:20px;font-size:24px}`
	const body = `<div class="box">Hamburge</div>`
	control := apRaster(t, box, body)
	sharp := apRaster(t, box+`.box{text-shadow:4px 4px 0 rgb(0,0,255)}`, body)
	blurred := apRaster(t, box+`.box{text-shadow:4px 4px 8px rgb(0,0,255)}`, body)

	sharpPx := apChanged(control, sharp)
	blurPx := apChanged(control, blurred)
	t.Logf("changed px: sharp=%d blurred=%d", len(sharpPx), len(blurPx))
	if len(blurPx) <= len(sharpPx) {
		t.Fatalf("a blurred shadow changed %d px, the sharp copy of the same offset changed %d: the blur radius never reached paint", len(blurPx), len(sharpPx))
	}
	tail := 0
	for p := range blurPx {
		if _, ok := sharpPx[p]; ok {
			continue
		}
		near := false
		for q := range sharpPx {
			if tsAbs(p[0]-q[0]) <= 2 && tsAbs(p[1]-q[1]) <= 2 {
				near = true
				break
			}
		}
		if !near {
			tail++
		}
	}
	t.Logf("blur-only px at least 2px away from the sharp copy: %d", tail)
	if tail < 100 {
		t.Errorf("%d blur-only px, want >=100: the shadow must have a soft tail outside the hard copy", tail)
	}
}

func TestTextShadowGlowWithoutOffsetStaysVisible(t *testing.T) {
	const box = `.box{width:300px;height:60px;margin:20px;font-size:24px}`
	const body = `<div class="box">Hamburge</div>`
	control := apRaster(t, box, body)
	hard := apRaster(t, box+`.box{text-shadow:0 0 0 rgb(0,0,255)}`, body)
	glow := apRaster(t, box+`.box{text-shadow:0 0 8px rgb(0,0,255)}`, body)

	hardPx := apChanged(control, hard)
	glowPx := apChanged(control, glow)
	t.Logf("changed px: zero-offset hard=%d glow=%d", len(hardPx), len(glowPx))
	if len(glowPx) < len(hardPx)+200 {
		t.Errorf("a 0 0 8px glow changed %d px against %d for its hard copy: the glow must escape from under its own text", len(glowPx), len(hardPx))
	}
}
