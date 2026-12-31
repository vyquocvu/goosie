package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) protoForNode(node *dom.Node) *goja.Object {
	if node.CreationDoc != nil && node.Type != dom.NodeDocument {
		owner := r.runtimeForCreationDocument(node.CreationDoc)
		if node.Doc != nil && node.CreationDoc != node.Doc && owner == nil {
			if docOwner := r.runtimeForCreationDocument(node.Doc); docOwner != nil && docOwner != r {
				owner = docOwner
			}
		}
		if owner != nil && owner != r {
			var prototype *goja.Object
			if nid, wrapped := owner.wrapCache[node]; wrapped {
				if wrapper := owner.nodeWrappers[nid]; wrapper != nil {
					prototype = wrapper.Prototype()
				}
			}
			if prototype == nil {
				prototype = owner.protoForNodeWithoutCreationRedirect(node)
			}
			if prototype != nil {
				if imported, ok := r.importChildValue(owner, prototype, make(map[*goja.Object]*goja.Object), 0).(*goja.Object); ok {
					return imported
				}
			}
		}
	}
	return r.protoForNodeWithoutCreationRedirect(node)
}

func (r *Runtime) protoForNodeWithoutCreationRedirect(node *dom.Node) *goja.Object {
	interfaceDoc := node.Doc
	if node.CreationDoc != nil && node.Type != dom.NodeDocument && (r.runtimeForCreationDocument(node.CreationDoc) != nil || node.Doc == nil || r.iframeForDocument(node.Doc) == nil) {
		interfaceDoc = node.CreationDoc
	}
	if node.Element() && node.Namespace == dom.NSSVG {
		return r.svgProtoForTag(svgTagKey(node.Data))
	}
	if node.Element() && node.Namespace == dom.NSHTML {
		localName := node.Data
		if colon := strings.IndexByte(localName, ':'); colon >= 0 {
			localName = localName[colon+1:]
		}
		interfaceName := htmlTagInterfaces[localName]
		if interfaceName == "" {
			if isValidCustomElementName(localName) {
				interfaceName = "HTMLElement"
			} else {
				interfaceName = "HTMLUnknownElement"
			}
		}
		if prototype := r.iframeInterfacePrototype(interfaceDoc, interfaceName); prototype != nil {
			return prototype
		}
		return r.protoForTag(localName)
	}
	if node.Element() && (node.Namespace != dom.NSHTML || interfaceDoc != nil && interfaceDoc.IsXML) {
		if interfaceDoc != nil {
			if prototype := r.iframeInterfacePrototype(interfaceDoc, "Element"); prototype != nil {
				return prototype
			}
		}
		return r.elementProto
	}
	if node.Type == dom.NodeDocument {
		if node.Doc != nil && node.Doc.IsXML && !node.Doc.IsDOMParserDocument && r.xmlDocumentProto != nil {
			return r.xmlDocumentProto
		}
		return r.documentProto
	}
	if node.Type == dom.NodeDoctype {
		return r.documentTypeProto
	}
	if node.Type == dom.NodeDocumentFragment {
		return r.documentFragmentProto
	}
	if node.Type == dom.NodeText || node.Type == dom.NodeCDATASection {
		return r.textProto
	}
	if node.Type == dom.NodeComment {
		return r.commentProto
	}
	if node.Type == dom.NodeProcessingInstruction {
		return r.processingInstructionProto
	}
	if node.Element() {
		return r.protoForTag(node.Data)
	}
	return r.nodeProto
}

