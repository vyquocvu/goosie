package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) SetDOM(doc *dom.Document) {
	r.mu.Lock()
	r.opts.DOM = doc
	r.domDoc = doc
	if r.customElementRegistry != nil {
		r.customElementRegistry.document = doc
	}
	if r.nodeRegistry == nil {
		r.nodeRegistry = make(map[int]*dom.Node)
		r.nodeWrappers = make(map[int]*goja.Object)
		r.shadowRoots = make(map[int]*goja.Object)
		r.wrapCache = make(map[*dom.Node]int)
		r.styleObjects = make(map[*dom.Node]*goja.Object)
		r.nextNID = 1
	}
	r.mu.Unlock()
	r.associateNullRegistryAttributesInDocument(doc)
	r.setupDOM()
	r.installAnimationElementAPI(getAnimRegistry(r))
	_ = r.ensureDOMTokenListProto()
	r.setupStyleSheetInterfaces()
	r.setupElementInternals()
	r.setupRange()
	r.setupSelection()
	r.setupDocumentWrite()
	r.queueExistingIFrames()
	r.installInitialWindowNamedProperties()
	if doc != nil {
		var visit func(*dom.Node)
		visit = func(n *dom.Node) {
			if n == nil {
				return
			}
			for _, attr := range n.Attr {
				if attr.Namespace == dom.NSHTML && attr.NamespaceURI == "" {
					r.syncEventHandlerContentAttribute(n, attr.Name, attr.Value, true)
				}
			}
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				visit(child)
			}
		}
		visit(&doc.Node)
	}
	r.queueInitialDetailsToggleEventsForDocument(doc)
}

func (r *Runtime) currentDocumentElement() *dom.Node {
	return documentElementOf(r.domDoc)
}

func (r *Runtime) currentDocumentChild(name string) *dom.Node {
	return documentChildOf(r.domDoc, name)
}

func (r *Runtime) currentDocumentBody() *dom.Node {
	return documentBodyOf(r.domDoc)
}

func (r *Runtime) currentDocumentDoctype() *dom.Node {
	return documentDoctypeOf(r.domDoc)
}

func (r *Runtime) jsRemove(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || node.Parent == nil {
		return goja.Undefined()
	}
	wasLive := r.nodeIsLive(node)
	parent := node.Parent
	r.preserveCustomElementRegistryForDetachedNode(node)
	if r.hasLiveRanges() {
		r.adjustLiveRangesForNodeRemoval(parent, node, childIndex(parent, node))
	}
	if root := parent.ShadowRoot; root == nil || !root.RemoveChild(node) {
		parent.RemoveChild(node)
	}
	r.markRadioGroupsDirtyForNodes([]*dom.Node{node})
	if wasLive {
		r.releaseNodes([]*dom.Node{node})
	}
	r.notifyMutation()
	r.invokeDisconnectedCallbacks(node)
	return goja.Undefined()
}

func (r *Runtime) jsGetElementByID(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil || len(call.Arguments) < 1 {
		return goja.Null()
	}
	id := call.Arguments[0].String()
	node := r.domDoc.ElementByID(id)
	if node == nil {
		return goja.Null()
	}
	return r.wrapNode(node)
}

func (r *Runtime) jsGetElementsByClassName(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil || len(call.Arguments) < 1 {
		return r.newLiveHTMLCollection(nil, "", "")
	}
	return r.newLiveHTMLCollection(&r.domDoc.Node, "", call.Arguments[0].String())
}

func (r *Runtime) jsGetElementsByTagName(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil || len(call.Arguments) < 1 {
		return r.newLiveHTMLCollection(nil, "", "")
	}
	return r.newLiveHTMLCollection(&r.domDoc.Node, call.Arguments[0].String(), "")
}

func (r *Runtime) jsCreateElement(call goja.FunctionCall) goja.Value {
	return r.jsCreateElementInDocument(call, r.domDoc, r.customElementRegistryForDocument(r.domDoc))
}

