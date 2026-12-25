package js

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

const (
	MaxConcurrentFetches = 6

	MaxFetchBodyBytes = 1 << 20

	FetchTimeout = 30 * time.Second
)

var ErrFetchNotAvailable = fmt.Errorf("fetch is not available")

var ErrTooManyConcurrentFetches = fmt.Errorf("too many concurrent fetches")

type HTTPFetcher interface {
	Fetch(ctx context.Context, url string, method string, headers map[string]string, body []byte) (*FetchResponse, error)
}

type FetchOptions struct {
	Method       string
	Headers      map[string]string
	Body         string
	BodyBytes    []byte
	HasBodyBytes bool
	Credentials  string
}

type FetchResponse struct {
	Status     int
	StatusText string
	Headers    map[string]string
	Body       []byte
	URL        string
	OK         bool
}

const fetchStateKey = "__fetchState__"

func setFetchState(r *Runtime, fs *fetchState) {
	_ = r.vm.Set(fetchStateKey, fs)
}

func fetchOf(r *Runtime) *fetchState {
	v := r.vm.Get(fetchStateKey)
	if v == nil || goja.IsUndefined(v) {
		return nil
	}
	fs, ok := v.Export().(*fetchState)
	if !ok {
		return nil
	}
	return fs
}

type fetchCallback struct {
	fn       goja.Value
	isReject bool
	arg      interface{}
	chain    *thenableObj
}

type thenableObj struct {
	r               *Runtime
	obj             *goja.Object
	mu              sync.Mutex
	resolved        bool
	rejected        bool
	result          interface{}
	callbackPending bool

	thenCB  goja.Value
	catchCB goja.Value

	chain *thenableObj
}

type fetchState struct {
	client         HTTPFetcher
	ctx            context.Context
	mu             sync.Mutex
	active         int
	callbacks      []fetchCallback
	headers        map[*goja.Object]*fetchHeadersState
	requests       map[*goja.Object]*fetchRequestState
	responses      map[*FetchResponse]*goja.Object
	responseBodies map[*goja.Object]*fetchResponseState
	headersProto   *goja.Object
	requestProto   *goja.Object
}

type fetchAbort struct {
	mu      sync.Mutex
	aborted bool
	reason  goja.Value
	done    chan struct{}
}

func newFetchAbort() *fetchAbort {
	return &fetchAbort{done: make(chan struct{})}
}

func (a *fetchAbort) fire(reason goja.Value) {
	a.mu.Lock()
	if a.aborted {
		a.mu.Unlock()
		return
	}
	a.aborted = true
	a.reason = reason
	a.mu.Unlock()
	close(a.done)
}

func (a *fetchAbort) fired() (bool, goja.Value) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.aborted, a.reason
}

func (a *fetchAbort) reasonValue() goja.Value {
	_, reason := a.fired()
	return reason
}

func (r *Runtime) setupFetch(client HTTPFetcher) {
	if client == nil {
		r.installFetchWrapper()
		return
	}

	fs := &fetchState{client: client, ctx: context.Background()}
	setFetchState(r, fs)

	fetchFn := func(call goja.FunctionCall) goja.Value {
		return r.doFetch(call)
	}

	_ = r.vm.Set("fetch", fetchFn)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("fetch", fetchFn)
		}
	}
}

func (r *Runtime) installFetchWrapper() {
	_, _ = r.vm.RunString(`
		(function() {
			function fetchNoClient() {
				var t = {};
				t.then = function(onOK, onErr) {
					if (typeof onErr === 'function') {
						setTimeout(function() { onErr("fetch is not available"); }, 0);
					}
					var inner = {};
					inner.then = function() { return inner; };
					inner.catch = function() { return inner; };
					return inner;
				};
				t.catch = function(onErr) {
					return t.then(undefined, onErr);
				};
				return t;
			}
			fetch = fetchNoClient;
			window.fetch = fetchNoClient;
		})();
	`)
}