func (r *Runtime) installInterface(iface string, p *goja.Object) {
	switch iface {
	case "HTMLDirectoryElement":
		r.installBoolReflection(p, "compact", "compact")
	case "HTMLFontElement":
		r.installStringReflection(p, "color", "color")
		r.installStringReflection(p, "face", "face")
		r.installStringReflection(p, "size", "size")
	case "HTMLScriptElement":
		r.installURLReflection(p, "src", "src")
		r.installStringReflection(p, "type", "type")
		r.installBoolReflection(p, "async", "async")
		r.installBoolReflection(p, "defer", "defer")
		r.installBoolReflection(p, "noModule", "nomodule")
		_ = p.DefineAccessorProperty("text", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil || !node.Element() || node.Data != "script" {
				return r.vm.ToValue("")
			}
			return r.vm.ToValue(scriptChildText(node))
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil || !node.Element() || node.Data != "script" {
				return goja.Undefined()
			}
			r.setNodeTextContent(node, call.Argument(0).String())
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	case "HTMLBodyElement", "HTMLFrameSetElement":
		r.installWindowReflectingBodyHandlers(p)
	case "HTMLAnchorElement":
		r.installAnchorInterface(p)
	case "HTMLAreaElement":
		r.installAreaInterface(p)
		r.installBoolReflection(p, "noHref", "nohref")
	case "HTMLDListElement":
		r.installBoolReflection(p, "compact", "compact")
	case "HTMLHRElement":
		r.installBoolReflection(p, "noShade", "noshade")
	case "HTMLImageElement":
		r.installImageInterface(p)
		r.installURLReflection(p, "lowsrc", "lowsrc")
	case "HTMLCanvasElement":
		r.installUnsignedReflection(p, "width", "width", 300, nil)
		r.installUnsignedReflection(p, "height", "height", 150, nil)
		_ = p.Set("toDataURL", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return r.jsCanvasToDataURL(call)
		}))
	case "HTMLLinkElement":
		r.installURLReflection(p, "href", "href")
		r.installStringReflection(p, "rel", "rel")
		r.installStringReflection(p, "as", "as")
		r.installStringReflection(p, "media", "media")
		r.installStringReflection(p, "hreflang", "hreflang")
		r.installStringReflection(p, "type", "type")
		r.installStringReflection(p, "sizes", "sizes")
		r.installStringReflection(p, "integrity", "integrity")
		r.installStringReflection(p, "imageSrcset", "imagesrcset")
		r.installStringReflection(p, "imageSizes", "imagesizes")
		r.installCrossOriginReflection(p)
		r.installBoolReflection(p, "disabled", "disabled")
		r.installSheetAccessor(p)
	case "HTMLStyleElement":
		r.installStringReflection(p, "media", "media")
		r.installStringReflection(p, "type", "type")
		r.installStyleDisabledAccessor(p)
		r.installSheetAccessor(p)
	case "HTMLTitleElement":
		_ = p.DefineAccessorProperty("text", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return r.vm.ToValue("")
			}
			return r.vm.ToValue(node.TextContent())
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node != nil {
				r.setNodeTextContent(node, call.Argument(0).String())
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	case "HTMLBaseElement":
		r.installURLReflection(p, "href", "href")
		r.installStringReflection(p, "target", "target")
	case "HTMLDataElement":
		r.installStringReflection(p, "value", "value")
	case "HTMLDetailsElement":
		r.installBoolReflection(p, "open", "open")
		r.installStringReflection(p, "name", "name")
	case "HTMLEmbedElement":
		r.installStringReflection(p, "name", "name")
		r.installURLReflection(p, "src", "src")
		r.installStringReflection(p, "type", "type")
		r.installUnsignedReflection(p, "width", "width", 0, nil)
		r.installUnsignedReflection(p, "height", "height", 0, nil)
	case "HTMLLabelElement":
		r.installStringReflection(p, "htmlFor", "for")
		r.installLabelInterface(p)
	case "HTMLOutputElement":
		r.installFormOwnerReflection(p)
		r.installOutputInterface(p)
	case "HTMLLIElement":
		r.installLongReflection(p, "value", "value", 0)
	case "HTMLMapElement":
		r.installStringReflection(p, "name", "name")
	case "HTMLMetaElement":
		r.installStringReflection(p, "name", "name")
		r.installStringReflection(p, "content", "content")
		r.installStringReflection(p, "httpEquiv", "http-equiv")
		r.installStringReflection(p, "charSet", "charset")
	case "HTMLMeterElement":
		r.installDoubleReflection(p, "value", "value", 0)
		r.installDoubleReflection(p, "min", "min", 0)
		r.installDoubleReflection(p, "max", "max", 1)
		r.installDoubleReflection(p, "low", "low", 0.25)
		r.installDoubleReflection(p, "high", "high", 0.75)
		r.installDoubleReflection(p, "optimum", "optimum", 0.5)
	case "HTMLOListElement":
		r.installBoolReflection(p, "reversed", "reversed")
		r.installLongReflection(p, "start", "start", 1)
		r.installEnumReflection(p, "type", "type", "1", []string{"1", "a", "A", "i", "I"})
		r.installBoolReflection(p, "compact", "compact")
	case "HTMLUListElement", "HTMLMenuElement":
		r.installBoolReflection(p, "compact", "compact")
	case "HTMLModElement":
		r.installURLReflection(p, "cite", "cite")
		r.installStringReflection(p, "dateTime", "datetime")
	case "HTMLOptGroupElement":
		r.installBoolReflection(p, "disabled", "disabled")
		r.installStringReflection(p, "label", "label")
	case "HTMLParamElement":
		r.installStringReflection(p, "name", "name")
		r.installStringReflection(p, "value", "value")
		r.installStringReflection(p, "type", "type")
		r.installStringReflection(p, "valueType", "valuetype")
	case "HTMLProgressElement":
		r.installStringReflection(p, "max", "max")
		r.installStringReflection(p, "value", "value")
	case "HTMLQuoteElement":
		r.installURLReflection(p, "cite", "cite")
	case "HTMLSourceElement":
		r.installURLReflection(p, "src", "src")
		r.installStringReflection(p, "srcset", "srcset")
		r.installStringReflection(p, "sizes", "sizes")
		r.installStringReflection(p, "type", "type")
		r.installStringReflection(p, "media", "media")
	case "HTMLTimeElement":
		r.installStringReflection(p, "dateTime", "datetime")
	case "HTMLTableColElement":
		r.installClampedUnsignedReflection(p, "span", "span", 1, 1, 1000)
		r.installStringReflection(p, "width", "width")
	case "HTMLAudioElement", "HTMLVideoElement":
		r.installMediaElementInterface(p)
		if iface == "HTMLVideoElement" {
			r.installURLReflection(p, "poster", "poster")
		}
	case "HTMLFormElement":
		r.installHTMLFormElementInterface(p)
	case "HTMLButtonElement":
		r.installButtonInterface(p)
		r.installBoolReflection(p, "formNoValidate", "formnovalidate")
		r.installURLReflection(p, "formAction", "formaction")
	case "HTMLFieldSetElement", "HTMLObjectElement", "HTMLSelectElement", "HTMLTextAreaElement":
		r.installFormOwnerReflection(p)
		if iface == "HTMLObjectElement" {
			r.installStringReflection(p, "name", "name")
			r.installURLReflection(p, "data", "data")
			r.installBoolReflection(p, "declare", "declare")
		}
		if iface == "HTMLSelectElement" {
			r.installSelectSelectednessInterface(p)
			r.installSelectCollectionInterface(p)
			_ = p.Set("showPicker", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				node := r.getNode(call.This)
				if node == nil || node.Data != "select" {
					panic(r.vm.NewTypeError("Illegal invocation"))
				}
				r.showPicker(node, true)
				return goja.Undefined()
			}))
		}
		if iface == "HTMLFieldSetElement" {
			r.installStringReflection(p, "name", "name")
			r.installBoolReflection(p, "disabled", "disabled")
			r.installFieldsetInterface(p)
		}
		if iface == "HTMLSelectElement" || iface == "HTMLTextAreaElement" {
			r.installAutocompleteReflection(p, false)
		}
		if iface == "HTMLSelectElement" {
			r.installFormControlValidation(p)
		}
		if iface == "HTMLTextAreaElement" {
			r.installFormControlValidation(p)
			r.installTextControlLengthReflections(p, "HTMLTextAreaElement")
			r.installTextareaValueAccessors(p)
			r.installTextControlSelection(p, false)
			r.installTextareaInterface(p)
		}
	case "HTMLInputElement":
		r.installInputInterface(p)
		r.installAutocompleteReflection(p, false)
		r.installBoolReflection(p, "formNoValidate", "formnovalidate")
		r.installURLReflection(p, "formAction", "formaction")
	case "HTMLOptionElement":
		r.installOptionInterface(p)
	case "HTMLIFrameElement":
		r.installIFrameInterface(p)
		r.installBoolReflection(p, "allowFullscreen", "allowfullscreen")
	case "HTMLFrameElement":
		r.installStringReflection(p, "name", "name")
		r.installURLReflection(p, "src", "src")
		r.installBoolReflection(p, "noResize", "noresize")
		r.installFrameContentAccessors(p)
	case "HTMLSlotElement":
		r.installSlotInterface(p)
	case "HTMLTemplateElement":
		r.installTemplateInterface(p)
	case "HTMLTableElement":
		r.installTableInterface(p)
	case "HTMLTableSectionElement":
		r.installTableSectionInterface(p)
	case "HTMLTableRowElement":
		r.installTableRowInterface(p)
	case "HTMLMarqueeElement":
		r.installMarqueeInterface(p)
	case "HTMLTableCellElement":
		r.installClampedUnsignedReflection(p, "colSpan", "colspan", 1, 1, 1000)
		r.installClampedUnsignedReflection(p, "rowSpan", "rowspan", 1, 0, 65534)
		r.installStringReflection(p, "headers", "headers")
		r.installStringReflection(p, "scope", "scope")
		r.installStringReflection(p, "abbr", "abbr")
		r.installBoolReflection(p, "noWrap", "nowrap")
	}
}