func (r *Runtime) jsCreateElementInDocument(call goja.FunctionCall, doc *dom.Document, defaultRegistry *CustomElementRegistry) goja.Value {
	if doc == nil || len(call.Arguments) < 1 {
		return goja.Null()
	}
	tag := call.Arguments[0].String()
	if !doc.IsXML {
		tag = asciiLowerString(tag)
	}
	r.requireElementLocalName(tag, "createElement")
	node := doc.NewElement(tag)
	if !doc.IsXML || strings.EqualFold(doc.ContentType, "application/xhtml+xml") {
		node.Namespace = dom.NSHTML
		node.NamespaceURI = "http://www.w3.org/1999/xhtml"
	} else {
		node.Namespace = dom.NSOther
		node.NamespaceURI = ""
	}
	if node.Namespace == dom.NSHTML && dom.IsValidCustomElementName(tag) {
		node.CustomElementUndefined = true
	}
	var is string
	customizedBuiltInRequested := false
	registry := defaultRegistry
	explicitNullRegistry := false
	if len(call.Arguments) > 1 {
		if options, ok := call.Arguments[1].(*goja.Object); ok && options != nil {
			if registryValue := options.Get("customElementRegistry"); registryValue != nil && !goja.IsUndefined(registryValue) {
				if goja.IsNull(registryValue) {
					registry = nil
					explicitNullRegistry = true
				} else if registryObject, ok := registryValue.(*goja.Object); ok {
					registry = r.customElementRegistryObjects[registryObject]
					if registry == nil {
						panic(r.vm.NewTypeError("The customElementRegistry option is not a CustomElementRegistry"))
					}
				} else {
					panic(r.vm.NewTypeError("The customElementRegistry option is not a CustomElementRegistry"))
				}
			}
			if isValue := options.Get("is"); isValue != nil && !goja.IsUndefined(isValue) && !goja.IsNull(isValue) {
				customizedBuiltInRequested = true
				is = isValue.String()
			}
		}
	}
	if customizedBuiltInRequested {
		node.CustomElementUndefined = true
	}
	if r.customElementNodeRegistries == nil {
		r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
	}
	r.customElementNodeRegistries[node] = registry
	if explicitNullRegistry {
		r.customElementNullRegistryLocks[node] = true
	}
	r.associateScopedRegistryWithDocument(registry, doc)
	wrapped := r.wrapNode(node)
	if node.Namespace == dom.NSHTML {
		if def := r.customElementDefinitionIn(registry, tag); def != nil && def.extends == "" {
			r.upgradeElementInRegistry(node, def, true, true, registry)
			return wrapped
		}
	}
	if is != "" && node.Namespace == dom.NSHTML {
		if dom.IsValidCustomElementName(is) {
			node.CustomElementUndefined = true
		}
		if r.customElementCandidates == nil {
			r.customElementCandidates = make(map[*dom.Node]string)
		}
		r.customElementCandidates[node] = is
		if def := r.customElementDefinitionIn(registry, is); def != nil && def.extends == tag {
			node.SetAttribute("is", is)
			r.upgradeElementInRegistry(node, def, true, false, registry)
		}
	}
	return wrapped
}

func (r *Runtime) jsCreateElementNS(call goja.FunctionCall) goja.Value {
	return r.jsCreateElementNSInDocument(call, r.domDoc)
}

