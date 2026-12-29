package js

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) UpgradeParserElement(n *dom.Node) {
	r.UpgradeParserElementInDocument(n, nDocument(n))
}

func nDocument(node *dom.Node) *dom.Document {
	if node == nil {
		return nil
	}
	return node.Doc
}

func (r *Runtime) UpgradeParserElementInDocument(n *dom.Node, ownerDocument *dom.Document) *dom.Node {
	if n == nil || n.Type != dom.NodeElement {
		return n
	}
	if ownerDocument != nil && n.Doc != ownerDocument {
		n.AdoptInto(ownerDocument)
	}
	if n.HasAttribute("customelementregistry") {
		r.associateParserElementRegistry(n)
	}
	if id := n.GetAttribute("id"); id != "" {
		r.installWindowNamedProperty(id)
	}
	for _, attr := range n.Attr {
		if attr.Namespace == dom.NSHTML && attr.NamespaceURI == "" {
			r.syncEventHandlerContentAttribute(n, attr.Name, attr.Value, true)
		}
	}
	if def := r.customElementDefinitionForNode(n); def != nil {
		if r.isCustomElementInstance(n, def) {
			return n
		}
		if r.scriptExecutionDepth == 0 {
			_ = r.drainMicrotasks()
		}
		replacement := n
		replacement = r.upgradeParserElementInRegistry(n, def, r.customElementRegistryForNode(n), ownerDocument)
		return replacement
	}
	return n
}

func (r *Runtime) UpgradeParserElementWithAttributes(n *dom.Node, attrs []dom.Attribute) *dom.Node {
	return r.UpgradeParserElementWithAttributesInDocument(n, attrs, nDocument(n))
}

func (r *Runtime) UpgradeParserElementWithAttributesInDocument(n *dom.Node, attrs []dom.Attribute, ownerDocument *dom.Document) *dom.Node {
	if n == nil {
		return nil
	}
	for _, attr := range attrs {
		if attr.Namespace == dom.NSHTML && attr.NamespaceURI == "" && strings.EqualFold(attr.Name, "is") {
			if r.customElementCandidates == nil {
				r.customElementCandidates = make(map[*dom.Node]string)
			}
			r.customElementCandidates[n] = attr.Value
			break
		}
	}
	return r.UpgradeParserElementInDocument(n, ownerDocument)
}

func (r *Runtime) ParserElementAttributeChanged(node *dom.Node, attr dom.Attribute) {
	r.ParserElementAttributeChangedInDocument(node, attr, nDocument(node))
}

func (r *Runtime) ParserElementAttributeChangedInDocument(node *dom.Node, attr dom.Attribute, ownerDocument *dom.Document) {
	if node == nil {
		return
	}
	r.withDynamicMarkupInsertionCounter(ownerDocument, func() {
		if attr.Namespace == dom.NSHTML && attr.NamespaceURI == "" {
			switch strings.ToLower(attr.Name) {
			case "id":
				if attr.Value != "" {
					r.installWindowNamedProperty(attr.Value)
				}
			case "name":
				if attr.Value != "" && isWindowNamedElement(node) {
					r.installWindowNamedProperty(attr.Value)
				}
			case "customelementregistry":
				r.associateParserElementRegistry(node)
			}
			if strings.HasPrefix(strings.ToLower(attr.Name), "on") {
				r.syncEventHandlerContentAttribute(node, attr.Name, attr.Value, true)
			}
		}
		r.notifyCustomElementAttributeChanged(node, domAttributeLocalName(attr.Name), "", false, attr.Value, true, attr.NamespaceURI)
		r.slotFullRescanPending = true
		r.reconcileSlotChanges()
	})
}

func (r *Runtime) withDynamicMarkupInsertionCounter(doc *dom.Document, run func()) {
	if run == nil {
		return
	}
	if doc == nil {
		run()
		return
	}
	if r.dynamicMarkupInsertionCounters == nil {
		r.dynamicMarkupInsertionCounters = make(map[*dom.Document]int)
	}
	r.dynamicMarkupInsertionCounters[doc]++
	defer func() {
		r.dynamicMarkupInsertionCounters[doc]--
		if r.dynamicMarkupInsertionCounters[doc] == 0 {
			delete(r.dynamicMarkupInsertionCounters, doc)
		}
	}()
	run()
}

