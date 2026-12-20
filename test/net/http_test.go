package net_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	transport "github.com/vyquocvu/goosie/internal/net"
)

func TestGetFinalResponseURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final?ok=1", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("final"))
	}))
	defer server.Close()
	client := transport.DefaultClient()
	defer client.Close()
	resp, err := client.Get(context.Background(), server.URL+"/start")
	if err != nil {
		t.Fatal(err)
	}
	if want := server.URL + "/final?ok=1"; resp.URL != want {
		t.Fatalf("response URL = %q, want %q", resp.URL, want)
	}
}

// qc:BR-330
func TestRequestsUseCompatibleUserAgent(t *testing.T) {
	segment := "Macintosh; Intel Mac OS X 10_15_7"
	switch runtime.GOOS {
	case "linux":
		segment = "X11; Linux x86_64"
	case "windows":
		segment = "Windows NT 10.0; Win64; x64"
	}
	want := "Mozilla/5.0 (" + segment + ") AppleWebKit/537.36 (KHTML, like Gecko) Chrome/153.0.8010.12 Safari/537.36 Goosie/2.0"
	for _, path := range []string{"get", "stream", "range"} {
		t.Run(path, func(t *testing.T) {
			seen := make(chan http.Header, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen <- r.Header.Clone()
				_, _ = w.Write([]byte("ok"))
			}))
			defer server.Close()
			client := transport.DefaultClient()
			defer client.Close()
			switch path {
			case "get":
				resp, err := client.Get(context.Background(), server.URL)
				if err != nil {
					t.Fatal(err)
				}
				if string(resp.Body) != "ok" {
					t.Fatalf("body = %q", resp.Body)
				}
			case "stream":
				streamer, ok := client.(transport.StreamingHTTP)
				if !ok {
					t.Fatal("default client does not implement StreamingHTTP")
				}
				resp, err := streamer.GetStream(context.Background(), server.URL)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Close()
				body, err := io.ReadAll(resp.Body)
				if err != nil {
					t.Fatal(err)
				}
				if string(body) != "ok" {
					t.Fatalf("body = %q", body)
				}
			case "range":
				ranged, ok := client.(transport.RangeStreamingHTTP)
				if !ok {
					t.Fatal("default client does not implement RangeStreamingHTTP")
				}
				resp, err := ranged.GetStreamRange(context.Background(), server.URL, 5)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Close()
				body, err := io.ReadAll(resp.Body)
				if err != nil {
					t.Fatal(err)
				}
				if string(body) != "ok" {
					t.Fatalf("body = %q", body)
				}
			}
			header := <-seen
			if got := header.Get("User-Agent"); got != want {
				t.Fatalf("User-Agent = %q, want %q", got, want)
			}
			for _, brand := range []string{`"Google Chrome";v="153"`, `"Chromium";v="153"`, `"Not_A Brand";v="24"`} {
				if got := header.Get("Sec-CH-UA"); !strings.Contains(got, brand) {
					t.Errorf("Sec-CH-UA = %q, want it to contain %s", got, brand)
				}
			}
			if got := header.Get("Sec-CH-UA-Mobile"); got != "?0" {
				t.Errorf("Sec-CH-UA-Mobile = %q, want ?0", got)
			}
			wantPlatform := ""
			switch runtime.GOOS {
			case "darwin":
				wantPlatform = `"macOS"`
			case "linux":
				wantPlatform = `"Linux"`
			case "windows":
				wantPlatform = `"Windows"`
			}
			if got := header.Get("Sec-CH-UA-Platform"); got != wantPlatform {
				t.Errorf("Sec-CH-UA-Platform = %q, want %q", got, wantPlatform)
			}
			if path == "stream" {
				for name, wantValue := range map[string]string{
					"Sec-Fetch-Dest":            "document",
					"Sec-Fetch-Mode":            "navigate",
					"Sec-Fetch-Site":            "none",
					"Sec-Fetch-User":            "?1",
					"Upgrade-Insecure-Requests": "1",
				} {
					if got := header.Get(name); got != wantValue {
						t.Errorf("%s = %q, want %q", name, got, wantValue)
					}
				}
			} else if got := header.Get("Sec-Fetch-Dest"); got == "document" {
				t.Errorf("Sec-Fetch-Dest = %q, subresource requests must not claim document", got)
			}
		})
	}
}

