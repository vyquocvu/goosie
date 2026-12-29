package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) classListObject(node *dom.Node) *goja.Object {
	return r.tokenListObject(node, "class")
}

type domTokenListKey struct {
	node      *dom.Node
	attribute string
}

func (r *Runtime) tokenListObject(node *dom.Node, attribute string) *goja.Object {
	key := domTokenListKey{node: node, attribute: attribute}
	if obj := r.tokenListObjects[key]; obj != nil {
		return obj
	}
	state := &domTokenList{r: r, node: node, attribute: attribute}
	obj := r.vm.NewDynamicObject(state)
	_ = obj.SetPrototype(r.ensureDOMTokenListProto())
	if r.domTokenListStates == nil {
		r.domTokenListStates = map[*goja.Object]*domTokenList{}
	}
	r.domTokenListStates[obj] = state
	r.tokenListObjects[key] = obj
	return obj
}

func (r *Runtime) domTokenListReceiver(this goja.Value, method string) *domTokenList {
	if obj, ok := this.(*goja.Object); ok && obj != nil {
		if state := r.domTokenListStates[obj]; state != nil {
			return state
		}
	}
	panic(r.vm.NewTypeError("Failed to execute '" + method + "' on 'DOMTokenList': Illegal invocation."))
}

func (r *Runtime) domTokenListMethod(fnName, displayName string, argCount int, impl func(goja.FunctionCall) goja.Value) *goja.Object {
	return r.nativeNamedFunction(fnName, displayName, argCount, impl)
}

func (r *Runtime) domTokenListArrayIterator(values []goja.Value) goja.Value {
	items := make([]interface{}, len(values))
	for i, value := range values {
		items[i] = value
	}
	arr := r.vm.NewArray(items...)
	iterator, err := r.vm.RunString("Array.prototype[Symbol.iterator]")
	if err != nil || iterator == nil {
		return arr
	}
	callFn, ok := goja.AssertFunction(iterator)
	if !ok {
		return arr
	}
	result, err := callFn(arr)
	if err != nil {
		return arr
	}
	return result
}

