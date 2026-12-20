package layout_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/layout"
)

func TestOverflowWrapBreaksWideWords(t *testing.T) {
	long := strings.Repeat("a", 40)
	page := func(decl string) *layout.Arena {
		return session(t, `<html><body style="margin:0"><p id="p" style="width:60px;margin:0;`+decl+`">`+long+`</p></body></html>`, 800)
	}
	normal := findByID(page(""), "p")
	if normal == nil {
		t.Fatal("missing paragraph")
	}
	if normal.H > 20 {
		t.Errorf("default overflow-wrap H = %v, want one overflowing line", normal.H)
	}
	for _, decl := range []string{"overflow-wrap:break-word", "overflow-wrap:anywhere", "word-wrap:break-word"} {
		p := findByID(page(decl), "p")
		if p == nil {
			t.Fatalf("missing paragraph for %q", decl)
		}
		if p.H < 3*normal.H {
			t.Errorf("%s H = %v, want wrapped over several lines (normal %v)", decl, p.H, normal.H)
		}
	}
}
