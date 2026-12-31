package js

import (
	"sort"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

type LinkedCSSFunc func(url string) (string, bool)

func (r *Runtime) SetLinkedCSSProvider(fn LinkedCSSFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.linkedCSS = fn
}

func (r *Runtime) linkedCSSProvider() LinkedCSSFunc {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.linkedCSS
}

func (r *Runtime) setupStyleSheetInterfaces() {
	state := r.cssomState()
	r.setupCSSRuleProtos()
	r.setupFontPaletteRuleProto()
	r.setupCSSRuleAccessors()
	r.setupCSSStyleDeclarationProto()
	r.setupCSSFontFeatureValuesMapProto()
	r.setupCSSFontFaceDescriptorsProto()
	r.setupCSSFontFaceRuleProto()
	r.setupCSSImportRuleProto()
	r.setupCSSStyleSheetProto(state)
	r.setupCSSConstructors()
}

func (r *Runtime) namedInterfaceMethod(name string, params string, impl func(goja.FunctionCall) goja.Value) *goja.Object {
	return r.namedJSFunction(name, params, impl)
}

func (r *Runtime) namedJSFunction(name string, params string, impl func(goja.FunctionCall) goja.Value) *goja.Object {
	if factory := r.namedFnFactory(params); factory != nil {
		if makeFn, ok := goja.AssertFunction(factory); ok {
			if value, err := makeFn(goja.Undefined(), r.vm.ToValue(impl), r.vm.ToValue(name)); err == nil && value != nil {
				return value.ToObject(r.vm)
			}
		}
	}
	source := `(function (impl, fname) { function goosieNamedFn(PARAMS) { return impl.apply(this, arguments); } Object.defineProperty(goosieNamedFn, 'name', { value: fname, configurable: true }); return goosieNamedFn; })(__goosieNamedFnImpl__, __goosieNamedFnName__)`
	source = strings.ReplaceAll(source, "PARAMS", params)
	_ = r.vm.Set("__goosieNamedFnImpl__", r.vm.ToValue(impl))
	_ = r.vm.Set("__goosieNamedFnName__", name)
	value, err := r.vm.RunString(source)
	_ = r.vm.Set("__goosieNamedFnImpl__", nil)
	_ = r.vm.Set("__goosieNamedFnName__", nil)
	if err != nil || value == nil {
		return r.vm.ToValue(impl).(*goja.Object)
	}
	return value.ToObject(r.vm)
}

func (r *Runtime) namedFnFactory(params string) *goja.Object {
	if r.namedFnFactories == nil {
		r.namedFnFactories = make(map[string]*goja.Object)
	} else if factory, ok := r.namedFnFactories[params]; ok {
		return factory
	}
	source := `(function (impl, fname) { function goosieNamedFn(PARAMS) { return impl.apply(this, arguments); } Object.defineProperty(goosieNamedFn, 'name', { value: fname, configurable: true }); return goosieNamedFn; })`
	source = strings.ReplaceAll(source, "PARAMS", params)
	program, err := goja.Compile("goosieNamedFn", source, false)
	if err != nil {
		return nil
	}
	value, err := r.vm.RunProgram(program)
	if err != nil || value == nil {
		return nil
	}
	factory := value.ToObject(r.vm)
	r.namedFnFactories[params] = factory
	return factory
}

func (r *Runtime) inheritInterfaceConstructor(name string, parent string) {
	ctor := r.ifaceCtors[name]
	parentCtor := r.ifaceCtors[parent]
	if ctor == nil || parentCtor == nil {
		return
	}
	_ = ctor.SetPrototype(parentCtor)
}

func (r *Runtime) defineNonEnumerableGlobal(name string) {
	ctor := r.ifaceCtors[name]
	if ctor == nil {
		return
	}
	_ = r.vm.GlobalObject().DefineDataProperty(name, ctor, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) fontFeatureValueMapState(value goja.Value) map[string][]int {
	obj, ok := value.(*goja.Object)
	if !ok || r.fontFeatureValueMapStates == nil {
		return nil
	}
	return r.fontFeatureValueMapStates[obj]
}

func (r *Runtime) setupCSSRuleProtos() {
	r.cssomCollectionProto("StyleSheetList")
	r.cssomCollectionProto("CSSRuleList")
	r.cssomCollectionProto("MediaList")
	r.cssRuleProto = r.vm.NewObject()
	if r.svgCSSRuleProto != nil {
		_ = r.svgCSSRuleProto.SetPrototype(r.cssRuleProto)
	}
	for name, value := range map[string]int{
		"STYLE_RULE": 1, "IMPORT_RULE": 3, "MEDIA_RULE": 4,
		"FONT_FACE_RULE": 5, "PAGE_RULE": 6, "KEYFRAMES_RULE": 7,
		"NAMESPACE_RULE": 10, "FONT_FEATURE_VALUES_RULE": 14,
	} {
		_ = r.cssRuleProto.DefineDataProperty(name, r.vm.ToValue(value), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	}
	r.cssStyleRuleProto = r.vm.NewObject()
	_ = r.cssStyleRuleProto.SetPrototype(r.cssRuleProto)
	r.cssImportRuleProto = r.vm.NewObject()
	_ = r.cssImportRuleProto.SetPrototype(r.cssRuleProto)
	if r.cssFontFeatureValuesRuleProto == nil {
		r.cssFontFeatureValuesRuleProto = r.vm.NewObject()
		_ = r.cssFontFeatureValuesRuleProto.SetPrototype(r.cssRuleProto)
	}
	if r.cssFontPaletteValuesRuleProto == nil {
		r.cssFontPaletteValuesRuleProto = r.vm.NewObject()
		_ = r.cssFontPaletteValuesRuleProto.SetPrototype(r.cssRuleProto)
	}

}

func (r *Runtime) setupFontPaletteRuleProto() {
	fontPalette := func(this goja.Value) *css.FontPaletteValuesRule {
		info := r.requireCSSRuleInfo(this)
		rule, ok := info.rule()
		if !ok || rule.FontPalette == nil {
			return nil
		}
		return rule.FontPalette
	}
	_ = r.cssFontPaletteValuesRuleProto.DefineAccessorProperty("name", r.namedJSFunction("get name", "", func(call goja.FunctionCall) goja.Value {
		palette := fontPalette(call.This)
		if palette == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(css.DecodeEscapes(palette.Name))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	for _, accessor := range []struct {
		name string
		get  func(*css.FontPaletteValuesRule) string
	}{
		{"fontFamily", func(p *css.FontPaletteValuesRule) string { return p.FontFamily }},
		{"basePalette", func(p *css.FontPaletteValuesRule) string { return p.BasePalette }},
		{"overrideColors", func(p *css.FontPaletteValuesRule) string { return p.OverrideColors }},
	} {
		accessor := accessor
		_ = r.cssFontPaletteValuesRuleProto.DefineAccessorProperty(accessor.name, r.namedJSFunction("get "+accessor.name, "", func(call goja.FunctionCall) goja.Value {
			palette := fontPalette(call.This)
			if palette == nil {
				return r.vm.ToValue("")
			}
			return r.vm.ToValue(accessor.get(palette))
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	r.defineInterfaceToStringTag("CSSFontPaletteValuesRule", r.cssFontPaletteValuesRuleProto)
}

func (r *Runtime) setupCSSRuleAccessors() {
	_ = r.cssRuleProto.DefineAccessorProperty("type", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		if rule, ok := info.rule(); ok && rule.Media != nil {
			return r.vm.ToValue(4)
		} else if ok && isFontFaceCSSRule(rule) {
			return r.vm.ToValue(5)
		} else if ok && rule.Import != nil {
			return r.vm.ToValue(3)
		} else if ok && rule.FeatureValuesRule != nil {
			return r.vm.ToValue(14)
		} else if ok && isNamespaceCSSRule(rule) {
			return r.vm.ToValue(10)
		}
		return r.vm.ToValue(1)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssRuleProto.DefineAccessorProperty("cssText", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		rule, ok := info.rule()
		if !ok {
			return r.vm.ToValue("")
		}
		if rule.Import != nil {
			return r.vm.ToValue(r.cssImportRuleText(info, rule))
		}
		if rule.FeatureValuesRule != nil {
			return r.vm.ToValue(cssFontFeatureValuesRuleText(*rule.FeatureValuesRule))
		}
		return r.vm.ToValue(cssRuleStyleText(rule))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssRuleProto.DefineAccessorProperty("parentStyleSheet", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		if object := info.sheetObject(); object != nil {
			return object
		}
		return r.wrapCSSStyleSheet(info.owner)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssRuleProto.DefineAccessorProperty("parentRule", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		path := info.rulePath()
		if len(path) > 1 {
			prefix := path[:len(path)-1]
			for object, candidate := range r.cssRuleWrappers {
				if candidate.view != info.view {
					continue
				}
				candidatePath := candidate.rulePath()
				if len(candidatePath) != len(prefix) {
					continue
				}
				matched := true
				for i := range prefix {
					if candidatePath[i] != prefix[i] {
						matched = false
						break
					}
				}
				if matched {
					return object
				}
			}
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssStyleRuleProto.DefineAccessorProperty("selectorText", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		rule, ok := info.rule()
		if !ok {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(cssRuleSelectorText(rule))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.setCSSStyleRuleSelector(call.This, call.Argument(0).String())
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) setupCSSStyleDeclarationProto() {
	if r.cssStyleDeclarationProto == nil {
		r.cssStyleDeclarationProto = r.vm.NewObject()
	}
	r.defineInterfaceToStringTag("CSSStyleDeclaration", r.cssStyleDeclarationProto)
	_ = r.cssStyleDeclarationProto.DefineDataPropertySymbol(goja.SymIterator, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		self, ok := call.This.(*goja.Object)
		if !ok {
			return r.vm.NewArray()
		}
		length := 0
		if lv := self.Get("length"); lv != nil {
			length = int(lv.ToInteger())
		}
		if length < 0 {
			length = 0
		}
		items := make([]interface{}, 0, length)
		for i := 0; i < length; i++ {
			if v := self.Get(strconv.Itoa(i)); v != nil {
				items = append(items, v)
			}
		}
		arr := r.vm.NewArray(items...)
		if fn, ok := goja.AssertFunction(arr.GetSymbol(goja.SymIterator)); ok {
			if it, err := fn(arr); err == nil {
				return it
			}
		}
		return arr
	}), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssStyleDeclarationProto.Set("item", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if call.This == nil || goja.IsUndefined(call.This) || goja.IsNull(call.This) {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		self := call.This.ToObject(r.vm)
		lengthValue := self.Get("length")
		if lengthValue == nil || goja.IsUndefined(lengthValue) {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if len(call.Arguments) == 0 {
			return r.vm.ToValue("")
		}
		i, err := strconv.Atoi(call.Arguments[0].String())
		if err != nil || i < 0 || i >= int(lengthValue.ToInteger()) {
			return r.vm.ToValue("")
		}
		if v := self.Get(strconv.Itoa(i)); v != nil && !goja.IsUndefined(v) {
			return v
		}
		return r.vm.ToValue("")
	}))
	_ = r.cssStyleDeclarationProto.DefineAccessorProperty("length",
		r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if call.This != nil && call.This.StrictEquals(r.cssStyleDeclarationProto) {
				panic(r.vm.NewTypeError("Illegal invocation"))
			}
			return goja.Undefined()
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if call.This == nil || call.This.StrictEquals(r.cssStyleDeclarationProto) || len(call.Arguments) == 0 {
				return goja.Undefined()
			}
			_ = call.This.ToObject(r.vm).DefineDataProperty("length", call.Argument(0), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) setupCSSFontFeatureValuesMapProto() {
	if r.cssFontFeatureValuesMapProto == nil {
		r.cssFontFeatureValuesMapProto = r.vm.NewObject()
	}
	r.defineInterfaceToStringTag("CSSFontFeatureValuesMap", r.cssFontFeatureValuesMapProto)
	mapState := func(call goja.FunctionCall) map[string][]int {
		state := r.fontFeatureValueMapState(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		return state
	}
	sortedMapKeys := func(values map[string][]int) []string {
		keys := make([]string, 0, len(values))
		for key := range values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		return keys
	}
	mapIterator := func(items []interface{}) goja.Value {
		arr := r.vm.NewArray(items...)
		if fn, ok := goja.AssertFunction(arr.GetSymbol(goja.SymIterator)); ok {
			if it, err := fn(arr); err == nil {
				return it
			}
		}
		return arr
	}
	_ = r.cssFontFeatureValuesMapProto.Set("get", r.namedInterfaceMethod("get", "key", func(call goja.FunctionCall) goja.Value {
		state := mapState(call)
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'get' on 'CSSFontFeatureValuesMap': 1 argument required, but only 0 present."))
		}
		values, ok := state[call.Arguments[0].String()]
		if !ok {
			return goja.Undefined()
		}
		return r.vm.ToValue(append([]int(nil), values...))
	}))
	_ = r.cssFontFeatureValuesMapProto.Set("set", r.namedInterfaceMethod("set", "key, values", func(call goja.FunctionCall) goja.Value {
		state := mapState(call)
		if len(call.Arguments) < 2 {
			panic(r.vm.NewTypeError("Failed to execute 'set' on 'CSSFontFeatureValuesMap': 2 arguments required, but only " + strconv.Itoa(len(call.Arguments)) + " present."))
		}
		state[call.Arguments[0].String()] = fontFeatureValueSequence(call.Arguments[1])
		return goja.Undefined()
	}))
	_ = r.cssFontFeatureValuesMapProto.Set("has", r.namedInterfaceMethod("has", "key", func(call goja.FunctionCall) goja.Value {
		state := mapState(call)
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'has' on 'CSSFontFeatureValuesMap': 1 argument required, but only 0 present."))
		}
		_, ok := state[call.Arguments[0].String()]
		return r.vm.ToValue(ok)
	}))
	_ = r.cssFontFeatureValuesMapProto.Set("delete", r.namedInterfaceMethod("delete", "key", func(call goja.FunctionCall) goja.Value {
		state := mapState(call)
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'delete' on 'CSSFontFeatureValuesMap': 1 argument required, but only 0 present."))
		}
		key := call.Arguments[0].String()
		_, ok := state[key]
		delete(state, key)
		return r.vm.ToValue(ok)
	}))
	_ = r.cssFontFeatureValuesMapProto.Set("clear", r.namedInterfaceMethod("clear", "", func(call goja.FunctionCall) goja.Value {
		state := mapState(call)
		for key := range state {
			delete(state, key)
		}
		return goja.Undefined()
	}))
	entriesMethod := r.namedInterfaceMethod("entries", "", func(call goja.FunctionCall) goja.Value {
		state := mapState(call)
		keys := sortedMapKeys(state)
		items := make([]interface{}, 0, len(keys))
		for _, key := range keys {
			items = append(items, r.vm.NewArray(key, append([]int(nil), state[key]...)))
		}
		return mapIterator(items)
	})
	_ = r.cssFontFeatureValuesMapProto.Set("entries", entriesMethod)
	_ = r.cssFontFeatureValuesMapProto.DefineDataPropertySymbol(goja.SymIterator, entriesMethod, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssFontFeatureValuesMapProto.Set("keys", r.namedInterfaceMethod("keys", "", func(call goja.FunctionCall) goja.Value {
		state := mapState(call)
		keys := sortedMapKeys(state)
		items := make([]interface{}, 0, len(keys))
		for _, key := range keys {
			items = append(items, key)
		}
		return mapIterator(items)
	}))
	_ = r.cssFontFeatureValuesMapProto.Set("values", r.namedInterfaceMethod("values", "", func(call goja.FunctionCall) goja.Value {
		state := mapState(call)
		keys := sortedMapKeys(state)
		items := make([]interface{}, 0, len(keys))
		for _, key := range keys {
			items = append(items, append([]int(nil), state[key]...))
		}
		return mapIterator(items)
	}))
	_ = r.cssFontFeatureValuesMapProto.Set("forEach", r.namedInterfaceMethod("forEach", "callback", func(call goja.FunctionCall) goja.Value {
		state := mapState(call)
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'forEach' on 'CSSFontFeatureValuesMap': 1 argument required, but only 0 present."))
		}
		callback, ok := goja.AssertFunction(call.Arguments[0])
		if !ok {
			panic(r.vm.NewTypeError("Failed to execute 'forEach' on 'CSSFontFeatureValuesMap': parameter 1 is not of type 'Function'."))
		}
		var thisArg goja.Value = goja.Undefined()
		if len(call.Arguments) > 1 {
			thisArg = call.Arguments[1]
		}
		for _, key := range sortedMapKeys(state) {
			if _, err := callback(thisArg, r.vm.ToValue(append([]int(nil), state[key]...)), r.vm.ToValue(key), call.This); err != nil {
				panic(err)
			}
		}
		return goja.Undefined()
	}))
	_ = r.cssFontFeatureValuesMapProto.DefineAccessorProperty("size", r.namedJSFunction("get size", "", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(len(mapState(call)))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssFontFeatureValuesRuleProto.DefineAccessorProperty("fontFamily", r.namedJSFunction("get fontFamily", "", func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		rule, ok := info.rule()
		if !ok || rule.FeatureValuesRule == nil {
			return r.vm.ToValue("")
		}
		if rule.FeatureValuesRule.Family != "" {
			return r.vm.ToValue(css.DecodeEscapes(rule.FeatureValuesRule.Family))
		}
		return r.vm.ToValue(cssFontFeatureFamilyText(*rule.FeatureValuesRule))
	}), r.namedJSFunction("set fontFamily", "value", func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		if target := info.rulePtr(); target != nil && target.FeatureValuesRule != nil {
			target.FeatureValuesRule.Family = ruleStyleArgumentText(call.Argument(0))
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	for _, name := range []string{"annotation", "ornaments", "stylistic", "swash", "characterVariant", "styleset", "historicalForms"} {
		name := name
		_ = r.cssFontFeatureValuesRuleProto.DefineAccessorProperty(name, r.namedJSFunction("get "+name, "", func(call goja.FunctionCall) goja.Value {
			info := r.requireCSSRuleInfo(call.This)
			ruleObj, _ := call.This.(*goja.Object)
			if ruleObj == nil {
				return r.newFontFeatureValuesMap(map[string][]int{})
			}
			if maps := r.fontFeatureValueMaps[ruleObj]; maps != nil {
				if existing := maps[name]; existing != nil {
					return existing
				}
			}
			if rule, ok := info.rule(); ok {
				r.installFontFeatureValueMaps(ruleObj, rule)
				if maps := r.fontFeatureValueMaps[ruleObj]; maps != nil && maps[name] != nil {
					return maps[name]
				}
			}
			return r.newFontFeatureValuesMap(map[string][]int{})
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}

func (r *Runtime) setupCSSFontFaceDescriptorsProto() {
	if r.cssFontFaceDescriptorsProto == nil {
		r.cssFontFaceDescriptorsProto = r.vm.NewObject()
		_ = r.cssFontFaceDescriptorsProto.SetPrototype(r.cssStyleDeclarationProto)
	}
	r.defineInterfaceToStringTag("CSSFontFaceDescriptors", r.cssFontFaceDescriptorsProto)
	for _, pair := range [][2]string{
		{"src", "src"}, {"fontFamily", "font-family"}, {"fontStyle", "font-style"},
		{"fontWeight", "font-weight"}, {"fontStretch", "font-stretch"}, {"fontWidth", "font-width"},
		{"fontSize", "font-size"}, {"sizeAdjust", "size-adjust"}, {"unicodeRange", "unicode-range"},
		{"fontFeatureSettings", "font-feature-settings"}, {"fontVariationSettings", "font-variation-settings"},
		{"fontNamedInstance", "font-named-instance"}, {"fontDisplay", "font-display"},
		{"fontLanguageOverride", "font-language-override"}, {"ascentOverride", "ascent-override"},
		{"descentOverride", "descent-override"}, {"lineGapOverride", "line-gap-override"},
		{"superscriptPositionOverride", "superscript-position-override"},
		{"subscriptPositionOverride", "subscript-position-override"},
		{"superscriptSizeOverride", "superscript-size-override"},
		{"subscriptSizeOverride", "subscript-size-override"},
	} {
		pair := pair
		for _, spelling := range []string{pair[0], pair[1]} {
			spelling := spelling
			_ = spelling
			getter := r.namedJSFunction("get "+spelling, "", func(call goja.FunctionCall) goja.Value {
				decl, ok := r.ruleStyleDeclarationOf(call.This)
				if !ok || decl == nil || !decl.isFontFaceRule() {
					panic(r.vm.NewTypeError("Illegal invocation"))
				}
				if found, ok := ruleDeclarationValue(decl.declarations(), pair[1]); ok {
					return r.vm.ToValue(serializeDeclarationValue(found.Property, found.Value))
				}
				return r.vm.ToValue("")
			})
			setter := r.namedJSFunction("set "+spelling, "value", func(call goja.FunctionCall) goja.Value {
				decl, ok := r.ruleStyleDeclarationOf(call.This)
				if !ok || decl == nil || !decl.isFontFaceRule() {
					panic(r.vm.NewTypeError("Illegal invocation"))
				}
				decl.mutateSet(pair[1], ruleStyleArgumentText(call.Argument(0)), "")
				return goja.Undefined()
			})
			_ = r.cssFontFaceDescriptorsProto.DefineAccessorProperty(spelling, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
	}
}

func (r *Runtime) setupCSSFontFaceRuleProto() {
	if r.cssFontFaceRuleProto == nil {
		r.cssFontFaceRuleProto = r.vm.NewObject()
		_ = r.cssFontFaceRuleProto.SetPrototype(r.cssRuleProto)
	}
	r.defineInterfaceToStringTag("CSSFontFaceRule", r.cssFontFaceRuleProto)
	_ = r.cssFontFaceRuleProto.DefineAccessorProperty("style", r.namedJSFunction("get style", "", func(call goja.FunctionCall) goja.Value {
		r.requireCSSRuleInfo(call.This)
		obj, _ := call.This.(*goja.Object)
		return r.ruleStyleDeclaration(obj)
	}), r.namedJSFunction("set style", "value", func(call goja.FunctionCall) goja.Value {
		r.requireCSSRuleInfo(call.This)
		obj, _ := call.This.(*goja.Object)
		if obj != nil {
			style := r.ruleStyleDeclaration(obj)
			_ = style.Set("cssText", call.Argument(0))
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssStyleRuleProto.DefineAccessorProperty("style", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.requireCSSRuleInfo(call.This)
		obj, _ := call.This.(*goja.Object)
		return r.ruleStyleDeclaration(obj)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.defineInterfaceToStringTag("CSSRule", r.cssRuleProto)
	r.defineInterfaceToStringTag("CSSStyleRule", r.cssStyleRuleProto)
	r.defineInterfaceToStringTag("CSSImportRule", r.cssImportRuleProto)
}

func (r *Runtime) setupCSSImportRuleProto() {
	_ = r.cssImportRuleProto.DefineAccessorProperty("href", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		if rule, ok := info.rule(); ok && rule.Import != nil {
			return r.vm.ToValue(rule.Import.Href)
		}
		return r.vm.ToValue("")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssImportRuleProto.DefineAccessorProperty("media", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		return r.cssImportMediaList(info)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		text := r.cssomRuleArgument(call.Argument(0))
		if state := r.cssImportMediaState(info); state != nil {
			state.setMediaText(text)
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssImportRuleProto.DefineAccessorProperty("styleSheet", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		return r.cssImportStyleSheet(info)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssImportRuleProto.DefineAccessorProperty("layerName", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		if rule, ok := info.rule(); ok && rule.Import != nil && rule.Import.HasLayer {
			return r.vm.ToValue(rule.Import.Layer)
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssImportRuleProto.DefineAccessorProperty("supportsText", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		if rule, ok := info.rule(); ok && rule.Import != nil && rule.Import.HasSupports {
			return r.vm.ToValue(rule.Import.Supports)
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) setupCSSStyleSheetProto(state *cssomRuntimeState) {
	r.cssStyleSheetProto = r.vm.NewObject()
	if state != nil {
		_ = r.cssStyleSheetProto.DefineDataProperty(cssomStateKey, r.vm.NewDynamicObject(&cssomStateObject{state: state}), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	}
	_ = r.cssStyleSheetProto.DefineAccessorProperty("cssRules", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.cssRuleListForSheetValue(call.This)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssStyleSheetProto.DefineAccessorProperty("rules", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.cssRuleListForSheetValue(call.This)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssStyleSheetProto.DefineAccessorProperty("ownerNode", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.wrapNode(r.sheetOwner(call.This))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssStyleSheetProto.DefineAccessorProperty("parentStyleSheet", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if view := r.constructedSheetView(call.This); view != nil && view.parentObject != nil {
			return view.parentObject
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssStyleSheetProto.DefineAccessorProperty("href", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if view := r.constructedSheetView(call.This); view != nil && view.href != "" {
			return r.vm.ToValue(view.href)
		}
		if url, ok := r.linkedSheetHref(r.sheetOwner(call.This)); ok {
			return r.vm.ToValue(url)
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssStyleSheetProto.DefineAccessorProperty("media", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if view := r.constructedSheetView(call.This); view != nil && view.href != "" {
			return r.cssImportChildMediaList(view)
		}
		return r.mediaListOf(r.sheetOwner(call.This))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssStyleSheetProto.DefineAccessorProperty("title", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		owner := r.sheetOwner(call.This)
		if owner == nil || !owner.HasAttribute("title") {
			return goja.Null()
		}
		return r.vm.ToValue(owner.GetAttribute("title"))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssStyleSheetProto.DefineAccessorProperty("disabled", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if view := r.constructedSheetView(call.This); view != nil {
			return r.vm.ToValue(view.disabled)
		}
		owner := r.sheetOwner(call.This)
		return r.vm.ToValue(r.sheetDisabled[owner] || r.sheetRuleView(owner).disabled)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		view := r.constructedSheetView(call.This)
		owner := r.sheetOwner(call.This)
		if view == nil && owner == nil {
			return goja.Undefined()
		}
		disabled := call.Argument(0).ToBoolean()
		if view != nil {
			if view.disabled != disabled {
				view.disabled = disabled
				r.notifyCSSOMChange(view)
			}
			return goja.Undefined()
		}
		if r.sheetDisabled == nil {
			r.sheetDisabled = make(map[*dom.Node]bool)
		}
		if r.sheetDisabled[owner] != disabled {
			r.sheetDisabled[owner] = disabled
			r.markCSSOMDirty()
			r.notifyMutation()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssStyleSheetProto.DefineAccessorProperty("type", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue("text/css")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssStyleSheetProto.Set("replaceSync", func(call goja.FunctionCall) goja.Value {
		view := r.requireSheetView(call.This)
		text := ""
		if len(call.Arguments) > 0 {
			text = call.Arguments[0].String()
		}
		r.admitCSSOMText(text)
		r.resetSheetRuleView(view, text)
		r.notifyCSSOMChange(view)
		return goja.Undefined()
	})
	_ = r.cssStyleSheetProto.Set("insertRule", r.cssomMethod("insertRule", true, func(call goja.FunctionCall) goja.Value {
		view := r.requireSheetView(call.This)
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'insertRule' on 'CSSStyleSheet': 1 argument required, but only 0 present."))
		}
		source := r.cssomRuleArgument(call.Argument(0))
		index := uint32(0)
		if len(call.Arguments) >= 2 {
			index = r.cssomUnsignedLong(call.Argument(1))
		}
		r.insertSheetRule(view, source, index)
		return r.vm.ToValue(index)
	}))
	_ = r.cssStyleSheetProto.Set("deleteRule", r.cssomMethod("deleteRule", true, func(call goja.FunctionCall) goja.Value {
		view := r.requireSheetView(call.This)
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'deleteRule' on 'CSSStyleSheet': 1 argument required, but only 0 present."))
		}
		r.deleteSheetRule(view, r.cssomUnsignedLong(call.Argument(0)))
		return goja.Undefined()
	}))

	r.defineInterfaceToStringTag("CSSStyleSheet", r.cssStyleSheetProto)
	_ = r.vm.Set("__cssSheetProto__", r.cssStyleSheetProto)
	_ = r.vm.Set("__cssSheetNativeCtor__", r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		return r.newConstructedStyleSheet(call.NewTarget)
	}))
}

func (r *Runtime) setupCSSConstructors() {
	ctorValue, ctorErr := r.vm.RunString(`(function(proto, native) {
		var C = function CSSStyleSheet() {
			if (!new.target) throw new TypeError("Failed to construct 'CSSStyleSheet': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
			return Reflect.construct(native, [], new.target);
		};
		Object.defineProperty(C, 'prototype', { value: proto, writable: false, enumerable: false, configurable: false });
		Object.defineProperty(proto, 'constructor', { value: C, writable: true, enumerable: false, configurable: true });
		return C;
	})(__cssSheetProto__, __cssSheetNativeCtor__)`)
	_ = r.vm.Set("__cssSheetProto__", nil)
	_ = r.vm.Set("__cssSheetNativeCtor__", nil)
	if ctorErr == nil && ctorValue != nil {
		_ = r.vm.Set("CSSStyleSheet", ctorValue)
	}

	r.defineConstructor("CSSRule", r.cssRuleProto)
	if ctor := r.ifaceCtors["CSSRule"]; ctor != nil {
		for name, value := range map[string]int{
			"STYLE_RULE": 1, "IMPORT_RULE": 3, "MEDIA_RULE": 4,
			"FONT_FACE_RULE": 5, "PAGE_RULE": 6, "KEYFRAMES_RULE": 7,
			"NAMESPACE_RULE": 10, "FONT_FEATURE_VALUES_RULE": 14,
		} {
			_ = ctor.DefineDataProperty(name, r.vm.ToValue(value), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		}
	}
	r.defineConstructor("CSSImportRule", r.cssImportRuleProto)
	r.defineConstructor("CSSStyleRule", r.cssStyleRuleProto)
	r.defineConstructor("CSSFontPaletteValuesRule", r.cssFontPaletteValuesRuleProto)
	r.defineConstructor("CSSFontFeatureValuesRule", r.cssFontFeatureValuesRuleProto)
	r.defineConstructor("CSSFontFeatureValuesMap", r.cssFontFeatureValuesMapProto)
	r.defineConstructor("CSSFontFaceRule", r.cssFontFaceRuleProto)
	r.defineConstructor("CSSFontFaceDescriptors", r.cssFontFaceDescriptorsProto)
	for _, name := range []string{"CSSFontPaletteValuesRule", "CSSFontFeatureValuesRule", "CSSFontFeatureValuesMap", "CSSFontFaceRule", "CSSFontFaceDescriptors"} {
		r.defineNonEnumerableGlobal(name)
	}
	r.setupCSSMediaRuleProto()
	r.defineConstructor("CSSStyleDeclaration", r.cssStyleDeclarationProto)
	r.inheritInterfaceConstructor("CSSFontFaceRule", "CSSRule")
	r.inheritInterfaceConstructor("CSSFontFeatureValuesRule", "CSSRule")
	r.inheritInterfaceConstructor("CSSFontPaletteValuesRule", "CSSRule")
	r.inheritInterfaceConstructor("CSSFontFaceDescriptors", "CSSStyleDeclaration")

	if r.documentProto != nil {
		_ = r.documentProto.DefineAccessorProperty("styleSheets", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil || node.Doc == nil {
				return r.newStyleSheetList(nil)
			}
			return r.newStyleSheetList(node.Doc)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
		_ = r.documentProto.DefineAccessorProperty("adoptedStyleSheets", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil || node.Doc == nil {
				return r.vm.NewArray()
			}
			state := r.cssomState()
			state.mu.Lock()
			values := append([]goja.Value(nil), state.documentDeps[node.Doc]...)
			state.mu.Unlock()
			items := make([]interface{}, len(values))
			for i, value := range values {
				items[i] = value
			}
			return r.vm.NewArray(items...)
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil || node.Doc == nil {
				return goja.Undefined()
			}
			var values []goja.Value
			if len(call.Arguments) > 0 && !goja.IsNull(call.Arguments[0]) && !goja.IsUndefined(call.Arguments[0]) {
				array, ok := call.Arguments[0].(*goja.Object)
				if !ok {
					panic(r.vm.NewTypeError("adoptedStyleSheets must be a sequence"))
				}
				length := array.Get("length").ToInteger()
				for i := int64(0); i < length; i++ {
					value := array.Get(strconv.FormatInt(i, 10))
					if r.constructedSheetView(value) == nil {
						panic(r.vm.NewTypeError("adoptedStyleSheets entries must be CSSStyleSheet objects"))
					}
					values = append(values, value)
				}
			}
			state := r.cssomState()
			state.mu.Lock()
			previous := state.documentDeps[node.Doc]
			changed := len(previous) != len(values)
			if !changed {
				for i := range values {
					if previous[i] != values[i] {
						changed = true
						break
					}
				}
			}
			if changed {
				state.documentDeps[node.Doc] = append([]goja.Value(nil), values...)
				state.revision++
			}
			state.mu.Unlock()
			if changed {
				r.notifyMutation()
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}
