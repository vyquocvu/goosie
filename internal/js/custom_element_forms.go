package js

import (
	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) formAssociatedDisabled(node *dom.Node) bool {
	return node != nil && r.isFormAssociatedCustomElement(node) && dom.IsFormControlDisabled(node)
}

func (r *Runtime) initializeFormDisabledState(node *dom.Node) {
	if node == nil || !r.isFormAssociatedCustomElement(node) {
		return
	}
	if r.customElementDisabledStates == nil {
		r.customElementDisabledStates = make(map[*dom.Node]bool)
	}
	disabled := r.formAssociatedDisabled(node)
	r.customElementDisabledStates[node] = disabled
	if disabled {
		r.invokeFormDisabledCallback(node, true)
	}
}

func (r *Runtime) refreshFormDisabledState(node *dom.Node) {
	if node == nil || !r.isFormAssociatedCustomElement(node) {
		return
	}
	if r.customElementDisabledStates == nil {
		r.customElementDisabledStates = make(map[*dom.Node]bool)
	}
	next := r.formAssociatedDisabled(node)
	previous, initialized := r.customElementDisabledStates[node]
	r.customElementDisabledStates[node] = next
	if initialized && previous == next || !initialized && !next {
		return
	}
	r.invokeFormDisabledCallback(node, next)
}

func (r *Runtime) invokeFormDisabledCallback(node *dom.Node, disabled bool) {
	if node == nil {
		return
	}
	r.mu.Lock()
	def := r.customElementInstances[node]
	nid := r.wrapCache[node]
	wrapper := r.nodeWrappers[nid]
	r.mu.Unlock()
	if def == nil || wrapper == nil {
		return
	}
	fn, ok := goja.AssertFunction(def.lifecycleCallbacks["formDisabledCallback"])
	if !ok {
		return
	}
	_, _ = fn(wrapper, r.vm.ToValue(disabled))
}

func (r *Runtime) initializeFormAssociatedState(node *dom.Node) {
	if node == nil || !r.isFormAssociatedCustomElement(node) {
		return
	}
	if r.customElementFormOwners == nil {
		r.customElementFormOwners = make(map[*dom.Node]*dom.Node)
	}
	owner := r.customFormOwner(node)
	r.customElementFormOwners[node] = owner
	if owner != nil {
		r.invokeFormAssociatedCallback(node, owner)
	}
}

func (r *Runtime) refreshFormAssociatedState(node *dom.Node) {
	if node == nil || !r.isFormAssociatedCustomElement(node) {
		return
	}
	if r.customElementFormOwners == nil {
		r.customElementFormOwners = make(map[*dom.Node]*dom.Node)
	}
	owner := r.customFormOwner(node)
	previous, initialized := r.customElementFormOwners[node]
	r.customElementFormOwners[node] = owner
	if initialized && previous == owner || !initialized && owner == nil {
		return
	}
	r.invokeFormAssociatedCallback(node, owner)
}

func (r *Runtime) refreshFormAssociatedStates(doc *dom.Document) {
	if doc == nil {
		return
	}
	for _, node := range r.nodeRegistry {
		if node != nil && node.Doc == doc && node.Element() && r.isFormAssociatedCustomElement(node) {
			r.refreshFormAssociatedState(node)
		}
	}
}

func (r *Runtime) refreshFormAssociatedStateSubtree(root *dom.Node) {
	if root == nil {
		return
	}
	var visit func(*dom.Node)
	visit = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Element() {
			r.refreshFormAssociatedState(node)
			if node.ShadowRoot != nil {
				for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
					visit(child)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
}

func subtreeContainsFormElement(root *dom.Node) bool {
	if root == nil {
		return false
	}
	found := false
	var visit func(*dom.Node)
	visit = func(node *dom.Node) {
		if node == nil || found {
			return
		}
		if node.Element() {
			if node.Namespace == dom.NSHTML && node.Data == "form" {
				found = true
				return
			}
			if node.ShadowRoot != nil {
				visit(node.ShadowRoot.FirstChild)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
	return found
}

func (r *Runtime) invokeFormAssociatedCallback(node, owner *dom.Node) {
	if node == nil {
		return
	}
	r.mu.Lock()
	def := r.customElementInstances[node]
	nid := r.wrapCache[node]
	wrapper := r.nodeWrappers[nid]
	r.mu.Unlock()
	if def == nil || wrapper == nil {
		return
	}
	fn, ok := goja.AssertFunction(def.lifecycleCallbacks["formAssociatedCallback"])
	if !ok {
		return
	}
	var formValue goja.Value = goja.Null()
	if owner != nil {
		formValue = r.wrapNode(owner)
	}
	_, _ = fn(wrapper, formValue)
}
