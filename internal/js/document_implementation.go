package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) setupDocumentImplementation() {
	impl := r.vm.NewObject()
	r.installDOMImplementation(impl, r.domDoc)
	_ = r.docObj().Set("implementation", impl)
}

func (r *Runtime) domImplementationPrototype() *goja.Object {
	if c := r.ifaceCtors["DOMImplementation"]; c != nil {
		if proto, ok := c.Get("prototype").(*goja.Object); ok {
			r.installDOMImplementationPrototypeMethods(proto)
			return proto
		}
	}
	proto := r.vm.NewObject()
	_ = proto.Set("hasFeature", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(true)
	})
	r.defineConstructor("DOMImplementation", proto)
	r.installDOMImplementationPrototypeMethods(proto)
	return proto
}

func (r *Runtime) installDOMImplementation(impl *goja.Object, owner *dom.Document) {
	_ = impl.SetPrototype(r.domImplementationPrototype())
	if r.domImplDocuments == nil {
		r.domImplDocuments = make(map[*goja.Object]*dom.Document)
	}
	if impl != nil && owner != nil {
		r.domImplDocuments[impl] = owner
	}
	_ = impl.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateHTMLDocument(call)
	})
	_ = impl.Set("createDocumentType", func(call goja.FunctionCall) goja.Value {
		return r.createDocumentType(call, r.associatedDocumentFromImpl(call.This, owner))
	})
	_ = impl.Set("createDocument", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateXMLDocument(call, owner)
	})
}

func (r *Runtime) allRealms() []*Runtime {
	root := r.realmRoot()
	if root == nil {
		return nil
	}
	var realms []*Runtime
	var visit func(current *Runtime)
	visit = func(current *Runtime) {
		if current == nil {
			return
		}
		realms = append(realms, current)
		for _, child := range current.iframeChildRuntimes {
			visit(child)
		}
	}
	visit(root)
	return realms
}

func (r *Runtime) associatedDocumentFromImpl(this goja.Value, fallback *dom.Document) *dom.Document {
	obj, ok := this.(*goja.Object)
	if !ok || obj == nil {
		return fallback
	}
	candidates := []*goja.Object{obj}
	if source := r.iframeImportedParentValues[obj]; source != nil {
		candidates = append(candidates, source)
	}
	if original, ok := r.iframeParentObjects[obj].(*goja.Object); ok && original != nil {
		candidates = append(candidates, original)
	}
	for _, rt := range r.allRealms() {
		if source := rt.iframeImportedParentValues[obj]; source != nil {
			candidates = append(candidates, source)
		}
		if original, ok := rt.iframeParentObjects[obj].(*goja.Object); ok && original != nil {
			candidates = append(candidates, original)
		}
	}
	if alias := r.iframeImportedFunctionAliases[obj]; alias != nil {
		candidates = append(candidates, alias)
	}
	for _, rt := range r.allRealms() {
		for _, candidate := range candidates {
			if doc := rt.domImplDocuments[candidate]; doc != nil {
				return doc
			}
		}
	}
	if node := r.getNode(obj); node != nil && node.Type == dom.NodeDocument {
		return node.Doc
	}
	return fallback
}

func (r *Runtime) documentFromThis(call goja.FunctionCall) *dom.Document {
	obj, ok := call.This.(*goja.Object)
	if !ok || obj == nil {
		return r.domDoc
	}
	if source := r.iframeImportedParentValues[obj]; source != nil {
		for _, rt := range r.allRealms() {
			if node := rt.getNode(source); node != nil && node.Type == dom.NodeDocument && node.Doc != nil {
				return node.Doc
			}
		}
	}
	if original, ok := r.iframeParentObjects[obj].(*goja.Object); ok && original != nil {
		for _, rt := range r.allRealms() {
			if node := rt.getNode(original); node != nil && node.Type == dom.NodeDocument && node.Doc != nil {
				return node.Doc
			}
		}
	}
	if node := r.getNode(obj); node != nil && node.Type == dom.NodeDocument && node.Doc != nil {
		return node.Doc
	}
	if realm := r.importedObjectRealm(obj); realm != nil && realm != r {
		if node := realm.getNode(obj); node != nil && node.Type == dom.NodeDocument && node.Doc != nil {
			return node.Doc
		}
	}
	return r.domDoc
}

