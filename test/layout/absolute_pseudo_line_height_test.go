package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/layout"
)

func TestAbsolutePseudoDoesNotGrowTheHeadingLine(t *testing.T) {
	arena, _ := sessionWithSheets(t, `<html><head><style>
body { margin: 0; font-size: 24px; line-height: 1.25; }
h3 { margin: 0; font-size: 24px; }
.heading-anchor::before, .heading-anchor::after { content: "#"; font-size: .75em; position: absolute; }
</style></head><body>
<h3 id="heading"><a class="heading-anchor" href="#heading">Function properties</a></h3>
</body></html>`, 1280)
	layout.Inline(arena, layout.ObjectID(1))

	heading := findByID(arena, "heading")
	if heading == nil {
		t.Fatal("heading not found")
	}
	if heading.H != 30 {
		t.Errorf("heading H = %v, want 30 (the 24px heading's own 1.25 line-height)", heading.H)
	}
}
