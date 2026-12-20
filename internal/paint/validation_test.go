package paint

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
)

func TestValidationAdvance(t *testing.T) {
	b := &Builder{}
	var slot frame.FontSlot
	adv := b.validationAdvance(16, 'A', slot)
	if adv <= 0 {
		t.Errorf("validationAdvance('A') = %d, want > 0", adv)
	}
	ascent, descent := b.validationLineMetrics(16, slot)
	if ascent <= 0 || descent <= 0 {
		t.Errorf("validationLineMetrics = %d, %d, want both > 0", ascent, descent)
	}
}
