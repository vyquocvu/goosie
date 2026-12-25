package engine_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/paint"
)

func TestBorderAreaClipPaintsRingOnly(t *testing.T) {
	s, err := engine.NewSession(`<html><body style="margin:0;"><div style="border: 20px solid transparent; background: green; background-clip: border-area; padding: 10px; width: 100px; height: 50px;">x</div></body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}
	dl, err := s.PaintChecked(1)
	if err != nil {
		t.Fatal(err)
	}
	var fills []paint.DisplayCmd
	for _, cmd := range dl.All() {
		if cmd.Kind == paint.CmdFill {
			fills = append(fills, cmd)
		}
	}
	if len(fills) != 1 {
		t.Fatalf("fills = %v, want one ring-clipped fill", fills)
	}
	ring := fills[0].Ring
	if ring == nil {
		t.Fatal("fill has no ring clip (paints inside the ring)")
	}
	if got := ring.Outer.String(); got != "Rect(0,0 160x110)" {
		t.Errorf("ring outer = %s, want border box Rect(0,0 160x110)", got)
	}
	if got := ring.Inner.String(); got != "Rect(20,20 120x70)" {
		t.Errorf("ring inner = %s, want padding box Rect(20,20 120x70)", got)
	}
}
