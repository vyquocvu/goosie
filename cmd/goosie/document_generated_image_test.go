package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/raster"
)

func TestDocumentGeneratedContentImageRespectsCSP(t *testing.T) {
	const html = `<!doctype html><style>.icon::before{content:url("data:image/svg+xml,%3Csvg%20xmlns='http://www.w3.org/2000/svg'%20width='24'%20height='24'%3E%3Crect%20width='24'%20height='24'%20fill='red'/%3E%3C/svg%3E")}</style><p class="icon">Label</p>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/allow" {
			w.Header().Set("Content-Security-Policy", "img-src data:")
		} else {
			w.Header().Set("Content-Security-Policy", "img-src 'none'")
		}
		_, _ = io.WriteString(w, html)
	}))
	defer server.Close()
	fonts, err := raster.NewFonts()
	if err != nil {
		t.Fatal(err)
	}
	client := net.DefaultClient()
	defer client.Close()
	for _, tc := range []struct {
		path string
		want int
	}{{"/allow", 1}, {"/deny", 0}} {
		t.Run(tc.path[1:], func(t *testing.T) {
			_, _, _, s, _, err := loadURLCtx(t.Context(), client, fonts, server.URL+tc.path, 400, 300, 1, t.TempDir(), false, false)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			list, err := s.PaintChecked(1)
			if err != nil {
				t.Fatal(err)
			}
			got := 0
			for _, cmd := range list.Build(1).All() {
				if cmd.Kind == paint.CmdImage {
					got++
				}
			}
			if got != tc.want {
				t.Fatalf("generated image count = %d, want %d", got, tc.want)
			}
		})
	}
}
