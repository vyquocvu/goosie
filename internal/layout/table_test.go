package layout

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/style"
)

func TestSumOf(t *testing.T) {
	slice := []float32{10.5, 20.25, 30.25}
	if got := sumOf(slice); got != 61.0 {
		t.Errorf("sumOf = %f, want 61.0", got)
	}

	if got := sumOf(nil); got != 0 {
		t.Errorf("sumOf(nil) = %f, want 0", got)
	}
}

func TestIsTableStructure(t *testing.T) {
	if !isTableStructure(&style.ComputedStyle{Display: style.DisplayTable}) {
		t.Error("expected DisplayTable to be recognized as table structure")
	}
	if !isTableStructure(&style.ComputedStyle{Display: style.DisplayTableRow}) {
		t.Error("expected DisplayTableRow to be recognized as table structure")
	}
	if isTableStructure(&style.ComputedStyle{Display: style.DisplayBlock}) {
		t.Error("expected DisplayBlock not to be recognized as table structure")
	}
}

func TestDeclaredOuterW(t *testing.T) {
	s1 := &style.ComputedStyle{}
	if w := declaredOuterW(s1); w != 0 {
		t.Errorf("declaredOuterW(empty) = %f, want 0", w)
	}
}

func TestCellByRef(t *testing.T) {
	cells := []tableCell{
		{id: 10},
		{id: 20},
	}
	c := cellByRef(cells, 20)
	if c == nil || c.id != 20 {
		t.Error("cellByRef failed to find cell with ID 20")
	}

	missing := cellByRef(cells, 99)
	if missing != nil {
		t.Error("cellByRef should return nil for non-existent cell ID")
	}
}

func TestCollapsedTableColumnsEmptyArena(t *testing.T) {
	a := NewArena()
	id, _ := a.Alloc()
	cols := collapsedTableColumns(a, id, 5)
	if len(cols) != 0 {
		t.Errorf("collapsedTableColumns len = %d, want 0 for empty children", len(cols))
	}
}

func TestCellSpecifiedWidth(t *testing.T) {
	a := NewArena()
	s := &style.ComputedStyle{}
	w := cellSpecifiedWidth(a, s, 500)
	if w != 0 {
		t.Errorf("cellSpecifiedWidth = %f, want 0", w)
	}
}

func TestOuterAndLastRowBorderEmpty(t *testing.T) {
	a := NewArena()
	id, _ := a.Alloc()
	w, s := outerBorder(a, id, nil, 0)
	if w != 0 || s != nil {
		t.Errorf("outerBorder = %f, %v", w, s)
	}

	lw, ls := lastRowBorder(a, id, nil, 0)
	if lw != 0 || ls != nil {
		t.Errorf("lastRowBorder = %f, %v", lw, ls)
	}
}

func TestMeasureInlineContentEmpty(t *testing.T) {
	a := NewArena()
	id, _ := a.Alloc()
	minW, maxW := measureInlineContent(a, id)
	if minW != 0 || maxW != 0 {
		t.Errorf("measureInlineContent = (%f, %f), want (0, 0)", minW, maxW)
	}
}
