package js

import (
	"strconv"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) setupHTMLFormCollectionInterfaces() {
	if r.htmlFormControlsCollectionProto != nil {
		return
	}
	r.htmlCollectionProto = r.vm.NewObject()
	r.installLiveCollectionProto(r.htmlCollectionProto)
	_ = r.htmlCollectionProto.Set("namedItem", func(call goja.FunctionCall) goja.Value {
		fns := r.liveFns(call.This)
		if fns == nil || fns.named == nil {
			return goja.Null()
		}
		return fns.named(call.Argument(0).String())
	})
	_ = r.vm.Set("__htmlCollectionProto__", r.htmlCollectionProto)
	_, _ = r.vm.RunString(`Object.defineProperty(__htmlCollectionProto__, Symbol.iterator, {value: Array.prototype[Symbol.iterator], configurable: true, writable: true})`)
	_ = r.vm.Set("__htmlCollectionProto__", nil)
	r.htmlFormControlsCollectionProto = r.newChildProto(r.htmlCollectionProto)
	r.radioNodeListProto = r.newChildProto(r.ensureCollectionProto())
	r.defineInterfaceToStringTag("HTMLCollection", r.htmlCollectionProto)
	r.defineInterfaceToStringTag("HTMLFormControlsCollection", r.htmlFormControlsCollectionProto)
	r.defineInterfaceToStringTag("RadioNodeList", r.radioNodeListProto)
	r.defineConstructor("NodeList", r.ensureCollectionProto())
	r.defineConstructor("RadioNodeList", r.radioNodeListProto)
	r.defineConstructor("HTMLCollection", r.htmlCollectionProto)
	r.defineConstructor("HTMLFormControlsCollection", r.htmlFormControlsCollectionProto)
	_ = r.documentProto.Set("getElementsByName", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		documentNode := r.getNode(call.This)
		if documentNode == nil || documentNode.Type != dom.NodeDocument || documentNode.Doc == nil || len(call.Arguments) == 0 {
			return r.newLiveNodeListMatching(func() []*dom.Node { return nil })
		}
		name := call.Argument(0).String()
		return r.newLiveNodeListMatching(func() []*dom.Node {
			var nodes []*dom.Node
			documentNode.Doc.Node.Walk(func(node *dom.Node) bool {
				if node.Element() && node.GetAttribute("name") == name {
					nodes = append(nodes, node)
				}
				return true
			})
			return nodes
		})
	}))

	_ = r.documentProto.DefineAccessorProperty("forms", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Type != dom.NodeDocument {
			return r.newLiveHTMLCollectionMatching(func() []*dom.Node { return nil })
		}
		if r.documentFormCollections == nil {
			r.documentFormCollections = make(map[*dom.Node]*goja.Object)
		}
		if collection := r.documentFormCollections[node]; collection != nil {
			return collection
		}
		matches := func() []*dom.Node {
			return collectByTagInSubtree(node, "form")
		}
		collection := r.newLiveHTMLCollectionMatching(matches).(*goja.Object)
		proxy := r.vm.NewProxy(collection, &goja.ProxyTrapConfig{
			Get: func(target *goja.Object, property string, _ goja.Value) goja.Value {
				if isCanonicalIndex(property) {
					index, _ := strconv.Atoi(property)
					forms := matches()
					if index >= 0 && index < len(forms) {
						return r.wrapNode(forms[index])
					}
					return goja.Undefined()
				}
				if value := target.Get(property); value != nil && !goja.IsUndefined(value) {
					return value
				}
				if form := findNamedCollectionItem(matches(), property); form != nil && form.Data == "form" {
					return r.wrapNode(form)
				}
				return goja.Undefined()
			},
			GetIdx: func(_ *goja.Object, index int, _ goja.Value) goja.Value {
				forms := matches()
				if index >= 0 && index < len(forms) {
					return r.wrapNode(forms[index])
				}
				return goja.Undefined()
			},
			Has: func(target *goja.Object, property string) bool {
				if isCanonicalIndex(property) {
					index, _ := strconv.Atoi(property)
					return index >= 0 && index < len(matches())
				}
				if value := target.Get(property); value != nil && !goja.IsUndefined(value) {
					return true
				}
				form := findNamedCollectionItem(matches(), property)
				return form != nil && form.Data == "form"
			},
			HasIdx: func(_ *goja.Object, index int) bool {
				return index >= 0 && index < len(matches())
			},
		})
		collection = r.vm.ToValue(proxy).(*goja.Object)
		r.documentFormCollections[node] = collection
		return collection
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) installHTMLFormElementInterface(proto *goja.Object) {
	r.installStringReflection(proto, "acceptCharset", "accept-charset")
	r.installStringReflection(proto, "name", "name")
	r.installStringReflection(proto, "target", "target")
	r.installStringReflection(proto, "rel", "rel")
	r.installFormActionReflection(proto)
	r.installEnumReflection(proto, "enctype", "enctype", "application/x-www-form-urlencoded", []string{"application/x-www-form-urlencoded", "multipart/form-data", "text/plain"})
	r.installEnumReflection(proto, "method", "method", "get", []string{"get", "post", "dialog"})
	r.installBoolReflection(proto, "noValidate", "novalidate")
	r.installAutocompleteReflection(proto, true)
	checkValidity := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		form := r.getNode(call.This)
		return r.vm.ToValue(r.checkFormValidity(form))
	})
	_ = proto.Set("checkValidity", checkValidity)
	_ = proto.Set("reportValidity", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		form := r.getNode(call.This)
		return r.vm.ToValue(r.checkFormValidityWithReport(form, true))
	}))
	_ = proto.Set("requestSubmit", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		form := r.getNode(call.This)
		if len(call.Arguments) == 0 || goja.IsNull(call.Argument(0)) || goja.IsUndefined(call.Argument(0)) {
			r.requestSubmit(form, nil)
			return goja.Undefined()
		}
		submitter := r.getNode(call.Argument(0))
		if !isSubmitButton(submitter) {
			panic(r.vm.NewTypeError("The specified element is not a submit button."))
		}
		if r.formOwner(submitter) != form && !formHasListedControl(r, form, submitter) {
			panic(r.domError("NotFoundError", "The specified element is not owned by this form."))
		}
		r.requestSubmit(form, submitter)
		return goja.Undefined()
	}))
	_ = proto.Set("submit", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		form := r.getNode(call.This)
		if form != nil && form.IsConnected() {
			r.navigateFormTarget(form, nil)
		}
		return goja.Undefined()
	}))
	_ = proto.Set("reset", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.resetForm(r.getNode(call.This))
		return goja.Undefined()
	}))
	_ = proto.DefineAccessorProperty("elements", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		form := r.getNode(call.This)
		if form == nil {
			return goja.Null()
		}
		if r.formElementCollections == nil {
			r.formElementCollections = make(map[*dom.Node]*goja.Object)
		}
		if collection := r.formElementCollections[form]; collection != nil {
			return collection
		}
		matches := func() []*dom.Node {
			return r.listedFormControls(form)
		}
		collection := r.newLiveFormControlsCollection(matches).(*goja.Object)
		r.formElementCollections[form] = collection
		return collection
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = proto.DefineAccessorProperty("length", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		form := r.getNode(call.This)
		return r.vm.ToValue(len(r.listedFormControls(form)))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) installFieldsetInterface(proto *goja.Object) {
	r.installFormControlValidation(proto)
	_ = proto.DefineAccessorProperty("type", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if fieldset := r.getNode(call.This); fieldset != nil && fieldset.Data == "fieldset" {
			return r.vm.ToValue("fieldset")
		}
		return goja.Undefined()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = proto.DefineAccessorProperty("elements", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		fieldset := r.getNode(call.This)
		if fieldset == nil || fieldset.Data != "fieldset" {
			return r.newLiveHTMLCollectionMatching(func() []*dom.Node { return nil })
		}
		if r.fieldsetElements == nil {
			r.fieldsetElements = make(map[*dom.Node]*goja.Object)
		}
		if collection := r.fieldsetElements[fieldset]; collection != nil {
			return collection
		}
		matches := func() []*dom.Node {
			var elements []*dom.Node
			for child := fieldset.FirstChild; child != nil; child = child.NextSibling {
				child.Walk(func(node *dom.Node) bool {
					if isListedFormElement(node) || r.isFormAssociatedCustomElement(node) {
						elements = append(elements, node)
					}
					return true
				})
			}
			return elements
		}
		collection, _ := r.newLiveHTMLCollectionMatching(matches).(*goja.Object)
		r.fieldsetElements[fieldset] = collection
		return collection
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}
