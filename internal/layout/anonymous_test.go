package layout

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestIsWhitespaceText(t *testing.T) {
	node1 := &dom.Node{Type: dom.NodeText, DataContent: "   \n\t "}
	if !isWhitespaceText(&Object{Node: node1}) {
		t.Error("expected space-only text node object to be recognized as whitespace")
	}

	node2 := &dom.Node{Type: dom.NodeText, DataContent: " hello "}
	if isWhitespaceText(&Object{Node: node2}) {
		t.Error("expected non-whitespace text node object not to be recognized as whitespace")
	}
}
