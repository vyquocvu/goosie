package browser

import (
	"context"
	"fmt"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
)

type ResourceFetchDeps struct {
	Client        net.HTTP
	CSP           *js.CSPPolicy
	DocumentURL   string
	JSAllowed     bool
	ImageAllowed  bool
	BaseCtx       context.Context
	ScriptTimeout time.Duration
	Guard         func(context.Context, string) context.Context
	ResourceStart func() float64
	ResourceDone  func(initiator, resolvedURL string, startedAt float64, body []byte)
	CSSCtx        context.Context
	FontCtx       context.Context
	ImageCtx      func() context.Context
}

type FontData struct {
	Data    []byte
	Headers map[string]string
}

func FetchScript(deps ResourceFetchDeps, dynamic bool, base, url string) ([]byte, error) {
	if !deps.JSAllowed {
		return nil, fmt.Errorf("goosie: scripts blocked by site permissions")
	}
	resolvedURL := ResolveHref(base, url)
	admitted := deps.CSP.AllowsScript(resolvedURL, deps.DocumentURL)
	if dynamic {
		admitted = deps.CSP.AllowsDynamicScript(resolvedURL, deps.DocumentURL)
	}
	if !admitted {
		return nil, CSPBlockedError("script")
	}
	requestCtx, cancel := context.WithTimeout(deps.BaseCtx, deps.ScriptTimeout)
	defer cancel()
	startedAt := deps.ResourceStart()
	scriptResp, err := deps.Client.Get(deps.Guard(requestCtx, base), resolvedURL)
	if err != nil {
		return nil, err
	}
	deps.ResourceDone("script", resolvedURL, startedAt, scriptResp.Body)
	return scriptResp.Body, nil
}

func FetchStylesheet(deps ResourceFetchDeps, base, href string) (string, error) {
	resolvedURL := ResolveHref(base, href)
	if !deps.CSP.AllowsStyle(resolvedURL, deps.DocumentURL) {
		return "", CSPBlockedError("stylesheet")
	}
	startedAt := deps.ResourceStart()
	resp, err := deps.Client.Get(deps.Guard(deps.CSSCtx, base), resolvedURL)
	if err != nil {
		return "", err
	}
	deps.ResourceDone("css", resolvedURL, startedAt, resp.Body)
	if refused := resp.Headers["Content-Type"]; net.StyleSheetRefused(refused) {
		return "", StylesheetRefusedError(href, refused)
	}
	return resp.Text(), nil
}

func FetchImage(deps ResourceFetchDeps, base, url string) ([]byte, error) {
	if !deps.ImageAllowed {
		return nil, fmt.Errorf("goosie: image loading blocked by site permissions")
	}
	resolvedURL := ResolveHref(base, url)
	if !deps.CSP.AllowsImage(resolvedURL, deps.DocumentURL) {
		return nil, CSPBlockedError("image loading")
	}
	startedAt := deps.ResourceStart()
	resp, err := deps.Client.Get(deps.Guard(deps.ImageCtx(), base), resolvedURL)
	if err != nil {
		return nil, err
	}
	deps.ResourceDone("img", resolvedURL, startedAt, resp.Body)
	return resp.Body, nil
}

func FetchFont(deps ResourceFetchDeps, base, url string) (FontData, error) {
	resolvedURL := ResolveHref(base, url)
	if !deps.CSP.AllowsFont(resolvedURL, deps.DocumentURL) {
		return FontData{}, CSPBlockedError("font")
	}
	startedAt := deps.ResourceStart()
	resp, err := deps.Client.Get(deps.Guard(deps.FontCtx, base), resolvedURL)
	if err != nil {
		return FontData{}, err
	}
	deps.ResourceDone("css", resolvedURL, startedAt, resp.Body)
	return FontData{Data: resp.Body, Headers: resp.Headers}, nil
}
