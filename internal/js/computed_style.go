package js

import (
	"sort"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

type ComputedStyleFunc func(node *dom.Node) map[string]string

type ScrollSnapTypeFunc func(node *dom.Node) (string, bool)

type ScrollContainerFunc func(node *dom.Node) (bool, bool)

type ComputedStyleAuthoritativeFunc func(node *dom.Node) bool

type PseudoStyleFunc func(node *dom.Node, pseudo string) map[string]string

func (r *Runtime) SetComputedStyleAuthoritative(fn ComputedStyleAuthoritativeFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.computedStyleAuthoritative = fn
}

func (r *Runtime) computedStyleAuthoritativeFor(node *dom.Node) bool {
	r.mu.Lock()
	fn := r.computedStyleAuthoritative
	r.mu.Unlock()
	return fn != nil && fn(node)
}

func (r *Runtime) SetComputedStyleProvider(fn ComputedStyleFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.computedStyle = fn
}

func (r *Runtime) SetComputedStyleMapProvider(fn ComputedStyleFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.computedStyleMap = fn
}

func (r *Runtime) SetComputedStyleOnlyProvider(fn ComputedStyleFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.computedStyleOnly = fn
}

func (r *Runtime) computedStyleOnlyProvider() ComputedStyleFunc {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.computedStyleOnly
}

func (r *Runtime) computedStyleMapProvider() ComputedStyleFunc {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.computedStyleMap
}

func (r *Runtime) SetStaticComputedStyleProvider(fn ComputedStyleFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.staticComputedStyle = fn
}

func (r *Runtime) staticComputedStyleProvider() ComputedStyleFunc {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.staticComputedStyle
}

func (r *Runtime) SetScrollSnapTypeProvider(fn ScrollSnapTypeFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scrollSnapType = fn
}

func (r *Runtime) scrollSnapTypeProvider() ScrollSnapTypeFunc {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.scrollSnapType
}

func (r *Runtime) snapTypeForNode(node *dom.Node) string {
	if fn := r.scrollSnapTypeProvider(); fn != nil {
		if got, ok := fn(node); ok {
			return got
		}
	}
	return r.snapComputedValues(node)["scroll-snap-type"]
}

func (r *Runtime) SetScrollContainerProvider(fn ScrollContainerFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scrollContainer = fn
}

func (r *Runtime) scrollContainerProvider() ScrollContainerFunc {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.scrollContainer
}

func (r *Runtime) isScrollContainerNode(node *dom.Node) bool {
	if fn := r.scrollContainerProvider(); fn != nil {
		if got, ok := fn(node); ok {
			return got
		}
	}
	styleFn := r.computedStyleProvider()
	if styleFn == nil {
		return false
	}
	style := styleFn(node)
	if style == nil {
		return false
	}
	return style["overflow"] == "scroll" || style["overflow"] == "auto" || style["overflow"] == "hidden" ||
		style["overflow-x"] == "scroll" || style["overflow-x"] == "auto" || style["overflow-x"] == "hidden" ||
		style["overflow-y"] == "scroll" || style["overflow-y"] == "auto" || style["overflow-y"] == "hidden"
}

func (r *Runtime) snapComputedValues(node *dom.Node) map[string]string {
	if fn := r.staticComputedStyleProvider(); fn != nil {
		if got := fn(node); got != nil {
			return got
		}
	}
	return r.computedValues(node)
}

func (r *Runtime) SetCSSOMDeclarationProvider(fn func(prop, value string) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cssomDeclaration = fn
}

func (r *Runtime) SetCSSOMDeclarationValueProvider(fn func(prop, value string) (string, bool)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cssomDeclarationValue = fn
}

func (r *Runtime) canonicalCSSOMDeclaration(prop, value string) (string, bool) {
	r.mu.Lock()
	fn := r.cssomDeclarationValue
	r.mu.Unlock()
	if fn != nil {
		return fn(prop, value)
	}
	if canonical, handled, ok := css.ValidateDeclaration(prop, value); handled {
		return canonical, ok
	}
	return value, r.acceptsCSSOMDeclaration(prop, value)
}

func (r *Runtime) SetSpecifiedFontVariationProvider(fn func(node *dom.Node) string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.specifiedFontVariation = fn
}

func (r *Runtime) specifiedFontVariationFor(node *dom.Node) string {
	r.mu.Lock()
	fn := r.specifiedFontVariation
	r.mu.Unlock()
	if node == nil {
		return ""
	}
	if fn == nil {
		if r.iframeParent != nil {
			return r.iframeParent.specifiedFontVariationFor(node)
		}
		return ""
	}
	return fn(node)
}

func (r *Runtime) acceptsCSSOMDeclaration(prop, value string) bool {
	r.mu.Lock()
	fn := r.cssomDeclaration
	r.mu.Unlock()
	if fn == nil {
		if _, handled, ok := css.ValidateDeclaration(prop, value); handled {
			return ok
		}
		return true
	}
	return fn(prop, value)
}

func (r *Runtime) computedStyleProvider() ComputedStyleFunc {
	r.mu.Lock()
	provider := r.computedStyle
	r.mu.Unlock()
	if provider == nil && r.iframeParent != nil {
		return r.iframeParent.computedStyleProvider()
	}
	return provider
}

func (r *Runtime) SetPseudoStyleProvider(fn PseudoStyleFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pseudoStyle = fn
}

func (r *Runtime) pseudoStyleProvider() PseudoStyleFunc {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pseudoStyle
}

func (r *Runtime) computedValues(node *dom.Node) map[string]string {
	if fn := r.computedStyleProvider(); fn != nil {
		if got := fn(node); got != nil {
			if !node.Element() || r.computedStyleAuthoritativeFor(node) {
				return got
			}
			out := make(map[string]string, len(got))
			for k, v := range got {
				out[k] = v
			}
			for _, d := range parseInlineStyle(node.GetAttribute("style")) {
				if d.name == "font-size" {
					if resolved := fallbackFontSize(d.value); resolved != "" {
						out[d.name] = resolved
						continue
					}
				}
				out[d.name] = d.value
			}
			return out
		}
	}
	out := map[string]string{}
	if node.Element() {
		for _, d := range parseInlineStyle(node.GetAttribute("style")) {
			if d.name == "font-size" {
				if resolved := fallbackFontSize(d.value); resolved != "" {
					out[d.name] = resolved
					continue
				}
			}
			out[d.name] = d.value
		}
	}
	return out
}

func (r *Runtime) computedValuesStyleOnly(node *dom.Node) map[string]string {
	if fn := r.computedStyleOnlyProvider(); fn != nil {
		if got := fn(node); got != nil {
			if !node.Element() || r.computedStyleAuthoritativeFor(node) {
				return got
			}
			out := make(map[string]string, len(got))
			for k, v := range got {
				out[k] = v
			}
			for _, d := range parseInlineStyle(node.GetAttribute("style")) {
				if d.name == "font-size" {
					if resolved := fallbackFontSize(d.value); resolved != "" {
						out[d.name] = resolved
						continue
					}
				}
				out[d.name] = d.value
			}
			return out
		}
		out := map[string]string{}
		if node.Element() {
			for _, d := range parseInlineStyle(node.GetAttribute("style")) {
				if d.name == "font-size" {
					if resolved := fallbackFontSize(d.value); resolved != "" {
						out[d.name] = resolved
						continue
					}
				}
				out[d.name] = d.value
			}
		}
		return out
	}
	return r.computedValues(node)
}

type pseudoArgKind int

const (
	pseudoArgElement pseudoArgKind = iota
	pseudoArgPseudo
	pseudoArgInvalid
)

func pseudoElementArg(text string) (string, pseudoArgKind) {
	if text == "" || strings.ContainsAny(text[:1], " \t\n\r\f\v") {
		return "", pseudoArgElement
	}
	colons := 0
	for strings.HasPrefix(text, ":") {
		text = text[1:]
		colons++
	}
	if colons > 2 {
		return "", pseudoArgInvalid
	}
	name, ok := css.PseudoElementName(text)
	if !ok {
		if colons > 0 {
			return "", pseudoArgInvalid
		}
		return "", pseudoArgElement
	}
	return name, pseudoArgPseudo
}

func fallbackFontSize(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "xx-small":
		return "9px"
	case "x-small":
		return "10px"
	case "small":
		return "13px"
	case "medium":
		return "16px"
	case "large":
		return "18px"
	case "x-large":
		return "24px"
	case "xx-large":
		return "32px"
	case "xxx-large":
		return "48px"
	}
	if strings.HasPrefix(value, "calc(") {
		if v, ok := css.EvalCalc(value, 16, 0, 0); ok {
			return strconv.FormatFloat(float64(v), 'f', -1, 32) + "px"
		}
	}
	return ""
}
func (r *Runtime) nativeNamedFunction(fnName, displayName string, argCount int, impl func(goja.FunctionCall) goja.Value) *goja.Object {
	fn := r.vm.ToValue(impl).(*goja.Object)
	_ = fn.DefineDataProperty("name", r.vm.ToValue(displayName), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = fn.DefineDataProperty("length", r.vm.ToValue(argCount), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	return fn
}

func (r *Runtime) jsGetComputedStyle(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'getComputedStyle' on 'Window': parameter 1 is not of type 'Element'."))
	}
	node := r.getNode(call.Argument(0))
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'getComputedStyle' on 'Window': parameter 1 is not of type 'Element'."))
	}
	pseudo := ""
	if len(call.Arguments) >= 2 {
		arg := call.Argument(1)
		if !goja.IsNull(arg) && !goja.IsUndefined(arg) {
			name, kind := pseudoElementArg(arg.String())
			switch kind {
			case pseudoArgInvalid:
				return r.computedStyleObject(map[string]string{}, nil)
			case pseudoArgPseudo:
				pseudo = name
			}
		}
	}
	if pseudo != "" {
		if fn := r.pseudoStyleProvider(); fn != nil {
			if got := fn(node, pseudo); got != nil {
				return r.computedStyleObject(got, nil)
			}
		}
	}
	values := r.computedValuesStyleOnly(node)
	return r.computedStyleObject(values, node)
}

