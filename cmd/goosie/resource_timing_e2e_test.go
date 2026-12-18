package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResourceTimingRecordsSubresources(t *testing.T) {
	pngBytes, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatalf("decode fixture png: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><head>
			<link rel="stylesheet" href="/style.css">
			<script src="/app.js"></script>
			</head><body><img src="/pic.png"></body></html>`))
	})
	mux.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		_, _ = w.Write([]byte("body{color:#333}"))
	})
	mux.HandleFunc("/app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write([]byte("window.__loaded = 1;"))
	})
	mux.HandleFunc("/pic.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	browser := newBrowserE2E(t)
	pageURL := server.URL + "/page"
	browser.navigateViaAddressBar(t, pageURL)
	browser.waitFor(t, "page reaches its URL", func() bool {
		return browser.activeURL() == pageURL
	})
	var last string
	browser.waitFor(t, "resource entries for the stylesheet, script and image", func() bool {
		tab := browser.f.tabMgr.Active()
		if tab == nil || tab.Session() == nil {
			return false
		}
		out, err := tab.Session().EvaluateJS(`performance.getEntriesByType('resource').map(function(e){return e.initiatorType}).sort().join(',')`)
		if err != nil {
			last = "error: " + err.Error()
			return false
		}
		last = out
		return strings.Contains(out, "css") && strings.Contains(out, "script") && strings.Contains(out, "img")
	})
	t.Logf("resource initiator types: %s", last)
}
