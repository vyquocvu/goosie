package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) newChildProto(parent *goja.Object) *goja.Object {
	p := r.vm.NewObject()
	_ = p.SetPrototype(parent)
	return p
}

func (r *Runtime) defineConstructor(name string, p *goja.Object) *goja.Object {
	r.defineInterfaceToStringTag(name, p)
	if c, ok := r.ifaceCtors[name]; ok {
		return c
	}
	if name == "HTMLElement" || r.isHTMLTagInterface(name) {
		ctor, ok := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
			definition, owner := r.customElementDefinitionForConstructor(call.NewTarget)
			if call.NewTarget == nil || call.NewTarget == r.ifaceCtors[name] {
				panic(r.vm.NewTypeError("Illegal constructor"))
			}
			if definition == nil {
				panic(r.vm.NewTypeError("Illegal constructor"))
			}
			isHTMLElement, mismatch := r.customElementConstructorMatchesInterface(definition, name)
			if mismatch {
				panic(r.vm.NewTypeError("Custom element constructor does not match its element interface"))
			}
			if !isHTMLElement && r.customHTMLElementConstruction == 0 {
				newTargetPrototype, known := r.htmlConstructorNewTargetPrototypes[call.NewTarget]
				primitivePrototype := !known || !isJSObject(newTargetPrototype)
				if name != "HTMLElement" && !primitivePrototype {
					panic(r.vm.NewTypeError("Custom element constructor must inherit the matching HTML element interface"))
				}
				r.applyHTMLConstructorFallbackPrototype(call.This, definition, r.functionRealm(call.NewTarget, definition.constructorRealm), primitivePrototype)
				return call.This
			}
			if !isHTMLElement {
				panic(r.vm.NewTypeError("Custom element constructor must inherit the matching HTML element interface"))
			}
			if r.customHTMLElementConstruction == 0 {
				newTargetPrototype, known := r.htmlConstructorNewTargetPrototypes[call.NewTarget]
				if !known || !isJSObject(newTargetPrototype) {
					r.applyHTMLConstructorFallbackPrototype(call.This, definition, r.functionRealm(call.NewTarget, definition.constructorRealm), true)
				}
				if !r.allocateDirectCustomElement(call.This, definition, owner) {
					panic(r.vm.NewTypeError("Illegal constructor"))
				}
				return call.This
			}
			if len(r.customConstructionNodes) > 0 {
				construction := len(r.customConstructionNodes) - 1
				if construction < len(r.customConstructionAlready) && r.customConstructionAlready[construction] {
					if construction < len(r.customConstructionAllowAdditional) && r.customConstructionAllowAdditional[construction] {
						if !r.allocateDirectCustomElement(call.This, definition, owner) {
							panic(r.vm.NewTypeError("Illegal constructor"))
						}
						return call.This
					}
					panic(r.vm.NewTypeError("This custom element has already been constructed"))
				}
				if construction < len(r.customConstructionAlready) {
					r.customConstructionAlready[construction] = true
				}
				node := r.customConstructionNodes[construction]
				if nid, exists := r.wrapCache[node]; exists {
					if existing := r.nodeWrappers[nid]; existing != nil {
						_ = existing.SetPrototype(call.This.Prototype())
						return existing
					}
					_ = call.This.Set("__nid__", nid)
					r.nodeWrappers[nid] = call.This
				}
			}
			return call.This
		}).(*goja.Object)
		if !ok {
			return nil
		}
		_ = r.vm.Set("__htmlElementConstructor__", ctor)
		_ = r.vm.Set("__htmlElementConstructorName__", name)
		_, _ = r.vm.RunString(`Object.defineProperty(__htmlElementConstructor__, "name", { value: __htmlElementConstructorName__, configurable: true })`)
		_ = r.vm.Set("__htmlElementConstructor__", nil)
		_ = r.vm.Set("__htmlElementConstructorName__", nil)
		_ = ctor.Set("prototype", p)
		_ = p.Set("constructor", ctor)
		var htmlConstructor *goja.Object
		functionPrototype := r.vm.Get("Function").ToObject(r.vm).Get("prototype").ToObject(r.vm)
		defaultHasInstance := functionPrototype.GetSymbol(goja.SymHasInstance)
		ordinaryHasInstance := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			constructor, ok := call.This.(*goja.Object)
			if !ok {
				return r.vm.ToValue(false)
			}
			prototype, ok := constructor.Get("prototype").(*goja.Object)
			if !ok {
				panic(r.vm.NewTypeError("Function has non-object prototype in instanceof check"))
			}
			instance, ok := call.Argument(0).(*goja.Object)
			if !ok {
				return r.vm.ToValue(false)
			}
			for current := instance.Prototype(); current != nil; current = current.Prototype() {
				if current == prototype {
					return r.vm.ToValue(true)
				}
			}
			return r.vm.ToValue(false)
		})
		proxyValue := r.vm.ToValue(r.vm.NewProxy(ctor, &goja.ProxyTrapConfig{
			GetSym: func(target *goja.Object, property *goja.Symbol, _ goja.Value) goja.Value {
				if property != goja.SymHasInstance {
					return target.GetSymbol(property)
				}
				hasInstance := inheritedSymbolValue(target, property)
				if hasInstance == nil || goja.IsUndefined(hasInstance) || !hasInstance.StrictEquals(defaultHasInstance) {
					return hasInstance
				}
				return ordinaryHasInstance
			},
			Construct: func(target *goja.Object, arguments []goja.Value, newTarget *goja.Object) *goja.Object {
				if newTarget == nil || newTarget == htmlConstructor {
					panic(r.vm.NewTypeError("Illegal constructor"))
				}
				definition, _ := r.customElementDefinitionForConstructor(newTarget)
				if definition == nil {
					panic(r.vm.NewTypeError("Illegal constructor"))
				}
				matches, mismatch := r.customElementConstructorMatchesInterface(definition, name)
				if mismatch {
					panic(r.vm.NewTypeError("Custom element constructor does not match its element interface"))
				}
				prototypeValue := newTarget.Get("prototype")
				primitivePrototype := !isJSObject(prototypeValue)
				if !matches && !(r.customHTMLElementConstruction == 0 && (name == "HTMLElement" || definition.extends != "" && primitivePrototype)) {
					panic(r.vm.NewTypeError("Custom element constructor must inherit the matching HTML element interface"))
				}
				constructor, ok := goja.AssertConstructor(target)
				if !ok {
					panic(r.vm.NewTypeError("Illegal constructor"))
				}
				allocationTarget := r.prepareHTMLConstructorNewTarget(newTarget, prototypeValue, definition)
				defer r.clearHTMLConstructorNewTarget(allocationTarget)
				instance, err := constructor(allocationTarget, arguments...)
				if err != nil {
					panic(err)
				}
				if primitivePrototype {
					r.applyHTMLConstructorFallbackPrototype(instance, definition, r.functionRealm(newTarget, definition.constructorRealm), true)
				}
				return instance
			},
		})).ToObject(r.vm)
		htmlConstructor = proxyValue
		_ = p.Set("constructor", htmlConstructor)
		r.ifaceCtors[name] = htmlConstructor
		_ = r.vm.Set(name, htmlConstructor)
		return htmlConstructor
	}
	if name == "Document" {
		ctor, ok := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
			doc := dom.NewDocument()
			doc.IsXML = true
			doc.CharacterSet = "UTF-8"
			doc.ContentType = "application/xml"
			r.setDetachedDocumentURL(doc, "about:blank")
			value := r.wrapDetachedDocument(doc)
			if object, ok := value.(*goja.Object); ok {
				_ = object.SetPrototype(r.documentProto)
				return object
			}
			return r.vm.NewObject()
		}).(*goja.Object)
		if !ok {
			return nil
		}
		_ = ctor.Set("prototype", p)
		_ = p.Set("constructor", ctor)
		r.ifaceCtors[name] = ctor
		_ = r.vm.Set(name, ctor)
		return ctor
	}
	if name == "DocumentFragment" {
		ctor, ok := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
			doc := r.domDoc
			if doc == nil {
				doc = dom.NewDocument()
				doc.IsXML = true
			}
			value := r.wrapNode(doc.NewDocumentFragment())
			if object, ok := value.(*goja.Object); ok {
				return object
			}
			return r.vm.NewObject()
		}).(*goja.Object)
		if !ok {
			return nil
		}
		_ = ctor.Set("prototype", p)
		_ = p.Set("constructor", ctor)
		r.ifaceCtors[name] = ctor
		_ = r.vm.Set(name, ctor)
		return ctor
	}
	_ = r.vm.Set("__ifaceProto__", p)
	v, err := r.vm.RunString(`(function(proto) {
		var C = function ` + name + `() {
			if (new.target) throw new TypeError("Failed to construct '` + name + `': Illegal constructor");
			throw new TypeError("Illegal constructor");
		};
		Object.defineProperty(C, 'prototype', { value: proto, writable: false, enumerable: false, configurable: false });
		Object.defineProperty(proto, 'constructor', { value: C, writable: true, enumerable: false, configurable: true });
		return C;
	})(__ifaceProto__)`)
	_ = r.vm.Set("__ifaceProto__", nil)
	if err != nil || v == nil {
		return nil
	}
	ctor := v.ToObject(r.vm)
	r.ifaceCtors[name] = ctor
	_ = r.vm.Set(name, v)
	return ctor
}

