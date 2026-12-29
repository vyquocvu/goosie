package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) installParentNodeAccessors() {
	prototypes := []*goja.Object{r.elementProto, r.documentProto, r.documentFragmentProto}
	for _, proto := range prototypes {
		_ = proto.Set("replaceChildren", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return r.jsReplaceChildren(call)
		}))
		_ = proto.DefineAccessorProperty("children", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			var sr *dom.ShadowRoot
			if node == nil {
				_, sr = r.shadowRootFromValue(call.This)
				if sr == nil {
					return r.newLiveHTMLCollectionMatching(func() []*dom.Node { return nil })
				}
			}
			return r.newLiveHTMLCollectionMatching(func() []*dom.Node {
				var result []*dom.Node
				first := nodeFirstChild(node, sr)
				for child := first; child != nil; child = child.NextSibling {
					if child.Element() {
						result = append(result, child)
					}
				}
				return result
			})
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

		for _, name := range []string{"firstElementChild", "lastElementChild"} {
			name := name
			_ = proto.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				node := r.getNode(call.This)
				var sr *dom.ShadowRoot
				if node == nil {
					_, sr = r.shadowRootFromValue(call.This)
					if sr == nil {
						return goja.Null()
					}
				}
				var found *dom.Node
				for child := nodeFirstChild(node, sr); child != nil; child = child.NextSibling {
					if !child.Element() {
						continue
					}
					found = child
					if name == "firstElementChild" {
						break
					}
				}
				return r.wrapNode(found)
			}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
		}

		_ = proto.DefineAccessorProperty("childElementCount", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			var sr *dom.ShadowRoot
			if node == nil {
				_, sr = r.shadowRootFromValue(call.This)
				if sr == nil {
					return r.vm.ToValue(0)
				}
			}
			count := 0
			for child := nodeFirstChild(node, sr); child != nil; child = child.NextSibling {
				if child.Element() {
					count++
				}
			}
			return r.vm.ToValue(count)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	for _, name := range []string{"nextElementSibling", "previousElementSibling"} {
		name := name
		_ = r.elementProto.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Null()
			}
			sibling := node.NextSibling
			if name == "previousElementSibling" {
				sibling = node.PrevSibling
			}
			for sibling != nil && !sibling.Element() {
				if name == "nextElementSibling" {
					sibling = sibling.NextSibling
				} else {
					sibling = sibling.PrevSibling
				}
			}
			return r.wrapNode(sibling)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
}

func thisNID(call goja.FunctionCall) int {
	obj, ok := call.This.(*goja.Object)
	if !ok || obj == nil {
		return 0
	}
	v := obj.Get("__nid__")
	if v == nil || goja.IsUndefined(v) {
		return 0
	}
	return int(v.ToInteger())
}

func (r *Runtime) innerHTMLLive(nid int) string {
	node := r.nodeRegistry[nid]
	if node == nil {
		return ""
	}
	if node.IsHTMLTemplate() {
		node = node.TemplateContent()
	}
	return r.serializeChildren(node)
}

func documentSetInnerHTML(r *Runtime, nid int, html string, forceHTMLFragment ...bool) {
	if fn, ok := goja.AssertFunction(r.vm.Get("document").ToObject(r.vm).Get("__setInnerHTML__")); ok {
		args := []goja.Value{r.vm.ToValue(nid), r.vm.ToValue(html)}
		if len(forceHTMLFragment) > 0 && forceHTMLFragment[0] {
			args = append(args, r.vm.ToValue(true))
		}
		if _, err := fn(goja.Undefined(), args...); err != nil {
			panic(err)
		}
	}
}

