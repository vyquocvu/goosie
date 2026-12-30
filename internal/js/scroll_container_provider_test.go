package js

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestIsScrollContainerNodeUsesFastProvider(t *testing.T) {
	doc, err := dom.ParseBounded(`<html><body><div id="scroller"></div></body></html>`, dom.ParseLimits{Nodes: 32, Depth: 8, Attributes: 16, AttributeBytes: 256})
	if err != nil {
		t.Fatalf("ParseBounded: %v", err)
	}
	var scroller *dom.Node
	doc.Node.Walk(func(n *dom.Node) bool {
		if n.Element() && n.GetAttribute("id") == "scroller" {
			scroller = n
			return false
		}
		return true
	})
	if scroller == nil {
		t.Fatal("scroller node missing")
	}

	rt, err := New(Options{DOM: doc, URL: "https://example.test/"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	fullCalls := 0
	rt.SetComputedStyleProvider(func(n *dom.Node) map[string]string {
		fullCalls++
		return map[string]string{"overflow": "visible"}
	})
	rt.SetScrollContainerProvider(func(n *dom.Node) (bool, bool) {
		if n == scroller {
			return true, true
		}
		return false, true
	})

	if !rt.isScrollContainerNode(scroller) {
		t.Fatal("isScrollContainerNode(scroller) = false, want true from fast provider")
	}
	body := scroller.Parent
	if rt.isScrollContainerNode(body) {
		t.Fatal("isScrollContainerNode(body) = true, want false from fast provider")
	}
	if fullCalls != 0 {
		t.Fatalf("full computedStyle calls = %d, want 0", fullCalls)
	}

	rt.SetScrollContainerProvider(func(n *dom.Node) (bool, bool) {
		return false, false
	})
	if rt.isScrollContainerNode(scroller) {
		t.Fatal("isScrollContainerNode(scroller) = true after fast provider opted out, want fallback false")
	}
	if fullCalls == 0 {
		t.Fatal("full computedStyle provider was never called on fallback")
	}
}
