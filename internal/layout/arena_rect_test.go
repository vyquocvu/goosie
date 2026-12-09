package layout

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/style"
)

func TestObjectRects(t *testing.T) {
	obj := &Object{
		X: 10, Y: 20, W: 100, H: 50,
		BorderTop: 5, BorderBottom: 5, BorderLeft: 5, BorderRight: 5,
		PaddingTop: 10, PaddingBottom: 10, PaddingLeft: 10, PaddingRight: 10,
	}

	x0, y0, x1, y1 := obj.BorderRect()
	if x0 != 10 || y0 != 20 || x1 != 140 || y1 != 100 {
		t.Errorf("BorderRect = (%f, %f, %f, %f)", x0, y0, x1, y1)
	}

	cx0, cy0, cx1, cy1 := obj.ContentRect()
	if cx0 != 25 || cy0 != 35 || cx1 != 125 || cy1 != 85 {
		t.Errorf("ContentRect = (%f, %f, %f, %f)", cx0, cy0, cx1, cy1)
	}

	bx0, by0, bx1, by1 := obj.BgAreaRect(style.BgBoxBorder)
	if bx0 != 10 || by0 != 20 || bx1 != 140 || by1 != 100 {
		t.Errorf("BgAreaRect(Border) = (%f, %f, %f, %f)", bx0, by0, bx1, by1)
	}
}
