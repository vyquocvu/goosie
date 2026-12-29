package js

import (
	"fmt"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) jsInsertAdjacentHTML(call goja.FunctionCall) goja.Value {
	thisObj := call.This.ToObject(r.vm)
	nidVal := thisObj.Get("__nid__")
	if nidVal == nil || goja.IsUndefined(nidVal) {
		return goja.Undefined()
	}
	nid := int(nidVal.ToInteger())
	node := r.nodeRegistry[nid]
	if node == nil {
		return goja.Undefined()
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'insertAdjacentHTML': 2 arguments required"))
	}
	position := strings.ToLower(call.Arguments[0].String())
	switch position {
	case "beforebegin", "afterbegin", "beforeend", "afterend":
	default:
		panic(r.domError("SyntaxError", "The position provided is not a valid position."))
	}
	if (position == "beforebegin" || position == "afterend") &&
		(node.Parent == nil || node.Parent.Type == dom.NodeDocument) {
		panic(r.domError("NoModificationAllowedError", "The element has no modifiable parent."))
	}
	html := call.Arguments[1].String()
	if html == "" {
		return goja.Undefined()
	}

	parseContext := node
	if position == "beforebegin" || position == "afterend" {
		parseContext = node.Parent
	}
	if parseContext != nil && parseContext.Element() && parseContext.Namespace == dom.NSHTML && parseContext.Data == "html" {
		htmlRootContext := *parseContext
		htmlRootContext.Data = "body"
		parseContext = &htmlRootContext
	}
	limits := dom.ParseLimits{
		Nodes: 1024, Depth: 32, Attributes: 256, AttributeBytes: 4096,
	}
	var parsed *dom.Node
	var err error
	if parseContext != nil && parseContext.Doc != nil && parseContext.Doc.IsXML {
		parsed, err = ParseXMLFragmentBounded(parseContext, html, limits)
	} else {
		parsed, err = dom.ParseFragmentBounded(parseContext, html, limits)
	}
	if err != nil {
		if parseContext != nil && parseContext.Doc != nil && parseContext.Doc.IsXML {
			panic(r.domError("SyntaxError", "The XML fragment could not be parsed"))
		}
		return goja.Undefined()
	}
	markParsedScriptsStarted(parsed)

	var children []*dom.Node
	for c := parsed.FirstChild; c != nil; c = c.NextSibling {
		children = append(children, c)
	}

	var parent *dom.Node
	var insertChild func(child *dom.Node)
	switch position {
	case "beforebegin":
		if node.Parent == nil {
			return goja.Undefined()
		}
		parent = node.Parent
		insertChild = func(c *dom.Node) { parent.InsertBefore(c, node) }
	case "afterbegin":
		parent = node
		if node.IsHTMLTemplate() {
			parent = node.TemplateContent()
		}
		ref := node.FirstChild
		if node.IsHTMLTemplate() {
			ref = parent.FirstChild
		}
		insertChild = func(c *dom.Node) { parent.InsertBefore(c, ref) }
	case "beforeend":
		parent = node
		if node.IsHTMLTemplate() {
			parent = node.TemplateContent()
		}
		insertChild = func(c *dom.Node) { parent.AppendChild(c) }
	case "afterend":
		if node.Parent == nil {
			return goja.Undefined()
		}
		parent = node.Parent
		ref := node.NextSibling
		insertChild = func(c *dom.Node) { parent.InsertBefore(c, ref) }
	}

	if insertChild != nil {
		oldDocuments := captureOwnerDocuments(children)
		wasConnected := captureConnectedState(children)
		r.admitInsert("insertAdjacentHTML", parent, children, func() {
			for _, c := range children {
				parsed.RemoveChild(c)
				insertChild(c)
			}
		})
		r.notifyDisconnected(children, wasConnected)
		r.notifyAdopted(children, oldDocuments)
		registryContext := node
		shadowRegistryContext := (*dom.ShadowRoot)(nil)
		if position == "beforebegin" || position == "afterend" {
			registryContext = parent
			if parent != nil && parent.ShadowRoot != nil && shadowRootContains(parent.ShadowRoot, node) {
				shadowRegistryContext = parent.ShadowRoot
			}
		}
		parseRegistry := (*CustomElementRegistry)(nil)
		preserveNullRegistry := true
		if shadowRegistryContext != nil {
			parseRegistry = r.customElementRegistryForShadowRoot(shadowRegistryContext)
			r.associateScopedRegistryWithDocument(parseRegistry, parent.Doc)
		} else if registryContext != nil && registryContext.IsHTMLTemplate() {
			preserveNullRegistry = false
		} else if registryContext != nil {
			parseRegistry = r.customElementRegistryForNode(registryContext)
			r.associateScopedRegistryWithDocument(parseRegistry, registryContext.Doc)
		}
		for _, child := range children {
			r.associateParsedSubtreeWithRegistry(child, parseRegistry, preserveNullRegistry)
		}
		for _, child := range children {
			r.activateInsertedSubtree(child)
		}
	}
	r.markRadioGroupsDirtyForNodes(children)
	r.notifyMutation()
	return goja.Undefined()
}