func (r *Runtime) defineConstructibleNodeConstructor(name string, p *goja.Object, factory func(goja.FunctionCall) goja.Value) {
	r.defineInterfaceToStringTag(name, p)
	msg := "Failed to construct '" + name + "': Please use the 'new' operator, this DOM object constructor cannot be called as a function."
	_ = r.vm.Set("__ctorProto__", p)
	_ = r.vm.Set("__ctorFactory__", r.vm.ToValue(factory))
	_ = r.vm.Set("__ctorMsg__", msg)
	v, err := r.vm.RunString(`(function(proto, factory, msg) {
		var C = function ` + name + `() {
			if (!new.target) throw new TypeError(msg);
			return factory.apply(null, arguments);
		};
		Object.defineProperty(C, 'prototype', { value: proto, writable: false, enumerable: false, configurable: false });
		Object.defineProperty(proto, 'constructor', { value: C, writable: true, enumerable: false, configurable: true });
		return C;
	})(__ctorProto__, __ctorFactory__, __ctorMsg__)`)
	_ = r.vm.Set("__ctorProto__", nil)
	_ = r.vm.Set("__ctorFactory__", nil)
	_ = r.vm.Set("__ctorMsg__", nil)
	if err != nil || v == nil {
		return
	}
	ctor := v.ToObject(r.vm)
	r.ifaceCtors[name] = ctor
	_ = r.vm.Set(name, v)
}

