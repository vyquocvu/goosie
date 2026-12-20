package css_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func xmlElement(doc *dom.Document, name, namespaceURI string) *dom.Node {
	n := doc.NewElement(name)
	n.Namespace = dom.NSOther
	n.NamespaceURI = namespaceURI
	return n
}

func TestNamespaceSelectorsOnXML(t *testing.T) {
	doc := dom.NewDocument()
	doc.IsXML = true
	const ns = "urn:example"
	el := xmlElement(doc, "coreProperties", ns)
	el.SetAttributeNS(ns, "lang", "en")
	plain := xmlElement(doc, "coreProperties", "")
	plain.SetAttributeNS("", "lang", "fr")

	cases := []struct {
		selector string
		node     *dom.Node
		want     bool
	}{
		{"coreProperties", el, true},
		{"*|coreProperties", el, true},
		{"|coreProperties", el, false},
		{"coreProperties", plain, true},
		{"|coreProperties", plain, true},
		{"*|coreProperties", plain, true},
		{"[lang]", el, false},
		{"[*|lang]", el, true},
		{"[|lang]", el, false},
		{"[|lang]", plain, true},
		{"[*|lang]", plain, true},
	}
	for _, tc := range cases {
		sels, err := css.ParseSelectorList(tc.selector)
		if err != nil {
			t.Fatalf("ParseSelectorList(%q): %v", tc.selector, err)
		}
		if got := sels[0].Matches(tc.node); got != tc.want {
			t.Fatalf("%q.Matches(%s) = %v, want %v", tc.selector, tc.node.Data, got, tc.want)
		}
	}

	for _, invalid := range []string{"cp|coreProperties", "[xml|lang]"} {
		if _, err := css.ParseSelectorList(invalid); err == nil {
			t.Fatalf("ParseSelectorList(%q) accepted an undeclared namespace prefix", invalid)
		}
	}
}

func TestAnyNamespaceAttributeOnSVG(t *testing.T) {
	doc := dom.NewDocument()
	svg := xmlElement(doc, "svg", "http://www.w3.org/2000/svg")
	href := xmlElement(doc, "a", "http://www.w3.org/2000/svg")
	href.SetAttributeNS("http://www.w3.org/1999/xlink", "xlink:href", "#x")
	svg.AppendChild(href)

	sels, err := css.ParseSelectorList("[*|href]")
	if err != nil {
		t.Fatalf("ParseSelectorList([*|href]): %v", err)
	}
	if !sels[0].Matches(href) {
		t.Fatal("[*|href] did not match the xlink:href attribute")
	}
}
