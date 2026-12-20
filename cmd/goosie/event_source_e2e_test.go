package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestEventSourceStreamsThroughTheBrowser(t *testing.T) {
	stop := make(chan struct{})
	var stopOnce sync.Once
	stopStreams := func() { stopOnce.Do(func() { close(stop) }) }
	defer stopStreams()
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><body>
			<script>
			window.__msgs = [];
			var es = new EventSource('/sse');
			es.onmessage = function(e) { window.__msgs.push(e.data); };
			</script></body></html>`))
	})
	mux.HandleFunc("/sse", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			return
		}
		for _, msg := range []string{"one", "two"} {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", msg)
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	browser := newBrowserE2E(t)
	navStart := time.Now()
	browser.navigateViaAddressBar(t, server.URL+"/page")
	browser.waitFor(t, "page reaches its URL", func() bool {
		return browser.activeURL() == server.URL+"/page"
	})
	var last string
	browser.waitFor(t, "two SSE messages arrive", func() bool {
		tab := browser.f.tabMgr.Active()
		if tab == nil || tab.Session() == nil {
			return false
		}
		out, err := tab.Session().EvaluateJS(`(window.__msgs || []).join(',')`)
		if err != nil {
			last = "error: " + err.Error()
			return false
		}
		last = out
		return out == "one,two"
	})
	t.Logf("event source messages: %s (navigate+wait %v)", last, time.Since(navStart))
	stopStreams()
	closeStart := time.Now()
	browser.close(t)
	t.Logf("browser close %v", time.Since(closeStart))
}
