package js

import (
	"net/url"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) jsCloneNode(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil {
		if object, ok := call.This.(*goja.Object); ok {
			if attribute := r.attributeValues[object]; attribute != nil {
				clone := r.newJSAttribute(attribute.name, attribute.namespace, attribute.currentOwnerDocument()).(*goja.Object)
				r.attributeValues[clone].value = attribute.currentValue()
				return clone
			}
		}
		return goja.Undefined()
	}
	deep := len(call.Arguments) > 0 && call.Arguments[0].ToBoolean()
	clone := node.CloneNode(deep)
	if clone == nil {
		return goja.Null()
	}
	if node.Type == dom.NodeDocument {
		return r.wrapDetachedDocument(r.cloneDocumentWrapper(node, clone))
	}
	var lockNullRegistrySubtree func(*dom.Node)
	lockNullRegistrySubtree = func(current *dom.Node) {
		if current == nil {
			return
		}
		if current.Element() {
			if r.customElementNodeRegistries == nil {
				r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
			}
			if r.customElementNullRegistryLocks == nil {
				r.customElementNullRegistryLocks = make(map[*dom.Node]bool)
			}
			r.customElementNodeRegistries[current] = nil
			r.customElementNullRegistryLocks[current] = true
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			lockNullRegistrySubtree(child)
		}
	}
	var copyCustomElementRegistries func(*dom.Node, *dom.Node)
	cloneDefinitions := make(map[*dom.Node]*customElementDefinition)
	copyCustomElementRegistries = func(source, target *dom.Node) {
		if source == nil || target == nil {
			return
		}
		if registry, associated := r.customElementNodeRegistries[source]; associated {
			if r.customElementNodeRegistries == nil {
				r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
			}
			r.customElementNodeRegistries[target] = registry
		}
		if candidate, associated := r.customElementCandidates[source]; associated {
			if r.customElementCandidates == nil {
				r.customElementCandidates = make(map[*dom.Node]string)
			}
			r.customElementCandidates[target] = candidate
		}
		r.mu.Lock()
		definition := r.customElementInstances[source]
		r.mu.Unlock()
		if definition != nil {
			cloneDefinitions[target] = definition
		}
		if r.customElementNullRegistryLocks[source] {
			if r.customElementNullRegistryLocks == nil {
				r.customElementNullRegistryLocks = make(map[*dom.Node]bool)
			}
			r.customElementNullRegistryLocks[target] = true
		}
		sourceChild, targetChild := source.FirstChild, target.FirstChild
		for sourceChild != nil && targetChild != nil {
			copyCustomElementRegistries(sourceChild, targetChild)
			sourceChild, targetChild = sourceChild.NextSibling, targetChild.NextSibling
		}
		if source.ShadowRoot != nil && target.ShadowRoot != nil {
			for sourceChild, targetChild := source.ShadowRoot.FirstChild, target.ShadowRoot.FirstChild; sourceChild != nil && targetChild != nil; sourceChild, targetChild = sourceChild.NextSibling, targetChild.NextSibling {
				if source.ShadowRoot.CustomElementRegistryNull {
					lockNullRegistrySubtree(targetChild)
				} else {
					copyCustomElementRegistries(sourceChild, targetChild)
				}
			}
		}
	}
	copyCustomElementRegistries(node, clone)
	var upgradeClonedCustomElements func(*dom.Node, *CustomElementRegistry)
	upgradeClonedCustomElements = func(current *dom.Node, inherited *CustomElementRegistry) {
		if current == nil {
			return
		}
		registry := inherited
		if explicit, associated := r.customElementNodeRegistries[current]; associated {
			registry = explicit
		}
		if current.Type == dom.NodeElement {
			def := cloneDefinitions[current]
			if def == nil {
				def = r.customElementDefinitionForNodeInRegistry(current, registry)
			}
			if def != nil {
				r.upgradeElementInRegistry(current, def, false, false, registry)
			}
		}
		if current.ShadowRoot != nil {
			shadowRegistry := r.customElementRegistryForShadowRoot(current.ShadowRoot)
			for child := current.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				upgradeClonedCustomElements(child, shadowRegistry)
			}
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			upgradeClonedCustomElements(child, registry)
		}
	}
	upgradeClonedCustomElements(clone, r.customElementRegistryForNode(clone))
	return r.wrapNode(clone)
}

