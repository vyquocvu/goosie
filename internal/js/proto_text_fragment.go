package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) setupFragmentTextProtos() {
	r.documentFragmentProto = r.newChildProto(r.nodeProto)
	r.documentTypeProto = r.newChildProto(r.nodeProto)
	_ = r.documentTypeProto.DefineAccessorProperty("name", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeDoctype {
			return goja.Undefined()
		}
		return r.vm.ToValue(node.DoctypeName)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	for name, read := range map[string]func(*dom.Node) string{
		"publicId": func(node *dom.Node) string { return node.PublicID },
		"systemId": func(node *dom.Node) string { return node.SystemID },
	} {
		name, read := name, read
		_ = r.documentTypeProto.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil || node.Type != dom.NodeDoctype {
				return goja.Undefined()
			}
			return r.vm.ToValue(read(node))
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	r.characterDataProto = r.newChildProto(r.nodeProto)
	r.textProto = r.newChildProto(r.characterDataProto)
	r.defineConstructor("CDATASection", r.textProto)
	_ = r.textProto.Set("splitText", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || (node.Type != dom.NodeText && node.Type != dom.NodeCDATASection) {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		units := characterDataCodeUnits(node)
		offset := int(call.Argument(0).ToInteger())
		if offset < 0 || offset > len(units) {
			panic(r.domError("IndexSizeError", "The offset is larger than the node's length."))
		}
		head := goja.StringFromUTF16(units[:offset]).String()
		tail := goja.StringFromUTF16(units[offset:]).String()
		node.DataContent = head
		node.Doc.MarkTreeDirty()
		if node.Parent != nil && node.Parent.Element() && node.Parent.Data == "style" && node.Doc != nil {
			node.Doc.MarkStylesheetDirty()
		}
		newNode := node.Doc.NewText(tail)
		if node.Parent != nil {
			node.Parent.InsertBefore(newNode, node.NextSibling)
		}
		if node.Doc != nil {
			node.Doc.MarkQueryDirty()
		}
		r.notifyMutation()
		return r.wrapNode(newNode)
	})
	_ = r.textProto.DefineAccessorProperty("wholeText", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeText {
			return r.vm.ToValue("")
		}
		start := node
		for start.PrevSibling != nil && start.PrevSibling.Type == dom.NodeText {
			start = start.PrevSibling
		}
		var builder strings.Builder
		for current := start; current != nil && current.Type == dom.NodeText; current = current.NextSibling {
			builder.WriteString(current.DataContent)
		}
		return r.vm.ToValue(builder.String())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	r.installAssignedSlotAccessor(r.textProto)
}