func TestPlatformIdentityForGOOS(t *testing.T) {
	cases := map[string]transport.PlatformIdentity{
		"darwin":  {UserAgentSegment: "Macintosh; Intel Mac OS X 10_15_7", NavigatorPlatform: "MacIntel", SecCHUAPlatform: "macOS"},
		"linux":   {UserAgentSegment: "X11; Linux x86_64", NavigatorPlatform: "Linux x86_64", SecCHUAPlatform: "Linux"},
		"windows": {UserAgentSegment: "Windows NT 10.0; Win64; x64", NavigatorPlatform: "Win32", SecCHUAPlatform: "Windows"},
		"freebsd": {UserAgentSegment: "Macintosh; Intel Mac OS X 10_15_7", NavigatorPlatform: "MacIntel"},
		"":        {UserAgentSegment: "Macintosh; Intel Mac OS X 10_15_7", NavigatorPlatform: "MacIntel"},
	}
	for goos, want := range cases {
		if got := transport.PlatformIdentityForGOOS(goos); got != want {
			t.Errorf("PlatformIdentityForGOOS(%q) = %+v, want %+v", goos, got, want)
		}
	}
	identity := transport.PlatformIdentityForGOOS(runtime.GOOS)
	if got, want := transport.NavigatorPlatform(), identity.NavigatorPlatform; got != want {
		t.Errorf("NavigatorPlatform() = %q, want %q", got, want)
	}
	if got, want := transport.DefaultUserAgent(), "Mozilla/5.0 ("+identity.UserAgentSegment+") AppleWebKit/537.36 (KHTML, like Gecko) Chrome/153.0.8010.12 Safari/537.36 Goosie/2.0"; got != want {
		t.Errorf("DefaultUserAgent() = %q, want %q", got, want)
	}
}

func TestGetRejectsOversizedBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), (16<<20)+1))
	}))
	defer server.Close()
	client := transport.DefaultClient()
	defer client.Close()
	resp, err := client.Get(context.Background(), server.URL)
	if err == nil {
		t.Fatalf("accepted oversized body of %d bytes", len(resp.Body))
	}
}

func TestGetPercentEscapedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "page with # and %.html")
	if err := os.WriteFile(path, []byte("local page"), 0600); err != nil {
		t.Fatal(err)
	}
	fileURL := (&url.URL{Scheme: "file", Path: path}).String()
	client := transport.DefaultClient()
	defer client.Close()
	resp, err := client.Get(context.Background(), fileURL)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "local page" {
		t.Fatalf("body = %q", resp.Body)
	}
}

func TestNormalizeURL(t *testing.T) {
	valid := map[string]string{
		"  example.com/path?q=1#section  ": "https://example.com/path?q=1#section",
		"localhost:8080/path":              "https://localhost:8080/path",
		"example.com:8443":                 "https://example.com:8443",
		"127.0.0.1:8080":                   "https://127.0.0.1:8080",
		"[::1]:8080/path":                  "https://[::1]:8080/path",
		"https://example.com":              "https://example.com",
		"http://localhost:80/page":         "http://localhost:80/page",
		"HTTP://example.com":               "http://example.com",
		"file:///tmp/a%20b.html":           "file:///tmp/a%20b.html",
		"file://localhost/tmp/a%23b.html":  "file://localhost/tmp/a%23b.html",
	}
	for raw, want := range valid {
		t.Run(raw, func(t *testing.T) {
			got, err := transport.NormalizeURL(raw)
			if err != nil || got != want {
				t.Fatalf("NormalizeURL(%q) = %q, %v; want %q", raw, got, err, want)
			}
		})
	}
	invalid := []string{
		"", "   ", "/tmp/page.html", "//example.com/path", "https:///path", "http:example.com",
		"https://user:password@example.com", "https://user@example.com", "user@example.com",
		"https://example.com:", "localhost:", "localhost:abc", "example.com:abc",
		"http://example.com:0", "https://example.com:65536", "localhost:99999", "http://localhost:-1",
		"https://bad host/", "https://-bad.example", "https://bad-.example", "https://a..example",
		"https://example_.com", "https://999.999.999.999", "http://[not-an-ip]/", "http://::1/",
		"https://example.com/\npath", "\thttps://example.com", "https://example.com/\x7f",
		"https://example.com/%00", "https://example.com/%0a", "https://example.com/?q=%0d",
		"ftp://example.com", "mailto:person@example.com", "javascript:alert(1)", "data:text/html,hello",
		"file:relative.html", "file://remote/tmp/page.html", "file://localhost:80/tmp/page.html",
		"file://user@localhost/tmp/page.html", "file:///tmp/page.html?query", "file:///tmp/page.html?",
		"file://localhost", "file:///%00", "file:///tmp/%zz",
	}
	for _, raw := range invalid {
		t.Run("reject/"+raw, func(t *testing.T) {
			if got, err := transport.NormalizeURL(raw); err == nil {
				t.Fatalf("NormalizeURL(%q) accepted %q", raw, got)
			}
		})
	}
}

