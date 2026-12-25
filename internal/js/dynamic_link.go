package js

import (
	"context"
	"encoding/base64"
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

const maxDynamicLinkCSS = 64

func (r *Runtime) queueDynamicLink(node *dom.Node) {
	if node == nil || !node.Element() || node.Data != "link" || r.opts.ScriptingDisabled {
		return
	}
	if _, ok := linkedSheetReference(node); !ok {
		return
	}
	href, ok := r.linkedSheetHref(node)
	if !ok {
		return
	}
	if started, ok := r.dynamicLinkStarted[node]; ok && started == href {
		return
	}
	if r.dynamicLinkQueued == nil {
		r.dynamicLinkQueued = make(map[*dom.Node]bool)
	}
	if r.dynamicLinkQueued[node] {
		return
	}
	r.dynamicLinkQueued[node] = true
	r.pendingDynamicLinks = append(r.pendingDynamicLinks, node)
}

func (r *Runtime) tickDynamicLinks() bool {
	if len(r.pendingDynamicLinks) == 0 {
		return false
	}
	node := r.pendingDynamicLinks[0]
	r.pendingDynamicLinks = r.pendingDynamicLinks[1:]
	delete(r.dynamicLinkQueued, node)
	if node == nil || !node.IsConnected() {
		return true
	}
	href, ok := r.linkedSheetHref(node)
	if !ok {
		return true
	}
	if r.dynamicLinkStarted == nil {
		r.dynamicLinkStarted = make(map[*dom.Node]string)
	}
	if started, ok := r.dynamicLinkStarted[node]; ok && started == href {
		return true
	}
	r.dynamicLinkStarted[node] = href
	if strings.HasPrefix(strings.ToLower(href), "data:") {
		text, ok := decodeDataStylesheet(href)
		if !ok || len(text) > MaxScriptBytes {
			r.dispatchDynamicLinkEvent(node, "error")
			return true
		}
		startedAt := r.performanceNow()
		r.queueMicrotask(func() error {
			r.mu.Lock()
			closed := r.closed
			r.mu.Unlock()
			if closed {
				return nil
			}
			if current, ok := r.dynamicLinkStarted[node]; !ok || current != href {
				return nil
			}
			r.rememberDynamicLinkCSS(node, text)
			r.RecordResourceTiming("link", href, startedAt, len(text), true)
			r.dispatchDynamicLinkEvent(node, "load")
			return nil
		})
		return true
	}
	client := r.opts.HTTPClient
	if client == nil {
		r.dispatchDynamicLinkEvent(node, "error")
		return true
	}
	startedAt := r.performanceNow()
	go func() {
		resp, err := client.Fetch(context.Background(), href, "GET", nil, nil)
		r.queueMicrotask(func() error {
			r.mu.Lock()
			closed := r.closed
			r.mu.Unlock()
			if closed {
				return nil
			}
			if current, ok := r.dynamicLinkStarted[node]; !ok || current != href {
				return nil
			}
			if err != nil || resp == nil || resp.Status < 200 || resp.Status >= 300 || len(resp.Body) > MaxScriptBytes {
				r.dispatchDynamicLinkEvent(node, "error")
				return nil
			}
			r.rememberDynamicLinkCSS(node, string(resp.Body))
			r.RecordResourceTiming("link", href, startedAt, len(resp.Body), true)
			r.dispatchDynamicLinkEvent(node, "load")
			return nil
		})
	}()
	return true
}

func decodeDataStylesheet(href string) (string, bool) {
	rest := href[len("data:"):]
	comma := strings.IndexByte(rest, ',')
	if comma < 0 {
		return "", false
	}
	meta, payload := rest[:comma], rest[comma+1:]
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return "", false
		}
		return string(decoded), true
	}
	decoded, err := url.PathUnescape(payload)
	if err != nil {
		return "", false
	}
	return decoded, true
}

func (r *Runtime) rememberDynamicLinkCSS(node *dom.Node, text string) {
	if r.dynamicLinkCSS == nil {
		r.dynamicLinkCSS = make(map[*dom.Node]string)
	}
	if len(r.dynamicLinkCSS) >= maxDynamicLinkCSS {
		return
	}
	if existing, ok := r.dynamicLinkCSS[node]; ok && existing == text {
		return
	}
	r.dynamicLinkCSS[node] = text
	r.markCSSOMDirty()
}

func (r *Runtime) dynamicLinkCSSText(node *dom.Node) (string, bool) {
	if node == nil {
		return "", false
	}
	text, ok := r.dynamicLinkCSS[node]
	return text, ok
}

func (r *Runtime) dispatchDynamicLinkEvent(node *dom.Node, kind string) {
	r.dispatchWithWindowStep(node, dom.NewTrustedEvent(kind, false, false))
}