func (r *Runtime) applyFetchInit(opts FetchOptions, val goja.Value) (FetchOptions, error) {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return opts, nil
	}
	obj, ok := val.(*goja.Object)
	if !ok {
		return opts, nil
	}
	if v := obj.Get("method"); v != nil && !goja.IsUndefined(v) {
		opts.Method = strings.ToUpper(v.String())
		if opts.Method == "" {
			opts.Method = "GET"
		}
	}
	if v := obj.Get("credentials"); v != nil && !goja.IsUndefined(v) {
		opts.Credentials = strings.ToLower(v.String())
	}
	if v := obj.Get("headers"); v != nil && !goja.IsUndefined(v) {
		headers, err := r.parseFetchHeaders(v)
		if err != nil {
			return opts, err
		}
		opts.Headers = headers
	}
	if v := obj.Get("body"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		data, mime, present, err := r.fetchBodyBytes(v)
		if err != nil {
			return opts, err
		}
		if present {
			opts.Body = ""
			opts.BodyBytes = data
			opts.HasBodyBytes = true
			if mime != "" {
				if opts.Headers == nil {
					opts.Headers = make(map[string]string)
				}
				if GetHeader(opts.Headers, "Content-Type") == "" {
					opts.Headers["Content-Type"] = mime
				}
			}
		}
	}
	return opts, nil
}

func (r *Runtime) parseFetchHeaders(value goja.Value) (map[string]string, error) {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil, nil
	}
	if state := r.headersReceiver(value); state != nil {
		return state.headerMap(), nil
	}
	obj, ok := value.(*goja.Object)
	if !ok {
		return nil, errors.New("HeadersInit must be an object")
	}
	if obj.ClassName() == "Array" {
		headers, err := r.headersFromInit(value, "request")
		if err != nil {
			return nil, err
		}
		return r.headersReceiver(headers).headerMap(), nil
	}
	headers := make(map[string]string)
	for _, key := range obj.Keys() {
		if isForbiddenRequestHeader(key) {
			continue
		}
		if !isFetchHeaderName(key) {
			return nil, errors.New("Invalid header name")
		}
		headerValue := strings.Trim(obj.Get(key).String(), " \t")
		if !isFetchHeaderValue(headerValue) {
			return nil, errors.New("Invalid header value")
		}
		headers[key] = headerValue
	}
	return headers, nil
}

func (r *Runtime) resolveFetchURL(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" {
		return raw
	}
	base := r.opts.URL
	if base == "" {
		return raw
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return raw
	}
	resolved := baseURL.ResolveReference(&url.URL{Path: raw})
	return resolved.String()
}

const fetchSignalInvalidMessage = "Failed to execute 'fetch' on 'Window': Failed to read the 'signal' property from 'RequestInit': Failed to convert value to 'AbortSignal'."

func (r *Runtime) invalidFetchSignalError() goja.Value {
	if ctor, ok := goja.AssertConstructor(r.vm.Get("TypeError")); ok {
		if err, newErr := ctor(nil, r.vm.ToValue(fetchSignalInvalidMessage)); newErr == nil {
			return err
		}
	}
	return r.vm.ToValue(fetchSignalInvalidMessage)
}

func (r *Runtime) fetchReferrerValue() string {
	if r == nil || r.opts.URL == "" {
		return ""
	}
	policy := ""
	if r.domDoc != nil {
		policy = r.domDoc.ReferrerPolicy
	}
	switch policy {
	case "no-referrer":
		return ""
	case "origin", "strict-origin":
		return getOrigin(r.opts.URL)
	default:
		return r.opts.URL
	}
}

