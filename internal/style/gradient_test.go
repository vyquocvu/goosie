package style

import (
	"testing"
)

func TestGradientParseAndAngle(t *testing.T) {
	grad := parseGradient("linear-gradient(to right, red, blue)")
	if grad.Empty() {
		t.Error("expected non-empty gradient")
	}

	angle, ok := parseGradientAngle("45deg")
	if !ok || angle != 45 {
		t.Errorf("parseGradientAngle = %f, %v", angle, ok)
	}

	angle, ok = parseGradientAngle("to bottom")
	if !ok || angle != 180 {
		t.Errorf("parseGradientAngle(to bottom) = %f, %v", angle, ok)
	}
}