func isJSObject(value goja.Value) bool {
	_, ok := value.(*goja.Object)
	return ok
}

type htmlConstructorTargetKey struct {
	target    *goja.Object
	prototype goja.Value
}

func (r *Runtime) prepareHTMLConstructorNewTarget(newTarget *goja.Object, prototypeValue goja.Value, definition *customElementDefinition) *goja.Object {
	key := htmlConstructorTargetKey{target: newTarget, prototype: prototypeValue}
	if r.htmlConstructorNewTargetCache == nil {
		r.htmlConstructorNewTargetCache = make(map[htmlConstructorTargetKey]*goja.Object)
	}
	if cached, ok := r.htmlConstructorNewTargetCache[key]; ok {
		if r.htmlConstructorNewTargetDepth == nil {
			r.htmlConstructorNewTargetDepth = make(map[*goja.Object]int)
		}
		r.htmlConstructorNewTargetDepth[cached]++
		if r.iframeImportedFunctionAliases == nil {
			r.iframeImportedFunctionAliases = make(map[*goja.Object]*goja.Object)
		}
		r.iframeImportedFunctionAliases[cached] = newTarget
		if r.iframeImportedFunctionRealms == nil {
			r.iframeImportedFunctionRealms = make(map[*goja.Object]*Runtime)
		}
		r.iframeImportedFunctionRealms[cached] = r.functionRealm(newTarget, definition.constructorRealm)
		if r.htmlConstructorNewTargetPrototypes == nil {
			r.htmlConstructorNewTargetPrototypes = make(map[*goja.Object]goja.Value)
		}
		r.htmlConstructorNewTargetPrototypes[cached] = prototypeValue
		return cached
	}
	allocationTarget := r.vm.ToValue(r.vm.NewProxy(newTarget, &goja.ProxyTrapConfig{
		Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
			if property == "prototype" {
				return prototypeValue
			}
			return newTarget.Get(property)
		},
		GetSym: func(_ *goja.Object, property *goja.Symbol, _ goja.Value) goja.Value {
			return inheritedSymbolValue(newTarget, property)
		},
		Set: func(_ *goja.Object, property string, value goja.Value, _ goja.Value) bool {
			return newTarget.Set(property, value) == nil
		},
		Has: func(_ *goja.Object, property string) bool {
			return newTarget.Get(property) != nil && !goja.IsUndefined(newTarget.Get(property))
		},
	})).ToObject(r.vm)
	if r.iframeImportedFunctionAliases == nil {
		r.iframeImportedFunctionAliases = make(map[*goja.Object]*goja.Object)
	}
	r.iframeImportedFunctionAliases[allocationTarget] = newTarget
	if r.iframeImportedFunctionRealms == nil {
		r.iframeImportedFunctionRealms = make(map[*goja.Object]*Runtime)
	}
	r.iframeImportedFunctionRealms[allocationTarget] = r.functionRealm(newTarget, definition.constructorRealm)
	if r.htmlConstructorNewTargetPrototypes == nil {
		r.htmlConstructorNewTargetPrototypes = make(map[*goja.Object]goja.Value)
	}
	r.htmlConstructorNewTargetPrototypes[allocationTarget] = prototypeValue
	r.htmlConstructorNewTargetCache[key] = allocationTarget
	if r.htmlConstructorNewTargetDepth == nil {
		r.htmlConstructorNewTargetDepth = make(map[*goja.Object]int)
	}
	r.htmlConstructorNewTargetDepth[allocationTarget] = 1
	return allocationTarget
}

