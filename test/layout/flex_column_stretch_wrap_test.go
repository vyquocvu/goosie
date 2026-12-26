package layout_test

import (
	"testing"
)

func TestFlexColumnStretchWrapUpdatesSiblingY(t *testing.T) {
	arena := session(t, `<html><body style="margin:0;">
<div style="display:flex; width:400px;">
  <div style="display:flex; flex-direction:column; flex:0 1 auto; max-width:220px;">
    <h1 style="margin:0; font-size:20px; line-height:24px;">WIKIPEDIA <span style="display:inline-block;">TIENGVIET</span></h1>
    <div id="slogan" style="margin:0; font-size:14px; line-height:18px;">Slogan</div>
  </div>
</div>
</body></html>`, 800)

	titles := findAllByTag(arena, "h1")
	if len(titles) != 1 {
		t.Fatalf("expected 1 h1, got %d", len(titles))
	}
	var slogan = findByID(arena, "slogan")
	if slogan == nil {
		t.Fatal("missing #slogan")
	}
	titleBottom := titles[0].Y + titles[0].BorderH()
	if slogan.Y < titleBottom-0.5 {
		t.Fatalf("slogan overlaps wrapped flex-column title: title=[%.1f..%.1f] slogan.Y=%.1f",
			titles[0].Y, titleBottom, slogan.Y)
	}
}
