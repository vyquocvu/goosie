package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/paint"
)

func TestContentVisibilityAutoSkipsOffscreenAndRendersOnscreen(t *testing.T) {
	html := `<!doctype html><html><body style="margin:0">
		<div id="onscreen" style="content-visibility:auto;contain-intrinsic-size:0 200px">
			<div style="height:50px">visible-text</div>
		</div>
		<div style="height:2000px"></div>
		<div id="offscreen" style="content-visibility:auto;contain-intrinsic-size:0 200px;background:rgb(10,20,30)">
			<div style="height:500px">skipped-text</div>
		</div>
	</body></html>`
	sess, err := engine.NewSession(html, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	onNode := sess.Doc.ElementByID("onscreen")
	offNode := sess.Doc.ElementByID("offscreen")
	if onNode == nil || offNode == nil {
		t.Fatal("missing elements")
	}
	onID, ok := sess.Arena.ForNode(onNode.ID)
	if !ok {
		t.Fatal("missing onscreen layout object")
	}
	offID, ok := sess.Arena.ForNode(offNode.ID)
	if !ok {
		t.Fatal("missing offscreen layout object")
	}

	onObj := sess.Arena.Get(onID)
	offObj := sess.Arena.Get(offID)
	if onObj.H != 50 {
		t.Fatalf("onscreen content-visibility:auto height = %v, want 50 (real child height)", onObj.H)
	}
	if offObj.H != 200 {
		t.Fatalf("offscreen content-visibility:auto height = %v, want 200 (contain-intrinsic-size)", offObj.H)
	}

	dl, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatalf("PaintChecked: %v", err)
	}
	textCmds := 0
	for _, cmd := range dl.Build(1).All() {
		if cmd.Kind == paint.CmdText && len(cmd.Text.Glyphs) > 0 {
			textCmds++
			if cmd.Rect.Y0 > 1500 {
				t.Fatalf("offscreen content-visibility:auto emitted text command at Y=%d", cmd.Rect.Y0)
			}
		}
	}
	if textCmds == 0 {
		t.Fatal("onscreen content-visibility:auto emitted no text commands")
	}
}