func (r *Runtime) ParserElementInserted(n *dom.Node) {
	r.parserElementInserted(n, nDocument(n), false)
}

func (r *Runtime) ParserNodeInserted(n *dom.Node) {
	r.parserNodeInserted(n, nDocument(n), false)
}

func (r *Runtime) ParserNodeInsertedInDocument(n *dom.Node, ownerDocument *dom.Document) {
	r.parserNodeInserted(n, ownerDocument, true)
}

func (r *Runtime) parserNodeInserted(n *dom.Node, ownerDocument *dom.Document, useOwnerRegistry bool) {
	if n == nil || n.Parent == nil {
		return
	}
	r.queueMutationRecord(MutationRecord{
		Type:            "childList",
		Target:          n.Parent,
		AddedNodes:      []*dom.Node{n},
		PreviousSibling: n.PrevSibling,
		NextSibling:     n.NextSibling,
	})
	if n.Element() {
		if useOwnerRegistry {
			r.ParserElementInsertedInDocument(n, ownerDocument)
		} else {
			r.ParserElementInserted(n)
		}
	}
	r.slotFullRescanPending = true
	r.reconcileSlotChanges()
}

func (r *Runtime) ParserElementInsertedInDocument(n *dom.Node, ownerDocument *dom.Document) {
	r.parserElementInserted(n, ownerDocument, true)
}

func (r *Runtime) parserElementInserted(n *dom.Node, ownerDocument *dom.Document, useOwnerRegistry bool) {
	if n == nil {
		return
	}
	r.queueInitialDetailsToggleForNode(n)
	r.associateParserElementRegistry(n)
	if useOwnerRegistry && !n.HasAttribute("customelementregistry") && !nodeInDeclarativeShadowTemplate(n) {
		if r.customElementNodeRegistries == nil {
			r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
		}
		r.customElementNodeRegistries[n] = r.customElementRegistryForDocument(ownerDocument)
	}
	def := r.customElementDefinitionForNode(n)
	if def != nil && r.isCustomElementInstance(n, def) && r.isInDocument(n) {
		r.withDynamicMarkupInsertionCounter(ownerDocument, func() { r.invokeConnectedCallback(n) })
	}
	r.slotFullRescanPending = true
	r.reconcileSlotChanges()
	if n.Data == "form" {
		r.refreshFormAssociatedStates(n.Doc)
	}
}

func (r *Runtime) associateParserElementRegistry(node *dom.Node) {
	if node == nil || !node.Element() {
		return
	}
	if r.customElementNodeRegistries == nil {
		r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
	}
	if node.HasAttribute("customelementregistry") {
		r.customElementNodeRegistries[node] = nil
		r.customElementNullRegistryLocks[node] = true
		return
	}
	if nodeInDeclarativeShadowTemplate(node) {
		return
	}
	if node.Parent == nil {
		return
	}
	if registry, associated := r.customElementNodeRegistries[node.Parent]; associated {
		r.customElementNodeRegistries[node] = registry
		if r.customElementNullRegistryLocks[node.Parent] {
			r.customElementNullRegistryLocks[node] = true
		}
		return
	}
	r.customElementNodeRegistries[node] = r.customElementRegistryForNode(node.Parent)
}

func nodeInDeclarativeShadowTemplate(node *dom.Node) bool {
	for current := node; current != nil; current = current.Parent {
		var template *dom.Node
		if current.IsHTMLTemplate() {
			template = current
		} else if current.Type == dom.NodeDocumentFragment {
			template = current.TemplateHost
		}
		if template != nil && template.IsHTMLTemplate() && (template.HasAttribute("shadowrootmode") || template.HasAttribute("shadowroot")) {
			return true
		}
	}
	return false
}
