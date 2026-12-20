package js_test

import (
	"runtime"
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func pumpRuntimeTick(t *testing.T, rt *js.Runtime) {
	t.Helper()
	for i := 0; i < 100; i++ {
		rt.Tick()
	}
}

func waitForExpr(t *testing.T, rt *js.Runtime, expr, want string) {
	t.Helper()
	for i := 0; i < 5000; i++ {
		rt.Tick()
		if err := rt.Run(`window.__probe = String(`+expr+`)`, ""); err != nil {
			t.Fatalf("probe %s: %v", expr, err)
		}
		if v, ok := rt.Global("__probe"); ok && v.Str == want {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("timed out waiting for %s == %s", expr, want)
}

func resourceTimingRuntime(t *testing.T, fetcher js.HTTPFetcher) *js.Runtime {
	t.Helper()
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	return newRuntime(t, js.Options{URL: "https://example.test/page", DOM: doc, HTTPClient: fetcher})
}

func TestResourceTimingForFetch(t *testing.T) {
	fetcher := &mockFetcher{responses: map[string]*js.FetchResponse{
		"https://example.test/data": {Status: 200, StatusText: "OK", Body: []byte("hello")},
	}}
	rt := resourceTimingRuntime(t, fetcher)
	runJSCases(t, rt, []jsCase{
		{"resource entries start empty", `performance.getEntriesByType('resource').length`, "0"},
		{"fetch scheduled", `(function(){window.__fetched=null;fetch('https://example.test/data').then(function(r){return r.text()}).then(function(t){window.__fetched=t});return 'scheduled'})()`, "scheduled"},
	})
	waitForExpr(t, rt, `window.__fetched`, "hello")
	runJSCases(t, rt, []jsCase{
		{"fetch completed", `window.__fetched`, "hello"},
		{"one resource entry", `performance.getEntriesByType('resource').length`, "1"},
		{"entry name", `performance.getEntriesByType('resource')[0].name`, "https://example.test/data"},
		{"entry type", `performance.getEntriesByType('resource')[0].entryType`, "resource"},
		{"initiator type", `performance.getEntriesByType('resource')[0].initiatorType`, "fetch"},
		{"same-origin sizes", `(function(){var e=performance.getEntriesByType('resource')[0];return e.transferSize+','+e.encodedBodySize+','+e.decodedBodySize})()`, "5,5,5"},
		{"responseEnd at least startTime", `(function(){var e=performance.getEntriesByType('resource')[0];return e.responseEnd >= e.startTime})()`, "true"},
		{"toJSON includes initiatorType", `JSON.parse(JSON.stringify(performance.getEntriesByType('resource')[0])).initiatorType`, "fetch"},
	})
}

func TestResourceTimingCrossOriginHidesSizes(t *testing.T) {
	fetcher := &mockFetcher{responses: map[string]*js.FetchResponse{
		"https://cdn.example/asset": {Status: 200, StatusText: "OK", Body: []byte("cross-origin body"), Headers: map[string]string{
			"Access-Control-Allow-Origin":  "*",
			"Access-Control-Allow-Methods": "GET",
		}},
	}}
	rt := resourceTimingRuntime(t, fetcher)
	if err := rt.Run(`fetch('https://cdn.example/asset').catch(function(){})`, ""); err != nil {
		t.Fatalf("run: %v", err)
	}
	waitForExpr(t, rt, `performance.getEntriesByType('resource').length`, "1")
	runJSCases(t, rt, []jsCase{
		{"cross-origin entry exists", `performance.getEntriesByType('resource').length`, "1"},
		{"cross-origin sizes are zero", `(function(){var e=performance.getEntriesByType('resource')[0];return e.transferSize+','+e.encodedBodySize+','+e.decodedBodySize})()`, "0,0,0"},
	})
}

func TestResourceTimingForXHR(t *testing.T) {
	fetcher := &mockFetcher{responses: map[string]*js.FetchResponse{
		"https://example.test/xhr": {Status: 200, StatusText: "OK", Body: []byte("xhr body")},
	}}
	rt := resourceTimingRuntime(t, fetcher)
	if err := rt.Run(`var x=new XMLHttpRequest();x.open('GET','https://example.test/xhr');x.onload=function(){window.__x=1};x.send()`, ""); err != nil {
		t.Fatalf("run: %v", err)
	}
	waitForExpr(t, rt, `window.__x`, "1")
	runJSCases(t, rt, []jsCase{
		{"xhr completed", `window.__x`, "1"},
		{"xhr resource entry", `performance.getEntriesByType('resource').filter(function(e){return e.initiatorType==='xmlhttprequest'}).length`, "1"},
	})
}

func TestResourceTimingForBeacon(t *testing.T) {
	fetcher := newBeaconFetcher()
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	rt := newRuntime(t, js.Options{URL: "https://example.test/page", DOM: doc, HTTPClient: fetcher})
	runJSCases(t, rt, []jsCase{
		{"beacon accepted", `navigator.sendBeacon('https://example.test/collect', 'hi')`, "true"},
	})
	fetcher.wait(t)
	waitForExpr(t, rt, `performance.getEntriesByType('resource').filter(function(e){return e.initiatorType==='beacon'}).length`, "1")
	runJSCases(t, rt, []jsCase{
		{"beacon resource entry", `performance.getEntriesByType('resource').filter(function(e){return e.initiatorType==='beacon'}).length`, "1"},
	})
}

func TestResourceTimingObserver(t *testing.T) {
	fetcher := &mockFetcher{responses: map[string]*js.FetchResponse{
		"https://example.test/observed": {Status: 200, StatusText: "OK", Body: []byte("x")},
	}}
	rt := resourceTimingRuntime(t, fetcher)
	runJSCases(t, rt, []jsCase{
		{"observer scheduled", `(function(){window.__resources=[];var ob=new PerformanceObserver(function(list){window.__resources=list.getEntries().map(function(e){return e.initiatorType+':'+e.name})});ob.observe({type:'resource'});fetch('https://example.test/observed');return 'scheduled'})()`, "scheduled"},
	})
	waitForExpr(t, rt, `window.__resources.length`, "1")
	runJSCases(t, rt, []jsCase{
		{"observer saw fetch resource", `window.__resources.join()`, "fetch:https://example.test/observed"},
	})
}