func (r *Runtime) jsInsertAdjacentElement(call goja.FunctionCall) goja.Value {
	target := r.getNode(call.This)
	if target == nil || !target.Element() {
		return goja.Null()
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'insertAdjacentElement': 2 arguments required"))
	}
	if call.Argument(0).String() == "" {
		panic(r.domError("SyntaxError", "The position provided is not a valid position."))
	}
	position := strings.ToLower(call.Argument(0).String())
	if position != "beforebegin" && position != "afterbegin" && position != "beforeend" && position != "afterend" {
		panic(r.domError("SyntaxError", "The position provided is not a valid position."))
	}
	element := r.getNode(call.Argument(1))
	if element == nil || !element.Element() {
		panic(r.vm.NewTypeError("The second argument must be an Element"))
	}
	var parent, reference *dom.Node
	switch position {
	case "beforebegin":
		parent = target.Parent
		reference = target
	case "afterbegin":
		parent = target
		reference = target.FirstChild
	case "beforeend":
		parent = target
	case "afterend":
		parent = target.Parent
		reference = target.NextSibling
	}
	if parent == nil {
		return goja.Null()
	}
	r.jsInsertBefore(goja.FunctionCall{
		This: r.wrapNode(parent),
		Arguments: []goja.Value{
			call.Argument(1),
			func() goja.Value {
				if reference == nil {
					return goja.Null()
				}
				return r.wrapNode(reference)
			}(),
		},
	})
	return call.Argument(1)
}

func (r *Runtime) jsInsertAdjacentText(call goja.FunctionCall) goja.Value {
	target := r.getNode(call.This)
	if target == nil || !target.Element() {
		return goja.Undefined()
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'insertAdjacentText': 2 arguments required"))
	}
	position := strings.ToLower(call.Argument(0).String())
	if position != "beforebegin" && position != "afterbegin" && position != "beforeend" && position != "afterend" {
		panic(r.domError("SyntaxError", "The position provided is not a valid position."))
	}
	doc := target.Doc
	if doc == nil {
		return goja.Undefined()
	}
	text := doc.NewText(call.Argument(1).String())
	var parent, reference *dom.Node
	switch position {
	case "beforebegin":
		parent = target.Parent
		reference = target
	case "afterbegin":
		parent = target
		reference = target.FirstChild
	case "beforeend":
		parent = target
	case "afterend":
		parent = target.Parent
		reference = target.NextSibling
	}
	if parent == nil {
		return goja.Undefined()
	}
	var ref goja.Value = goja.Null()
	if reference != nil {
		ref = r.wrapNode(reference)
	}
	r.jsInsertBefore(goja.FunctionCall{
		This:      r.wrapNode(parent),
		Arguments: []goja.Value{r.wrapNode(text), ref},
	})
	return goja.Undefined()
}

func (r *Runtime) jsPrepend(call goja.FunctionCall) goja.Value {
	thisObj := call.This.ToObject(r.vm)
	nidVal := thisObj.Get("__nid__")
	if nidVal == nil || goja.IsUndefined(nidVal) {
		return goja.Undefined()
	}
	node := r.nodeRegistry[int(nidVal.ToInteger())]
	if node == nil {
		return goja.Undefined()
	}
	type pending struct {
		kid    *dom.Node
		before *dom.Node
	}
	var plan []pending
	var kids []*dom.Node
	ref := node.FirstChild
	for _, arg := range call.Arguments {
		if kidNode := r.getNode(arg); kidNode != nil {
			if kidNode.DocumentFragment() {
				for c := kidNode.FirstChild; c != nil; c = c.NextSibling {
					plan = append(plan, pending{c, ref})
					kids = append(kids, c)
				}
				continue
			}
			if kidNode == ref {
				ref = kidNode.NextSibling
				continue
			}
			plan = append(plan, pending{kidNode, ref})
			kids = append(kids, kidNode)
			continue
		}
		textNode := node.Doc.NewText(arg.String())
		plan = append(plan, pending{textNode, ref})
		kids = append(kids, textNode)
	}
	r.requireNoAncestorInsertion(node, kids)
	r.validateParentNodeInsertion(node, kids, true)
	oldDocuments := captureOwnerDocuments(kids)
	wasConnected := captureConnectedState(kids)
	r.admitInsert("prepend", node, kids, func() {
		for _, p := range plan {
			node.InsertBefore(p.kid, p.before)
		}
	})
	r.markRadioGroupsDirtyForNodes(kids)
	r.notifyMutation()
	r.notifyDisconnected(kids, wasConnected)
	r.notifyAdopted(kids, oldDocuments)
	r.activateDOMInsertedSubtrees(kids)
	return goja.Undefined()
}