func (r *Runtime) cloneDocumentWrapper(source, cloneNode *dom.Node) *dom.Document {
	clone := dom.NewDocument()
	if source.Doc != nil {
		clone.ContentLanguage = source.Doc.ContentLanguage
		clone.CharacterSet = source.Doc.CharacterSet
		clone.ContentType = source.Doc.ContentType
		clone.QuirksMode = source.Doc.QuirksMode
		clone.LimitedQuirksMode = source.Doc.LimitedQuirksMode
		clone.DesignMode = source.Doc.DesignMode
		clone.IsXML = source.Doc.IsXML
		if documentURL := r.detachedDocumentURLs[source.Doc]; documentURL != nil {
			copyURL := *documentURL
			if r.detachedDocumentURLs == nil {
				r.detachedDocumentURLs = make(map[*dom.Document]*url.URL)
			}
			r.detachedDocumentURLs[clone] = &copyURL
		}
	}
	clone.Node = *cloneNode
	for child := clone.Node.FirstChild; child != nil; child = child.NextSibling {
		child.Parent = &clone.Node
	}
	var assignOwner func(*dom.Node, *dom.Document)
	assignOwner = func(node *dom.Node, owner *dom.Document) {
		if node == nil {
			return
		}
		node.Doc = owner
		node.ID = owner.AllocateNodeID()
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			assignOwner(child, owner)
		}
		if node.TemplateContentNode != nil {
			contentDoc := owner.TemplateContentsOwnerDocument()
			assignOwner(node.TemplateContentNode, contentDoc)
		}
	}
	assignOwner(&clone.Node, clone)
	clone.HTML = documentElementOf(clone)
	clone.Head = documentChildOf(clone, "head")
	clone.Body = documentBodyOf(clone)
	clone.DocType = documentDoctypeOf(clone)
	return clone
}

func (r *Runtime) jsContains(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'contains' on 'Node': 1 argument required, but only 0 present."))
	}
	arg := call.Arguments[0]
	if arg == nil || goja.IsNull(arg) || goja.IsUndefined(arg) {
		return r.vm.ToValue(false)
	}
	other := r.getNode(arg)
	if other == nil {
		panic(r.vm.NewTypeError("Failed to execute 'contains' on 'Node': parameter 1 is not of type 'Node'."))
	}
	return r.vm.ToValue(node.Contains(other))
}

func (r *Runtime) jsCreateDocumentFragment(goja.FunctionCall) goja.Value {
	if r.domDoc == nil {
		return goja.Null()
	}
	return r.wrapNode(r.domDoc.NewDocumentFragment())
}

func nodeStaticName(node *dom.Node) string {
	if node == nil {
		return ""
	}
	switch node.Type {
	case dom.NodeText:
		return "#text"
	case dom.NodeCDATASection:
		return "#cdata-section"
	case dom.NodeComment:
		return "#comment"
	case dom.NodeDocument:
		return "#document"
	case dom.NodeDocumentFragment:
		return "#document-fragment"
	case dom.NodeDoctype:
		if node.DoctypeName != "" {
			return node.DoctypeName
		}
		return node.Data
	case dom.NodeProcessingInstruction:
		return node.Data
	}
	return ""
}

func (r *Runtime) processMetaPostConnection(node *dom.Node) {
	doc := node.Doc
	if doc == nil {
		for current := node.Parent; current != nil; current = current.Parent {
			if current.Type == dom.NodeDocument {
				doc = current.Doc
				break
			}
		}
	}
	if doc == nil {
		return
	}
	beforeName := doc.PreferredStyleSheetSet
	beforeDefined := doc.PreferredStyleSheetSetDefined
	doc.ProcessMetaPostConnection(node)
	if doc.PreferredStyleSheetSet != beforeName || doc.PreferredStyleSheetSetDefined != beforeDefined {
		r.markCSSOMDirty()
		r.notifyMutation()
	}
}

