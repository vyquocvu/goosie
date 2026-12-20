package js_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

type beaconCall struct {
	url, method, contentType string
	body                     []byte
}

type beaconFetcher struct {
	mu    sync.Mutex
	calls []beaconCall
	done  chan struct{}
}

func newBeaconFetcher() *beaconFetcher {
	return &beaconFetcher{done: make(chan struct{}, 16)}
}

func (b *beaconFetcher) Fetch(ctx context.Context, url, method string, headers map[string]string, body []byte) (*js.FetchResponse, error) {
	b.mu.Lock()
	b.calls = append(b.calls, beaconCall{url: url, method: method, contentType: headers["Content-Type"], body: append([]byte(nil), body...)})
	b.mu.Unlock()
	b.done <- struct{}{}
	return &js.FetchResponse{Status: 204, StatusText: "No Content"}, nil
}

func (b *beaconFetcher) wait(t *testing.T) beaconCall {
	t.Helper()
	select {
	case <-b.done:
	case <-time.After(2 * time.Second):
		t.Fatal("beacon fetch never happened")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls[len(b.calls)-1]
}

func TestSendBeacon(t *testing.T) {
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	fetcher := newBeaconFetcher()
	rt := newRuntime(t, js.Options{URL: "https://example.test/page", DOM: doc, HTTPClient: fetcher})
	runJSCases(t, rt, []jsCase{
		{"beacon is a function", `typeof navigator.sendBeacon`, "function"},
		{"relative url accepted", `navigator.sendBeacon('/collect', 'hello')`, "true"},
	})
	call := fetcher.wait(t)
	if call.url != "https://example.test/collect" || call.method != "POST" {
		t.Errorf("beacon call = %+v, want POST to the resolved URL", call)
	}
	if call.contentType != "text/plain;charset=UTF-8" || string(call.body) != "hello" {
		t.Errorf("beacon body = %q (%s), want text/plain hello", call.body, call.contentType)
	}

	runJSCases(t, rt, []jsCase{
		{"urlsearchparams body", `navigator.sendBeacon('https://example.test/p', new URLSearchParams('a=1'))`, "true"},
	})
	call = fetcher.wait(t)
	if call.contentType != "application/x-www-form-urlencoded;charset=UTF-8" || string(call.body) != "a=1" {
		t.Errorf("beacon body = %q (%s), want urlencoded a=1", call.body, call.contentType)
	}

	runJSCases(t, rt, []jsCase{
		{"blob body", `navigator.sendBeacon('https://example.test/b', new Blob(['xyz'], {type:'text/x-test'}))`, "true"},
	})
	call = fetcher.wait(t)
	if call.contentType != "text/x-test" || string(call.body) != "xyz" {
		t.Errorf("beacon body = %q (%s), want the blob type and bytes", call.body, call.contentType)
	}

	runJSCases(t, rt, []jsCase{
		{"non-http scheme refused", `navigator.sendBeacon('mailto:a@b.c', 'x')`, "false"},
		{"no args refused", `navigator.sendBeacon()`, "false"},
	})
}
