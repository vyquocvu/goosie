package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) compareDocumentPosition(node, other *dom.Node) int {
	if node == other {
		return 0
	}
	nodeRoot, otherRoot := nodeRoot(node), nodeRoot(other)
	if nodeRoot != otherRoot {
		if r.documentPositionOrder == nil {
			r.documentPositionOrder = make(map[*dom.Node]uint64)
		}
		order := func(root *dom.Node) uint64 {
			if value, ok := r.documentPositionOrder[root]; ok {
				return value
			}
			r.nextDocumentPositionOrder++
			r.documentPositionOrder[root] = r.nextDocumentPositionOrder
			return r.nextDocumentPositionOrder
		}
		position := 1 | 32
		if order(otherRoot) < order(nodeRoot) {
			position |= 2
		} else {
			position |= 4
		}
		return position
	}
	if isAncestorNode(node, other) {
		return 4 | 16
	}
	if isAncestorNode(other, node) {
		return 2 | 8
	}
	ancestor := commonAncestor(node, other)
	if ancestor == nil {
		return 1 | 32 | 4
	}
	if childIndex(ancestor, childBelowAncestor(ancestor, node)) < childIndex(ancestor, childBelowAncestor(ancestor, other)) {
		return 4
	}
	return 2
}

func (r *Runtime) getRootNodeValue(node *dom.Node, composed bool) goja.Value {
	if !composed {
		if sr := r.shadowRootForNode(node); sr != nil && sr.Host != nil {
			r.mu.Lock()
			obj := r.shadowRoots[r.wrapCache[sr.Host]]
			r.mu.Unlock()
			if obj != nil {
				return obj
			}
		}
	}
	return r.wrapNode(r.getRootNode(node, true))
}

func (r *Runtime) getRootNode(node *dom.Node, composed bool) *dom.Node {
	current := node
	for current != nil && current.Parent != nil {
		current = current.Parent
	}
	if current != nil {
		return current
	}
	return node
}

func lookupNamespaceURI(node *dom.Node, prefix string) string {
	if node == nil {
		return ""
	}
	switch node.Type {
	case dom.NodeDocument:
		if node.Doc == nil {
			return ""
		}
		root := documentElementOf(node.Doc)
		if root == nil {
			return ""
		}
		if prefix == "xml" {
			return "http://www.w3.org/XML/1998/namespace"
		}
		if prefix == "xmlns" {
			return "http://www.w3.org/2000/xmlns/"
		}
		return locateNamespaceURI(root, prefix)
	case dom.NodeDoctype, dom.NodeDocumentFragment:
		return ""
	case dom.NodeElement:
		if prefix == "xml" {
			return "http://www.w3.org/XML/1998/namespace"
		}
		if prefix == "xmlns" {
			return "http://www.w3.org/2000/xmlns/"
		}
		return locateNamespaceURI(node, prefix)
	default:
		for n := node.Parent; n != nil; n = n.Parent {
			if n.Element() {
				if prefix == "xml" {
					return "http://www.w3.org/XML/1998/namespace"
				}
				if prefix == "xmlns" {
					return "http://www.w3.org/2000/xmlns/"
				}
				return locateNamespaceURI(n, prefix)
			}
		}
		return ""
	}
}

func locateNamespaceURI(node *dom.Node, prefix string) string {
	for n := node; n != nil; n = n.Parent {
		if !n.Element() {
			continue
		}
		nsURI := n.NamespaceURI
		if nsURI == "" && n.Namespace == dom.NSHTML {
			nsURI = "http://www.w3.org/1999/xhtml"
		}
		if nsURI != "" && n.Prefix == prefix {
			return nsURI
		}
		if prefix == "" {
			for _, attr := range n.Attr {
				if attr.NamespaceURI == "http://www.w3.org/2000/xmlns/" && attr.Name == "xmlns" {
					if attr.Value == "" {
						return ""
					}
					return attr.Value
				}
			}
		} else {
			for _, attr := range n.Attr {
				if attr.NamespaceURI == "http://www.w3.org/2000/xmlns/" && attr.Name == "xmlns:"+prefix {
					if attr.Value == "" {
						return ""
					}
					return attr.Value
				}
			}
		}
	}
	return ""
}

func lookupPrefix(node *dom.Node, namespace string) string {
	if namespace == "" {
		return ""
	}
	if namespace == "http://www.w3.org/XML/1998/namespace" {
		return "xml"
	}
	if namespace == "http://www.w3.org/2000/xmlns/" {
		return "xmlns"
	}
	current := node
	if current != nil && current.Type == dom.NodeDocument && current.Doc != nil {
		current = documentElementOf(current.Doc)
	}
	for n := current; n != nil; n = n.Parent {
		if !n.Element() {
			continue
		}
		for _, attr := range n.Attr {
			if strings.HasPrefix(attr.Name, "xmlns:") && attr.Value == namespace {
				return attr.Name[len("xmlns:"):]
			}
		}
		if n.Prefix != "" && n.NamespaceURI == namespace {
			return n.Prefix
		}
	}
	return ""
}

