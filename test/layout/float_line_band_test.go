package layout_test

import "testing"

func TestFloatAfterInlineContentStaysInTheLineBand(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0; font-size: 16px; line-height: 20px;">
<section id="c" style="width: 400px;">
<span>hello</span>
<div id="f" style="float: right; width: 50px; height: 50px;"></div>
</section>
</body></html>`, 800)

	c := findByID(arena, "c")
	f := findByID(arena, "f")
	if c == nil || f == nil {
		t.Fatal("section or float not found")
	}
	if !almostEqual(f.Y, 0) {
		t.Errorf("float Y = %v, want 0: a float after a line may sit at the line top", f.Y)
	}
	if !almostEqual(c.H, 20) {
		t.Errorf("section H = %v, want 20 (one line; the float adds no height)", c.H)
	}
}

func TestFloatAfterTwoLinesUsesTheLastLineTop(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0; font-size: 16px; line-height: 20px;">
<section id="c" style="width: 400px;">
<span>hello</span><br><span>world</span>
<div id="f" style="float: right; width: 50px; height: 50px;"></div>
</section>
</body></html>`, 800)

	f := findByID(arena, "f")
	if f == nil {
		t.Fatal("float not found")
	}
	if !almostEqual(f.Y, 20) {
		t.Errorf("float Y = %v, want 20: the last line box top is the floor", f.Y)
	}
}

func TestFloatAfterABlockDropsBelowIt(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0; font-size: 16px; line-height: 20px;">
<section id="c" style="width: 400px;">
<span>hello</span>
<div style="height: 10px;"></div>
<div id="f" style="float: right; width: 50px; height: 50px;"></div>
</section>
</body></html>`, 800)

	f := findByID(arena, "f")
	if f == nil {
		t.Fatal("float not found")
	}
	if !almostEqual(f.Y, 30) {
		t.Errorf("float Y = %v, want 30: a block resets the line band", f.Y)
	}
}

func TestInlineFlexJoinsItsLine(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0; font-size: 16px; line-height: 20px;">
<section id="c" style="width: 400px;">
<span id="t">hello</span>
<div id="sw" style="display: inline-flex; width: 40px; height: 10px;"></div>
<div id="f" style="float: right; width: 50px; height: 50px;"></div>
</section>
</body></html>`, 800)

	c := findByID(arena, "c")
	txt := findByID(arena, "t")
	sw := findByID(arena, "sw")
	f := findByID(arena, "f")
	if c == nil || txt == nil || sw == nil || f == nil {
		t.Fatal("section, text span, inline-flex or float not found")
	}
	if sw.Y >= 20 {
		t.Errorf("inline-flex Y = %v, want inside the first 20px line", sw.Y)
	}
	if sw.X <= txt.X+txt.W {
		t.Errorf("inline-flex X = %v, want after the text (right edge %v)", sw.X, txt.X+txt.W)
	}
	if !almostEqual(c.H, 20) {
		t.Errorf("section H = %v, want 20 (the inline-flex does not open a new line)", c.H)
	}
	if !almostEqual(f.Y, 0) {
		t.Errorf("float Y = %v, want 0", f.Y)
	}
}

func TestInlineFlexDoesNotSplitTheLineOfADocumentRelatedBlock(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0; font-size: 16px; line-height: 20px;">
<div id="related" style="width: 600px;">
<ul style="margin: 0; padding: 0 0 0 10px; list-style: none;">
<li style="float: right; margin-right: 10px;">previous</li>
<li style="float: right; margin-right: 5px;">next</li>
<li style="display: inline;">home</li>
<li id="sw" style="display: inline-flex; width: 30px; height: 10px;"></li>
<li style="display: inline;">nav</li>
<li id="f" style="float: right; width: 40px; height: 40px;"></li>
</ul>
</div>
</body></html>`, 800)

	related := findByID(arena, "related")
	sw := findByID(arena, "sw")
	f := findByID(arena, "f")
	if related == nil || sw == nil || f == nil {
		t.Fatal("related, inline-flex or float not found")
	}
	if sw.Y >= 20 {
		t.Errorf("inline-flex Y = %v, want inside the first 20px line", sw.Y)
	}
	if !almostEqual(f.Y, 0) {
		t.Errorf("float Y = %v, want 0", f.Y)
	}
	if !almostEqual(related.H, 20) {
		t.Errorf("related H = %v, want 20 (one line)", related.H)
	}
}
