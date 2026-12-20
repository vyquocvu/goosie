package layout_test

import "testing"

func TestNegativeWordSpacingDoesNotOverlapHorizontalListItems(t *testing.T) {
	arena := sessionH(t, `<!doctype html><html><body style="margin:0;font-size:14px">
<div style="width:600px">
  <ul style="margin:0;padding:0;word-spacing:-1em">
    <li id="a" style="display:inline;word-spacing:normal">FAQ</li>
    <li id="b" style="display:inline;word-spacing:normal">Help</li>
    <li id="c" style="display:inline;word-spacing:normal">Guide</li>
  </ul>
</div>
</body></html>`, 800, 120)
	a, b, c := findByID(arena, "a"), findByID(arena, "b"), findByID(arena, "c")
	if a == nil || b == nil || c == nil {
		t.Fatalf("missing items: a=%v b=%v c=%v", a, b, c)
	}
	if b.X < a.X+a.W-0.5 {
		t.Fatalf("b overlaps a: a=[%v,%v] b.X=%v", a.X, a.X+a.W, b.X)
	}
	if c.X < b.X+b.W-0.5 {
		t.Fatalf("c overlaps b: b=[%v,%v] c.X=%v", b.X, b.X+b.W, c.X)
	}
}