func isLayoutDependentCSSProperty(name string) bool {
	switch name {
	case "width", "height", "top", "right", "bottom", "left",
		"margin", "margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding", "padding-top", "padding-right", "padding-bottom", "padding-left",
		"inset", "inset-block", "inset-block-start", "inset-block-end",
		"inset-inline", "inset-inline-start", "inset-inline-end",
		"grid-template-columns", "grid-template-rows",
		"transform", "transform-origin", "perspective-origin":
		return true
	}
	return false
}

func (r *Runtime) computedStyleObject(values map[string]string, node *dom.Node) *goja.Object {
	obj := r.vm.NewObject()
	if r.cssStyleDeclarationProto != nil {
		_ = obj.SetPrototype(r.cssStyleDeclarationProto)
	}
	_ = obj.Set("cssText", "")
	names := make([]string, 0, len(values))
	for name, value := range values {
		if value != "" || name == "font" || strings.HasPrefix(name, "page-break-") || strings.HasPrefix(name, "-webkit-column-break-") {
			names = append(names, name)
		}
	}
	var cache *computedStyleCache
	if node != nil {
		cache = &computedStyleCache{node: node, sig: computedStyleSignature(node), values: values}
	}
	sort.Strings(names)
	for _, name := range names {
		value := values[name]
		if cache == nil {
			_ = obj.Set(name, value)
			if camel := camelCSSName(name); camel != "" && camel != name {
				_ = obj.Set(camel, value)
			}
			continue
		}
		getter := r.liveComputedProperty(cache, name)
		_ = obj.DefineAccessorProperty(name, getter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
		if camel := camelCSSName(name); camel != "" && camel != name {
			_ = obj.DefineAccessorProperty(camel, getter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
	}
	if _, ok := values["font-stretch"]; !ok {
		if fw, ok := values["font-width"]; ok {
			_ = obj.Set("font-stretch", fw)
			_ = obj.Set("fontStretch", fw)
		}
	}
	for alias, canonical := range webkitLegacyNameAliases {
		if _, exists := values[alias]; exists {
			continue
		}
		if _, hasCanonical := values[canonical]; !hasCanonical {
			continue
		}
		camel := camelCSSName(strings.TrimPrefix(alias, "-"))
		if cache == nil {
			val := values[canonical]
			_ = obj.Set(alias, val)
			if camel != "" && camel != alias {
				_ = obj.Set(camel, val)
			}
			continue
		}
		getter := r.liveComputedProperty(cache, canonical)
		_ = obj.DefineAccessorProperty(alias, getter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
		if camel != "" && camel != alias {
			_ = obj.DefineAccessorProperty(camel, getter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
	}
	for i, name := range names {
		_ = obj.Set(strconv.Itoa(i), name)
	}
	_ = obj.Set("length", len(names))
	_ = obj.Set("item", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			return r.vm.ToValue("")
		}
		i := int(call.Argument(0).ToInteger())
		if i < 0 || i >= len(names) {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(names[i])
	})
	_ = obj.Set("parentRule", goja.Null())
	_ = obj.Set("getPropertyValue", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			return r.vm.ToValue("")
		}
		name := normalizeInlineProperty(cssNameFromJS(call.Arguments[0].String()))
		current := values
		if cache != nil {
			current = r.cachedComputedValuesForProp(cache, name)
		}
		if v, ok := current[name]; ok {
			return r.vm.ToValue(v)
		}
		if name == "font-stretch" {
			if v, ok := current["font-width"]; ok {
				return r.vm.ToValue(v)
			}
		}
		if v, ok := derivedRadiusValue(node, name); ok {
			return r.vm.ToValue(v)
		}
		return r.vm.ToValue("")
	})
	_ = obj.Set("getPropertyPriority", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue("")
	})
	if len(names) == 0 {
		// Per CSSOM, detached elements return an empty CSSStyleDeclaration whose
		// known CSS property accessors yield "" rather than undefined.
		_ = obj.Set("__goosieCSSProp", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 1 {
				return r.vm.ToValue(false)
			}
			return r.vm.ToValue(idlCSSPropertyName(call.Arguments[0].String()) != "")
		})
		fn, err := r.vm.RunString(`(function(target){
			var isProp = target.__goosieCSSProp;
			delete target.__goosieCSSProp;
			return new Proxy(target, {
				get: function(t, p, recv) {
					if (p in t) return Reflect.get(t, p, recv);
					if (typeof p === 'string' && isProp(p)) return '';
					return undefined;
				}
			});
		})`)
		if err == nil {
			if wrap, ok := goja.AssertFunction(fn); ok {
				if wrapped, err := wrap(goja.Undefined(), obj); err == nil {
					if po := wrapped.ToObject(r.vm); po != nil {
						return po
					}
				}
			}
		}
	}
	return obj
}

type computedStyleCache struct {
	node      *dom.Node
	sig       string
	values    map[string]string
	hasLayout bool
}

func computedStyleSignature(node *dom.Node) string {
	return node.GetAttribute("style") + "\x00" + node.GetAttribute("class")
}

func (r *Runtime) cachedComputedValuesForProp(cache *computedStyleCache, name string) map[string]string {
	needLayout := isLayoutDependentCSSProperty(name)
	sig := computedStyleSignature(cache.node)
	if sig != cache.sig {
		cache.sig = sig
		if needLayout {
			cache.values = r.computedValues(cache.node)
			cache.hasLayout = true
		} else {
			cache.values = r.computedValuesStyleOnly(cache.node)
			cache.hasLayout = false
		}
	} else if needLayout && !cache.hasLayout {
		cache.values = r.computedValues(cache.node)
		cache.hasLayout = true
	}
	return cache.values
}

func (r *Runtime) liveComputedProperty(cache *computedStyleCache, name string) goja.Value {
	return r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		current := r.cachedComputedValuesForProp(cache, name)
		if v, ok := current[name]; ok {
			return r.vm.ToValue(v)
		}
		if name == "font-stretch" {
			if v, ok := current["font-width"]; ok {
				return r.vm.ToValue(v)
			}
		}
		return r.vm.ToValue("")
	})
}

func camelCSSName(name string) string {
	if name == "" || name[0] == '-' {
		return ""
	}
	var b []byte
	up := false
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c == '-' {
			up = true
			continue
		}
		if up {
			if c >= 'a' && c <= 'z' {
				c -= 'a' - 'A'
			}
			up = false
		}
		b = append(b, c)
	}
	return string(b)
}

func (r *Runtime) jsDefaultView() {
	doc := r.docObj()
	_ = doc.DefineAccessorProperty("defaultView", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.GlobalObject()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
}
