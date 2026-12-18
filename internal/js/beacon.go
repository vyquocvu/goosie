package js

import (
	"context"
	"net/url"

	"github.com/dop251/goja"
)

func (r *Runtime) setupBeacon() {
	nav := r.vm.Get("navigator")
	navObj, ok := nav.(*goja.Object)
	if !ok {
		return
	}
	_ = navObj.Set("sendBeacon", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			return r.vm.ToValue(false)
		}
		target := r.resolveFetchURL(call.Argument(0).String())
		parsed, err := url.Parse(target)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return r.vm.ToValue(false)
		}
		if csp := r.opts.CSP; csp != nil && !csp.AllowsConnect(target, r.opts.URL) {
			return r.vm.ToValue(false)
		}
		client := r.opts.HTTPClient
		if client == nil {
			return r.vm.ToValue(false)
		}
		body, contentType, present, bodyErr := r.fetchBodyBytes(call.Argument(1))
		if bodyErr != nil {
			return r.vm.ToValue(false)
		}
		headers := map[string]string{}
		if present && contentType != "" {
			headers["Content-Type"] = contentType
		}
		go func() {
			startedAt := r.performanceNow()
			resp, err := client.Fetch(context.Background(), target, "POST", headers, body)
			if err == nil && resp != nil {
				r.RecordResourceTiming("beacon", target, startedAt, len(resp.Body), true)
			}
		}()
		return r.vm.ToValue(true)
	})
}