func (r *Runtime) doFetch(call goja.FunctionCall) goja.Value {
	fs := fetchOf(r)
	if fs == nil || fs.client == nil {
		return r.makeRejectThenable("fetch is not available")
	}

	if len(call.Arguments) < 1 {
		return r.makeRejectThenable("fetch requires a URL argument")
	}
	input := call.Argument(0)
	rawURL := input.String()
	opts := FetchOptions{Method: "GET", Credentials: "same-origin"}
	var request *fetchRequestState
	if candidate := r.requestReceiver(input); candidate != nil {
		request = candidate
		if request.body != nil && request.body.present && (request.body.used || request.body.streamLocked) {
			return r.rejectThenableWithValue(r.vm.NewTypeError("Cannot fetch a Request object that has already been used"))
		}
		rawURL = request.url
		opts = FetchOptions{
			Method:       request.method,
			Headers:      request.headers.headerMap(),
			Credentials:  request.credentials,
			HasBodyBytes: request.body != nil && request.body.present,
		}
		if request.body != nil && request.body.present {
			opts.BodyBytes = request.body.data
		}
	}

	var init goja.Value
	usingRequestBody := request != nil && request.body != nil && request.body.present
	if len(call.Arguments) >= 2 {
		init = call.Argument(1)
		if initObj, ok := init.(*goja.Object); ok {
			if value := initObj.Get("body"); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
				usingRequestBody = false
			}
		}
		var err error
		opts, err = r.applyFetchInit(opts, init)
		if err != nil {
			return r.makeRejectThenable(err.Error())
		}
	}

	resolvedURL := r.resolveFetchURL(rawURL)

	var signalValue goja.Value
	hasSignalOverride := false
	if init != nil && !goja.IsUndefined(init) && !goja.IsNull(init) {
		if initObj, ok := init.(*goja.Object); ok {
			if value := initObj.Get("signal"); value != nil && !goja.IsUndefined(value) {
				signalValue = value
				hasSignalOverride = true
			}
		}
	}
	if !hasSignalOverride && request != nil {
		signalValue = request.signal
	}
	abort, invalid := r.followFetchSignalValue(signalValue)
	if invalid != nil {
		return r.rejectThenableWithValue(invalid)
	}

	bodyLen := len(opts.Body)
	if opts.HasBodyBytes {
		bodyLen = len(opts.BodyBytes)
	}
	if bodyLen > MaxFetchBodyBytes {
		return r.makeRejectThenable("request body exceeds limit")
	}
	if opts.HasBodyBytes && (opts.Method == "GET" || opts.Method == "HEAD") {
		return r.rejectThenableWithValue(r.vm.NewTypeError("Request with GET/HEAD method cannot have body"))
	}

	if abort != nil {
		if fired, reason := abort.fired(); fired {
			return r.rejectThenableWithValue(reason)
		}
	}

	fs.mu.Lock()
	if fs.active >= MaxConcurrentFetches {
		fs.mu.Unlock()
		return r.makeRejectThenable("too many concurrent fetches")
	}
	fs.active++
	fs.mu.Unlock()

	if request != nil && usingRequestBody {
		request.body.used = true
		request.body.streamLocked = true
	}

	budget := r.subresourceBudget()

	if referrerValue := r.fetchReferrerValue(); referrerValue != "" {
		if opts.Headers == nil {
			opts.Headers = make(map[string]string)
		}
		hasReferer := false
		for name := range opts.Headers {
			if strings.EqualFold(name, "Referer") {
				hasReferer = true
				break
			}
		}
		if !hasReferer {
			opts.Headers["Referer"] = referrerValue
		}
	}

	t := r.newThenable()

	go r.runFetch(fs, resolvedURL, opts, t, budget, abort)

	return t.obj
}

