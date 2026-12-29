package js

import (
	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) jsAfter(call goja.FunctionCall) goja.Value {
	target := r.getNode(call.This)
	if target == nil || target.Parent == nil {
		return goja.Undefined()
	}
	parent := target.Parent
	doc := parent.Doc
	if doc == nil {
		doc = target.Doc
	}
	if doc == nil {
		return goja.Undefined()
	}

	var inserted []*dom.Node
	for _, value := range call.Arguments {
		if node := r.getNode(value); node != nil {
			if node.DocumentFragment() {
				inserted = append(inserted, node.ChildNodes()...)
			} else {
				inserted = append(inserted, node)
			}
			continue
		}
		inserted = append(inserted, doc.NewText(value.String()))
	}
	if len(inserted) == 0 {
		return goja.Undefined()
	}

	r.requireNoAncestorInsertion(parent, inserted)

	fragment := doc.NewDocumentFragment()
	reference := target.NextSibling
	insertedSet := make(map[*dom.Node]struct{}, len(inserted))
	for _, node := range inserted {
		insertedSet[node] = struct{}{}
	}
	for reference != nil {
		if _, willMove := insertedSet[reference]; !willMove {
			break
		}
		reference = reference.NextSibling
	}
	oldDocuments := captureOwnerDocuments(inserted)
	wasConnected := captureConnectedState(inserted)
	r.admitInsert("after", parent, inserted, func() {
		for _, node := range inserted {
			fragment.AppendChild(node)
		}
		parent.InsertNode(fragment, reference)
	})
	r.installWindowNamedProperties(inserted)
	r.markRadioGroupsDirtyForNodes(inserted)
	r.notifyMutation()
	r.notifyDisconnected(inserted, wasConnected)
	r.notifyAdopted(inserted, oldDocuments)
	r.activateDOMInsertedSubtrees(inserted)
	return goja.Undefined()
}

func (r *Runtime) childNodeArguments(doc *dom.Document, args []goja.Value) []*dom.Node {
	var nodes []*dom.Node
	for _, value := range args {
		if node := r.getNode(value); node != nil {
			if node.DocumentFragment() {
				nodes = append(nodes, node.ChildNodes()...)
			} else {
				nodes = append(nodes, node)
			}
			continue
		}
		nodes = append(nodes, doc.NewText(value.String()))
	}
	return nodes
}

func (r *Runtime) jsBefore(call goja.FunctionCall) goja.Value {
	target := r.getNode(call.This)
	if target == nil || target.Parent == nil {
		return goja.Undefined()
	}
	parent := target.Parent
	doc := parent.Doc
	if doc == nil {
		doc = target.Doc
	}
	if doc == nil {
		return goja.Undefined()
	}
	nodes := r.childNodeArguments(doc, call.Arguments)
	inserted := nodes[:0]
	for _, node := range nodes {
		if node != target {
			inserted = append(inserted, node)
		}
	}
	if len(inserted) == 0 {
		return goja.Undefined()
	}
	r.requireNoAncestorInsertion(parent, inserted)
	fragment := doc.NewDocumentFragment()
	oldDocuments := captureOwnerDocuments(inserted)
	wasConnected := captureConnectedState(inserted)
	var previouslyLive []*dom.Node
	for _, node := range inserted {
		if r.nodeIsLive(node) {
			previouslyLive = append(previouslyLive, node)
		}
	}
	r.admitInsert("before", parent, inserted, func() {
		for _, node := range inserted {
			fragment.AppendChild(node)
		}
		for _, node := range inserted {
			for ancestor := parent; ancestor != nil; ancestor = ancestor.Parent {
				if ancestor == node {
					r.releaseNodes(previouslyLive)
					r.markRadioGroupsDirtyForNodes(inserted)
					r.notifyMutation()
					r.notifyDisconnected(inserted, wasConnected)
					panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
				}
			}
		}
		parent.InsertNode(fragment, target)
	})
	r.installWindowNamedProperties(inserted)
	r.markRadioGroupsDirtyForNodes(inserted)
	r.notifyMutation()
	r.notifyDisconnected(inserted, wasConnected)
	r.notifyAdopted(inserted, oldDocuments)
	r.activateDOMInsertedSubtrees(inserted)
	return goja.Undefined()
}