func TestRequestsValidateURL(t *testing.T) {
	client := transport.DefaultClient()
	defer client.Close()
	for _, raw := range []string{"ftp://localhost/file", "http://user@localhost/", "http://localhost:65536", "file://remote/tmp/page"} {
		if _, err := client.Get(context.Background(), raw); err == nil {
			t.Errorf("Get accepted %q", raw)
		}
		if _, err := client.Post(context.Background(), raw, "text/plain", strings.NewReader("body")); err == nil {
			t.Errorf("Post accepted %q", raw)
		}
	}
}

func TestHTTPStatusHeadersAndPost(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method {
					t.Errorf("method = %s, want %s", r.Method, method)
				}
				if method == http.MethodPost {
					body, err := io.ReadAll(r.Body)
					if err != nil || string(body) != "request body" || r.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
						t.Errorf("Post lost body or content type: %q, %v, %q", body, err, r.Header.Get("Content-Type"))
					}
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Add("X-Trace", "one")
				w.Header().Add("X-Trace", "two")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = io.WriteString(w, "<p>error page</p>")
			}))
			defer server.Close()
			client := transport.DefaultClient()
			defer client.Close()
			var resp *transport.Response
			var err error
			if method == http.MethodGet {
				resp, err = client.Get(context.Background(), server.URL)
			} else {
				resp, err = client.Post(context.Background(), server.URL, "text/plain; charset=utf-8", strings.NewReader("request body"))
			}
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusUnprocessableEntity || string(resp.Body) != "<p>error page</p>" {
				t.Fatalf("status/body = %d / %q", resp.StatusCode, resp.Body)
			}
			if resp.Headers["Content-Type"] != "text/html; charset=utf-8" || resp.Headers["X-Trace"] != "one, two" {
				t.Fatalf("headers = %v", resp.Headers)
			}
		})
	}
}

func TestHTTPCancellation(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		for _, stage := range []string{"request", "body"} {
			t.Run(method+"/"+stage, func(t *testing.T) {
				ready, disconnected, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body)
					if stage == "body" {
						_, _ = io.WriteString(w, "partial")
						w.(http.Flusher).Flush()
					}
					close(ready)
					select {
					case <-r.Context().Done():
						close(disconnected)
					case <-release:
					}
				}))
				defer server.Close()
				defer close(release)
				client := transport.DefaultClient()
				defer client.Close()
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				result := make(chan error, 1)
				go func() {
					var err error
					if method == http.MethodGet {
						_, err = client.Get(ctx, server.URL)
					} else {
						_, err = client.Post(ctx, server.URL, "text/plain", strings.NewReader("body"))
					}
					result <- err
				}()
				await(t, ready, "request reached server")
				cancel()
				select {
				case err := <-result:
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("error = %v, want context.Canceled", err)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("request did not cancel")
				}
				await(t, disconnected, "response body closed after cancellation")
			})
		}
	}
}