func (r *Runtime) runFetch(fs *fetchState, fetchURL string, opts FetchOptions, t *thenableObj, budget SubresourceBudget, abort *fetchAbort) {
	defer func() {
		fs.mu.Lock()
		fs.active--
		fs.mu.Unlock()
	}()

	withCredentials := opts.Credentials == "include"

	documentURL := r.opts.URL
	if IsCORSRequest(documentURL, fetchURL) {
		origin := getOrigin(documentURL)
		if opts.Headers == nil {
			opts.Headers = make(map[string]string)
		}
		opts.Headers["Origin"] = origin

		if NeedsPreflight(opts.Method, opts.Headers) {
			preflightHeaders := buildPreflightHeaders(origin, opts.Method, opts.Headers)
			preflightResp, err, aborted := callFetcher(fs.ctx, abort, func(ctx context.Context) (*FetchResponse, error) {
				return fs.client.Fetch(ctx, fetchURL, "OPTIONS", preflightHeaders, nil)
			})
			if aborted {
				fs.rejectFetch(t, abort.reasonValue())
				return
			}
			if err != nil {
				fs.rejectFetch(t, "preflight failed: "+err.Error())
				return
			}
			if !CheckPreflightResponse(origin, opts.Method, opts.Headers, preflightResp.Headers, withCredentials) {
				fs.rejectFetch(t, "preflight CORS check failed")
				return
			}
		}
	}

	body := []byte(opts.Body)
	if opts.HasBodyBytes {
		body = opts.BodyBytes
	}
	fetchStarted := r.performanceNow()
	resp, err, aborted := callFetcher(fs.ctx, abort, func(ctx context.Context) (*FetchResponse, error) {
		return fs.client.Fetch(ctx, fetchURL, opts.Method, opts.Headers, body)
	})
	if err == nil && resp != nil {
		r.RecordResourceTiming("fetch", fetchURL, fetchStarted, len(resp.Body), true)
	}
	if aborted {
		fs.rejectFetch(t, abort.reasonValue())
		return
	}

	if err == nil && budget != nil && !budget.Take(len(resp.Body)) {
		err = fmt.Errorf("fetch response exceeds the document subresource budget")
		resp = nil
	}

	if err == nil && IsCORSRequest(documentURL, fetchURL) {
		origin := getOrigin(documentURL)
		if !CheckCORSResponse(origin, resp.Headers, withCredentials) {
			fs.rejectFetch(t, "CORS check failed: Access-Control-Allow-Origin header missing or mismatched")
			return
		}
	}

	if err != nil {
		fs.rejectFetch(t, err.Error())
		return
	}

	fs.resolveFetch(t, resp)
}

func callFetcher(baseCtx context.Context, abort *fetchAbort, fn func(context.Context) (*FetchResponse, error)) (resp *FetchResponse, err error, aborted bool) {
	ctx, cancel := context.WithCancel(baseCtx)
	defer cancel()

	if abort == nil {
		resp, err = fn(ctx)
		return resp, err, false
	}

	go func() {
		<-abort.done
		cancel()
	}()

	type result struct {
		resp *FetchResponse
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		resp, err := fn(ctx)
		ch <- result{resp: resp, err: err}
	}()
	select {
	case <-abort.done:
		return nil, nil, true
	case res := <-ch:
		if fired, _ := abort.fired(); fired {
			return nil, nil, true
		}
		return res.resp, res.err, false
	}
}

func (fs *fetchState) rejectFetch(t *thenableObj, msg interface{}) {
	t.settleFetch(nil, msg, true)
	fs.mu.Lock()
	fs.callbacks = append(fs.callbacks, fetchCallback{
		isReject: true,
		arg:      msg,
		chain:    t,
	})
	fs.mu.Unlock()
}

func (fs *fetchState) resolveFetch(t *thenableObj, resp *FetchResponse) {
	owned := *resp
	t.settleFetch(&owned, nil, false)
	fs.mu.Lock()
	fs.callbacks = append(fs.callbacks, fetchCallback{
		isReject: false,
		arg:      &owned,
		chain:    t,
	})
	fs.mu.Unlock()
}