func (r *Runtime) jsReplaceWith(call goja.FunctionCall) goja.Value {
	target := r.getNode(call.This)
	if target == nil || target.Parent == nil {
		return goja.Undefined()
	}
	parent := target.Parent
	doc := parent.Doc
	if doc == nil {
		doc = target.Doc
	}
	if doc == nil {
		return goja.Undefined()
	}
	nodes := r.childNodeArguments(doc, call.Arguments)
	targetInNodes := false
	containsNode := func(candidate *dom.Node) bool {
		for _, node := range nodes {
			if node == candidate {
				return true
			}
		}
		return false
	}
	for _, node := range nodes {
		if node == target {
			targetInNodes = true
			break
		}
	}
	if targetInNodes && len(nodes) == 1 {
		return goja.Undefined()
	}
	inserted := nodes
	r.requireNoAncestorInsertion(parent, inserted)
	viableNextSibling := target.NextSibling
	if targetInNodes {
		for viableNextSibling != nil && containsNode(viableNextSibling) {
			viableNextSibling = viableNextSibling.NextSibling
		}
	}
	oldWasLive := r.nodeIsLive(target)
	oldWasConnected := target.IsConnected()
	oldDocuments := captureOwnerDocuments(inserted)
	wasConnected := captureConnectedState(inserted)
	fragment := doc.NewDocumentFragment()
	r.admitInsert("replaceWith", parent, inserted, func() {
		for _, node := range inserted {
			fragment.AppendChild(node)
		}
		if targetInNodes {
			parent.InsertNode(fragment, viableNextSibling)
		} else {
			parent.ReplaceNode(fragment, target)
		}
	})
	r.installWindowNamedProperties(inserted)
	r.markRadioGroupsDirtyForNodes(append(inserted, target))
	if oldWasLive && !targetInNodes {
		r.releaseNodes([]*dom.Node{target})
	}
	r.notifyMutation()
	if oldWasConnected {
		r.invokeDisconnectedCallbacks(target)
	}
	r.notifyDisconnected(inserted, wasConnected)
	r.notifyAdopted(inserted, oldDocuments)
	r.activateDOMInsertedSubtrees(inserted)
	return goja.Undefined()
}

func (r *Runtime) jsReplaceChild(call goja.FunctionCall) goja.Value {
	parent := r.getNode(call.This)
	if parent == nil {
		return goja.Undefined()
	}
	r.requireContainerNode(parent, "replaceChild")
	newChild := r.getNode(call.Argument(0))
	if newChild == nil {
		panic(r.vm.NewTypeError("Failed to execute 'replaceChild' on 'Node': parameter 1 is not of type 'Node'"))
	}
	oldChild := r.getNode(call.Argument(1))
	if oldChild == nil {
		panic(r.vm.NewTypeError("Failed to execute 'replaceChild' on 'Node': parameter 2 is not of type 'Node'"))
	}
	r.requireNoAncestorInsertion(parent, insertCharge(newChild))
	r.requireChild(parent, oldChild, "replaceChild")
	oldWasLive := r.nodeIsLive(oldChild)
	oldWasConnected := oldChild.IsConnected()
	inserted := insertCharge(newChild)
	insertedRemovals := snapshotChildRemovals(inserted)
	if parent.Type == dom.NodeDocument {
		prospective := make([]*dom.Node, 0, len(inserted)+4)
		moveSet := make(map[*dom.Node]struct{}, len(inserted))
		for _, node := range inserted {
			moveSet[node] = struct{}{}
		}
		replacementIndex := 0
		beforeOldChild := true
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if child == oldChild {
				beforeOldChild = false
				continue
			}
			if _, willMove := moveSet[child]; willMove {
				continue
			}
			if beforeOldChild {
				replacementIndex++
			}
			prospective = append(prospective, child)
		}
		tail := append([]*dom.Node(nil), prospective[replacementIndex:]...)
		prospective = append(prospective[:replacementIndex], inserted...)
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
	r.admitInsert("replaceChild", parent, insertCharge(newChild), func() {
		parent.ReplaceNode(newChild, oldChild)
	})
	for _, removal := range insertedRemovals {
		r.queueMutationRecord(MutationRecord{Type: "childList", Target: removal.parent, RemovedNodes: []*dom.Node{removal.node}, PreviousSibling: removal.previous, NextSibling: removal.next})
	}
	if newChild == oldChild {
		r.queueMutationRecord(MutationRecord{Type: "childList", Target: parent, AddedNodes: inserted})
	} else {
		r.queueMutationRecord(MutationRecord{Type: "childList", Target: parent, RemovedNodes: []*dom.Node{oldChild}, AddedNodes: inserted})
	}
	r.installWindowNamedProperties(inserted)
	r.markRadioGroupsDirtyForNodes(append(inserted, oldChild))
	if oldWasLive {
		r.releaseNodes([]*dom.Node{oldChild})
	}
	r.notifyMutation()
	if oldWasConnected {
		r.invokeDisconnectedCallbacks(oldChild)
	}
	r.notifyDisconnected(inserted, wasConnected)
	r.notifyAdopted(inserted, oldDocuments)
	r.activateDOMInsertedSubtrees(inserted)
	return call.Arguments[1]
}

func (r *Runtime) requireNoAncestorInsertion(parent *dom.Node, inserted []*dom.Node) {
	for _, node := range inserted {
		if node == nil {
			continue
		}
		if node.Type == dom.NodeDocument || (parent.Type != dom.NodeDocument && node.Type == dom.NodeDoctype) {
			panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
		}
		for ancestor := parent; ancestor != nil; ancestor = ancestor.Parent {
			if ancestor == node {
				panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
			}
		}
	}
}

func (r *Runtime) requireChild(parent, child *dom.Node, op string) {
	if child.Parent != parent {
		panic(r.domError("NotFoundError", "Failed to execute '"+op+"' on 'Node': The reference node is not a child of this node."))
	}
}
