package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/net"
)

type shutdownFontClient struct {
	net.HTTP
	docURL                     string
	started, canceled, release chan struct{}
}

func (c *shutdownFontClient) Get(ctx context.Context, u string) (*net.Response, error) {
	if u == c.docURL {
		return &net.Response{
			URL: u, StatusCode: 200, Headers: map[string]string{"Content-Type": "text/html"},
			Body: []byte(`<!doctype html><style>@font-face{font-family:exitqa;src:url("/slow.woff2")}body{font-family:exitqa}</style><p id="ready">Close me while font loads</p>`),
		}, nil
	}
	if strings.HasSuffix(u, "/slow.woff2") {
		close(c.started)
		<-ctx.Done()
		close(c.canceled)
		<-c.release
		return nil, ctx.Err()
	}
	return nil, errors.New("unexpected QA request")
}

func TestE2EClosingBrowserWaitsForDeferredFontCompletion(t *testing.T) {
	b := newBrowserE2E(t)
	const url = "https://shutdown-font.example.test/"
	c := &shutdownFontClient{
		HTTP: b.f.client, docURL: url, started: make(chan struct{}),
		canceled: make(chan struct{}), release: make(chan struct{}),
	}
	b.f.client = c
	b.navigateViaAddressBar(t, url)
	select {
	case <-c.started:
	case <-time.After(e2eWaitLimit):
		t.Fatal("deferred font did not start")
	}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		b.close(t)
	}()
	select {
	case <-c.canceled:
	case <-time.After(e2eWaitLimit):
		close(c.release)
		<-closed
		t.Fatal("font did not see browser cancellation")
	}
	select {
	case <-closed:
		close(c.release)
		t.Fatal("headless teardown returned before the deferred font callback finished")
	case <-time.After(150 * time.Millisecond):
		close(c.release)
	}
	select {
	case <-closed:
	case <-time.After(e2eWaitLimit):
		t.Error("headless teardown did not finish after releasing the font")
	}
}
