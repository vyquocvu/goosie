package browser

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/ax"
)

func axFixture() []ax.Node {
	return []ax.Node{{
		Role: ax.RoleDocument, DOMNodeID: 1,
		X0: 0, Y0: 100, X1: 800, Y1: 2100,
		Children: []ax.Node{{
			Role: ax.RoleLink, DOMNodeID: 2, Label: "target",
			X0: 10, Y0: 210, X1: 110, Y1: 230,
		}},
	}}
}

func TestAXShifterDeltaShiftMatchesFreshShift(t *testing.T) {
	nodes := axFixture()
	var shifter AXShifter

	got := shifter.Shift(nodes, 1, 0, 110)
	if len(got) != 1 || len(got[0].Children) != 1 {
		t.Fatalf("shifted tree shape = %+v", got)
	}
	if child := got[0].Children[0]; child.Y0 != 100 || child.Y1 != 120 {
		t.Fatalf("child Y after shift 110 = %v..%v, want 100..120", child.Y0, child.Y1)
	}
	if nodes[0].Children[0].Y0 != 210 {
		t.Fatalf("source tree mutated: child Y0 = %v, want 210", nodes[0].Children[0].Y0)
	}

	got = shifter.Shift(nodes, 1, 0, 768)
	if child := got[0].Children[0]; child.Y0 != -558 || child.Y1 != -538 {
		t.Fatalf("child Y after delta shift to 768 = %v..%v, want -558..-538", child.Y0, child.Y1)
	}
	fresh := ShiftAXTree(nodes, 0, 768)
	if got[0].Y0 != fresh[0].Y0 || got[0].Children[0].Y0 != fresh[0].Children[0].Y0 {
		t.Fatalf("delta-shifted tree %+v differs from fresh shift %+v", got[0], fresh[0])
	}

	zero := shifter.Shift(nodes, 1, 0, 0)
	if zero[0].Children[0].Y0 != 210 {
		t.Fatalf("zero-offset child Y0 = %v, want 210", zero[0].Children[0].Y0)
	}
	got = shifter.Shift(nodes, 1, 5, 50)
	if child := got[0].Children[0]; child.X0 != 5 || child.Y0 != 160 {
		t.Fatalf("child after zero-then-shift = %v,%v, want 5,160", child.X0, child.Y0)
	}
	if nodes[0].Children[0].Y0 != 210 || nodes[0].Children[0].X0 != 10 {
		t.Fatalf("source tree mutated after zero-then-shift: %+v", nodes[0].Children[0])
	}

	other := axFixture()
	other[0].Children[0].Label = "rebuilt"
	got = shifter.Shift(other, 2, 0, 10)
	if got[0].Children[0].Label != "rebuilt" || got[0].Children[0].Y0 != 200 {
		t.Fatalf("generation change did not rebuild: %+v", got[0].Children[0])
	}
}
