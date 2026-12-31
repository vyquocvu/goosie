package js

import (
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

func (r *Runtime) installInputInterface(p *goja.Object) {
	_ = p.Set("showPicker", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Data != "input" {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		r.showPicker(node, false)
		return goja.Undefined()
	}))
	r.installInputValueAccessors(p)
	r.installTextControlSelection(p, true)
	r.installInputStepping(p)
	r.installInputNumericValue(p)

	r.installStringReflection(p, "defaultValue", "value")
	r.installStringReflection(p, "name", "name")
	r.installStringReflection(p, "placeholder", "placeholder")
	r.installStringReflection(p, "alt", "alt")
	r.installStringReflection(p, "min", "min")
	r.installStringReflection(p, "max", "max")
	r.installStringReflection(p, "step", "step")
	r.installStringReflection(p, "pattern", "pattern")
	_ = p.DefineAccessorProperty("src", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.HasAttribute("src") {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(r.resolveURLString(node.GetAttribute("src")))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		raw := call.Argument(0).String()
		r.setReflectedAttribute(node, "src", raw, true)
		if dom.IsImageInput(node) {
			r.startImageLoad(node, raw)
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	for _, dim := range []string{"width", "height"} {
		dim := dim
		_ = p.DefineAccessorProperty(dim, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil || !dom.IsImageInput(node) {
				return r.vm.ToValue(0)
			}
			return r.vm.ToValue(r.inputImageDimension(node, dim))
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Undefined()
			}
			v := call.Argument(0).ToInteger()
			if v < 0 {
				v = 0
			}
			r.setReflectedAttribute(node, dim, strconv.FormatInt(v, 10), true)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	_ = p.DefineAccessorProperty("list", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || node.Data != "input" || node.Doc == nil {
			return goja.Null()
		}
		listID := node.GetAttribute("list")
		if listID == "" {
			return goja.Null()
		}
		list := node.Doc.ElementByID(listID)
		if list == nil || list.Namespace != dom.NSHTML || list.Data != "datalist" {
			return goja.Null()
		}
		return r.wrapNode(list)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.DefineAccessorProperty("labels", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		return r.newLiveNodeListMatching(func() []*dom.Node {
			if node == nil || node.Doc == nil {
				return nil
			}
			var labels []*dom.Node
			r.walkNodeTreeScope(node, func(candidate *dom.Node) bool {
				if candidate.Data == "label" && r.labelControl(candidate) == node {
					labels = append(labels, candidate)
				}
				return true
			})
			return labels
		})
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	_ = p.DefineAccessorProperty("type", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("text")
		}
		return r.vm.ToValue(inputType(node))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		raw := call.Argument(0).String()
		r.setReflectedAttribute(node, "type", raw, true)
		if node.IsConnected() {
			r.maybeLoadImageInput(node, true)
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.installBoolReflection(p, "defaultChecked", "checked")
	r.installBoolReflection(p, "disabled", "disabled")
	r.installBoolReflection(p, "required", "required")
	r.installBoolReflection(p, "multiple", "multiple")
	r.installBoolReflection(p, "readOnly", "readonly")

	r.installTextControlLengthReflections(p, "HTMLInputElement")
	r.installUnsignedReflection(p, "size", "size", 20, func(v int64) (int64, *goja.Object) {
		if v == 0 {
			return 0, r.domError("IndexSizeError", "Failed to set the 'size' property on 'HTMLInputElement': The value provided is 0, which is an invalid size.")
		}
		if v < 0 {
			return 20, nil
		}
		return v, nil
	})

	r.installFormOwnerReflection(p)
	r.installFormControlValidation(p)
}

func inputTypeSupportsReadonly(typ string) bool {
	switch typ {
	case "text", "search", "tel", "url", "email", "password", "date", "month", "week", "time", "datetime-local", "number":
		return true
	default:
		return false
	}
}

func (r *Runtime) showPicker(node *dom.Node, isSelect bool) {
	if dom.IsFormControlDisabled(node) || (!isSelect && node.HasAttribute("readonly") && inputTypeSupportsReadonly(inputType(node))) {
		panic(r.domError("InvalidStateError", "The form control is not mutable"))
	}
	if !r.sameOriginWithTopLevel() && (isSelect || inputType(node) != "file" && inputType(node) != "color") {
		panic(r.domError("SecurityError", "The picker is not available to a cross-origin frame"))
	}
	if !r.HasTransientUserActivation() {
		panic(r.domError("NotAllowedError", "The picker requires transient user activation"))
	}
	if isSelect && !r.nodeIsRendered(node) {
		panic(r.domError("NotSupportedError", "The select element is not being rendered"))
	}
	if !isSelect && inputType(node) == "file" {
		r.requestFilePicker(node)
	}
	if isSelect {
		node.PickerOpen = true
		r.notifyMutation()
	}
	r.SetTransientUserActivation(false)
}

func (r *Runtime) nodeIsRendered(node *dom.Node) bool {
	if node == nil || !node.IsConnected() {
		return false
	}
	for current := node; current != nil && current.Element(); current = current.Parent {
		values := r.computedValuesStyleOnly(current)
		if strings.EqualFold(strings.TrimSpace(values["display"]), "none") ||
			strings.EqualFold(strings.TrimSpace(values["content-visibility"]), "hidden") {
			return false
		}
	}
	return true
}

func (r *Runtime) documentDomainSandboxed() bool {
	frame := r.iframeParentFrame
	if frame == nil || !frame.HasAttribute("sandbox") {
		return false
	}
	for _, token := range strings.FieldsFunc(frame.GetAttribute("sandbox"), func(ch rune) bool {
		return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f'
	}) {
		if strings.EqualFold(token, "allow-same-origin") {
			return false
		}
	}
	return true
}

func parseDocumentDomain(value string) (string, bool) {
	if value == "" || strings.TrimSpace(value) != value {
		return "", false
	}
	u, err := url.Parse("http://" + value)
	if err != nil || u.Host == "" || u.User != nil || u.Port() != "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		host = strings.ToLower(ascii)
	} else {
		return "", false
	}
	return host, host != ""
}

func validDocumentDomainSuffix(candidate, host string) bool {
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		host = strings.ToLower(ascii)
	} else {
		return false
	}
	if candidate == "" || host == "" {
		return false
	}
	if candidate == host {
		return true
	}
	if net.ParseIP(candidate) != nil || net.ParseIP(host) != nil || !strings.HasSuffix(host, "."+candidate) {
		return false
	}
	publicSuffix, _ := publicsuffix.PublicSuffix(host)
	if candidate == publicSuffix {
		return false
	}
	return strings.HasSuffix(candidate, "."+publicSuffix)
}

func inputType(node *dom.Node) string {
	if node == nil {
		return "text"
	}
	raw, _ := node.NullAttribute("type")
	t := asciiLowerString(strings.TrimSpace(raw))
	for _, valid := range inputTypeValues {
		if valid == t {
			return t
		}
	}
	return "text"
}

func parseDimensionAttribute(s string) (int64, bool) {
	n, ok := parseHTMLInteger(s)
	return n, ok && n >= 0 && n <= math.MaxUint32
}

func (r *Runtime) inputImageDimension(node *dom.Node, dim string) int64 {
	attr, attrOK := parseDimensionAttribute(node.GetAttribute(dim))
	st := r.imageStates[node]
	loaded := st != nil && st.status == imageLoaded
	w, h := int64(0), int64(0)
	if loaded {
		w, h = int64(st.naturalW), int64(st.naturalH)
	}
	hidden := !node.IsConnected() || r.computedValuesStyleOnly(node)["display"] == "none"
	if hidden {
		if dim == "width" {
			if attrOK {
				return attr
			}
			return w
		}
		if attrOK {
			return attr
		}
		return h
	}
	if dim == "width" {
		if attrOK {
			return attr
		}
		if hv, hOK := parseDimensionAttribute(node.GetAttribute("height")); hOK && w > 0 {
			return hv * w / max(int64(1), h)
		}
		return w
	}
	if attrOK {
		return attr
	}
	if wv, wOK := parseDimensionAttribute(node.GetAttribute("width")); wOK && h > 0 {
		return wv * h / max(int64(1), w)
	}
	return h
}

func (r *Runtime) maybeLoadImageInput(node *dom.Node, force bool) {
	if !dom.IsImageInput(node) || !node.HasAttribute("src") {
		return
	}
	if !force {
		if st := r.imageStates[node]; st != nil && st.status != imageIdle {
			return
		}
	}
	r.startImageLoad(node, node.GetAttribute("src"))
}

func (r *Runtime) installTextControlLengthReflections(proto *goja.Object, interfaceName string) {
	for _, property := range []struct{ name, attribute string }{
		{name: "maxLength", attribute: "maxlength"},
		{name: "minLength", attribute: "minlength"},
	} {
		property := property
		r.installUnsignedReflection(proto, property.name, property.attribute, -1, func(v int64) (int64, *goja.Object) {
			if v < 0 {
				message := "Failed to set the '" + property.name + "' property on '" + interfaceName + "': The value provided is negative."
				return 0, r.domError("IndexSizeError", message)
			}
			return v, nil
		})
	}
}

var inputTypeValues = []string{
	"hidden", "text", "search", "tel", "url", "email", "password", "date",
	"month", "week", "time", "datetime-local", "number", "range", "color",
	"checkbox", "radio", "file", "submit", "image", "reset", "button",
}

func (r *Runtime) installInputValueAccessors(p *goja.Object) {
	_ = p.DefineAccessorProperty("indeterminate", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		return r.vm.ToValue(node != nil && node.Data == "input" && node.InputIndeterminate)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if node := r.getNode(call.This); node != nil && node.Data == "input" {
			next := call.Argument(0).ToBoolean()
			if node.InputIndeterminate != next {
				node.InputIndeterminate = next
				r.notifyMutation()
			}
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.vm.Set("__inputProto__", p)
	_, _ = r.vm.RunString(`
		Object.defineProperty(__inputProto__, 'checked', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return false;
				return document.__getChecked__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setChecked__(nid, !!v);
			},
			configurable: true,
			enumerable: true
		});
		Object.defineProperty(__inputProto__, 'value', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return '';
				return document.__getValue__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setValue__(nid, v === null || v === undefined ? '' : String(v));
			},
			configurable: true,
			enumerable: true
		});
	`)
	_ = r.vm.Set("__inputProto__", nil)
}

func (r *Runtime) installTextareaValueAccessors(p *goja.Object) {
	valueGet := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(node.InputControlValue())
	})
	valueSet := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		before := node.InputControlValue()
		node.SetInputControlValue(strings.ReplaceAll(call.Argument(0).String(), "\r", ""), true)
		node.ValueChangedByUser = false
		if before != node.InputControlValue() {
			r.resetTextSelectionAfterValueSet(node, node.InputControlValue())
		}
		if before != node.InputControlValue() {
			r.notifyMutation()
		}
		return goja.Undefined()
	})
	defaultGet := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(node.TextContent())
	})
	defaultSet := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setNodeTextContent(node, call.Argument(0).String())
		node.SyncInputControlValueFromAttribute()
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty("value", valueGet, valueSet, goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.DefineAccessorProperty("defaultValue", defaultGet, defaultSet, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installTextareaInterface(p *goja.Object) {
	r.installStringReflection(p, "name", "name")
	_ = p.DefineAccessorProperty("type", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue("textarea")
	}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.installBoolReflection(p, "disabled", "disabled")
	r.installBoolReflection(p, "readOnly", "readonly")
	r.installBoolReflection(p, "required", "required")
	_ = p.DefineAccessorProperty("textLength", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(0)
		}
		return r.vm.ToValue(len(utf16.Encode([]rune(node.InputControlValue()))))
	}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.installPositiveUnsignedReflection(p, "cols", "cols", 20)
	r.installPositiveUnsignedReflection(p, "rows", "rows", 2)
	r.installStringReflection(p, "wrap", "wrap")
}

func (r *Runtime) installOutputInterface(p *goja.Object) {
	r.installStringReflection(p, "name", "name")
	r.installFormControlValidation(p)
	_ = p.DefineAccessorProperty("labels", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		return r.newLiveNodeListMatching(func() []*dom.Node {
			if node == nil || node.Doc == nil {
				return nil
			}
			var labels []*dom.Node
			r.walkNodeTreeScope(node, func(candidate *dom.Node) bool {
				if candidate.Data == "label" && r.labelControl(candidate) == node {
					labels = append(labels, candidate)
				}
				return true
			})
			return labels
		})
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = p.DefineAccessorProperty("type", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue("output")
	}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.DefineAccessorProperty("htmlFor", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		return r.tokenListObject(node, "for")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	valueGet := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(node.TextContent())
	})
	valueSet := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		node.OutputDefaultValueOverride = node.OutputDefaultValue()
		node.OutputDefaultValueOverrideSet = true
		r.setNodeTextContent(node, call.Argument(0).String())
		return goja.Undefined()
	})
	defaultGet := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(node.OutputDefaultValue())
	})
	defaultSet := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		value := call.Argument(0).String()
		if node.OutputDefaultValueOverrideSet {
			node.OutputDefaultValueOverride = value
		} else {
			r.setNodeTextContent(node, value)
		}
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty("value", valueGet, valueSet, goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.DefineAccessorProperty("defaultValue", defaultGet, defaultSet, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) ResetOutputElement(node *dom.Node) {
	if r == nil || node == nil || node.Data != "output" {
		return
	}
	value := node.ResetOutputControlValue()
	r.setNodeTextContent(node, value)
}

func (r *Runtime) installPositiveUnsignedReflection(p *goja.Object, prop, attr string, fallback int64) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(fallback)
		}
		value, ok := parseTextareaPositiveDimension(node.GetAttribute(attr))
		if !ok {
			return r.vm.ToValue(fallback)
		}
		return r.vm.ToValue(value)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		number := call.Argument(0).ToFloat()
		var value uint64
		if !math.IsNaN(number) && !math.IsInf(number, 0) && number != 0 {
			mod := math.Mod(math.Trunc(number), 4294967296)
			if mod < 0 {
				mod += 4294967296
			}
			value = uint64(mod)
		}
		if value < 1 || value > math.MaxInt32 {
			value = uint64(fallback)
		}
		r.setReflectedAttribute(node, attr, strconv.FormatUint(value, 10), true)
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func parseTextareaPositiveDimension(s string) (int64, bool) {
	s = strings.TrimLeft(s, " \t\n\r\f")
	if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	if s == "" || s[0] < '0' || s[0] > '9' {
		return 0, false
	}
	var value int64
	for i := 0; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		digit := int64(s[i] - '0')
		if value > (math.MaxInt32-digit)/10 {
			return 0, false
		}
		value = value*10 + digit
	}
	if value == 0 {
		return 0, false
	}
	return value, true
}
