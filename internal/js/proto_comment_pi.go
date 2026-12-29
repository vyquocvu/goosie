package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) setupCommentPIProtos() {
	r.commentProto = r.newChildProto(r.characterDataProto)
	r.processingInstructionProto = r.newChildProto(r.characterDataProto)
	_ = r.processingInstructionProto.DefineAccessorProperty("target", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeProcessingInstruction {
			return goja.Undefined()
		}
		return r.vm.ToValue(node.Data)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.processingInstructionProto.DefineAccessorProperty("sheet", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeProcessingInstruction {
			return goja.Undefined()
		}
		if !strings.EqualFold(node.Data, "xml-stylesheet") {
			return goja.Null()
		}
		attrs := parseProcessingInstructionDataAttributes(node.DataContent)
		href := attrs["href"]
		if href == "" {
			return goja.Null()
		}
		typ := attrs["type"]
		if typ != "" && !strings.EqualFold(typ, "text/css") {
			return goja.Null()
		}
		obj := r.vm.NewObject()
		_ = obj.Set("href", href)
		return obj
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.processingInstructionProto.Set("hasAttributes", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		return r.vm.ToValue(node != nil && node.Type == dom.NodeProcessingInstruction && node.PIHasAttributes())
	}))
	_ = r.processingInstructionProto.Set("getAttributeNames", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeProcessingInstruction {
			return r.vm.NewArray()
		}
		names := node.PIAttributeNames()
		values := make([]interface{}, len(names))
		for i, name := range names {
			values[i] = name
		}
		return r.vm.NewArray(values...)
	}))
	_ = r.processingInstructionProto.Set("getAttribute", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeProcessingInstruction || len(call.Arguments) < 1 {
			return goja.Null()
		}
		value, ok := node.PIGetAttribute(call.Arguments[0].String())
		if !ok {
			return goja.Null()
		}
		return r.vm.ToValue(value)
	}))
	_ = r.processingInstructionProto.Set("hasAttribute", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeProcessingInstruction || len(call.Arguments) < 1 {
			return r.vm.ToValue(false)
		}
		_, ok := node.PIGetAttribute(call.Arguments[0].String())
		return r.vm.ToValue(ok)
	}))
	_ = r.processingInstructionProto.Set("setAttribute", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeProcessingInstruction {
			return goja.Undefined()
		}
		if len(call.Arguments) < 2 {
			panic(r.vm.NewTypeError("Failed to execute 'setAttribute': 2 arguments required"))
		}
		name := call.Arguments[0].String()
		r.requireAttributeLocalName(name, "setAttribute")
		node.PISetAttribute(name, call.Arguments[1].String())
		r.updateProcessingInstructionDataFromAttributes(node)
		return goja.Undefined()
	}))
	_ = r.processingInstructionProto.Set("removeAttribute", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeProcessingInstruction || len(call.Arguments) < 1 {
			return goja.Undefined()
		}
		node.PIRemoveAttribute(call.Arguments[0].String())
		r.updateProcessingInstructionDataFromAttributes(node)
		return goja.Undefined()
	}))
	_ = r.processingInstructionProto.Set("toggleAttribute", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeProcessingInstruction {
			return goja.Undefined()
		}
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'toggleAttribute': 1 argument required"))
		}
		name := call.Arguments[0].String()
		r.requireAttributeLocalName(name, "toggleAttribute")
		_, exists := node.PIGetAttribute(name)
		forcePresent := !exists
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) {
			forcePresent = call.Arguments[1].ToBoolean()
		}
		if !exists {
			if !forcePresent {
				return r.vm.ToValue(false)
			}
			node.PISetAttribute(name, "")
			r.updateProcessingInstructionDataFromAttributes(node)
			return r.vm.ToValue(true)
		}
		if forcePresent {
			return r.vm.ToValue(true)
		}
		node.PIRemoveAttribute(name)
		r.updateProcessingInstructionDataFromAttributes(node)
		return r.vm.ToValue(false)
	}))

}
