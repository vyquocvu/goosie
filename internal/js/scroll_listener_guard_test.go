package js

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestHasDispatchListenersSeesNodeAndWindowListeners(t *testing.T) {
	doc, err := dom.ParseBounded(`<html><body><div id="box"></div></body></html>`, dom.ParseLimits{Nodes: 32, Depth: 8, Attributes: 16, AttributeBytes: 256})
	if err != nil {
		t.Fatalf("ParseBounded: %v", err)
	}
	var body, box *dom.Node
	doc.Node.Walk(func(n *dom.Node) bool {
		if n.Element() && n.Data == "body" {
			body = n
		}
		if n.Element() && n.GetAttribute("id") == "box" {
			box = n
		}
		return true
	})
	if body == nil || box == nil {
		t.Fatal("fixture nodes missing")
	}
	rt, err := New(Options{DOM: doc, URL: "https://example.test/"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if rt.hasDispatchListeners(box, "scroll") {
		t.Fatal("scroll listeners reported before any registration")
	}
	dom.AddEventListener(body, "scroll", func(*dom.Event) {}, false)
	if !rt.hasDispatchListeners(box, "scroll") {
		t.Fatal("ancestor scroll listener not detected from descendant")
	}
	if rt.hasDispatchListeners(box, "scrollend") {
		t.Fatal("scrollend listeners reported without registration")
	}
	if _, err := rt.vm.RunString("window.addEventListener('scrollend', function () {})"); err != nil {
		t.Fatalf("RunString: %v", err)
	}
	if !rt.hasDispatchListeners(&doc.Node, "scrollend") {
		t.Fatal("window scrollend listener not detected at document target")
	}
}
