package js

import (
	"strconv"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) setupShadowDOM() {
	if r.nodeProto == nil {
		return
	}
	if r.shadowRootProto == nil {
		proto := r.vm.NewObject()
		_ = proto.SetPrototype(r.documentFragmentProto)
		r.shadowRootProto = proto
		ctor := r.defineConstructor("ShadowRoot", proto)
		if ctor != nil {
			if win, ok := r.vm.Get("window").(*goja.Object); ok {
				_ = win.Set("ShadowRoot", ctor)
			}
		}
	}
	_ = r.shadowRootProto.DefineAccessorProperty("innerHTML", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		host, sr := r.shadowRootFromValue(call.This)
		if host == nil || sr == nil {
			return r.vm.ToValue("")
		}
		queryRoot := &dom.Node{Type: dom.NodeDocumentFragment, Doc: host.Doc, CreationDoc: host.CreationDoc, FirstChild: sr.FirstChild, LastChild: sr.LastChild}
		return r.vm.ToValue(r.serializeChildren(queryRoot))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		host, sr := r.shadowRootFromValue(call.This)
		if host == nil || sr == nil {
			return goja.Undefined()
		}
		html := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			html = call.Arguments[0].String()
		}
		r.setShadowRootInnerHTML(sr, host, html)
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.shadowRootProto.DefineAccessorProperty("customElementRegistry", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		_, root := r.shadowRootFromValue(call.This)
		if root == nil {
			return goja.Null()
		}
		return r.customElementRegistryObject(r.customElementRegistryForShadowRoot(root))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.shadowRootProto.DefineAccessorProperty("delegatesFocus", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		_, root := r.shadowRootFromValue(call.This)
		if root == nil {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(root.DelegatesFocus)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.shadowRootProto.DefineAccessorProperty("ownerDocument", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		host, root := r.shadowRootFromValue(call.This)
		if host == nil || root == nil || host.Doc == nil {
			return goja.Null()
		}
		if host.Doc == r.domDoc {
			return r.wrapNode(&host.Doc.Node)
		}
		return r.wrapDetachedDocument(host.Doc)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.shadowRootProto.DefineAccessorProperty("isConnected", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		host, root := r.shadowRootFromValue(call.This)
		if host == nil || root == nil {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(host.IsConnected())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.shadowRootProto.DefineAccessorProperty("activeElement", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		host, root := r.shadowRootFromValue(call.This)
		if host == nil || root == nil || r.opts.ActiveElement == nil {
			return goja.Null()
		}
		active := r.opts.ActiveElement()
		if active == nil || !active.IsConnected() {
			return goja.Null()
		}
		return r.wrapNode(retargetShadowActiveElement(active, host, root))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.shadowRootProto.DefineAccessorProperty("fullscreenElement", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		host, root := r.shadowRootFromValue(call.This)
		if host == nil || root == nil || r.domDoc == nil || r.domDoc.FullscreenElement == nil {
			return goja.Null()
		}
		return r.wrapNode(retargetShadowActiveElement(r.domDoc.FullscreenElement, host, root))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.shadowRootProto.Set("getRootNode", func(call goja.FunctionCall) goja.Value {
		host, sr := r.shadowRootFromValue(call.This)
		if host == nil || sr == nil {
			return goja.Null()
		}
		composed := false
		if len(call.Arguments) > 0 {
			if obj, ok := call.Arguments[0].(*goja.Object); ok {
				if v := obj.Get("composed"); v != nil {
					composed = v.ToBoolean()
				}
			}
		}
		if !composed {
			return call.This
		}
		return r.wrapNode(r.getRootNode(host, true))
	})
	_ = r.shadowRootProto.Set("getElementById", func(call goja.FunctionCall) goja.Value {
		rootNode, root := r.shadowRootFromValue(call.This)
		if rootNode == nil || root == nil || len(call.Arguments) == 0 {
			return goja.Null()
		}
		wanted := call.Arguments[0].String()
		if wanted == "" {
			return goja.Null()
		}
		var found *dom.Node
		for child := root.FirstChild; child != nil && found == nil; child = child.NextSibling {
			child.Walk(func(node *dom.Node) bool {
				if node.Element() && node.GetAttribute("id") == wanted {
					found = node
					return false
				}
				return true
			})
		}
		if found == nil {
			return goja.Null()
		}
		return r.wrapNode(found)
	})
	_ = r.shadowRootProto.Set("appendChild", func(call goja.FunctionCall) goja.Value {
		_, sr := r.shadowRootFromValue(call.This)
		if sr == nil || len(call.Arguments) == 0 {
			return goja.Undefined()
		}
		child := r.getNode(call.Arguments[0])
		if child == nil {
			return goja.Undefined()
		}
		nodes := insertCharge(child)
		oldDocuments := captureOwnerDocuments(nodes)
		wasConnected := captureConnectedState(nodes)
		r.markSlotRootDirty(sr)
		for _, node := range nodes {
			sr.AppendChild(node)
		}
		r.markRadioGroupsDirtyForNodes(nodes)
		r.notifyMutation()
		r.notifyDisconnected(nodes, wasConnected)
		r.notifyAdopted(nodes, oldDocuments)
		r.activateDOMInsertedSubtrees(nodes)
		return call.Arguments[0]
	})
	_ = r.shadowRootProto.Set("insertBefore", func(call goja.FunctionCall) goja.Value {
		_, sr := r.shadowRootFromValue(call.This)
		if sr == nil || len(call.Arguments) < 1 {
			return goja.Undefined()
		}
		if len(call.Arguments) < 2 {
			panic(r.vm.NewTypeError("Failed to execute 'insertBefore' on 'Node': 2 arguments required"))
		}
		child := r.getNode(call.Arguments[0])
		if child == nil {
			panic(r.vm.NewTypeError("Failed to execute 'insertBefore' on 'Node': parameter 1 is not of type 'Node'"))
		}
		var ref *dom.Node
		if !goja.IsNull(call.Arguments[1]) && !goja.IsUndefined(call.Arguments[1]) {
			ref = r.getNode(call.Arguments[1])
			if ref == nil || !shadowRootContains(sr, ref) {
				panic(r.domError("NotFoundError", "The reference node is not a child of this shadow root"))
			}
		}
		nodes := insertCharge(child)
		oldDocuments := captureOwnerDocuments(nodes)
		wasConnected := captureConnectedState(nodes)
		r.markSlotRootDirty(sr)
		for _, node := range nodes {
			sr.InsertBefore(node, ref)
		}
		r.markRadioGroupsDirtyForNodes(nodes)
		r.notifyMutation()
		r.notifyDisconnected(nodes, wasConnected)
		r.notifyAdopted(nodes, oldDocuments)
		r.activateDOMInsertedSubtrees(nodes)
		return call.Arguments[0]
	})
	_ = r.shadowRootProto.Set("insertBefore", func(call goja.FunctionCall) goja.Value {
		host, sr := r.shadowRootFromValue(call.This)
		if host == nil || sr == nil {
			return goja.Undefined()
		}
		if len(call.Arguments) < 2 {
			panic(r.vm.NewTypeError("Failed to execute 'insertBefore' on 'Node': 2 arguments required"))
		}
		newChild := r.getNode(call.Argument(0))
		if newChild == nil {
			panic(r.vm.NewTypeError("Failed to execute 'insertBefore' on 'Node': parameter 1 is not of type 'Node'"))
		}
		var ref *dom.Node
		if !goja.IsNull(call.Argument(1)) && !goja.IsUndefined(call.Argument(1)) {
			ref = r.getNode(call.Argument(1))
			if ref == nil {
				panic(r.vm.NewTypeError("Failed to execute 'insertBefore' on 'Node': parameter 2 is not of type 'Node'"))
			}
			inRoot := false
			for c := sr.FirstChild; c != nil; c = c.NextSibling {
				if c == ref {
					inRoot = true
					break
				}
			}
			if !inRoot {
				panic(r.domError("NotFoundError", "Failed to execute 'insertBefore' on 'Node': The reference node is not a child of this node."))
			}
		}
		inserted := insertCharge(newChild)
		r.requireNoAncestorInsertion(host, inserted)
		for _, node := range inserted {
			switch node.Type {
			case dom.NodeDocumentFragment, dom.NodeDoctype, dom.NodeElement, dom.NodeText, dom.NodeCDATASection, dom.NodeProcessingInstruction, dom.NodeComment:
			default:
				panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
			}
		}
		oldDocuments := captureOwnerDocuments(inserted)
		wasConnected := captureConnectedState(inserted)
		r.markSlotRootDirty(sr)
		r.admitInsert("insertBefore", host, inserted, func() {
			for _, node := range inserted {
				sr.InsertBefore(node, ref)
			}
		})
		r.markRadioGroupsDirtyForNodes(inserted)
		r.notifyMutation()
		r.notifyDisconnected(inserted, wasConnected)
		r.notifyAdopted(inserted, oldDocuments)
		r.activateDOMInsertedSubtrees(inserted)
		return call.Arguments[0]
	})
	_ = r.shadowRootProto.Set("removeChild", func(call goja.FunctionCall) goja.Value {
		host, sr := r.shadowRootFromValue(call.This)
		child := r.getNode(call.Argument(0))
		if host == nil || sr == nil || child == nil || child.Parent != host || !shadowRootContains(sr, child) {
			panic(r.domError("NotFoundError", "The node is not a child of this shadow root"))
		}
		wasConnected := child.IsConnected()
		r.preserveCustomElementRegistryForDetachedNode(child)
		r.markSlotRootDirty(sr)
		unlinkShadowRootChild(sr, child)
		r.markRadioGroupsDirtyForNodes([]*dom.Node{child})
		if wasConnected {
			r.invokeDisconnectedCallbacks(child)
		}
		r.notifyMutation()
		return r.wrapNode(child)
	})
	_ = r.shadowRootProto.Set("append", func(call goja.FunctionCall) goja.Value {
		_, sr := r.shadowRootFromValue(call.This)
		if sr == nil {
			return goja.Undefined()
		}
		var inserted []*dom.Node
		for _, arg := range call.Arguments {
			if child := r.getNode(arg); child != nil {
				inserted = append(inserted, insertCharge(child)...)
			} else if host, _ := r.shadowRootFromValue(call.This); host != nil && host.Doc != nil {
				inserted = append(inserted, host.Doc.NewText(arg.String()))
			}
		}
		oldDocuments := captureOwnerDocuments(inserted)
		wasConnected := captureConnectedState(inserted)
		r.markSlotRootDirty(sr)
		for _, child := range inserted {
			sr.AppendChild(child)
		}
		r.markRadioGroupsDirtyForNodes(inserted)
		r.notifyMutation()
		r.notifyDisconnected(inserted, wasConnected)
		r.notifyAdopted(inserted, oldDocuments)
		r.activateDOMInsertedSubtrees(inserted)
		return goja.Undefined()
	})

	_ = r.nodeProto.Set("attachShadow", func(call goja.FunctionCall) goja.Value {
		return r.jsAttachShadow(call)
	})

	_ = r.vm.Set("__nodeProto__", r.nodeProto)
	_, _ = r.vm.RunString(`
		Object.defineProperty(__nodeProto__, 'shadowRoot', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return null;
				return document.__getShadowRoot__(nid);
			},
			configurable: true,
			enumerable: true
		});
	`)
	_ = r.vm.Set("__nodeProto__", nil)

	if doc := r.vm.Get("document"); doc != nil {
		if docObj, ok := doc.(*goja.Object); ok {
			_ = docObj.Set("__getShadowRoot__", func(call goja.FunctionCall) goja.Value {
				return r.jsGetShadowRoot(call)
			})
		}
	}
	r.installShadowRootTreeMethods()
}

func isValidShadowHost(node *dom.Node) bool {
	if node == nil || !node.Element() || node.Namespace != dom.NSHTML {
		return false
	}
	switch node.Data {
	case "article", "aside", "blockquote", "body", "div", "footer",
		"h1", "h2", "h3", "h4", "h5", "h6", "header", "main", "nav", "p",
		"section", "span":
		return true
	}
	return dom.IsValidCustomElementName(node.Data)
}

func (r *Runtime) jsAttachShadow(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil {
		return goja.Null()
	}
	if owner := r.runtimeForCreationDocument(node.Doc); owner != nil && owner != r {
		importedThis := owner.importParentValue(r, call.This)
		importedArgs := make([]goja.Value, len(call.Arguments))
		for i, argument := range call.Arguments {
			importedArgs[i] = owner.importParentValue(r, argument)
		}
		result := owner.jsAttachShadow(goja.FunctionCall{This: importedThis, Arguments: importedArgs})
		return r.importChildValue(owner, result, make(map[*goja.Object]*goja.Object), 0)
	}

	if !isValidShadowHost(node) {
		panic(r.domError("NotSupportedError", "Element does not support shadow roots"))
	}

	if node.ShadowRoot != nil {
		panic(r.domError("NotSupportedError", "Shadow root already exists"))
	}

	var opts *goja.Object
	if len(call.Arguments) >= 1 {
		if value := call.Arguments[0]; !goja.IsUndefined(value) && !goja.IsNull(value) {
			obj, ok := value.(*goja.Object)
			if !ok {
				panic(r.vm.NewTypeError("The options argument is not an object"))
			}
			opts = obj
		}
	}
	if opts == nil {
		panic(r.vm.NewTypeError("attachShadow requires an options argument"))
	}

	mode := ""
	slotAssignment := "named"
	clonable, delegatesFocus := false, false
	var registry *CustomElementRegistry
	registrySpecified := false
	{
		modeValue := opts.Get("mode")
		if modeValue == nil || goja.IsUndefined(modeValue) || goja.IsNull(modeValue) {
			panic(r.vm.NewTypeError("attachShadow requires a mode"))
		}
		mode = modeValue.String()
		if mode != "open" && mode != "closed" {
			panic(r.vm.NewTypeError(`attachShadow mode must be "open" or "closed"`))
		}
		if value := opts.Get("slotAssignment"); value != nil && !goja.IsUndefined(value) {
			slotAssignment = value.String()
			if slotAssignment != "named" && slotAssignment != "manual" {
				panic(r.vm.NewTypeError(`slotAssignment must be "named" or "manual"`))
			}
		}
		if value := opts.Get("clonable"); value != nil && !goja.IsUndefined(value) {
			clonable = value.ToBoolean()
		}
		if value := opts.Get("delegatesFocus"); value != nil && !goja.IsUndefined(value) {
			delegatesFocus = value.ToBoolean()
		}
		registryValue := opts.Get("customElementRegistry")
		if registryValue != nil && !goja.IsUndefined(registryValue) {
			registrySpecified = true
			if !goja.IsNull(registryValue) {
				registryObject, ok := registryValue.(*goja.Object)
				if !ok || r.customElementRegistryObjects[registryObject] == nil {
					panic(r.vm.NewTypeError("The customElementRegistry option is not a CustomElementRegistry"))
				}
				registry = r.customElementRegistryObjects[registryObject]
			}
		}
	}

	sr := &dom.ShadowRoot{
		Host:                      node,
		Mode:                      mode,
		DelegatesFocus:            delegatesFocus,
		SlotAssignment:            slotAssignment,
		Clonable:                  clonable,
		CustomElementRegistryNull: registrySpecified && registry == nil,
	}
	if registrySpecified {
		if r.customElementShadowRegistries == nil {
			r.customElementShadowRegistries = make(map[*dom.ShadowRoot]*CustomElementRegistry)
		}
		r.customElementShadowRegistries[sr] = registry
	}
	r.associateScopedRegistryWithDocument(registry, node.Doc)
	node.ShadowRoot = sr
	r.registerSlotRoot(sr)

	srObj := r.vm.NewObject()
	_ = srObj.SetPrototype(r.shadowRootProto)
	_ = srObj.Set("host", call.This)
	_ = srObj.Set("mode", mode)

	r.registerShadowRootInstance(srObj, node)

	r.mu.Lock()
	nodeID := r.wrapCache[node]
	if nodeID > 0 {
		r.shadowRoots[nodeID] = srObj
	}
	for _, constructing := range r.customConstructionNodes {
		if constructing == node {
			if r.customElementShadowRootsDuringConstruction == nil {
				r.customElementShadowRootsDuringConstruction = make(map[*dom.Node]goja.Value)
			}
			r.customElementShadowRootsDuringConstruction[node] = srObj
			if state := r.elementInternals[node]; state != nil {
				state.shadowRoot = srObj
			}
			break
		}
	}
	r.mu.Unlock()

	return srObj
}

func (r *Runtime) jsGetShadowRoot(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 1 {
		return goja.Null()
	}
	nodeID := int(call.Arguments[0].ToInteger())
	allowClosed := len(call.Arguments) > 1 && call.Argument(1).ToBoolean()

	r.mu.Lock()
	defer r.mu.Unlock()

	if node, ok := r.nodeRegistry[nodeID]; ok && node.ShadowRoot != nil && node.ShadowRoot.Mode == "closed" && !allowClosed {
		return goja.Null()
	}
	if srObj, ok := r.shadowRoots[nodeID]; ok {
		return srObj
	}

	if node, ok := r.nodeRegistry[nodeID]; ok && node.ShadowRoot != nil {
		if node.ShadowRoot.Mode == "closed" && !allowClosed {
			return goja.Null()
		}
		srObj := r.vm.NewObject()
		_ = srObj.SetPrototype(r.shadowRootProto)
		_ = srObj.Set("mode", node.ShadowRoot.Mode)
		if hostVal := r.wrapNode(node); hostVal != nil {
			_ = srObj.Set("host", hostVal)
		}
		sr := node.ShadowRoot
		r.registerSlotRoot(sr)
		r.registerShadowRootInstance(srObj, node)
		r.shadowRoots[nodeID] = srObj
		return srObj
	}

	return goja.Null()
}

func shadowRootContains(sr *dom.ShadowRoot, target *dom.Node) bool {
	var contains func(*dom.Node) bool
	contains = func(node *dom.Node) bool {
		for child := node; child != nil; child = child.NextSibling {
			if child == target {
				return true
			}
			if contains(child.FirstChild) {
				return true
			}
		}
		return false
	}
	return sr != nil && contains(sr.FirstChild)
}

func shadowRootContainsDeep(sr *dom.ShadowRoot, target *dom.Node) bool {
	var contains func(*dom.Node) bool
	contains = func(node *dom.Node) bool {
		for child := node; child != nil; child = child.NextSibling {
			if child == target {
				return true
			}
			if child.ShadowRoot != nil && contains(child.ShadowRoot.FirstChild) {
				return true
			}
			if contains(child.FirstChild) {
				return true
			}
		}
		return false
	}
	return sr != nil && contains(sr.FirstChild)
}

func retargetDocumentActiveElement(active *dom.Node) *dom.Node {
	current := active
	for active != nil && active.Doc != nil {
		host := shadowHostContaining(active.Doc.Node.FirstChild, current)
		if host == nil || host == current {
			break
		}
		current = host
	}
	return current
}

func shadowHostContaining(nodes, target *dom.Node) *dom.Node {
	for node := nodes; node != nil; node = node.NextSibling {
		if node.ShadowRoot != nil && shadowRootContainsDeep(node.ShadowRoot, target) {
			if nested := shadowHostContaining(node.ShadowRoot.FirstChild, target); nested != nil {
				return nested
			}
			return node
		}
		if nested := shadowHostContaining(node.FirstChild, target); nested != nil {
			return nested
		}
	}
	return nil
}

func (r *Runtime) shadowRootContainingNode(target *dom.Node) *dom.ShadowRoot {
	if r == nil || target == nil {
		return nil
	}
	for current := target; current != nil; current = current.Parent {
		if current.ShadowRoot != nil && shadowRootContains(current.ShadowRoot, target) {
			return current.ShadowRoot
		}
	}
	if r.domDoc == nil {
		return nil
	}
	var find func(*dom.Node) *dom.ShadowRoot
	find = func(node *dom.Node) *dom.ShadowRoot {
		for current := node; current != nil; current = current.NextSibling {
			if current.ShadowRoot != nil {
				if nested := find(current.ShadowRoot.FirstChild); nested != nil {
					return nested
				}
				if shadowRootContains(current.ShadowRoot, target) {
					return current.ShadowRoot
				}
			}
			if nested := find(current.FirstChild); nested != nil {
				return nested
			}
		}
		return nil
	}
	return find(r.domDoc.Node.FirstChild)
}

func (r *Runtime) shadowRootObjectFor(sr *dom.ShadowRoot) *goja.Object {
	if r == nil || sr == nil || sr.Host == nil {
		return nil
	}
	nodeID, ok := r.wrapCache[sr.Host]
	if !ok {
		return nil
	}
	return r.shadowRoots[nodeID]
}

func (r *Runtime) fireShadowRootEvent(sr *dom.ShadowRoot, ev *dom.Event) {
	if ev == nil || !ev.Bubbles() {
		return
	}
	r.fireShadowRootEventPhase(sr, ev, false, dom.BubblingPhase)
}

func (r *Runtime) fireShadowRootEventPhase(sr *dom.ShadowRoot, ev *dom.Event, capture bool, phase dom.EventPhase) {
	if r == nil || sr == nil || sr.Host == nil || ev == nil {
		return
	}
	root := r.shadowRootObjectFor(sr)
	if root == nil {
		return
	}
	listeners := append([]*genericEventListener(nil), r.genericEventTargets[root]...)
	event := r.wrapEvent(ev).(*goja.Object)
	_ = event.Set("currentTarget", root)
	_ = event.Set("eventPhase", int(phase))
	for _, listener := range listeners {
		if listener.typ != ev.Type || listener.capture != capture || !r.genericListenerPresent(root, listener) {
			continue
		}
		if listener.once {
			r.removeGenericListener(root, listener)
		}
		ev.SetInPassiveListener(listener.passive)
		_ = event.Set("__passiveListener", listener.passive)
		r.withCurrentEvent(goja.Undefined(), func() {
			if listener.fn != nil {
				_, _ = listener.fn(root, event)
			} else if object, ok := listener.value.(*goja.Object); ok {
				if fn, ok := goja.AssertFunction(object.Get("handleEvent")); ok {
					_, _ = fn(listener.value, event)
				}
			}
		})
		ev.SetInPassiveListener(false)
		_ = event.Set("__passiveListener", false)
		if ev.PropagationStopped() {
			break
		}
	}
}

func retargetShadowActiveElement(active, host *dom.Node, root *dom.ShadowRoot) *dom.Node {
	if active == nil || host == nil || root == nil || !shadowRootContainsDeep(root, active) {
		return nil
	}
	current := active
	for parent := currentParent(current); parent != nil && parent != host; parent = currentParent(parent) {
		if parent.ShadowRoot != nil && shadowRootContainsDeep(parent.ShadowRoot, current) {
			current = parent
		}
	}
	return current
}

func currentParent(node *dom.Node) *dom.Node {
	if node == nil {
		return nil
	}
	return node.Parent
}

func nodeFirstChild(node *dom.Node, sr *dom.ShadowRoot) *dom.Node {
	if sr != nil {
		return sr.FirstChild
	}
	if node == nil {
		return nil
	}
	return node.FirstChild
}

func (r *Runtime) shadowRootFromValue(value goja.Value) (*dom.Node, *dom.ShadowRoot) {
	obj, ok := value.(*goja.Object)
	if !ok {
		return nil, nil
	}
	if idValue := obj.Get("__shadowHostNid__"); idValue != nil && !goja.IsUndefined(idValue) {
		id := int(idValue.ToInteger())
		r.mu.Lock()
		host := r.nodeRegistry[id]
		registered := r.shadowRoots[id] == obj
		r.mu.Unlock()
		if registered && host != nil && host.ShadowRoot != nil {
			return host, host.ShadowRoot
		}
	}
	r.mu.Lock()
	for id, wrapper := range r.shadowRoots {
		if wrapper == obj {
			host := r.nodeRegistry[id]
			r.mu.Unlock()
			if host != nil {
				return host, host.ShadowRoot
			}
			break
		}
	}
	r.mu.Unlock()
	if hostValue := obj.Get("host"); hostValue != nil && !goja.IsUndefined(hostValue) && !goja.IsNull(hostValue) {
		if host := r.getNode(hostValue); host != nil && host.ShadowRoot != nil {
			return host, host.ShadowRoot
		}
	}
	return nil, nil
}

func unlinkShadowRootChild(sr *dom.ShadowRoot, child *dom.Node) {
	sr.RemoveChild(child)
}

func (r *Runtime) registerShadowRootInstance(root *goja.Object, host *dom.Node) {
	if r.genericEventTargets == nil {
		r.genericEventTargets = make(map[*goja.Object][]*genericEventListener)
	}
	if nodeID, ok := r.wrapCache[host]; ok {
		_ = root.Set("__shadowHostNid__", nodeID)
	}
}

func (r *Runtime) installShadowRootTreeMethods() {
	proto := r.shadowRootProto
	if proto == nil {
		return
	}
	_ = proto.DefineAccessorProperty("onslotchange", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		root, ok := call.This.(*goja.Object)
		if !ok || root == nil {
			return goja.Null()
		}
		for _, listener := range r.genericEventTargets[root] {
			if listener.typ == "slotchange" && listener.value != nil {
				return listener.value
			}
		}
		return goja.Null()
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		root, ok := call.This.(*goja.Object)
		if !ok || root == nil {
			return goja.Undefined()
		}
		var stale []*genericEventListener
		for _, listener := range r.genericEventTargets[root] {
			if listener.typ == "slotchange" {
				stale = append(stale, listener)
			}
		}
		for _, listener := range stale {
			r.removeGenericListener(root, listener)
		}
		value := call.Argument(0)
		if goja.IsNull(value) || goja.IsUndefined(value) {
			return goja.Undefined()
		}
		fn, callable := goja.AssertFunction(value)
		if !callable {
			return goja.Undefined()
		}
		slotChangeListener := &genericEventListener{typ: "slotchange", value: value, fn: fn, realm: r}
		if r.genericEventTargets == nil {
			r.genericEventTargets = make(map[*goja.Object][]*genericEventListener)
		}
		r.genericEventTargets[root] = append(r.genericEventTargets[root], slotChangeListener)
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		r.addGenericEventListener(call)
		return goja.Undefined()
	})
	_ = proto.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		r.jsRemoveGenericEventListener(call)
		return goja.Undefined()
	})
	_ = proto.Set("dispatchEvent", func(call goja.FunctionCall) goja.Value {
		return r.dispatchGenericEvent(call)
	})
	adoptedGetter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		_, sr := r.shadowRootFromValue(call.This)
		if sr == nil {
			return r.vm.NewArray()
		}
		values := r.adoptedStyleSheets[sr]
		arrayValues := make([]interface{}, len(values))
		for i, value := range values {
			arrayValues[i] = value
		}
		array := r.vm.NewArray(arrayValues...)
		_ = array.Set("push", func(call goja.FunctionCall) goja.Value {
			if r.adoptedStyleSheets == nil {
				r.adoptedStyleSheets = make(map[*dom.ShadowRoot][]goja.Value)
			}
			values := append([]goja.Value(nil), r.adoptedStyleSheets[sr]...)
			for _, value := range call.Arguments {
				if _, ok := value.(*goja.Object); !ok {
					panic(r.vm.NewTypeError("adoptedStyleSheets entries must be CSSStyleSheet objects"))
				}
				values = append(values, value)
			}
			r.adoptedStyleSheets[sr] = values
			sr.AdoptedStyleSheetTexts = sr.AdoptedStyleSheetTexts[:0]
			for _, value := range values {
				if object, ok := value.(*goja.Object); ok {
					if text := object.Get("__constructedCSS"); text != nil && !goja.IsUndefined(text) {
						sr.AdoptedStyleSheetTexts = append(sr.AdoptedStyleSheetTexts, text.String())
					}
				}
			}
			if sr.Host != nil && sr.Host.Doc != nil {
				sr.Host.Doc.FullStyleDirty = true
			}
			r.notifyMutation()
			return r.vm.ToValue(len(values))
		})
		return array
	})
	adoptedSetter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		_, sr := r.shadowRootFromValue(call.This)
		if sr == nil {
			return goja.Undefined()
		}
		var values []goja.Value
		if len(call.Arguments) > 0 && !goja.IsNull(call.Arguments[0]) && !goja.IsUndefined(call.Arguments[0]) {
			array, ok := call.Arguments[0].(*goja.Object)
			if !ok {
				panic(r.vm.NewTypeError("adoptedStyleSheets must be a sequence"))
			}
			length := array.Get("length").ToInteger()
			for i := int64(0); i < length; i++ {
				values = append(values, array.Get(strconv.FormatInt(i, 10)))
			}
		}
		if r.adoptedStyleSheets == nil {
			r.adoptedStyleSheets = make(map[*dom.ShadowRoot][]goja.Value)
		}
		r.adoptedStyleSheets[sr] = values
		sr.AdoptedStyleSheetTexts = sr.AdoptedStyleSheetTexts[:0]
		for _, value := range values {
			if object, ok := value.(*goja.Object); ok {
				if text := object.Get("__constructedCSS"); text != nil && !goja.IsUndefined(text) {
					sr.AdoptedStyleSheetTexts = append(sr.AdoptedStyleSheetTexts, text.String())
				}
			}
		}
		if sr.Host != nil && sr.Host.Doc != nil {
			sr.Host.Doc.FullStyleDirty = true
		}
		r.notifyMutation()
		return goja.Undefined()
	})
	_ = proto.DefineAccessorProperty("adoptedStyleSheets", adoptedGetter, adoptedSetter, goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("firstChild", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		_, sr := r.shadowRootFromValue(call.This)
		if sr == nil {
			return goja.Null()
		}
		return r.wrapNode(sr.FirstChild)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("lastChild", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		_, sr := r.shadowRootFromValue(call.This)
		if sr == nil {
			return goja.Null()
		}
		return r.wrapNode(sr.LastChild)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("firstElementChild", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		_, sr := r.shadowRootFromValue(call.This)
		if sr == nil {
			return goja.Null()
		}
		for child := sr.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() {
				return r.wrapNode(child)
			}
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("lastElementChild", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		_, sr := r.shadowRootFromValue(call.This)
		if sr == nil {
			return goja.Null()
		}
		for child := sr.LastChild; child != nil; child = child.PrevSibling {
			if child.Element() {
				return r.wrapNode(child)
			}
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	queryRoot := func(host *dom.Node, sr *dom.ShadowRoot) *dom.Node {
		return &dom.Node{Type: dom.NodeDocumentFragment, Doc: host.Doc, FirstChild: sr.FirstChild, LastChild: sr.LastChild}
	}
	_ = proto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		host, sr := r.shadowRootFromValue(call.This)
		if host == nil || sr == nil {
			return goja.Null()
		}
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("querySelector requires a selector"))
		}
		n := queryRoot(host, sr)
		p := r.selectorPlanFor(jsValueWTF8(call.Arguments[0]))
		if p.syntaxErr != "" {
			r.throwSelectorSyntaxError("querySelector", n, p)
		}
		if match := r.querySelectorPlan(n, p); match != nil {
			return r.wrapNode(match)
		}
		return goja.Null()
	})
	_ = proto.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
		host, sr := r.shadowRootFromValue(call.This)
		if host == nil || sr == nil {
			return newJSArray(r.vm, nil)
		}
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("querySelectorAll requires a selector"))
		}
		n := queryRoot(host, sr)
		p := r.selectorPlanFor(jsValueWTF8(call.Arguments[0]))
		if p.syntaxErr != "" {
			r.throwSelectorSyntaxError("querySelectorAll", n, p)
		}
		matches := r.querySelectorAllPlan(n, p)
		values := make([]goja.Value, len(matches))
		for i, match := range matches {
			values[i] = r.wrapNode(match)
		}
		return newJSArray(r.vm, values)
	})
	_ = proto.Set("setHTMLUnsafe", func(call goja.FunctionCall) goja.Value {
		host, sr := r.shadowRootFromValue(call.This)
		if host == nil || sr == nil {
			return goja.Undefined()
		}
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'setHTMLUnsafe' on 'ShadowRoot': 1 argument required"))
		}
		r.setShadowRootInnerHTML(sr, host, call.Arguments[0].String())
		return goja.Undefined()
	})
}

