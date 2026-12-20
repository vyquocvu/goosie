package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/raster"
)

func TestDocumentNavigationTimingStartsBeforeRedirect(t *testing.T) {
	firstRequest := make(chan int64, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			firstRequest <- time.Now().UnixMilli()
			http.Redirect(w, r, "/page", http.StatusFound)
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><body><script>
                const t = performance.timing;
                const start = t.navigationStart;
                t.navigationStart = 1;
                if (start === t.navigationStart &&
                    Number.isInteger(start) && start > 0 &&
                    start === Math.floor(performance.timeOrigin) &&
                    performance.now() >= 0) {
                    document.body.setAttribute("data-start", String(start));
                }
            </script></body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := net.DefaultClient()
	defer client.Close()
	fonts, err := raster.NewFonts()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	before := time.Now().UnixMilli()
	_, _, _, session, finalURL, err := loadURLCtx(t.Context(), client, fonts, server.URL+"/start", 800, 600, 1, dir, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if finalURL != server.URL+"/page" {
		t.Fatalf("final URL = %q, want redirected document", finalURL)
	}
	value, err := session.EvaluateJS(`document.body.getAttribute("data-start")`)
	if err != nil {
		t.Fatal(err)
	}
	start, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		t.Fatalf("inline script did not observe a read-only navigationStart on the shared clock: %q", value)
	}
	select {
	case received := <-firstRequest:
		if start < before || start > received {
			t.Fatalf("navigationStart = %d, want [%d, %d] before the first request", start, before, received)
		}
	default:
		t.Fatal("redirect endpoint was not requested")
	}
}