func (r *Runtime) installDocumentPrototypeFactories() {
	if r.documentProto == nil {
		return
	}
	proto := r.documentProto
	_ = proto.Set("createTextNode", func(call goja.FunctionCall) goja.Value {
		doc := r.documentFromThis(call)
		if doc == nil || len(call.Arguments) < 1 {
			return goja.Null()
		}
		return r.wrapNode(doc.NewText(call.Argument(0).String()))
	})
	_ = proto.Set("createComment", func(call goja.FunctionCall) goja.Value {
		doc := r.documentFromThis(call)
		if doc == nil {
			return goja.Null()
		}
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'createComment': 1 argument required"))
		}
		data := call.Argument(0)
		if goja.IsUndefined(data) {
			data = r.vm.ToValue("undefined")
		}
		return r.wrapNode(doc.NewComment(data.String()))
	})
	_ = proto.Set("createCDATASection", func(call goja.FunctionCall) goja.Value {
		doc := r.documentFromThis(call)
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'createCDATASection': 1 argument required"))
		}
		if doc == nil || !doc.IsXML {
			panic(r.domError("NotSupportedError", "createCDATASection is not supported on HTML documents"))
		}
		data := call.Argument(0).String()
		if strings.Contains(data, "]]>") {
			panic(r.domError("InvalidCharacterError", "CDATA section data contains the CDATA section terminator"))
		}
		return r.wrapNode(doc.NewCDATASection(data))
	})
	_ = proto.Set("createProcessingInstruction", func(call goja.FunctionCall) goja.Value {
		doc := r.documentFromThis(call)
		if len(call.Arguments) < 2 {
			panic(r.vm.NewTypeError("Failed to execute 'createProcessingInstruction': 2 arguments required"))
		}
		if doc == nil {
			panic(r.vm.NewTypeError("Failed to execute 'createProcessingInstruction': illegal invocation"))
		}
		target, data := call.Argument(0).String(), call.Argument(1).String()
		if !validXMLQName(target) {
			panic(r.domError("InvalidCharacterError", "The processing instruction target is not a valid XML name"))
		}
		if strings.Contains(data, "?>") {
			panic(r.domError("InvalidCharacterError", "Processing instruction data must not contain ?>"))
		}
		return r.wrapNode(doc.NewProcessingInstruction(target, data))
	})
	_ = proto.Set("createDocumentFragment", func(call goja.FunctionCall) goja.Value {
		doc := r.documentFromThis(call)
		if doc == nil {
			return goja.Null()
		}
		return r.wrapNode(doc.NewDocumentFragment())
	})
	_ = proto.Set("createAttribute", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateAttribute(call, r.documentFromThis(call))
	})
	_ = proto.Set("createAttributeNS", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateAttributeNS(call, r.documentFromThis(call))
	})
	_ = proto.Set("createElement", func(call goja.FunctionCall) goja.Value {
		doc := r.documentFromThis(call)
		return r.jsCreateElementInDocument(call, doc, r.customElementRegistryForDocument(doc))
	})
	_ = proto.Set("createElementNS", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateElementNSInDocument(call, r.documentFromThis(call))
	})
	_ = proto.Set("importNode", func(call goja.FunctionCall) goja.Value {
		return r.jsImportNode(call, r.documentFromThis(call))
	})
	_ = proto.Set("adoptNode", func(call goja.FunctionCall) goja.Value {
		return r.jsAdoptNode(call, r.documentFromThis(call))
	})
}

func (r *Runtime) installDOMImplementationPrototypeMethods(proto *goja.Object) {
	_ = proto.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateHTMLDocument(call)
	})
	_ = proto.Set("createDocumentType", func(call goja.FunctionCall) goja.Value {
		doc := r.associatedDocumentFromImpl(call.This, r.domDoc)
		return r.createDocumentType(call, doc)
	})
	_ = proto.Set("createDocument", func(call goja.FunctionCall) goja.Value {
		doc := r.associatedDocumentFromImpl(call.This, r.domDoc)
		return r.jsCreateXMLDocument(call, doc)
	})
}