func (r *Runtime) jsCreateElementNSInDocument(call goja.FunctionCall, doc *dom.Document) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'createElementNS': 2 arguments required"))
	}
	if doc == nil {
		return goja.Null()
	}
	namespace := ""
	if value := call.Argument(0); value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	qualifiedName := call.Arguments[1].String()
	prefix, localName, exception := validateDOMElementQName(namespace, qualifiedName)
	if exception != "" {
		panic(r.domError(exception, "The namespace and qualified name are not valid for an element"))
	}
	node := doc.NewElement(qualifiedName)
	switch namespace {
	case "http://www.w3.org/1999/xhtml":
		node.Namespace = dom.NSHTML
	case "http://www.w3.org/2000/svg":
		node.Namespace = dom.NSSVG
	case "http://www.w3.org/1998/Math/MathML":
		node.Namespace = dom.NSMathML
	default:
		node.Namespace = dom.NSOther
	}
	node.NamespaceURI = namespace
	if node.Namespace == dom.NSHTML && dom.IsValidCustomElementName(localName) {
		node.CustomElementUndefined = true
	}
	var customDefinition *customElementDefinition
	if namespace == "http://www.w3.org/1999/xhtml" {
		customDefinition = r.customElementDefinition(localName)
	}
	if customDefinition != nil {
		node.Data = localName
		node.Prefix = ""
	} else {
		node.Data = qualifiedName
		node.Prefix = prefix
	}
	node.DataAtom = dom.Lookup(localName)
	registry := r.customElementRegistryForDocument(doc)
	explicitNullRegistry := false
	if len(call.Arguments) > 2 {
		if options, ok := call.Arguments[2].(*goja.Object); ok && options != nil {
			if registryValue := options.Get("customElementRegistry"); registryValue != nil && !goja.IsUndefined(registryValue) {
				if goja.IsNull(registryValue) {
					registry = nil
					explicitNullRegistry = true
				} else if registryObject, ok := registryValue.(*goja.Object); ok {
					registry = r.customElementRegistryObjects[registryObject]
					if registry == nil {
						panic(r.vm.NewTypeError("The customElementRegistry option is not a CustomElementRegistry"))
					}
				} else {
					panic(r.vm.NewTypeError("The customElementRegistry option is not a CustomElementRegistry"))
				}
			}
		}
	}
	if r.customElementNodeRegistries == nil {
		r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
	}
	r.customElementNodeRegistries[node] = registry
	if explicitNullRegistry {
		r.customElementNullRegistryLocks[node] = true
	}
	r.associateScopedRegistryWithDocument(registry, doc)
	if namespace == "http://www.w3.org/1999/xhtml" {
		customDefinition = r.customElementDefinitionIn(registry, localName)
		if customDefinition != nil && customDefinition.extends == "" {
			r.upgradeElementInRegistry(node, customDefinition, true, true, registry)
			node.Data = qualifiedName
			node.Prefix = prefix
			return r.wrapNode(node)
		}
		if len(call.Arguments) > 2 {
			if options, ok := call.Arguments[2].(*goja.Object); ok && options != nil {
				if isValue := options.Get("is"); isValue != nil && !goja.IsUndefined(isValue) && !goja.IsNull(isValue) {
					node.CustomElementUndefined = true
					is := isValue.String()
					if is != "" {
						if r.customElementCandidates == nil {
							r.customElementCandidates = make(map[*dom.Node]string)
						}
						r.customElementCandidates[node] = is
						if def := r.customElementDefinitionIn(registry, is); def != nil && def.extends == localName {
							node.Data = localName
							node.Prefix = ""
							r.upgradeElementInRegistry(node, def, true, false, registry)
							node.Data = qualifiedName
							node.Prefix = prefix
						}
					}
				}
			}
		}
	}
	return r.wrapNode(node)
}

func (r *Runtime) jsCreateTextNode(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil || len(call.Arguments) < 1 {
		return goja.Null()
	}
	text := call.Arguments[0].String()
	node := r.domDoc.NewText(text)
	return r.wrapNode(node)
}

func (r *Runtime) jsConstructTextNode(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil {
		return goja.Null()
	}
	data := ""
	if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
		data = call.Arguments[0].String()
	}
	return r.wrapNode(r.domDoc.NewText(data))
}

func (r *Runtime) jsCreateComment(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil {
		return goja.Null()
	}
	data := ""
	if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
		data = call.Arguments[0].String()
	}
	return r.wrapNode(r.domDoc.NewComment(data))
}

func (r *Runtime) jsCreateProcessingInstruction(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'createProcessingInstruction': 2 arguments required"))
	}
	if r.domDoc == nil || !validXMLQName(call.Arguments[0].String()) {
		panic(r.domError("InvalidCharacterError", "The processing instruction target is not a valid XML name"))
	}
	target, data := call.Arguments[0].String(), call.Arguments[1].String()
	if strings.Contains(data, "?>") {
		panic(r.domError("InvalidCharacterError", "Processing instruction data must not contain ?>"))
	}
	return r.wrapNode(r.domDoc.NewProcessingInstruction(target, data))
}

var voidElements = map[string]bool{
	"br": true, "hr": true, "img": true, "input": true,
	"meta": true, "link": true, "area": true, "base": true,
	"col": true, "embed": true, "param": true, "source": true,
	"track": true, "wbr": true,
}
