package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) setupDocumentProto() {
	r.documentProto = r.newChildProto(r.nodeProto)
	_ = r.documentProto.Set("exitFullscreen", func(call goja.FunctionCall) goja.Value {
		p := r.newPromiseObj()
		if r.domDoc != nil {
			if previous := r.domDoc.FullscreenElement; previous != nil {
				previous.MarkSiblingsAndSelfStyleDirty()
			}
			r.domDoc.FullscreenElement = nil
			r.notifyMutation()
			r.queueFullscreenChange()
		}
		r.resolvePromise(p, goja.Undefined())
		return p.obj
	})
	fullscreenGetter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Doc == nil || node.Doc.FullscreenElement == nil {
			return goja.Null()
		}
		return r.wrapNode(node.Doc.FullscreenElement)
	})
	_ = r.documentProto.DefineAccessorProperty("fullscreenElement", fullscreenGetter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.documentProto.DefineAccessorProperty("webkitFullscreenElement", fullscreenGetter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.documentProto.DefineAccessorProperty("webkitCurrentFullScreenElement", fullscreenGetter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.documentProto.Set("createEvent", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'createEvent': 1 argument required"))
		}
		return r.jsCreateLegacyEvent(call.Arguments[0].String())
	})
	_ = r.documentProto.Set("getSelection", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Doc == nil {
			return goja.Null()
		}
		return r.wrapSelection(r.selectionForDocument(node.Doc))
	})
	_ = r.documentProto.Set("execCommand", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Doc == nil {
			return r.vm.ToValue(false)
		}
		return r.execCommand(node.Doc, call.Arguments)
	})
	_ = r.documentProto.Set("queryCommandSupported", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(supportedEditCommand(call.Arguments[0].String()))
	})
	_ = r.documentProto.Set("queryCommandEnabled", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if len(call.Arguments) == 0 || node == nil || node.Doc == nil || !supportedEditCommand(call.Arguments[0].String()) {
			return r.vm.ToValue(false)
		}
		if node.Doc.DesignMode {
			return r.vm.ToValue(true)
		}
		selection := r.selectionForDocument(node.Doc)
		if selection == nil || len(selection.ranges) == 0 {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(editingHostFor(selection.ranges[0].start.container) != nil)
	})
	_ = r.documentProto.Set("queryCommandIndeterm", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeDocument || node.Doc == nil || len(call.Arguments) == 0 {
			return r.vm.ToValue(false)
		}
		_, indeterminate := r.queryEditingFormatState(node.Doc, call.Arguments[0].String())
		return r.vm.ToValue(indeterminate)
	})
	_ = r.documentProto.Set("queryCommandState", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeDocument || node.Doc == nil || len(call.Arguments) == 0 {
			return r.vm.ToValue(false)
		}
		state, _ := r.queryEditingFormatState(node.Doc, call.Arguments[0].String())
		return r.vm.ToValue(state)
	})
	_ = r.documentProto.Set("queryCommandValue", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue("")
	})
	_ = r.documentProto.DefineAccessorProperty("customElementRegistry", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeDocument || node.Doc == nil {
			return goja.Null()
		}
		return r.customElementRegistryObject(r.customElementRegistryForDocument(node.Doc))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.documentProto.DefineAccessorProperty("readyState", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Doc == nil || node.Doc != r.domDoc {
			return r.vm.ToValue("complete")
		}
		return r.vm.ToValue(r.readyState())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.documentProto.DefineAccessorProperty("compatMode", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Doc == nil || node.Doc.QuirksMode {
			return r.vm.ToValue("BackCompat")
		}
		return r.vm.ToValue("CSS1Compat")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.documentProto.DefineAccessorProperty("characterSet", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Doc == nil || node.Doc.CharacterSet == "" {
			return r.vm.ToValue("UTF-8")
		}
		return r.vm.ToValue(normalizeDocumentCharsetLabel(node.Doc.CharacterSet))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	for _, name := range []string{"charset", "inputEncoding"} {
		_ = r.documentProto.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil || node.Doc == nil || node.Doc.CharacterSet == "" {
				return r.vm.ToValue("UTF-8")
			}
			return r.vm.ToValue(normalizeDocumentCharsetLabel(node.Doc.CharacterSet))
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	_ = r.documentProto.DefineAccessorProperty("contentType", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Doc == nil || node.Doc.ContentType == "" {
			return r.vm.ToValue("text/html")
		}
		return r.vm.ToValue(node.Doc.ContentType)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.documentProto.DefineAccessorProperty("domain", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeDocument || node.Doc == nil {
			return r.vm.ToValue("")
		}
		if domain := r.documentDomains[node.Doc]; domain != "" {
			return r.vm.ToValue(domain)
		}
		if node.Doc != r.domDoc {
			return r.vm.ToValue("")
		}
		if documentURL := r.documentURL(); documentURL != nil {
			return r.vm.ToValue(strings.ToLower(documentURL.Hostname()))
		}
		return r.vm.ToValue("")
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeDocument || node.Doc == nil || !r.documentHasBrowsingContext(node.Doc) || r.documentDomainSandboxed() {
			panic(r.domError("SecurityError", "document.domain cannot be set in this document"))
		}
		current := r.documentURL()
		if node.Doc != r.domDoc || current == nil || current.Hostname() == "" {
			panic(r.domError("SecurityError", "document.domain requires a tuple origin"))
		}
		effectiveDomain := strings.ToLower(current.Hostname())
		if relaxed := r.documentDomains[node.Doc]; relaxed != "" {
			effectiveDomain = relaxed
		}
		candidate, ok := parseDocumentDomain(call.Argument(0).String())
		if !ok || !validDocumentDomainSuffix(candidate, effectiveDomain) {
			panic(r.domError("SecurityError", "The supplied domain is not a registrable suffix of this document's host"))
		}
		if r.documentDomains == nil {
			r.documentDomains = make(map[*dom.Document]string)
		}
		r.documentDomains[node.Doc] = candidate
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.documentProto.DefineAccessorProperty("designMode", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil && node.Doc != nil && node.Doc.DesignMode {
			return r.vm.ToValue("on")
		}
		return r.vm.ToValue("off")
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Doc == nil {
			return goja.Undefined()
		}
		node.Doc.DesignMode = asciiEqualFold(call.Argument(0).String(), "on")
		r.notifyMutation()
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.documentProto.DefineAccessorProperty("location", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeDocument || node.Doc == nil {
			return goja.Null()
		}
		return r.locationForDocument(node.Doc)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeDocument || node.Doc == nil {
			return goja.Undefined()
		}
		location := r.locationForDocument(node.Doc)
		if object, ok := location.(*goja.Object); ok {
			_ = object.Set("href", call.Argument(0).String())
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_FALSE)
}
