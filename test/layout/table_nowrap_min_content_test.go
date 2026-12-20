package layout_test

import "testing"

const tableNowrapMinContentHTML = `<html><head><style>
body { margin: 0; }
table { border-collapse: collapse; }
td { padding: 0; }
</style></head><body>
<table><tr><td id="intrinsic" style="white-space:nowrap">aaaa bbbb cccc dddd</td><td>x</td></tr></table>
<table style="width:120px"><tr><td id="constrained" style="white-space:nowrap">aaaa bbbb cccc dddd</td><td>y</td></tr></table>
</body></html>`

func TestTableNowrapColumnKeepsMaxContentAsMinimum(t *testing.T) {
	arena := controlMetricsSession(t, tableNowrapMinContentHTML, 800)
	intrinsic := findByID(arena, "intrinsic")
	constrained := findByID(arena, "constrained")
	if intrinsic == nil || constrained == nil {
		t.Fatal("missing cell")
	}
	if !almostEqual(constrained.BorderW(), intrinsic.BorderW()) {
		t.Errorf("nowrap column in a constrained table = %v, want its max-content %v", constrained.BorderW(), intrinsic.BorderW())
	}
}
