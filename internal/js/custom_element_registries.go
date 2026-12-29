package js

import (
	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) customElementDefinitionForNode(node *dom.Node) *customElementDefinition {
	if node == nil || node.Doc == nil {
		return nil
	}
	return r.customElementDefinitionForNodeInRegistry(node, r.customElementRegistryForNode(node))
}

func (r *Runtime) customElementRegistryForNode(node *dom.Node) *CustomElementRegistry {
	if node == nil {
		return nil
	}
	if node.Doc != nil && node.Doc.IsTemplateContentsOwnerDocument() {
		return nil
	}
	if registry, associated := r.customElementNodeRegistries[node]; associated {
		if registry != nil && registry.document != nil && registry.document != node.Doc && node.Parent != nil {
			root := node
			for root.Parent != nil {
				root = root.Parent
			}
			if root == &node.Doc.Node {
				return r.customElementRegistryForDocument(node.Doc)
			}
		}
		return registry
	}
	if root := r.shadowRootForNode(node); root != nil {
		return r.customElementRegistryForShadowRoot(root)
	}
	if node.Parent == nil {
		for _, registry := range r.iframeRegistries {
			if registry != nil && registry.document == node.Doc {
				return registry
			}
		}
		if node.Doc == r.domDoc {
			return r.customElementRegistry
		}
		if r.customElementRegistry != nil && r.customElementRegistry.document == node.Doc {
			return r.customElementRegistry
		}
		return nil
	}
	inLightDOM := false
	if node.Doc != nil {
		root := node
		for root.Parent != nil {
			root = root.Parent
		}
		inLightDOM = (root == &node.Doc.Node)
	}
	if !inLightDOM {
		for _, host := range r.nodeRegistry {
			if host != nil && host.ShadowRoot != nil && shadowRootContains(host.ShadowRoot, node) {
				return r.customElementRegistryForShadowRoot(host.ShadowRoot)
			}
		}
		if node.Doc != nil {
			var findShadowRoot func(*dom.Node) *dom.ShadowRoot
			findShadowRoot = func(current *dom.Node) *dom.ShadowRoot {
				for child := current; child != nil; child = child.NextSibling {
					if child.ShadowRoot != nil {
						if shadowRootContains(child.ShadowRoot, node) {
							return child.ShadowRoot
						}
						if found := findShadowRoot(child.ShadowRoot.FirstChild); found != nil {
							return found
						}
					}
					if found := findShadowRoot(child.FirstChild); found != nil {
						return found
					}
				}
				return nil
			}
			if root := findShadowRoot(node.Doc.Node.FirstChild); root != nil {
				return r.customElementRegistryForShadowRoot(root)
			}
		}
	}
	for current := node.Parent; current != nil; current = current.Parent {
		if registry, associated := r.customElementNodeRegistries[current]; associated {
			if inLightDOM && registry != nil && registry.document != nil && registry.document != node.Doc {
				return r.customElementRegistryForDocument(node.Doc)
			}
			return registry
		}
	}
	for _, registry := range r.iframeRegistries {
		if registry != nil && registry.document == node.Doc {
			return registry
		}
	}
	if node.Doc == r.domDoc {
		return r.customElementRegistry
	}
	if r.customElementRegistry != nil && r.customElementRegistry.document == node.Doc {
		return r.customElementRegistry
	}
	return nil
}

func (r *Runtime) preserveCustomElementRegistryForDetachedNode(node *dom.Node) {
	if node == nil || !node.Element() {
		return
	}
	if _, associated := r.customElementNodeRegistries[node]; associated {
		return
	}
	registry := r.customElementRegistryForNode(node)
	if r.customElementNodeRegistries == nil {
		r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
	}
	r.customElementNodeRegistries[node] = registry
	if registry == nil {
		if r.customElementNullRegistryLocks == nil {
			r.customElementNullRegistryLocks = make(map[*dom.Node]bool)
		}
		r.customElementNullRegistryLocks[node] = true
	}
}

func (r *Runtime) customElementRegistryForShadowRoot(root *dom.ShadowRoot) *CustomElementRegistry {
	if root == nil {
		return nil
	}
	if registry, associated := r.customElementShadowRegistries[root]; associated {
		return registry
	}
	if root.CustomElementRegistryNull {
		return nil
	}
	if root.Host != nil {
		return r.customElementRegistryForDocument(root.Host.Doc)
	}
	return nil
}

