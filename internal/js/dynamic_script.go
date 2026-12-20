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

func (r *Runtime) tickDynamicScripts() bool {
	if len(r.pendingDynamicScripts) == 0 {
		return false
	}
	node := r.pendingDynamicScripts[0]
	r.pendingDynamicScripts = r.pendingDynamicScripts[1:]
	delete(r.dynamicScriptQueued, node)
	if node == nil || !node.IsConnected() {
		return true
	}
	src := strings.TrimSpace(node.GetAttribute("src"))
	if src == "" {
		return true
	}
	if r.dynamicScriptStarted[node] {
		return true
	}
	if r.dynamicScriptStarted == nil {
		r.dynamicScriptStarted = make(map[*dom.Node]bool)
	}
	r.dynamicScriptStarted[node] = true
	typ := strings.ToLower(strings.TrimSpace(node.GetAttribute("type")))
	if typ == "module" {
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
		return true
	}
	if r.dynamicScriptLimit > 0 && r.dynamicScriptCount >= r.dynamicScriptLimit {
		r.dispatchWithWindowStep(node, dom.NewTrustedEvent("error", false, false))
		if len(r.dynamicScriptErrors) < 64 {
			r.dynamicScriptErrors = append(r.dynamicScriptErrors, src+": external script limit exceeded")
		}
		return true
	}
	r.dynamicScriptCount++
	base := ""
	if u := r.documentURLForNode(node); u != nil {
		base = u.String()
	}
	data, err := r.dynamicScriptFetcher(base, src)
	if err == nil && len(data) <= MaxScriptBytes {
		err = r.runClassicScript(string(data), src, node)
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
