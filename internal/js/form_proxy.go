package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) installFormActionReflection(proto *goja.Object) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.HasAttribute("action") || node.GetAttribute("action") == "" {
			if documentURL := r.documentURL(); documentURL != nil {
				return r.vm.ToValue(documentURL.String())
			}
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(r.resolveURLString(node.GetAttribute("action")))
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil {
			node.SetAttribute("action", call.Argument(0).String())
			r.notifyMutation()
		}
		return goja.Undefined()
	})
	_ = proto.DefineAccessorProperty("action", getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) newHTMLFormElementProxy(target *goja.Object, form *dom.Node) *goja.Object {
	controls := func() []*dom.Node { return r.listedFormControls(form) }
	pastNames := make(map[string][]*dom.Node)
	radioLists := make(map[string]goja.Value)
	itemsForName := func(name string) []*dom.Node {
		current := controls()
		for _, node := range current {
			if !node.Element() {
				continue
			}
			for _, key := range []string{node.GetAttribute("name"), node.GetAttribute("id")} {
				if key != "" {
					seen := false
					for _, old := range pastNames[key] {
						seen = seen || old == node
					}
					if !seen {
						pastNames[key] = append(pastNames[key], node)
					}
				}
			}
		}
		items := findNamedCollectionItems(current, name)
		if len(items) != 0 {
			return items
		}
		for _, old := range pastNames[name] {
			for _, node := range current {
				if old == node {
					items = append(items, old)
					break
				}
			}
		}
		return items
	}
	namedValue := func(name string) goja.Value {
		items := itemsForName(name)
		if len(items) == 0 {
			return nil
		}
		if len(items) == 1 {
			return r.wrapNode(items[0])
		}
		if list := radioLists[name]; list != nil {
			return list
		}
		list := r.newLiveRadioNodeList(func() []*dom.Node { return itemsForName(name) })
		radioLists[name] = list
		return list
	}
	getIndex := func(index int) goja.Value {
		nodes := controls()
		if index >= 0 && index < len(nodes) {
			return r.wrapNode(nodes[index])
		}
		return goja.Undefined()
	}
	proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(target *goja.Object, property string, _ goja.Value) goja.Value {
			if isCanonicalIndex(property) {
				index, _ := strconv.Atoi(property)
				return getIndex(index)
			}
			if formTargetHasOwn(target, property) && !formNamedOverridesInternal(property) {
				return target.Get(property)
			}
			if value := namedValue(property); value != nil {
				return value
			}
			return target.Get(property)
		},
		GetIdx: func(_ *goja.Object, index int, _ goja.Value) goja.Value { return getIndex(index) },
		Has: func(target *goja.Object, property string) bool {
			if isCanonicalIndex(property) {
				index, _ := strconv.Atoi(property)
				return index >= 0 && index < len(controls())
			}
			return target.Get(property) != nil && !goja.IsUndefined(target.Get(property)) || namedValue(property) != nil
		},
		HasIdx: func(_ *goja.Object, index int) bool { return index >= 0 && index < len(controls()) },
		GetOwnPropertyDescriptorIdx: func(_ *goja.Object, index int) goja.PropertyDescriptor {
			nodes := controls()
			if index < 0 || index >= len(nodes) {
				return goja.PropertyDescriptor{}
			}
			return goja.PropertyDescriptor{Value: r.wrapNode(nodes[index]), Writable: goja.FLAG_FALSE, Enumerable: goja.FLAG_TRUE, Configurable: goja.FLAG_TRUE}
		},
		OwnKeys: func(_ *goja.Object) *goja.Object {
			keys := make([]interface{}, 0, len(controls()))
			for index := range controls() {
				keys = append(keys, strconv.Itoa(index))
			}
			return r.vm.NewArray(keys...)
		},
		DeletePropertyIdx: func(_ *goja.Object, _ int) bool { return false },
		GetOwnPropertyDescriptor: func(target *goja.Object, property string) goja.PropertyDescriptor {
			if formTargetHasOwn(target, property) {
				return goja.PropertyDescriptor{}
			}
			if value := namedValue(property); value != nil {
				return goja.PropertyDescriptor{Value: value, Writable: goja.FLAG_FALSE, Enumerable: goja.FLAG_FALSE, Configurable: goja.FLAG_TRUE}
			}
			return goja.PropertyDescriptor{}
		},
		Set: func(target *goja.Object, property string, value goja.Value, _ goja.Value) bool {
			if (!formTargetHasOwn(target, property) || formNamedOverridesInternal(property)) && namedValue(property) != nil {
				return false
			}
			return target.Set(property, value) == nil
		},
		DeleteProperty: func(target *goja.Object, property string) bool {
			if (!formTargetHasOwn(target, property) || formNamedOverridesInternal(property)) && namedValue(property) != nil {
				return false
			}
			return target.Delete(property) == nil
		},
		DefineProperty: func(target *goja.Object, property string, descriptor goja.PropertyDescriptor) bool {
			if (!formTargetHasOwn(target, property) || formNamedOverridesInternal(property)) && namedValue(property) != nil {
				return false
			}
			if descriptor.IsAccessor() {
				return target.DefineAccessorProperty(property, descriptor.Getter, descriptor.Setter, descriptor.Configurable, descriptor.Enumerable) == nil
			}
			return target.DefineDataProperty(property, descriptor.Value, descriptor.Writable, descriptor.Configurable, descriptor.Enumerable) == nil
		},
	})
	return r.vm.ToValue(proxy).(*goja.Object)
}

func formNamedOverridesInternal(property string) bool {
	switch property {
	case "__nid__", "nodeType", "showPopover", "hidePopover", "togglePopover":
		return true
	default:
		return false
	}
}

func formTargetHasOwn(target *goja.Object, name string) bool {
	for _, own := range target.GetOwnPropertyNames() {
		if own == name {
			return true
		}
	}
	return false
}

func (r *Runtime) installFormOwnerReflection(proto *goja.Object) {
	_ = proto.DefineAccessorProperty("form", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if owner := r.formOwner(r.getNode(call.This)); owner != nil {
			return r.wrapNode(owner)
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) installAutocompleteReflection(proto *goja.Object, form bool) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		value := strings.ToLower(strings.Join(strings.Fields(node.GetAttribute("autocomplete")), " "))
		if form {
			if value == "on" || value == "off" {
				return r.vm.ToValue(value)
			}
			return r.vm.ToValue("on")
		}
		if node.Data == "input" && strings.EqualFold(node.GetAttribute("type"), "hidden") {
			return r.vm.ToValue("")
		}
		if validAutocompleteTokens(value) {
			return r.vm.ToValue(value)
		}
		return r.vm.ToValue("")
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil {
			node.SetAttribute("autocomplete", call.Argument(0).String())
			r.notifyMutation()
		}
		return goja.Undefined()
	})
	_ = proto.DefineAccessorProperty("autocomplete", getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func validAutocompleteTokens(value string) bool {
	if value == "on" || value == "off" {
		return true
	}
	tokens := strings.Fields(value)
	if len(tokens) == 0 || len(tokens) > 5 {
		return false
	}
	i := 0
	if strings.HasPrefix(tokens[i], "section-") && len(tokens[i]) > len("section-") {
		i++
	}
	if i < len(tokens) && (tokens[i] == "shipping" || tokens[i] == "billing") {
		i++
	}
	if i < len(tokens) && autocompleteContactHint(tokens[i]) {
		i++
	}
	if i >= len(tokens) || !autocompleteField(tokens[i]) {
		return false
	}
	i++
	if i < len(tokens) && tokens[i] == "webauthn" {
		i++
	}
	return i == len(tokens)
}
