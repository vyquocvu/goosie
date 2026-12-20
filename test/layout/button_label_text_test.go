package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

// qc:BR-335
func TestButtonIntrinsicLabelSkipsStyleText(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<button id="styled" style="font:14px Arial"><style>.unused{color:red;background:blue}</style>Go</button>
<button id="plain" style="font:14px Arial">Go</button>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	styled := findByID(session.Arena, "styled")
	plain := findByID(session.Arena, "plain")
	if styled == nil || plain == nil {
		t.Fatal("missing buttons")
	}
	if styled.W < 1 || styled.W > 200 {
		t.Errorf("styled button width = %v, want the rendered label's width, not the stylesheet text", styled.W)
	}
	if styled.W != plain.W {
		t.Errorf("styled button width = %v, plain = %v; a <style> child must not feed the button label", styled.W, plain.W)
	}
}
