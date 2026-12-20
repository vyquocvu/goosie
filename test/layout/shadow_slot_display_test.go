package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

// qc:BR-337
func TestHiddenSlotDoesNotLayOutAssignedNodes(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<div id="host"><template shadowrootmode="open"><style>slot[name=menu]{display:none}</style><slot name="menu"></slot><slot></slot></template><div id="hidden" slot="menu">hidden</div><span id="shown">shown</span></div>
</body></html>`, nil, 800, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	if findByID(session.Arena, "host") == nil {
		t.Fatal("missing shadow host")
	}
	if obj := findByID(session.Arena, "hidden"); obj != nil && obj.W > 0 && obj.H > 0 {
		t.Errorf("assigned node in a display:none slot has a %vx%v box, want no box", obj.W, obj.H)
	}
	shown := findByID(session.Arena, "shown")
	if shown == nil || shown.W <= 0 {
		t.Fatal("assigned node in the default slot did not lay out")
	}
}
