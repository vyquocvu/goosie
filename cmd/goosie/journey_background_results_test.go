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

func TestJourneyBackgroundResultsKeepSourceScroll(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/search":
			fmt.Fprint(w, `<!doctype html><body style="margin:0"><h1 id="search-source">Search results</h1><div style="height:380px"></div><a id="result-1" style="display:block;width:120px;height:28px" href="/one">Result one</a><a id="result-2" style="display:block;width:120px;height:28px" href="/two">Result two</a><a id="result-3" style="display:block;width:120px;height:28px" href="/three">Result three</a><div style="height:1400px"></div></body>`)
		case "/one", "/two", "/three":
			fmt.Fprintf(w, `<!doctype html><h1 id="destination">%s</h1>`, r.URL.Path)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	b := newBrowserE2E(t)
	defer b.close(t)
	sourceURL := server.URL + "/search"
	b.navigateViaAddressBar(t, sourceURL)
	b.waitFor(t, "search results loaded", func() bool {
		_, ok := findAXNode(b.window.AccessibilityTree(), "search-source")
		return ok && b.activeURL() == sourceURL
	})
	b.pressKey(t, 0x1b)
	offset := b.scrollContentBy(t, 320)
	b.waitFor(t, "scrolled result links are visible in the AX tree", func() bool {
		node, ok := findAXNode(b.window.AccessibilityTree(), "result-1")
		return ok && node.Y0 > 76 && node.Y1 < 350
	})
	sourceID := b.f.tabMgr.Active().ID()
	var firstID uint64
	var firstPoint frame.Point
	for i, path := range []string{"/one", "/two", "/three"} {
		id := fmt.Sprintf("result-%d", i+1)
		node, ok := findAXNode(b.window.AccessibilityTree(), id)
		if !ok {
			t.Fatalf("missing %s; %s", id, b.diagnostics())
		}
		point := frame.Point{X: int32((node.X0 + node.X1) / 2), Y: int32((node.Y0 + node.Y1) / 2)}
		for _, action := range []surface.PointerAction{surface.PointerPress, surface.PointerRelease} {
			b.inject(t, surface.Event{Kind: surface.EvPointer, Action: action, Button: surface.ButtonMiddle, Pos: point})
		}
		b.waitFor(t, "background result loaded: "+path, func() bool {
			tabs := b.f.tabMgr.Tabs()
			if len(tabs) != i+2 {
				return false
			}
			tab := tabs[i+1]
			return tab.URL() == server.URL+path && tab.Session() != nil && !tab.Loading()
		})
		if active := b.f.tabMgr.Active(); active == nil || active.ID() != sourceID || b.activeURL() != sourceURL {
			t.Fatalf("middle-click changed the active results tab after %s; %s", path, b.diagnostics())
		}
		if got := b.f.sched.Viewport().Offset.Y; got != offset {
			t.Fatalf("middle-click scrolled source to %d, want %d", got, offset)
		}
		if i == 0 {
			firstID = b.f.tabMgr.Tabs()[1].ID()
			firstPoint = point
		}
	}

	b.clickNode(t, fmt.Sprintf("goosie.tab.%d", firstID))
	b.waitFor(t, "first result selected and painted", func() bool {
		_, ok := findAXNode(b.window.AccessibilityTree(), "destination")
		return ok && b.activeURL() == server.URL+"/one"
	})
	b.clickNode(t, fmt.Sprintf("goosie.tab.%d", sourceID))
	b.waitFor(t, "search tab reselected", func() bool { return b.activeURL() == sourceURL })
	assertRestoredOffset(t, b, offset, "reselected results")
	b.click(t, firstPoint.X, firstPoint.Y)
	b.waitFor(t, "ordinary result link navigates search tab", func() bool { return b.activeURL() == server.URL+"/one" })
	b.clickToolbarButton(t, toolbar.ButtonBack)
	b.waitFor(t, "back to search results", func() bool { return b.activeURL() == sourceURL })
	assertRestoredOffset(t, b, offset, "Back to search results")
}
