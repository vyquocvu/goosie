package browser

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
)

type jsTransportContext struct {
	context.Context
	values context.Context
}

func (c jsTransportContext) Value(key any) any {
	if value := c.Context.Value(key); value != nil {
		return value
	}
	return c.values.Value(key)
}

type JSDocumentTransport struct {
	Client      net.HTTP
	Ctx         context.Context
	CSP         *js.CSPPolicy
	DocumentURL string
}

func NewJSDocumentTransport(client net.HTTP, ctx context.Context, csp *js.CSPPolicy, documentURL string) JSDocumentTransport {
	return JSDocumentTransport{Client: client, Ctx: ctx, CSP: csp, DocumentURL: documentURL}
}

func (t JSDocumentTransport) Fetch(ctx context.Context, url, method string, headers map[string]string, body []byte) (*js.FetchResponse, error) {
	if ctx == nil {
		ctx = t.Ctx
	}
	if ctx == nil {
		ctx = context.Background()
	} else if t.Ctx != nil {
		ctx = jsTransportContext{Context: ctx, values: t.Ctx}
	}
	resolvedURL := ResolveHref(t.DocumentURL, url)
	if !t.CSP.AllowsConnect(resolvedURL, t.DocumentURL) {
		return nil, CSPBlockedError("fetch")
	}
	var resp *net.Response
	var err error
	switch method {
	case "GET", "":
		resp, err = t.Client.Get(ctx, resolvedURL)
	case "POST":
		contentType := "text/plain;charset=UTF-8"
		for k, v := range headers {
			if strings.EqualFold(k, "Content-Type") {
				contentType = v
				break
			}
		}
		resp, err = t.Client.Post(ctx, resolvedURL, contentType, bytes.NewReader(body))
	default:
		if methodHTTP, ok := t.Client.(net.MethodHTTP); ok {
			resp, err = methodHTTP.Do(ctx, method, resolvedURL, headers, bytes.NewReader(body))
		} else {
			return nil, fmt.Errorf("goosie: fetch method %q is not supported", method)
		}
	}
	if err != nil {
		return nil, err
	}
	out := &js.FetchResponse{
		Status:     resp.StatusCode,
		StatusText: http.StatusText(resp.StatusCode),
		Headers:    resp.Headers,
		Body:       resp.Body,
		URL:        resp.URL,
		OK:         resp.StatusCode >= 200 && resp.StatusCode < 300,
	}
	return out, nil
}
