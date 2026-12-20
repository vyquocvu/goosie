package layout_test

import (
	"fmt"
	"testing"
)

func TestBalancedFullWidthMulticolCards(t *testing.T) {
	const markup = `<!doctype html><body style="margin:0"><main style="width:340px;column-count:%d;column-gap:%s;font-size:0">
<article id=a style="display:inline-block;break-inside:avoid;width:100%%;height:40px"><aside style="height:6px"></aside></article>
<article id=b style="display:inline-block;break-inside:avoid;width:100%%;height:20px"></article>
<article id=c style="display:inline-block;break-inside:avoid;width:100%%;height:30px"><span id=label style="display:inline;font-size:10px">Label</span></article>
<article id=d style="display:inline-block;break-inside:avoid;width:100%%;height:30px"></article></main><footer style="height:5px"></footer></body>`
	for _, tc := range []struct {
		vw      int
		gap     string
		x, y, w float32
	}{
		{350, "20px", 0, 120, 340}, {400, "20px", 180, 60, 160}, {400, "0", 170, 60, 170},
	} {
		t.Run(fmt.Sprintf("%d-%s", tc.vw, tc.gap), func(t *testing.T) {
			count := 2
			if tc.vw == 350 {
				count = 1
			}
			a := session(t, fmt.Sprintf(markup, count, tc.gap), float32(tc.vw))
			c, d, foot := findByID(a, "c"), findByID(a, "d"), findByTag(a, "footer")
			if c == nil || d == nil || foot == nil {
				t.Fatal("missing c, d or footer")
			}
			label := findByID(a, "label")
			if label == nil || label.X < tc.x {
				t.Fatalf("label was not moved with its card: %v", label)
			}
			for _, f := range label.InlineFragments {
				if f.X0 < tc.x {
					t.Fatalf("label decoration did not move with card: %v", f)
				}
			}
			wantY := float32(0)
			if tc.vw == 350 {
				wantY = 60
			}
			if !almostEqual(c.X, tc.x) || !almostEqual(d.X, tc.x) || !almostEqual(c.W, tc.w) ||
				!almostEqual(c.Y, wantY) || !almostEqual(d.Y, wantY+30) || !almostEqual(foot.Y, tc.y) {
				t.Fatalf("c (%g,%g,%g) d (%g,%g) footer %g, want x %g, y %g, width %g, total %g", c.X, c.Y, c.W, d.X, d.Y, foot.Y, tc.x, wantY, tc.w, tc.y)
			}
		})
	}
}
