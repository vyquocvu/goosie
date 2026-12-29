package js

import (
	"math"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) installSelectSelectednessInterface(proto *goja.Object) {
	r.installBoolReflection(proto, "disabled", "disabled")
	r.installBoolReflection(proto, "multiple", "multiple")
	r.installBoolReflection(proto, "required", "required")
	r.installStringReflection(proto, "name", "name")
	r.installUnsignedReflection(proto, "size", "size", 0, nil)
	_ = proto.DefineAccessorProperty("type", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil && node.HasAttribute("multiple") {
			return r.vm.ToValue("select-multiple")
		}
		return r.vm.ToValue("select-one")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = proto.DefineAccessorProperty("selectedIndex", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		selectNode := r.getNode(call.This)
		if selectNode == nil {
			return r.vm.ToValue(-1)
		}
		dom.NormalizeSelectSelectedness(selectNode)
		for i, option := range dom.SelectOptions(selectNode) {
			if option.OptionSelected() {
				return r.vm.ToValue(i)
			}
		}
		return r.vm.ToValue(-1)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		selectNode := r.getNode(call.This)
		if selectNode == nil {
			return goja.Undefined()
		}
		index := call.Argument(0).ToInteger()
		options := dom.SelectOptions(selectNode)
		for i, option := range options {
			option.SetOptionSelected(int64(i) == index, int64(i) == index)
		}
		selectNode.SelectNoSelection = index < 0 || index >= int64(len(options))
		r.updateSelectSelectedContent(selectNode)
		r.notifyMutation()
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("value", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		selectNode := r.getNode(call.This)
		if selectNode == nil {
			return r.vm.ToValue("")
		}
		dom.NormalizeSelectSelectedness(selectNode)
		for _, option := range dom.SelectOptions(selectNode) {
			if option.OptionSelected() {
				return r.vm.ToValue(optionValue(option))
			}
		}
		return r.vm.ToValue("")
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		selectNode := r.getNode(call.This)
		if selectNode == nil {
			return goja.Undefined()
		}
		value := call.Argument(0).String()
		var match *dom.Node
		for _, option := range dom.SelectOptions(selectNode) {
			option.SetOptionSelected(false, false)
			if match == nil && optionValue(option) == value {
				match = option
			}
		}
		if match != nil {
			match.SetOptionSelected(true, true)
		} else {
			selectNode.SelectNoSelection = true
		}
		r.updateSelectSelectedContent(selectNode)
		r.notifyMutation()
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.Set("item", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		selectNode := r.getNode(call.This)
		if selectNode == nil {
			return goja.Null()
		}
		index := int(call.Argument(0).ToInteger())
		options := dom.SelectOptions(selectNode)
		if index < 0 || index >= len(options) {
			return goja.Null()
		}
		return r.wrapNode(options[index])
	}))
}

func optionValue(option *dom.Node) string {
	if option == nil {
		return ""
	}
	if option.HasAttribute("value") {
		return option.GetAttribute("value")
	}
	return normalizeHTMLOptionText(option.TextContent())
}

func normalizeHTMLOptionText(text string) string {
	return dom.NormalizeOptionText(text)
}

func (r *Runtime) installOptionInterface(proto *goja.Object) {
	r.installBoolReflection(proto, "disabled", "disabled")
	r.installBoolReflection(proto, "defaultSelected", "selected")
	_ = proto.DefineAccessorProperty("form", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		return r.wrapNode(r.formOwner(dom.NearestSelect(node)))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = proto.DefineAccessorProperty("label", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		if node.HasAttribute("label") {
			return r.vm.ToValue(node.GetAttribute("label"))
		}
		return r.vm.ToValue(normalizeHTMLOptionText(node.TextContent()))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil {
			node.SetAttribute("label", call.Argument(0).String())
			r.notifyMutation()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("selected", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(false)
		}
		if selectNode := dom.NearestSelect(node); selectNode != nil {
			dom.NormalizeSelectSelectedness(selectNode)
		}
		return r.vm.ToValue(node.OptionSelected())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil {
			node.SetOptionSelected(call.Argument(0).ToBoolean(), true)
			if selectNode := dom.NearestSelect(node); selectNode != nil {
				r.updateSelectSelectedContent(selectNode)
			}
			r.notifyMutation()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("value", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		if node.HasAttribute("value") {
			return r.vm.ToValue(node.GetAttribute("value"))
		}
		return r.vm.ToValue(normalizeHTMLOptionText(node.TextContent()))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil {
			node.SetAttribute("value", call.Argument(0).String())
			r.notifyMutation()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = proto.DefineAccessorProperty("index", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		selectNode := dom.NearestSelect(node)
		for i, option := range dom.SelectOptions(selectNode) {
			if option == node {
				return r.vm.ToValue(i)
			}
		}
		return r.vm.ToValue(0)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = proto.DefineAccessorProperty("text", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(normalizeHTMLOptionText(node.TextContent()))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil {
			r.setNodeTextContent(node, call.Argument(0).String())
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installAreaInterface(p *goja.Object) {
	r.installHyperlinkURLInterface(p)
	r.installStringReflection(p, "alt", "alt")
	r.installStringReflection(p, "coords", "coords")
	r.installStringReflection(p, "target", "target")
	r.installStringReflection(p, "download", "download")
	r.installStringReflection(p, "ping", "ping")
	r.installStringReflection(p, "rel", "rel")
	r.installStringReflection(p, "referrerPolicy", "referrerpolicy")
	r.installStringReflection(p, "hreflang", "hreflang")
	r.installStringReflection(p, "type", "type")
	r.installEnumReflection(p, "shape", "shape", "rect", []string{"rect", "circle", "poly", "default"})
}

func (r *Runtime) installMediaElementInterface(p *goja.Object) {
	r.installURLReflection(p, "src", "src")
	r.installNullableStringReflection(p, "crossOrigin", "crossorigin")
	r.installEnumReflection(p, "preload", "preload", "auto", []string{"none", "metadata", "auto"})
	r.installBoolReflection(p, "autoplay", "autoplay")
	r.installBoolReflection(p, "loop", "loop")
	r.installBoolReflection(p, "controls", "controls")
	r.installBoolReflection(p, "defaultMuted", "muted")
	r.installMediaElementConstructor(p)
}

func (r *Runtime) installMediaElementConstructor(p *goja.Object) {
	if r.ifaceCtors["HTMLMediaElement"] == nil {
		mediaProto := r.vm.NewObject()
		_ = mediaProto.SetPrototype(r.htmlElementProto)
		r.installMediaNetworkState(mediaProto)
		ctor := r.defineConstructor("HTMLMediaElement", mediaProto)
		_ = ctor.Set("NETWORK_EMPTY", r.vm.ToValue(0))
		_ = ctor.Set("NETWORK_IDLE", r.vm.ToValue(1))
		_ = ctor.Set("NETWORK_LOADING", r.vm.ToValue(2))
		_ = ctor.Set("NETWORK_NO_SOURCE", r.vm.ToValue(3))
		_ = ctor.Set("HAVE_NOTHING", r.vm.ToValue(0))
		_ = ctor.Set("HAVE_METADATA", r.vm.ToValue(1))
		_ = ctor.Set("HAVE_CURRENT_DATA", r.vm.ToValue(2))
		_ = ctor.Set("HAVE_FUTURE_DATA", r.vm.ToValue(3))
		_ = ctor.Set("HAVE_ENOUGH_DATA", r.vm.ToValue(4))
	}
	_ = p.DefineAccessorProperty("networkState", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.Element() || (node.Data != "audio" && node.Data != "video") {
			return r.vm.ToValue(0)
		}
		return r.vm.ToValue(r.mediaNetworkState(node))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installMediaNetworkState(p *goja.Object) {
	_ = p.DefineAccessorProperty("networkState", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.Element() || (node.Data != "audio" && node.Data != "video") {
			return r.vm.ToValue(0)
		}
		return r.vm.ToValue(r.mediaNetworkState(node))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installButtonInterface(p *goja.Object) {
	r.installFormControlValidation(p)
	r.installFormOwnerReflection(p)
	r.installBoolReflection(p, "autofocus", "autofocus")
	r.installBoolReflection(p, "disabled", "disabled")
	r.installBoolReflection(p, "formNoValidate", "formnovalidate")
	r.installStringReflection(p, "name", "name")
	r.installStringReflection(p, "value", "value")
	r.installStringReflection(p, "formTarget", "formtarget")
	r.installURLReflection(p, "formAction", "formaction")
	r.installEnumReflection(p, "type", "type", "submit", []string{"submit", "reset", "button"})
	r.installEnumReflection(p, "formEnctype", "formenctype", "application/x-www-form-urlencoded", []string{
		"application/x-www-form-urlencoded", "multipart/form-data", "text/plain",
	})
	r.installEnumReflection(p, "formMethod", "formmethod", "get", []string{"get", "post", "dialog"})
}

func (r *Runtime) installCrossOriginReflection(p *goja.Object) {
	_ = p.DefineAccessorProperty("crossOrigin", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.HasAttribute("crossorigin") {
			return goja.Null()
		}
		if strings.EqualFold(node.GetAttribute("crossorigin"), "use-credentials") {
			return r.vm.ToValue("use-credentials")
		}
		return r.vm.ToValue("anonymous")
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		if v := call.Argument(0); goja.IsNull(v) || goja.IsUndefined(v) {
			r.setReflectedAttribute(node, "crossorigin", "", false)
		} else {
			r.setReflectedAttribute(node, "crossorigin", v.String(), true)
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installNullableStringReflection(p *goja.Object, prop, attr string) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.HasAttribute(attr) {
			return goja.Null()
		}
		return r.vm.ToValue(node.GetAttribute(attr))
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		value := call.Argument(0)
		if goja.IsNull(value) || goja.IsUndefined(value) {
			r.setReflectedAttribute(node, attr, "", false)
		} else {
			r.setReflectedAttribute(node, attr, value.String(), true)
		}
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installDoubleReflection(p *goja.Object, prop, attr string, def float64) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.HasAttribute(attr) {
			return r.vm.ToValue(def)
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(node.GetAttribute(attr)), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return r.vm.ToValue(def)
		}
		return r.vm.ToValue(value)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		value := call.Argument(0).ToFloat()
		raw := strconv.FormatFloat(value, 'f', -1, 64)
		r.setReflectedAttribute(node, attr, raw, true)
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installWindowReflectingBodyHandlers(p *goja.Object) {
	reflected := map[string]bool{
		"blur": true, "error": true, "focus": true, "load": true,
		"resize": true, "scroll": true,
	}
	for _, typ := range windowEventHandlerTypes {
		reflected[typ] = true
	}
	for typ := range reflected {
		name := "on" + typ
		typ := typ
		_ = p.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil || !r.nodeHasBrowsingContext(node) {
				return goja.Null()
			}
			return r.vm.GlobalObject().Get("on" + typ)
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node != nil && r.nodeHasBrowsingContext(node) {
				_ = r.vm.GlobalObject().Set("on"+typ, call.Argument(0))
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}

func (r *Runtime) installTemplateInterface(p *goja.Object) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		return r.wrapNode(node.TemplateContent())
	})
	_ = p.DefineAccessorProperty("content", getter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installAssignedSlotAccessor(p *goja.Object) {
	_ = p.DefineAccessorProperty("assignedSlot", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		slot := node.AssignedSlot()
		if slot == nil {
			return goja.Null()
		}
		return r.wrapNode(slot)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installSlotInterface(p *goja.Object) {
	r.installStringReflection(p, "name", "name")
	_ = p.Set("assignedNodes", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Data != "slot" {
			return newJSArray(r.vm, nil)
		}
		assigned := node.AssignedNodes()
		flatten := len(call.Arguments) > 0 && call.Arguments[0] != nil && !goja.IsNull(call.Arguments[0]) && call.Arguments[0].ToObject(r.vm).Get("flatten").ToBoolean()
		if flatten {
			assigned = r.flattenAssignedNodes(node, assigned)
		}
		return r.wrapNodeList(assigned)
	})
	_ = p.Set("assignedElements", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Data != "slot" {
			return newJSArray(r.vm, nil)
		}
		assigned := node.AssignedNodes()
		flatten := len(call.Arguments) > 0 && call.Arguments[0] != nil && !goja.IsNull(call.Arguments[0]) && call.Arguments[0].ToObject(r.vm).Get("flatten").ToBoolean()
		if flatten {
			assigned = r.flattenAssignedNodes(node, assigned)
		}
		var elements []*dom.Node
		for _, n := range assigned {
			if n.Element() {
				elements = append(elements, n)
			}
		}
		return r.wrapNodeList(elements)
	})
	_ = p.Set("assign", func(call goja.FunctionCall) goja.Value {
		slot := r.getNode(call.This)
		if slot == nil || slot.Data != "slot" {
			return goja.Undefined()
		}
		host, shadow := slot.ShadowHost()
		if host == nil || shadow == nil || shadow.SlotAssignment != "manual" {
			panic(r.vm.NewTypeError("slot.assign is only available for manual slot assignment"))
		}
		assigned := make([]*dom.Node, 0, len(call.Arguments))
		seen := make(map[*dom.Node]bool, len(call.Arguments))
		for _, argument := range call.Arguments {
			n := r.getNode(argument)
			if n == nil || n.Parent != host {
				panic(r.vm.NewTypeError("slot.assign arguments must be direct children of the host"))
			}
			if seen[n] {
				continue
			}
			seen[n] = true
			assigned = append(assigned, n)
		}
		if shadow.ManualSlots == nil {
			shadow.ManualSlots = make(map[*dom.Node][]*dom.Node)
		}
		for other, nodes := range shadow.ManualSlots {
			remaining := make([]*dom.Node, 0, len(nodes))
			for _, n := range nodes {
				if !seen[n] {
					remaining = append(remaining, n)
				}
			}
			if len(remaining) == 0 {
				delete(shadow.ManualSlots, other)
			} else {
				shadow.ManualSlots[other] = remaining
			}
		}
		shadow.ManualSlots[slot] = assigned
		r.notifyMutation()
		return goja.Undefined()
	})
}

func (r *Runtime) wrapNodeList(nodes []*dom.Node) goja.Value {
	values := make([]goja.Value, len(nodes))
	for i, node := range nodes {
		values[i] = r.wrapNode(node)
	}
	return newJSArray(r.vm, values)
}

func (r *Runtime) flattenAssignedNodes(slot *dom.Node, assigned []*dom.Node) []*dom.Node {
	if len(assigned) == 0 {
		assigned = slot.ChildNodes()
	}
	var result []*dom.Node
	for _, n := range assigned {
		if n.Element() && n.Data == "slot" {
			nested := n.AssignedNodes()
			if len(nested) == 0 {
				nested = n.ChildNodes()
			}
			result = append(result, r.flattenAssignedNodes(n, nested)...)
		} else {
			result = append(result, n)
		}
	}
	return result
}

func (r *Runtime) setReflectedAttribute(node *dom.Node, attr, value string, present bool) {
	if node == nil {
		return
	}
	oldValue, hadOld := node.NullAttribute(attr)
	beforeDetailsOpen := node.Data == "details" && attr == "open" && hadOld
	if present {
		node.SetAttribute(attr, value)
	} else {
		node.RemoveAttribute(attr)
	}
	canvasResized := isCanvasDimensionAttribute(node, attr)
	if canvasResized {
		r.resetCanvasForAttribute(node)
	}
	r.RefreshInputPatternMismatch(node)
	newValue, hasNew := node.NullAttribute(attr)
	if node.Data == "details" && attr == "open" && beforeDetailsOpen != hasNew {
		r.detailsOpenChanged(node, beforeDetailsOpen, hasNew, nil)
	}
	if node.Data == "details" && attr == "name" && (oldValue != newValue || hadOld != hasNew) {
		r.detailsNameChanged(node)
	}
	r.notifyCustomElementAttributeChanged(node, attr, oldValue, hadOld, newValue, hasNew, "")
	var old *string
	if hadOld {
		old = &oldValue
	}
	if present {
		r.notifyAttributeMutation(node, "", attr, old)
	} else if hadOld {
		r.notifyAttributeMutation(node, "", attr, old)
	}
	if hadOld != hasNew || oldValue != newValue || canvasResized {
		r.notifyMutation()
	}
}