func (r *Runtime) installHTMLElementAccessors() {
	p := r.htmlElementProto
	r.installLongReflection(p, "headingOffset", "headingoffset", 0)
	r.installBoolReflection(p, "headingReset", "headingreset")
	r.installKeywordReflection(p, "inputMode", "inputmode", []string{"none", "text", "tel", "url", "email", "numeric", "decimal", "search"}, "")
	r.installKeywordReflection(p, "enterKeyHint", "enterkeyhint", []string{"enter", "done", "go", "next", "previous", "search", "send"}, "")
	r.installEnumeratedReflection(p, "autocapitalize", "autocapitalize", map[string]string{
		"off": "none", "none": "none", "on": "sentences", "sentences": "sentences",
		"words": "words", "characters": "characters",
	}, "sentences")
	datasetProto := r.vm.NewObject()
	r.defineConstructor("DOMStringMap", datasetProto)
	_ = r.vm.Set("__datasetProto__", datasetProto)
	_ = p.DefineAccessorProperty("draggable", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		return r.vm.ToValue(dom.IsDraggable(node))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		value := "false"
		if call.Argument(0).ToBoolean() {
			value = "true"
		}
		r.setReflectedAttribute(node, "draggable", value, true)
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.DefineAccessorProperty("contentEditable", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		return r.vm.ToValue(dom.ContentEditableState(node))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		oldValue, hadOld := node.GetAttributeNS("", "contenteditable")
		value := call.Argument(0).String()
		switch {
		case value == "" || asciiEqualFold(value, "true"):
			node.SetAttribute("contenteditable", "true")
		case asciiEqualFold(value, "false"):
			node.SetAttribute("contenteditable", "false")
		case asciiEqualFold(value, "plaintext-only"):
			node.SetAttribute("contenteditable", "plaintext-only")
		case asciiEqualFold(value, "inherit"):
			node.RemoveAttribute("contenteditable")
		default:
			panic(r.domError("SyntaxError", "The value provided is not a valid contentEditable value."))
		}
		newValue, hasNew := node.GetAttributeNS("", "contenteditable")
		r.notifyCustomElementAttributeChanged(node, "contenteditable", oldValue, hadOld, newValue, hasNew, "")
		if oldValue != newValue || hadOld != hasNew {
			r.notifyMutation()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.DefineAccessorProperty("isContentEditable", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(dom.IsContentEditable(r.getNode(call.This)))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.installInlineStyleAccessor(p)

	_ = r.vm.Set("__htmlProto__", r.elementProto)
	_, _ = r.vm.RunString(`(function(datasetProto) {
		Object.defineProperty(__htmlProto__, 'dataset', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return {};
				if (!document.__datasetSupported__(nid)) return undefined;
				var map = document.__getDataset__(nid);
				Object.setPrototypeOf(map, datasetProto);
				var toAttr = function(k) {
					return 'data-' + String(k).replace(/[A-Z]/g, function(c) {
						return '-' + c.toLowerCase();
					});
				};
				var toKey = function(attr) {
					var suffix = attr.slice(5), out = '';
					for (var i = 0; i < suffix.length; i++) {
						var c = suffix.charAt(i);
						if (c === '-' && i + 1 < suffix.length && /[a-z]/.test(suffix.charAt(i + 1))) {
							out += suffix.charAt(++i).toUpperCase();
						} else {
							out += c;
						}
					}
					return out;
				};
				return new Proxy(map, {
					get: function(t, k) {
						if (typeof k !== 'string') return t[k];
						var cur = t[k];
						if (cur !== undefined) return cur;
						if (k === '__nid__') return nid;
						var attr = toAttr(k);
						if (toKey(attr) !== k) return undefined;
						var v = document.__getDatasetAttr__(nid, attr);
						return v === null ? undefined : v;
					},
					ownKeys: function(t) {
						return Reflect.ownKeys(t).filter(function(k) { return k !== '__nid__'; });
					},
					getOwnPropertyDescriptor: function(t, k) {
						if (k === '__nid__') return undefined;
						return Reflect.getOwnPropertyDescriptor(t, k);
					},
					set: function(t, k, v) {
						if (typeof k !== 'string' || k === '__nid__') return true;
						if (/-[a-z]/.test(k)) {
							throw new DOMException("The dataset property name contains a hyphen followed by a lowercase ASCII letter.", 'SyntaxError');
						}
						if (/[\u0000\t\n\f\r ]/.test(k)) {
							throw new DOMException("The dataset property name produces an invalid attribute name.", 'InvalidCharacterError');
						}
						document.__setDatasetAttr__(map, nid, toAttr(k), String(v));
						return true;
					},
					deleteProperty: function(t, k) {
						if (typeof k !== 'string' || k === '__nid__') return Reflect.deleteProperty(t, k);
						var attr = toAttr(k);
						if (toKey(attr) !== k) return Reflect.deleteProperty(t, k);
						document.__deleteDatasetAttr__(nid, attr);
						return Reflect.deleteProperty(t, k);
					}
				});
			},
			configurable: true,
			enumerable: true
		});
	})(__datasetProto__);`)
	_ = r.vm.Set("__htmlProto__", nil)
	_ = r.vm.Set("__datasetProto__", nil)

	r.installStringReflection(p, "title", "title")
	r.installStringReflection(p, "lang", "lang")
	r.installEnumReflection(p, "dir", "dir", "", []string{"ltr", "rtl", "auto"})
	_ = p.DefineAccessorProperty("translate", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		for curr := node; curr != nil; curr = curr.Parent {
			if !curr.Element() || !curr.HasAttribute("translate") {
			} else {
				value := curr.GetAttribute("translate")
				if value == "" || asciiEqualFold(value, "yes") {
					return r.vm.ToValue(true)
				}
				if asciiEqualFold(value, "no") {
					return r.vm.ToValue(false)
				}
			}
			if curr.Parent != nil && curr.Parent.ShadowRoot != nil {
				for child := curr.Parent.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
					if child == curr {
						return r.vm.ToValue(true)
					}
				}
			}
		}
		return r.vm.ToValue(true)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		value := "no"
		if call.Argument(0).ToBoolean() {
			value = "yes"
		}
		r.setReflectedAttribute(node, "translate", value, true)
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.installStringReflection(p, "accessKey", "accesskey")
	_ = p.DefineAccessorProperty("spellcheck", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(true)
		}
		value := strings.ToLower(node.GetAttribute("spellcheck"))
		return r.vm.ToValue(value != "false")
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if node := r.getNode(call.This); node != nil {
			value := "false"
			if call.Argument(0).ToBoolean() {
				value = "true"
			}
			r.setReflectedAttribute(node, "spellcheck", value, true)
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.DefineAccessorProperty("innerText", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(r.innerText(node))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setInnerText(node, innerTextSetterValue(call))
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.DefineAccessorProperty("outerText", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(r.innerText(node))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setOuterText(node, innerTextSetterValue(call))
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.installBoolReflection(p, "hidden", "hidden")
	r.installBoolReflection(p, "autofocus", "autofocus")
	r.installBoolReflection(p, "inert", "inert")
	r.installTabIndexReflection(p)
}

func defaultTabIndex(node *dom.Node) int64 {
	if node == nil || !node.Element() {
		return -1
	}
	if dom.IsContentEditable(node) {
		return 0
	}
	switch node.Data {
	case "a", "area":
		if node.HasAttribute("href") {
			return 0
		}
	case "input":
		if !strings.EqualFold(node.GetAttribute("type"), "hidden") {
			return 0
		}
	case "button", "select", "textarea", "summary", "iframe", "object", "embed":
		return 0
	case "audio", "video":
		if node.HasAttribute("controls") {
			return 0
		}
	}
	return -1
}

func (r *Runtime) installTabIndexReflection(p *goja.Object) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(int64(-1))
		}
		if node.HasAttribute("tabindex") {
			if v, ok := parseHTMLInteger(node.GetAttribute("tabindex")); ok {
				return r.vm.ToValue(v)
			}
		}
		return r.vm.ToValue(defaultTabIndex(node))
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setReflectedAttribute(node, "tabindex", strconv.FormatInt(call.Argument(0).ToInteger(), 10), true)
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty("tabIndex", getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func asciiEqualFold(value, keyword string) bool {
	if len(value) != len(keyword) {
		return false
	}
	for i := range value {
		c := value[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != keyword[i] {
			return false
		}
	}
	return true
}