func TestHTTPResponseByteLimit(t *testing.T) {
	if transport.MaxResponseBytes != 16<<20 {
		t.Fatalf("MaxResponseBytes = %d", transport.MaxResponseBytes)
	}
	for _, mode := range []string{"declared", "chunked", "gzip"} {
		for _, extra := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s/extra=%d", mode, extra), func(t *testing.T) {
				data := bytes.Repeat([]byte("x"), transport.MaxResponseBytes+extra)
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch mode {
					case "declared":
						w.Header().Set("Content-Length", strconv.Itoa(len(data)))
					case "chunked":
						w.(http.Flusher).Flush()
					case "gzip":
						w.Header().Set("Content-Encoding", "gzip")
						writer := gzip.NewWriter(w)
						_, _ = writer.Write(data)
						_ = writer.Close()
						return
					}
					_, _ = w.Write(data)
				}))
				defer server.Close()
				client := transport.DefaultClient()
				defer client.Close()
				resp, err := client.Get(context.Background(), server.URL)
				if extra != 0 {
					if !errors.Is(err, transport.ErrResponseTooLarge) {
						t.Fatalf("error = %v, want ErrResponseTooLarge", err)
					}
				} else if err != nil || resp == nil || !bytes.Equal(resp.Body, data) {
					t.Fatalf("exact-limit response rejected or changed: %v", err)
				}
			})
		}
	}
}

func TestHTTPStopsAndClosesOversizedBody(t *testing.T) {
	for _, mode := range []string{"declared", "chunked", "post"} {
		t.Run(mode, func(t *testing.T) {
			disconnected, release := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode == "declared" {
					w.Header().Set("Content-Length", strconv.Itoa(transport.MaxResponseBytes+1))
					w.(http.Flusher).Flush()
				} else {
					w.(http.Flusher).Flush()
					_, _ = w.Write(bytes.Repeat([]byte("x"), transport.MaxResponseBytes+1))
					w.(http.Flusher).Flush()
				}
				select {
				case <-r.Context().Done():
					close(disconnected)
				case <-release:
				}
			}))
			defer server.Close()
			defer close(release)
			client := transport.DefaultClient()
			defer client.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var err error
			if mode == "post" {
				_, err = client.Post(ctx, server.URL, "text/plain", strings.NewReader("request"))
			} else {
				_, err = client.Get(ctx, server.URL)
			}
			if !errors.Is(err, transport.ErrResponseTooLarge) {
				t.Fatalf("error = %v, want early ErrResponseTooLarge", err)
			}
			await(t, disconnected, "oversized response body closed")
		})
	}
}

// qc:BR-147
func TestGetRejectsOversizedResponseHeaders(t *testing.T) {
	const fields = transport.MaxResponseHeaderBytes/1024 + 2
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < fields; i++ {
			w.Header().Add("X-Pad", strings.Repeat("y", 1023))
		}
		_, _ = w.Write([]byte("body"))
	}))
	defer server.Close()
	client := transport.DefaultClient()
	defer client.Close()
	resp, err := client.Get(context.Background(), server.URL)
	if err == nil {
		t.Fatalf("accepted a header block over %d bytes (%d fields, body %q)",
			transport.MaxResponseHeaderBytes, fields, resp.Body)
	}
}

// qc:BR-147
func TestGetAcceptsLargeResponseHeadersUnderTheCap(t *testing.T) {
	const fields = 250
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < fields; i++ {
			w.Header().Add("X-Pad", strings.Repeat("y", 1023))
		}
		_, _ = w.Write([]byte("body"))
	}))
	defer server.Close()
	client := transport.DefaultClient()
	defer client.Close()
	resp, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("refused a %d KiB header block under the %d KiB cap: %v",
			fields, transport.MaxResponseHeaderBytes>>10, err)
	}
	pad := resp.Headers["X-Pad"]
	if want := fields*1023 + (fields-1)*len(", "); len(pad) != want {
		t.Fatalf("header block arrived as %d bytes, want %d", len(pad), want)
	}
	if !bytes.Equal(resp.Body, []byte("body")) {
		t.Fatalf("body = %q, want %q", resp.Body, "body")
	}
}

// qc:BR-147
func TestGetRejectsMalformedResponseHeaders(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nHeaderWithoutColon\r\nContent-Length: 0\r\n\r\n")
	}()

	client := transport.DefaultClient()
	defer client.Close()
	resp, err := client.Get(context.Background(), "http://"+ln.Addr().String()+"/")
	if err == nil {
		t.Fatalf("malformed header block accepted with body %q", resp.Body)
	}
}