func (r *Runtime) setShadowRootInnerHTML(sr *dom.ShadowRoot, host *dom.Node, html string) {
	parsed, err := dom.ParseFragmentBounded(host, html, dom.ParseLimits{Nodes: 1024, Depth: 32, Attributes: 256, AttributeBytes: 4096})
	if err != nil {
		panic(r.vm.NewTypeError("ShadowRoot.innerHTML could not be parsed"))
	}
	var newChildren []*dom.Node
	for c := parsed.FirstChild; c != nil; c = c.NextSibling {
		newChildren = append(newChildren, c)
	}
	var old []*dom.Node
	for c := sr.FirstChild; c != nil; c = c.NextSibling {
		old = append(old, c)
	}
	wasConnected := captureConnectedState(old)
	wasLive := r.nodeIsLive(host)
	registry := r.customElementRegistryForShadowRoot(sr)
	r.associateScopedRegistryWithDocument(registry, host.Doc)
	for _, child := range newChildren {
		r.associateParsedSubtreeWithRegistry(child, registry, true)
	}
	r.markSlotRootDirty(sr)
	r.admitInsert("innerHTML", host, newChildren, func() {
		for _, c := range old {
			sr.RemoveChild(c)
		}
		for _, c := range newChildren {
			parsed.RemoveChild(c)
			sr.AppendChild(c)
		}
	})
	if wasLive {
		r.releaseNodes(old)
	}
	r.markRadioGroupsDirtyForNodes(append(old, newChildren...))
	r.notifyDisconnected(old, wasConnected)
	for _, c := range newChildren {
		r.activateInsertedSubtree(c)
	}
	r.notifyMutation()
}

func toString(v interface{}) string {
	switch val := v.(type) {
	case string:
		return val
	default:
		return ""
	}
}
