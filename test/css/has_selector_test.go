package css_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func hasMatrixDocument() ([]*dom.Node, map[*dom.Node]string) {
	doc := dom.NewDocument()
	html := doc.NewElement("html")
	doc.Node.AppendChild(html)
	head := doc.NewElement("head")
	html.AppendChild(head)
	body := doc.NewElement("body")
	html.AppendChild(body)
	root := doc.NewElement("div")
	root.SetAttribute("id", "root")
	body.AppendChild(root)

	a1 := doc.NewElement("div")
	a1.SetAttribute("class", "a")
	a1.SetAttribute("id", "a1")
	root.AppendChild(a1)
	b1 := doc.NewElement("span")
	b1.SetAttribute("class", "b")
	b1.SetAttribute("id", "b1")
	a1.AppendChild(b1)

	a2 := doc.NewElement("div")
	a2.SetAttribute("class", "a")
	a2.SetAttribute("id", "a2")
	root.AppendChild(a2)
	c1 := doc.NewElement("p")
	c1.SetAttribute("class", "c")
	c1.SetAttribute("id", "c1")
	a2.AppendChild(c1)
	b2 := doc.NewElement("em")
	b2.SetAttribute("class", "b")
	b2.SetAttribute("id", "b2")
	c1.AppendChild(b2)

	x := doc.NewElement("div")
	x.SetAttribute("class", "x")
	x.SetAttribute("id", "x")
	root.AppendChild(x)
	a3 := doc.NewElement("div")
	a3.SetAttribute("class", "a")
	a3.SetAttribute("id", "a3")
	x.AppendChild(a3)

	list := doc.NewElement("ul")
	list.SetAttribute("id", "list")
	root.AppendChild(list)
	l1 := doc.NewElement("li")
	l1.SetAttribute("id", "l1")
	list.AppendChild(l1)
	l2 := doc.NewElement("li")
	l2.SetAttribute("class", "a")
	l2.SetAttribute("id", "l2")
	list.AppendChild(l2)
	l3 := doc.NewElement("li")
	l3.SetAttribute("id", "l3")
	list.AppendChild(l3)

	ids := map[*dom.Node]string{
		html: "HTML", head: "HEAD", body: "BODY",
		root: "root", a1: "a1", b1: "b1", a2: "a2", c1: "c1", b2: "b2",
		x: "x", a3: "a3", list: "list", l1: "l1", l2: "l2", l3: "l3",
	}
	var all []*dom.Node
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		if n.Element() {
			all = append(all, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(&doc.Node)
	return all, ids
}

func TestHasSelectorMatrixAgainstChromium(t *testing.T) {
	all, ids := hasMatrixDocument()
	cases := []struct {
		selector string
		valid    bool
		matches  string
	}{
		{":has(.a)", true, "HTML BODY root x list"},
		{":has(> .a)", true, "root x list"},
		{":has(+ .a)", true, "a1 l1"},
		{":has(~ .a)", true, "a1 l1"},
		{":has(.a .b)", true, "HTML BODY root"},
		{":has(.a > .b)", true, "HTML BODY root"},
		{":has(> .a .b)", true, "root"},
		{":has(+ .a .b)", true, "a1"},
		{":has(~ .a .b)", true, "a1"},
		{":not(:has(.a))", true, "HEAD a1 b1 a2 c1 b2 a3 l1 l2 l3"},
		{":has(:not(.a))", true, "HTML BODY root a1 a2 c1 list"},
		{":has(:has(.a))", false, ""},
		{":has(> a, > b)", true, ""},
		{":has(> .a, + .x)", true, "root a2 x list"},
		{":has(.a, .b)", true, "HTML BODY root a1 a2 c1 x list"},
		{":has()", false, ""},
		{":has(::before)", false, ""},
		{":has(.a, ::before)", false, ""},
		{":has(> ::before)", false, ""},
		{":has(:is(.a, ::before))", true, "HTML BODY root x list"},
		{":has( .a )", true, "HTML BODY root x list"},
		{":has(> .a, )", false, ""},
		{":has(:not(.a, .b))", true, "HTML BODY root a2 list"},
		{":has(*)", true, "HTML BODY root a1 a2 c1 x list"},
		{"div:has(> .a)", true, "root x"},
		{":has(.a):has(.b)", true, "HTML BODY root"},
		{":has(:not(:has(.a)))", false, ""},
		{":has(:is(:has(.a)))", true, ""},
		{":has(:is(:has(.a), .c))", true, "HTML BODY root a2"},
		{":has(:where(:has(.a)))", true, ""},
		{":HAS(.a)", true, "HTML BODY root x list"},
		{":has(> .a + .b)", true, ""},
		{":has(.a ~ .b)", true, ""},
		{":has(> :is(.a, .b))", true, "root a1 c1 x list"},
		{":has(> .a, > .x)", true, "root x list"},
		{":has(+ .a, ~ .x)", true, "a1 a2 l1"},
		{":has(> .a):has(+ .x)", true, ""},
		{":not(:has(> .a))", true, "HTML HEAD BODY a1 b1 a2 c1 b2 a3 l1 l2 l3"},
		{":is(:has(.a), .x)", true, "HTML BODY root x list"},
		{":has(:not(.a):not(.b))", true, "HTML BODY root a2 list"},
		{":has(> .a:not(.b))", true, "root x list"},
		{":has([id])", true, "HTML BODY root a1 a2 c1 x list"},
		{":has(> #a1 .b)", true, "root"},
		{":has( .a .b )", true, "HTML BODY root"},
		{":has(>  .a)", true, "root x list"},
		{":has(>> .a)", false, ""},
		{":has(.a >)", false, ""},
		{":has(:hover)", true, ""},
		{":has(:has(.a), .b)", false, ""},
		{":has( > .a)", true, "root x list"},
		{":has(+.a)", true, "a1 l1"},
		{":has(>.a)", true, "root x list"},
		{":has( > .a, > .b)", true, "root a1 c1 x list"},
		{":has(.a, .b, )", false, ""},
		{`:has([id="root"] .a)`, true, "HTML BODY"},
		{":has(> :has(.a))", false, ""},
		{":has(:where(:has(.a), .b))", true, "HTML BODY root a1 a2 c1"},
		{":has(:is(:is(:has(.a))))", true, ""},
		{":has(:not(:is(:has(.a))))", true, "HTML BODY root a1 a2 c1 x list"},
		{":has(:is(:has(.a), :has(.b)))", true, ""},
		{":has(:is(:not(:has(.a))))", true, ""},
		{":has(:not(:where(:has(.a))))", true, "HTML BODY root a1 a2 c1 x list"},
		{":has(:is(> .a))", true, ""},
		{":has(:not(> .a))", false, ""},
		{":nth-child(1 of :has(.a))", true, "HTML BODY root x"},
		{":has(:nth-child(1 of :has(.a)))", false, ""},
		{":has(.a)::before", true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.selector, func(t *testing.T) {
			list, err := css.ParseSelectorList(tc.selector)
			if !tc.valid {
				if err == nil {
					t.Fatalf("%q must be rejected", tc.selector)
				}
				return
			}
			if err != nil {
				t.Fatalf("%q must be accepted: %v", tc.selector, err)
			}
			var matched []string
			for _, n := range all {
				for _, sel := range list {
					if sel.Matches(n) {
						matched = append(matched, ids[n])
						break
					}
				}
			}
			if got := strings.Join(matched, " "); got != tc.matches {
				t.Errorf("%q matched %q, want %q", tc.selector, got, tc.matches)
			}
		})
	}
}

func TestHasSelectorSpecificityIsMaxOfArguments(t *testing.T) {
	cases := []struct {
		selector string
		a, b, c  int
	}{
		{":has(.item)", 0, 1, 0},
		{":has(#main)", 1, 0, 0},
		{":has(.a, #never)", 1, 0, 0},
		{":has(:is(#z, .q))", 1, 0, 0},
		{":has(> .item)", 0, 1, 0},
		{":has(> #main, .item)", 1, 0, 0},
	}
	for _, tc := range cases {
		a, b, c := css.ParseSelector(tc.selector).Specificity()
		if a != tc.a || b != tc.b || c != tc.c {
			t.Errorf("%q specificity = (%d, %d, %d), want (%d, %d, %d)", tc.selector, a, b, c, tc.a, tc.b, tc.c)
		}
	}
}
