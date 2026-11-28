package paint_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
)

func focusRingFills(t *testing.T, html string, css []string) int {
	t.Helper()
	sess, err := engine.NewSession(html, css, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()
	field := sess.Doc.ElementByID("t")
	if field == nil || !sess.FocusNode(field) {
		t.Fatal("field should receive focus")
	}
	dl, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatalf("PaintChecked: %v", err)
	}
	count := 0
	for _, cmd := range dl.Build(1).All() {
		if cmd.Kind == paint.CmdFill && cmd.Color == frame.RGB(0, 103, 244) {
			count++
		}
	}
	return count
}

// qc:BR-334
func TestAuthorOutlineNoneSuppressesTheFocusRing(t *testing.T) {
	html := `<!doctype html><html><body style="margin:0"><textarea id="t"></textarea></body></html>`
	if got := focusRingFills(t, html, nil); got == 0 {
		t.Fatal("control: a focused textarea without an outline declaration must paint the default ring")
	}
	if got := focusRingFills(t, html, []string{`#t{outline:none}`}); got != 0 {
		t.Errorf("focus ring fills = %d, want 0 under outline:none", got)
	}
}
