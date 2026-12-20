package layout_test

import "testing"

const floatMarginCollapseHTML = `<html><head><style>
body { margin: 0; padding-top: 25.6px; }
p { margin: 0; }
h1 { margin: 0; font-size: 32px; line-height: 1.2; }
</style></head><body>
<div id="box"><p><a style="float:right;margin:6.4px 0 3.2px 6.4px">logo</a></p><h1 id="title">Title</h1></div>
</body></html>`

func TestFloatMarginsStayOutOfParentMarginCollapse(t *testing.T) {
	arena := controlMetricsSession(t, floatMarginCollapseHTML, 800)
	box := findByID(arena, "box")
	title := findByID(arena, "title")
	if box == nil || title == nil {
		t.Fatal("missing box")
	}
	if !almostEqual(box.Y, 25.6) {
		t.Errorf("box Y = %v, want 25.6 (body padding only)", box.Y)
	}
	if !almostEqual(title.Y, box.Y) {
		t.Errorf("title Y = %v, want %v (float margins must not collapse into the parent)", title.Y, box.Y)
	}
}

const negativeMarginCollapseHTML = `<html><head><style>
body { margin: 0; }
.toc, .toc ol, .toc li { list-style: none; margin: 0; padding: 0; }
.toc { line-height: 1.1em; }
.toc > li { margin: 1.5rem 0; }
.toc > li li { margin: 0.3rem 0; }
.toc a { display: block; padding: 0.1rem 1px 0; border-bottom: 3px solid transparent; margin-bottom: -2px; }
</style></head><body>
<ol class="toc"><li id="l1"><a>one</a>
<ol class="toc"><li id="l2"><a>two</a></li><li id="l3"><a>three</a></li></ol>
</li></ol>
</body></html>`

func TestNegativeChildMarginCollapsesWithSiblingMargins(t *testing.T) {
	arena := controlMetricsSession(t, negativeMarginCollapseHTML, 800)
	l2 := findByID(arena, "l2")
	l3 := findByID(arena, "l3")
	if l2 == nil || l3 == nil {
		t.Fatal("missing list items")
	}
	gap := l3.Y - (l2.Y + l2.BorderH())
	if !almostEqual(gap, 2.8) {
		t.Errorf("gap between list items = %v, want 2.8 (4.8 sibling margin collapsed with -2 child margin)", gap)
	}
}
