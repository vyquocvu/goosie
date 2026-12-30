package browser

import (
	"context"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
)

type MediaData struct {
	StatusCode int
	Body       []byte
	URL        string
}

func FetchMedia(client net.HTTP, docURL string, guard func(context.Context, string) context.Context, ctx context.Context, url string) (MediaData, error) {
	resp, err := client.Get(guard(ctx, docURL), url)
	if err != nil {
		return MediaData{}, err
	}
	return MediaData{StatusCode: resp.StatusCode, Body: resp.Body, URL: resp.URL}, nil
}

func FetchGuardedMedia(client net.HTTP, csp *js.CSPPolicy, docURL string, guard func(context.Context, string) context.Context, ctx context.Context, source string) (MediaData, error) {
	resolvedURL := ResolveHref(docURL, source)
	if !csp.AllowsMedia(resolvedURL, docURL) {
		return MediaData{}, CSPBlockedError("media")
	}
	return FetchMedia(client, docURL, guard, ctx, resolvedURL)
}