func (r *Runtime) markFramePostConnection(node *dom.Node) {
	if node == nil || !node.IsConnected() {
		return
	}
	if !r.ownerDocumentHasBrowsingContext(node.Doc) {
		return
	}
	if r.frameConnectedContexts == nil {
		r.frameConnectedContexts = make(map[*dom.Node]bool)
	}
	r.frameConnectedContexts[node] = true
	node.BrowsingContextCreated = true
	r.installWindowFrameProperties()
	if owner := r.runtimeForDocument(node.Doc); owner != nil && owner != r {
		if owner.frameConnectedContexts == nil {
			owner.frameConnectedContexts = make(map[*dom.Node]bool)
		}
		owner.frameConnectedContexts[node] = true
		owner.installWindowFrameProperties()
	}
}

func (r *Runtime) prepareConnectedScript(node *dom.Node) {
	if node == nil || !node.Element() || node.Data != "script" || node.Namespace != dom.NSHTML || node.ScriptAlreadyStarted {
		return
	}
	if !node.IsConnected() {
		return
	}
	doc := node.Doc
	if doc == nil {
		for current := node.Parent; current != nil; current = current.Parent {
			if current.Type == dom.NodeDocument {
				doc = current.Doc
				break
			}
		}
	}
	if !r.documentHasBrowsingContext(doc) {
		return
	}
	node.ScriptAlreadyStarted = true
	hasSrc := node.HasAttribute("src")
	typeName := strings.ToLower(strings.TrimSpace(node.GetAttribute("type")))
	hasType := node.HasAttribute("type")
	classic := !hasType || typeName == "" || typeName == "text/javascript" || typeName == "application/javascript"
	if !hasSrc && classic {
		runIn := r
		var frame *dom.Node
		if doc != nil && doc != r.domDoc {
			if candidate := r.iframeForDocument(doc); candidate != nil {
				frame = candidate
				if child := r.ensureIFrameInitialRuntime(frame, r.iframeLocations[frame]); child != nil {
					runIn = child
				}
			} else if owner := r.runtimeForDocument(doc); owner != nil {
				runIn = owner
			}
		}
		_ = runIn.Run(scriptChildText(node), "")
		if runIn != r && frame != nil {
			r.syncIFrameGlobals(frame, runIn, r.iframeGlobalBaseline[frame])
		}
	}
}

func scriptChildText(node *dom.Node) string {
	if node == nil {
		return ""
	}
	var builder strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == dom.NodeText {
			builder.WriteString(child.DataContent)
		}
	}
	return builder.String()
}

func (r *Runtime) notifyConnected(newChild *dom.Node, domInsertion bool) {
	if newChild == nil {
		return
	}
	batch, owns := r.beginCustomElementReactionBatch()
	touched := make([]*dom.Node, 0, 4)
	var visit func(*dom.Node)
	visit = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.DocumentFragment() {
			for _, child := range node.ChildNodes() {
				visit(child)
			}
			return
		}
		connected := node.IsConnected()
		if connected && node.Parent != nil {
			r.prepareConnectedScript(node.Parent)
		}
		if connected && node.Element() && node.Namespace == dom.NSHTML {
			if domInsertion && node.Data == "iframe" {
				r.queueIFrameLoad(node)
			} else if node.Data == "iframe" && node.IsConnected() && r.ownerDocumentHasBrowsingContext(node.Doc) {
				node.BrowsingContextCreated = true
			}
			r.maybeLoadImageInput(node, false)
			if node.Data == "img" {
				r.refreshImageLoad(node)
			}
			if node.Data == "source" && node.Parent != nil && node.Parent.Data == "picture" {
				r.refreshPictureImages(node.Parent)
			}
			if node.Data == "meta" {
				r.processMetaPostConnection(node)
			}
			if node.Data == "frame" {
				r.markFramePostConnection(node)
			}
			r.prepareConnectedScript(node)
			r.mu.Lock()
			def := r.customElementInstances[node]
			r.mu.Unlock()
			if def == nil {
				def = r.customElementDefinitionForNode(node)
			}
			if def != nil && !r.isCustomElementInstance(node, def) && !r.isFailedCustomElement(node) {
				r.upgradeElementInRegistry(node, def, false, false, r.customElementRegistryForNode(node))
			}
			if def != nil && r.isCustomElementInstance(node, def) {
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
		if node.Element() && node.ShadowRoot != nil {
			for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				visit(child)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(newChild)
	r.finishCustomElementReactionBatch(batch, owns, touched)
}
