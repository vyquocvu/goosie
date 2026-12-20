package raster

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
)

func TestRasterizeTileNilDestination(t *testing.T) {
	dl := &paint.LayerDL{}
	bounds := frame.Rect{X0: 0, Y0: 0, X1: 100, Y1: 100}
	err := RasterizeTile(dl, bounds, nil, nil, nil, frame.Color(0))
	if err != ErrNilDestination {
		t.Errorf("RasterizeTile with nil destination error = %v, want %v", err, ErrNilDestination)
	}
}
