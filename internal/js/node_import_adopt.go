package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) jsImportNode(call goja.FunctionCall, target *dom.Document) goja.Value {
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'importNode': 1 argument required"))
	}
	if obj, ok := call.Arguments[0].(*goja.Object); ok {
		if attr := r.attributeValues[obj]; attr != nil {
			return r.newJSAttribute(attr.name, attr.namespace, target)
		}
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'importNode': parameter 1 is not of type 'Node'"))
	}
	if node.Type == dom.NodeDocument {
		panic(r.domError("NotSupportedError", "The node to be imported is a document"))
	}
	if owner := r.runtimeForDocument(target); owner != nil && owner != r {
		arguments := make([]goja.Value, len(call.Arguments))
		for i, argument := range call.Arguments {
			arguments[i] = owner.importParentValue(r, argument)
		}
		if candidate, exists := r.customElementCandidates[node]; exists {
			if owner.customElementCandidates == nil {
				owner.customElementCandidates = make(map[*dom.Node]string)
			}
			owner.customElementCandidates[node] = candidate
		}
		imported := owner.jsImportNode(goja.FunctionCall{Arguments: arguments}, target)
		return r.importChildValue(owner, imported, make(map[*goja.Object]*goja.Object), 0)
	}
	deep := len(call.Arguments) > 1 && call.Arguments[1].ToBoolean()
	registryFallback := r.customElementRegistryForDocument(target)
	if len(call.Arguments) > 1 {
		if options, ok := call.Arguments[1].(*goja.Object); ok && options != nil {
			deep = true
			if selfOnly := options.Get("selfOnly"); selfOnly != nil && !goja.IsUndefined(selfOnly) {
				deep = !selfOnly.ToBoolean()
			}
			if value := options.Get("customElementRegistry"); value != nil && !goja.IsUndefined(value) {
				registryObject, ok := value.(*goja.Object)
				if !ok || r.customElementRegistryObjects[registryObject] == nil {
					panic(r.vm.NewTypeError("The customElementRegistry option is not a CustomElementRegistry"))
				}
				registryFallback = r.customElementRegistryObjects[registryObject]
			}
		}
	}
	targetRegistry := r.customElementRegistryForDocument(target)
	clone := target.ImportNode(node, deep)
	r.associateImportedCustomElementRegistries(node, clone, registryFallback, target, targetRegistry)
	return r.wrapNode(clone)
}

func (r *Runtime) associateImportedCustomElementRegistries(source, imported *dom.Node, fallback *CustomElementRegistry, target *dom.Document, targetRegistry *CustomElementRegistry) {
	if source == nil || imported == nil {
		return
	}
	if r.customElementNodeRegistries == nil {
		r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
	}
	registry := r.customElementRegistryForNode(source)
	if registry != nil && !registry.isScoped && registry.document != nil && registry.document != target {
		registry = targetRegistry
	}
	if registry == nil {
		registry = fallback
	}
	if imported.Element() {
		r.customElementNodeRegistries[imported] = registry
		if candidate, exists := r.customElementCandidates[source]; exists {
			if r.customElementCandidates == nil {
				r.customElementCandidates = make(map[*dom.Node]string)
			}
			r.customElementCandidates[imported] = candidate
		}
		if definition := r.customElementDefinitionForNodeInRegistry(imported, registry); definition != nil {
			r.upgradeElementInRegistry(imported, definition, false, false, registry)
		}
	}
	for sourceChild, importedChild := source.FirstChild, imported.FirstChild; sourceChild != nil && importedChild != nil; sourceChild, importedChild = sourceChild.NextSibling, importedChild.NextSibling {
		r.associateImportedCustomElementRegistries(sourceChild, importedChild, fallback, target, targetRegistry)
	}
	if source.ShadowRoot != nil && imported.ShadowRoot != nil {
		shadowRegistry := r.customElementRegistryForShadowRoot(source.ShadowRoot)
		if shadowRegistry != nil && !shadowRegistry.isScoped && shadowRegistry.document != nil && shadowRegistry.document != target {
			shadowRegistry = targetRegistry
		}
		if shadowRegistry == nil && !source.ShadowRoot.CustomElementRegistryNull {
			shadowRegistry = fallback
		}
		imported.ShadowRoot.CustomElementRegistryNull = source.ShadowRoot.CustomElementRegistryNull
		if r.customElementShadowRegistries == nil {
			r.customElementShadowRegistries = make(map[*dom.ShadowRoot]*CustomElementRegistry)
		}
		r.customElementShadowRegistries[imported.ShadowRoot] = shadowRegistry
		for sourceChild, importedChild := source.ShadowRoot.FirstChild, imported.ShadowRoot.FirstChild; sourceChild != nil && importedChild != nil; sourceChild, importedChild = sourceChild.NextSibling, importedChild.NextSibling {
			r.associateImportedCustomElementRegistries(sourceChild, importedChild, shadowRegistry, target, targetRegistry)
		}
	}
}