func (r *Runtime) updateCustomElementRegistryOnAdoption(node *dom.Node, target *dom.Document) {
	if node == nil || !node.Element() || target == nil {
		return
	}
	if node.ShadowRoot != nil {
		root := node.ShadowRoot
		if root.CustomElementRegistryNull && !root.CustomElementRegistryNullDeclarative {
			root.CustomElementRegistryNull = false
			if registry, associated := r.customElementShadowRegistries[root]; associated && registry == nil {
				r.customElementShadowRegistries[root] = r.customElementRegistryForDocument(target)
			}
		}
		if registry, associated := r.customElementShadowRegistries[root]; associated && registry != nil && !registry.isScoped && registry.document != nil && registry.document != target {
			r.customElementShadowRegistries[root] = r.customElementRegistryForDocument(target)
		}
		if registry, associated := r.customElementShadowRegistries[root]; associated && registry != nil && registry.isScoped {
			r.associateScopedRegistryWithDocument(registry, target)
		}
	}
	shadowRoot := r.shadowRootForNode(node)
	if shadowRoot != nil && shadowRoot.CustomElementRegistryNullDeclarative && r.customElementRegistryForShadowRoot(shadowRoot) == nil {
		registry, associated := r.customElementNodeRegistries[node]
		if !associated || registry == nil && r.customElementNullRegistryLocks[node] {
			return
		}
	}
	if r.customElementNullRegistryLocks[node] {
		var parentRegistry *CustomElementRegistry
		if shadowRoot != nil {
			parentRegistry = r.customElementRegistryForShadowRoot(shadowRoot)
		}
		if parentRegistry == nil {
			parentRegistry = r.customElementRegistryForNode(node.Parent)
		}
		if parentRegistry != nil && parentRegistry.isScoped {
			return
		}
		delete(r.customElementNullRegistryLocks, node)
	}
	if registry, associated := r.customElementNodeRegistries[node]; associated && registry != nil && registry.isScoped {
		r.associateScopedRegistryWithDocument(registry, target)
		return
	}
	if r.customElementNodeRegistries == nil {
		r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
	}
	newRegistry := r.customElementRegistryForDocument(target)
	r.customElementNodeRegistries[node] = newRegistry
}

func (r *Runtime) customElementRegistryObject(registry *CustomElementRegistry) goja.Value {
	if registry == nil || registry.object == nil {
		return goja.Null()
	}
	return registry.object
}

func (r *Runtime) customElementRegistryForDocument(doc *dom.Document) *CustomElementRegistry {
	if doc == nil {
		return nil
	}
	if doc == r.domDoc {
		return r.customElementRegistry
	}
	if owner := r.runtimeForCreationDocument(doc); owner != nil && owner != r {
		return owner.customElementRegistryForDocument(doc)
	}
	if registry, associated := r.customElementDocumentRegistries[doc]; associated {
		return registry
	}
	if frame := r.iframeForDocument(doc); frame != nil && r.iframeRegistries != nil {
		return r.iframeRegistries[frame]
	}
	return nil
}

func (r *Runtime) associateScopedRegistryWithDocument(registry *CustomElementRegistry, doc *dom.Document) {
	if registry == nil || !registry.isScoped || doc == nil {
		return
	}
	registry.mu.Lock()
	if registry.scopedDocs == nil {
		registry.scopedDocs = make(map[*dom.Document]struct{})
	}
	if _, exists := registry.scopedDocs[doc]; !exists {
		registry.scopedDocs[doc] = struct{}{}
		registry.scopedDocumentOrder = append(registry.scopedDocumentOrder, doc)
	}
	registry.mu.Unlock()
}

func (r *Runtime) associateParsedSubtreeWithRegistry(root *dom.Node, registry *CustomElementRegistry, preserveNull bool) {
	if root == nil {
		return
	}
	if registry != nil && registry.document != nil {
		if owner := r.runtimeForCreationDocument(registry.document); owner != nil && owner != r {
			owner.associateParsedSubtreeWithRegistry(root, registry, preserveNull)
			return
		}
	}
	if r.customElementNodeRegistries == nil {
		r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
	}
	var visit func(*dom.Node, *CustomElementRegistry, bool, bool)
	visit = func(node *dom.Node, currentRegistry *CustomElementRegistry, currentNull, lockedNull bool) {
		if node == nil {
			return
		}
		if node.Element() {
			if node.HasAttribute("customelementregistry") {
				currentRegistry = nil
				currentNull = true
				lockedNull = true
			}
			if currentRegistry != nil || currentNull {
				r.customElementNodeRegistries[node] = currentRegistry
			}
			if lockedNull {
				r.customElementNullRegistryLocks[node] = true
			}
			if definition := r.customElementDefinitionForNodeInRegistry(node, currentRegistry); definition != nil {
				r.upgradeElementInRegistry(node, definition, false, false, currentRegistry)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child, currentRegistry, currentNull, lockedNull)
		}
	}
	visit(root, registry, preserveNull, false)
}
