package frame_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
)

func TestExpandedCornersGrowEveryDeclaredRadius(t *testing.T) {
	c := frame.Corners{
		TL: frame.Radius{X: 10, Y: 20},
		TR: frame.Radius{X: 4, Y: 4},
		BR: frame.Radius{X: 8, Y: 8},
	}
	got := c.Expanded(6)
	want := frame.Corners{
		TL: frame.Radius{X: 16, Y: 26},
		TR: frame.Radius{X: 10, Y: 10},
		BR: frame.Radius{X: 14, Y: 14},
	}
	if got != want {
		t.Errorf("Expanded(6) = %+v, want %+v", got, want)
	}
	if got.BL != (frame.Radius{}) {
		t.Errorf("a square corner grew to %+v: spread must not invent a curve", got.BL)
	}
}

func TestExpandedCornersClampAtZero(t *testing.T) {
	c := frame.Corners{TL: frame.Radius{X: 3, Y: 10}}
	got := c.Expanded(-6)
	if got.TL != (frame.Radius{Y: 4}) {
		t.Errorf("Expanded(-6) = %+v, want the X radius clamped to zero and Y at 4", got.TL)
	}
}
