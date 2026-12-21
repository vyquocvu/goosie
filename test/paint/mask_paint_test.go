package paint_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/raster"
)

func renderMaskBox(t *testing.T, divStyle string) *frame.Bitmap {
	t.Helper()
	html := `<!doctype html><html><body style="margin:0"><div style="width:100px;height:100px;background:rgb(200,0,0);` + divStyle + `"></div></body></html>`
	fonts, err := raster.NewFonts()
	if err != nil {
		t.Fatalf("NewFonts: %v", err)
	}
	sess, err := engine.NewSession(html, nil, 200, engine.WithMetrics(fonts), engine.WithViewportH(200))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()
	dl, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatalf("PaintChecked: %v", err)
	}
	bm := frame.NewBitmap(100, 100)
	if err := raster.RasterizeTile(dl.Build(1).Publish(), frame.Rect4(0, 0, 100, 100), bm,
		fonts, raster.NewGlyphAtlas(1<<20, fonts), frame.RGB(255, 255, 255)); err != nil {
		t.Fatalf("RasterizeTile: %v", err)
	}
	return bm
}

func TestMaskImageLinearAndRadialGradientsAndSizePositionRepeat(t *testing.T) {
	lin := renderMaskBox(t, `mask-image:linear-gradient(to right, rgba(0,0,0,1), rgba(0,0,0,0))`)
	left := lin.At(2, 50)
	right := lin.At(97, 50)
	if left.G() > 40 || right.G() < 210 {
		t.Fatalf("linear gradient mask did not fade left->right: left=%v right=%v", ibColorName(left), ibColorName(right))
	}

	rad := renderMaskBox(t, `mask-image:radial-gradient(circle, rgba(0,0,0,1) 0%, rgba(0,0,0,0) 100%)`)
	center := rad.At(50, 50)
	corner := rad.At(2, 2)
	if center.G() > 40 || corner.G() < 210 {
		t.Fatalf("radial gradient mask did not fade center->corner: center=%v corner=%v", ibColorName(center), ibColorName(corner))
	}

	pos := renderMaskBox(t, `mask-image:linear-gradient(rgba(0,0,0,1), rgba(0,0,0,1));mask-size:40px 40px;mask-position:right bottom;mask-repeat:no-repeat`)
	outside := pos.At(10, 10)
	inside := pos.At(80, 80)
	if outside != frame.RGB(255, 255, 255) {
		t.Fatalf("pixel outside no-repeat mask tile = %v, want white (255,255,255)", ibColorName(outside))
	}
	if inside != frame.RGB(200, 0, 0) {
		t.Fatalf("pixel inside right-bottom 40x40 mask tile = %v, want red (200,0,0)", ibColorName(inside))
	}
}
