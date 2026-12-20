package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

func TestAnonymousTableCellCountsAnInlineImageLine(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<figure id="figure" style="display:table; margin:0"><img width="120" height="80" src="data:image/gif;base64,R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw=="><figcaption>caption</figcaption></figure>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	fig := findByID(session.Arena, "figure")
	if fig == nil {
		t.Fatal("missing figure")
	}
	if fig.H < 80 {
		t.Fatalf("figure height = %v, want at least the 80px image line", fig.H)
	}
}