func (r *Runtime) clearHTMLConstructorNewTarget(allocationTarget *goja.Object) {
	if depth := r.htmlConstructorNewTargetDepth[allocationTarget]; depth > 1 {
		r.htmlConstructorNewTargetDepth[allocationTarget] = depth - 1
		return
	}
	delete(r.htmlConstructorNewTargetDepth, allocationTarget)
	delete(r.iframeImportedFunctionAliases, allocationTarget)
	delete(r.iframeImportedFunctionRealms, allocationTarget)
	delete(r.htmlConstructorNewTargetPrototypes, allocationTarget)
}

func (r *Runtime) isHTMLTagInterface(name string) bool {
	for _, iface := range htmlTagInterfaces {
		if iface == name {
			return true
		}
	}
	return false
}

func (r *Runtime) defineInterfaceToStringTag(name string, proto *goja.Object) {
	if proto == nil || name == "" {
		return
	}
	_ = r.vm.Set("__goosieInterfacePrototype__", proto)
	_ = r.vm.Set("__goosieInterfaceName__", name)
	_, _ = r.vm.RunString(`Object.defineProperty(__goosieInterfacePrototype__, Symbol.toStringTag, {
		value: __goosieInterfaceName__, configurable: true
	});`)
	_ = r.vm.Set("__goosieInterfacePrototype__", nil)
	_ = r.vm.Set("__goosieInterfaceName__", nil)
}

