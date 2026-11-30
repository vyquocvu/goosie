package dom_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestGetElementByIdWithAnEmptyIDReturnsNil(t *testing.T) {
	doc := dom.NewDocument()
	body := doc.NewElement("body")
	doc.Node.AppendChild(body)
	if got := doc.ElementByID(""); got != nil {
		t.Fatalf("ElementByID(\"\") = %v, want nil", got)
	}
	withID := doc.NewElement("div")
	withID.SetAttribute("id", "x")
	body.AppendChild(withID)
	if got := doc.ElementByID("x"); got != withID {
		t.Fatalf("ElementByID(\"x\") = %v, want the div", got)
	}
}
