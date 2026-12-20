package js

import (
	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) installInitialWindowNamedProperties() {
	if r.domDoc == nil {
		return
	}
	r.domDoc.Node.Walk(func(n *dom.Node) bool {
		if n.Element() {
			if id := n.GetAttribute("id"); id != "" {
				r.installWindowNamedProperty(id)
			}
			if name := n.GetAttribute("name"); name != "" && isWindowNamedElement(n) {
				r.installWindowNamedProperty(name)
			}
		}
		return true
	})
}

func (r *Runtime) installWindowNamedProperties(nodes []*dom.Node) {
	for _, root := range nodes {
		if root == nil {
			continue
		}
		root.Walk(func(node *dom.Node) bool {
			if node.Element() {
				if id := node.GetAttribute("id"); id != "" {
					r.installWindowNamedProperty(id)
				}
				if name := node.GetAttribute("name"); name != "" && isWindowNamedElement(node) {
					r.installWindowNamedProperty(name)
				}
			}
			return true
		})
	}
}

func isWindowNamedElement(node *dom.Node) bool {
	if node == nil || !node.Element() || node.Namespace != dom.NSHTML {
		return false
	}
	switch node.Data {
	case "a", "applet", "area", "embed", "form", "frameset", "iframe", "img", "object":
		return true
	}
	return false
}

func (r *Runtime) windowNamedElement(name string) *dom.Node {
	if name == "" || r.domDoc == nil {
		return nil
	}
	var found *dom.Node
	r.domDoc.Node.Walk(func(node *dom.Node) bool {
		if found != nil {
			return false
		}
		if !node.Element() {
			return true
		}
		if node.GetAttribute("id") == name {
			found = node
			return false
		}
		if isWindowNamedElement(node) && node.GetAttribute("name") == name {
			found = node
			return false
		}
		return true
	})
	return found
}

func (r *Runtime) installWindowNamedProperty(name string) {
	if name == "" || r.vm == nil {
		return
	}
	if r.windowNamedProperties == nil {
		r.windowNamedProperties = make(map[string]bool)
	}
	if r.windowNamedProperties[name] {
		return
	}
	win := r.vm.GlobalObject()
	if existing := win.Get(name); existing != nil && !goja.IsUndefined(existing) {
		return
	}
	getter := r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if r.domDoc == nil {
			return goja.Undefined()
		}
		for _, frame := range r.windowFrameNodes() {
			if frame.GetAttribute("name") == name {
				return r.iframeWindow(frame)
			}
		}
		node := r.windowNamedElement(name)
		if node == nil {
			return goja.Undefined()
		}
		return r.wrapNode(node)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		var value goja.Value = goja.Undefined()
		if len(call.Arguments) > 0 {
			value = call.Arguments[0]
		}
		_ = win.DefineDataProperty(name, value, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		return goja.Undefined()
	})
	if err := win.DefineAccessorProperty(name, getter, setter, goja.FLAG_TRUE, goja.FLAG_FALSE); err == nil {
		r.windowNamedProperties[name] = true
	}
}