func (r *Runtime) jsCreateXMLDocument(call goja.FunctionCall, owner *dom.Document) goja.Value {
	if associated := r.associatedDocumentFromImpl(call.This, nil); associated != nil {
		owner = associated
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'createDocument': 2 arguments required"))
	}
	stringArg := func(index int) string {
		value := call.Argument(index)
		if value == nil || goja.IsNull(value) || goja.IsUndefined(value) {
			return ""
		}
		return value.String()
	}
	namespace, qualifiedName := stringArg(0), stringArg(1)
	if len(call.Arguments) > 1 && goja.IsUndefined(call.Argument(1)) {
		qualifiedName = "undefined"
	}
	localName := qualifiedName
	var prefix string
	if qualifiedName != "" {
		var exception string
		prefix, localName, exception = validateDOMElementQName(namespace, qualifiedName)
		if exception != "" {
			panic(r.domError(exception, "The namespace and qualified name are not valid for an element"))
		}
	}
	var doctype *dom.Node
	if len(call.Arguments) > 2 && !goja.IsNull(call.Argument(2)) && !goja.IsUndefined(call.Argument(2)) {
		doctype = r.getNode(call.Argument(2))
		if doctype == nil || doctype.Type != dom.NodeDoctype {
			panic(r.vm.NewTypeError("Failed to execute 'createDocument': parameter 3 is not of type 'DocumentType'"))
		}
	}
	created := dom.NewDocument()
	created.IsXML = true
	r.setDetachedDocumentURL(created, "about:blank")
	switch namespace {
	case "http://www.w3.org/1999/xhtml":
		created.ContentType = "application/xhtml+xml"
	case "http://www.w3.org/2000/svg":
		created.ContentType = "image/svg+xml"
	default:
		created.ContentType = "application/xml"
	}
	if doctype != nil {
		if doctype.Parent != nil {
			doctype.Parent.RemoveChild(doctype)
		}
		doctype.AdoptInto(created)
		created.Node.AppendChild(doctype)
		created.DocType = doctype
	}
	if qualifiedName != "" {
		element := created.NewElement(qualifiedName)
		element.DataAtom = dom.Lookup(localName)
		element.Prefix = prefix
		element.NamespaceURI = namespace
		switch namespace {
		case "http://www.w3.org/1999/xhtml":
			element.Namespace = dom.NSHTML
		case "http://www.w3.org/2000/svg":
			element.Namespace = dom.NSSVG
		case "http://www.w3.org/1998/Math/MathML":
			element.Namespace = dom.NSMathML
		default:
			element.Namespace = dom.NSOther
		}
		created.Node.AppendChild(element)
		created.HTML = nil
		created.Head = nil
		created.Body = nil
	}
	if owner != nil {
		created.ContentLanguage = owner.ContentLanguage
	}
	realmOwner := r.realmOwnerForAssociatedDocument(owner)
	if realmOwner == nil {
		realmOwner = r
	}
	realmOwner.rememberFramelessDocument(created)
	if realmOwner != r {
		return r.importChildValue(realmOwner, realmOwner.wrapDetachedDocument(created), make(map[*goja.Object]*goja.Object), 0)
	}
	return r.wrapDetachedDocument(created)
}

func (r *Runtime) realmOwnerForAssociatedDocument(doc *dom.Document) *Runtime {
	frame := r.iframeForDocument(doc)
	if frame == nil {
		frame = r.iframeFormerDocuments[doc]
	}
	if frame != nil {
		if child := r.ensureIFrameInitialRuntime(frame, r.iframeLocations[frame]); child != nil {
			return child
		}
	}
	return r.runtimeForCreationDocument(doc)
}

