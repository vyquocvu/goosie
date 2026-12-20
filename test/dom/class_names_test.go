package dom_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestClassNamesSplitOnASCIIWhitespaceOnly(t *testing.T) {
	n := dom.NewDocument().NewElement("div")
	n.SetAttribute("class", " a\tb\n c\f d\r e ")

	got := n.ClassList()
	want := []string{"a", "b", "c", "d", "e"}
	if len(got) != len(want) {
		t.Fatalf("ClassList = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ClassList = %q, want %q", got, want)
		}
	}

	nbsp := dom.NewDocument().NewElement("div")
	nbsp.SetAttribute("class", "a\u00a0b")
	if got := nbsp.ClassList(); len(got) != 1 || got[0] != "a\u00a0b" {
		t.Fatalf("non-ASCII whitespace must stay inside one token, got %q", got)
	}
}

func TestElementsByClassNameRequiresEveryToken(t *testing.T) {
	doc := dom.NewDocument()
	body := doc.NewElement("body")
	body.SetAttribute("class", "a b")
	doc.Node.AppendChild(body)

	div := doc.NewElement("div")
	div.SetAttribute("class", "b c")
	body.AppendChild(div)

	span := doc.NewElement("span")
	span.SetAttribute("class", "\u00a0")
	body.AppendChild(span)

	joined := doc.NewElement("p")
	joined.SetAttribute("class", "a\u00a0b")
	body.AppendChild(joined)

	cases := []struct {
		query string
		want  []*dom.Node
	}{
		{"b a", []*dom.Node{body}},
		{"a b", []*dom.Node{body}},
		{"b", []*dom.Node{body, div}},
		{"\u00a0", []*dom.Node{span}},
		{"a", []*dom.Node{body}},
		{"a p", nil},
		{"", nil},
		{"   ", nil},
	}
	for _, tc := range cases {
		got := doc.ElementsByClassName(tc.query)
		if len(got) != len(tc.want) {
			t.Fatalf("ElementsByClassName(%q) = %d nodes, want %d", tc.query, len(got), len(tc.want))
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Fatalf("ElementsByClassName(%q)[%d] = %s, want %s", tc.query, i, got[i].Data, tc.want[i].Data)
			}
		}
	}
}

func TestElementsByClassNameFollowsAttributeChanges(t *testing.T) {
	doc := dom.NewDocument()
	body := doc.NewElement("body")
	body.SetAttribute("class", "a")
	doc.Node.AppendChild(body)
	div := doc.NewElement("div")
	body.AppendChild(div)

	if got := doc.ElementsByClassName("a b"); len(got) != 0 {
		t.Fatalf("query before the change matched %d nodes", len(got))
	}
	div.SetAttribute("class", "a b")
	if got := doc.ElementsByClassName("a b"); len(got) != 1 || got[0] != div {
		t.Fatalf("query after the change = %v, want the div", got)
	}
}

func TestElementsByClassNameFoldsASCIIOnlyInQuirksMode(t *testing.T) {
	doc := dom.NewDocument()
	doc.QuirksMode = true
	html := doc.NewElement("html")
	html.SetAttribute("class", "a A")
	doc.Node.AppendChild(html)
	body := doc.NewElement("body")
	body.SetAttribute("class", "a a")
	html.AppendChild(body)
	kelvin := doc.NewElement("div")
	kelvin.SetAttribute("class", "\u212a")
	body.AppendChild(kelvin)

	if got := doc.ElementsByClassName("A a"); len(got) != 2 || got[0] != html || got[1] != body {
		t.Fatalf("quirks query = %v, want html and body", got)
	}
	if got := doc.ElementsByClassName("\u212a"); len(got) != 1 || got[0] != kelvin {
		t.Fatalf("Unicode case must stay sensitive in quirks mode, got %v", got)
	}
	if got := doc.ElementsByClassName("k"); len(got) != 0 {
		t.Fatalf("Kelvin sign must not match ASCII k, got %v", got)
	}
}
