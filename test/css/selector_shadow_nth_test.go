package css_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func TestNthChildCountsWithinAShadowRoot(t *testing.T) {
	doc := dom.NewDocument()
	host := doc.NewElement("div")
	doc.Node.AppendChild(host)
	sr := &dom.ShadowRoot{Host: host}
	host.ShadowRoot = sr

	style := doc.NewElement("style")
	first := doc.NewElement("div")
	first.SetAttribute("id", "first")
	second := doc.NewElement("div")
	sr.AppendChild(style)
	sr.AppendChild(first)
	sr.AppendChild(second)

	sel, err := css.ParseSelectorList("div:nth-child(2)")
	if err != nil {
		t.Fatalf("ParseSelectorList: %v", err)
	}
	if !sel[0].MatchesIndexed(first, css.NewSiblingIndex()) {
		t.Fatal("div:nth-child(2) did not select the second shadow child")
	}
	if sel[0].MatchesIndexed(second, css.NewSiblingIndex()) {
		t.Fatal("div:nth-child(2) selected the third shadow child")
	}
	if !sel[0].Matches(first) {
		t.Fatal("nth-child without an index must count shadow siblings too")
	}
}
