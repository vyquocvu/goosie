package paint_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
)

func controlCommands(t *testing.T, body string) []paint.DisplayCmd {
	t.Helper()
	html := `<!doctype html><html><body style="margin:0">` + body + `</body></html>`
	sess, err := engine.NewSession(html, nil, 800)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(func() { sess.Close() })
	dl, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatalf("PaintChecked: %v", err)
	}
	return dl.Build(1).All()
}

func commandGlyphs(cmds []paint.DisplayCmd) string {
	var b strings.Builder
	for _, cmd := range cmds {
		if cmd.Kind != paint.CmdText {
			continue
		}
		for _, g := range cmd.Text.Glyphs {
			b.WriteRune(g.Rune)
		}
	}
	return b.String()
}

func TestColorInputPaintsItsSwatch(t *testing.T) {
	cmds := controlCommands(t, `<input type="color" value="#ff0000">`)
	var swatches int
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdFill && cmd.Color == frame.RGB(255, 0, 0) && cmd.Rect.X1-cmd.Rect.X0 > 4 && cmd.Rect.Y1-cmd.Rect.Y0 > 4 {
			swatches++
		}
	}
	if swatches == 0 {
		t.Fatal("color input painted no #ff0000 swatch")
	}
}

func TestEmptyColorInputPaintsBlack(t *testing.T) {
	cmds := controlCommands(t, `<input type="color">`)
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdFill && cmd.Color == frame.RGB(0, 0, 0) && cmd.Rect.X1-cmd.Rect.X0 > 4 {
			return
		}
	}
	t.Fatal("empty color input painted no default black swatch")
}

func TestFileInputPaintsChooseLabel(t *testing.T) {
	got := commandGlyphs(controlCommands(t, `<input type="file">`))
	if !strings.Contains(got, "Choose File") || !strings.Contains(got, "No file chosen") {
		t.Fatalf("file input glyphs = %q", got)
	}
}

func TestDateInputPaintsValueOrPlaceholder(t *testing.T) {
	valued := commandGlyphs(controlCommands(t, `<input type="date" value="2026-10-25">`))
	if !strings.Contains(valued, "10/25/2026") {
		t.Fatalf("date value glyphs = %q, want segmented MM/DD/YYYY", valued)
	}
	if strings.Contains(valued, "2026-10-25") {
		t.Fatalf("date value glyphs = %q, want locale segment order not raw ISO", valued)
	}
	empty := commandGlyphs(controlCommands(t, `<input type="date">`))
	if !strings.Contains(empty, "mm/dd/yyyy") {
		t.Fatalf("empty date glyphs = %q, want segment placeholders", empty)
	}
	if strings.Contains(valued, "mm/dd/yyyy") {
		t.Fatal("a dated input also painted the empty placeholder")
	}
	timeValued := commandGlyphs(controlCommands(t, `<input type="time" value="13:45">`))
	if !strings.Contains(timeValued, "01:45") || !strings.Contains(timeValued, "PM") {
		t.Fatalf("time value glyphs = %q, want 12-hour segments with day period", timeValued)
	}
}

func fillCount(cmds []paint.DisplayCmd, color frame.Color) int {
	n := 0
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdFill && cmd.Color == color {
			n++
		}
	}
	return n
}

func fillArea(cmds []paint.DisplayCmd, color frame.Color) int32 {
	var area int32
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdFill && cmd.Color == color {
			area += (cmd.Rect.X1 - cmd.Rect.X0) * (cmd.Rect.Y1 - cmd.Rect.Y0)
		}
	}
	return area
}

func TestDateInputPaintsCalendarGlyph(t *testing.T) {
	for _, body := range []string{
		`<input type="date">`,
		`<input type="date" value="2026-10-25">`,
		`<input type="datetime-local">`,
		`<input type="month">`,
		`<input type="week">`,
	} {
		cmds := controlCommands(t, body)
		if n := fillCount(cmds, frame.RGB(127, 127, 127)); n < 4 {
			t.Fatalf("%s: calendar outline fills = %d, want at least 4", body, n)
		}
		bar := false
		rightmost := int32(0)
		for _, cmd := range cmds {
			if cmd.Kind != paint.CmdFill {
				continue
			}
			if cmd.Color == frame.RGB(0, 0, 0) && cmd.Rect.X1-cmd.Rect.X0 >= 8 && cmd.Rect.Y1-cmd.Rect.Y0 <= 3 {
				bar = true
			}
			if cmd.Color == frame.RGB(127, 127, 127) && cmd.Rect.X1 > rightmost {
				rightmost = cmd.Rect.X1
			}
		}
		if !bar {
			t.Fatalf("%s: calendar top bar (wide black fill) not painted", body)
		}
		if rightmost < 90 {
			t.Fatalf("%s: calendar glyph rightmost x = %d, want it at the control end", body, rightmost)
		}
	}
}

func TestTimeInputPaintsClockGlyph(t *testing.T) {
	cmds := controlCommands(t, `<input type="time">`)
	if n := fillCount(cmds, frame.RGB(127, 127, 127)); n < 20 {
		t.Fatalf("clock ring fills = %d, want at least 20", n)
	}
	if n := fillCount(cmds, frame.RGB(59, 59, 59)); n < 3 {
		t.Fatalf("clock hands fills = %d, want at least 3", n)
	}
}