// qc:BR-148
func TestGetReportsTruncatedResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("short"))
	}))
	defer server.Close()

	client := transport.DefaultClient()
	defer client.Close()
	resp, err := client.Get(context.Background(), server.URL)
	if err == nil {
		t.Fatalf("truncated body accepted as %q", resp.Body)
	}
	if !strings.Contains(err.Error(), "reading body") {
		t.Fatalf("error = %v, want a body read error", err)
	}

	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fine"))
	}))
	defer healthy.Close()
	next, err := client.Get(context.Background(), healthy.URL)
	if err != nil {
		t.Fatalf("client unusable after a truncated body: %v", err)
	}
	if string(next.Body) != "fine" {
		t.Fatalf("next body = %q, want fine", next.Body)
	}
}

// qc:BR-009 BR-010
func TestHTTPRedirectValidation(t *testing.T) {
	for _, target := range []string{"file:///etc/hosts", "ftp://localhost/file", "http://user@localhost/", "http://localhost:65536", "http://bad-.example/"} {
		t.Run(target, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, target, http.StatusFound)
			}))
			defer server.Close()
			client := transport.DefaultClient()
			defer client.Close()
			if _, err := client.Get(context.Background(), server.URL); err == nil {
				t.Fatalf("followed forbidden redirect to %q", target)
			}
		})
	}
	for _, count := range []int{10, 11} {
		t.Run(fmt.Sprintf("hops=%d", count), func(t *testing.T) {
			var hits atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
				if n < count {
					http.Redirect(w, r, fmt.Sprintf("/%d", n+1), http.StatusFound)
					return
				}
				_, _ = io.WriteString(w, "done")
			}))
			defer server.Close()
			client := transport.DefaultClient()
			defer client.Close()
			resp, err := client.Get(context.Background(), server.URL+"/0")
			if count == 10 {
				if err != nil {
					t.Fatalf("ten redirects should succeed: %v", err)
				}
				if resp.URL != server.URL+"/10" {
					t.Fatalf("final URL = %q, want %q", resp.URL, server.URL+"/10")
				}
				if string(resp.Body) != "done" {
					t.Fatalf("final body = %q, want the last hop's body", resp.Body)
				}
				if got := hits.Load(); got != 11 {
					t.Fatalf("server saw %d requests, want 11 (initial + ten redirects)", got)
				}
			} else {
				if err == nil {
					t.Fatal("followed more than ten redirects")
				}
				if !strings.Contains(err.Error(), "too many redirects") {
					t.Fatalf("error = %v, want the redirect limit", err)
				}
				if got := hits.Load(); got != 11 {
					t.Fatalf("server saw %d requests, want the eleven before the limit stops the chain", got)
				}
			}
		})
	}
	t.Run("loop", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			http.Redirect(w, r, "/loop", http.StatusFound)
		}))
		defer server.Close()
		client := transport.DefaultClient()
		defer client.Close()
		_, err := client.Get(context.Background(), server.URL)
		if err == nil {
			t.Fatal("redirect loop succeeded")
		}
		if !strings.Contains(err.Error(), "too many redirects") {
			t.Fatalf("error = %v, want the redirect limit", err)
		}
		if got := hits.Load(); got != 11 {
			t.Fatalf("loop server saw %d requests, want the chain bounded at 11", got)
		}
	})
}

func TestHTTPTimeoutAndTLSVerification(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		defer server.Close()
		client := transport.DefaultClient()
		defer client.Close()
		client.SetTimeout(50 * time.Millisecond)
		if _, err := client.Get(context.Background(), server.URL); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("timeout error = %v", err)
		}
	})
	t.Run("untrusted TLS", func(t *testing.T) {
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		server.Config.ErrorLog = log.New(io.Discard, "", 0)
		server.StartTLS()
		defer server.Close()
		client := transport.DefaultClient()
		defer client.Close()
		if _, err := client.Get(context.Background(), server.URL); err == nil {
			t.Fatal("accepted untrusted TLS certificate")
		}
	})
}

