package js

import (
	"github.com/dop251/goja"
)

func (r *Runtime) setupNodeConstructors() {
	r.defineEventTargetConstructor()
	nodeConstructor := r.defineConstructor("Node", r.nodeProto)
	r.defineConstructor("Attr", r.attrProto)
	for name, value := range map[string]int{
		"ELEMENT_NODE": 1, "ATTRIBUTE_NODE": 2, "TEXT_NODE": 3,
		"CDATA_SECTION_NODE": 4, "ENTITY_REFERENCE_NODE": 5, "ENTITY_NODE": 6,
		"PROCESSING_INSTRUCTION_NODE": 7, "COMMENT_NODE": 8, "DOCUMENT_NODE": 9,
		"DOCUMENT_TYPE_NODE": 10, "DOCUMENT_FRAGMENT_NODE": 11, "NOTATION_NODE": 12,
	} {
		v := r.vm.ToValue(value)
		_ = nodeConstructor.Set(name, v)
		_ = r.nodeProto.Set(name, v)
	}
	for name, value := range map[string]int{
		"DOCUMENT_POSITION_DISCONNECTED":            1,
		"DOCUMENT_POSITION_PRECEDING":               2,
		"DOCUMENT_POSITION_FOLLOWING":               4,
		"DOCUMENT_POSITION_CONTAINS":                8,
		"DOCUMENT_POSITION_CONTAINED_BY":            16,
		"DOCUMENT_POSITION_IMPLEMENTATION_SPECIFIC": 32,
	} {
		v := r.vm.ToValue(value)
		_ = nodeConstructor.Set(name, v)
		_ = r.nodeProto.Set(name, v)
	}
	r.defineConstructor("Element", r.elementProto)
	r.defineConstructor("SVGElement", r.svgElementProto)
	r.defineConstructor("HTMLElement", r.htmlElementProto)
	r.defineConstructor("HTMLUnknownElement", r.unknownElementProto)
	r.defineConstructor("Document", r.documentProto)
	r.defineConstructor("DocumentType", r.documentTypeProto)
	r.xmlDocumentProto = r.newChildProto(r.documentProto)
	r.defineConstructor("XMLDocument", r.xmlDocumentProto)
	if r.domDoc != nil && r.domDoc.IsXML {
		if document, ok := r.vm.Get("document").(*goja.Object); ok {
			_ = document.SetPrototype(r.xmlDocumentProto)
		}
	}
	r.defineConstructibleNodeConstructor("DocumentFragment", r.documentFragmentProto, r.jsCreateDocumentFragment)
	r.defineConstructor("CharacterData", r.characterDataProto)
	r.defineConstructor("ProcessingInstruction", r.processingInstructionProto)
	r.defineConstructibleNodeConstructor("Text", r.textProto, r.jsConstructTextNode)
	r.defineConstructibleNodeConstructor("Comment", r.commentProto, r.jsCreateComment)
	r.installCharacterDataAccessors()

	r.installLazyHTMLInterfaceGlobals()
	r.setupHTMLFormCollectionInterfaces()
	r.installDocumentCollections()

	if doc, ok := r.vm.Get("document").(*goja.Object); ok {
		_ = doc.Set("__createImage__", func(call goja.FunctionCall) goja.Value {
			if r.domDoc == nil {
				return goja.Null()
			}
			return r.wrapNode(r.domDoc.NewElement("img"))
		})
		_ = doc.Set("__createAudio__", func(call goja.FunctionCall) goja.Value {
			if r.domDoc == nil {
				return goja.Null()
			}
			return r.wrapNode(r.domDoc.NewElement("audio"))
		})
	}

	r.installImageConstructor()
	r.installAudioConstructor()
	r.installDocumentPrototypeFactories()
}
