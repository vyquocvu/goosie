package js

import (
	"net/url"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) setupDOMParser() {
	r.installDOMParserConstructor(r.vm.GlobalObject(), func() (*dom.Document, string) {
		if documentURL := r.documentURL(); documentURL != nil {
			return r.domDoc, documentURL.String()
		}
		return r.domDoc, ""
	})
}

func (r *Runtime) installDOMParserConstructor(target *goja.Object, parserContext func() (*dom.Document, string)) {
	proto := r.vm.NewObject()
	_ = proto.Set("parseFromString", func(call goja.FunctionCall) goja.Value {
		return r.jsParseFromString(call, r.domParserContextURL(call.This))
	})
	ctor := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(proto)
		associatedDocument, associatedURL := parserContext()
		_ = obj.DefineDataProperty("__domParserContextURL", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			currentDocument, currentURL := parserContext()
			if currentDocument != associatedDocument {
				return r.vm.ToValue(associatedURL)
			}
			return r.vm.ToValue(currentURL)
		}), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
		return obj
	})
	if constructor, ok := ctor.(*goja.Object); ok {
		_ = constructor.Set("prototype", proto)
		_ = proto.Set("constructor", constructor)
		_ = target.Set("DOMParser", constructor)
	}
}

func (r *Runtime) domParserContextURL(receiver goja.Value) string {
	obj, ok := receiver.(*goja.Object)
	if !ok {
		return ""
	}
	value := obj.Get("__domParserContextURL")
	contextGetter, ok := goja.AssertFunction(value)
	if !ok {
		return ""
	}
	result, err := contextGetter(goja.Undefined(), goja.Undefined())
	if err != nil || result == nil || goja.IsUndefined(result) || goja.IsNull(result) {
		return ""
	}
	return result.String()
}

func (r *Runtime) setupXMLSerializer() {
	win := r.vm.GlobalObject()
	proto := r.vm.NewObject()
	_ = proto.Set("serializeToString", func(call goja.FunctionCall) goja.Value {
		return r.jsSerializeToString(call)
	})
	ctor := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(proto)
		return obj
	})
	_ = ctor.ToObject(r.vm).Set("prototype", proto)
	_ = win.Set("XMLSerializer", ctor)
}

func (r *Runtime) jsParseFromString(call goja.FunctionCall, contextURL string) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'parseFromString': 2 arguments required"))
	}
	str := call.Arguments[0].String()
	mime := call.Arguments[1].String()

	switch mime {
	case "text/html":
		return r.parseHTMLString(str, contextURL)
	case "application/xhtml+xml", "text/xml", "application/xml", "image/svg+xml":
		return r.parseXMLString(str, mime, contextURL)
	default:
		panic(r.vm.NewTypeError("Failed to execute 'parseFromString': unsupported type '%s'", mime))
	}
}

func (r *Runtime) parseHTMLString(src string, contextURL string) goja.Value {
	doc, err := dom.ParseBoundedWithHandlersAndScripting(src, dom.ParseLimits{
		Nodes: 4096, Depth: 64, Attributes: 256, AttributeBytes: 8192,
	}, false, nil, nil, nil)
	if err != nil {
		doc = dom.NewDocument()
		doc.CharacterSet = "UTF-8"
		doc.ContentType = "text/html"
		root := doc.NewElement("parsererror")
		root.AppendChild(doc.NewText(err.Error()))
		doc.Node.AppendChild(root)
		doc.HTML = root
	}
	doc.CharacterSet = "UTF-8"
	doc.ContentType = "text/html"
	markParsedScriptsStarted(&doc.Node)
	r.queueInitialDetailsToggleEventsForDocument(doc)
	r.setDetachedDocumentURL(doc, contextURL)
	r.rememberFramelessDocument(doc)
	return r.wrapDetachedDocument(doc)
}

func (r *Runtime) parseXMLString(src string, mime string, contextURL string) goja.Value {
	doc, err := ParseXMLDocumentBounded(src, mime, dom.ParseLimits{
		Nodes: 4096, Depth: 64, Attributes: 256, AttributeBytes: 8192,
	})
	if err != nil {
		doc = xmlParserErrorDocument(mime, err, src, dom.ParseLimits{
			Nodes: 4096, Depth: 64, Attributes: 256, AttributeBytes: 8192,
		})
	}
	doc.IsDOMParserDocument = true
	markParsedScriptsStarted(&doc.Node)
	r.setDetachedDocumentURL(doc, contextURL)
	r.rememberFramelessDocument(doc)
	return r.wrapDetachedDocument(doc)
}

func ParseXMLDocumentBounded(src string, mime string, limits dom.ParseLimits) (*dom.Document, error) {
	return ParseXMLDocumentBoundedWithParserCallbacks(src, mime, limits, nil, nil, nil)
}

func ParseXMLDocumentBoundedWithParserCallbacks(src string, mime string, limits dom.ParseLimits,
	onElement func(*dom.Node, []dom.Attribute), onInserted func(*dom.Node), onScript func(*dom.Document, *dom.Node),
) (*dom.Document, error) {
	doc := dom.NewDocument()
	if err := ParseXMLDocumentIntoBoundedWithParserCallbacks(doc, src, mime, limits, onElement, onInserted, onScript); err != nil {
		return nil, err
	}
	return doc, nil
}

func (r *Runtime) setDetachedDocumentURL(doc *dom.Document, raw string) {
	if doc == nil {
		return
	}
	if r.detachedDocumentURLs == nil {
		r.detachedDocumentURLs = make(map[*dom.Document]*url.URL)
	}
	if raw == "" {
		if current := r.documentURL(); current != nil {
			copyURL := *current
			r.detachedDocumentURLs[doc] = &copyURL
		}
		return
	}
	parsed, err := url.Parse(raw)
	if err == nil {
		r.detachedDocumentURLs[doc] = parsed
	}
}

func setDocShortcuts(doc *dom.Document) {
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		if n == nil {
			return
		}
		if n.Element() {
			lower := strings.ToLower(n.Data)
			if doc.HTML == nil {
				doc.HTML = n
			}
			if doc.Head == nil && lower == "head" {
				doc.Head = n
			}
			if doc.Body == nil && lower == "body" {
				doc.Body = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(&doc.Node)
}
