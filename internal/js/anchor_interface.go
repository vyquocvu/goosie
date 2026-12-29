package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) installAnchorInterface(p *goja.Object) {
	r.installHyperlinkURLInterface(p)

	_ = p.Set("toString", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.Element() || node.Namespace != dom.NSHTML || node.Data != "a" {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !node.HasAttribute("href") {
			return r.vm.ToValue("")
		}
		href, _, ok := r.resolveURLForNode(node.GetAttribute("href"), node)
		if !ok {
			return r.vm.ToValue(node.GetAttribute("href"))
		}
		return r.vm.ToValue(href)
	})

	for _, prop := range []string{"target", "rel", "download", "hreflang", "type", "name", "ping", "referrerPolicy"} {
		r.installStringReflection(p, prop, strings.ToLower(prop))
	}

	_ = p.DefineAccessorProperty("text", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(node.TextContent())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setNodeTextContent(node, call.Argument(0).String())
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installHyperlinkURLInterface(p *goja.Object) {
	_ = p.DefineAccessorProperty("href", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.HasAttribute("href") {
			return r.vm.ToValue("")
		}
		href, _, ok := r.resolveURLForNode(node.GetAttribute("href"), node)
		if !ok {
			return r.vm.ToValue(node.GetAttribute("href"))
		}
		return r.vm.ToValue(href)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		node.SetAttribute("href", call.Argument(0).String())
		r.notifyMutation()
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	for _, part := range []string{"protocol", "host", "hostname", "port", "pathname", "search", "hash", "origin", "username", "password"} {
		part := part
		getter := func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil || !node.HasAttribute("href") {
				if part == "origin" {
					return r.vm.ToValue("")
				}
				return r.vm.ToValue(urlPart(nil, part))
			}
			u, _ := r.anchorURL(node)
			return r.vm.ToValue(urlPart(u, part))
		}
		setter := goja.Undefined()
		if part != "origin" {
			setter = r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				node := r.getNode(call.This)
				if node == nil {
					return goja.Undefined()
				}
				r.setAnchorURLPart(node, part, call.Argument(0).String())
				return goja.Undefined()
			})
		}
		_ = p.DefineAccessorProperty(part, r.vm.ToValue(getter), setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	_ = p.Set("toString", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.HasAttribute("href") {
			return r.vm.ToValue("")
		}
		href, _, ok := r.resolveURLForNode(node.GetAttribute("href"), node)
		if !ok {
			return r.vm.ToValue(node.GetAttribute("href"))
		}
		return r.vm.ToValue(href)
	})
}

func (r *Runtime) setNodeTextContent(node *dom.Node, text string) {
	var children []*dom.Node
	var textNode *dom.Node
	if text != "" {
		textNode = node.Doc.NewText(text)
		children = append(children, textNode)
	}
	var old []*dom.Node
	wasConnected := make(map[*dom.Node]bool)
	parentWasLive := r.nodeIsLive(node)
	r.admitInsert("text", node, children, func() {
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			old = append(old, c)
			wasConnected[c] = c.IsConnected()
		}
		for _, c := range old {
			node.RemoveChild(c)
		}
		if parentWasLive {
			r.releaseNodes(old)
		}
		if textNode != nil {
			node.AppendChild(textNode)
		}
	})
	r.markRadioGroupsDirtyForNodes(append(old, children...))
	if len(old) > 0 || len(children) > 0 {
		r.queueMutationRecord(MutationRecord{Type: "childList", Target: node, AddedNodes: children, RemovedNodes: old})
	}
	r.notifyDisconnected(old, wasConnected)
	r.notifyMutation()
}