func parseMarqueeNonNegInt(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if s[0] == '+' {
		s = s[1:]
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	v, err := strconv.ParseInt(s[:end], 10, 64)
	if err != nil || v < 0 || v > 2147483647 {
		return 0, false
	}
	return v, true
}

func (r *Runtime) installMarqueeUnsignedReflection(p *goja.Object, prop, attr string, def int64) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(def)
		}
		raw, ok := node.NullAttribute(attr)
		if !ok {
			return r.vm.ToValue(def)
		}
		v, valid := parseMarqueeNonNegInt(raw)
		if !valid {
			return r.vm.ToValue(def)
		}
		return r.vm.ToValue(v)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		v := uint32(call.Argument(0).ToInteger())
		if v > 2147483647 {
			r.setReflectedAttribute(node, attr, strconv.FormatInt(def, 10), true)
			return goja.Undefined()
		}
		r.setReflectedAttribute(node, attr, strconv.FormatUint(uint64(v), 10), true)
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installMarqueeInterface(p *goja.Object) {
	r.installStringReflection(p, "behavior", "behavior")
	r.installStringReflection(p, "bgColor", "bgcolor")
	r.installStringReflection(p, "direction", "direction")
	r.installStringReflection(p, "height", "height")
	r.installStringReflection(p, "width", "width")
	r.installBoolReflection(p, "trueSpeed", "truespeed")
	r.installMarqueeUnsignedReflection(p, "hspace", "hspace", 0)
	r.installMarqueeUnsignedReflection(p, "vspace", "vspace", 0)
	r.installMarqueeUnsignedReflection(p, "scrollAmount", "scrollamount", 6)
	r.installMarqueeUnsignedReflection(p, "scrollDelay", "scrolldelay", 85)

	loopGet := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(-1)
		}
		raw, ok := node.NullAttribute("loop")
		if !ok {
			return r.vm.ToValue(-1)
		}
		v, valid := parseMarqueeNonNegInt(raw)
		if !valid || v == 0 {
			return r.vm.ToValue(-1)
		}
		return r.vm.ToValue(v)
	})
	loopSet := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		v := int32(call.Argument(0).ToInteger())
		if v == 0 || v < -1 {
			panic(r.newDOMExceptionValue("IndexSizeError", "Failed to set the 'loop' property on 'HTMLMarqueeElement': The provided value is not positive or -1."))
		}
		r.setReflectedAttribute(node, "loop", strconv.FormatInt(int64(v), 10), true)
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty("loop", loopGet, loopSet, goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.Set("start", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	_ = p.Set("stop", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
}
