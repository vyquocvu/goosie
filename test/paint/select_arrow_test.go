package paint_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/paint"
)

func TestSelectArrowPointsDown(t *testing.T) {
	html := `<!doctype html><html><body style="margin:0"><select style="width:100px;height:20px"><option>X</option></select></body></html>`
	sess, err := engine.NewSession(html, nil, 800)
	if err != nil {
		t.Fatalf("NewSession failed: %v", err)
	}
	defer sess.Close()
	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatalf("PaintChecked failed: %v", err)
	}

	type span struct{ y, x0, x1 int32 }
	var spans []span
	area := int32(0)
	for _, cmd := range list.Build(1).All() {
		if cmd.Kind != paint.CmdFill || cmd.Color.R() != 0 || cmd.Color.G() != 0 || cmd.Color.B() != 0 {
			continue
		}
		spans = append(spans, span{y: cmd.Rect.Y0, x0: cmd.Rect.X0, x1: cmd.Rect.X1})
		area += (cmd.Rect.X1 - cmd.Rect.X0) * (cmd.Rect.Y1 - cmd.Rect.Y0)
	}
	rows := map[int32]int{}
	for _, sp := range spans {
		rows[sp.y]++
	}
	if len(rows) < 5 {
		t.Fatalf("arrow spans %d rows (%v), want a chevron at least 5 device rows tall", len(rows), spans)
	}
	if area < 15 {
		t.Fatalf("arrow ink area = %d, want at least 15 device px", area)
	}
	ys := make([]int32, 0, len(rows))
	for y := range rows {
		ys = append(ys, y)
	}
	for i := 0; i < len(ys); i++ {
		for j := i + 1; j < len(ys); j++ {
			if ys[j] < ys[i] {
				ys[i], ys[j] = ys[j], ys[i]
			}
		}
	}
	if rows[ys[0]] < 2 {
		t.Fatalf("top chevron row y=%d has %d spans, want two separated strokes: %+v", ys[0], rows[ys[0]], spans)
	}
	if rows[ys[len(ys)-1]] > 2 {
		t.Fatalf("bottom chevron row y=%d has %d spans, want the strokes merged at the point: %+v", ys[len(ys)-1], rows[ys[len(ys)-1]], spans)
	}
}
