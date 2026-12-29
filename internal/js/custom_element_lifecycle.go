package js

import (
	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) invokeLifecycleCallback(n *dom.Node, callback string) {
	r.mu.Lock()
	def := r.customElementInstances[n]
	var nodeID int
	if id, ok := r.wrapCache[n]; ok {
		nodeID = id
	}
	wrapper := r.nodeWrappers[nodeID]
	r.mu.Unlock()
	if def == nil || wrapper == nil {
		return
	}
	callbackValue := def.lifecycleCallbacks[callback]
	fn, ok := goja.AssertFunction(callbackValue)
	if !ok {
		return
	}
	_, err := fn(wrapper)
	r.reportLifecycleCallbackError(callbackValue, err)
}

func (r *Runtime) invokeAdoptedCallbacks(root *dom.Node, oldDoc, newDoc *dom.Document) {
	if root == nil || oldDoc == nil || newDoc == nil || oldDoc == newDoc {
		return
	}
	oldDocument := r.wrapNode(&oldDoc.Node)
	newDocument := r.wrapNode(&newDoc.Node)
	var visit func(*dom.Node)
	visit = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Type == dom.NodeElement {
			r.updateCustomElementRegistryOnAdoption(node, newDoc)
			r.mu.Lock()
			def := r.customElementInstances[node]
			nid := r.wrapCache[node]
			wrapper := r.nodeWrappers[nid]
			r.mu.Unlock()
			if def != nil && wrapper != nil {
				callbackValue := def.lifecycleCallbacks["adoptedCallback"]
				if fn, ok := goja.AssertFunction(callbackValue); ok {
					_, err := fn(wrapper, oldDocument, newDocument)
					r.reportLifecycleCallbackError(callbackValue, err)
				}
			}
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

func captureOwnerDocuments(nodes []*dom.Node) map[*dom.Node]*dom.Document {
	documents := make(map[*dom.Node]*dom.Document, len(nodes))
	for _, node := range nodes {
		if node != nil {
			documents[node] = node.Doc
		}
	}
	return documents
}

func captureConnectedState(nodes []*dom.Node) map[*dom.Node]bool {
	connected := make(map[*dom.Node]bool, len(nodes))
	for _, node := range nodes {
		if node != nil {
			connected[node] = node.IsConnected()
		}
	}
	return connected
}

func (r *Runtime) notifyDisconnected(nodes []*dom.Node, previouslyConnected map[*dom.Node]bool) {
	for _, node := range nodes {
		if node != nil && previouslyConnected[node] {
			r.closePopoverSubtree(node)
		}
	}
	batch, owns := r.beginCustomElementReactionBatch()
	touched := make([]*dom.Node, 0, len(nodes))
	var visit func(*dom.Node, bool)
	visit = func(node *dom.Node, rootWasConnected bool) {
		if node == nil {
			return
		}
		if node.Element() {
			if (node.Data == "frame" || node.Data == "iframe") && !node.IsConnected() {
				hadContext := node.BrowsingContextCreated || (r.frameConnectedContexts != nil && r.frameConnectedContexts[node]) || (r.iframeConnectedContexts != nil && r.iframeConnectedContexts[node])
				node.BrowsingContextCreated = false
				if r.frameConnectedContexts != nil {
					delete(r.frameConnectedContexts, node)
				}
				if r.iframeConnectedContexts != nil {
					delete(r.iframeConnectedContexts, node)
				}
				if hadContext {
					r.installWindowFrameProperties()
					if owner := r.runtimeForDocument(node.Doc); owner != nil && owner != r {
						owner.installWindowFrameProperties()
					}
				}
			}
			r.mu.Lock()
			connected := r.customElementConnected[node]
			def := r.customElementInstances[node]
			r.mu.Unlock()
			wasConnected := rootWasConnected || connected
			if wasConnected {
				r.mu.Lock()
				if r.customElementConnected == nil {
					r.customElementConnected = make(map[*dom.Node]bool)
				}
				delete(r.customElementConnected, node)
				r.mu.Unlock()
				if def == nil {
					def = r.customElementDefinitionForNode(node)
				}
				if def != nil && hasLifecycleCallback(def, "disconnectedCallback") {
					disconnectedNode := node
					batch.enqueue(node, func() { r.invokeLifecycleCallback(disconnectedNode, "disconnectedCallback") })
					touched = append(touched, node)
				}
			}
			if node.ShadowRoot != nil {
				for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
					visit(child, rootWasConnected)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child, rootWasConnected)
		}
	}
	for _, node := range nodes {
		if node != nil {
			visit(node, previouslyConnected[node])
		}
	}
	r.finishCustomElementReactionBatch(batch, owns, touched)
	for _, node := range nodes {
		r.refreshFormDisabledStateSubtree(node)
		if node != nil {
			r.refreshFormAssociatedStateSubtree(node)
			if subtreeContainsFormElement(node) {
				r.refreshFormAssociatedStates(node.Doc)
			}
			if node.Data == "legend" {
				r.refreshFormDisabledStates(node.Doc)
			}
		}
	}
}

func (r *Runtime) refreshFormDisabledStates(doc *dom.Document) {
	if doc == nil {
		return
	}
	for _, node := range r.nodeRegistry {
		if node != nil && node.Doc == doc && node.Element() {
			r.refreshFormDisabledState(node)
		}
	}
}

func (r *Runtime) refreshFormDisabledStateSubtree(root *dom.Node) {
	if root == nil {
		return
	}
	var visit func(*dom.Node)
	visit = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Element() {
			r.refreshFormDisabledState(node)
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

func (r *Runtime) notifyAdopted(nodes []*dom.Node, previous map[*dom.Node]*dom.Document) {
	batch, owns := r.beginCustomElementReactionBatch()
	touched := make([]*dom.Node, 0, len(nodes))
	var visit func(*dom.Node, *dom.Document)
	visit = func(node *dom.Node, oldDoc *dom.Document) {
		if node == nil {
			return
		}
		if oldDoc == nil {
			oldDoc = previousOwnerDocument(node, nodes, previous)
		}
		if node.Element() {
			if oldDoc != nil && oldDoc != node.Doc {
				r.updateCustomElementRegistryOnAdoption(node, node.Doc)
			}
			if reaction := r.adoptedReaction(node, oldDoc, node.Doc); reaction != nil {
				batch.enqueue(node, reaction)
				touched = append(touched, node)
			}
			if node.ShadowRoot != nil {
				for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
					visit(child, oldDoc)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child, oldDoc)
		}
	}
	for _, node := range nodes {
		if node != nil {
			visit(node, previous[node])
		}
	}
	r.finishCustomElementReactionBatch(batch, owns, touched)
}

func hasLifecycleCallback(def *customElementDefinition, name string) bool {
	if def == nil {
		return false
	}
	_, ok := goja.AssertFunction(def.lifecycleCallbacks[name])
	return ok
}

func (r *Runtime) customElementInstanceOwner(node *dom.Node) *Runtime {
	if node == nil {
		return nil
	}
	seen := make(map[*Runtime]bool)
	stack := []*Runtime{r.realmRoot(), r}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if current == nil || seen[current] {
			continue
		}
		seen[current] = true
		current.mu.Lock()
		_, found := current.customElementInstances[node]
		current.mu.Unlock()
		if found {
			return current
		}
		for _, child := range current.iframeChildRuntimes {
			stack = append(stack, child)
		}
	}
	return nil
}

func (r *Runtime) wrapAdoptionDocument(doc *dom.Document) goja.Value {
	if doc == nil {
		return goja.Null()
	}
	if owner := r.runtimeForCreationDocument(doc); owner != nil && owner != r {
		if wrapper, ok := owner.wrapNodeLocal(&doc.Node).(*goja.Object); ok {
			return r.importChildValue(owner, wrapper, make(map[*goja.Object]*goja.Object), 0)
		}
	}
	return r.wrapNode(&doc.Node)
}

func (r *Runtime) adoptedReaction(node *dom.Node, oldDoc, newDoc *dom.Document) func() {
	if node == nil || oldDoc == nil || newDoc == nil || oldDoc == newDoc {
		return nil
	}
	r.mu.Lock()
	def := r.customElementInstances[node]
	nid := r.wrapCache[node]
	wrapper := r.nodeWrappers[nid]
	r.mu.Unlock()
	if def == nil || wrapper == nil {
		return nil
	}
	fn, ok := goja.AssertFunction(def.lifecycleCallbacks["adoptedCallback"])
	if !ok {
		return nil
	}
	oldDocument := r.wrapAdoptionDocument(oldDoc)
	newDocument := r.wrapAdoptionDocument(newDoc)
	callbackValue := def.lifecycleCallbacks["adoptedCallback"]
	return func() {
		_, err := fn(wrapper, oldDocument, newDocument)
		r.reportLifecycleCallbackError(callbackValue, err)
	}
}

func (r *Runtime) notifyMovedSubtrees(nodes []*dom.Node, previous map[*dom.Node]*dom.Document) {
	batch, owns := r.beginCustomElementReactionBatch()
	touched := make([]*dom.Node, 0, len(nodes))
	var visit func(*dom.Node, *dom.Document)
	visit = func(node *dom.Node, inheritedOldDoc *dom.Document) {
		if node == nil {
			return
		}
		oldDoc := inheritedOldDoc
		if node.Type == dom.NodeElement {
			if recorded, ok := previous[node]; ok {
				oldDoc = recorded
			}
			if oldDoc == nil {
				oldDoc = previousOwnerDocument(node, nodes, previous)
			}
			if oldDoc != nil && oldDoc != node.Doc {
				r.updateCustomElementRegistryOnAdoption(node, node.Doc)
			}
			r.mu.Lock()
			def := r.customElementInstances[node]
			r.mu.Unlock()
			wasCustomElement := def != nil && r.isCustomElementInstance(node, def)
			if def == nil {
				def = r.customElementDefinitionForNode(node)
			}
			if def != nil && !r.isCustomElementInstance(node, def) && !r.isFailedCustomElement(node) {
				r.upgradeElementInRegistry(node, def, false, false, r.customElementRegistryForNode(node))
			}
			if def != nil && r.isCustomElementInstance(node, def) {
				if wasCustomElement {
					if reaction := r.adoptedReaction(node, oldDoc, node.Doc); reaction != nil {
						batch.enqueue(node, reaction)
						touched = append(touched, node)
					}
				}
				if node.IsConnected() {
					r.mu.Lock()
					if r.customElementConnected == nil {
						r.customElementConnected = make(map[*dom.Node]bool)
					}
					wasConnected := r.customElementConnected[node]
					r.customElementConnected[node] = true
					r.mu.Unlock()
					if !wasConnected && hasLifecycleCallback(def, "connectedCallback") {
						connectedNode := node
						if batch.enqueueConnected(node, func() { r.invokeLifecycleCallback(connectedNode, "connectedCallback") }) {
							touched = append(touched, node)
						}
					}
				}
			}
			if node.ShadowRoot != nil {
				for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
					visit(child, oldDoc)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child, oldDoc)
		}
	}
	for _, node := range nodes {
		visit(node, nil)
	}
	r.finishCustomElementReactionBatch(batch, owns, touched)
}

func previousOwnerDocument(node *dom.Node, roots []*dom.Node, previous map[*dom.Node]*dom.Document) *dom.Document {
	for _, root := range roots {
		if shadowIncludingContains(root, node) {
			return previous[root]
		}
	}
	return nil
}

func shadowIncludingContains(root, target *dom.Node) bool {
	if root == nil || target == nil {
		return false
	}
	if root == target {
		return true
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if shadowIncludingContains(child, target) {
			return true
		}
	}
	if root.ShadowRoot != nil {
		for child := root.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
			if shadowIncludingContains(child, target) {
				return true
			}
		}
	}
	return false
}

func (r *Runtime) invokeConnectedCallback(node *dom.Node) {
	if node == nil {
		return
	}
	r.mu.Lock()
	if r.customElementConnected == nil {
		r.customElementConnected = make(map[*dom.Node]bool)
	}
	if r.customElementConnected[node] {
		r.mu.Unlock()
		return
	}
	r.customElementConnected[node] = true
	r.mu.Unlock()
	r.invokeLifecycleCallback(node, "connectedCallback")
}

func (r *Runtime) invokeDisconnectedCallback(node *dom.Node) {
	if node == nil {
		return
	}
	r.mu.Lock()
	connected := r.customElementConnected[node]
	delete(r.customElementConnected, node)
	r.mu.Unlock()
	if connected {
		r.invokeLifecycleCallback(node, "disconnectedCallback")
	}
}

func (r *Runtime) invokeDisconnectedCallbacks(root *dom.Node) {
	if root == nil {
		return
	}
	r.notifyDisconnected([]*dom.Node{root}, map[*dom.Node]bool{root: true})
}

func (r *Runtime) isInDocument(n *dom.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == dom.NodeDocument {
			return true
		}
	}
	return false
}

func isValidCustomElementName(name string) bool {
	return dom.IsValidCustomElementName(name)
}