func TestFileResponse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "page with # and %.html")
	if err := os.WriteFile(path, []byte("<p>local</p>"), 0600); err != nil {
		t.Fatal(err)
	}
	client := transport.DefaultClient()
	defer client.Close()
	for _, host := range []string{"", "localhost"} {
		fileURL := (&url.URL{Scheme: "file", Host: host, Path: path}).String()
		resp, err := client.Get(context.Background(), fileURL)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 200 || resp.URL != fileURL || string(resp.Body) != "<p>local</p>" || !strings.HasPrefix(resp.Headers["Content-Type"], "text/html") {
			t.Fatalf("file response = %+v", resp)
		}
		if _, err := client.Post(context.Background(), fileURL, "text/plain", strings.NewReader("overwrite")); err == nil {
			t.Fatal("Post accepted file URL")
		}
	}
}

func TestFileBoundaries(t *testing.T) {
	client := transport.DefaultClient()
	defer client.Close()
	for _, path := range []string{t.TempDir(), os.DevNull} {
		fileURL := (&url.URL{Scheme: "file", Path: path}).String()
		if _, err := client.Get(context.Background(), fileURL); err == nil {
			t.Errorf("accepted nonregular file %q", path)
		}
	}
	path := filepath.Join(t.TempDir(), "body.html")
	for _, size := range []int{transport.MaxResponseBytes, transport.MaxResponseBytes + 1} {
		if err := os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0600); err != nil {
			t.Fatal(err)
		}
		fileURL := (&url.URL{Scheme: "file", Path: path}).String()
		resp, err := client.Get(context.Background(), fileURL)
		if size > transport.MaxResponseBytes {
			if !errors.Is(err, transport.ErrResponseTooLarge) {
				t.Fatalf("file size error = %v", err)
			}
		} else if err != nil || len(resp.Body) != size {
			t.Fatalf("exact-limit file rejected: %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := client.Get(ctx, fileURL); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled file read = %v", err)
		}
	}
}

func TestFilePathTraversal(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secret, []byte("sensitive"), 0600); err != nil {
		t.Fatal(err)
	}
	subdir := filepath.Join(dir, "sub")
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	client := transport.DefaultClient()
	defer client.Close()
	traversal := filepath.Join(subdir, "..", "secret.txt")
	fileURL := (&url.URL{Scheme: "file", Path: traversal}).String()
	resp, err := client.Get(context.Background(), fileURL)
	if err != nil {
		t.Fatalf("normalized path should resolve: %v", err)
	}
	if string(resp.Body) != "sensitive" {
		t.Fatalf("body = %q, want %q", resp.Body, "sensitive")
	}
	cleanURL := (&url.URL{Scheme: "file", Path: secret}).String()
	if resp.URL != cleanURL {
		t.Fatalf("URL = %q, want cleaned %q", resp.URL, cleanURL)
	}
}

// qc:BR-011
func TestHTTPSDowngradeRedirectRejected(t *testing.T) {
	var plainHits, tlsHits atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plainHits.Add(1)
		_, _ = io.WriteString(w, "downgraded")
	}))
	defer plain.Close()
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tlsHits.Add(1)
		http.Redirect(w, r, plain.URL, http.StatusFound)
	}))
	defer tlsSrv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(tlsSrv.Certificate())
	client := transport.DefaultClientWithTLS(&tls.Config{RootCAs: roots})
	defer client.Close()
	_, err := client.Get(context.Background(), tlsSrv.URL)
	if err == nil {
		t.Fatal("HTTPS-to-HTTP redirect should be rejected")
	}
	if !strings.Contains(err.Error(), "refusing HTTPS-to-HTTP downgrade") {
		t.Errorf("error = %v, want 'refusing HTTPS-to-HTTP downgrade'", err)
	}
	if got := tlsHits.Load(); got != 1 {
		t.Fatalf("secure origin saw %d requests, want its one redirecting response", got)
	}
	if got := plainHits.Load(); got != 0 {
		t.Fatalf("downgrade target saw %d requests, want none: the policy must stop before connecting", got)
	}
}

