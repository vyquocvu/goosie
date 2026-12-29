package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) jsGetAttribute(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 1 {
		return goja.Null()
	}
	name := call.Arguments[0].String()
	if !node.HasAttribute(name) {
		return goja.Null()
	}
	return r.wtf8StringValue(node.GetAttribute(name))
}

func (r *Runtime) jsGetAttributeNS(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'getAttributeNS': 2 arguments required"))
	}
	namespace := ""
	if value := call.Arguments[0]; value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	localName := call.Arguments[1].String()
	for _, attr := range node.Attr {
		if attr.NamespaceURI == namespace && domAttributeLocalName(attr.Name) == localName {
			return r.wtf8StringValue(attr.Value)
		}
	}
	return goja.Null()
}

func domAttributeLocalName(name string) string {
	if colon := strings.IndexByte(name, ':'); colon >= 0 {
		return name[colon+1:]
	}
	return name
}

func (r *Runtime) jsSetAttribute(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	name := call.Arguments[0].String()
	value := jsValueWTF8(call.Arguments[1])
	r.requireAttributeLocalName(name, "setAttribute")
	before, hadValue := node.GetAttribute(name), node.HasAttribute(name)
	beforeDetailsOpen := node.Data == "details" && strings.EqualFold(name, "open") && node.HasAttribute("open")
	r.preparePopoverAttributeChange(node, name, value, true)
	node.SetAttributeQualified(name, value)
	canvasResized := isCanvasDimensionAttribute(node, name)
	if canvasResized {
		r.resetCanvasForAttribute(node)
	}
	if node.Data == "details" && strings.EqualFold(name, "open") {
		r.detailsOpenChanged(node, beforeDetailsOpen, node.HasAttribute("open"), nil)
	} else if node.Data == "details" && strings.EqualFold(name, "name") {
		r.detailsNameChanged(node)
	}
	r.RefreshInputPatternMismatch(node)
	if !hadValue || before != value {
		callbackName := name
		if node.Namespace == dom.NSHTML {
			callbackName = strings.ToLower(name)
		}
		r.notifyCustomElementAttributeChanged(node, callbackName, before, hadValue, value, true, "")
	}
	if strings.HasPrefix(strings.ToLower(name), "on") {
		r.syncEventHandlerContentAttribute(node, name, value, true)
	}
	if dom.IsImageInput(node) && (strings.EqualFold(name, "src") || strings.EqualFold(name, "type")) && node.IsConnected() {
		r.maybeLoadImageInput(node, true)
	}
	if strings.EqualFold(name, "id") && value != "" {
		r.installWindowNamedProperty(value)
	}
	if !hadValue || before != value || canvasResized || node.Data == "details" && strings.EqualFold(name, "open") {
		r.notifyMutation()
	}
	var old *string
	if hadValue {
		old = &before
	}
	attrName := domAttributeLocalName(name)
	if node.Namespace == dom.NSHTML {
		attrName = strings.ToLower(attrName)
	}
	r.notifyAttributeMutation(node, "", attrName, old)
	return goja.Undefined()
}

func (r *Runtime) jsSetAttributeNS(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 3 {
		return goja.Undefined()
	}
	var ns string
	if nsArg := call.Arguments[0]; nsArg != nil && !goja.IsNull(nsArg) && !goja.IsUndefined(nsArg) {
		ns = nsArg.String()
	}
	name := call.Arguments[1].String()
	value := jsValueWTF8(call.Arguments[2])
	if _, _, exception := validateDOMAttributeQName(ns, name); exception != "" {
		panic(r.domError(exception, "Failed to execute 'setAttributeNS': the qualified name is not valid"))
	}
	before, hadAttribute := node.GetAttributeNS(ns, name)
	beforeOpen := node.HasAttribute(name) && node.GetAttribute(name) != ""
	beforeDetailsOpen := ns == "" && node.Data == "details" && strings.EqualFold(name, "open") && node.HasAttribute("open")
	changed := node.SetAttributeNS(ns, name, value)
	canvasResized := ns == "" && isCanvasDimensionAttribute(node, name)
	if canvasResized {
		r.resetCanvasForAttribute(node)
	}
	if ns == "" && node.Data == "details" && strings.EqualFold(name, "open") {
		r.detailsOpenChanged(node, beforeDetailsOpen, node.HasAttribute("open"), nil)
	} else if ns == "" && node.Data == "details" && strings.EqualFold(name, "name") {
		r.detailsNameChanged(node)
	}
	r.RefreshInputPatternMismatch(node)
	if changed {
		localName := name
		if colon := strings.IndexByte(localName, ':'); colon >= 0 {
			localName = localName[colon+1:]
		}
		r.notifyCustomElementAttributeChanged(node, localName, before, hadAttribute, value, true, ns)
	}
	if ns == "" && strings.HasPrefix(strings.ToLower(name), "on") {
		r.syncEventHandlerContentAttribute(node, name, value, true)
	}
	if ns == "" && node.Data == "details" && strings.EqualFold(name, "open") && beforeOpen != node.HasAttribute(name) {
		changed = true
	}
	var old *string
	if hadAttribute {
		old = &before
	}
	r.notifyAttributeMutation(node, ns, domAttributeLocalName(name), old)
	if changed || canvasResized {
		r.notifyMutation()
	}
	return goja.Undefined()
}

