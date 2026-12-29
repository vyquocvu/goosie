package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) defineDialogElement(obj *goja.Object, node *dom.Node) {
	_ = obj.Set("show", func(call goja.FunctionCall) goja.Value {
		if node.HasAttribute("open") {
			return goja.Undefined()
		}
		r.saveDialogFocus(node)
		node.SetAttribute("open", "")
		node.IsModal = false
		node.MarkStyleDirty()
		r.focusDialogInitialTarget(node, false)
		r.notifyMutation()
		return goja.Undefined()
	})

	_ = obj.Set("showModal", func(call goja.FunctionCall) goja.Value {
		if !node.IsConnected() {
			panic(r.domError("InvalidStateError", "The dialog is not connected"))
		}
		if node.HasAttribute("open") {
			panic(r.domError("InvalidStateError", "The dialog is already open"))
		}
		r.closeAllAutoAndHintPopovers()
		r.saveDialogFocus(node)
		node.SetAttribute("open", "")
		node.IsModal = true
		node.MarkStyleDirty()
		r.focusDialogInitialTarget(node, true)
		r.notifyMutation()
		return goja.Undefined()
	})

	_ = obj.Set("close", func(call goja.FunctionCall) goja.Value {
		if !node.HasAttribute("open") {
			return goja.Undefined()
		}
		wasOpenWithFocus := r.hasDialogFocusReturn(node)
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			node.ReturnValue = call.Arguments[0].String()
		}
		node.RemoveAttribute("open")
		node.IsModal = false
		node.MarkStyleDirty()
		if wasOpenWithFocus {
			r.RestoreDialogFocus(node)
		}
		r.QueueTask(func() {
			dom.DispatchEvent(node, dom.NewTrustedEvent("close", false, false))
		})
		r.notifyMutation()
		return goja.Undefined()
	})

	_ = obj.Set("requestClose", func(call goja.FunctionCall) goja.Value {
		if !node.HasAttribute("open") {
			return goja.Undefined()
		}
		if !dom.DispatchEvent(node, dom.NewTrustedEvent("cancel", false, true)) {
			return goja.Undefined()
		}
		wasOpenWithFocus := r.hasDialogFocusReturn(node)
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			node.ReturnValue = call.Arguments[0].String()
		}
		node.RemoveAttribute("open")
		node.IsModal = false
		node.MarkStyleDirty()
		if wasOpenWithFocus {
			r.RestoreDialogFocus(node)
		}
		r.QueueTask(func() {
			dom.DispatchEvent(node, dom.NewTrustedEvent("close", false, false))
		})
		r.notifyMutation()
		return goja.Undefined()
	})

	_ = r.vm.Set("__dlgTarget__", obj)
	_, _ = r.vm.RunString(`
		Object.defineProperty(__dlgTarget__, 'open', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return false;
				return document.__getDialogOpen__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setDialogOpen__(nid, !!v);
			},
			configurable: true,
			enumerable: true
		});
		Object.defineProperty(__dlgTarget__, 'returnValue', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return '';
				return document.__getDialogReturnValue__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setDialogReturnValue__(nid, String(v));
			},
			configurable: true,
			enumerable: true
		});
		Object.defineProperty(__dlgTarget__, 'closedBy', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return 'none';
				return document.__getDialogClosedBy__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setDialogClosedBy__(nid, String(v));
			},
			configurable: true,
			enumerable: true
		});
	`)
	_ = r.vm.Set("__dlgTarget__", nil)
}

func (r *Runtime) focusDialogInitialTarget(dialog *dom.Node, modal bool) {
	if r == nil || dialog == nil || r.opts.OnFocusChange == nil {
		return
	}
	if dialog.HasAttribute("inert") {
		if modal && r.domDoc != nil && r.domDoc.Body != nil {
			r.opts.OnFocusChange(r.domDoc.Body, true)
		}
		return
	}
	var autofocus, firstTabbable *dom.Node
	var walk func(*dom.Node)
	walk = func(parent *dom.Node) {
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && child.Data == "dialog" {
				continue
			}
			if child.Element() {
				if autofocus == nil && child.HasAttribute("autofocus") && dialogFocusCandidate(child, true) {
					autofocus = child
				}
				if firstTabbable == nil && dialogFocusCandidate(child, false) {
					firstTabbable = child
				}
			}
			walk(child)
		}
	}
	walk(dialog)
	target := autofocus
	if dialog.HasAttribute("autofocus") {
		target = dialog
	}
	if target == nil {
		target = firstTabbable
	}
	if target == nil {
		target = dialog
	}
	if target != nil {
		r.opts.OnFocusChange(target, true)
	}
}