func (r *Runtime) jsCreateHTMLDocument(call goja.FunctionCall) goja.Value {
	title := ""
	hasTitle := false
	if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) {
		hasTitle = true
		title = call.Argument(0).String()
	}
	source := "<!DOCTYPE html><html><head></head><body></body></html>"
	if hasTitle {
		source = "<!DOCTYPE html><html><head><title></title></head><body></body></html>"
	}
	doc, err := dom.ParseBounded(source, dom.ParseLimits{
		Nodes: 1024, Depth: 32, Attributes: 256, AttributeBytes: 4096,
	})
	if err != nil {
		return goja.Null()
	}
	if titleNode := firstTitle(doc); titleNode != nil && hasTitle {
		setNodeText(titleNode, "")
		titleNode.AppendChild(doc.NewText(title))
	}
	doc.CharacterSet = "UTF-8"
	doc.ContentType = "text/html"
	r.setDetachedDocumentURL(doc, "about:blank")
	associated := r.associatedDocumentFromImpl(call.This, r.domDoc)
	realmOwner := r.realmOwnerForAssociatedDocument(associated)
	if realmOwner == nil {
		realmOwner = r
	}
	realmOwner.rememberFramelessDocument(doc)
	if realmOwner != r {
		return r.importChildValue(realmOwner, realmOwner.wrapDetachedDocument(doc), make(map[*goja.Object]*goja.Object), 0)
	}
	return r.wrapDetachedDocument(doc)
}

func (r *Runtime) wrapDetachedDocument(doc *dom.Document) goja.Value {
	return r.wrapDetachedDocumentWithRegistry(doc, nil)
}

