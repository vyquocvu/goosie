package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/layout"
)

func firstTextObj(a *layout.Arena, o *layout.Object) *layout.Object {
	for id := o.FirstKid; id != 0; id = a.Get(id).NextSibling {
		k := a.Get(id)
		if k.Node != nil && k.Node.Text() && k.W > 0 {
			return k
		}
		if sub := firstTextObj(a, k); sub != nil {
			return sub
		}
	}
	return nil
}

func checkTextWithin(t *testing.T, a *layout.Arena, o *layout.Object, minY, maxRight float32) int {
	t.Helper()
	count := 0
	for id := o.FirstKid; id != 0; id = a.Get(id).NextSibling {
		k := a.Get(id)
		if k.Node != nil && k.Node.Text() && k.W > 0 {
			count++
			if k.Y <= minY {
				t.Fatalf("expected nowrap text %q on next line: Y=%.1f minY=%.1f", k.Node.DataContent, k.Y, minY)
			}
			if k.X+k.W > maxRight+1 {
				t.Fatalf("nowrap text %q overflows box: [%.1f,%.1f] > %.1f", k.Node.DataContent, k.X, k.X+k.W, maxRight)
			}
		}
		count += checkTextWithin(t, a, k, minY, maxRight)
	}
	return count
}

func TestNowrapInlineSpanWrapsBeforeOverflowingLine(t *testing.T) {
	arena := sessionH(t, `<!doctype html><html><body style="margin:0;font-size:14px">
<div id="box" style="width:200px">
  <span id="lead">mot hai ba bon nam</span>
  <span id="tail" style="white-space:nowrap">[ <a id="lnk" href="#">Đọc tiếp</a> ]</span>
</div>
</body></html>`, 400, 200)
	box, lead, tail := findByID(arena, "box"), findByID(arena, "lead"), findByID(arena, "tail")
	if box == nil || lead == nil || tail == nil {
		t.Fatalf("missing nodes: box=%v lead=%v tail=%v", box, lead, tail)
	}
	leadWord := firstTextObj(arena, lead)
	if leadWord == nil {
		t.Fatal("missing text inside lead")
	}
	count := checkTextWithin(t, arena, tail, leadWord.Y, box.X+box.W)
	if count == 0 {
		t.Fatal("expected non-empty text inside nowrap tail")
	}
}
