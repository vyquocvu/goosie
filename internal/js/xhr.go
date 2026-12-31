package js

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

const (
	xhrUnsent = iota
	xhrOpened
	xhrHeadersReceived
	xhrLoading
	xhrDone
)

const MaxConcurrentXHR = 6

const xhrStateKey = "__xhrState__"

type xhrBookkeeping struct {
	client HTTPFetcher
	ctx    context.Context
	mu     sync.Mutex
	active int
}

func setXHRState(r *Runtime, st *xhrBookkeeping) {
	_ = r.vm.Set(xhrStateKey, st)
}

func xhrOf(r *Runtime) *xhrBookkeeping {
	v := r.vm.Get(xhrStateKey)
	if v == nil || goja.IsUndefined(v) {
		return nil
	}
	st, ok := v.Export().(*xhrBookkeeping)
	if !ok {
		return nil
	}
	return st
}

type xhrObject struct {
	r   *Runtime
	obj *goja.Object

	mu             sync.Mutex
	method         string
	url            string
	reqHeaders     map[string]string
	opened         bool
	async          bool
	sent           bool
	settled        bool
	aborted        bool
	timedOut       bool
	state          int
	status         int
	statusText     string
	respHeaders    map[string]string
	body           []byte
	responseType   string
	responseDoc    *dom.Document
	responseParsed bool
	timeoutMS      int64
	listeners      map[string][]goja.Value
	timer          *time.Timer
	ctx            context.Context
	cancel         context.CancelFunc
}

