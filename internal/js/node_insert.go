package js

import (
	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type nodeTreeRootKey struct {
	node       *dom.Node
	shadowHost *dom.Node
}

func hostIncludingParent(node *dom.Node) *dom.Node {
	return node.Parent
}

func shadowIncludingRoot(node *dom.Node) *dom.Node {
	for node.Parent != nil {
		node = node.Parent
	}
	return node
}

func nodeTreeRoot(node *dom.Node) nodeTreeRootKey {
	for current := node; current != nil; current = current.Parent {
		parent := current.Parent
		if parent != nil && parent.ShadowRoot != nil {
			for child := parent.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				if child == current {
					return nodeTreeRootKey{shadowHost: parent}
				}
			}
		}
		if current.Parent == nil {
			return nodeTreeRootKey{node: current}
		}
	}
	return nodeTreeRootKey{}
}

func insertCharge(newChild *dom.Node) []*dom.Node {
	if newChild == nil {
		return nil
	}
	if newChild.DocumentFragment() {
		return newChild.ChildNodes()
	}
	return []*dom.Node{newChild}
}

func (r *Runtime) jsReplaceChildren(call goja.FunctionCall) goja.Value {
	parent := r.getNode(call.This)
	if parent == nil {
		return goja.Undefined()
	}
	r.requireContainerNode(parent, "replaceChildren")
	doc := parent.Doc
	if doc == nil {
		doc = r.domDoc
	}
	if doc == nil {
		return goja.Undefined()
	}

	children := r.childNodeArguments(doc, call.Arguments)
	unique := make([]*dom.Node, 0, len(children))
	for _, child := range children {
		for i, existing := range unique {
			if existing == child {
				unique = append(unique[:i], unique[i+1:]...)
				break
			}
		}
		unique = append(unique, child)
	}
	children = unique
	r.validateReplaceChildren(parent, children)
	r.requireNoAncestorInsertion(parent, children)

	removed := parent.ChildNodes()
	affected := append([]*dom.Node(nil), removed...)
	affectedSet := make(map[*dom.Node]struct{}, len(affected)+len(children))
	for _, child := range affected {
		affectedSet[child] = struct{}{}
	}
	for _, child := range children {
		if _, exists := affectedSet[child]; !exists {
			affected = append(affected, child)
			affectedSet[child] = struct{}{}
		}
	}
	affectedConnected := captureConnectedState(affected)
	oldDocuments := captureOwnerDocuments(children)
	var liveRemoved []*dom.Node
	inserted := make(map[*dom.Node]struct{}, len(children))
	for _, child := range children {
		inserted[child] = struct{}{}
	}
	for _, child := range removed {
		if r.nodeIsLive(child) {
			if _, survives := inserted[child]; !survives {
				liveRemoved = append(liveRemoved, child)
			}
		}
	}

	fragment := doc.NewDocumentFragment()
	r.admitInsert("replaceChildren", parent, children, func() {
		for _, child := range children {
			oldParent := child.Parent
			fragment.AppendChild(child)
			if oldParent != nil && oldParent != parent {
				r.queueMutationRecord(MutationRecord{
					Type:         "childList",
					Target:       oldParent,
					RemovedNodes: []*dom.Node{child},
				})
			}
		}
		for _, child := range removed {
			if child.Parent == parent {
				parent.RemoveChild(child)
			}
		}
		parent.InsertNode(fragment, nil)
	})

	if b := r.mutationBudget(); b != nil {
		b.Release(liveRemoved)
	}
	r.installWindowNamedProperties(children)
	r.markRadioGroupsDirtyForNodes(append(removed, children...))
	r.queueMutationRecord(MutationRecord{
		Type:         "childList",
		Target:       parent,
		AddedNodes:   children,
		RemovedNodes: removed,
	})
	r.notifyDisconnected(affected, affectedConnected)
	r.notifyAdopted(children, oldDocuments)
	if parent.Type == dom.NodeDocument && parent.Doc != nil {
		parent.Doc.HTML = documentElementOf(parent.Doc)
		parent.Doc.Head = documentChildOf(parent.Doc, "head")
		parent.Doc.Body = documentBodyOf(parent.Doc)
		parent.Doc.DocType = documentDoctypeOf(parent.Doc)
		if owner := r.runtimeForDocument(parent.Doc); owner != nil {
			owner.RefreshDocumentTreeReferences()
		}
	}
	r.notifyMutation()
	r.activateDOMInsertedSubtrees(children)
	return goja.Undefined()
}

func (r *Runtime) validateReplaceChildren(parent *dom.Node, children []*dom.Node) {
	if parent.Type != dom.NodeDocument {
		for _, child := range children {
			if child.Type == dom.NodeDocument || child.Type == dom.NodeDoctype {
				panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
			}
		}
		return
	}
	var hasElement, hasDoctype bool
	for _, child := range children {
		switch child.Type {
		case dom.NodeElement:
			if hasElement {
				panic(r.domError("HierarchyRequestError", "A document cannot have more than one document element."))
			}
			hasElement = true
		case dom.NodeDoctype:
			if hasDoctype || hasElement {
				panic(r.domError("HierarchyRequestError", "A document type must occur once before the document element."))
			}
			hasDoctype = true
		case dom.NodeComment, dom.NodeProcessingInstruction:
		case dom.NodeText, dom.NodeCDATASection:
			panic(r.domError("HierarchyRequestError", "A document cannot contain text nodes."))
		default:
			panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
		}
	}
}

