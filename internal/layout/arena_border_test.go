package layout

import (
	"testing"
)

func TestObjectBorderDimensions(t *testing.T) {
	obj := &Object{
		W: 100, H: 50,
		BorderTop: 5, BorderBottom: 5, BorderLeft: 5, BorderRight: 5,
		PaddingTop: 10, PaddingBottom: 10, PaddingLeft: 10, PaddingRight: 10,
	}

	bw := obj.BorderW()
	if bw != 130 {
		t.Errorf("BorderW = %f, want 130", bw)
	}

	bh := obj.BorderH()
	if bh != 80 {
		t.Errorf("BorderH = %f, want 80", bh)
	}
}