var htmlTagInterfaces = map[string]string{
	"a": "HTMLAnchorElement", "area": "HTMLAreaElement", "audio": "HTMLAudioElement", "base": "HTMLBaseElement",
	"body": "HTMLBodyElement", "br": "HTMLBRElement", "button": "HTMLButtonElement",
	"canvas": "HTMLCanvasElement", "caption": "HTMLTableCaptionElement", "data": "HTMLDataElement", "datalist": "HTMLDataListElement", "del": "HTMLModElement", "details": "HTMLDetailsElement", "div": "HTMLDivElement", "dl": "HTMLDListElement", "embed": "HTMLEmbedElement", "form": "HTMLFormElement",
	"head": "HTMLHeadElement", "hr": "HTMLHRElement", "html": "HTMLHtmlElement",
	"h1": "HTMLHeadingElement", "h2": "HTMLHeadingElement", "h3": "HTMLHeadingElement", "h4": "HTMLHeadingElement", "h5": "HTMLHeadingElement", "h6": "HTMLHeadingElement",
	"iframe": "HTMLIFrameElement", "img": "HTMLImageElement", "input": "HTMLInputElement", "ins": "HTMLModElement",
	"label": "HTMLLabelElement", "legend": "HTMLLegendElement", "li": "HTMLLIElement", "link": "HTMLLinkElement", "fieldset": "HTMLFieldSetElement",
	"map": "HTMLMapElement", "marquee": "HTMLMarqueeElement", "menu": "HTMLMenuElement", "meta": "HTMLMetaElement", "meter": "HTMLMeterElement", "ol": "HTMLOListElement", "optgroup": "HTMLOptGroupElement", "option": "HTMLOptionElement",
	"object": "HTMLObjectElement", "output": "HTMLOutputElement", "p": "HTMLParagraphElement", "picture": "HTMLPictureElement", "pre": "HTMLPreElement", "script": "HTMLScriptElement",
	"param": "HTMLParamElement", "progress": "HTMLProgressElement", "q": "HTMLQuoteElement", "blockquote": "HTMLQuoteElement",
	"select": "HTMLSelectElement", "source": "HTMLSourceElement", "span": "HTMLSpanElement", "style": "HTMLStyleElement", "template": "HTMLTemplateElement", "time": "HTMLTimeElement",
	"table": "HTMLTableElement", "tbody": "HTMLTableSectionElement", "td": "HTMLTableCellElement", "textarea": "HTMLTextAreaElement", "col": "HTMLTableColElement", "colgroup": "HTMLTableColElement",
	"tfoot": "HTMLTableSectionElement", "th": "HTMLTableCellElement", "thead": "HTMLTableSectionElement", "title": "HTMLTitleElement", "tr": "HTMLTableRowElement", "track": "HTMLTrackElement",
	"ul": "HTMLUListElement", "video": "HTMLVideoElement", "dialog": "HTMLDialogElement",
	"frame":    "HTMLFrameElement",
	"frameset": "HTMLFrameSetElement",
	"slot":     "HTMLSlotElement",
	"dir":      "HTMLDirectoryElement",
	"font":     "HTMLFontElement",
}

func (r *Runtime) protoForTag(tag string) *goja.Object {
	if p, ok := r.tagProtos[tag]; ok {
		return p
	}
	iface := htmlTagInterfaces[tag]
	if iface == "" {
		if tag != strings.ToLower(tag) || !isHTMLStandardElementName(tag) && dom.Lookup(tag) == dom.AtomUnknown && !strings.Contains(tag, "-") {
			r.tagProtos[tag] = r.unknownElementProto
			return r.unknownElementProto
		}
		r.tagProtos[tag] = r.htmlElementProto
		return r.htmlElementProto
	}
	if constructor := r.ifaceCtors[iface]; constructor != nil {
		if prototype, ok := constructor.Get("prototype").(*goja.Object); ok {
			r.tagProtos[tag] = prototype
			return prototype
		}
	}
	p := r.vm.NewObject()
	_ = p.SetPrototype(r.htmlElementProto)
	r.tagProtos[tag] = p
	r.installInterface(iface, p)
	r.defineConstructor(iface, p)
	return p
}

func (r *Runtime) hasInterface(name string) bool {
	return r.ifaceCtors[name] != nil || r.isHTMLTagInterface(name)
}

func (r *Runtime) installLazyHTMLInterfaceGlobals() {
	seen := make(map[string]bool)
	for _, iface := range htmlTagInterfaces {
		if seen[iface] {
			continue
		}
		seen[iface] = true
		name := iface
		if r.ifaceCtors[name] != nil {
			continue
		}
		global := r.vm.GlobalObject()
		if existing := global.Get(name); existing != nil && !goja.IsUndefined(existing) {
			continue
		}
		if r.lazyHTMLInterfaces == nil {
			r.lazyHTMLInterfaces = make(map[string]bool)
		}
		r.lazyHTMLInterfaces[name] = true
		_ = global.DefineAccessorProperty(name, r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			delete(r.lazyHTMLInterfaces, name)
			r.ensureHTMLInterfaceConstructor(name)
			constructor := r.ifaceCtors[name]
			if constructor == nil {
				return goja.Undefined()
			}
			_ = global.DefineDataProperty(name, constructor, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
			return constructor
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			delete(r.lazyHTMLInterfaces, name)
			_ = global.DefineDataProperty(name, call.Argument(0), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}

func (r *Runtime) ensureHTMLInterfaceConstructor(name string) {
	if r.ifaceCtors[name] != nil {
		return
	}
	for tag, interfaceName := range htmlTagInterfaces {
		if interfaceName == name {
			r.protoForTag(tag)
			if r.ifaceCtors[name] != nil {
				return
			}
		}
	}
}