func (r *Runtime) newThenable() *thenableObj {
	t := &thenableObj{r: r}
	obj := r.vm.NewObject()

	_ = obj.Set("then", func(call goja.FunctionCall) goja.Value {
		var onOK, onErr goja.Value
		if len(call.Arguments) >= 1 && !goja.IsUndefined(call.Arguments[0]) {
			onOK = call.Arguments[0]
		}
		if len(call.Arguments) >= 2 && !goja.IsUndefined(call.Arguments[1]) {
			onErr = call.Arguments[1]
		}

		chain := r.newThenable()

		t.mu.Lock()
		t.thenCB = onOK
		t.catchCB = onErr
		t.chain = chain
		resolved := t.resolved
		rejected := t.rejected
		result := t.result
		t.mu.Unlock()

		if resolved && onOK != nil {
			t.mu.Lock()
			pending := t.callbackPending
			t.mu.Unlock()
			if !pending {
				r.invokeResolvedCallback(onOK, false, result, chain)
			}
		} else if rejected && onErr != nil {
			t.mu.Lock()
			pending := t.callbackPending
			t.mu.Unlock()
			if !pending {
				r.invokeResolvedCallback(onErr, true, result, chain)
			}
		} else if rejected && onErr == nil {
			t.mu.Lock()
			pending := t.callbackPending
			t.mu.Unlock()
			if !pending {
				chain.reject(r.fetchResultValue(result, true))
			}
		} else if resolved && onOK == nil {
			t.mu.Lock()
			pending := t.callbackPending
			t.mu.Unlock()
			if !pending {
				chain.resolve(r.fetchResultValue(result, false))
			}
		}

		return chain.obj
	})

	_ = obj.Set("catch", func(call goja.FunctionCall) goja.Value {
		var onErr goja.Value
		if len(call.Arguments) >= 1 && !goja.IsUndefined(call.Arguments[0]) {
			onErr = call.Arguments[0]
		}

		chain := r.newThenable()

		t.mu.Lock()
		t.catchCB = onErr
		t.chain = chain
		rejected := t.rejected
		resolved := t.resolved
		result := t.result
		t.mu.Unlock()

		if rejected && onErr != nil {
			t.mu.Lock()
			pending := t.callbackPending
			t.mu.Unlock()
			if !pending {
				r.invokeResolvedCallback(onErr, true, result, chain)
			}
		} else if rejected && onErr == nil {
			t.mu.Lock()
			pending := t.callbackPending
			t.mu.Unlock()
			if !pending {
				chain.reject(r.fetchResultValue(result, true))
			}
		} else if resolved {
			t.mu.Lock()
			pending := t.callbackPending
			t.mu.Unlock()
			if !pending {
				chain.resolve(r.fetchResultValue(result, false))
			}
		}

		return chain.obj
	})

	t.obj = obj
	return t
}

func (r *Runtime) fetchThrownValue(err error) goja.Value {
	if exception, ok := err.(*goja.Exception); ok {
		return exception.Value()
	}
	return r.vm.ToValue(err.Error())
}

func (r *Runtime) fetchResultValue(result interface{}, isReject bool) goja.Value {
	if resp, ok := result.(*FetchResponse); ok && !isReject {
		return r.makeResponseObject(resp)
	}
	if msg, ok := result.(string); ok && isReject {
		return r.vm.ToValue(msg)
	}
	if v, ok := result.(goja.Value); ok {
		return v
	}
	return goja.Undefined()
}

func (r *Runtime) invokeResolvedCallback(fn goja.Value, isReject bool, result interface{}, chain *thenableObj) {
	f, ok := goja.AssertFunction(fn)
	if !ok {
		return
	}
	arg := r.fetchResultValue(result, isReject)
	ret, err := f(nil, arg)
	if err != nil {
		if chain != nil {
			chain.reject(r.fetchThrownValue(err))
		}
		return
	}
	if chain != nil {
		r.propagateToChain(ret, chain)
	}
}

func (r *Runtime) propagateToChain(ret goja.Value, chain *thenableObj) {
	if ret == nil || goja.IsUndefined(ret) {
		return
	}
	if obj, ok := ret.(*goja.Object); ok {
		if thenFn := obj.Get("then"); thenFn != nil {
			if f, ok := goja.AssertFunction(thenFn); ok {
				if _, err := f(obj, r.vm.ToValue(func(v goja.Value) {
					chain.resolve(v)
				}), r.vm.ToValue(func(v goja.Value) {
					chain.reject(v)
				})); err != nil {
					chain.reject(r.fetchThrownValue(err))
				}
				return
			}
		}
	}
	chain.resolve(ret)
}

func (t *thenableObj) resolve(val goja.Value) {
	t.resolved = true
	t.result = val
	if t.thenCB != nil {
		if f, ok := goja.AssertFunction(t.thenCB); ok {
			ret, err := f(nil, val)
			if err != nil {
				if t.chain != nil {
					t.chain.reject(t.r.fetchThrownValue(err))
				}
				return
			}
			if t.chain != nil {
				t.r.propagateToChain(ret, t.chain)
			}
		}
	} else if t.chain != nil {
		t.r.propagateToChain(val, t.chain)
	}
}

