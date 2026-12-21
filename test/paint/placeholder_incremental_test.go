package paint_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
)

func firstTextColor(t *testing.T, sess *engine.Session) frame.Color {
	t.Helper()
	dl, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatalf("PaintChecked: %v", err)
	}
	for _, cmd := range dl.Build(1).All() {
		if cmd.Kind == paint.CmdText && len(cmd.Text.Glyphs) > 0 {
			return cmd.Text.Color
		}
	}
	t.Fatal("no placeholder text command painted")
	return 0
}

func TestPlaceholderStylesRefreshOnIncrementalRestyle(t *testing.T) {
	css.ClearInteractiveState()
	t.Cleanup(css.ClearInteractiveState)

	html := `<!doctype html><html><body style="margin:0"><input id="f" placeholder="hint"></body></html>`
	sheets := []string{
		`input::placeholder { color: rgb(10, 20, 30); }`,
		`input:hover::placeholder { color: rgb(200, 10, 20); }`,
		`input.err::placeholder { color: rgb(15, 180, 45); }`,
	}
	sess, err := engine.NewSession(html, sheets, 800)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	if got, want := firstTextColor(t, sess), frame.RGB(10, 20, 30); got != want {
		t.Fatalf("initial placeholder color = %v, want %v", ibColorName(got), ibColorName(want))
	}

	input := sess.Doc.ElementByID("f")
	if input == nil {
		t.Fatal("missing #f")
	}

	beforeHover := sess.WorkCounts().LayoutBuilds
	css.SetHover(input, true)
	if err := sess.RestyleAndReflow(800); err != nil {
		t.Fatalf("RestyleAndReflow hover: %v", err)
	}
	if sess.WorkCounts().LayoutBuilds != beforeHover {
		t.Fatalf("hover placeholder color change rebuilt layout: %d -> %d", beforeHover, sess.WorkCounts().LayoutBuilds)
	}
	if got, want := firstTextColor(t, sess), frame.RGB(200, 10, 20); got != want {
		t.Fatalf("hovered placeholder color = %v, want %v", ibColorName(got), ibColorName(want))
	}

	css.ClearInteractiveState()
	input.SetAttribute("class", "err")
	beforeClass := sess.WorkCounts().LayoutBuilds
	if err := sess.RestyleAndReflow(800); err != nil {
		t.Fatalf("RestyleAndReflow class: %v", err)
	}
	if sess.WorkCounts().LayoutBuilds != beforeClass {
		t.Fatalf("class placeholder color change rebuilt layout: %d -> %d", beforeClass, sess.WorkCounts().LayoutBuilds)
	}
	if got, want := firstTextColor(t, sess), frame.RGB(15, 180, 45); got != want {
		t.Fatalf("class-updated placeholder color = %v, want %v", ibColorName(got), ibColorName(want))
	}
}
