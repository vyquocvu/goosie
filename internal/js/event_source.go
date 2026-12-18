package js

import (
	"context"
	"errors"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

type StreamResponse struct {
	Body    io.ReadCloser
	Status  int
	Headers map[string]string
	URL     string
}

type StreamFetcher func(ctx context.Context, url string) (*StreamResponse, error)

type eventSourceEvent struct {
	typ    string
	data   string
	lastID string
	origin string
}

type eventSource struct {
	obj             *goja.Object
	url             string
	origin          string
	withCredentials bool
	handlers        map[string]goja.Value

	mu        sync.Mutex
	ready     int
	pending   []eventSourceEvent
	closed    bool
	cancel    context.CancelFunc
	reconnect time.Duration
	body      io.ReadCloser
}

const (
	eventSourceConnecting = 0
	eventSourceOpen       = 1
	eventSourceClosed     = 2
)

const defaultEventSourceRetry = 3 * time.Second

func (r *Runtime) setupEventSource() {
	proto := r.vm.NewObject()
	ctorVal := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		if call.Argument(0) == nil || goja.IsUndefined(call.Argument(0)) {
			panic(r.vm.NewTypeError("Failed to construct 'EventSource': 1 argument required, but only 0 present."))
		}
		target := r.resolveFetchURL(call.Argument(0).String())
		if u, err := parseAbsoluteHTTPURL(target); err != nil || u == nil {
			panic(r.domError("SyntaxError", "Failed to construct 'EventSource': The URL '"+target+"' is invalid."))
		}
		if csp := r.opts.CSP; csp != nil && !csp.AllowsConnect(target, r.opts.URL) {
			panic(r.domError("SecurityError", "Failed to construct 'EventSource': blocked by Content-Security-Policy."))
		}
		withCredentials := false
		if opts, ok := call.Argument(1).(*goja.Object); ok {
			if v := opts.Get("withCredentials"); v != nil && !goja.IsUndefined(v) {
				withCredentials = v.ToBoolean()
			}
		}
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(proto)
		es := &eventSource{
			obj:             obj,
			url:             target,
			origin:          getOrigin(target),
			withCredentials: withCredentials,
			handlers:        map[string]goja.Value{},
			reconnect:       defaultEventSourceRetry,
		}
		ctx, cancel := context.WithCancel(context.Background())
		es.cancel = cancel
		r.eventSourceMu.Lock()
		if len(r.eventSources) >= maxEventSources {
			r.eventSourceMu.Unlock()
			cancel()
			panic(r.domError("QuotaExceededError", "Failed to construct 'EventSource': too many open connections."))
		}
		r.eventSources = append(r.eventSources, es)
		r.eventSourceMu.Unlock()
		if r.opts.StreamFetcher == nil {
			es.mu.Lock()
			es.ready = eventSourceClosed
			es.pending = append(es.pending, eventSourceEvent{typ: "error"})
			es.mu.Unlock()
		} else {
			go r.runEventSource(ctx, es)
		}
		return obj
	})
	ctorObj := ctorVal.(*goja.Object)
	_ = ctorObj.DefineDataProperty("prototype", proto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = proto.DefineDataProperty("constructor", ctorVal, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	for name, value := range map[string]int{"CONNECTING": eventSourceConnecting, "OPEN": eventSourceOpen, "CLOSED": eventSourceClosed} {
		_ = ctorObj.Set(name, value)
		_ = proto.Set(name, value)
	}
	r.defineInterfaceToStringTag("EventSource", proto)
	r.initializeGenericEventTarget(proto)
	_ = proto.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		r.addGenericEventListener(call)
		return goja.Undefined()
	})
	_ = proto.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		r.jsRemoveGenericEventListener(call)
		return goja.Undefined()
	})
	_ = proto.Set("dispatchEvent", func(call goja.FunctionCall) goja.Value {
		return r.dispatchGenericEvent(call)
	})
	sourceOf := func(this goja.Value) *eventSource {
		obj, _ := this.(*goja.Object)
		if obj == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		return r.eventSourceFor(obj)
	}
	_ = proto.DefineAccessorProperty("url", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(sourceOf(call.This).url)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("withCredentials", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(sourceOf(call.This).withCredentials)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("readyState", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		es := sourceOf(call.This)
		es.mu.Lock()
		defer es.mu.Unlock()
		return r.vm.ToValue(es.ready)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	for _, name := range []string{"open", "message", "error"} {
		name := name
		_ = proto.DefineAccessorProperty("on"+name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			es := sourceOf(call.This)
			if h := es.handlers[name]; h != nil {
				return h
			}
			return goja.Null()
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			es := sourceOf(call.This)
			if _, ok := goja.AssertFunction(call.Argument(0)); ok {
				es.handlers[name] = call.Argument(0)
			} else {
				delete(es.handlers, name)
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	_ = proto.Set("close", func(call goja.FunctionCall) goja.Value {
		es := sourceOf(call.This)
		es.mu.Lock()
		es.closed = true
		es.ready = eventSourceClosed
		es.pending = nil
		body := es.body
		es.body = nil
		es.mu.Unlock()
		if body != nil {
			_ = body.Close()
		}
		if es.cancel != nil {
			es.cancel()
		}
		return goja.Undefined()
	})
	_ = r.vm.Set("EventSource", ctorVal)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("EventSource", ctorVal)
		}
	}
}

const maxEventSources = 32

func (r *Runtime) eventSourceFor(obj *goja.Object) *eventSource {
	r.eventSourceMu.Lock()
	defer r.eventSourceMu.Unlock()
	for _, es := range r.eventSources {
		if es.obj == obj {
			return es
		}
	}
	panic(r.vm.NewTypeError("Illegal invocation"))
}

func (r *Runtime) runEventSource(ctx context.Context, es *eventSource) {
	fetcher := r.opts.StreamFetcher
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		resp, err := fetcher(ctx, es.url)
		if err != nil {
			es.queue(eventSourceEvent{typ: "error"})
			if !es.wait(ctx) {
				return
			}
			continue
		}
		contentType := ""
		for k, v := range resp.Headers {
			if strings.EqualFold(k, "content-type") {
				contentType = strings.ToLower(v)
			}
		}
		if resp.Status != 200 || !strings.HasPrefix(strings.TrimSpace(contentType), "text/event-stream") {
			_ = resp.Body.Close()
			es.queue(eventSourceEvent{typ: "error"})
			es.mu.Lock()
			es.ready = eventSourceClosed
			es.closed = true
			es.mu.Unlock()
			return
		}
		es.mu.Lock()
		if es.closed {
			es.mu.Unlock()
			_ = resp.Body.Close()
			return
		}
		es.ready = eventSourceOpen
		es.body = resp.Body
		es.mu.Unlock()
		es.queue(eventSourceEvent{typ: "open"})
		lastID := ""
		reader := &sseParser{reader: resp.Body, dispatch: func(e eventSourceEvent) {
			if e.lastID == "" {
				e.lastID = lastID
			} else {
				lastID = e.lastID
			}
			e.origin = es.origin
			es.queue(e)
		}, setRetry: func(d time.Duration) {
			es.mu.Lock()
			es.reconnect = d
			es.mu.Unlock()
		}}
		_ = reader.run()
		_ = resp.Body.Close()
		es.mu.Lock()
		es.body = nil
		es.mu.Unlock()
		es.queue(eventSourceEvent{typ: "error"})
		if !es.wait(ctx) {
			return
		}
	}
}

func (es *eventSource) queue(e eventSourceEvent) {
	es.mu.Lock()
	es.pending = append(es.pending, e)
	es.mu.Unlock()
}

func (es *eventSource) wait(ctx context.Context) bool {
	es.mu.Lock()
	if es.closed {
		es.mu.Unlock()
		return false
	}
	delay := es.reconnect
	es.mu.Unlock()
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (r *Runtime) drainEventSources() {
	r.eventSourceMu.Lock()
	sources := append([]*eventSource(nil), r.eventSources...)
	r.eventSourceMu.Unlock()
	for _, es := range sources {
		es.mu.Lock()
		pending := es.pending
		es.pending = nil
		es.mu.Unlock()
		for _, e := range pending {
			r.dispatchEventSourceEvent(es, e)
		}
	}
}

func (r *Runtime) dispatchEventSourceEvent(es *eventSource, e eventSourceEvent) {
	if es.obj == nil {
		return
	}
	var ev *goja.Object
	init := r.vm.NewObject()
	_ = init.Set("data", e.data)
	_ = init.Set("origin", e.origin)
	_ = init.Set("lastEventId", e.lastID)
	if v, err := r.vm.New(r.vm.Get("MessageEvent"), r.vm.ToValue(e.typ), init); err == nil {
		ev = v
	}
	if ev == nil {
		if v, err := r.vm.New(r.vm.Get("Event"), r.vm.ToValue(e.typ)); err == nil {
			ev = v
		} else {
			ev = r.vm.NewObject()
			_ = ev.Set("type", e.typ)
		}
	}
	_ = ev.Set("target", es.obj)
	_ = ev.Set("currentTarget", es.obj)
	_ = ev.Set("isTrusted", true)
	_ = r.dispatchGenericEvent(goja.FunctionCall{This: es.obj, Arguments: []goja.Value{ev}})
	if handler := es.handlers[e.typ]; handler != nil {
		if fn, ok := goja.AssertFunction(handler); ok {
			_, _ = fn(es.obj, ev)
		}
	}
}

type sseParser struct {
	reader    io.Reader
	dispatch  func(eventSourceEvent)
	setRetry  func(time.Duration)
	dataLines []string
	eventType string
	lastID    string
}

func (p *sseParser) run() error {
	var pending []byte
	buf := make([]byte, 4096)
	first := true
	for {
		n, err := p.reader.Read(buf)
		if n > 0 {
			pending = append(pending, buf[:n]...)
			if first {
				pending = []byte(strings.TrimPrefix(string(pending), "\uFEFF"))
				first = false
			}
			for {
				idx, sepLen := sseLineEnd(pending)
				if idx < 0 {
					break
				}
				line := string(pending[:idx])
				pending = pending[idx+sepLen:]
				p.processLine(line)
			}
		}
		if err != nil {
			if err == io.EOF && len(pending) > 0 {
				p.processLine(string(pending))
				p.dispatchPending()
			}
			return err
		}
	}
}

func sseLineEnd(b []byte) (int, int) {
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '\r':
			if i+1 < len(b) && b[i+1] == '\n' {
				return i, 2
			}
			return i, 1
		case '\n':
			return i, 1
		}
	}
	return -1, 0
}

func (p *sseParser) processLine(line string) {
	if line == "" {
		p.dispatchPending()
		return
	}
	if strings.HasPrefix(line, ":") {
		return
	}
	field, value, found := strings.Cut(line, ":")
	if !found {
		value = ""
	} else {
		value = strings.TrimPrefix(value, " ")
	}
	switch field {
	case "data":
		p.dataLines = append(p.dataLines, value)
	case "event":
		p.eventType = value
	case "id":
		if !strings.ContainsRune(value, '\x00') {
			p.lastID = value
		}
	case "retry":
		if value != "" && strings.Trim(value, "0123456789") == "" {
			if ms, err := time.ParseDuration(value + "ms"); err == nil && p.setRetry != nil {
				p.setRetry(ms)
			}
		}
	}
}

func (p *sseParser) dispatchPending() {
	typ := p.eventType
	if typ == "" {
		typ = "message"
	}
	if len(p.dataLines) > 0 && p.dispatch != nil {
		p.dispatch(eventSourceEvent{typ: typ, data: strings.Join(p.dataLines, "\n"), lastID: p.lastID})
	}
	p.dataLines = nil
	p.eventType = ""
}

func parseAbsoluteHTTPURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("not an absolute http(s) URL")
	}
	return u, nil
}
