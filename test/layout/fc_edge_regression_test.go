package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/layout"
)

func wordWithText(arena *layout.Arena, text string) *layout.Object {
	for i := range arena.Objects {
		obj := &arena.Objects[i]
		if obj.Node != nil && obj.Node.Text() && obj.Node.DataContent == text {
			return obj
		}
	}
	return nil
}

func TestInlineElementEdgesSeparateAdjacentInlineBoxes(t *testing.T) {
	arena := session(t, `<html><body style="margin:0"><p style="margin:0;font-size:16px"><b id="b" style="margin-right:5px">A</b><span id="s">B</span></p></body></html>`, 800)
	a := wordWithText(arena, "A")
	b := wordWithText(arena, "B")
	if a == nil || b == nil {
		t.Fatal("missing inline words")
	}
	if gap := b.X - (a.X + a.W); !almostEqual(gap, 5) {
		t.Errorf("gap between inline boxes = %v, want 5", gap)
	}
}

func TestInlineFlexSharesOneLineWithSiblings(t *testing.T) {
	arena := session(t, `<html><body style="margin:0"><ol style="margin:0;padding:0"><li style="display:inline-flex;height:24px">A</li><li style="display:inline-flex;height:24px">B</li><li style="display:inline-flex;height:24px">C</li></ol></body></html>`, 800)
	ol := findByTag(arena, "ol")
	items := findAllByTag(arena, "li")
	if ol == nil || len(items) != 3 {
		t.Fatalf("missing list: ol=%v items=%d", ol, len(items))
	}
	if !almostEqual(ol.H, 24) {
		t.Errorf("ol.H = %v, want 24 (one line)", ol.H)
	}
	for _, item := range items[1:] {
		if !almostEqual(item.Y, items[0].Y) {
			t.Errorf("inline-flex item Y = %v, want %v", item.Y, items[0].Y)
		}
	}
}

func TestFlexItemPercentHeightUsesContainerHeight(t *testing.T) {
	arena := sessionH(t, `<html><body style="margin:0"><div style="display:flex;height:56px;align-items:center"><div id="c" style="height:100%;width:100px"></div></div></body></html>`, 800, 600)
	c := findByID(arena, "c")
	if c == nil {
		t.Fatal("missing flex item")
	}
	if !almostEqual(c.H, 56) {
		t.Errorf("flex item H = %v, want 56", c.H)
	}
}

func TestFlexGrowFillsAutoWidthFormControl(t *testing.T) {
	arena := session(t, `<html><body style="margin:0"><div style="display:flex;width:328px"><form style="display:flex;flex-grow:1"><input style="flex:1"><button style="width:40px">x</button></form></div></body></html>`, 800)
	input := findByTag(arena, "input")
	form := findByTag(arena, "form")
	button := findByTag(arena, "button")
	if input == nil || form == nil || button == nil {
		t.Fatal("missing flex items")
	}
	used := input.W + input.PaddingLeft + input.PaddingRight + input.BorderLeft + input.BorderRight
	buttonUsed := button.W + button.PaddingLeft + button.PaddingRight + button.BorderLeft + button.BorderRight
	if want := form.W - buttonUsed; !almostEqual(used, want) {
		t.Errorf("grown input outer width = %v, want %v", used, want)
	}
}

func TestGridMinmaxAutoStretchesToFill(t *testing.T) {
	arena := session(t, `<html><body style="margin:0"><div style="display:grid;width:400px;grid-template-columns:100px minmax(0,auto)"><div>a</div><div id="g2">b</div></div></body></html>`, 800)
	g2 := findByID(arena, "g2")
	if g2 == nil {
		t.Fatal("missing grid item")
	}
	if !almostEqual(g2.X, 100) || !almostEqual(g2.W, 300) {
		t.Errorf("grid item = (X %v, W %v), want (100, 300)", g2.X, g2.W)
	}
}

func TestGridContentTrackShrinksToAvailableWidth(t *testing.T) {
	arena := session(t, `<html><body style="margin:0"><div style="display:grid;width:200px;grid-template-columns:50px minmax(0,auto)"><div>a</div><div id="g2"><span style="white-space:nowrap">ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789</span></div></div></body></html>`, 800)
	g2 := findByID(arena, "g2")
	if g2 == nil {
		t.Fatal("missing grid item")
	}
	if !almostEqual(g2.W, 150) {
		t.Errorf("grid item W = %v, want 150", g2.W)
	}
}

func TestFlexInputGrowsBesideBlockLevelButton(t *testing.T) {
	arena := session(t, `<html><body style="margin:0"><form id="f" style="display:flex;width:300px"><input id="q" style="flex:1"><input name="m" hidden><button id="b" style="display:flex;width:40px">x</button></form></body></html>`, 800)
	f := findByID(arena, "f")
	q := findByID(arena, "q")
	b := findByID(arena, "b")
	if f == nil || q == nil || b == nil {
		t.Fatal("missing flex items")
	}
	qOuter := q.W + q.PaddingLeft + q.PaddingRight + q.BorderLeft + q.BorderRight
	bOuter := b.W + b.PaddingLeft + b.PaddingRight + b.BorderLeft + b.BorderRight
	if !almostEqual(qOuter+bOuter, f.W) {
		t.Errorf("input outer %v + button outer %v = %v, want form width %v", qOuter, bOuter, qOuter+bOuter, f.W)
	}
}
