package paint_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/paint"
)

func TestRootScrollDoesNotDoubleShiftOrDetachText(t *testing.T) {
	const html = `<!doctype html><html><body style="margin:0;width:2000px;height:2000px">
		<div id="card" style="margin-top:40px;margin-left:30px;width:200px;height:60px;background:rgb(10,120,200);color:rgb(255,255,255)">Hello</div>
	</body></html>`

	rt, err := js.New(js.Options{})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	sess, err := engine.NewSession(html, nil, 800, engine.WithViewportH(600), engine.WithJS(rt))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	before := sess.Paint(1)
	beforeBounds := before.Bounds()
	beforeFill, beforeText := findCardRectAndGlyph(t, before, frame.RGB(10, 120, 200))

	sess.SyncViewportScroll(120, 340)

	after := sess.Paint(1)
	afterBounds := after.Bounds()
	afterFill, afterText := findCardRectAndGlyph(t, after, frame.RGB(10, 120, 200))

	if afterBounds != beforeBounds {
		t.Errorf("root scroll mutated display-list bounds: before=%v after=%v", beforeBounds, afterBounds)
	}
	if afterFill != beforeFill {
		t.Errorf("root scroll shifted fill rect in display list: before=%v after=%v", beforeFill, afterFill)
	}
	if afterText != beforeText {
		t.Errorf("root scroll shifted text glyph in display list: before=%v after=%v", beforeText, afterText)
	}
}

func TestElementScrollContainerShiftsTextWithBox(t *testing.T) {
	const html = `<!doctype html><html><body style="margin:0">
		<div id="box" style="width:200px;height:100px;overflow:scroll">
			<div style="width:600px;height:400px;padding-top:40px;padding-left:20px">
				<div style="width:120px;height:30px;background:rgb(200,40,40);color:rgb(0,0,0)">ScrolledText</div>
			</div>
		</div>
	</body></html>`

	rt, err := js.New(js.Options{})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	sess, err := engine.NewSession(html, nil, 800, engine.WithViewportH(600), engine.WithJS(rt))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	before := sess.Paint(1)
	beforeFill, beforeText := findCardRectAndGlyph(t, before, frame.RGB(200, 40, 40))

	if _, err := sess.EvaluateJS(`var b = document.getElementById('box'); b.scrollLeft = 25; b.scrollTop = 50;`); err != nil {
		t.Fatalf("scroll inner box: %v", err)
	}

	after := sess.Paint(1)
	afterFill, afterText := findCardRectAndGlyph(t, after, frame.RGB(200, 40, 40))

	if dx, dy := afterFill.X0-beforeFill.X0, afterFill.Y0-beforeFill.Y0; dx != -25 || dy != -50 {
		t.Errorf("fill delta = (%d,%d), want (-25,-50)", dx, dy)
	}
	if dx, dy := afterText.X-beforeText.X, afterText.Y-beforeText.Y; dx != -25 || dy != -50 {
		t.Errorf("text glyph delta = (%d,%d), want (-25,-50) to stay aligned with box", dx, dy)
	}
}

func findCardRectAndGlyph(t *testing.T, list *paint.List, bg frame.Color) (frame.Rect, frame.Point) {
	t.Helper()
	var fill frame.Rect
	var hasFill bool
	var glyph frame.Point
	var hasGlyph bool
	for _, cmd := range list.All() {
		if cmd.Kind == paint.CmdFill && cmd.Color == bg && !hasFill {
			fill = cmd.Rect
			hasFill = true
		}
		if hasFill && cmd.Kind == paint.CmdText && len(cmd.Text.Glyphs) > 0 && !hasGlyph {
			g := cmd.Text.Glyphs[0]
			glyph = frame.Point{X: g.X, Y: g.Y}
			hasGlyph = true
		}
	}
	if !hasFill {
		t.Fatalf("fill command with color %v not found", bg)
	}
	if !hasGlyph {
		t.Fatalf("text glyph command not found")
	}
	return fill, glyph
}

func TestPositionFixedStaysPinnedToViewportScroll(t *testing.T) {
	const html = `<!doctype html><html><body style="margin:0;width:2000px;height:2000px">
		<div style="position:fixed;top:10px;left:20px;width:160px;height:40px;background:rgb(15,150,60);color:rgb(255,255,255)">FixedBar</div>
		<div style="margin-top:100px;width:160px;height:40px;background:rgb(80,80,80)">NormalBox</div>
	</body></html>`

	rt, err := js.New(js.Options{})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	sess, err := engine.NewSession(html, nil, 800, engine.WithViewportH(600), engine.WithJS(rt))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	if !sess.HasViewportDependentPositioning() {
		t.Fatal("expected HasViewportDependentPositioning() == true for position:fixed")
	}

	before := sess.Paint(1)
	beforeFixedFill, beforeFixedText := findCardRectAndGlyph(t, before, frame.RGB(15, 150, 60))

	sess.SyncViewportScroll(50, 300)

	after := sess.Paint(1)
	afterFixedFill, afterFixedText := findCardRectAndGlyph(t, after, frame.RGB(15, 150, 60))

	if dx, dy := afterFixedFill.X0-beforeFixedFill.X0, afterFixedFill.Y0-beforeFixedFill.Y0; dx != 50 || dy != 300 {
		t.Errorf("fixed fill delta = (%d,%d), want (50,300)", dx, dy)
	}
	if dx, dy := afterFixedText.X-beforeFixedText.X, afterFixedText.Y-beforeFixedText.Y; dx != 50 || dy != 300 {
		t.Errorf("fixed text delta = (%d,%d), want (50,300)", dx, dy)
	}
}
