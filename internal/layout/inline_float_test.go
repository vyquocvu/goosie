package layout

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

func testBlockStyle() *style.ComputedStyle {
	return &style.ComputedStyle{Display: style.DisplayBlock}
}

func testFloatStyle() *style.ComputedStyle {
	return &style.ComputedStyle{Display: style.DisplayBlock, Float: style.FloatLeft}
}

func addTestObject(a *Arena, parent ObjectID, s *style.ComputedStyle) ObjectID {
	id, obj := a.Alloc()
	obj.Style = s
	a.Link(parent, id)
	return id
}

func addTestFloat(a *Arena, parent ObjectID, x, y, w, h float32) ObjectID {
	id := addTestObject(a, parent, testFloatStyle())
	obj := a.Get(id)
	obj.Node = &dom.Node{Type: dom.NodeElement, Data: "div"}
	obj.X, obj.Y, obj.W, obj.H = x, y, w, h
	return id
}

func TestCollectFloatIntrusionsFindsSiblingSubtreeFloat(t *testing.T) {
	a := NewArena()
	a.Get(rootID).Style = testBlockStyle()
	addTestFloat(a, rootID, 10, 0, 100, 20)
	mid := addTestObject(a, rootID, testBlockStyle())
	inner := addTestObject(a, mid, testBlockStyle())
	target := addTestObject(a, inner, testBlockStyle())

	got := collectFloatIntrusions(a, target)
	if len(got) != 1 {
		t.Fatalf("intrusions = %d, want 1", len(got))
	}
	if got[0].x0 != 10 || got[0].x1 != 110 || got[0].y1 != 20 || !got[0].isLeft {
		t.Errorf("intrusion = %+v", got[0])
	}
}

func TestCollectFloatIntrusionsStopsAtNewFormattingContext(t *testing.T) {
	a := NewArena()
	a.Get(rootID).Style = testBlockStyle()
	fc := addTestObject(a, rootID, testBlockStyle())
	a.Get(fc).Style.FlowRoot = true
	addTestFloat(a, fc, 0, 0, 50, 10)
	target := addTestObject(a, rootID, testBlockStyle())

	if got := collectFloatIntrusions(a, target); len(got) != 0 {
		t.Errorf("intrusions across a formatting context = %d, want 0", len(got))
	}
}

func TestCollectFloatIntrusionsSkipsOutOfFlowFloat(t *testing.T) {
	a := NewArena()
	a.Get(rootID).Style = testBlockStyle()
	f := addTestFloat(a, rootID, 0, 0, 50, 10)
	a.Get(f).flags |= flagOutOfFlow
	target := addTestObject(a, rootID, testBlockStyle())

	if got := collectFloatIntrusions(a, target); len(got) != 0 {
		t.Errorf("out-of-flow intrusions = %d, want 0", len(got))
	}
}

func TestSubtreeHasFloatMemo(t *testing.T) {
	a := NewArena()
	a.Get(rootID).Style = testBlockStyle()
	plain := addTestObject(a, rootID, testBlockStyle())
	holder := addTestObject(a, rootID, testBlockStyle())
	addTestFloat(a, holder, 0, 0, 10, 10)

	if !a.subtreeHasFloat(rootID) {
		t.Error("root subtree should report a float")
	}
	if a.subtreeHasFloat(plain) {
		t.Error("float-free subtree reported a float")
	}
	if !a.subtreeHasFloat(holder) {
		t.Error("float holder should report a float")
	}
}

func BenchmarkCollectFloatIntrusionsWideFloatFree(b *testing.B) {
	for n := 0; n < b.N; n++ {
		a := NewArena()
		a.Get(rootID).Style = testBlockStyle()
		ids := []ObjectID{rootID}
		for i := 0; i < 150; i++ {
			col := addTestObject(a, rootID, testBlockStyle())
			ids = append(ids, col)
			for j := 0; j < 20; j++ {
				ids = append(ids, addTestObject(a, col, testBlockStyle()))
			}
		}
		for _, id := range ids {
			collectFloatIntrusions(a, id)
		}
	}
}
