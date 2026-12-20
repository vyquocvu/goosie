package style_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
	"github.com/vyquocvu/goosie/test/domtest"
)

func resolveFixture(t *testing.T, html string) (map[dom.NodeID]*style.ComputedStyle, *dom.Document) {
	t.Helper()
	doc := domtest.Parse(html)
	styles := style.ResolveViewport(doc, nil, style.Viewport{W: 800, H: 600}, nil)
	return styles, doc
}

func slottedStyleByID(t *testing.T, styles map[dom.NodeID]*style.ComputedStyle, doc *dom.Document, id string) *style.ComputedStyle {
	t.Helper()
	n := findDescendantByID(&doc.Node, id)
	if n == nil {
		t.Fatalf("no node with id %q", id)
	}
	cs := styles[n.ID]
	if cs == nil {
		t.Fatalf("no computed style for #%s", id)
	}
	return cs
}

func wantRGB(t *testing.T, id, prop string, got [3]uint8, want [3]uint8) {
	t.Helper()
	if got != want {
		t.Errorf("#%s %s = rgb(%d, %d, %d), want rgb(%d, %d, %d)", id, prop, got[0], got[1], got[2], want[0], want[1], want[2])
	}
}

func rgbOf(r, g, b uint8) [3]uint8 { return [3]uint8{r, g, b} }

func TestSlottedMatchesAssignedLightChildren(t *testing.T) {
	styles, doc := resolveFixture(t, `<!DOCTYPE html>
<html><head><style>
  ::slotted(span) { color: rgb(200, 0, 0); }
</style></head><body>
<my-card id="host">
  <template shadowrootmode="open">
    <style>
      ::slotted(span) { color: rgb(0, 0, 255); }
      ::slotted(.a) { color: rgb(255, 0, 0); }
      ::slotted(div) { color: rgb(0, 128, 0); }
      ::slotted(*) { background-color: rgb(255, 255, 0); }
    </style>
    <slot></slot>
    <div id="shadow-only">shadow</div>
  </template>
  <span id="a" class="a">a</span>
  <span id="b">b</span>
  <div id="unassigned" slot="missing">u</div>
</my-card>
<my-card id="other">
  <template shadowrootmode="open"><slot></slot></template>
  <span id="foreign" class="a">f</span>
</my-card>
</body></html>`)

	a := slottedStyleByID(t, styles, doc, "a")
	wantRGB(t, "a", "color", [3]uint8{a.Color.R, a.Color.G, a.Color.B}, rgbOf(255, 0, 0))
	wantRGB(t, "a", "background", [3]uint8{a.BackgroundColor.R, a.BackgroundColor.G, a.BackgroundColor.B}, rgbOf(255, 255, 0))

	b := slottedStyleByID(t, styles, doc, "b")
	wantRGB(t, "b", "color", [3]uint8{b.Color.R, b.Color.G, b.Color.B}, rgbOf(0, 0, 255))
	wantRGB(t, "b", "background", [3]uint8{b.BackgroundColor.R, b.BackgroundColor.G, b.BackgroundColor.B}, rgbOf(255, 255, 0))

	unassigned := slottedStyleByID(t, styles, doc, "unassigned")
	if unassigned.Color.R == 0 && unassigned.Color.G == 128 && unassigned.Color.B == 0 {
		t.Errorf("#unassigned is not in a slot but matched ::slotted(div)")
	}
	if unassigned.BackgroundColor.A != 0 && unassigned.BackgroundColor.R == 255 && unassigned.BackgroundColor.G == 255 && unassigned.BackgroundColor.B == 0 {
		t.Errorf("#unassigned is not in a slot but matched ::slotted(*)")
	}

	shadowOnly := slottedStyleByID(t, styles, doc, "shadow-only")
	if shadowOnly.Color.R == 0 && shadowOnly.Color.G == 128 && shadowOnly.Color.B == 0 {
		t.Errorf("a shadow-tree div matched ::slotted(div)")
	}

	foreign := slottedStyleByID(t, styles, doc, "foreign")
	if foreign.Color.R == 255 && foreign.Color.G == 0 && foreign.Color.B == 0 {
		t.Errorf("::slotted(.a) leaked into a different host's light tree")
	}
	if foreign.Color.R == 200 && foreign.Color.G == 0 && foreign.Color.B == 0 {
		t.Errorf("a document-level ::slotted(span) rule applied outside a shadow tree")
	}
}

