package layout

import (
	"testing"
)

func TestBaselineAscentDescent(t *testing.T) {
	asc, desc := baselineAscentDescent(10, 50, 5, 5, true)
	if asc != 15 || desc != 45 {
		t.Errorf("baselineAscentDescent = (%f, %f), want (15, 45)", asc, desc)
	}
}
