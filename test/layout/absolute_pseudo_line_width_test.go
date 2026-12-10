package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func inlineTextRight(a *layout.Arena, id layout.ObjectID) float32 {
	obj := a.Get(id)
	right := float32(0)
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style != nil && k.Style.Display == style.DisplayNone {
			continue
		}
		if k.Node != nil && k.Node.Text() {
			if r := k.X + k.W; r > right {
				right = r
			}
			continue
		}
		if r := inlineTextRight(a, kid); r > right {
			right = r
		}
	}
	return right
}

func absolutePseudoArena(t *testing.T, html string) (*layout.Arena, layout.ObjectID) {
	t.Helper()
	arena, _ := sessionWithSheets(t, html, 1280)
	layout.Inline(arena, layout.ObjectID(1))
	layout.Positioning(arena, layout.ObjectID(1), 1280, 720)
	heading := findByID(arena, "heading")
	if heading == nil {
		t.Fatal("heading not found")
	}
	return arena, objectIDOf(arena, heading)
}

func TestAbsolutePseudoTextDoesNotWidenTheLine(t *testing.T) {
	baseArena, baseHeading := absolutePseudoArena(t, `<html><head><style>
body { margin: 20px; font-size: 24px; line-height: 1.25; }
h3 { margin: 0; font-size: 24px; }
</style></head><body><h3 id="heading">Function properties</h3></body></html>`)
	baseRight := inlineTextRight(baseArena, baseHeading)

	arena, headingID := absolutePseudoArena(t, `<html><head><style>
body { margin: 20px; font-size: 24px; line-height: 1.25; }
h3 { margin: 0; font-size: 24px; }
.heading-anchor::before { content: "##"; font-size: .75em; position: absolute; }
</style></head><body>
<h3 id="heading"><a class="heading-anchor" href="#heading">Function properties</a></h3>
</body></html>`)
	heading := arena.Get(headingID)
	if right := inlineTextRight(arena, headingID); right != baseRight {
		t.Errorf("line right = %v, want %v unaffected by the absolute pseudo", right, baseRight)
	}
	anchor := findByTag(arena, "a")
	if anchor == nil {
		t.Fatal("anchor not found")
	}
	anchorID := objectIDOf(arena, anchor)
	pseudo := (*layout.Object)(nil)
	for i := range arena.Objects {
		o := &arena.Objects[i]
		if o.Style != nil && o.Style.Position == style.PositionAbsolute && o.Parent == anchorID {
			pseudo = o
			break
		}
	}
	if pseudo == nil {
		t.Fatal("absolute pseudo box not found")
	}
	if pseudo.X != heading.X {
		t.Errorf("absolute pseudo X = %v, want the line start %v", pseudo.X, heading.X)
	}
	text := (*layout.Object)(nil)
	for i := range arena.Objects {
		o := &arena.Objects[i]
		if o.Node != nil && o.Node.Text() && o.Node.DataContent == "Function" {
			text = o
			break
		}
	}
	if text == nil {
		t.Fatal("first text word not found")
	}
	if text.X != heading.X {
		t.Errorf("first text word X = %v, want the line start %v", text.X, heading.X)
	}
}

func objectIDOf(a *layout.Arena, target *layout.Object) layout.ObjectID {
	for i := range a.Objects {
		if &a.Objects[i] == target {
			return layout.ObjectID(i)
		}
	}
	return 0
}