func (r *Runtime) ensureDOMTokenListProto() *goja.Object {
	if r.domTokenListProto != nil {
		return r.domTokenListProto
	}
	proto := r.vm.NewObject()
	r.defineConstructor("DOMTokenList", proto)
	method := func(name string, argCount int, impl func(goja.FunctionCall) goja.Value) {
		_ = proto.DefineDataProperty(name, r.domTokenListMethod(name, name, argCount, impl), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	method("add", 0, func(call goja.FunctionCall) goja.Value {
		return r.domTokenListReceiver(call.This, "add").add(call)
	})
	method("remove", 0, func(call goja.FunctionCall) goja.Value {
		return r.domTokenListReceiver(call.This, "remove").remove(call)
	})
	method("replace", 2, func(call goja.FunctionCall) goja.Value {
		return r.domTokenListReceiver(call.This, "replace").replace(call)
	})
	method("toggle", 1, func(call goja.FunctionCall) goja.Value {
		return r.domTokenListReceiver(call.This, "toggle").toggle(call)
	})
	method("contains", 1, func(call goja.FunctionCall) goja.Value {
		return r.domTokenListReceiver(call.This, "contains").contains(call)
	})
	method("item", 1, func(call goja.FunctionCall) goja.Value {
		return r.domTokenListReceiver(call.This, "item").item(call)
	})
	method("supports", 1, func(call goja.FunctionCall) goja.Value {
		return r.domTokenListReceiver(call.This, "supports").supports(call)
	})
	method("forEach", 1, func(call goja.FunctionCall) goja.Value {
		return r.domTokenListReceiver(call.This, "forEach").forEach(call)
	})
	method("keys", 0, func(call goja.FunctionCall) goja.Value {
		t := r.domTokenListReceiver(call.This, "keys")
		values := make([]goja.Value, 0, len(t.tokens()))
		for i := range t.tokens() {
			values = append(values, r.vm.ToValue(i))
		}
		return r.domTokenListArrayIterator(values)
	})
	valuesFn := r.domTokenListMethod("values", "values", 0, func(call goja.FunctionCall) goja.Value {
		t := r.domTokenListReceiver(call.This, "values")
		values := make([]goja.Value, 0, len(t.tokens()))
		for _, token := range t.tokens() {
			values = append(values, r.vm.ToValue(token))
		}
		return r.domTokenListArrayIterator(values)
	})
	_ = proto.DefineDataProperty("values", valuesFn, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	method("entries", 0, func(call goja.FunctionCall) goja.Value {
		t := r.domTokenListReceiver(call.This, "entries")
		values := make([]goja.Value, 0, len(t.tokens()))
		for i, token := range t.tokens() {
			values = append(values, r.vm.NewArray(r.vm.ToValue(i), r.vm.ToValue(token)))
		}
		return r.domTokenListArrayIterator(values)
	})
	method("toString", 0, func(call goja.FunctionCall) goja.Value {
		return r.domTokenListReceiver(call.This, "toString").stringValue()
	})
	_ = proto.DefineDataPropertySymbol(goja.SymIterator, valuesFn, goja.FLAG_TRUE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	lengthGet := r.domTokenListMethod("length", "get length", 0, func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(len(r.domTokenListReceiver(call.This, "length").tokens()))
	})
	_ = proto.DefineAccessorProperty("length", lengthGet, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	valueGet := r.domTokenListMethod("value", "get value", 0, func(call goja.FunctionCall) goja.Value {
		t := r.domTokenListReceiver(call.This, "value")
		return r.vm.ToValue(t.node.GetAttribute(t.attribute))
	})
	valueSet := r.domTokenListMethod("value", "set value", 1, func(call goja.FunctionCall) goja.Value {
		t := r.domTokenListReceiver(call.This, "value")
		t.Set("value", call.Argument(0))
		return goja.Undefined()
	})
	_ = proto.DefineAccessorProperty("value", valueGet, valueSet, goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.domTokenListProto = proto
	return proto
}

type domTokenList struct {
	r         *Runtime
	node      *dom.Node
	attribute string
}

func (t *domTokenList) tokens() []string {
	return dom.SplitClassNames(t.node.GetAttribute(t.attribute))
}

func (t *domTokenList) setTokens(tokens []string) {
	oldValue, hadOld := t.node.GetAttribute(t.attribute), t.node.HasAttribute(t.attribute)
	if len(tokens) == 0 {
		if t.node.HasAttribute(t.attribute) {
			t.node.SetAttribute(t.attribute, "")
		}
	} else {
		t.node.SetAttribute(t.attribute, strings.Join(tokens, " "))
	}
	newValue, hasNew := t.node.GetAttribute(t.attribute), t.node.HasAttribute(t.attribute)
	changed := oldValue != newValue || hadOld != hasNew
	t.r.notifyCustomElementAttributeChanged(t.node, t.attribute, oldValue, hadOld, newValue, hasNew, "")
	var old *string
	if hadOld {
		old = &oldValue
	}
	t.r.notifyAttributeMutation(t.node, "", t.attribute, old)
	if changed {
		t.r.notifyMutation()
	}
}

func (t *domTokenList) requireToken(cls string) {
	if cls == "" {
		panic(t.r.domError("SyntaxError", "The token provided must not be empty."))
	}
	if strings.ContainsAny(cls, " \t\n\r\f") {
		panic(t.r.domError("InvalidCharacterError", "The token provided must not contain whitespace."))
	}
}

func (t *domTokenList) tokenArg(call goja.FunctionCall) string {
	cls := call.Argument(0).String()
	t.requireToken(cls)
	return cls
}

func (t *domTokenList) Get(key string) goja.Value {
	switch key {
	case "length":
		return t.r.vm.ToValue(len(t.tokens()))
	case "value":
		return t.r.vm.ToValue(t.node.GetAttribute(t.attribute))
	case "add", "remove", "replace", "toggle", "contains", "item", "toString", "supports", "forEach", "keys", "values", "entries":
		if proto := t.r.domTokenListProto; proto != nil {
			if value := proto.Get(key); value != nil && !goja.IsUndefined(value) {
				return value
			}
		}
		return nil
	}
	if i, err := strconv.Atoi(key); err == nil {
		list := t.tokens()
		if i >= 0 && i < len(list) {
			return t.r.vm.ToValue(list[i])
		}
	}
	return nil
}

func (t *domTokenList) supports(call goja.FunctionCall) goja.Value {
	token := call.Argument(0).String()
	supported := domTokenListSupportedTokens(t.attribute)
	if supported == nil {
		panic(t.r.vm.NewTypeError("Failed to execute 'supports' on 'DOMTokenList': DOMTokenList has no supported tokens."))
	}
	for _, candidate := range supported {
		if candidate == token {
			return t.r.vm.ToValue(true)
		}
	}
	return t.r.vm.ToValue(false)
}

func domTokenListSupportedTokens(attribute string) []string {
	switch attribute {
	case "sandbox":
		return []string{"allow-downloads", "allow-forms", "allow-modals", "allow-orientation-lock", "allow-pointer-lock", "allow-popups", "allow-popups-to-escape-sandbox", "allow-presentation", "allow-same-origin", "allow-scripts", "allow-storage-access-by-user-activation", "allow-top-navigation", "allow-top-navigation-by-user-activation", "allow-top-navigation-to-custom-protocols"}
	case "rel":
		return []string{"alternate", "author", "bookmark", "external", "help", "icon", "license", "manifest", "me", "modulepreload", "next", "nofollow", "noopener", "noreferrer", "opener", "prev", "privacy-policy", "search", "stylesheet", "tag", "terms"}
	}
	return nil
}

func (t *domTokenList) forEach(call goja.FunctionCall) goja.Value {
	fn, ok := goja.AssertFunction(call.Argument(0))
	if !ok {
		panic(t.r.vm.NewTypeError("Failed to execute 'forEach' on 'DOMTokenList': parameter 1 is not of type 'Function'."))
	}
	var thisArg goja.Value = goja.Undefined()
	if len(call.Arguments) > 1 {
		thisArg = call.Argument(1)
	}
	for i, token := range t.tokens() {
		if _, err := fn(thisArg, t.r.vm.ToValue(token), t.r.vm.ToValue(i), call.This); err != nil {
			panic(err)
		}
	}
	return goja.Undefined()
}

func (t *domTokenList) add(call goja.FunctionCall) goja.Value {
	var requested []string
	for _, value := range call.Arguments {
		cls := value.String()
		t.requireToken(cls)
		requested = append(requested, cls)
	}
	existing := t.tokens()
	seen := make(map[string]bool, len(existing)+len(requested))
	for _, c := range existing {
		seen[c] = true
	}
	changed := false
	for _, cls := range requested {
		if !seen[cls] {
			existing = append(existing, cls)
			seen[cls] = true
			changed = true
		}
	}
	if changed || len(requested) > 0 || t.node.HasAttribute(t.attribute) {
		t.setTokens(existing)
	}
	return goja.Undefined()
}

func (t *domTokenList) remove(call goja.FunctionCall) goja.Value {
	requested := make(map[string]bool, len(call.Arguments))
	for _, value := range call.Arguments {
		cls := value.String()
		t.requireToken(cls)
		requested[cls] = true
	}
	existing := t.tokens()
	filtered := make([]string, 0, len(existing))
	found := false
	for _, c := range existing {
		if !requested[c] {
			filtered = append(filtered, c)
		} else {
			found = true
		}
	}
	if found || t.node.HasAttribute(t.attribute) {
		t.setTokens(filtered)
	}
	return goja.Undefined()
}

func (t *domTokenList) replace(call goja.FunctionCall) goja.Value {
	oldToken := call.Argument(0).String()
	newToken := call.Argument(1).String()
	if oldToken == "" || newToken == "" {
		panic(t.r.domError("SyntaxError", "The token provided must not be empty."))
	}
	if strings.ContainsAny(oldToken, " \t\n\r\f") || strings.ContainsAny(newToken, " \t\n\r\f") {
		panic(t.r.domError("InvalidCharacterError", "The token provided must not contain whitespace."))
	}
	existing := t.tokens()
	oldIndex := -1
	newIndex := -1
	for i, token := range existing {
		if token == oldToken && oldIndex < 0 {
			oldIndex = i
		}
		if token == newToken {
			newIndex = i
		}
	}
	if oldIndex < 0 {
		return t.r.vm.ToValue(false)
	}
	if oldToken == newToken {
		t.setTokens(existing)
		return t.r.vm.ToValue(true)
	}
	insertAt := oldIndex
	if newIndex >= 0 && newIndex < insertAt {
		insertAt = newIndex
	}
	filtered := make([]string, 0, len(existing))
	for _, token := range existing {
		if token == oldToken || token == newToken {
			continue
		}
		filtered = append(filtered, token)
	}
	if insertAt > len(filtered) {
		insertAt = len(filtered)
	}
	filtered = append(filtered, "")
	copy(filtered[insertAt+1:], filtered[insertAt:])
	filtered[insertAt] = newToken
	t.setTokens(filtered)
	return t.r.vm.ToValue(true)
}

func (t *domTokenList) toggle(call goja.FunctionCall) goja.Value {
	cls := t.tokenArg(call)
	existing := t.tokens()
	for i, c := range existing {
		if c == cls {
			if len(call.Arguments) < 2 || goja.IsUndefined(call.Argument(1)) || call.Argument(1).ToBoolean() == false {
				rest := append(existing[:i], existing[i+1:]...)
				t.setTokens(rest)
				return t.r.vm.ToValue(false)
			}
			return t.r.vm.ToValue(true)
		}
	}
	if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !call.Argument(1).ToBoolean() {
		return t.r.vm.ToValue(false)
	}
	t.setTokens(append(existing, cls))
	return t.r.vm.ToValue(true)
}

func (t *domTokenList) contains(call goja.FunctionCall) goja.Value {
	cls := call.Argument(0).String()
	for _, c := range t.tokens() {
		if c == cls {
			return t.r.vm.ToValue(true)
		}
	}
	return t.r.vm.ToValue(false)
}

func (t *domTokenList) item(call goja.FunctionCall) goja.Value {
	i := int(call.Argument(0).ToInteger())
	list := t.tokens()
	if i < 0 || i >= len(list) {
		return goja.Null()
	}
	return t.r.vm.ToValue(list[i])
}

func (t *domTokenList) stringValue() goja.Value {
	return t.r.vm.ToValue(t.node.GetAttribute(t.attribute))
}

func (t *domTokenList) Set(key string, value goja.Value) bool {
	if key != "value" {
		return false
	}
	oldValue, hadOld := t.node.GetAttribute(t.attribute), t.node.HasAttribute(t.attribute)
	t.node.SetAttribute(t.attribute, value.String())
	newValue := t.node.GetAttribute(t.attribute)
	t.r.notifyCustomElementAttributeChanged(t.node, t.attribute, oldValue, hadOld, newValue, true, "")
	if oldValue != newValue || !hadOld {
		var old *string
		if hadOld {
			old = &oldValue
		}
		t.r.notifyAttributeMutation(t.node, "", t.attribute, old)
		t.r.notifyMutation()
	}
	return true
}

func (t *domTokenList) Has(key string) bool {
	switch key {
	case "length", "value", "add", "remove", "replace", "toggle", "contains", "item", "toString", "supports", "forEach", "keys", "values", "entries":
		return true
	}
	i, err := strconv.Atoi(key)
	return err == nil && i >= 0 && i < len(t.tokens())
}

func (t *domTokenList) Delete(string) bool { return false }

func (t *domTokenList) Keys() []string {
	list := t.tokens()
	keys := make([]string, 0, len(list)+2)
	for i := range list {
		keys = append(keys, strconv.Itoa(i))
	}
	return append(keys, "length", "value")
}
