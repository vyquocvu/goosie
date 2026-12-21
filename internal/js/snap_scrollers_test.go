package js

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestCollectInitialSnapScrollersUsesFastProvider(t *testing.T) {
	doc, err := dom.ParseBounded(`<html><body><div><p>plain</p></div><section id="snap"></section></body></html>`, dom.ParseLimits{Nodes: 32, Depth: 8, Attributes: 16, AttributeBytes: 256})
	if err != nil {
		t.Fatalf("ParseBounded: %v", err)
	}
	var snapNode *dom.Node
	doc.Node.Walk(func(n *dom.Node) bool {
		if n.Element() && n.GetAttribute("id") == "snap" {
			snapNode = n
			return false
		}
		return true
	})
	if snapNode == nil {
		t.Fatal("snap node missing")
	}

	rt, err := New(Options{DOM: doc, URL: "https://example.test/"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	fullCalls := 0
	fastCalls := 0
	rt.SetStaticComputedStyleProvider(func(n *dom.Node) map[string]string {
		fullCalls++
		return map[string]string{"scroll-snap-type": "none"}
	})
	rt.SetScrollSnapTypeProvider(func(n *dom.Node) (string, bool) {
		fastCalls++
		if n == snapNode {
			return "y mandatory", true
		}
		return "none", true
	})

	got := rt.collectInitialSnapScrollers()
	if fullCalls != 0 {
		t.Fatalf("full staticComputedStyle calls = %d, want 0", fullCalls)
	}
	if fastCalls == 0 {
		t.Fatal("fast scrollSnapType provider was never called")
	}
	if len(got) != 1 || got[0] != snapNode {
		t.Fatalf("collectInitialSnapScrollers() = %v, want [%v]", got, snapNode)
	}
}