func TestColorSwatchHasMeasuredInsetAndBorder(t *testing.T) {
	cmds := controlCommands(t, `<input type="color" value="#ff0000">`)
	if n := fillCount(cmds, frame.RGB(119, 119, 119)); n == 0 {
		t.Fatal("color swatch has no 119-grey border ring")
	}
	found := false
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdFill && cmd.Color == frame.RGB(255, 0, 0) {
			w := cmd.Rect.X1 - cmd.Rect.X0
			h := cmd.Rect.Y1 - cmd.Rect.Y0
			if w >= 30 && w <= 45 && h >= 10 && h <= 16 {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("color swatch inner fill is not the measured inset size (about 38x13 at the UA box)")
	}
}

func TestFileInputButtonFrameAndDefaultLabel(t *testing.T) {
	cmds := controlCommands(t, `<input type="file" value="-chosen.png">`)
	got := commandGlyphs(cmds)
	if !strings.Contains(got, "Choose File") || !strings.Contains(got, "No file chosen") {
		t.Fatalf("file glyphs = %q, want Choose File and the unchosen label", got)
	}
	if strings.Contains(got, "-chosen.png") {
		t.Fatal("file control painted the value attribute as a chosen filename")
	}
	var face *paint.DisplayCmd
	for i := range cmds {
		if cmds[i].Kind == paint.CmdFill && cmds[i].Color == frame.RGB(239, 239, 239) && cmds[i].Rect.X1-cmds[i].Rect.X0 >= 80 {
			face = &cmds[i]
			break
		}
	}
	if face == nil {
		t.Fatal("file button face fill not found")
	}
	edges := map[string]bool{}
	for _, cmd := range cmds {
		if cmd.Kind != paint.CmdFill || cmd.Color != frame.RGB(118, 118, 118) {
			continue
		}
		if cmd.Rect.X0 == face.Rect.X0 {
			edges["left"] = true
		}
		if cmd.Rect.X1 == face.Rect.X1 {
			edges["right"] = true
		}
		if cmd.Rect.Y0 == face.Rect.Y0 {
			edges["top"] = true
		}
		if cmd.Rect.Y1 == face.Rect.Y1 {
			edges["bottom"] = true
		}
	}
	for _, side := range []string{"left", "right", "top", "bottom"} {
		if !edges[side] {
			t.Fatalf("file button %s edge fill missing (face %+v)", side, face.Rect)
		}
	}
}

func TestRangePaintsMeasuredPalette(t *testing.T) {
	cmds := controlCommands(t, `<input type="range" min="0" max="100" value="50">`)
	if area := fillArea(cmds, frame.RGB(0, 117, 255)); area < 300 {
		t.Fatalf("range active+thumb area rgb(0,117,255) = %d, want at least 300", area)
	}
	if area := fillArea(cmds, frame.RGB(239, 239, 239)); area < 200 {
		t.Fatalf("range remaining track area rgb(239,239,239) = %d, want at least 200", area)
	}
	if n := fillCount(cmds, frame.RGB(10, 132, 255)); n != 0 {
		t.Fatalf("range still paints the unmeasured rgb(10,132,255) palette (%d fills)", n)
	}
	if n := fillCount(cmds, frame.RGB(191, 191, 191)); n != 0 {
		t.Fatalf("range still paints the unmeasured rgb(191,191,191) track (%d fills)", n)
	}
}

func TestDisabledControlsPaintMutedInteriors(t *testing.T) {
	date := controlCommands(t, `<input type="date" disabled>`)
	if fillCount(date, frame.RGB(248, 248, 248)) == 0 {
		t.Fatal("disabled date has no 248 interior fill")
	}
	if fillCount(date, frame.RGB(127, 127, 127)) != 0 {
		t.Fatal("disabled date calendar still paints the enabled 127 outline")
	}
	if fillCount(date, frame.RGB(84, 84, 84)) < 4 {
		t.Fatal("disabled date glyph/text does not paint in 84 grey")
	}
	sel := controlCommands(t, `<select disabled><option>Apple</option></select>`)
	if fillCount(sel, frame.RGB(251, 251, 251)) == 0 {
		t.Fatal("disabled select has no 251 interior fill")
	}
	if fillCount(sel, frame.RGB(166, 166, 166)) < 8 {
		t.Fatal("disabled select arrow/label does not paint in 166 grey")
	}
	if fillCount(sel, frame.RGB(0, 0, 0)) != 0 {
		t.Fatal("disabled select arrow still paints black")
	}
	rng := controlCommands(t, `<input type="range" value="50" disabled>`)
	if fillCount(rng, frame.RGB(203, 203, 203)) == 0 {
		t.Fatal("disabled range has no 203 thumb/track fill")
	}
	if fillCount(rng, frame.RGB(0, 117, 255)) != 0 {
		t.Fatal("disabled range still paints the enabled blue")
	}
	col := controlCommands(t, `<input type="color" value="#00ff00" disabled>`)
	if fillCount(col, frame.RGB(238, 238, 238)) == 0 {
		t.Fatal("disabled color has no 238 face fill")
	}
	if fillCount(col, frame.RGB(0, 255, 0)) == 0 {
		t.Fatal("disabled color swatch lost its value colour")
	}
	file := controlCommands(t, `<input type="file" disabled>`)
	if fillCount(file, frame.RGB(238, 238, 238)) == 0 {
		t.Fatal("disabled file button has no 238 face fill")
	}
	if fillCount(file, frame.RGB(0, 0, 0)) != 0 {
		t.Fatal("disabled file button still paints black ink")
	}
}

func TestTextInputPaintsItsValue(t *testing.T) {
	got := commandGlyphs(controlCommands(t, `<input type="text" value="hi">`))
	if !strings.Contains(got, "hi") {
		t.Fatalf("text input glyphs = %q", got)
	}
}
