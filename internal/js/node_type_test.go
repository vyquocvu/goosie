package js

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestDomNodeTypeAllVariants(t *testing.T) {
	if got := domNodeType(dom.NodeElement); got != NodeTypeElement {
		t.Errorf("NodeElement = %d", got)
	}
	if got := domNodeType(dom.NodeText); got != NodeTypeText {
		t.Errorf("NodeText = %d", got)
	}
	if got := domNodeType(dom.NodeComment); got != NodeTypeComment {
		t.Errorf("NodeComment = %d", got)
	}
	if got := domNodeType(dom.NodeDocument); got != NodeTypeDocument {
		t.Errorf("NodeDocument = %d", got)
	}
	if got := domNodeType(dom.NodeDoctype); got != NodeTypeDocumentType {
		t.Errorf("NodeDoctype = %d", got)
	}
	if got := domNodeType(dom.NodeDocumentFragment); got != NodeTypeDocumentFragment {
		t.Errorf("NodeDocumentFragment = %d", got)
	}
	if got := domNodeType(dom.NodeType(255)); got != 0 {
		t.Errorf("unknown node type = %d", got)
	}
}
