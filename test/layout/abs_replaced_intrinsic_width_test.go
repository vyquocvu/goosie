package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
	"github.com/vyquocvu/goosie/test/domtest"
)

func TestAbsoluteReplacedUsesIntrinsicWidth(t *testing.T) {
	doc := domtest.Parse(`<!doctype html><html><head><style>
html, body { margin: 0; }
.hero { position: relative; width: 800px; height: 400px; }
.tile-image-wrapper { position: absolute; bottom: 0; width: 100%; height: 400px; }
.tile-image-wrapper picture { display: block; width: 100%; height: 100%; }
.tile-image-wrapper img { position: absolute; bottom: 0; width: auto; height: 100%; }
</style></head><body>
<section class="hero"><div class="tile-image-wrapper"><picture><img id="hero"></picture></div></section>
</body></html>`)
	var sheets []*css.Stylesheet
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		if n.Element() && n.Data == "style" {
			sheets = append(sheets, css.ParseForViewport(n.TextContent(), 800))
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(&doc.Node)
	arena := layout.Build(doc, style.Resolve(doc, sheets, nil), nil)
	arena.NaturalSizes = map[dom.NodeID]layout.NaturalSize{
		doc.ElementByID("hero").ID: {W: 1200, H: 400},
	}
	layout.Block(arena, layout.ObjectID(1), 800, 400)
	layout.Inline(arena, layout.ObjectID(1))
	layout.Positioning(arena, layout.ObjectID(1), 800, 400)

	picture := findByTag(arena, "picture")
	if picture == nil {
		t.Fatal("picture not found")
	}
	if !almostEqual(picture.W, 800) || !almostEqual(picture.H, 400) {
		t.Errorf("picture = %gx%g, want 800x400", picture.W, picture.H)
	}
	img := findByID(arena, "hero")
	if img == nil {
		t.Fatal("img not found")
	}
	if !almostEqual(img.W, 1200) || !almostEqual(img.H, 400) {
		t.Errorf("img = %gx%g, want 1200x400 (intrinsic width from the 400px height)", img.W, img.H)
	}
}
