package engine

import (
	"encoding/json"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
)

func isImportMapScript(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Data != "script" {
		return false
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Name, "type") {
			return strings.EqualFold(strings.TrimSpace(a.Value), "importmap")
		}
	}
	return false
}

func (l *moduleLinker) scanImportMap(root *dom.Node) {
	if l.importMapScanned {
		return
	}
	if root == nil && l.session != nil && l.session.Doc != nil {
		root = &l.session.Doc.Node
	}
	if root == nil {
		return
	}
	l.importMapScanned = true
	if l.loadStarted {
		return
	}
	var visit func(n *dom.Node) bool
	visit = func(n *dom.Node) bool {
		if n == nil {
			return false
		}
		if isModuleScript(n) {
			return true
		}
		if isImportMapScript(n) {
			if parsed, ok := parseImportMap(strings.TrimSpace(n.TextContent())); ok {
				l.importMap = parsed
				return true
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if visit(c) {
				return true
			}
		}
		return false
	}
	visit(root)
}

func parseImportMap(text string) (map[string]string, bool) {
	if text == "" || len(text) > js.MaxScriptBytes {
		return nil, false
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &top); err != nil {
		return nil, false
	}
	raw, ok := top["imports"]
	if !ok {
		return nil, false
	}
	var imports map[string]string
	if err := json.Unmarshal(raw, &imports); err != nil {
		return nil, false
	}
	if len(imports) > 1024 {
		return nil, false
	}
	out := make(map[string]string, len(imports))
	for key, value := range imports {
		if key == "" || len(key) > 4096 || len(value) > 4096 {
			continue
		}
		if strings.HasSuffix(key, "/") && !strings.HasSuffix(value, "/") {
			continue
		}
		if !strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "./") && !strings.HasPrefix(value, "../") && !moduleSpecifierHasScheme(value) {
			continue
		}
		out[key] = value
	}
	return out, true
}

func moduleSpecifierHasScheme(spec string) bool {
	head := spec
	if i := strings.IndexAny(head, "/?#"); i >= 0 {
		head = head[:i]
	}
	colon := strings.Index(head, ":")
	if colon <= 0 {
		return false
	}
	if c := head[0]; !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
		return false
	}
	for i := 1; i < colon; i++ {
		c := head[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func (l *moduleLinker) applyImportMap(spec string) (string, bool) {
	if len(l.importMap) == 0 || spec == "" {
		return "", false
	}
	if moduleSpecifierHasScheme(spec) {
		return "", false
	}
	if value, ok := l.importMap[spec]; ok {
		return value, true
	}
	bestKey := ""
	bestValue := ""
	for key, value := range l.importMap {
		if strings.HasSuffix(key, "/") && strings.HasPrefix(spec, key) && len(key) > len(bestKey) {
			bestKey = key
			bestValue = value
		}
	}
	if bestKey == "" {
		return "", false
	}
	return bestValue + spec[len(bestKey):], true
}

func (l *moduleLinker) resolveModuleSpecifier(base, spec string) (string, bool) {
	if isDataURL(spec) {
		return spec, true
	}
	if mapped, ok := l.applyImportMap(spec); ok {
		if isDataURL(mapped) {
			return mapped, true
		}
		return l.session.resolveScriptURL(l.documentURL, mapped)
	}
	return l.session.resolveScriptURL(base, spec)
}

func moduleOrigin(rawURL string) string {
	scheme, rest, ok := strings.Cut(rawURL, "://")
	if !ok {
		return ""
	}
	end := strings.IndexAny(rest, "/?#")
	if end >= 0 {
		rest = rest[:end]
	}
	if rest == "" {
		return ""
	}
	return strings.ToLower(scheme) + "://" + strings.ToLower(rest)
}
