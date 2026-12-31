package js

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestTickDynamicScriptsDoesNotBlockOnFetch(t *testing.T) {
	doc, err := dom.ParseBounded(`<html><body><script id="s" src="/dyn.js"></script></body></html>`, dom.ParseLimits{Nodes: 32, Depth: 8, Attributes: 16, AttributeBytes: 256})
	if err != nil {
		t.Fatalf("ParseBounded: %v", err)
	}
	var script *dom.Node
	doc.Node.Walk(func(n *dom.Node) bool {
		if n.Element() && n.GetAttribute("id") == "s" {
			script = n
			return false
		}
		return true
	})
	if script == nil {
		t.Fatal("script node missing")
	}
	rt, err := New(Options{DOM: doc, URL: "https://example.test/"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	rt.SetDynamicScriptFetcher(func(base, src string) ([]byte, error) {
		entered <- struct{}{}
		<-release
		return []byte("globalThis.__dynDone = true;"), nil
	})
	rt.queueDynamicScript(script)

	ticked := make(chan bool, 1)
	go func() { ticked <- rt.tickDynamicScripts() }()
	select {
	case progressed := <-ticked:
		if progressed {
			t.Fatal("tickDynamicScripts reported progress while fetch still blocked")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tickDynamicScripts blocked on dynamic script fetch")
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("dynamic script fetch never started")
	}
	if v := rt.vm.Get("__dynDone"); v != nil && v.ToBoolean() {
		t.Fatal("script executed before fetch completed")
	}

	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for !rt.tickDynamicScripts() {
		if time.Now().After(deadline) {
			t.Fatal("dynamic script never executed after fetch completed")
		}
		time.Sleep(time.Millisecond)
	}
	if v := rt.vm.Get("__dynDone"); v == nil || !v.ToBoolean() {
		t.Fatal("script did not run after fetch completed")
	}
}
