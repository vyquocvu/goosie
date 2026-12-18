package layout_test

import "testing"

const closedDetailsHTML = `<html><head><style>
body { margin: 0; }
p { margin: 0; }
</style></head><body>
<details id="closed"><summary id="s1">Tests</summary><p id="hidden">hidden text</p></details>
<details id="open" open><summary id="s2">Open</summary><p id="shown">shown text</p></details>
<div id="after">after</div>
</body></html>`

func TestClosedDetailsKeepsOnlySummaryHeight(t *testing.T) {
	arena := controlMetricsSession(t, closedDetailsHTML, 800)
	closed := findByID(arena, "closed")
	open := findByID(arena, "open")
	summary := findByID(arena, "s1")
	after := findByID(arena, "after")
	if closed == nil || open == nil || summary == nil || after == nil {
		t.Fatal("missing box")
	}
	if !almostEqual(closed.BorderH(), summary.BorderH()) {
		t.Errorf("closed details height = %v, want summary height %v", closed.BorderH(), summary.BorderH())
	}
	if want := closed.Y + closed.BorderH() + open.BorderH(); !almostEqual(after.Y, want) {
		t.Errorf("following block Y = %v, want %v", after.Y, want)
	}
}
