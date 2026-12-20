package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	transport "github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/raster"
)

func TestTextualDocumentTypes(t *testing.T) {
	cases := []struct {
		ct   string
		want bool
	}{
		{"application/json", true},
		{"application/problem+json", true},
		{"application/xml", true},
		{"text/css", true},
		{"text/plain; charset=utf-8", true},
		{"text/html", false},
		{"application/xhtml+xml", false},
		{"image/png", false},
		{"application/octet-stream", false},
		{"", false},
	}
	for _, c := range cases {
		if got := textualDocument(c.ct); got != c.want {
			t.Errorf("textualDocument(%q) = %v, want %v", c.ct, got, c.want)
		}
	}
}

func TestTextDocumentHTMLEscapesMarkup(t *testing.T) {
	got := textDocumentHTML(`{"a": "<b>&"}`)
	if strings.Contains(got, "<b>") {
		t.Errorf("text document contains raw markup: %s", got)
	}
	if !strings.Contains(got, "&lt;b&gt;&amp;") {
		t.Errorf("text document does not escape content: %s", got)
	}
}

func TestJSONResponseRendersInsteadOfDownloading(t *testing.T) {
	body := `{"ok": true, "msg": "hello <world> & more"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	client := transport.DefaultClient()
	defer client.Close()
	fonts, err := raster.NewFonts()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	_, spec, _, _, finalURL, err := loadURLCtx(context.Background(), client, fonts, server.URL, 800, 600, 1, dir, false, false, nil, nil)
	if err != nil {
		t.Fatalf("loadURLCtx: %v", err)
	}
	if finalURL != server.URL {
		t.Errorf("final URL = %q, want %q", finalURL, server.URL)
	}
	if spec.DocHeight <= 0 {
		t.Errorf("document height = %v, want painted text", spec.DocHeight)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("JSON response was saved as a download: %+v", entries)
	}
}