func (r *Runtime) jsAppend(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil {
		return goja.Undefined()
	}
	var kids []*dom.Node
	for _, arg := range call.Arguments {
		if kidNode := r.getNode(arg); kidNode != nil {
			if kidNode.DocumentFragment() {
				for c := kidNode.FirstChild; c != nil; c = c.NextSibling {
					kids = append(kids, c)
				}
				continue
			}
			kids = append(kids, kidNode)
			continue
		}
		kids = append(kids, node.Doc.NewText(arg.String()))
	}
	r.requireNoAncestorInsertion(node, kids)
	r.validateParentNodeInsertion(node, kids, false)
	oldDocuments := captureOwnerDocuments(kids)
	wasConnected := captureConnectedState(kids)
	removals := snapshotChildRemovals(kids)
	r.admitInsert("append", node, kids, func() {
		for _, k := range kids {
			node.AppendChild(k)
		}
	})
	r.queueInsertionMutation(node, kids, removals)
	r.markRadioGroupsDirtyForNodes(kids)
	r.notifyMutation()
	r.notifyDisconnected(kids, wasConnected)
	r.notifyAdopted(kids, oldDocuments)
	r.activateDOMInsertedSubtrees(kids)
	return goja.Undefined()
}

func datasetKey(attr string) (string, bool) {
	if !strings.HasPrefix(attr, "data-") || len(attr) < 5 {
		return "", false
	}
	rest := attr[5:]
	var sb strings.Builder
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		switch {
		case c >= 'A' && c <= 'Z':
			return "", false
		case c == '-' && i+1 < len(rest) && rest[i+1] >= 'a' && rest[i+1] <= 'z':
			i++
			sb.WriteByte(rest[i] - ('a' - 'A'))
		default:
			sb.WriteByte(c)
		}
	}
	return sb.String(), true
}

func datasetAttr(key string) string {
	var sb strings.Builder
	sb.WriteString("data-")
	for _, c := range key {
		if c >= 'A' && c <= 'Z' {
			sb.WriteByte('-')
			sb.WriteRune(c + ('a' - 'A'))
		} else {
			sb.WriteRune(c)
		}
	}
	return sb.String()
}

func (r *Runtime) getNode(v goja.Value) *dom.Node {
	if v == nil || goja.IsNull(v) || goja.IsUndefined(v) {
		return nil
	}
	obj, ok := v.(*goja.Object)
	if !ok {
		return nil
	}
	if node := r.iframeImportedChildNodes[obj]; node != nil {
		return node
	}
	if source := r.iframeImportedParentValues[obj]; source != nil {
		if source != obj {
			if node := r.iframeImportedChildNodes[source]; node != nil {
				return node
			}
			if sourceNID := source.Get("__nid__"); sourceNID != nil && !goja.IsUndefined(sourceNID) {
				if node := r.nodeRegistry[int(sourceNID.ToInteger())]; node != nil {
					return node
				}
			}
		}
	}
	nidVal := obj.Get("__nid__")
	if nidVal == nil || goja.IsUndefined(nidVal) {
		return nil
	}
	nid := int(nidVal.ToInteger())
	node := r.nodeRegistry[nid]
	return node
}

