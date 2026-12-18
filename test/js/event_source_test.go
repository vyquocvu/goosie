package js_test

import (
	"context"
	"io"
	"runtime"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func eventSourceRuntime(t *testing.T, fetcher js.StreamFetcher) *js.Runtime {
	t.Helper()
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	return newRuntime(t, js.Options{URL: "https://example.test/page", DOM: doc, StreamFetcher: fetcher})
}

func tickUntilNum(t *testing.T, rt *js.Runtime, description, name string, want int) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		rt.Tick()
		if v, ok := rt.Global(name); ok && v.Num == float64(want) {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("timed out waiting for %s", description)
}

func tickUntilStr(t *testing.T, rt *js.Runtime, description, name, want string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		rt.Tick()
		if v, ok := rt.Global(name); ok && v.Str == want {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("timed out waiting for %s", description)
}

func TestEventSourceShape(t *testing.T) {
	rt := eventSourceRuntime(t, nil)
	runJSCases(t, rt, []jsCase{
		{"constructor", `typeof EventSource`, "function"},
		{"instance constants", `(function(){var es=new EventSource('https://example.test/sse');return [es.CONNECTING,es.OPEN,es.CLOSED].join()})()`, "0,1,2"},
		{"constructor constants", `[EventSource.CONNECTING,EventSource.OPEN,EventSource.CLOSED].join()`, "0,1,2"},
		{"url getter is absolute", `new EventSource('/sse').url`, "https://example.test/sse"},
		{"withCredentials default", `new EventSource('/sse').withCredentials`, "false"},
		{"withCredentials option", `new EventSource('/sse',{withCredentials:true}).withCredentials`, "true"},
		{"toStringTag", `Object.prototype.toString.call(new EventSource('/sse'))`, "[object EventSource]"},
		{"missing argument throws", `(function(){try{new EventSource()}catch(e){return e.name}})()`, "TypeError"},
		{"invalid url throws", `(function(){try{new EventSource('mailto:a@b.c')}catch(e){return e.name}})()`, "SyntaxError"},
		{"without a fetcher closes", `(function(){var es=new EventSource('/sse');return es.readyState})()`, "2"},
	})
}

func TestEventSourceDeliversMessages(t *testing.T) {
	pr, pw := io.Pipe()
	fetches := make(chan string, 8)
	rt := eventSourceRuntime(t, func(ctx context.Context, url string) (*js.StreamResponse, error) {
		fetches <- url
		return &js.StreamResponse{Body: pr, Status: 200, Headers: map[string]string{"Content-Type": "text/event-stream"}, URL: url}, nil
	})
	runJSCases(t, rt, []jsCase{
		{"listeners installed", `(function(){
			window.__msgs=[]; window.__custom=[]; window.__opened=0; window.__isMessageEvent=false; window.__msgCount=0; window.__customCount=0;
			var es=new EventSource('/sse');
			window.__es=es;
			es.onopen=function(){window.__opened++};
			es.onmessage=function(e){window.__msgs.push(e.data); window.__msgCount++; window.__isMessageEvent = e instanceof MessageEvent; window.__origin=e.origin};
			es.addEventListener('custom',function(e){window.__custom.push(e.data+':'+e.lastEventId); window.__customCount++});
			return es.readyState !== 2})()`, "true"},
	})
	if _, err := pw.Write([]byte("data: hello\n\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	tickUntilNum(t, rt, "first message", "__msgCount", 1)
	runJSCases(t, rt, []jsCase{
		{"message data", `window.__msgs.join()`, "hello"},
		{"message is MessageEvent", `String(window.__isMessageEvent)`, "true"},
		{"message origin", `window.__origin`, "https://example.test"},
		{"open fired", `window.__opened`, "1"},
		{"readyState open", `window.__es.readyState`, "1"},
	})
	if _, err := pw.Write([]byte("event: custom\nid: 7\ndata: a\ndata: b\n\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	tickUntilNum(t, rt, "custom event", "__customCount", 1)
	runJSCases(t, rt, []jsCase{
		{"custom event data joins lines", `window.__custom.join()`, "a\nb:7"},
	})
	runJSCases(t, rt, []jsCase{
		{"close sets closed", `(function(){window.__es.close();return window.__es.readyState})()`, "2"},
	})
	for i := 0; i < 50; i++ {
		rt.Tick()
	}
	runJSCases(t, rt, []jsCase{
		{"no message after close", `window.__msgs.length`, "1"},
	})
	_ = pw.Close()
	select {
	case url := <-fetches:
		if url != "https://example.test/sse" {
			t.Errorf("fetched %q, want the resolved url", url)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream fetcher never ran")
	}
}

func TestEventSourceReconnects(t *testing.T) {
	bodies := [][]byte{
		[]byte("retry: 1\ndata: first\n\n"),
		[]byte("data: second\n\n"),
	}
	calls := 0
	rt := eventSourceRuntime(t, func(ctx context.Context, url string) (*js.StreamResponse, error) {
		body := bodies[len(bodies)-1]
		if calls < len(bodies) {
			body = bodies[calls]
		}
		calls++
		return &js.StreamResponse{Body: io.NopCloser(&sliceReader{data: body}), Status: 200, Headers: map[string]string{"Content-Type": "text/event-stream"}, URL: url}, nil
	})
	runJSCases(t, rt, []jsCase{
		{"collector installed", `(function(){window.__seen=[];window.__seenCount=0;var es=new EventSource('/sse');es.onmessage=function(e){window.__seen.push(e.data);window.__seenCount++};return 'ok'})()`, "ok"},
	})
	tickUntilNum(t, rt, "both messages across one reconnect", "__seenCount", 2)
}

type sliceReader struct {
	data []byte
	off  int
}

func (s *sliceReader) Read(p []byte) (int, error) {
	if s.off >= len(s.data) {
		return 0, io.EOF
	}
	n := copy(p, s.data[s.off:])
	s.off += n
	return n, nil
}

func TestEventSourceFailsOnBadResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		ctype  string
	}{
		{"non-200", 404, "text/event-stream"},
		{"wrong content type", 200, "text/html"},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			rt := eventSourceRuntime(t, func(ctx context.Context, url string) (*js.StreamResponse, error) {
				return &js.StreamResponse{Body: io.NopCloser(&sliceReader{}), Status: tc.status, Headers: map[string]string{"Content-Type": tc.ctype}, URL: url}, nil
			})
			runJSCases(t, rt, []jsCase{
				{"error collector", `(function(){window.__errors=0;window.__es=new EventSource('/sse');window.__es.onerror=function(){window.__errors++};return 'ok'})()`, "ok"},
			})
			tickUntilNum(t, rt, "error event", "__errors", 1)
			rt.Tick()
			runJSCases(t, rt, []jsCase{
				{"closed after fatal response", `(window.__esState = window.__es.readyState), window.__esState`, "2"},
			})
		})
	}
}
