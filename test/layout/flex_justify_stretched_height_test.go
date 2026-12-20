package layout_test

import (
	"fmt"
	"testing"

	"github.com/vyquocvu/goosie/internal/layout"
)

func TestFlexColumnJustifyContentUsesStretchedHeight(t *testing.T) {
	cases := []struct {
		justify string
		wantY   [3]float32
	}{
		{"flex-end", [3]float32{220, 270, 330}},
		{"center", [3]float32{110, 160, 220}},
		{"space-between", [3]float32{0, 160, 330}},
	}
	for _, tc := range cases {
		t.Run(tc.justify, func(t *testing.T) {
			arena := session(t, fmt.Sprintf(`<html><body style="margin: 0;">
<div style="display: flex; width: 300px; min-height: 400px;">
  <div style="display: flex; flex-direction: column; justify-content: %s;">
    <div style="height: 50px;"></div>
    <div style="height: 60px;"></div>
    <div style="height: 70px;"></div>
  </div>
</div>
</body></html>`, tc.justify), 800)
			var kids []*layout.Object
			for _, d := range findAllByTag(arena, "div") {
				if almostEqual(d.H, 50) || almostEqual(d.H, 60) || almostEqual(d.H, 70) {
					kids = append(kids, d)
				}
			}
			if len(kids) != 3 {
				t.Fatalf("found %d item divs, want 3", len(kids))
			}
			for i, kid := range kids {
				if !almostEqual(kid.Y, tc.wantY[i]) {
					t.Errorf("item %d Y = %v, want %v", i, kid.Y, tc.wantY[i])
				}
			}
		})
	}
}

func TestFlexRowItemPercentagePaddingFeedsBasis(t *testing.T) {
	arena := session(t, `<html><body style="margin: 0;">
<div style="display: flex; width: 300px; height: 400px;">
  <div style="display: flex; flex-direction: column; justify-content: flex-end; width: 100%; padding: 5%;">
    <div style="height: 50px;"></div>
    <div style="height: 60px;"></div>
    <div style="height: 70px;"></div>
  </div>
</div>
</body></html>`, 800)
	box := findByTag(arena, "div")
	for _, d := range findAllByTag(arena, "div") {
		if almostEqual(d.PaddingTop, 15) {
			box = d
		}
	}
	if box == nil || !almostEqual(box.PaddingTop, 15) {
		t.Fatalf("padding = %v, want 15 (5%% of the 300px flex container)", box)
	}
	var first *layout.Object
	for _, d := range findAllByTag(arena, "div") {
		if almostEqual(d.H, 50) && (first == nil || d.Y < first.Y) {
			first = d
		}
	}
	if first == nil {
		t.Fatal("missing 50px item")
	}
	if !almostEqual(first.Y, 205) {
		t.Errorf("first item Y = %v, want 205", first.Y)
	}
}