func (r *Runtime) wrapDetachedDocumentWithRegistry(doc *dom.Document, registry *CustomElementRegistry) goja.Value {
	val := r.wrapNode(&doc.Node)
	obj := val.ToObject(r.vm)
	if obj == nil {
		return goja.Null()
	}
	r.installDetachedStyleSheets(obj, doc)
	_ = obj.DefineAccessorProperty("defaultView", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if frame := r.iframeForDocument(doc); frame != nil {
			return r.iframeWindow(frame)
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = obj.DefineAccessorProperty("scrollingElement", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		root := documentElementOf(doc)
		if doc.QuirksMode {
			root = documentBodyOf(doc)
		}
		if root == nil {
			return goja.Null()
		}
		return r.wrapNode(root)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	impl := r.vm.NewObject()
	r.installDOMImplementation(impl, doc)
	_ = obj.Set("implementation", impl)
	_ = obj.Set("createElement", func(call goja.FunctionCall) goja.Value {
		if frame := r.iframeForDocument(doc); frame != nil {
			if child := r.iframeChildRuntimes[frame]; child != nil {
				arguments := make([]goja.Value, len(call.Arguments))
				for i, argument := range call.Arguments {
					arguments[i] = child.importParentValue(r, argument)
				}
				var created goja.Value
				r.runInChild(child, func() {
					created = child.jsCreateElementInDocument(goja.FunctionCall{Arguments: arguments}, doc, child.customElementRegistryForDocument(doc))
				})
				return r.importChildValue(child, created, make(map[*goja.Object]*goja.Object), 0)
			}
		}
		defaultRegistry := registry
		if defaultRegistry == nil && r.iframeForDocument(doc) != nil {
			defaultRegistry = r.customElementRegistryForDocument(doc)
		}
		return r.jsCreateElementInDocument(call, doc, defaultRegistry)
	})
	_ = obj.Set("createElementNS", func(call goja.FunctionCall) goja.Value {
		if frame := r.iframeForDocument(doc); frame != nil {
			if child := r.iframeChildRuntimes[frame]; child != nil {
				arguments := make([]goja.Value, len(call.Arguments))
				for i, argument := range call.Arguments {
					arguments[i] = child.importParentValue(r, argument)
				}
				var created goja.Value
				r.runInChild(child, func() {
					created = child.jsCreateElementNSInDocument(goja.FunctionCall{Arguments: arguments}, doc)
				})
				return r.importChildValue(child, created, make(map[*goja.Object]*goja.Object), 0)
			}
		}
		return r.jsCreateElementNSInDocument(call, doc)
	})
	_ = obj.Set("createAttribute", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateAttribute(call, doc)
	})
	_ = obj.Set("createAttributeNS", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateAttributeNS(call, doc)
	})
	_ = obj.Set("createTextNode", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			return goja.Null()
		}
		return r.wrapNode(doc.NewText(call.Arguments[0].String()))
	})
	_ = obj.Set("createComment", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			return goja.Null()
		}
		return r.wrapNode(doc.NewComment(call.Arguments[0].String()))
	})
	r.installCreateCDATASection(obj, doc)
	r.installCreateProcessingInstruction(obj, doc)
	_ = obj.Set("createDocumentFragment", func(call goja.FunctionCall) goja.Value {
		return r.wrapNode(doc.NewDocumentFragment())
	})
	_ = obj.Set("createRange", func(goja.FunctionCall) goja.Value {
		return r.jsCreateRangeForDocument(doc)
	})
	_ = obj.Set("importNode", func(call goja.FunctionCall) goja.Value {
		return r.jsImportNode(call, doc)
	})
	_ = obj.Set("adoptNode", func(call goja.FunctionCall) goja.Value {
		return r.jsAdoptNode(call, doc)
	})
	_ = obj.Set("getElementById", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			return goja.Null()
		}
		node := doc.ElementByID(call.Arguments[0].String())
		if node == nil {
			return goja.Null()
		}
		return r.wrapNode(node)
	})
	_ = obj.Set("getElementsByTagName", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			return r.newLiveHTMLCollection(nil, "", "")
		}
		return r.newLiveHTMLCollection(&doc.Node, call.Arguments[0].String(), "")
	})
	_ = obj.Set("getElementsByTagNameNS", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			return r.newLiveHTMLCollectionNS(nil, "", "")
		}
		return r.newLiveHTMLCollectionNS(&doc.Node, call.Arguments[0].String(), call.Arguments[1].String())
	})
	_ = obj.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			return r.newLiveHTMLCollection(nil, "", "")
		}
		return r.newLiveHTMLCollection(&doc.Node, "", call.Arguments[0].String())
	})
	for _, name := range []string{"querySelector", "querySelectorAll"} {
		if v := r.elementProto.Get(name); v != nil {
			_ = obj.Set(name, v)
		} else if v := r.nodeProto.Get(name); v != nil {
			_ = obj.Set(name, v)
		}
	}
	for _, name := range []string{"appendChild", "insertBefore", "replaceChild", "cloneNode", "contains", "hasChildNodes"} {
		if v := r.nodeProto.Get(name); v != nil {
			_ = obj.Set(name, v)
		}
	}
	_ = obj.Set("open", func(call goja.FunctionCall) goja.Value {
		return r.documentOpenCall(doc, obj, call)
	})
	_ = obj.Set("write", func(call goja.FunctionCall) goja.Value {
		return r.writeToDocument(doc, obj, call, false)
	})
	_ = obj.Set("writeln", func(call goja.FunctionCall) goja.Value {
		return r.writeToDocument(doc, obj, call, true)
	})
	_ = obj.Set("close", func(goja.FunctionCall) goja.Value {
		return r.documentClose(doc)
	})
	_ = obj.DefineAccessorProperty("documentElement", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.wrapNode(documentElementOf(doc))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = obj.DefineAccessorProperty("rootElement", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.wrapNode(documentElementOf(doc))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = obj.DefineAccessorProperty("doctype", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.wrapNode(documentDoctypeOf(doc))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = obj.DefineAccessorProperty("head", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.wrapNode(documentChildOf(doc, "head"))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = obj.DefineAccessorProperty("body", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.wrapNode(documentBodyOf(doc))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		body := r.getNode(call.Argument(0))
		if body == nil || body.Type != dom.NodeElement || body.Namespace != dom.NSHTML || body.Data != "body" && body.Data != "frameset" {
			panic(r.vm.NewTypeError("The new body must be an HTMLBodyElement or HTMLFrameSetElement"))
		}
		root := documentElementOf(doc)
		if root == nil {
			panic(r.domError("HierarchyRequestError", "The document has no document element"))
		}
		old := documentBodyOf(doc)
		if old != nil {
			r.jsReplaceChild(goja.FunctionCall{This: r.wrapNode(root), Arguments: []goja.Value{call.Argument(0), r.wrapNode(old)}})
		} else {
			r.jsAppendChild(goja.FunctionCall{This: r.wrapNode(root), Arguments: []goja.Value{call.Argument(0)}})
		}
		doc.Body = body
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = obj.DefineAccessorProperty("title", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		titleNode := firstTitle(doc)
		if titleNode == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(titleNode.TextContent())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return goja.Undefined()
		}
		titleNode := firstTitle(doc)
		if titleNode == nil {
			head := documentChildOf(doc, "head")
			if head == nil {
				root := documentElementOf(doc)
				if root == nil {
					root = doc.NewElement("html")
					doc.Node.AppendChild(root)
					doc.HTML = root
				}
				head = doc.NewElement("head")
				r.jsAppendChild(goja.FunctionCall{This: r.wrapNode(root), Arguments: []goja.Value{r.wrapNode(head)}})
				doc.Head = head
			}
			titleNode = doc.NewElement("title")
			r.jsAppendChild(goja.FunctionCall{This: r.wrapNode(head), Arguments: []goja.Value{r.wrapNode(titleNode)}})
		}
		r.setNodeTextContent(titleNode, call.Argument(0).String())
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	return val
}

func documentElementOf(doc *dom.Document) *dom.Node {
	if doc == nil {
		return nil
	}
	for child := doc.Node.FirstChild; child != nil; child = child.NextSibling {
		if child.Element() {
			return child
		}
	}
	return nil
}

func documentChildOf(doc *dom.Document, name string) *dom.Node {
	root := documentElementOf(doc)
	if root == nil {
		return nil
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if child.Element() && child.Data == name {
			return child
		}
	}
	return nil
}

func documentBodyOf(doc *dom.Document) *dom.Node {
	if body := documentChildOf(doc, "body"); body != nil {
		return body
	}
	return documentChildOf(doc, "frameset")
}

func documentDoctypeOf(doc *dom.Document) *dom.Node {
	if doc == nil {
		return nil
	}
	for child := doc.Node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == dom.NodeDoctype {
			return child
		}
	}
	return nil
}

func (r *Runtime) createDocumentType(call goja.FunctionCall, doc *dom.Document) goja.Value {
	if len(call.Arguments) < 3 {
		panic(r.vm.NewTypeError("Failed to execute 'createDocumentType' on 'DOMImplementation': 3 arguments required"))
	}
	if doc == nil {
		return goja.Null()
	}
	name := call.Arguments[0].String()
	if !validDOMDoctypeName(name) {
		panic(r.domError("InvalidCharacterError", "Failed to execute 'createDocumentType': the name is not valid"))
	}
	node := doc.NewDoctype(name)
	node.DoctypeName = name
	if len(call.Arguments) > 1 {
		node.PublicID = call.Arguments[1].String()
	}
	if len(call.Arguments) > 2 {
		node.SystemID = call.Arguments[2].String()
	}
	return r.wrapNode(node)
}

func setNodeText(n *dom.Node, text string) {
	var old []*dom.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		old = append(old, c)
	}
	for _, c := range old {
		n.RemoveChild(c)
	}
	if text != "" {
		n.AppendChild(n.Doc.NewText(text))
	}
}

func firstTitle(doc *dom.Document) *dom.Node {
	if doc == nil {
		return nil
	}
	head := documentChildOf(doc, "head")
	if head == nil {
		return nil
	}
	for c := head.FirstChild; c != nil; c = c.NextSibling {
		if c.Element() && c.Data == "title" {
			return c
		}
	}
	return nil
}

func (r *Runtime) installCreateCDATASection(document *goja.Object, doc *dom.Document) {
	_ = document.Set("createCDATASection", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'createCDATASection': 1 argument required"))
		}
		if doc == nil || !doc.IsXML {
			panic(r.domError("NotSupportedError", "createCDATASection is not supported on HTML documents"))
		}
		data := call.Arguments[0].String()
		if strings.Contains(data, "]]>") {
			panic(r.domError("InvalidCharacterError", "CDATA section data contains the CDATA section terminator"))
		}
		return r.wrapNode(doc.NewCDATASection(data))
	})
}

func (r *Runtime) installCreateProcessingInstruction(document *goja.Object, doc *dom.Document) {
	_ = document.Set("createProcessingInstruction", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(r.vm.NewTypeError("Failed to execute 'createProcessingInstruction': 2 arguments required"))
		}
		if doc == nil {
			panic(r.vm.NewTypeError("Failed to execute 'createProcessingInstruction': illegal invocation"))
		}
		target, data := call.Argument(0).String(), call.Argument(1).String()
		if !validXMLQName(target) {
			panic(r.domError("InvalidCharacterError", "The processing instruction target is not a valid XML name"))
		}
		if strings.Contains(data, "?>") {
			panic(r.domError("InvalidCharacterError", "Processing instruction data must not contain ?>"))
		}
		return r.wrapNode(doc.NewProcessingInstruction(target, data))
	})
}
