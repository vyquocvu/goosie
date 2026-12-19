package js_test

import (
	"errors"
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func dynamicLinkRuntime(t *testing.T, fetcher js.HTTPFetcher) *js.Runtime {
	t.Helper()
	doc := domtest.Parse(`<!doctype html><html><head></head><body></body></html>`)
	return newRuntime(t, js.Options{URL: "https://example.test/page", DOM: doc, HTTPClient: fetcher})
}

func dynamicLinkFetcher(css string) *mockFetcher {
	return &mockFetcher{responses: map[string]*js.FetchResponse{
		"https://example.test/site.css": {
			Status:     200,
			StatusText: "OK",
			Headers:    map[string]string{"content-type": "text/css"},
			Body:       []byte(css),
			URL:        "https://example.test/site.css",
			OK:         true,
		},
		"https://example.test/other.css": {
			Status:     200,
			StatusText: "OK",
			Headers:    map[string]string{"content-type": "text/css"},
			Body:       []byte("p { color: blue; }"),
			URL:        "https://example.test/other.css",
			OK:         true,
		},
	}}
}

func TestDynamicStylesheetFiresLoadAfterFetch(t *testing.T) {
	fetcher := dynamicLinkFetcher("body { color: red; }")
	r := dynamicLinkRuntime(t, fetcher)
	if err := r.Run(`
		window.events = [];
		var sheetLink = document.createElement('link');
		sheetLink.rel = 'stylesheet';
		sheetLink.href = '/site.css';
		sheetLink.onload = function() { window.events.push('load'); };
		sheetLink.onerror = function() { window.events.push('error'); };
		document.head.appendChild(sheetLink);
	`, "dynamic-link.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitForExpr(t, r, `window.events.join(',')`, "load")
	if got := fetcher.callCount(); got != 1 {
		t.Fatalf("fetch calls = %d, want 1", got)
	}
	fetcher.mu.Lock()
	fetchedURL := fetcher.calls[0].URL
	fetcher.mu.Unlock()
	if fetchedURL != "https://example.test/site.css" {
		t.Errorf("fetched %q, want the resolved stylesheet URL", fetchedURL)
	}
	waitForExpr(t, r, `String(sheetLink.sheet.cssRules.length)`, "1")
	waitForExpr(t, r, `sheetLink.sheet.cssRules[0].cssText`, "body { color: red; }")
}

func TestDynamicStylesheetFiresErrorOnHTTPFailure(t *testing.T) {
	r := dynamicLinkRuntime(t, &mockFetcher{responses: map[string]*js.FetchResponse{}})
	if err := r.Run(`
		window.events = [];
		var missingLink = document.createElement('link');
		missingLink.rel = 'stylesheet';
		missingLink.href = '/missing.css';
		missingLink.onload = function() { window.events.push('load'); };
		missingLink.onerror = function() { window.events.push('error'); };
		document.head.appendChild(missingLink);
	`, "dynamic-link.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitForExpr(t, r, `window.events.join(',')`, "error")
}

func TestDynamicStylesheetFiresErrorOnTransportFailure(t *testing.T) {
	r := dynamicLinkRuntime(t, &mockFetcher{err: errors.New("transport down")})
	if err := r.Run(`
		window.events = [];
		var refusedLink = document.createElement('link');
		refusedLink.rel = 'stylesheet';
		refusedLink.href = '/refused.css';
		refusedLink.onload = function() { window.events.push('load'); };
		refusedLink.onerror = function() { window.events.push('error'); };
		document.head.appendChild(refusedLink);
	`, "dynamic-link.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitForExpr(t, r, `window.events.join(',')`, "error")
}

func TestDynamicStylesheetHrefChangeReloads(t *testing.T) {
	fetcher := dynamicLinkFetcher("body { color: red; }")
	r := dynamicLinkRuntime(t, fetcher)
	if err := r.Run(`
		window.events = [];
		var swapLink = document.createElement('link');
		swapLink.rel = 'stylesheet';
		swapLink.href = '/site.css';
		swapLink.onload = function() { window.events.push('load:' + swapLink.href); };
		document.head.appendChild(swapLink);
	`, "dynamic-link.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitForExpr(t, r, `window.events.join(',')`, "load:https://example.test/site.css")
	if err := r.Run(`swapLink.href = '/other.css';`, "dynamic-link.js"); err != nil {
		t.Fatalf("Run href change: %v", err)
	}
	waitForExpr(t, r, `window.events.join(',')`, "load:https://example.test/site.css,load:https://example.test/other.css")
	if got := fetcher.callCount(); got != 2 {
		t.Fatalf("fetch calls = %d, want 2 after the href change", got)
	}
	waitForExpr(t, r, `swapLink.sheet.cssRules[0].cssText`, "p { color: blue; }")
}

func TestDynamicStylesheetIgnoresDetachedAndNonStylesheetLinks(t *testing.T) {
	fetcher := dynamicLinkFetcher("body { color: red; }")
	r := dynamicLinkRuntime(t, fetcher)
	if err := r.Run(`
		window.events = [];
		var detachedLink = document.createElement('link');
		detachedLink.rel = 'stylesheet';
		detachedLink.href = '/site.css';
		detachedLink.onload = function() { window.events.push('load'); };
		var iconLink = document.createElement('link');
		iconLink.rel = 'icon';
		iconLink.href = '/icon.png';
		iconLink.onload = function() { window.events.push('icon'); };
		document.head.appendChild(iconLink);
	`, "dynamic-link.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for i := 0; i < 100; i++ {
		r.Tick()
	}
	if got := fetcher.callCount(); got != 0 {
		t.Fatalf("fetch calls = %d, want 0 for a detached link and a non-stylesheet link", got)
	}
	waitForExpr(t, r, `window.events.join(',')`, "")
}

func TestDynamicStylesheetRemovedBeforeFetchDoesNotLoad(t *testing.T) {
	fetcher := dynamicLinkFetcher("body { color: red; }")
	r := dynamicLinkRuntime(t, fetcher)
	if err := r.Run(`
		window.events = [];
		var transientLink = document.createElement('link');
		transientLink.rel = 'stylesheet';
		transientLink.href = '/site.css';
		transientLink.onload = function() { window.events.push('load'); };
		document.head.appendChild(transientLink);
		transientLink.remove();
	`, "dynamic-link.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for i := 0; i < 100; i++ {
		r.Tick()
	}
	if got := fetcher.callCount(); got != 0 {
		t.Fatalf("fetch calls = %d, want 0 for a link removed before the fetch", got)
	}
	waitForExpr(t, r, `window.events.join(',')`, "")
}
