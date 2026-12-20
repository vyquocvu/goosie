package paint_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
)

func sidebarMarkerClip(t *testing.T, html string) frame.Rect {
	t.Helper()
	list := paintList(t, newPaintSession(t, html))
	for _, cmd := range list.All() {
		if cmd.Kind == paint.CmdFill && cmd.Color == frame.RGB(0, 128, 0) {
			return cmd.Clip
		}
	}
	t.Fatal("marker fill not painted")
	return frame.Rect{}
}

func TestFixedPositionEscapesAncestorOverflowClip(t *testing.T) {
	const doc = `<!doctype html><html><head><style>
html,body{margin:0}
body{overflow-x:hidden}
.short{height:50px}
.fixed{position:fixed;top:0;left:0;width:100px;height:300px;overflow-y:auto}
.marker{width:10px;height:1000px;background:rgb(0,128,0)}
</style></head><body>
<div class="short"><div class="fixed"><div class="marker"></div></div></div>
</body></html>`
	clip := sidebarMarkerClip(t, doc)
	if clip.Y1 <= 50 {
		t.Fatalf("fixed descendant clipped to the 50px body box: clip=%+v", clip)
	}
}

func TestFixedPositionStaysClippedInsideTransformedAncestor(t *testing.T) {
	const doc = `<!doctype html><html><head><style>
html,body{margin:0}
body{overflow-x:hidden}
.outer{height:50px;overflow:hidden;transform:translateZ(0)}
.fixed{position:fixed;top:0;left:0;width:100px;height:300px}
.marker{width:10px;height:1000px;background:rgb(0,128,0)}
</style></head><body>
<div class="outer"><div class="fixed"><div class="marker"></div></div></div>
</body></html>`
	clip := sidebarMarkerClip(t, doc)
	if clip.Y1 > 50 {
		t.Fatalf("fixed descendant escaped a transformed ancestor's clip: clip=%+v", clip)
	}
}
