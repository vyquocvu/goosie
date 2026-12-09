package layout

import (
	"testing"
)

func TestStrutSplitAndOfStrut(t *testing.T) {
	sm := ofStrut(10, 5, 20, 8, 16)
	if sm.asc != 10 || sm.desc != 5 {
		t.Errorf("ofStrut = %+v", sm)
	}

	above, below := strutSplit(10, 5, 20)
	if above != 12.5 || below != 7.5 {
		t.Errorf("strutSplit = (%f, %f), want (12.5, 7.5)", above, below)
	}
}