func TestSlottedSpecificity(t *testing.T) {
	styles, doc := resolveFixture(t, `<!DOCTYPE html>
<html><head><style>
  .a { color: rgb(0, 0, 255); }
  span { background-color: rgb(1, 2, 3); }
</style></head><body>
<my-card id="host">
  <template shadowrootmode="open">
    <style>
      ::slotted(.a) { color: rgb(255, 0, 0); }
      ::slotted(span) { background-color: rgb(4, 5, 6); }
    </style>
    <slot></slot>
  </template>
  <span id="a" class="a">a</span>
</my-card>
</body></html>`)

	a := slottedStyleByID(t, styles, doc, "a")
	wantRGB(t, "a", "color", [3]uint8{a.Color.R, a.Color.G, a.Color.B}, rgbOf(255, 0, 0))
	wantRGB(t, "a", "background", [3]uint8{a.BackgroundColor.R, a.BackgroundColor.G, a.BackgroundColor.B}, rgbOf(4, 5, 6))
}

func TestSlottedNamedSlotAndSlotCompound(t *testing.T) {
	styles, doc := resolveFixture(t, `<!DOCTYPE html>
<html><body>
<my-card id="host">
  <template shadowrootmode="open">
    <style>
      slot.named::slotted(em) { color: rgb(10, 20, 30); }
      ::slotted(em) { color: rgb(40, 50, 60); }
    </style>
    <slot class="named" name="named"></slot>
    <slot></slot>
  </template>
  <em id="named" slot="named">n</em>
  <em id="plain">p</em>
</my-card>
</body></html>`)

	named := slottedStyleByID(t, styles, doc, "named")
	wantRGB(t, "named", "color", [3]uint8{named.Color.R, named.Color.G, named.Color.B}, rgbOf(10, 20, 30))

	plain := slottedStyleByID(t, styles, doc, "plain")
	wantRGB(t, "plain", "color", [3]uint8{plain.Color.R, plain.Color.G, plain.Color.B}, rgbOf(40, 50, 60))
}

func TestSlottedComplexArgumentIsInvalid(t *testing.T) {
	styles, doc := resolveFixture(t, `<!DOCTYPE html>
<html><body>
<my-card id="host">
  <template shadowrootmode="open">
    <style>
      ::slotted(div span) { color: rgb(255, 0, 0); }
      ::slotted(div span), ::slotted(em) { background-color: rgb(0, 128, 0); }
      ::slotted(span) { color: rgb(0, 0, 255); }
    </style>
    <slot></slot>
  </template>
  <div id="d"><span id="inner">x</span></div>
  <em id="em">e</em>
</my-card>
</body></html>`)

	d := slottedStyleByID(t, styles, doc, "d")
	if d.Color.R == 255 && d.Color.G == 0 && d.Color.B == 0 {
		t.Errorf("::slotted(div span) applied")
	}
	if d.BackgroundColor.R == 0 && d.BackgroundColor.G == 128 && d.BackgroundColor.B == 0 {
		t.Errorf("a selector list with an invalid ::slotted argument kept its valid alternative")
	}

	inner := slottedStyleByID(t, styles, doc, "inner")
	if inner.Color.R == 0 && inner.Color.G == 0 && inner.Color.B == 255 {
		t.Errorf("::slotted(span) matched a span that is not assigned to a slot")
	}

	em := slottedStyleByID(t, styles, doc, "em")
	if em.BackgroundColor.R == 0 && em.BackgroundColor.G == 128 && em.BackgroundColor.B == 0 {
		t.Errorf("::slotted(em) in a rule with an invalid sibling selector was not dropped")
	}
}
