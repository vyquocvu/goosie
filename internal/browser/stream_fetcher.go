package browser

import (
	"context"
	"fmt"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
)

func NewDocumentStreamFetcher(client net.HTTP, csp *js.CSPPolicy, documentURL string, guard func(context.Context, string) context.Context) func(context.Context, string) (*js.StreamResponse, error) {
	return func(streamCtx context.Context, url string) (*js.StreamResponse, error) {
		streamer, ok := client.(net.StreamingHTTP)
		if !ok {
			return nil, fmt.Errorf("goosie: streaming transport unavailable")
		}
		if csp != nil && !csp.AllowsConnect(url, documentURL) {
			return nil, CSPBlockedError("stream")
		}
		res, err := streamer.GetStream(guard(streamCtx, documentURL), url)
		if err != nil {
			return nil, err
		}
		return &js.StreamResponse{Body: res.Body, Status: res.StatusCode, Headers: res.Headers, URL: res.URL}, nil
	}
}
