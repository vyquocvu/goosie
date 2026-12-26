package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/layout"
)

func TestTableVisibilityCollapseRowAndGroup(t *testing.T) {
	html := `<!doctype html><html><body style="margin:0">
<table id="t1" style="border-collapse:collapse">
  <tr><td style="width:40px;height:20px;padding:0">A</td><td style="width:50px;height:20px;padding:0">B</td></tr>
  <tr id="collapsed-row" style="visibility:collapse"><td style="height:30px;padding:0">C</td><td style="height:30px;padding:0">D</td></tr>
  <tr><td style="height:20px;padding:0">E</td><td style="height:20px;padding:0">F</td></tr>
</table>
<table id="t2" style="border-collapse:collapse">
  <tbody><tr><td style="width:40px;height:20px;padding:0">A</td></tr></tbody>
  <tbody id="collapsed-group" style="visibility:collapse"><tr><td style="height:35px;padding:0">B</td></tr></tbody>
  <tbody><tr><td style="height:20px;padding:0">C</td></tr></tbody>
</table>
</body></html>`
	arena := controlMetricsSession(t, html, 800)
	t1 := findObjByID(arena, "t1")
	t2 := findObjByID(arena, "t2")
	row := findObjByID(arena, "collapsed-row")
	if t1 == nil || t2 == nil || row == nil {
		t.Fatalf("missing table objects: t1=%v t2=%v row=%v", t1, t2, row)
	}
	if got := t1.H; got != 40 {
		t.Errorf("t1 height = %v, want 40 (collapsed row should take 0 height)", got)
	}
	if got := row.H; got != 0 {
		t.Errorf("collapsed row height = %v, want 0", got)
	}
	if got := t2.H; got != 40 {
		t.Errorf("t2 height = %v, want 40 (collapsed tbody should take 0 height)", got)
	}
}

func TestTableVisibilityCollapseColumn(t *testing.T) {
	html := `<!doctype html><html><body style="margin:0">
<table id="t1" style="border-collapse:collapse">
  <colgroup><col style="visibility:collapse"><col></colgroup>
  <tr><td style="width:40px;height:20px;padding:0">A</td><td style="width:50px;height:20px;padding:0">B</td></tr>
</table>
</body></html>`
	arena := controlMetricsSession(t, html, 800)
	t1 := findObjByID(arena, "t1")
	if t1 == nil {
		t.Fatal("missing t1")
	}
	if got := t1.W; got != 50 {
		t.Errorf("t1 width = %v, want 50 (collapsed column should take 0 width)", got)
	}
}

func findObjByID(a *layout.Arena, id string) *layout.Object {
	for i := 1; i < len(a.Objects); i++ {
		o := &a.Objects[i]
		if o.Node != nil && o.Node.GetAttribute("id") == id {
			return o
		}
	}
	return nil
}
