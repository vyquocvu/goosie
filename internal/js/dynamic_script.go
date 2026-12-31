package js

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) queueDynamicScript(node *dom.Node) {
	if node == nil || !node.Element() || node.Data != "script" || r.opts.ScriptingDisabled || r.dynamicScriptStarted[node] {
		return
	}
	src := strings.TrimSpace(node.GetAttribute("src"))
	typ := strings.ToLower(strings.TrimSpace(node.GetAttribute("type")))
	if typ == "module" {
		if src == "" || r.readyState() == ReadyLoading {
			return
		}
		r.mu.Lock()
		handler := r.dynamicImportHandler
		r.mu.Unlock()
		if handler == nil {
			return
		}
	} else {
		if r.dynamicScriptFetcher == nil || src == "" {
			return
		}
		if typ != "" && typ != "text/javascript" && typ != "application/javascript" && typ != "application/ecmascript" && typ != "text/ecmascript" {
			return
		}
	}
	if r.dynamicScriptQueued == nil {
		r.dynamicScriptQueued = make(map[*dom.Node]bool)
	}
	if r.dynamicScriptQueued[node] {
		return
	}
	r.dynamicScriptQueued[node] = true
	r.pendingDynamicScripts = append(r.pendingDynamicScripts, node)
}

func (r *Runtime) SetDynamicScriptLimit(limit int) {
	if r == nil {
		return
	}
	if limit < 0 {
		limit = 0
	}
	r.dynamicScriptLimit = limit
}

type dynamicScriptFetch struct {
	node *dom.Node
	data []byte
	err  error
}

func (r *Runtime) popDynamicScriptHead() *dom.Node {
	node := r.pendingDynamicScripts[0]
	r.pendingDynamicScripts = r.pendingDynamicScripts[1:]
	delete(r.dynamicScriptQueued, node)
	delete(r.dynamicScriptInflight, node)
	delete(r.dynamicScriptResults, node)
	return node
}

func (r *Runtime) markDynamicScriptStarted(node *dom.Node) {
	if r.dynamicScriptStarted == nil {
		r.dynamicScriptStarted = make(map[*dom.Node]bool)
	}
	r.dynamicScriptStarted[node] = true
}

func (r *Runtime) drainDynamicScriptFetches() {
	if r.dynamicScriptDone == nil {
		return
	}
	for {
		select {
		case res := <-r.dynamicScriptDone:
			if r.dynamicScriptResults == nil {
				r.dynamicScriptResults = make(map[*dom.Node]dynamicScriptFetch)
			}
			r.dynamicScriptResults[res.node] = res
		default:
			return
		}
	}
}

func (r *Runtime) startDynamicScriptFetch(node *dom.Node) {
	if r.dynamicScriptFetcher == nil {
		return
	}
	if r.dynamicScriptInflight == nil {
		r.dynamicScriptInflight = make(map[*dom.Node]bool)
	}
	if r.dynamicScriptResults == nil {
		r.dynamicScriptResults = make(map[*dom.Node]dynamicScriptFetch)
	}
	if r.dynamicScriptDone == nil {
		r.dynamicScriptDone = make(chan dynamicScriptFetch, 4096)
	}
	if r.dynamicScriptInflight[node] {
		return
	}
	if _, done := r.dynamicScriptResults[node]; done {
		return
	}
	if r.dynamicScriptLimit > 0 && r.dynamicScriptCount+len(r.dynamicScriptInflight) >= r.dynamicScriptLimit {
		return
	}
	src := strings.TrimSpace(node.GetAttribute("src"))
	if src == "" {
		return
	}
	base := ""
	if u := r.documentURLForNode(node); u != nil {
		base = u.String()
	}
	fetcher := r.dynamicScriptFetcher
	done := r.dynamicScriptDone
	r.dynamicScriptInflight[node] = true
	go func() {
		data, err := fetcher(base, src)
		done <- dynamicScriptFetch{node: node, data: data, err: err}
	}()
}

func (r *Runtime) startQueuedDynamicScriptFetches() {
	for _, node := range r.pendingDynamicScripts {
		if node == nil || r.dynamicScriptStarted[node] {
			continue
		}
		if strings.ToLower(strings.TrimSpace(node.GetAttribute("type"))) == "module" {
			continue
		}
		r.startDynamicScriptFetch(node)
	}
}

func (r *Runtime) HasPendingDynamicScripts() bool {
	if r == nil {
		return false
	}
	if len(r.pendingDynamicScripts) > 0 || len(r.dynamicScriptInflight) > 0 {
		return true
	}
	pending := false
	r.eachIFrameChild(func(child *Runtime) bool {
		pending = child.HasPendingDynamicScripts()
		return pending
	})
	return pending
}

func (r *Runtime) tickDynamicScripts() bool {
	r.drainDynamicScriptFetches()
	if len(r.pendingDynamicScripts) == 0 {
		return false
	}
	node := r.pendingDynamicScripts[0]
	if node == nil || !node.IsConnected() {
		r.popDynamicScriptHead()
		return true
	}
	src := strings.TrimSpace(node.GetAttribute("src"))
	if src == "" {
		r.popDynamicScriptHead()
		return true
	}
	if r.dynamicScriptStarted[node] {
		r.popDynamicScriptHead()
		return true
	}
	typ := strings.ToLower(strings.TrimSpace(node.GetAttribute("type")))
	if typ == "module" {
		r.popDynamicScriptHead()
		r.markDynamicScriptStarted(node)
		referrer := ""
		if u := r.documentURLForNode(node); u != nil {
			referrer = u.String()
		}
		r.mu.Lock()
		r.pendingDynamicImports = append(r.pendingDynamicImports, pendingDynamicImport{spec: src, referrer: referrer, script: node})
		r.mu.Unlock()
		return true
	}
	if r.dynamicScriptFetcher == nil {
		r.popDynamicScriptHead()
		r.markDynamicScriptStarted(node)
		return true
	}
	if r.dynamicScriptLimit > 0 && r.dynamicScriptCount >= r.dynamicScriptLimit {
		r.popDynamicScriptHead()
		r.markDynamicScriptStarted(node)
		r.dispatchWithWindowStep(node, dom.NewTrustedEvent("error", false, false))
		if len(r.dynamicScriptErrors) < 64 {
			r.dynamicScriptErrors = append(r.dynamicScriptErrors, src+": external script limit exceeded")
		}
		return true
	}
	res, ready := r.dynamicScriptResults[node]
	if !ready {
		r.startQueuedDynamicScriptFetches()
		return false
	}
	r.popDynamicScriptHead()
	r.markDynamicScriptStarted(node)
	r.dynamicScriptCount++
	err := res.err
	if err == nil && len(res.data) <= MaxScriptBytes {
		err = r.runClassicScript(string(res.data), src, node)
	} else if err == nil {
		err = ErrTooLarge
	}
	eventKind := "load"
	if err != nil {
		if len(r.dynamicScriptErrors) < 64 {
			r.dynamicScriptErrors = append(r.dynamicScriptErrors, src+": "+err.Error())
		}
		eventKind = "error"
	}
	r.dispatchWithWindowStep(node, dom.NewTrustedEvent(eventKind, false, false))
	return true
}

func (r *Runtime) DynamicScriptErrors() []string {
	var errors []string
	seen := make(map[*Runtime]bool)
	var visit func(*Runtime)
	visit = func(current *Runtime) {
		if current == nil || seen[current] {
			return
		}
		seen[current] = true
		errors = append(errors, current.dynamicScriptErrors...)
		for _, child := range current.iframeChildRuntimes {
			visit(child)
		}
	}
	visit(r)
	return errors
}