func (r *Runtime) RestoreDialogFocus(dialog *dom.Node) {
	if r == nil || dialog == nil || r.opts.OnFocusChange == nil || !r.hasDialogFocusReturn(dialog) {
		return
	}
	previous, _ := r.TakeDialogFocusReturn(dialog)
	if previous == nil || !previous.IsConnected() {
		if r.domDoc != nil {
			previous = r.domDoc.Body
			if previous == nil {
				previous = r.domDoc.HTML
			}
		}
	}
	if previous != nil {
		if r.opts.OnFocusRestore != nil {
			r.opts.OnFocusRestore(previous)
		} else {
			r.opts.OnFocusChange(previous, true)
		}
	}
}

func (r *Runtime) TakeDialogFocusReturn(dialog *dom.Node) (*dom.Node, bool) {
	if r == nil || dialog == nil {
		return nil, false
	}
	previous, exists := r.dialogFocusReturn[dialog]
	delete(r.dialogFocusReturn, dialog)
	return previous, exists
}

func (r *Runtime) saveDialogFocus(dialog *dom.Node) {
	if r == nil || dialog == nil {
		return
	}
	if r.dialogFocusReturn == nil {
		r.dialogFocusReturn = make(map[*dom.Node]*dom.Node)
	}
	var previous *dom.Node
	if r.opts.ActiveElement != nil {
		previous = r.opts.ActiveElement()
	}
	r.dialogFocusReturn[dialog] = previous
}

func (r *Runtime) hasDialogFocusReturn(dialog *dom.Node) bool {
	if r == nil || dialog == nil {
		return false
	}
	_, exists := r.dialogFocusReturn[dialog]
	return exists
}

func (r *Runtime) AutofocusDocument() bool {
	if r == nil || r.domDoc == nil || r.opts.OnFocusChange == nil {
		return false
	}
	if r.opts.ActiveElement != nil {
		active := r.opts.ActiveElement()
		if active != nil && active != r.domDoc.Body && active != r.domDoc.HTML {
			return false
		}
	}
	var target *dom.Node
	var walk func(*dom.Node)
	walk = func(parent *dom.Node) {
		for child := parent.FirstChild; child != nil && target == nil; child = child.NextSibling {
			if child.Element() && child.HasAttribute("autofocus") && dialogFocusCandidate(child, true) {
				target = child
				return
			}
			walk(child)
		}
	}
	walk(&r.domDoc.Node)
	if target == nil {
		return false
	}
	r.opts.OnFocusChange(target, true)
	return true
}

func dialogFocusCandidate(node *dom.Node, allowNegativeTabIndex bool) bool {
	if node == nil || !node.Element() || dom.IsFormControlDisabled(node) || node.HasAttribute("disabled") || node.HasAttribute("hidden") {
		return false
	}
	for ancestor := node; ancestor != nil; ancestor = ancestor.Parent {
		if ancestor.HasAttribute("inert") {
			return false
		}
	}
	if node.HasAttribute("tabindex") {
		tabIndex, err := strconv.Atoi(strings.TrimSpace(node.GetAttribute("tabindex")))
		return err == nil && (allowNegativeTabIndex || tabIndex >= 0)
	}
	switch node.Data {
	case "input":
		return !strings.EqualFold(node.GetAttribute("type"), "hidden")
	case "textarea", "select", "button", "summary":
		return true
	case "a", "area":
		return node.HasAttribute("href")
	default:
		return dom.IsContentEditable(node)
	}
}