func (r *Runtime) validateParentNodeInsertion(parent *dom.Node, kids []*dom.Node, prepend bool) {
	if parent == nil {
		return
	}
	sequence := make([]*dom.Node, 0, len(kids)+4)
	inserted := make([]*dom.Node, 0, len(kids))
	for _, kid := range kids {
		if kid == nil {
			continue
		}
		if kid.Type == dom.NodeDocumentFragment {
			for child := kid.FirstChild; child != nil; child = child.NextSibling {
				inserted = append(inserted, child)
			}
		} else {
			inserted = append(inserted, kid)
		}
	}
	moveSet := make(map[*dom.Node]bool, len(inserted))
	for _, kid := range inserted {
		moveSet[kid] = true
	}
	for child := parent.FirstChild; child != nil; child = child.NextSibling {
		if !moveSet[child] {
			sequence = append(sequence, child)
		}
	}
	if prepend {
		sequence = append(inserted, sequence...)
	} else {
		sequence = append(sequence, inserted...)
	}
	r.validateReplaceChildren(parent, sequence)
}

func (r *Runtime) jsInsertBefore(call goja.FunctionCall) goja.Value {
	parent := r.getNode(call.This)
	if parent == nil {
		return goja.Undefined()
	}
	newChild := r.getNode(call.Argument(0))
	if newChild == nil {
		panic(r.vm.NewTypeError("Failed to execute 'insertBefore' on 'Node': parameter 1 is not of type 'Node'"))
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'insertBefore' on 'Node': 2 arguments required"))
	}
	var ref *dom.Node
	if !goja.IsNull(call.Arguments[1]) && !goja.IsUndefined(call.Arguments[1]) {
		ref = r.getNode(call.Arguments[1])
		if ref == nil {
			panic(r.vm.NewTypeError("Failed to execute 'insertBefore' on 'Node': parameter 2 is not of type 'Node'"))
		}
	}
	r.requireContainerNode(parent, "insertBefore")
	r.requireNoAncestorInsertion(parent, insertCharge(newChild))
	if ref != nil {
		r.requireChild(parent, ref, "insertBefore")
	}
	inserted := insertCharge(newChild)
	for _, node := range inserted {
		switch node.Type {
		case dom.NodeDocumentFragment, dom.NodeDoctype, dom.NodeElement, dom.NodeText, dom.NodeCDATASection, dom.NodeProcessingInstruction, dom.NodeComment:
		default:
			panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
		}
	}
	if parent.Type == dom.NodeDocument {
		moveSet := make(map[*dom.Node]struct{}, len(inserted))
		for _, node := range inserted {
			moveSet[node] = struct{}{}
		}
		effectiveReference := ref
		for effectiveReference != nil {
			if _, willMove := moveSet[effectiveReference]; !willMove {
				break
			}
			effectiveReference = effectiveReference.NextSibling
		}
		retained := make([]*dom.Node, 0, 4)
		insertIndex := 0
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if child == effectiveReference {
				insertIndex = len(retained)
			}
			if _, willMove := moveSet[child]; willMove {
				continue
			}
			retained = append(retained, child)
		}
		if effectiveReference == nil {
			insertIndex = len(retained)
		}
		tail := append([]*dom.Node(nil), retained[insertIndex:]...)
		prospective := append(retained[:insertIndex], inserted...)
		prospective = append(prospective, tail...)
		r.validateReplaceChildren(parent, prospective)
	} else {
		for _, node := range inserted {
			if node.Type == dom.NodeDocument || node.Type == dom.NodeDoctype {
				panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
			}
		}
	}
	oldDocuments := captureOwnerDocuments(inserted)
	wasConnected := captureConnectedState(inserted)
	removals := snapshotChildRemovals(inserted)
	r.admitInsert("insertBefore", parent, insertCharge(newChild), func() {
		parent.InsertNode(newChild, ref)
	})
	r.queueInsertionMutation(parent, inserted, removals)
	r.installWindowNamedProperties(inserted)
	r.markRadioGroupsDirtyForNodes(inserted)
	r.notifyMutation()
	r.notifyDisconnected(inserted, wasConnected)
	r.notifyAdopted(inserted, oldDocuments)
	clearNonceAttributes(inserted)
	r.activateDOMInsertedSubtrees(inserted)
	return call.Arguments[0]
}

func clearNonceAttributes(nodes []*dom.Node) {
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node.Type == dom.NodeElement && node.GetAttribute("nonce") != "" {
			node.SetAttribute("nonce", "")
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	for _, node := range nodes {
		walk(node)
	}
}