func (r *Runtime) jsRemoveAttribute(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 1 {
		return goja.Undefined()
	}
	name := call.Arguments[0].String()
	lower := strings.ToLower(name)
	changed := node.HasAttribute(name)
	if !changed {
		return goja.Undefined()
	}
	oldValue := node.GetAttribute(name)
	removedName, removedNamespace := "", ""
	for _, attr := range node.Attr {
		if attributeNameForLookup(node, attr.Name) == attributeNameForLookup(node, name) {
			removedName, removedNamespace = attr.Name, attr.NamespaceURI
			break
		}
	}
	beforeDetailsOpen := node.Data == "details" && strings.EqualFold(name, "open") && node.HasAttribute("open")
	r.preparePopoverAttributeChange(node, name, "", false)
	node.RemoveAttribute(name)
	r.detachAttributeNode(node, removedNamespace, removedName)
	if isCanvasDimensionAttribute(node, name) {
		r.resetCanvasForAttribute(node)
	}
	if node.Data == "details" && strings.EqualFold(name, "open") {
		r.detailsOpenChanged(node, beforeDetailsOpen, node.HasAttribute("open"), nil)
	} else if node.Data == "details" && strings.EqualFold(name, "name") {
		r.detailsNameChanged(node)
	}
	r.RefreshInputPatternMismatch(node)
	r.notifyCustomElementAttributeChanged(node, lower, oldValue, true, "", false, "")
	old := oldValue
	r.notifyAttributeMutation(node, "", domAttributeLocalName(name), &old)
	if strings.HasPrefix(lower, "on") {
		r.syncEventHandlerContentAttribute(node, name, "", false)
	}
	r.notifyMutation()
	return goja.Undefined()
}

func (r *Runtime) jsRemoveAttributeNS(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	namespace := ""
	if value := call.Arguments[0]; value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	localName := call.Arguments[1].String()
	beforeDetailsOpen := namespace == "" && node.Data == "details" && strings.EqualFold(localName, "open") && node.HasAttribute("open")
	oldValue, hadAttribute := "", false
	removedName := ""
	for _, attr := range node.Attr {
		name := attr.Name
		if namespace != "" {
			name = domAttributeLocalName(name)
		}
		if attr.NamespaceURI == namespace && name == localName {
			oldValue, hadAttribute = attr.Value, true
			removedName = attr.Name
			break
		}
	}
	if node.RemoveAttributeNS(namespace, localName) {
		r.detachAttributeNode(node, namespace, removedName)
		if namespace == "" && isCanvasDimensionAttribute(node, localName) {
			r.resetCanvasForAttribute(node)
		}
		if namespace == "" && node.Data == "details" && strings.EqualFold(localName, "open") {
			r.detailsOpenChanged(node, beforeDetailsOpen, node.HasAttribute("open"), nil)
		} else if namespace == "" && node.Data == "details" && strings.EqualFold(localName, "name") {
			r.detailsNameChanged(node)
		}
		r.RefreshInputPatternMismatch(node)
		r.notifyCustomElementAttributeChanged(node, localName, oldValue, hadAttribute, "", false, namespace)
		old := oldValue
		r.notifyAttributeMutation(node, namespace, localName, &old)
		r.notifyMutation()
	}
	return goja.Undefined()
}

func (r *Runtime) jsToggleAttribute(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'toggleAttribute': 1 argument required"))
	}
	name := call.Arguments[0].String()
	r.requireAttributeLocalName(name, "toggleAttribute")
	has := node.HasAttribute(name)
	beforeDetailsOpen := node.Data == "details" && strings.EqualFold(name, "open") && has
	forcePresent := !has
	if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) {
		forcePresent = call.Arguments[1].ToBoolean()
	}
	if forcePresent == has {
		return r.vm.ToValue(has)
	}
	callbackName := name
	if node.Namespace == dom.NSHTML {
		callbackName = strings.ToLower(name)
	}
	if forcePresent {
		r.preparePopoverAttributeChange(node, name, "", true)
		node.SetAttribute(name, "")
		r.notifyCustomElementAttributeChanged(node, callbackName, "", false, "", true, "")
		r.notifyAttributeMutation(node, "", domAttributeLocalName(name), nil)
	} else {
		oldValue := node.GetAttribute(name)
		r.preparePopoverAttributeChange(node, name, "", false)
		node.RemoveAttribute(name)
		r.notifyCustomElementAttributeChanged(node, callbackName, oldValue, true, "", false, "")
		r.notifyAttributeMutation(node, "", domAttributeLocalName(name), &oldValue)
	}
	if node.Data == "details" && strings.EqualFold(name, "open") {
		r.detailsOpenChanged(node, beforeDetailsOpen, node.HasAttribute("open"), nil)
	} else if node.Data == "details" && strings.EqualFold(name, "name") {
		r.detailsNameChanged(node)
	}
	if isCanvasDimensionAttribute(node, name) {
		r.resetCanvasForAttribute(node)
	}
	r.RefreshInputPatternMismatch(node)
	r.notifyMutation()
	return r.vm.ToValue(forcePresent)
}

func (r *Runtime) jsHasAttribute(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 1 {
		return r.vm.ToValue(false)
	}
	return r.vm.ToValue(node.HasAttribute(call.Arguments[0].String()))
}

func (r *Runtime) jsHasAttributeNS(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'hasAttributeNS': 2 arguments required"))
	}
	namespace := ""
	if value := call.Arguments[0]; value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	localName := call.Arguments[1].String()
	for _, attr := range node.Attr {
		if attr.NamespaceURI != namespace {
			continue
		}
		if namespace == "" {
			if attr.Name == localName {
				return r.vm.ToValue(true)
			}
			continue
		}
		if domAttributeLocalName(attr.Name) == localName {
			return r.vm.ToValue(true)
		}
	}
	return r.vm.ToValue(false)
}
