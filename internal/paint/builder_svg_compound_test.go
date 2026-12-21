package paint

import (
	"math"
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
)

func fillCoversPixel(list *List, x, y int32) bool {
	for _, cmd := range list.cmds {
		if cmd.Kind != CmdFill {
			continue
		}
		if x >= cmd.Rect.X0 && x < cmd.Rect.X1 && y >= cmd.Rect.Y0 && y < cmd.Rect.Y1 {
			return true
		}
	}
	return false
}

func TestPaintSVGFilledPathHonorsHoles(t *testing.T) {
	outer := []float32{0, 0, 40, 0, 40, 40, 0, 40}
	innerOpposite := []float32{10, 10, 10, 30, 30, 30, 30, 10}
	innerSame := []float32{10, 10, 30, 10, 30, 30, 10, 30}

	b1 := &Builder{list: NewList(0), scale: 1}
	b1.paintSVGFilledPath([][]float32{outer, innerOpposite}, frame.RGB(255, 0, 0), 1, false)
	if !fillCoversPixel(b1.list, 5, 20) {
		t.Fatal("expected ring exterior pixel to be filled (nonzero opposite winding)")
	}
	if fillCoversPixel(b1.list, 20, 20) {
		t.Fatal("expected hole center pixel to remain unfilled (nonzero opposite winding)")
	}

	b2 := &Builder{list: NewList(0), scale: 1}
	b2.paintSVGFilledPath([][]float32{outer, innerSame}, frame.RGB(255, 0, 0), 1, true)
	if !fillCoversPixel(b2.list, 5, 20) {
		t.Fatal("expected ring exterior pixel to be filled (evenodd)")
	}
	if fillCoversPixel(b2.list, 20, 20) {
		t.Fatal("expected hole center pixel to remain unfilled (evenodd)")
	}
}

func TestFlattenSVGArcUsesTranslatedCenter(t *testing.T) {
	pts := flattenSVGArc([2]float32{100, 50}, 20, 20, 0, false, true, [2]float32{120, 70})
	if len(pts) == 0 {
		t.Fatal("expected arc points")
	}
	for i, p := range pts {
		dist := math.Hypot(float64(p[0]-100), float64(p[1]-70))
		if math.Abs(dist-20) > 1.0 {
			t.Fatalf("point %d (%v,%v) not on arc circle centered at (100,70): dist=%.2f", i, p[0], p[1], dist)
		}
	}
}

func TestParseSVGPathGluedArcFlags(t *testing.T) {
	segs := parseSVGPath("M100 100a50,50 0 10100,0Z")
	if len(segs) != 1 || len(segs[0]) < 10 {
		t.Fatalf("expected single flattened arc segment, got %d segs (first len %d)", len(segs), len(segs[0]))
	}
}
