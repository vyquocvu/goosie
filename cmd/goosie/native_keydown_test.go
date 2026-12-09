package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/surface"
)

func TestContentKeyIMEHandledPrecedesComposition(t *testing.T) {
	rt, err := js.New(js.Options{Timeout: 5000000000, URL: "https://keyboard.example.test/"})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	t.Cleanup(func() { rt.Close() })
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value=""></body></html>`, "inp", engine.WithJS(rt))
	node := sess.Doc.ElementByID("inp")
	var entries []string
	var repeats []bool
	dom.AddEventListener(node, "keydown", func(e *dom.Event) {
		kb := e.AsKeyboard()
		if kb == nil {
			return
		}
		entries = append(entries, fmt.Sprintf("keydown:%s:%s:isComposing=%t", kb.Key, kb.Code, kb.IsComposing))
		repeats = append(repeats, kb.Repeat)
	}, false)
	for _, name := range []string{"compositionstart", "compositionupdate", "compositionend", "beforeinput", "input", "keyup"} {
		eventName := name
		dom.AddEventListener(node, eventName, func(*dom.Event) {
			entries = append(entries, eventName)
		}, false)
	}

	handledA := surface.Event{Kind: surface.EvKey, KeyCode: 0, IMEHandled: true}
	if !f.contentKeyAction(handledA) {
		t.Fatal("IME-handled press was not consumed")
	}
	if !f.contentKeyAction(handledA) {
		t.Fatal("IME-handled repeat press was not consumed")
	}
	wantPrefix := []string{
		"keydown:Process:KeyA:isComposing=true",
		"keydown:Process:KeyA:isComposing=true",
	}
	if !slices.Equal(entries, wantPrefix) {
		t.Fatalf("entries after IME-handled presses = %v, want %v", entries, wantPrefix)
	}
	if !slices.Equal(repeats, []bool{false, true}) {
		t.Fatalf("keydown repeat flags = %v, want [false true]", repeats)
	}
	if got := sess.FocusedText(); got != "" {
		t.Fatalf("value after IME-handled presses = %q, want empty before EvIME", got)
	}

	if !f.imeEvent(surface.Event{Kind: surface.EvIME, IME: surface.IMEMarked, Text: "ni"}) {
		t.Fatal("marked EvIME was not consumed")
	}
	if len(entries) < 3 || entries[2] != "compositionstart" {
		t.Fatalf("entries after marked EvIME = %v, want compositionstart after the keydowns", entries)
	}
	if got := sess.Marked(); got != "ni" {
		t.Fatalf("marked text = %q, want ni", got)
	}
	if got := sess.FocusedText(); got != "ni" {
		t.Fatalf("value during composition = %q, want ni", got)
	}

	if !f.imeEvent(surface.Event{Kind: surface.EvIME, IME: surface.IMECommit, Text: "ni"}) {
		t.Fatal("commit EvIME was not consumed")
	}
	if got := sess.FocusedText(); got != "ni" {
		t.Fatalf("value after commit = %q, want ni exactly once", got)
	}
	keydowns := 0
	for _, entry := range entries {
		if entry == "keydown:Process:KeyA:isComposing=true" {
			keydowns++
		}
	}
	if keydowns != 2 {
		t.Fatalf("Process keydowns = %d, want the two IME-handled presses only", keydowns)
	}

	if !f.contentKeyAction(surface.Event{Kind: surface.EvKey, Key: 'a', KeyCode: 0, KeyAction: surface.KeyRelease}) {
		t.Fatal("release of IME-handled press was not consumed")
	}
	if !f.contentKeyAction(surface.Event{Kind: surface.EvKey, Key: 'b'}) {
		t.Fatal("normal press was not consumed")
	}
	if got := sess.FocusedText(); got != "nib" {
		t.Fatalf("value after normal press = %q, want nib", got)
	}
	if last := entries[len(entries)-1]; last != "input" {
		t.Fatalf("last entry after normal press = %q, want input", last)
	}
	foundNormalKeydown := false
	for _, entry := range entries {
		if entry == "keydown:b:KeyB:isComposing=false" {
			foundNormalKeydown = true
		}
	}
	if !foundNormalKeydown {
		t.Fatalf("entries = %v, want a normal b keydown", entries)
	}
}

func TestJourneyIMEHandledEnterThenNormalEnterSubmitsOnce(t *testing.T) {
	var reqMu sync.Mutex
	var submits int
	var received url.Values

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/apply" {
			reqMu.Lock()
			submits++
			received = r.URL.Query()
			reqMu.Unlock()
			fmt.Fprint(w, `<!doctype html><html><body><h1 id="done">Applied</h1></body></html>`)
			return
		}
		fmt.Fprint(w, `<!doctype html><html><body>
<form id="f" action="/apply" method="GET">
  <input type="text" id="q" name="q">
  <button type="submit" id="send">Apply</button>
</form>
</body></html>`)
	}))
	defer server.Close()

	browser := newBrowserE2E(t)
	defer browser.close(t)

	pageURL := server.URL + "/form"
	browser.navigateViaAddressBar(t, pageURL)
	browser.waitFor(t, "form control available in AX tree", func() bool {
		_, ok := findAXNode(browser.window.AccessibilityTree(), "q")
		return ok && browser.activeURL() == pageURL
	})

	browser.clickNode(t, "q")
	browser.waitFor(t, "input owns focus", func() bool {
		return isNodeFocused(browser.window.AccessibilityTree(), "q")
	})

	browser.inject(t, surface.Event{Kind: surface.EvKey, KeyCode: 36, IMEHandled: true})
	browser.inject(t, surface.Event{Kind: surface.EvKey, Key: '\r', KeyCode: 36, KeyAction: surface.KeyRelease})
	browser.inject(t, surface.Event{Kind: surface.EvIME, IME: surface.IMEMarked, Text: "hi"})
	browser.waitFor(t, "handled Enter left the marked candidate intact", func() bool {
		node, ok := findAXNode(browser.window.AccessibilityTree(), "q")
		return ok && node.Value == "hi" && browser.activeURL() == pageURL
	})
	reqMu.Lock()
	midSubmits := submits
	reqMu.Unlock()
	if midSubmits != 0 {
		t.Fatalf("the server saw %d submission(s) after the IME-handled Enter, want 0", midSubmits)
	}

	browser.inject(t, surface.Event{Kind: surface.EvIME, IME: surface.IMECommit, Text: "hi"})
	browser.waitFor(t, "committed text replaces the candidate", func() bool {
		node, ok := findAXNode(browser.window.AccessibilityTree(), "q")
		sess := browser.f.tabMgr.Active().Session()
		return ok && node.Value == "hi" && sess.Marked() == ""
	})

	browser.pressKey(t, '\r')
	browser.waitFor(t, "committed text reaches the server exactly once", func() bool {
		reqMu.Lock()
		defer reqMu.Unlock()
		_, ok := findAXNode(browser.window.AccessibilityTree(), "done")
		return ok && submits == 1 && received.Get("q") == "hi"
	})

	reqMu.Lock()
	count := submits
	params := received
	reqMu.Unlock()
	if count != 1 {
		t.Fatalf("the server saw %d submissions, want exactly 1", count)
	}
	if got := params.Get("q"); got != "hi" {
		t.Fatalf("submitted q = %q, want hi", got)
	}
}
