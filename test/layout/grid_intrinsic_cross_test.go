package layout_test

import (
	"testing"
)

func TestGridCrossSizeInFlexColumnUsesTrackSum(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; align-items: center; width: 800px;">
  <div id="g" style="display: grid; grid-template-columns: min-content min-content; column-gap: 17px;">
    <div id="a" style="width: 100px; height: 10px;"></div>
    <div id="b" style="width: 150px; height: 10px;"></div>
  </div>
</div>
</body></html>`, 800)

	g := findByID(arena, "g")
	if g == nil {
		t.Fatal("g not found")
	}
	if !almostEqual(g.W, 267) {
		t.Errorf("g.W = %v, want 267 (100 + 17 + 150)", g.W)
	}
	a := findByID(arena, "a")
	b := findByID(arena, "b")
	if a == nil || b == nil {
		t.Fatal("grid items not found")
	}
	if !almostEqual(b.X-a.X, 117) {
		t.Errorf("item offset = %v, want 117", b.X-a.X)
	}
}

func TestGridCrossSizeWithSpanningItem(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; align-items: center; width: 800px;">
  <div id="g" style="display: grid; grid-template-columns: min-content min-content; column-gap: 10px;">
    <div id="a" style="width: 40px; height: 10px;"></div>
    <div id="b" style="width: 40px; height: 10px;"></div>
    <div id="wide" style="grid-column: 1 / span 2; width: 300px; height: 10px;"></div>
  </div>
</div>
</body></html>`, 800)

	g := findByID(arena, "g")
	if g == nil {
		t.Fatal("g not found")
	}
	if g.W < 300 {
		t.Errorf("g.W = %v, want at least 300 for the spanning item", g.W)
	}
}

func TestGridCrossSizeHonoursFixedTracks(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; flex-direction: column; align-items: center; width: 800px;">
  <div id="g" style="display: grid; grid-template-columns: 120px minmax(0, 80px); column-gap: 5px;">
    <div id="a" style="height: 10px;"></div>
    <div id="b" style="height: 10px;"></div>
  </div>
</div>
</body></html>`, 800)

	g := findByID(arena, "g")
	if g == nil {
		t.Fatal("g not found")
	}
	if !almostEqual(g.W, 205) {
		t.Errorf("g.W = %v, want 205 (120 + 5 + 80)", g.W)
	}
}