func (r *Runtime) jsAdoptNode(call goja.FunctionCall, target *dom.Document) goja.Value {
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'adoptNode': 1 argument required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'adoptNode': parameter 1 is not of type 'Node'"))
	}
	if node.Type == dom.NodeDocument {
		panic(r.domError("NotSupportedError", "The node to be adopted is a document"))
	}
	oldDocuments := captureOwnerDocuments([]*dom.Node{node})
	wasConnected := captureConnectedState([]*dom.Node{node})
	if node.Parent != nil {
		node.Parent.RemoveChild(node)
	}
	r.markRadioGroupsDirtyForNodes([]*dom.Node{node})
	r.notifyDisconnected([]*dom.Node{node}, wasConnected)
	node.AdoptInto(target)
	if owner := r.customElementInstanceOwner(node); owner != nil && owner != r {
		owner.notifyAdopted([]*dom.Node{node}, oldDocuments)
	} else {
		r.notifyAdopted([]*dom.Node{node}, oldDocuments)
	}
	r.notifyMutation()
	return r.wrapNode(node)
}

func nodesEqual(a, b *dom.Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Type != b.Type {
		return false
	}
	switch a.Type {
	case dom.NodeElement:
		if elementNamespaceURI(a) != elementNamespaceURI(b) || a.Prefix != b.Prefix ||
			elementLocalNameForEquality(a) != elementLocalNameForEquality(b) || len(a.Attr) != len(b.Attr) {
			return false
		}
	case dom.NodeText, dom.NodeComment, dom.NodeCDATASection:
		if a.DataContent != b.DataContent || len(a.DataUTF16) != len(b.DataUTF16) {
			return false
		}
	case dom.NodeProcessingInstruction:
		if a.Data != b.Data || a.DataContent != b.DataContent || len(a.DataUTF16) != len(b.DataUTF16) {
			return false
		}
	case dom.NodeDoctype:
		if a.DoctypeName != b.DoctypeName || a.PublicID != b.PublicID || a.SystemID != b.SystemID {
			return false
		}
	}
	for i := range a.DataUTF16 {
		if a.DataUTF16[i] != b.DataUTF16[i] {
			return false
		}
	}
	for _, attr := range a.Attr {
		found := false
		for _, other := range b.Attr {
			if attr.NamespaceURI == other.NamespaceURI && attributeLocalNameForEquality(attr.Name) == attributeLocalNameForEquality(other.Name) && attr.Value == other.Value {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	for ac, bc := a.FirstChild, b.FirstChild; ; ac, bc = ac.NextSibling, bc.NextSibling {
		if ac == nil || bc == nil {
			return ac == nil && bc == nil
		}
		if !nodesEqual(ac, bc) {
			return false
		}
	}
}

func elementLocalNameForEquality(node *dom.Node) string {
	if node == nil {
		return ""
	}
	return attributeLocalNameForEquality(node.Data)
}

func attributeLocalNameForEquality(qualifiedName string) string {
	if colon := strings.LastIndexByte(qualifiedName, ':'); colon >= 0 {
		return qualifiedName[colon+1:]
	}
	return qualifiedName
}
