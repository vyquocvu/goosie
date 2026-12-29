package js

import "github.com/dop251/goja"

func (r *Runtime) installNodeTreeMethods() {
	moveBefore := func(call goja.FunctionCall) goja.Value { return r.jsMoveBefore(call) }
	remove := func(call goja.FunctionCall) goja.Value { return r.jsRemove(call) }
	after := func(call goja.FunctionCall) goja.Value { return r.jsAfter(call) }
	before := func(call goja.FunctionCall) goja.Value { return r.jsBefore(call) }
	replaceWith := func(call goja.FunctionCall) goja.Value { return r.jsReplaceWith(call) }
	for _, prototype := range []*goja.Object{r.elementProto, r.characterDataProto, r.documentTypeProto} {
		if prototype != nil {
			_ = prototype.Set("remove", remove)
			_ = prototype.Set("before", before)
			_ = prototype.Set("after", after)
			_ = prototype.Set("replaceWith", replaceWith)
		}
	}
	for _, prototype := range []*goja.Object{r.elementProto, r.documentProto, r.documentFragmentProto} {
		if prototype != nil {
			_ = prototype.Set("moveBefore", moveBefore)
		}
	}
	if r.elementProto != nil {
		_ = r.vm.Set("__goosieUnscopablesTarget__", r.elementProto)
		_, _ = r.vm.RunString(`Object.defineProperty(__goosieUnscopablesTarget__, Symbol.unscopables, {
			value: Object.freeze({ before: true, after: true, replaceWith: true, remove: true, prepend: true, append: true }),
			configurable: true
		});`)
		_ = r.vm.Set("__goosieUnscopablesTarget__", nil)
	}
	insertBefore := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.jsInsertBefore(call)
	}).ToObject(r.vm)
	_ = insertBefore.DefineDataProperty("length", r.vm.ToValue(2), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.nodeProto.Set("insertBefore", insertBefore)
	replaceChild := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.jsReplaceChild(call)
	}).ToObject(r.vm)
	_ = replaceChild.DefineDataProperty("length", r.vm.ToValue(2), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.nodeProto.Set("replaceChild", replaceChild)
	_ = r.nodeProto.Set("cloneNode", func(call goja.FunctionCall) goja.Value {
		return r.jsCloneNode(call)
	})
	_ = r.nodeProto.Set("normalize", func(call goja.FunctionCall) goja.Value {
		if node := r.getNode(call.This); node != nil {
			r.normalizeNode(node)
		}
		return goja.Undefined()
	})
	_ = r.nodeProto.Set("isEqualNode", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'isEqualNode' on 'Node': 1 argument required, but only 0 present."))
		}
		this := r.getNode(call.This)
		if this == nil {
			return r.vm.ToValue(goja.IsNull(call.Arguments[0]))
		}
		return r.vm.ToValue(nodesEqual(this, r.getNode(call.Arguments[0])))
	})
	_ = r.nodeProto.Set("isSameNode", func(call goja.FunctionCall) goja.Value {
		this := r.getNode(call.This)
		return r.vm.ToValue(this != nil && len(call.Arguments) > 0 && this == r.getNode(call.Arguments[0]))
	})
	_ = r.nodeProto.Set("contains", func(call goja.FunctionCall) goja.Value {
		return r.jsContains(call)
	})
	_ = r.nodeProto.Set("hasChildNodes", func(call goja.FunctionCall) goja.Value {
		this := r.getNode(call.This)
		return r.vm.ToValue(this != nil && this.FirstChild != nil)
	})
	_ = r.nodeProto.Set("compareDocumentPosition", func(call goja.FunctionCall) goja.Value {
		this := r.getNode(call.This)
		if this == nil || len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'compareDocumentPosition': 1 argument required"))
		}
		other := r.getNode(call.Arguments[0])
		if other == nil {
			panic(r.vm.NewTypeError("Failed to execute 'compareDocumentPosition': parameter 1 is not of type 'Node'"))
		}
		return r.vm.ToValue(r.compareDocumentPosition(this, other))
	})
	_ = r.nodeProto.Set("getRootNode", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		composed := false
		if len(call.Arguments) > 0 {
			if obj, ok := call.Arguments[0].(*goja.Object); ok {
				if v := obj.Get("composed"); v != nil {
					composed = v.ToBoolean()
				}
			}
		}
		return r.getRootNodeValue(node, composed)
	})
	_ = r.nodeProto.Set("lookupNamespaceURI", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'lookupNamespaceURI' on 'Node': 1 argument required, but only 0 present."))
		}
		prefix := ""
		if v := call.Arguments[0]; !goja.IsUndefined(v) && !goja.IsNull(v) {
			prefix = v.String()
		}
		if obj, ok := call.This.(*goja.Object); ok {
			if attr := r.attributeValues[obj]; attr != nil {
				if attr.owner == nil {
					return goja.Null()
				}
				if ns := lookupNamespaceURI(attr.owner, prefix); ns != "" {
					return r.vm.ToValue(ns)
				}
				return goja.Null()
			}
		}
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		if ns := lookupNamespaceURI(node, prefix); ns != "" {
			return r.vm.ToValue(ns)
		}
		return goja.Null()
	})
	_ = r.nodeProto.Set("lookupPrefix", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'lookupPrefix' on 'Node': 1 argument required, but only 0 present."))
		}
		ns := call.Arguments[0].String()
		if ns == "" {
			return goja.Null()
		}
		if obj, ok := call.This.(*goja.Object); ok {
			if attr := r.attributeValues[obj]; attr != nil {
				if attr.owner == nil {
					return goja.Null()
				}
				if prefix := lookupPrefix(attr.owner, ns); prefix != "" {
					return r.vm.ToValue(prefix)
				}
				return goja.Null()
			}
		}
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		if prefix := lookupPrefix(node, ns); prefix != "" {
			return r.vm.ToValue(prefix)
		}
		return goja.Null()
	})
	_ = r.nodeProto.Set("isDefaultNamespace", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'isDefaultNamespace' on 'Node': 1 argument required, but only 0 present."))
		}
		ns := ""
		if v := call.Arguments[0]; !goja.IsUndefined(v) && !goja.IsNull(v) {
			ns = v.String()
		}
		if obj, ok := call.This.(*goja.Object); ok {
			if attr := r.attributeValues[obj]; attr != nil {
				if attr.owner == nil {
					return r.vm.ToValue(ns == "")
				}
				defaultNS := lookupNamespaceURI(attr.owner, "")
				return r.vm.ToValue(defaultNS == ns)
			}
		}
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(false)
		}
		defaultNS := lookupNamespaceURI(node, "")
		return r.vm.ToValue(defaultNS == ns)
	})
}
