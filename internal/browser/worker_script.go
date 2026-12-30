package browser

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/js"
)

func ValidateWorkerScriptRequest(jsAllowed, hasClient, cspAllows bool, scriptURL, documentURL string) error {
	if !jsAllowed {
		return fmt.Errorf("goosie: workers blocked by site permissions")
	}
	if !hasClient {
		return fmt.Errorf("goosie: worker script transport unavailable")
	}
	if !cspAllows {
		return fmt.Errorf("goosie: worker blocked by Content-Security-Policy")
	}
	if isWebDocumentURL(documentURL) && !WebOriginEqual(scriptURL, documentURL) {
		return fmt.Errorf("goosie: cross-origin classic worker blocked")
	}
	return nil
}

func ValidateWorkerScriptResponse(statusCode int, bodyLen int, finalURL, documentURL string) error {
	if statusCode < 200 || statusCode >= 300 {
		return fmt.Errorf("goosie: worker script HTTP %d", statusCode)
	}
	if bodyLen > js.MaxScriptBytes {
		return js.ErrTooLarge
	}
	if isWebDocumentURL(documentURL) && finalURL != "" && !WebOriginEqual(finalURL, documentURL) {
		return fmt.Errorf("goosie: worker script redirect to a cross-origin URL blocked")
	}
	return nil
}

func isWebDocumentURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https"))
}

type WorkerScriptFetchDeps struct {
	ValidateRequest   func() error
	NewTimeoutContext func() (context.Context, context.CancelFunc)
	Fetch             func(ctx context.Context) (statusCode int, body []byte, finalURL string, err error)
	ValidateResponse  func(statusCode, bodyLen int, finalURL string) error
}

func ExecuteWorkerScriptFetch(deps WorkerScriptFetchDeps) ([]byte, error) {
	if err := deps.ValidateRequest(); err != nil {
		return nil, err
	}
	ctx, cancel := deps.NewTimeoutContext()
	defer cancel()
	statusCode, body, finalURL, err := deps.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	if err := deps.ValidateResponse(statusCode, len(body), finalURL); err != nil {
		return nil, err
	}
	return body, nil
}
