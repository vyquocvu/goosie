package layout

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestTableSpanClampsPerHTMLSpec(t *testing.T) {
	doc, err := dom.ParseBounded(`<!doctype html><table><col id="c" span="4294967295"><tr><td id="d" colspan="5000" rowspan="99999">x</td></tr></table>`,
		dom.ParseLimits{Nodes: 100, Depth: 32, Attributes: 32, AttributeBytes: 4096})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	a := NewArena()
	colID, colObj := a.Alloc()
	colObj.Node = doc.ElementByID("c")
	cellID, cellObj := a.Alloc()
	cellObj.Node = doc.ElementByID("d")

	if got := tableSpan(a, colID, "span"); got != 1000 {
		t.Fatalf("col span = %d, want 1000", got)
	}
	if got := tableSpan(a, cellID, "colspan"); got != 1000 {
		t.Fatalf("td colspan = %d, want 1000", got)
	}
	if got := tableSpan(a, cellID, "rowspan"); got != 65534 {
		t.Fatalf("td rowspan = %d, want 65534", got)
	}
}