func (t *thenableObj) reject(val goja.Value) {
	t.rejected = true
	t.result = val
	if t.catchCB != nil {
		if f, ok := goja.AssertFunction(t.catchCB); ok {
			ret, err := f(nil, val)
			if err != nil {
				if t.chain != nil {
					t.chain.reject(t.r.fetchThrownValue(err))
				}
				return
			}
			if t.chain != nil {
				t.r.propagateToChain(ret, t.chain)
			}
		}
	} else if t.chain != nil {
		t.chain.reject(val)
	}
}

func (r *Runtime) makeResponseObject(resp *FetchResponse) *goja.Object {
	fs := r.ensureFetchObjectState()
	if obj := fs.responses[resp]; obj != nil {
		return obj
	}
	obj := r.newResponseObject(resp.Status, resp.StatusText, resp.URL, resp.Headers, resp.Body, resp.Body != nil)
	fs.responses[resp] = obj
	return obj
}

func (r *Runtime) makeRejectThenable(msg string) goja.Value {
	return r.rejectThenableWithValue(r.vm.ToValue(msg))
}

func (r *Runtime) rejectThenableWithValue(val goja.Value) goja.Value {
	t := r.newThenable()
	t.rejected = true
	t.result = val
	return t.obj
}

func (r *Runtime) DrainFetchCallbacks() {
	fs := fetchOf(r)
	if fs == nil {
		return
	}
	for {
		fs.mu.Lock()
		if len(fs.callbacks) == 0 {
			fs.mu.Unlock()
			return
		}
		cbs := make([]fetchCallback, len(fs.callbacks))
		copy(cbs, fs.callbacks)
		fs.callbacks = fs.callbacks[:0]
		fs.mu.Unlock()

		for _, cb := range cbs {
			r.invokeOneCallback(cb)
		}
	}
}

func (r *Runtime) PendingFetches() int {
	fs := fetchOf(r)
	if fs == nil {
		return 0
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.active
}

func (r *Runtime) invokeOneCallback(cb fetchCallback) {
	fn := cb.fn
	chain := cb.chain
	if cb.chain != nil {
		cb.chain.mu.Lock()
		settled := cb.chain.resolved || cb.chain.rejected
		if cb.isReject {
			fn = cb.chain.catchCB
		} else {
			fn = cb.chain.thenCB
		}
		chain = cb.chain.chain
		cb.chain.callbackPending = false
		cb.chain.mu.Unlock()
		if !settled {
			return
		}
	}
	if fn == nil || goja.IsUndefined(fn) {
		if cb.chain != nil {
			if cb.isReject {
				var arg goja.Value
				if v, ok := cb.arg.(goja.Value); ok {
					arg = v
				} else if msg, ok := cb.arg.(string); ok {
					arg = r.vm.ToValue(msg)
				}
				if chain != nil {
					chain.reject(arg)
				}
			} else if resp, ok := cb.arg.(*FetchResponse); ok {
				cb.chain.resolve(r.makeResponseObject(resp))
			}
		}
		return
	}
	f, ok := goja.AssertFunction(fn)
	if !ok {
		return
	}

	var arg goja.Value
	if resp, ok := cb.arg.(*FetchResponse); ok {
		arg = r.makeResponseObject(resp)
	} else if v, ok := cb.arg.(goja.Value); ok {
		arg = v
	} else if msg, ok := cb.arg.(string); ok {
		arg = r.vm.ToValue(msg)
	}

	ret, err := r.callBounded(func() (goja.Value, error) { return f(nil, arg) })
	if err != nil {
		if chain != nil {
			chain.reject(r.fetchThrownValue(err))
		}
		return
	}

	if chain != nil {
		r.propagateToChain(ret, chain)
	}
}

func (t *thenableObj) settleFetch(value interface{}, err interface{}, rejected bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.resolved = !rejected
	t.rejected = rejected
	if rejected {
		t.result = err
	} else {
		t.result = value
	}
	t.callbackPending = true
}