func TestSetCookiePreservation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "a=1; Expires=Wed, 09 Jun 2026 10:00:00 GMT")
		w.Header().Add("Set-Cookie", "b=2; Expires=Thu, 10 Jun 2026 10:00:00 GMT")
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()
	client := transport.DefaultClient()
	defer client.Close()
	resp, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	cookies := resp.Headers["Set-Cookie"]
	if !strings.Contains(cookies, "\n") {
		t.Fatalf("Set-Cookie should use newline separator, got %q", cookies)
	}
	parts := strings.Split(cookies, "\n")
	if len(parts) != 2 {
		t.Fatalf("expected 2 cookies, got %d: %q", len(parts), cookies)
	}
	if !strings.Contains(parts[0], "a=1") || !strings.Contains(parts[1], "b=2") {
		t.Fatalf("cookies = %q", cookies)
	}
}

func await(t *testing.T, ch <-chan struct{}, description string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", description)
	}
}

func TestRedactURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://example.com/search?q=token123&page=2", "https://example.com/search"},
		{"https://user:pass@example.com/", "https://example.com/"},
		{"https://example.com/page#secret-fragment", "https://example.com/page"},
		{"https://example.com/a?x=1#y", "https://example.com/a"},
		{"http://127.0.0.1:8080/p?k=v", "http://127.0.0.1:8080/p"},
		{"https://example.com/", "https://example.com/"},
		{"file:///tmp/page.html", "file:///tmp/page.html"},
		{"://bad url", "(unparseable URL)"},
	}
	for _, tc := range cases {
		if got := transport.RedactURL(tc.in); got != tc.want {
			t.Errorf("RedactURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestClientErrorsOmitQuerySecrets(t *testing.T) {
	client := transport.DefaultClient()
	defer client.Close()
	_, err := client.Get(context.Background(), "http://127.0.0.1:1/unreachable?token=secret123")
	if err == nil {
		t.Fatal("Get against a closed port succeeded")
	}
	if strings.Contains(err.Error(), "secret123") {
		t.Fatalf("client error leaks query secret: %v", err)
	}
	if !strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("client error = %v, want the host kept for diagnosis", err)
	}
}

func TestNetworkLogRecording(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello network log"))
	}))
	defer ts.Close()

	client := transport.DefaultClient()
	defer client.Close()

	nl := client.NetworkLog()
	if nl == nil {
		t.Fatal("expected non-nil NetworkLog from DefaultClient()")
	}
	nl.Clear()

	resp, err := client.Get(context.Background(), ts.URL+"/test-path")
	if err != nil {
		t.Fatalf("client.Get: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status code = %d, want 200", resp.StatusCode)
	}

	traces := nl.List()
	if len(traces) != 1 {
		t.Fatalf("expected 1 trace, got %d", len(traces))
	}
	tr := traces[0]
	if tr.Method != "GET" {
		t.Errorf("Method = %q, want GET", tr.Method)
	}
	if tr.StatusCode != 200 {
		t.Errorf("StatusCode = %d, want 200", tr.StatusCode)
	}
	if !strings.Contains(tr.URL, "/test-path") {
		t.Errorf("URL = %q, want containing /test-path", tr.URL)
	}
	if tr.Bytes != len("hello network log") {
		t.Errorf("Bytes = %d, want %d", tr.Bytes, len("hello network log"))
	}
	if tr.Duration < 0 {
		t.Errorf("Duration = %v, want >= 0", tr.Duration)
	}

	nl.Clear()
	if len(nl.List()) != 0 {
		t.Errorf("expected empty traces after Clear(), got %d", len(nl.List()))
	}
}

func TestAcceptHeaderAdvertisesOnlyDecodableImageTypes(t *testing.T) {
	seen := make(chan http.Header, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Clone()
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	client := transport.DefaultClient()
	defer client.Close()
	resp, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "ok" {
		t.Fatalf("body = %q", resp.Body)
	}
	accept := (<-seen).Get("Accept")
	want := "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7"
	if accept != want {
		t.Fatalf("Accept = %q, want %q", accept, want)
	}
	decodable := map[string]bool{
		"image/png":     true,
		"image/jpeg":    true,
		"image/gif":     true,
		"image/webp":    true,
		"image/bmp":     true,
		"image/svg+xml": true,
		"image/apng":    true,
	}
	for _, part := range strings.Split(accept, ",") {
		mediaType := strings.TrimSpace(strings.Split(part, ";")[0])
		if strings.HasPrefix(mediaType, "image/") && !decodable[mediaType] {
			t.Errorf("Accept advertises %s but no decoder is registered for it", mediaType)
		}
	}
}
