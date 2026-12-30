package browser

import (
	"context"
	"fmt"
	"strings"

	"github.com/vyquocvu/goosie/internal/net"
)

type DocumentFetchRequest struct {
	Method      string
	ContentType string
	Body        string
}

func FetchDocumentResponse(ctx context.Context, client net.HTTP, fetchURL string, req DocumentFetchRequest) (*net.Response, *net.StreamResponse, error) {
	var resp *net.Response
	var stream *net.StreamResponse
	var err error
	if strings.EqualFold(req.Method, "POST") {
		resp, err = client.Post(ctx, fetchURL, req.ContentType, strings.NewReader(req.Body))
	} else if streamer, ok := client.(net.StreamingHTTP); ok && IsHTTPURL(fetchURL) {
		stream, err = streamer.GetStream(ctx, fetchURL)
		if err == nil {
			resp = &net.Response{StatusCode: stream.StatusCode, Headers: stream.Headers, HeaderValues: stream.HeaderValues, URL: stream.URL}
		}
	} else {
		resp, err = client.Get(ctx, fetchURL)
	}
	if err != nil {
		return resp, stream, fmt.Errorf("goosie: fetch %s: %w", net.RedactURL(fetchURL), err)
	}
	return resp, stream, nil
}

func ReadViewSourceStreamBody(stream *net.StreamResponse) ([]byte, error) {
	body, readErr := stream.ReadBounded(net.MaxResponseBytes)
	if readErr != nil {
		return nil, fmt.Errorf("goosie: read view-source response: %w", readErr)
	}
	return body, nil
}