func (r *Runtime) jsMoveBefore(call goja.FunctionCall) goja.Value {
	parent := r.getNode(call.This)
	var shadowRoot *dom.ShadowRoot
	if parent == nil {
		host, root := r.shadowRootFromValue(call.This)
		if host != nil && root != nil {
			parent = host
			shadowRoot = root
		}
	}
	if parent == nil || len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'moveBefore' on 'Element': a node is required"))
	}
	moved := r.getNode(call.Arguments[0])
	if moved == nil {
		panic(r.vm.NewTypeError("Failed to execute 'moveBefore' on 'Element': parameter 1 is not of type 'Node'"))
	}
	var reference *dom.Node
	if len(call.Arguments) > 1 && !goja.IsNull(call.Arguments[1]) && !goja.IsUndefined(call.Arguments[1]) {
		reference = r.getNode(call.Arguments[1])
		if reference == nil {
			panic(r.vm.NewTypeError("Failed to execute 'moveBefore' on 'Element': parameter 2 is not of type 'Node'"))
		}
	}
	switch parent.Type {
	case dom.NodeDocument, dom.NodeDocumentFragment, dom.NodeElement:
	default:
		panic(r.customElementNameException("HierarchyRequestError", "The parent cannot contain children."))
	}
	for ancestor := parent; ancestor != nil; ancestor = hostIncludingParent(ancestor) {
		if ancestor == moved {
			panic(r.customElementNameException("HierarchyRequestError", "The node cannot be moved into its descendant."))
		}
	}
	if parent.Type == dom.NodeDocument {
		if moved.Type == dom.NodeText || moved.Type == dom.NodeCDATASection {
			panic(r.customElementNameException("HierarchyRequestError", "Text nodes cannot be moved into a document."))
		}
		if moved.Type == dom.NodeElement {
			for child := parent.FirstChild; child != nil; child = child.NextSibling {
				if child.Element() && child != moved {
					panic(r.customElementNameException("HierarchyRequestError", "A document can hold only one element child."))
				}
			}
		}
	}
	if moved.Type != dom.NodeElement && moved.Type != dom.NodeText && moved.Type != dom.NodeCDATASection && moved.Type != dom.NodeComment {
		panic(r.customElementNameException("HierarchyRequestError", "Only elements and character data nodes can be moved."))
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'moveBefore' on 'Element': 2 arguments required"))
	}
	parentConnected := parent.IsConnected()
	if parentConnected != moved.IsConnected() {
		panic(r.customElementNameException("HierarchyRequestError", "One of the nodes is connected and the other is not."))
	}
	if shadowIncludingRoot(parent) != shadowIncludingRoot(moved) {
		panic(r.customElementNameException("HierarchyRequestError", "The node cannot be moved into a different tree."))
	}
	if reference != nil {
		inShadow := false
		if shadowRoot != nil {
			for child := shadowRoot.FirstChild; child != nil; child = child.NextSibling {
				if child == reference {
					inShadow = true
					break
				}
			}
		}
		if shadowRoot != nil && !inShadow {
			panic(r.customElementNameException("NotFoundError", "The reference node is not a child of this element."))
		}
		if shadowRoot == nil && reference.Parent != parent {
			panic(r.customElementNameException("NotFoundError", "The reference node is not a child of this element."))
		}
	}
	if reference == moved {
		reference = moved.NextSibling
	}
	if moved.Parent == parent && moved == reference {
		return goja.Undefined()
	}
	wasConnected := parentConnected
	wasModal := moved.IsModal
	oldParent := moved.Parent
	var removal childRemovalSnapshot
	var selectionOrder *moveSelectionOrder
	if oldParent != nil {
		removal = childRemovalSnapshot{parent: oldParent, node: moved, previous: moved.PrevSibling, next: moved.NextSibling}
		selectionOrder = r.captureSelectionOrderForMove(moved.Doc)
		if r.hasLiveRanges() {
			r.adjustLiveRangesForNodeRemoval(oldParent, moved, childIndex(oldParent, moved))
		}
	}
	moveDoc := moved.Doc
	if moveDoc == nil {
		moveDoc = parent.Doc
	}
	moveDoc.BeginAtomicMove()
	func() {
		defer moveDoc.EndAtomicMove()
		if shadowRoot != nil {
			shadowRoot.InsertBefore(moved, reference)
		} else {
			parent.InsertBefore(moved, reference)
		}
	}()
	if oldParent != nil {
		r.restoreSelectionOrderAfterMove(selectionOrder)
		r.normalizeSelectionAfterMove(moveDoc, oldParent)
	}
	if wasModal {
		moved.IsModal = true
	}
	if oldParent != nil {
		r.queueChildRemoval(oldParent, moved, removal.previous, removal.next)
	}
	r.queueInsertionMutation(parent, []*dom.Node{moved}, nil)
	r.installWindowNamedProperties([]*dom.Node{moved})
	r.markRadioGroupsDirtyForNodes([]*dom.Node{moved})
	r.notifyMutation()
	r.refreshImagesAfterMove(moved, oldParent, parent)
	if wasConnected {
		var walk func(*dom.Node)
		walk = func(node *dom.Node) {
			if node.Type == dom.NodeElement {
				if def := r.customElementDefinition(node.Data); def != nil {
					if hasLifecycleCallback(def, "connectedMoveCallback") {
						r.invokeLifecycleCallback(node, "connectedMoveCallback")
					} else {
						r.invokeLifecycleCallback(node, "disconnectedCallback")
						r.invokeLifecycleCallback(node, "connectedCallback")
					}
				}
			}
			if node.ShadowRoot != nil {
				for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
					walk(child)
				}
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
		walk(moved)
	}
	css.ClearHoverSubtree(moved)
	return goja.Undefined()
}
