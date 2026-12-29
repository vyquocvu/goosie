package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) installNodeAccessors() {
	_ = r.vm.Set("__nodeProto__", r.nodeProto)
	_, _ = r.vm.RunString(`
		Object.defineProperty(__nodeProto__, 'textContent', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return '';
				return document.__getTextContent__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setTextContent__(nid, v === null || v === undefined ? '' : String(v));
			},
			configurable: true,
			enumerable: true
		});
	`)
	_ = r.vm.Set("__nodeProto__", nil)

	_ = r.nodeProto.DefineAccessorProperty("nodeName", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		if node.Element() {
			if (node.Doc != nil && node.Doc.IsXML) || node.Namespace != dom.NSHTML {
				return r.vm.ToValue(node.Data)
			}
			return r.vm.ToValue(asciiUpperString(node.Data))
		}
		return r.vm.ToValue(nodeStaticName(node))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	_ = r.nodeProto.DefineAccessorProperty("childNodes", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.newLiveNodeList(nil)
		}
		return r.newLiveNodeList(node)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	for _, name := range []string{"firstChild", "lastChild", "nextSibling", "previousSibling"} {
		name := name
		getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Null()
			}
			switch name {
			case "firstChild":
				return r.wrapNode(node.FirstChild)
			case "lastChild":
				return r.wrapNode(node.LastChild)
			case "nextSibling":
				return r.wrapNode(node.NextSibling)
			default:
				return r.wrapNode(node.PrevSibling)
			}
		})
		_ = r.nodeProto.DefineAccessorProperty(name, getter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}

	_ = r.nodeProto.DefineAccessorProperty("ownerDocument", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Doc == nil || node.Type == dom.NodeDocument {
			return goja.Null()
		}
		if node.Doc == r.domDoc {
			return r.wrapNode(&node.Doc.Node)
		}
		if owner := r.runtimeForCreationDocument(node.Doc); owner != nil && owner != r {
			return r.importChildValue(owner, owner.wrapNode(&node.Doc.Node), make(map[*goja.Object]*goja.Object), 0)
		}
		return r.wrapDetachedDocument(node.Doc)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	_ = r.nodeProto.DefineAccessorProperty("nodeValue", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		switch node.Type {
		case dom.NodeText, dom.NodeCDATASection, dom.NodeComment, dom.NodeProcessingInstruction:
			return goja.StringFromUTF16(characterDataCodeUnits(node))
		default:
			return goja.Null()
		}
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || (node.Type != dom.NodeText && node.Type != dom.NodeCDATASection && node.Type != dom.NodeComment && node.Type != dom.NodeProcessingInstruction) {
			return goja.Undefined()
		}
		if len(call.Arguments) > 0 {
			value := call.Arguments[0]
			if goja.IsNull(value) {
				value = r.vm.ToValue("")
			} else if goja.IsUndefined(value) {
				value = r.vm.ToValue("undefined")
			}
			r.replaceCharacterDataUnits(node, 0, len(characterDataCodeUnits(node)), characterDataValueUnits(value))
			if node.Doc != nil {
				node.Doc.MarkQueryDirty()
			}
			r.notifyMutation()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_FALSE)

	for _, spec := range []struct {
		name string
		next bool
	}{{"nextElementSibling", true}, {"previousElementSibling", false}} {
		spec := spec
		_ = r.nodeProto.DefineAccessorProperty(spec.name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Null()
			}
			sibling := node.NextSibling
			if !spec.next {
				sibling = node.PrevSibling
			}
			for sibling != nil && !sibling.Element() {
				if spec.next {
					sibling = sibling.NextSibling
				} else {
					sibling = sibling.PrevSibling
				}
			}
			if sibling == nil {
				return goja.Null()
			}
			return r.wrapNode(sibling)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}

	_ = r.nodeProto.DefineAccessorProperty("baseURI", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if baseURL := r.documentBaseURLForNode(node); baseURL != nil {
			return r.vm.ToValue(baseURL.String())
		}
		return r.vm.ToValue("")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	_ = r.nodeProto.DefineAccessorProperty("isConnected", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		return r.vm.ToValue(node != nil && node.IsConnected())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	_ = r.nodeProto.DefineAccessorProperty("parentNode", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		return r.wrapNode(node.Parent)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	_ = r.nodeProto.DefineAccessorProperty("parentElement", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Parent == nil || !node.Parent.Element() {
			return goja.Null()
		}
		return r.wrapNode(node.Parent)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	_ = r.documentProto.DefineAccessorProperty("URL", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if documentURL := r.documentURLForNode(node); documentURL != nil {
			return r.vm.ToValue(documentURL.String())
		}
		return r.vm.ToValue("")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.documentProto.DefineAccessorProperty("documentURI", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if documentURL := r.documentURLForNode(node); documentURL != nil {
			return r.vm.ToValue(documentURL.String())
		}
		return r.vm.ToValue("")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.documentProto.DefineAccessorProperty("baseURI", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if baseURL := r.documentBaseURLForNode(node); baseURL != nil {
			return r.vm.ToValue(baseURL.String())
		}
		return r.vm.ToValue("")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.documentProto.DefineAccessorProperty("referrer", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(r.referrer)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) installElementAccessors() {
	_ = r.elementProto.DefineAccessorProperty("customElementRegistry", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.Element() {
			return goja.Null()
		}
		if owner := r.runtimeForDocument(node.Doc); owner != nil && owner != r {
			registry := owner.customElementRegistryForNode(node)
			return r.importChildValue(owner, owner.customElementRegistryObject(registry), make(map[*goja.Object]*goja.Object), 0)
		}
		return r.customElementRegistryObject(r.customElementRegistryForNode(node))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.elementProto.DefineAccessorProperty("prefix", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.Element() {
			return goja.Null()
		}
		if node.Prefix != "" {
			return r.vm.ToValue(node.Prefix)
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.elementProto.DefineAccessorProperty("localName", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.Element() {
			return goja.Null()
		}
		localName := node.Data
		if node.Prefix != "" && strings.HasPrefix(localName, node.Prefix+":") {
			localName = strings.TrimPrefix(localName, node.Prefix+":")
		}
		return r.vm.ToValue(localName)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.elementProto.DefineAccessorProperty("tagName", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		if (node.Doc != nil && node.Doc.IsXML) || node.Namespace != dom.NSHTML {
			return r.vm.ToValue(node.Data)
		}
		return r.vm.ToValue(asciiUpperString(node.Data))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.elementProto.DefineAccessorProperty("namespaceURI", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		if uri := elementNamespaceURI(node); uri != "" {
			return r.vm.ToValue(uri)
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	r.installStringReflection(r.elementProto, "id", "id")
	r.installStringReflection(r.elementProto, "className", "class")
	r.installStringReflection(r.elementProto, "slot", "slot")
	r.installAssignedSlotAccessor(r.elementProto)
	r.installARIAMixin(r.elementProto)

	_ = r.elementProto.DefineAccessorProperty("classList", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		return r.classListObject(node)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if node := r.getNode(call.This); node != nil {
			r.classListObject(node).Set("value", call.Argument(0))
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	_ = r.elementProto.DefineAccessorProperty("attributes", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		return r.attributesObject(node)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)

	_ = r.elementProto.DefineAccessorProperty("innerHTML", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		if node.Doc != nil && node.Doc.IsXML {
			markup, err := serializeXMLChildren(node)
			if err != nil {
				panic(r.domError("InvalidStateError", err.Error()))
			}
			return r.vm.ToValue(markup)
		}
		return r.vm.ToValue(r.innerHTMLLive(thisNID(call)))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		nid := thisNID(call)
		if nid != 0 {
			documentSetInnerHTML(r, nid, htmlMarkupString(call.Argument(0)))
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.elementProto.DefineAccessorProperty("outerHTML", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		var serialized strings.Builder
		r.serializeNode(&serialized, node)
		return r.vm.ToValue(serialized.String())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		nid := thisNID(call)
		if nid != 0 {
			r.setOuterHTML(nid, htmlMarkupString(call.Argument(0)))
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	r.installElementCollectionMethods()

	r.installHTMLElementAccessors()
	r.installInlineStyleAccessor(r.svgElementProto)
}

func (r *Runtime) installInlineStyleAccessor(p *goja.Object) {
	_ = p.DefineAccessorProperty("style", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		return r.styleDeclaration(node)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setInlineStyleText(node, call.Argument(0).String())
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installARIAMixin(prototype *goja.Object) {
	properties := []string{
		"role", "ariaAtomic", "ariaAutoComplete", "ariaBrailleLabel", "ariaBrailleRoleDescription", "ariaBusy", "ariaChecked", "ariaColCount", "ariaColIndex", "ariaColIndexText", "ariaColSpan", "ariaCurrent", "ariaDescription", "ariaDisabled", "ariaExpanded", "ariaHasPopup", "ariaHidden", "ariaInvalid", "ariaKeyShortcuts", "ariaLabel", "ariaLevel", "ariaLive", "ariaModal", "ariaMultiLine", "ariaMultiSelectable", "ariaOrientation", "ariaPlaceholder", "ariaPosInSet", "ariaPressed", "ariaReadOnly", "ariaRelevant", "ariaRequired", "ariaRoleDescription", "ariaRowCount", "ariaRowIndex", "ariaRowIndexText", "ariaRowSpan", "ariaSelected", "ariaSetSize", "ariaSort", "ariaValueMax", "ariaValueMin", "ariaValueNow", "ariaValueText",
	}
	for _, property := range properties {
		attribute := "role"
		if strings.HasPrefix(property, "aria") {
			attribute = "aria-" + strings.ToLower(strings.TrimPrefix(property, "aria"))
		}
		r.installStringReflection(prototype, property, attribute)
	}
	for _, property := range []string{"ariaActiveDescendantElement"} {
		name := property
		attribute := "aria-activedescendant"
		_ = prototype.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Null()
			}
			if value, ok := r.ariaElementReferences[node][name]; ok {
				return value
			}
			return r.elementReferenceFromAttribute(node, attribute)
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Undefined()
			}
			value := call.Argument(0)
			if goja.IsNull(value) || goja.IsUndefined(value) {
				delete(r.ariaElementReferences[node], name)
				r.setReflectedAttribute(node, attribute, "", false)
				return goja.Undefined()
			}
			if referenced := r.getNode(value); referenced == nil || !referenced.Element() {
				panic(r.vm.NewTypeError("The value is not an Element."))
			}
			if r.ariaElementReferences[node] == nil {
				r.ariaElementReferences[node] = make(map[string]goja.Value)
			}
			r.ariaElementReferences[node][name] = value
			r.setReflectedAttribute(node, attribute, "", true)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	listAttributes := map[string]string{
		"ariaControlsElements": "aria-controls", "ariaDescribedByElements": "aria-describedby", "ariaDetailsElements": "aria-details", "ariaErrorMessageElements": "aria-errormessage", "ariaFlowToElements": "aria-flowto", "ariaLabelledByElements": "aria-labelledby", "ariaOwnsElements": "aria-owns",
	}
	for property, attribute := range listAttributes {
		name, attr := property, attribute
		_ = prototype.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Null()
			}
			if value, ok := r.ariaElementListReferences[node][name]; ok {
				return value
			}
			return r.elementReferenceListFromAttribute(node, attr)
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Undefined()
			}
			value := call.Argument(0)
			if goja.IsNull(value) || goja.IsUndefined(value) {
				delete(r.ariaElementListReferences[node], name)
				r.setReflectedAttribute(node, attr, "", false)
				return goja.Undefined()
			}
			array := value.ToObject(r.vm)
			length := int(array.Get("length").ToInteger())
			for i := 0; i < length; i++ {
				item := array.Get(strconv.Itoa(i))
				if referenced := r.getNode(item); referenced == nil || !referenced.Element() {
					panic(r.vm.NewTypeError("The value contains a non-Element item."))
				}
			}
			if r.ariaElementListReferences[node] == nil {
				r.ariaElementListReferences[node] = make(map[string]goja.Value)
			}
			r.ariaElementListReferences[node][name] = value
			r.setReflectedAttribute(node, attr, "", true)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}

func (r *Runtime) elementReferenceFromAttribute(node *dom.Node, attribute string) goja.Value {
	if node == nil || node.Doc == nil {
		return goja.Null()
	}
	for _, id := range strings.Fields(node.GetAttribute(attribute)) {
		if target := node.Doc.ElementByID(id); target != nil {
			return r.wrapNode(target)
		}
	}
	return goja.Null()
}

func (r *Runtime) elementReferenceListFromAttribute(node *dom.Node, attribute string) goja.Value {
	values := make([]goja.Value, 0)
	if node != nil && node.Doc != nil {
		for _, id := range strings.Fields(node.GetAttribute(attribute)) {
			if target := node.Doc.ElementByID(id); target != nil {
				values = append(values, r.wrapNode(target))
			}
		}
	}
	return newJSArray(r.vm, values)
}

func htmlMarkupString(value goja.Value) string {
	if goja.IsNull(value) {
		return ""
	}
	return value.String()
}

func (r *Runtime) setOuterHTML(nid int, markup string) {
	node := r.nodeRegistry[nid]
	if node == nil || node.Parent == nil {
		return
	}
	parent := node.Parent
	if parent.Type == dom.NodeDocument {
		panic(r.domError("NoModificationAllowedError", "The element has a document parent."))
	}
	parseContext := parent
	if parent.DocumentFragment() {
		parseContext = &dom.Node{Type: dom.NodeElement, Namespace: dom.NSHTML, Data: "body", Doc: parent.Doc}
	}
	if !parseContext.Element() {
		return
	}
	parsed, err := dom.ParseFragmentBounded(parseContext, markup, dom.ParseLimits{
		Nodes: 1024, Depth: 128, Attributes: 256, AttributeBytes: 4096,
	})
	if err != nil || parsed == nil {
		return
	}
	newChildren := parsed.ChildNodes()
	oldWasLive := r.nodeIsLive(node)
	wasConnected := node.IsConnected()
	removal := snapshotChildRemovals([]*dom.Node{node})[0]
	r.admitInsert("outerHTML", parent, newChildren, func() {
		if len(newChildren) == 0 {
			parent.RemoveChild(node)
		} else {
			parent.ReplaceNode(parsed, node)
		}
	})
	r.queueMutationRecord(MutationRecord{Type: "childList", Target: parent, AddedNodes: newChildren, RemovedNodes: []*dom.Node{node}, PreviousSibling: removal.previous, NextSibling: removal.next})
	r.notifyDisconnected([]*dom.Node{node}, map[*dom.Node]bool{node: wasConnected})
	r.markRadioGroupsDirtyForNodes(append(newChildren, node))
	if oldWasLive {
		r.releaseNodes([]*dom.Node{node})
	}
	for _, child := range newChildren {
		r.activateInsertedSubtree(child)
	}
	if r.domDoc != nil && node == r.domDoc.Body {
		var newBody *dom.Node
		for _, child := range newChildren {
			if child.Element() && (child.Data == "body" || child.Data == "frameset") {
				newBody = child
				break
			}
		}
		r.domDoc.Body = newBody
		r.RefreshDocumentTreeReferences()
	}
	r.notifyMutation()
}

func (r *Runtime) activateInsertedSubtree(node *dom.Node) {
	r.activateInsertedSubtreeWithDetailsPolicy(node, false)
}

func (r *Runtime) activateDOMInsertedSubtree(node *dom.Node) {
	r.activateDOMInsertedSubtrees([]*dom.Node{node})
}

func (r *Runtime) activateDOMInsertedSubtrees(nodes []*dom.Node) {
	for _, node := range nodes {
		r.runInsertionSteps(node)
	}
	for _, node := range nodes {
		r.activateInsertedSubtreeWithDetailsPolicy(node, true)
	}
}

func (r *Runtime) runInsertionSteps(node *dom.Node) {
	if node == nil {
		return
	}
	if node.Element() && node.Namespace == dom.NSHTML && node.Data == "source" {
		parent := node.Parent
		if parent != nil && parent.Element() && (parent.Data == "audio" || parent.Data == "video") {
			r.runMediaLoadAlgorithm(parent)
		}
	}
	if node.Element() && node.ShadowRoot != nil {
		for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
			r.runInsertionSteps(child)
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		r.runInsertionSteps(child)
	}
}

func (r *Runtime) runMediaLoadAlgorithm(media *dom.Node) {
	if media == nil {
		return
	}
	if r.mediaNetworkStates == nil {
		r.mediaNetworkStates = make(map[*dom.Node]int64)
	}
	if strings.TrimSpace(media.GetAttribute("src")) != "" {
		r.mediaNetworkStates[media] = 2
		return
	}
	for child := media.FirstChild; child != nil; child = child.NextSibling {
		if child.Element() && child.Data == "source" && strings.TrimSpace(child.GetAttribute("src")) != "" {
			r.mediaNetworkStates[media] = 2
			return
		}
	}
	r.mediaNetworkStates[media] = 3
}

func (r *Runtime) mediaNetworkState(node *dom.Node) int64 {
	if r == nil || node == nil {
		return 0
	}
	if r.mediaNetworkStates != nil {
		return r.mediaNetworkStates[node]
	}
	return 0
}

func (r *Runtime) activateInsertedSubtreeWithDetailsPolicy(node *dom.Node, domInsertion bool) {
	if node == nil {
		return
	}
	if node.Element() {
		if domInsertion && node.Data == "script" && node.IsConnected() {
			r.queueDynamicScript(node)
		}
		if domInsertion && node.Data == "link" && node.IsConnected() {
			r.queueDynamicLink(node)
		}
		if node.Data == "details" && node.HasAttribute("open") {
			if domInsertion {
				r.normalizeDOMInsertedDetailsGroup(node)
			} else {
				r.normalizeInsertedDetailsGroup(node)
			}
		}
		if id := node.GetAttribute("id"); id != "" {
			r.installWindowNamedProperty(id)
		}
	}
	for _, attr := range node.Attr {
		if attr.Namespace == dom.NSHTML && attr.NamespaceURI == "" {
			r.syncEventHandlerContentAttribute(node, attr.Name, attr.Value, true)
		}
	}
	r.notifyConnected(node, domInsertion)
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		r.activateInsertedSubtreeWithDetailsPolicy(child, domInsertion)
	}
}

func parseProcessingInstructionDataAttributes(data string) map[string]string {
	out := map[string]string{}
	for i := 0; i < len(data); {
		for i < len(data) && (data[i] == ' ' || data[i] == '\t' || data[i] == '\n' || data[i] == '\r' || data[i] == '\f') {
			i++
		}
		if i >= len(data) {
			break
		}
		start := i
		for i < len(data) && data[i] != '=' && data[i] != ' ' && data[i] != '\t' && data[i] != '\n' && data[i] != '\r' && data[i] != '\f' {
			i++
		}
		name := strings.ToLower(data[start:i])
		for i < len(data) && (data[i] == ' ' || data[i] == '\t' || data[i] == '\n' || data[i] == '\r' || data[i] == '\f') {
			i++
		}
		if i >= len(data) || data[i] != '=' {
			continue
		}
		i++
		for i < len(data) && (data[i] == ' ' || data[i] == '\t' || data[i] == '\n' || data[i] == '\r' || data[i] == '\f') {
			i++
		}
		if i >= len(data) || (data[i] != '"' && data[i] != '\'') {
			continue
		}
		quote := data[i]
		i++
		valStart := i
		for i < len(data) && data[i] != quote {
			i++
		}
		value := decodeXMLBasicEntities(data[valStart:i])
		if i < len(data) {
			i++
		}
		if name != "" {
			out[name] = value
		}
	}
	return out
}

func decodeXMLBasicEntities(s string) string {
	if !strings.ContainsRune(s, '&') {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '&' {
			b.WriteByte(s[i])
			i++
			continue
		}
		j := i + 1
		for j < len(s) && j-i < 32 && s[j] != ';' {
			j++
		}
		if j >= len(s) || s[j] != ';' {
			b.WriteByte(s[i])
			i++
			continue
		}
		ent := s[i+1 : j]
		switch ent {
		case "amp":
			b.WriteByte('&')
		case "lt":
			b.WriteByte('<')
		case "gt":
			b.WriteByte('>')
		case "quot":
			b.WriteByte('"')
		case "apos":
			b.WriteByte('\'')
		default:
			if len(ent) > 1 && ent[0] == '#' {
				n := 0
				ok := true
				if ent[1] == 'x' || ent[1] == 'X' {
					if len(ent) == 2 {
						ok = false
					}
					for k := 2; k < len(ent) && ok; k++ {
						c := ent[k]
						switch {
						case c >= '0' && c <= '9':
							n = n*16 + int(c-'0')
						case c >= 'a' && c <= 'f':
							n = n*16 + int(c-'a'+10)
						case c >= 'A' && c <= 'F':
							n = n*16 + int(c-'A'+10)
						default:
							ok = false
						}
					}
				} else {
					for k := 1; k < len(ent) && ok; k++ {
						c := ent[k]
						if c < '0' || c > '9' {
							ok = false
							break
						}
						n = n*10 + int(c-'0')
					}
				}
				if ok && n >= 0 {
					b.WriteRune(rune(n))
					i = j + 1
					continue
				}
			}
			b.WriteString(s[i : j+1])
		}
		i = j + 1
	}
	return b.String()
}
