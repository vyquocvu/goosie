package css_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/paint"
)

func TestResolveTransformAtOffsetsOriginByBoxPosition(t *testing.T) {
	funcs := []css.TransformFunc{{Name: "scale", Args: []float32{2, 2}}}
	origin := css.DefaultTransformOrigin()

	local := paint.ResolveTransform(funcs, origin, 40, 20)
	placed := paint.ResolveTransformAt(funcs, origin, 100, 50, 40, 20)

	if x, y := local.TransformPoint(0, 0); x != -20 || y != -10 {
		t.Errorf("local top-left = (%v, %v), want (-20, -10)", x, y)
	}
	if x, y := placed.TransformPoint(100, 50); x != 80 || y != 40 {
		t.Errorf("placed top-left = (%v, %v), want (80, 40)", x, y)
	}
	if x, y := placed.TransformPoint(120, 60); x != 120 || y != 60 {
		t.Errorf("placed center = (%v, %v), want unchanged (120, 60)", x, y)
	}
	if x, y := placed.TransformPoint(140, 70); x != 160 || y != 80 {
		t.Errorf("placed bottom-right = (%v, %v), want (160, 80)", x, y)
	}
}