func (r *Runtime) definePopoverTargetAccessor(obj *goja.Object, node *dom.Node) {
	if node.Data == "button" || node.Data == "input" {
		_ = obj.DefineAccessorProperty("popoverTargetElement", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			id := node.GetAttribute("popovertarget")
			if id == "" {
				return goja.Null()
			}
			target := r.popoverTargetForInvoker(node, id)
			if target == nil {
				return goja.Null()
			}
			return r.wrapNode(target)
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 || goja.IsNull(call.Argument(0)) || goja.IsUndefined(call.Argument(0)) {
				if node.HasAttribute("popovertarget") {
					node.RemoveAttribute("popovertarget")
					r.notifyMutation()
				}
				return goja.Undefined()
			}
			target := r.getNode(call.Argument(0))
			if target == nil || !target.Element() {
				panic(r.vm.NewTypeError("popoverTargetElement must be an Element or null"))
			}
			id := target.GetAttribute("id")
			if id == "" {
				panic(r.domError("NotFoundError", "The popover target element must have an id."))
			}
			node.SetAttribute("popovertarget", id)
			r.notifyMutation()
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}

func (r *Runtime) installPopoverMethods() {
	if r.elementProto == nil {
		return
	}
	_ = r.elementProto.Set("showPopover", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !node.HasAttribute("popover") {
			panic(r.domError("NotSupportedError", "The element does not have a valid popover attribute."))
		}
		if !r.isFullyActiveDocument(node.Doc) {
			panic(r.domError("InvalidStateError", "The popover's document is not fully active."))
		}
		if r.popoverTransitions[node] {
			panic(r.domError("InvalidStateError", "The popover is already being shown or hidden."))
		}
		if node.IsPopoverOpen {
			panic(r.vm.NewTypeError("Failed to execute 'showPopover' on 'HTMLElement': The popover is already open."))
		}
		var source *dom.Node
		if len(call.Arguments) > 0 && !goja.IsNull(call.Argument(0)) && !goja.IsUndefined(call.Argument(0)) {
			options := call.Argument(0).ToObject(r.vm)
			source, _ = r.popoverSourceOption(options)
		}
		if source != nil {
			if r.popoverInvokers == nil {
				r.popoverInvokers = make(map[*dom.Node]*dom.Node)
			}
			r.popoverInvokers[node] = source
		}
		doc := node.Doc
		if !r.setPopoverOpenFrom(node, true, source) {
			if source != nil {
				delete(r.popoverInvokers, node)
			}
			if !node.IsConnected() || node.Doc != doc || !node.HasAttribute("popover") {
				panic(r.domError("InvalidStateError", "The popover is no longer valid to show."))
			}
		}
		return goja.Undefined()
	})

	_ = r.elementProto.Set("hidePopover", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !node.HasAttribute("popover") {
			panic(r.domError("NotSupportedError", "The element does not have a valid popover attribute."))
		}
		if !node.IsPopoverOpen {
			return goja.Undefined()
		}
		r.setPopoverOpen(node, false)
		return goja.Undefined()
	})

	_ = r.elementProto.Set("togglePopover", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !node.HasAttribute("popover") {
			panic(r.domError("NotSupportedError", "The element does not have a valid popover attribute."))
		}
		if !node.IsConnected() {
			panic(r.domError("InvalidStateError", "The element is not connected."))
		}
		var force *bool
		var source *dom.Node
		hasSource := false
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			arg := call.Arguments[0]
			if _, ok := arg.Export().(bool); ok {
				b := arg.ToBoolean()
				force = &b
			} else if options, ok := arg.(*goja.Object); ok {
				if value := options.Get("force"); value != nil && !goja.IsUndefined(value) {
					b := value.ToBoolean()
					force = &b
				}
				source, hasSource = r.popoverSourceOption(options)
			} else {
				b := arg.ToBoolean()
				force = &b
			}
		}
		if !node.IsPopoverOpen && !r.isFullyActiveDocument(node.Doc) {
			panic(r.domError("InvalidStateError", "The popover's document is not fully active."))
		}
		if force != nil {
			if *force && !node.IsPopoverOpen {
				if hasSource {
					if r.popoverInvokers == nil {
						r.popoverInvokers = make(map[*dom.Node]*dom.Node)
					}
					r.popoverInvokers[node] = source
				}
				r.setPopoverOpenFrom(node, true, source)
			} else if !*force && node.IsPopoverOpen {
				r.setPopoverOpen(node, false)
			}
			return r.vm.ToValue(node.IsPopoverOpen)
		}
		if node.IsPopoverOpen {
			r.setPopoverOpen(node, false)
		} else {
			if hasSource {
				if r.popoverInvokers == nil {
					r.popoverInvokers = make(map[*dom.Node]*dom.Node)
				}
				r.popoverInvokers[node] = source
			}
			r.setPopoverOpenFrom(node, true, source)
		}
		return r.vm.ToValue(node.IsPopoverOpen)
	})

	_ = r.vm.Set("__popoverTarget__", r.elementProto)
	_, _ = r.vm.RunString(`
		Object.defineProperty(__popoverTarget__, 'popover', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return null;
				return document.__getPopover__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setPopover__(nid, v === null || v === undefined ? null : String(v));
			},
			configurable: true,
			enumerable: true
		});
	`)
	_ = r.vm.Set("__popoverTarget__", nil)
}

func (r *Runtime) popoverSourceOption(options *goja.Object) (*dom.Node, bool) {
	if options == nil {
		return nil, false
	}
	value := options.Get("source")
	if value == nil || goja.IsUndefined(value) {
		return nil, false
	}
	if goja.IsNull(value) {
		panic(r.vm.NewTypeError("The source option must be an Element"))
	}
	node := r.getNode(value)
	if node == nil || !node.Element() {
		panic(r.vm.NewTypeError("The source option must be an Element"))
	}
	return node, true
}

func (r *Runtime) closeOpenAutoPopovers(except *dom.Node) {
	closing := r.popoversToClose(except)
	for _, popover := range closing {
		if r.popoverTransitions[popover] {
			panic(r.domError("InvalidStateError", "The popover is already being shown or hidden."))
		}
	}
	for i := len(closing) - 1; i >= 0; i-- {
		r.setPopoverOpen(closing[i], false)
	}
}
