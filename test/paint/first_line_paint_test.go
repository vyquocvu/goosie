package paint_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
)

func TestFirstLineColorReachesPaint(t *testing.T) {
	cmds := controlCommands(t, `<style>
		p { width: 40px; font-size: 16px; color: black; }
		p::first-line { color: #ff0000; font-weight: bold; }
	</style><p>Hello world again</p>`)
	var red, black int
	for _, cmd := range cmds {
		if cmd.Kind != paint.CmdText || len(cmd.Text.Glyphs) == 0 {
			continue
		}
		switch cmd.Text.Color {
		case frame.RGB(255, 0, 0):
			red += len(cmd.Text.Glyphs)
		case frame.RGB(0, 0, 0):
			black += len(cmd.Text.Glyphs)
		}
	}
	if red == 0 {
		t.Fatal("::first-line painted no red glyphs")
	}
	if black == 0 {
		t.Fatal("a later line painted no black glyphs")
	}
}

func TestFirstLineBackgroundCoversTheWholeLine(t *testing.T) {
	cmds := controlCommands(t, `<style>
		p { width: 300px; font-size: 16px; color: black; }
		p::first-line { font-weight: bold; color: #ff0000; background: #ecf0f1; }
	</style><p>Hello world again and again and again</p>`)
	var band int32
	var bandRows frame.Rect
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdFill && cmd.Color == frame.RGB(236, 240, 241) {
			band += cmd.Rect.W()
			if bandRows.Empty() {
				bandRows = cmd.Rect
			} else {
				bandRows = bandRows.Union(cmd.Rect)
			}
		}
	}
	if band < 200 {
		t.Fatalf("::first-line background covered %d device px of a ~300px line, want the whole line", band)
	}
	if bandRows.Y1-bandRows.Y0 <= 0 {
		t.Fatalf("::first-line background has no height: %v", bandRows)
	}
}

func TestFirstLineBackgroundDoesNotLeakToLaterLines(t *testing.T) {
	cmds := controlCommands(t, `<style>
		p { width: 100px; font-size: 16px; color: black; }
		p::first-line { font-weight: bold; color: #ff0000; background: #ecf0f1; }
	</style><p>Hello world again and again and again</p>`)
	first := frame.Rect{}
	var bands []frame.Rect
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdFill && cmd.Color == frame.RGB(236, 240, 241) {
			if first.Empty() {
				first = cmd.Rect
			}
			bands = append(bands, cmd.Rect)
		}
	}
	if len(bands) == 0 {
		t.Fatal("::first-line painted no background at all")
	}
	for _, r := range bands {
		if r.Y0 != first.Y0 || r.Y1 != first.Y1 {
			t.Fatalf("::first-line background painted at rows %d..%d outside the first line %d..%d", r.Y0, r.Y1, first.Y0, first.Y1)
		}
	}
}
