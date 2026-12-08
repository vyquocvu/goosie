package paint_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
)

func TestClipRectSpaceSeparatedHidesElement(t *testing.T) {
	for _, tc := range []struct{ name, clip string }{
		{"space", "rect(0 0 0 0)"},
		{"comma", "rect(0px,0px,0px,0px)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess := newPaintSession(t, `<!doctype html><html><body style="margin:0">
<div style="position:absolute;top:10px;left:0;width:100px;height:20px;background:rgb(255,0,0);clip:`+tc.clip+`">CLIPPED</div>
</body></html>`)
			list := paintList(t, sess)
			for i, cmd := range list.All() {
				if cmd.Kind == paint.CmdFill && cmd.Color == frame.RGB(255, 0, 0) {
					bounds, ok := cmd.Bounds()
					if ok && !bounds.Empty() {
						t.Fatalf("fill %d paints (%d,%d)-(%d,%d) despite clip:%s", i, bounds.X0, bounds.Y0, bounds.X1, bounds.Y1, tc.clip)
					}
				}
			}
		})
	}
}
