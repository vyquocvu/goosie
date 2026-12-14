package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/surface"
	"github.com/vyquocvu/goosie/internal/toolbar"
)

func TestJourneyBackgroundTabKeepsItsOwnStateOnReload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/start":
			fmt.Fprint(w, `<!doctype html><a id="open-result" style="display:block;width:140px;height:30px" href="/result">Open result</a>`)
		case "/result":
			fmt.Fprint(w, `<!doctype html><h1 id="ready-result">Result ready</h1>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	b := newBrowserE2E(t)
	defer b.close(t)
	b.navigateViaAddressBar(t, server.URL+"/start")
	b.waitFor(t, "link visible in source tab", func() bool {
		_, ok := findAXNode(b.window.AccessibilityTree(), "open-result")
		return ok
	})
	node, _ := findAXNode(b.window.AccessibilityTree(), "open-result")
	pos := frame.Point{X: int32((node.X0 + node.X1) / 2), Y: int32((node.Y0 + node.Y1) / 2)}
	for _, action := range []surface.PointerAction{surface.PointerPress, surface.PointerRelease} {
		b.inject(t, surface.Event{Kind: surface.EvPointer, Action: action, Button: surface.ButtonMiddle, Pos: pos})
	}
	b.waitFor(t, "result tab finished loading in background", func() bool {
		ts := b.f.tabMgr.Tabs()
		return len(ts) == 2 && ts[1].URL() == server.URL+"/result" && ts[1].Session() != nil && !ts[1].Loading()
	})
	tab := b.f.tabMgr.Tabs()[1]
	b.clickNode(t, fmt.Sprintf("goosie.tab.%d", tab.ID()))
	b.waitFor(t, "result tab selected", func() bool { return b.activeURL() == server.URL+"/result" })
	before := tab.Session()
	if _, err := before.EvaluateJS(`sessionStorage.setItem("qa-marker", "local-only"); true`); err != nil {
		t.Fatal(err)
	}
	b.clickToolbarButton(t, toolbar.ButtonReload)
	b.waitFor(t, "new document loaded in same tab", func() bool {
		s := tab.Session()
		return s != nil && s != before && !tab.Loading() && b.activeURL() == server.URL+"/result"
	})
	if ok, err := tab.Session().EvaluateJS(`sessionStorage.getItem("qa-marker") === "local-only"`); err != nil || ok != "true" {
		t.Fatalf("same tab lost its QA marker after reload: %v, %v", ok, err)
	}
}
