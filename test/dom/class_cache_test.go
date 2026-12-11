package dom_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestClassListReusesSplitUntilClassAttributeChanges(t *testing.T) {
	n := dom.NewDocument().NewElement("div")
	n.SetAttribute("class", "alpha beta")

	first := n.ClassList()
	second := n.ClassList()
	if len(first) != 2 || first[0] != "alpha" || first[1] != "beta" {
		t.Fatalf("ClassList = %q, want [alpha beta]", first)
	}
	if len(second) != 2 || &first[0] != &second[0] {
		t.Fatalf("ClassList re-split an unchanged attribute: %q then %q", first, second)
	}

	n.SetAttribute("class", "gamma")
	if got := n.ClassList(); len(got) != 1 || got[0] != "gamma" {
		t.Fatalf("ClassList after SetAttribute = %q, want [gamma]", got)
	}

	n.SetAttributeNS("", "class", "delta epsilon")
	if got := n.ClassList(); len(got) != 2 || got[0] != "delta" || got[1] != "epsilon" {
		t.Fatalf("ClassList after SetAttributeNS = %q, want [delta epsilon]", got)
	}

	n.RemoveAttribute("class")
	if got := n.ClassList(); got != nil {
		t.Fatalf("ClassList after RemoveAttribute = %q, want nil", got)
	}
}