func (r *Runtime) requireXHR(this goja.Value) *xhrObject {
	x := getXHR(this)
	if x == nil {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	return x
}

func (r *Runtime) setupXHR(client HTTPFetcher) {
	setXHRState(r, &xhrBookkeeping{client: client, ctx: context.Background()})

	proto := r.vm.NewObject()
	setXHRConsts(proto)
	_ = proto.SetSymbol(goja.SymToStringTag, "XMLHttpRequest")

	_ = proto.DefineAccessorProperty("readyState",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			x := r.requireXHR(call.This)
			x.mu.Lock()
			defer x.mu.Unlock()
			return r.vm.ToValue(x.state)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("status",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			x := r.requireXHR(call.This)
			x.mu.Lock()
			defer x.mu.Unlock()
			return r.vm.ToValue(x.status)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("statusText",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			x := r.requireXHR(call.This)
			x.mu.Lock()
			defer x.mu.Unlock()
			return r.vm.ToValue(x.statusText)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("responseText",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			x := r.requireXHR(call.This)
			x.mu.Lock()
			defer x.mu.Unlock()
			return r.vm.ToValue(string(x.body))
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("responseXML",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return r.xhrResponseXML(r.requireXHR(call.This))
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("response",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return r.xhrResponse(r.requireXHR(call.This))
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("responseURL",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			x := r.requireXHR(call.This)
			x.mu.Lock()
			defer x.mu.Unlock()
			if x.state == xhrUnsent {
				return r.vm.ToValue("")
			}
			return r.vm.ToValue(x.url)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("timeout",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			x := r.requireXHR(call.This)
			x.mu.Lock()
			defer x.mu.Unlock()
			return r.vm.ToValue(x.timeoutMS)
		}),
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			x := r.requireXHR(call.This)
			if len(call.Arguments) > 0 {
				ms := call.Arguments[0].ToInteger()
				if ms < 0 {
					ms = 0
				}
				x.mu.Lock()
				if !x.async {
					x.mu.Unlock()
					panic(namedError(r, "InvalidAccessError", "XMLHttpRequest timeout cannot be set on a synchronous request"))
				}
				x.timeoutMS = ms
				x.mu.Unlock()
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("withCredentials",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			_ = r.requireXHR(call.This)
			return r.vm.ToValue(false)
		}),
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			_ = r.requireXHR(call.This)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("responseType",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			x := r.requireXHR(call.This)
			x.mu.Lock()
			defer x.mu.Unlock()
			return r.vm.ToValue(x.responseType)
		}),
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			x := r.requireXHR(call.This)
			if len(call.Arguments) > 0 {
				switch call.Arguments[0].String() {
				case "", "text", "json", "document":
					x.mu.Lock()
					x.responseType = call.Arguments[0].String()
					x.mu.Unlock()
				}
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	_ = proto.Set("open", func(call goja.FunctionCall) goja.Value { return r.xhrOpen(r.requireXHR(call.This), call) })
	_ = proto.Set("setRequestHeader", func(call goja.FunctionCall) goja.Value { return r.xhrSetHeader(r.requireXHR(call.This), call) })
	_ = proto.Set("send", func(call goja.FunctionCall) goja.Value { return r.xhrSend(r.requireXHR(call.This), call) })
	_ = proto.Set("abort", func(call goja.FunctionCall) goja.Value { return r.xhrAbort(r.requireXHR(call.This)) })
	_ = proto.Set("getResponseHeader", func(call goja.FunctionCall) goja.Value { return r.xhrGetHeader(r.requireXHR(call.This), call) })
	_ = proto.Set("getAllResponseHeaders", func(call goja.FunctionCall) goja.Value { return r.xhrGetAllHeaders(r.requireXHR(call.This)) })
	_ = proto.Set("overrideMimeType", func(call goja.FunctionCall) goja.Value {
		_ = r.requireXHR(call.This)
		return goja.Undefined()
	})
	_ = proto.Set("addEventListener", func(call goja.FunctionCall) goja.Value { return r.xhrAddListener(r.requireXHR(call.This), call) })
	_ = proto.Set("removeEventListener", func(call goja.FunctionCall) goja.Value { return r.xhrRemoveListener(r.requireXHR(call.This), call) })
	_ = proto.Set("dispatchEvent", func(call goja.FunctionCall) goja.Value { return r.xhrDispatchEvent(r.requireXHR(call.This), call) })

	initFn := func(call goja.FunctionCall) goja.Value {
		obj, ok := call.Argument(0).(*goja.Object)
		if !ok || obj == nil {
			obj = r.vm.NewObject()
			_ = obj.SetPrototype(proto)
		}
		return r.initXHRObject(obj)
	}
	factoryVal, err := r.vm.RunString(`(function(init, proto) {
		function XMLHttpRequest() {
			if (!new.target) {
				throw new TypeError("Failed to construct 'XMLHttpRequest': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
			}
			return init(this);
		}
		XMLHttpRequest.prototype = proto;
		Object.defineProperty(proto, "constructor", { value: XMLHttpRequest, writable: true, configurable: true });
		return XMLHttpRequest;
	})`)
	if err != nil {
		return
	}
	factory, ok := goja.AssertFunction(factoryVal)
	if !ok {
		return
	}
	ctorVal, err := factory(goja.Undefined(), r.vm.ToValue(initFn), proto)
	if err != nil {
		return
	}
	ctorObj := ctorVal.(*goja.Object)
	setXHRConsts(ctorObj)
	_ = r.vm.Set("XMLHttpRequest", ctorObj)
}

func setXHRConsts(obj *goja.Object) {
	_ = obj.Set("UNSENT", xhrUnsent)
	_ = obj.Set("OPENED", xhrOpened)
	_ = obj.Set("HEADERS_RECEIVED", xhrHeadersReceived)
	_ = obj.Set("LOADING", xhrLoading)
	_ = obj.Set("DONE", xhrDone)
}

func getXHR(v goja.Value) *xhrObject {
	obj, ok := v.(*goja.Object)
	if !ok || obj == nil {
		return nil
	}
	raw := obj.Get("__xhr__")
	if raw == nil || goja.IsUndefined(raw) || goja.IsNull(raw) {
		return nil
	}
	x, ok := raw.Export().(*xhrObject)
	if !ok {
		return nil
	}
	return x
}

func (r *Runtime) initXHRObject(obj *goja.Object) *goja.Object {
	x := &xhrObject{
		r:           r,
		obj:         obj,
		async:       true,
		reqHeaders:  make(map[string]string),
		respHeaders: make(map[string]string),
		listeners:   make(map[string][]goja.Value),
	}
	_ = obj.Set("__xhr__", x)
	upload := r.vm.NewObject()
	_ = upload.Set("addEventListener", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	_ = upload.Set("removeEventListener", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	_ = obj.Set("upload", upload)
	return obj
}

func (r *Runtime) xhrDispatchEvent(x *xhrObject, call goja.FunctionCall) goja.Value {
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'dispatchEvent': 1 argument required"))
	}
	event, ok := call.Arguments[0].(*goja.Object)
	if !ok {
		panic(r.vm.NewTypeError("parameter 1 is not of type 'Event'"))
	}
	typ := event.Get("type")
	if typ == nil || goja.IsUndefined(typ) || typ.String() == "" {
		panic(r.vm.NewTypeError("parameter 1 is not of type 'Event'"))
	}
	_ = event.Set("target", x.obj)
	_ = event.Set("currentTarget", x.obj)
	_ = event.Set("eventPhase", 2)
	r.withCurrentEvent(event, func() {
		if handler := x.obj.Get("on" + typ.String()); handler != nil {
			if fn, ok := goja.AssertFunction(handler); ok {
				_, _ = fn(x.obj, event)
			}
		}
		x.mu.Lock()
		listeners := append([]goja.Value(nil), x.listeners[typ.String()]...)
		x.mu.Unlock()
		for _, listener := range listeners {
			if fn, ok := goja.AssertFunction(listener); ok {
				_, _ = fn(x.obj, event)
			}
		}
	})
	_ = event.Set("currentTarget", goja.Null())
	_ = event.Set("eventPhase", 0)
	return r.vm.ToValue(!event.Get("defaultPrevented").ToBoolean())
}

func (r *Runtime) xhrResponse(x *xhrObject) goja.Value {
	x.mu.Lock()
	rt, body := x.responseType, append([]byte(nil), x.body...)
	x.mu.Unlock()
	switch rt {
	case "json":
		if len(body) == 0 {
			return goja.Null()
		}
		jsonVal := r.vm.Get("JSON")
		if jsonObj, ok := jsonVal.(*goja.Object); ok {
			if parse, ok := goja.AssertFunction(jsonObj.Get("parse")); ok {
				if v, err := parse(goja.Undefined(), r.vm.ToValue(string(body))); err == nil {
					return v
				}
			}
		}
		return goja.Null()
	case "document":
		return r.xhrResponseXML(x)
	default:
		return r.vm.ToValue(string(body))
	}
}

func (r *Runtime) xhrResponseXML(x *xhrObject) goja.Value {
	x.mu.Lock()
	if x.state != xhrDone || (x.responseType != "" && x.responseType != "document") {
		x.mu.Unlock()
		return goja.Null()
	}
	if x.responseParsed {
		doc := x.responseDoc
		x.mu.Unlock()
		if doc == nil {
			return goja.Null()
		}
		return r.wrapDetachedDocument(doc)
	}
	body := append([]byte(nil), x.body...)
	contentType := x.respHeaders["content-type"]
	x.responseParsed = true
	x.mu.Unlock()
	mimeType := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	if len(body) > 16<<20 {
		return goja.Null()
	}
	var doc *dom.Document
	var err error
	switch mimeType {
	case "text/html":
		doc, err = dom.ParseBounded(string(body), dom.ParseLimits{
			Nodes: 1_000_000, Depth: 128, Attributes: 1024, AttributeBytes: 1 << 20,
		})
		if err == nil {
			doc.ContentType = "text/html"
		}
	case "text/xml", "application/xml", "application/xhtml+xml", "image/svg+xml":
		doc, err = ParseXMLDocumentBounded(string(body), mimeType, dom.ParseLimits{
			Nodes: 1_000_000, Depth: 128, Attributes: 1024, AttributeBytes: 1 << 20,
		})
		if err == nil && doc != nil {
			doc.ContentType = mimeType
		}
	default:
		return goja.Null()
	}
	if err != nil || doc == nil {
		return goja.Null()
	}
	x.mu.Lock()
	x.responseDoc = doc
	x.mu.Unlock()
	return r.wrapDetachedDocument(doc)
}

func xhrInvalidState(r *Runtime, what string) goja.Value {
	panic(namedError(r, "InvalidStateError", what))
}

func (r *Runtime) xhrOpen(x *xhrObject, call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 2 {
		panic(namedError(r, "SyntaxError", "XMLHttpRequest.open requires method and url"))
	}
	method := strings.ToUpper(call.Arguments[0].String())
	rawURL := call.Arguments[1].String()
	async := true
	if len(call.Arguments) >= 3 {
		async = call.Arguments[2].ToBoolean()
	}
	if _, err := url.Parse(rawURL); err != nil {
		panic(namedError(r, "SyntaxError", "XMLHttpRequest.open: invalid url"))
	}
	x.mu.Lock()
	if !async && x.timeoutMS != 0 {
		x.mu.Unlock()
		panic(namedError(r, "InvalidAccessError", "XMLHttpRequest synchronous open cannot be used with a timeout"))
	}
	x.async = async
	x.method = method
	x.url = r.resolveFetchURL(rawURL)
	x.reqHeaders = make(map[string]string)
	x.opened = true
	x.sent = false
	x.settled = false
	x.aborted = false
	x.timedOut = false
	x.state = xhrOpened
	x.status = 0
	x.statusText = ""
	x.respHeaders = make(map[string]string)
	x.body = nil
	x.responseDoc = nil
	x.responseParsed = false
	if x.timer != nil {
		x.timer.Stop()
		x.timer = nil
	}
	x.mu.Unlock()
	return goja.Undefined()
}

func (r *Runtime) xhrSetHeader(x *xhrObject, call goja.FunctionCall) goja.Value {
	x.mu.Lock()
	opened, sent := x.opened, x.sent
	x.mu.Unlock()
	if !opened || sent {
		return xhrInvalidState(r, "XMLHttpRequest.setRequestHeader: not open or already sent")
	}
	if len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	name := strings.TrimSpace(call.Arguments[0].String())
	if name == "" {
		panic(namedError(r, "SyntaxError", "XMLHttpRequest.setRequestHeader: empty header name"))
	}
	x.mu.Lock()
	x.reqHeaders[name] = call.Arguments[1].String()
	x.mu.Unlock()
	return goja.Undefined()
}

func (r *Runtime) xhrSend(x *xhrObject, call goja.FunctionCall) goja.Value {
	x.mu.Lock()
	if !x.opened {
		x.mu.Unlock()
		return xhrInvalidState(r, "XMLHttpRequest.send: open() has not been called")
	}
	if x.sent {
		x.mu.Unlock()
		return xhrInvalidState(r, "XMLHttpRequest.send: already sent")
	}
	x.sent = true
	x.settled = false
	x.state = xhrOpened
	method, reqURL := x.method, x.url
	headers := make(map[string]string, len(x.reqHeaders)+1)
	for k, v := range x.reqHeaders {
		headers[k] = v
	}
	timeoutMS := x.timeoutMS
	async := x.async
	x.mu.Unlock()

	var body []byte
	if len(call.Arguments) > 0 {
		if b := call.Arguments[0]; b != nil && !goja.IsUndefined(b) && !goja.IsNull(b) {
			body = []byte(b.String())
		}
	}
	if len(body) > MaxFetchBodyBytes {
		return xhrInvalidState(r, "XMLHttpRequest.send: request body exceeds limit")
	}

	st := xhrOf(r)
	if st == nil || st.client == nil {
		if !async {
			x.mu.Lock()
			x.settled = true
			x.state = xhrDone
			x.mu.Unlock()
			r.fireXHR(x, "readystatechange", 0, 0)
			r.fireXHR(x, "error", 0, 0)
			r.fireXHR(x, "loadend", 0, 0)
			return goja.Undefined()
		}
		r.fireXHR(x, "readystatechange", 0, 0)
		r.queueMicrotask(func() error {
			r.completeXHRError(x)
			return nil
		})
		return goja.Undefined()
	}

	st.mu.Lock()
	if st.active >= MaxConcurrentXHR {
		st.mu.Unlock()
		r.fireXHR(x, "readystatechange", 0, 0)
		r.queueMicrotask(func() error {
			r.completeXHRError(x)
			return nil
		})
		return goja.Undefined()
	}
	st.active++
	st.mu.Unlock()

	ctx, cancel := context.WithCancel(st.ctx)
	x.mu.Lock()
	x.ctx = ctx
	x.cancel = cancel
	x.mu.Unlock()

	if !async {
		defer cancel()
		if IsCORSRequest(r.opts.URL, reqURL) {
			headers["Origin"] = getOrigin(r.opts.URL)
		}
		budget := r.subresourceBudget()
		xhrStarted := r.performanceNow()
		resp, err := st.client.Fetch(ctx, reqURL, method, headers, body)
		if err == nil && resp != nil {
			r.RecordResourceTiming("xmlhttprequest", reqURL, xhrStarted, len(resp.Body), true)
		}
		if err == nil && budget != nil && !budget.Take(len(resp.Body)) {
			err = fmt.Errorf("XHR response exceeds the document subresource budget")
			resp = nil
		}
		st.mu.Lock()
		st.active--
		st.mu.Unlock()
		x.mu.Lock()
		x.settled = true
		x.state = xhrDone
		if err != nil || resp == nil {
			x.status = 0
			x.statusText = ""
			x.body = nil
		} else {
			x.status = resp.Status
			x.statusText = resp.StatusText
			hdrs := make(map[string]string, len(resp.Headers))
			for k, v := range resp.Headers {
				hdrs[strings.ToLower(k)] = v
			}
			x.respHeaders = hdrs
			x.body = resp.Body
		}
		n := int64(len(x.body))
		x.mu.Unlock()
		r.fireXHR(x, "readystatechange", n, n)
		if err != nil || resp == nil {
			r.fireXHR(x, "error", 0, 0)
		} else {
			r.fireXHR(x, "load", n, n)
		}
		r.fireXHR(x, "loadend", n, n)
		return goja.Undefined()
	}

	r.fireXHR(x, "readystatechange", 0, 0)

	if timeoutMS > 0 {
		x.mu.Lock()
		x.timer = time.AfterFunc(time.Duration(timeoutMS)*time.Millisecond, func() {
			x.mu.Lock()
			if x.settled {
				x.mu.Unlock()
				return
			}
			x.settled = true
			x.timedOut = true
			x.mu.Unlock()
			st.mu.Lock()
			st.active--
			st.mu.Unlock()
			r.queueMicrotask(func() error {
				r.completeXHRTimeout(x)
				return nil
			})
		})
		x.mu.Unlock()
	}

	budget := r.subresourceBudget()

	go func() {
		defer cancel()
		if IsCORSRequest(r.opts.URL, reqURL) {
			headers["Origin"] = getOrigin(r.opts.URL)
		}
		xhrStarted := r.performanceNow()
		resp, err := st.client.Fetch(ctx, reqURL, method, headers, body)
		if err == nil && resp != nil {
			r.RecordResourceTiming("xmlhttprequest", reqURL, xhrStarted, len(resp.Body), true)
		}
		if err == nil && budget != nil && !budget.Take(len(resp.Body)) {
			err = fmt.Errorf("XHR response exceeds the document subresource budget")
			resp = nil
		}
		st.mu.Lock()
		st.active--
		st.mu.Unlock()
		x.mu.Lock()
		if x.timer != nil {
			x.timer.Stop()
			x.timer = nil
		}
		if x.settled {
			x.mu.Unlock()
			return
		}
		x.settled = true
		x.mu.Unlock()
		if err != nil {
			r.queueMicrotask(func() error {
				r.completeXHRError(x)
				return nil
			})
			return
		}
		r.queueMicrotask(func() error {
			r.completeXHRLoad(x, resp)
			return nil
		})
	}()

	return goja.Undefined()
}

func (r *Runtime) xhrAbort(x *xhrObject) goja.Value {
	x.mu.Lock()
	if !x.sent || x.settled {
		x.mu.Unlock()
		return goja.Undefined()
	}
	x.settled = true
	x.aborted = true
	if x.timer != nil {
		x.timer.Stop()
		x.timer = nil
	}
	if x.cancel != nil {
		x.cancel()
	}
	x.state = xhrDone
	x.status = 0
	x.statusText = ""
	x.body = nil
	x.mu.Unlock()
	r.fireXHR(x, "readystatechange", 0, 0)
	r.fireXHR(x, "abort", 0, 0)
	r.fireXHR(x, "loadend", 0, 0)
	return goja.Undefined()
}

func (r *Runtime) completeXHRLoad(x *xhrObject, resp *FetchResponse) {
	x.mu.Lock()
	x.state = xhrHeadersReceived
	x.status = resp.Status
	x.statusText = resp.StatusText
	hdrs := make(map[string]string, len(resp.Headers))
	for k, v := range resp.Headers {
		hdrs[strings.ToLower(k)] = v
	}
	x.respHeaders = hdrs
	x.mu.Unlock()
	r.fireXHR(x, "readystatechange", 0, 0)

	n := int64(len(resp.Body))
	x.mu.Lock()
	x.state = xhrLoading
	x.body = resp.Body
	x.mu.Unlock()
	r.fireXHR(x, "readystatechange", n, n)
	r.fireXHR(x, "progress", n, n)

	x.mu.Lock()
	x.state = xhrDone
	x.mu.Unlock()
	r.fireXHR(x, "readystatechange", n, n)
	r.fireXHR(x, "load", n, n)
	r.fireXHR(x, "loadend", n, n)
}

func (r *Runtime) completeXHRError(x *xhrObject) {
	x.mu.Lock()
	x.state = xhrDone
	x.status = 0
	x.statusText = ""
	x.body = nil
	x.mu.Unlock()
	r.fireXHR(x, "readystatechange", 0, 0)
	r.fireXHR(x, "error", 0, 0)
	r.fireXHR(x, "loadend", 0, 0)
}

func (r *Runtime) completeXHRTimeout(x *xhrObject) {
	x.mu.Lock()
	x.state = xhrDone
	x.status = 0
	x.statusText = ""
	x.body = nil
	x.mu.Unlock()
	r.fireXHR(x, "readystatechange", 0, 0)
	r.fireXHR(x, "timeout", 0, 0)
	r.fireXHR(x, "loadend", 0, 0)
}

func (r *Runtime) fireXHR(x *xhrObject, typ string, loaded, total int64) {
	ev := r.vm.NewObject()
	_ = ev.Set("type", typ)
	_ = ev.Set("target", x.obj)
	_ = ev.Set("loaded", loaded)
	_ = ev.Set("total", total)
	_ = ev.Set("lengthComputable", total > 0)
	r.withCurrentEvent(ev, func() {
		if handler := x.obj.Get("on" + typ); handler != nil {
			if fn, ok := goja.AssertFunction(handler); ok {
				_, _ = r.callBounded(func() (goja.Value, error) { return fn(x.obj, ev) })
			}
		}
		x.mu.Lock()
		listeners := append([]goja.Value(nil), x.listeners[typ]...)
		x.mu.Unlock()
		for _, l := range listeners {
			if fn, ok := goja.AssertFunction(l); ok {
				_, _ = r.callBounded(func() (goja.Value, error) { return fn(x.obj, ev) })
			}
		}
	})
}

func (r *Runtime) xhrAddListener(x *xhrObject, call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'addEventListener' on 'EventTarget': 2 arguments required, but only %d present.", len(call.Arguments)))
	}
	typ := call.Arguments[0].String()
	fn := call.Arguments[1]
	if _, ok := goja.AssertFunction(fn); !ok {
		return goja.Undefined()
	}
	x.mu.Lock()
	x.listeners[typ] = append(x.listeners[typ], fn)
	x.mu.Unlock()
	return goja.Undefined()
}

func (r *Runtime) xhrRemoveListener(x *xhrObject, call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'removeEventListener' on 'EventTarget': 2 arguments required, but only %d present.", len(call.Arguments)))
	}
	typ := call.Arguments[0].String()
	fn := call.Arguments[1]
	x.mu.Lock()
	kept := x.listeners[typ][:0]
	for _, l := range x.listeners[typ] {
		if !l.SameAs(fn) {
			kept = append(kept, l)
		}
	}
	x.listeners[typ] = kept
	x.mu.Unlock()
	return goja.Undefined()
}

func (r *Runtime) xhrGetHeader(x *xhrObject, call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 1 {
		return goja.Null()
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.state < xhrDone {
		return goja.Null()
	}
	if v, ok := x.respHeaders[strings.ToLower(call.Arguments[0].String())]; ok {
		return r.vm.ToValue(v)
	}
	return goja.Null()
}

func (r *Runtime) xhrGetAllHeaders(x *xhrObject) goja.Value {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.state < xhrDone {
		return r.vm.ToValue("")
	}
	names := make([]string, 0, len(x.respHeaders))
	for k := range x.respHeaders {
		names = append(names, k)
	}
	sort.Strings(names)
	var sb strings.Builder
	for _, k := range names {
		fmt.Fprintf(&sb, "%s: %s\r\n", k, x.respHeaders[k])
	}
	return r.vm.ToValue(sb.String())
}