func (r *Runtime) jsAppendChild(call goja.FunctionCall) goja.Value {
	parentNode := r.getNode(call.This)
	if parentNode == nil {
		return goja.Undefined()
	}
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'appendChild' on 'Node': 1 argument required"))
	}
	childNode := r.getNode(call.Arguments[0])
	_, childShadow := r.shadowRootFromValue(call.Arguments[0])
	if childNode == nil && childShadow == nil {
		panic(r.vm.NewTypeError("Failed to execute 'appendChild' on 'Node': parameter 1 is not of type 'Node'"))
	}
	r.requireContainerNode(parentNode, "appendChild")
	if shadow := childShadow; shadow != nil {
		var children []*dom.Node
		for child := shadow.FirstChild; child != nil; child = child.NextSibling {
			children = append(children, child)
		}
		r.requireNoAncestorInsertion(parentNode, children)
		for _, child := range children {
			r.preserveCustomElementRegistryForDetachedNode(child)
		}
		oldDocuments := captureOwnerDocuments(children)
		wasConnected := captureConnectedState(children)
		removals := snapshotChildRemovals(children)
		r.admitInsert("appendChild", parentNode, children, func() {
			for _, child := range children {
				unlinkShadowRootChild(shadow, child)
				parentNode.InsertNode(child, nil)
			}
		})
		r.queueInsertionMutation(parentNode, children, removals)
		r.markRadioGroupsDirtyForNodes(children)
		r.notifyMutation()
		r.notifyDisconnected(children, wasConnected)
		r.notifyAdopted(children, oldDocuments)
		r.activateDOMInsertedSubtrees(children)
		return call.Arguments[0]
	}
	insertedNodes := insertCharge(childNode)
	r.requireNoAncestorInsertion(parentNode, insertedNodes)
	for _, node := range insertedNodes {
		switch node.Type {
		case dom.NodeDocumentFragment, dom.NodeDoctype, dom.NodeElement, dom.NodeText, dom.NodeCDATASection, dom.NodeProcessingInstruction, dom.NodeComment:
		default:
			panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
		}
	}
	if parentNode.Type == dom.NodeDocument {
		moveSet := make(map[*dom.Node]struct{}, len(insertedNodes))
		for _, node := range insertedNodes {
			moveSet[node] = struct{}{}
		}
		prospective := make([]*dom.Node, 0, len(insertedNodes)+4)
		for child := parentNode.FirstChild; child != nil; child = child.NextSibling {
			if _, willMove := moveSet[child]; !willMove {
				prospective = append(prospective, child)
			}
		}
		prospective = append(prospective, insertedNodes...)
		r.validateReplaceChildren(parentNode, prospective)
	} else {
		for _, node := range insertedNodes {
			if node.Type == dom.NodeDoctype {
				panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
			}
		}
	}
	connectedNodes := []*dom.Node{childNode}
	if childNode.DocumentFragment() {
		connectedNodes = childNode.ChildNodes()
	}
	oldDocuments := captureOwnerDocuments(connectedNodes)
	wasConnected := captureConnectedState(connectedNodes)
	removals := snapshotChildRemovals(insertedNodes)
	r.admitInsert("appendChild", parentNode, insertedNodes, func() {
		parentNode.InsertNode(childNode, nil)
	})
	r.queueInsertionMutation(parentNode, insertedNodes, removals)
	r.markRadioGroupsDirtyForNodes(connectedNodes)
	r.notifyMutation()
	r.notifyDisconnected(connectedNodes, wasConnected)
	r.notifyMovedSubtrees(connectedNodes, oldDocuments)
	r.activateDOMInsertedSubtrees(connectedNodes)
	if childNode.Element() && childNode.Data == "iframe" {
		r.queueIFrameLoad(childNode)
	}
	return call.Arguments[0]
}

func (r *Runtime) requireContainerNode(node *dom.Node, operation string) {
	if node != nil && (node.Type == dom.NodeDocument || node.Type == dom.NodeElement || node.Type == dom.NodeDocumentFragment) {
		return
	}
	panic(r.domError("HierarchyRequestError", "This node type cannot have children"))
}

func (r *Runtime) jsRemoveChild(call goja.FunctionCall) goja.Value {
	parent := r.getNode(call.This)
	if parent == nil || len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'removeChild' on 'Node': 1 argument required"))
	}
	child := r.getNode(call.Arguments[0])
	if child == nil {
		panic(r.vm.NewTypeError("Failed to execute 'removeChild' on 'Node': parameter 1 is not of type 'Node'"))
	}
	if child.Parent != parent {
		panic(r.domError("NotFoundError", "Failed to execute 'removeChild' on 'Node': the node to be removed is not a child of this node."))
	}
	wasLive := r.nodeIsLive(child)
	wasConnected := child.IsConnected()
	removal := snapshotChildRemovals([]*dom.Node{child})
	if r.hasLiveRanges() {
		r.adjustLiveRangesForNodeRemoval(parent, child, childIndex(parent, child))
	}
	parent.RemoveChild(child)
	for _, snapshot := range removal {
		r.queueMutationRecord(MutationRecord{Type: "childList", Target: parent, RemovedNodes: []*dom.Node{child}, PreviousSibling: snapshot.previous, NextSibling: snapshot.next})
	}
	r.markRadioGroupsDirtyForNodes([]*dom.Node{child})
	if wasLive {
		r.releaseNodes([]*dom.Node{child})
	}
	r.notifyMutation()
	if wasConnected {
		r.invokeDisconnectedCallbacks(child)
	}
	return r.wrapNode(child)
}

func newJSArray(vm *goja.Runtime, vals []goja.Value) *goja.Object {
	arr := vm.NewArray()
	for i, v := range vals {
		_ = arr.Set(fmt.Sprintf("%d", i), v)
	}
	return arr
}
