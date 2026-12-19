package layout

import (
	"math"
	"testing"

	"github.com/vyquocvu/goosie/internal/style"
	"github.com/vyquocvu/goosie/test/domtest"
)

func oracleSession(t *testing.T, html string, viewportW, viewportH float32) *Arena {
	t.Helper()
	doc := domtest.Parse(html)
	styles := style.Resolve(doc, nil, nil)
	arena := Build(doc, styles, nil)
	Block(arena, ObjectID(1), viewportW, viewportH)
	return arena
}

func oracleNode(t *testing.T, arena *Arena, nth int, tag string) *Object {
	t.Helper()
	seen := 0
	for i := range arena.Objects {
		obj := &arena.Objects[i]
		if obj.Node != nil && obj.Node.Data == tag && obj.Style != nil {
			if seen == nth {
				return obj
			}
			seen++
		}
	}
	t.Fatalf("%s #%d not found", tag, nth)
	return nil
}

func oracleClose(got, want float32) bool {
	return math.Abs(float64(got-want)) < 0.51
}

func TestFlexLineCrossGrowsToWrappedItem(t *testing.T) {
	arena := oracleSession(t, `<html><body style="margin:0">
<div style="display:flex; width:400px; align-items:stretch; font-size:10px; line-height:10px">
  <div style="flex:0 0 200px">a</div>
  <div style="width:200px; flex-shrink:1">bbbb bbbb bbbb bbbb bbbb</div>
  <div style="width:200px; flex-shrink:1">c</div>
</div>
</body></html>`, 800, 600)

	container := oracleNode(t, arena, 0, "div")
	first := oracleNode(t, arena, 1, "div")
	wrapped := oracleNode(t, arena, 2, "div")
	third := oracleNode(t, arena, 3, "div")

	if !oracleClose(wrapped.W, 100) {
		t.Fatalf("wrapped item width = %v, want 100", wrapped.W)
	}
	if !oracleClose(wrapped.H, 20) {
		t.Fatalf("wrapped item height = %v, want 20 (two 10px lines)", wrapped.H)
	}
	if !oracleClose(first.H, wrapped.H) {
		t.Fatalf("stretched item height = %v, want %v", first.H, wrapped.H)
	}
	if !oracleClose(third.H, wrapped.H) {
		t.Fatalf("stretched item height = %v, want %v", third.H, wrapped.H)
	}
	if !oracleClose(container.H, 20) {
		t.Fatalf("flex container height = %v, want 20", container.H)
	}
}

func TestTableCaptionWidthFollowsTable(t *testing.T) {
	arena := oracleSession(t, `<html><body style="margin:0">
<table style="border-collapse:collapse; font-size:10px">
  <caption style="padding:8px">Aa Bb Cc Dd Ee</caption>
  <tr><td style="border:1px solid #333; padding:8px 12px">N</td><td style="border:1px solid #333; padding:8px 12px">T</td></tr>
</table>
</body></html>`, 800, 600)

	table := oracleNode(t, arena, 0, "table")
	caption := oracleNode(t, arena, 0, "caption")

	tableBorderW := table.W + table.BorderLeft + table.BorderRight
	if math.Abs(float64(caption.BorderW()-tableBorderW)) > 1 {
		t.Fatalf("caption border width = %v, want table border width %v", caption.BorderW(), tableBorderW)
	}
	if caption.BorderW() > 100 {
		t.Fatalf("caption border width = %v, must not fill the 800px containing block", caption.BorderW())
	}
	if caption.H < 2*12 {
		t.Fatalf("caption height = %v, want at least two 12px lines", caption.H)
	}
	cell := oracleNode(t, arena, 0, "td")
	wantTop := caption.Y + caption.BorderH()
	if math.Abs(float64(cell.Y-wantTop)) > 1 {
		t.Fatalf("first row y = %v, want caption bottom %v", cell.Y, wantTop)
	}
}

func TestFieldsetLegendSitsOnBorderAndShrinks(t *testing.T) {
	arena := oracleSession(t, `<html><body style="margin:0">
<fieldset style="border:2px solid #000; padding:20px; margin:0; font-size:10px">
  <legend style="padding:0 10px">Legend</legend>
  <div style="height:30px; margin:10px 0"></div>
</fieldset>
</body></html>`, 800, 600)

	fieldset := oracleNode(t, arena, 0, "fieldset")
	legend := oracleNode(t, arena, 0, "legend")
	row := oracleNode(t, arena, 0, "div")

	if !oracleClose(legend.Y, fieldset.Y) {
		t.Fatalf("legend y = %v, want fieldset border top %v", legend.Y, fieldset.Y)
	}
	if !oracleClose(legend.BorderW(), 50) {
		t.Fatalf("legend border width = %v, want 50 (30 text + 20 padding)", legend.BorderW())
	}
	if legend.BorderW() >= fieldset.W {
		t.Fatalf("legend border width = %v must shrink below fieldset width %v", legend.BorderW(), fieldset.W)
	}
	wantRowTop := legend.Y + legend.BorderH() + 20 + 10
	if !oracleClose(row.Y, wantRowTop) {
		t.Fatalf("first row y = %v, want %v (legend bottom + padding + margin)", row.Y, wantRowTop)
	}
	fieldsetBottom := fieldset.Y + fieldset.BorderH()
	wantBottom := row.Y + row.H + 10 + 20 + 2
	if !oracleClose(fieldsetBottom, wantBottom) {
		t.Fatalf("fieldset bottom = %v, want %v", fieldsetBottom, wantBottom)
	}
}
