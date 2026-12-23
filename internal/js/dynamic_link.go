package js

import (
	"context"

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

func (r *Runtime) rememberDynamicLinkCSS(node *dom.Node, text string) {
	if r.dynamicLinkCSS == nil {
		r.dynamicLinkCSS = make(map[*dom.Node]string)
	}
	if len(r.dynamicLinkCSS) >= maxDynamicLinkCSS {
		return
	}
	r.dynamicLinkCSS[node] = text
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
