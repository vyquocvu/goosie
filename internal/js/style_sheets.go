package js

import (
	"math"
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
	r.cssomCollectionProto("StyleSheetList")
	r.cssomCollectionProto("CSSRuleList")
	r.cssomCollectionProto("MediaList")
	r.cssRuleProto = r.vm.NewObject()
	for name, value := range map[string]int{
		"STYLE_RULE": 1, "IMPORT_RULE": 3, "MEDIA_RULE": 4,
		"FONT_FACE_RULE": 5, "PAGE_RULE": 6, "KEYFRAMES_RULE": 7, "FONT_FEATURE_VALUES_RULE": 14,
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
			"FONT_FACE_RULE": 5, "PAGE_RULE": 6, "KEYFRAMES_RULE": 7, "FONT_FEATURE_VALUES_RULE": 14,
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

func (r *Runtime) installDetachedStyleSheets(obj *goja.Object, doc *dom.Document) {
	_ = obj.DefineAccessorProperty("styleSheets", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.newStyleSheetList(doc)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) newStyleSheetList(doc *dom.Document) goja.Value {
	if doc == nil {
		doc = r.domDoc
	}
	if doc == nil {
		return r.newStyleSheetCollection(nil)
	}
	if r.styleSheetLists == nil {
		r.styleSheetLists = make(map[*dom.Document]goja.Value)
	}
	if obj, ok := r.styleSheetLists[doc]; ok {
		return obj
	}
	obj := r.newStyleSheetCollection(doc)
	r.styleSheetLists[doc] = obj
	return obj
}

func (r *Runtime) cachedStyleSheetOwners(doc *dom.Document) []*dom.Node {
	if doc == nil {
		return nil
	}
	if doc == r.domDoc {
		if state := r.cssomState(); state != nil {
			state.mu.Lock()
			if state.ownersOK && state.ownerDoc == doc {
				owners := state.owners
				state.mu.Unlock()
				return owners
			}
			state.mu.Unlock()
			owners := styleSheetOwners(doc)
			state.mu.Lock()
			state.ownerDoc = doc
			state.owners = owners
			state.ownersOK = true
			state.mu.Unlock()
			return owners
		}
	}
	return styleSheetOwners(doc)
}

func (r *Runtime) newStyleSheetCollection(doc *dom.Document) goja.Value {
	owners := func() []*dom.Node { return r.cachedStyleSheetOwners(doc) }
	target := r.vm.NewObject()
	_ = target.SetPrototype(r.cssomCollectionProto("StyleSheetList"))
	return r.cssomCollection(r.vm.ToValue(r.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(proxied *goja.Object, property string, _ goja.Value) goja.Value {
			if property == "length" {
				return r.vm.ToValue(len(owners()))
			}
			if isCanonicalIndex(property) {
				index, _ := strconv.Atoi(property)
				nodes := owners()
				if index >= 0 && index < len(nodes) {
					return r.wrapCSSStyleSheet(nodes[index])
				}
				return goja.Undefined()
			}
			return proxied.Get(property)
		},
		GetIdx: func(_ *goja.Object, index int, _ goja.Value) goja.Value {
			nodes := owners()
			if index >= 0 && index < len(nodes) {
				return r.wrapCSSStyleSheet(nodes[index])
			}
			return goja.Undefined()
		},
		HasIdx: func(_ *goja.Object, index int) bool { return index >= 0 && index < len(owners()) },
		GetOwnPropertyDescriptorIdx: func(_ *goja.Object, index int) goja.PropertyDescriptor {
			nodes := owners()
			if index < 0 || index >= len(nodes) {
				return goja.PropertyDescriptor{}
			}
			return goja.PropertyDescriptor{Value: r.wrapCSSStyleSheet(nodes[index]), Writable: goja.FLAG_FALSE, Enumerable: goja.FLAG_TRUE, Configurable: goja.FLAG_TRUE}
		},
		OwnKeys: func(proxied *goja.Object) *goja.Object {
			nodes := owners()
			keys := make([]interface{}, 0, len(nodes)+len(proxied.Keys()))
			for index := range nodes {
				keys = append(keys, strconv.Itoa(index))
			}
			for _, key := range proxied.Keys() {
				keys = append(keys, key)
			}
			return r.vm.NewArray(keys...)
		},
	})), "StyleSheetList")
}

func styleSheetOwners(doc *dom.Document) []*dom.Node {
	if doc == nil {
		return nil
	}
	candidates := doc.StyleSheetElements()
	if len(candidates) == 0 {
		return nil
	}
	nodes := make([]*dom.Node, 0, len(candidates))
	for _, node := range candidates {
		if node.Data == "style" {
			if typ := strings.TrimSpace(node.GetAttribute("type")); typ != "" && !strings.EqualFold(typ, "text/css") {
				continue
			}
			nodes = append(nodes, node)
		} else if _, ok := linkedSheetReference(node); ok {
			nodes = append(nodes, node)
		}
	}
	return nodes
}

func linkedSheetReference(node *dom.Node) (string, bool) {
	if node == nil || node.HasAttribute("disabled") {
		return "", false
	}
	isCSS := hasASCIITokenFold(node.GetAttribute("rel"), "stylesheet")
	if !isCSS {
		return "", false
	}
	href := strings.TrimSpace(node.GetAttribute("href"))
	if href == "" {
		return "", false
	}
	return href, true
}

func (r *Runtime) linkedSheetHref(node *dom.Node) (string, bool) {
	href, ok := linkedSheetReference(node)
	if !ok {
		return "", false
	}
	if abs, _, ok := r.resolveURLForNode(href, node); ok {
		return abs, true
	}
	return href, true
}

func (r *Runtime) installSheetAccessor(p *goja.Object) {
	_ = p.DefineAccessorProperty("sheet", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.ownerStyleSheet(r.getNode(call.This))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) installStyleDisabledAccessor(p *goja.Object) {
	_ = p.DefineAccessorProperty("disabled", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		sheet := r.ownerStyleSheet(node)
		if sheet == nil || goja.IsNull(sheet) {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(r.sheetDisabled[node] || r.sheetRuleView(node).disabled)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		sheet := r.ownerStyleSheet(node)
		if sheet == nil || goja.IsNull(sheet) {
			return goja.Undefined()
		}
		disabled := call.Argument(0).ToBoolean()
		if r.sheetDisabled == nil {
			r.sheetDisabled = make(map[*dom.Node]bool)
		}
		if r.sheetDisabled[node] != disabled {
			r.sheetDisabled[node] = disabled
			r.markCSSOMDirty()
			r.notifyMutation()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) ownerStyleSheet(node *dom.Node) goja.Value {
	if node == nil || node.Doc == nil {
		return goja.Null()
	}
	var owners []*dom.Node
	if node.Doc == r.domDoc {
		if state := r.cssomState(); state != nil {
			state.mu.Lock()
			if state.ownersOK && state.ownerDoc == r.domDoc {
				owners = append([]*dom.Node(nil), state.owners...)
			}
			state.mu.Unlock()
			if owners == nil {
				owners = styleSheetOwners(node.Doc)
				state.mu.Lock()
				state.ownerDoc = r.domDoc
				state.owners = append([]*dom.Node(nil), owners...)
				state.ownersOK = true
				state.mu.Unlock()
			}
		}
	}
	if owners == nil {
		owners = styleSheetOwners(node.Doc)
	}
	for _, owner := range owners {
		if owner == node {
			return r.wrapCSSStyleSheet(node)
		}
	}
	return goja.Null()
}

func (r *Runtime) sheetCSSText(owner *dom.Node) string {
	if owner == nil {
		return ""
	}
	if owner.Element() && owner.Data == "link" {
		if text, ok := r.dynamicLinkCSSText(owner); ok {
			return text
		}
		url, ok := r.linkedSheetHref(owner)
		if !ok {
			return ""
		}
		if strings.HasPrefix(strings.ToLower(url), "data:") {
			if text, ok := decodeDataStylesheet(url); ok && len(text) <= MaxScriptBytes {
				return text
			}
		}
		if fn := r.linkedCSSProvider(); fn != nil {
			if text, ok := fn(url); ok {
				return text
			}
		}
		return ""
	}
	if owner.Element() && owner.Data == "style" {
		if fc := owner.FirstChild; fc != nil && fc.NextSibling == nil && (fc.Type == dom.NodeText || fc.Type == dom.NodeCDATASection) {
			return fc.DataContent
		}
		var text strings.Builder
		for child := owner.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == dom.NodeText || child.Type == dom.NodeCDATASection {
				text.WriteString(child.DataContent)
			}
		}
		return text.String()
	}
	return owner.TextContent()
}

type cachedCSSRules struct {
	text         string
	sourceNode   *dom.Node
	effective    string
	parsed       []css.Rule
	rules        []*goja.Object
	owner        *dom.Node
	object       *goja.Object
	constructed  bool
	disabled     bool
	list         goja.Value
	href         string
	base         string
	parentObject *goja.Object
	mediaList    goja.Value
}

func (r *Runtime) installFontFeatureValueMaps(ruleObj *goja.Object, rule css.Rule) {
	if r.fontFeatureValueMaps == nil {
		r.fontFeatureValueMaps = make(map[*goja.Object]map[string]*goja.Object)
	}
	maps := make(map[string]*goja.Object, len(rule.FeatureValues))
	for name, values := range rule.FeatureValues {
		maps[name] = r.newFontFeatureValuesMap(values)
		_ = ruleObj.Set(name, maps[name])
	}
	for _, name := range []string{"annotation", "ornaments", "stylistic", "swash", "characterVariant", "styleset", "historicalForms"} {
		if _, ok := maps[name]; !ok {
			values := map[string][]int{}
			if rule.FeatureValues != nil {
				rule.FeatureValues[name] = values
			}
			maps[name] = r.newFontFeatureValuesMap(values)
			_ = ruleObj.Set(name, maps[name])
		}
	}
	r.fontFeatureValueMaps[ruleObj] = maps
}

func (r *Runtime) newFontFeatureValuesMap(values map[string][]int) *goja.Object {
	if values == nil {
		values = map[string][]int{}
	}
	obj := r.vm.NewObject()
	if r.cssFontFeatureValuesMapProto != nil {
		_ = obj.SetPrototype(r.cssFontFeatureValuesMapProto)
	}
	if r.fontFeatureValueMapStates == nil {
		r.fontFeatureValueMapStates = make(map[*goja.Object]map[string][]int)
	}
	r.fontFeatureValueMapStates[obj] = values
	return obj
}

func fontFeatureValueSequence(value goja.Value) []int {
	exported := value.Export()
	switch v := exported.(type) {
	case []interface{}:
		out := make([]int, 0, len(v))
		for _, item := range v {
			if n, ok := fontFeatureValueInt(item); ok {
				out = append(out, n)
			}
		}
		return out
	case []int:
		return append([]int(nil), v...)
	default:
		if n, ok := fontFeatureValueInt(exported); ok {
			return []int{n}
		}
	}
	return nil
}

func fontFeatureValueInt(value interface{}) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int32:
		return int(v), true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case float32:
		return int(v), true
	}
	return 0, false
}

func cssRulesForCSSOM(text string) []css.Rule {
	segments := cssomRawSegments(text)
	hasMedia := false
	for _, segment := range segments {
		if cssomMediaSegment(text[segment.start:segment.end]) != nil {
			hasMedia = true
			break
		}
	}
	if !hasMedia {
		return cssRulesForCSSOMFlat(text)
	}
	var rules []css.Rule
	for _, segment := range segments {
		piece := text[segment.start:segment.end]
		if media := cssomMediaSegment(piece); media != nil {
			rules = append(rules, *media)
			continue
		}
		rules = append(rules, cssRulesForCSSOMFlat(piece)...)
	}
	return rules
}

func cssomMediaSegment(piece string) *css.Rule {
	trimmed := strings.TrimSpace(piece)
	for strings.HasPrefix(trimmed, "/*") {
		end := strings.Index(trimmed[2:], "*/")
		if end < 0 {
			return nil
		}
		trimmed = strings.TrimSpace(trimmed[end+4:])
	}
	if len(trimmed) <= len("@media") || !strings.EqualFold(trimmed[:len("@media")], "@media") {
		return nil
	}
	next := trimmed[len("@media")]
	if isIdentByte(next) || next == '-' {
		return nil
	}
	open, close := cssomBlockBodyRange(trimmed)
	if open < 0 || close < 0 || open == 0 || trimmed[open-1] != '{' {
		return nil
	}
	condition := strings.TrimSpace(trimmed[len("@media") : open-1])
	inner := cssRulesForCSSOM(trimmed[open:close])
	if len(inner) > 0 {
		filtered := inner[:0]
		for _, r := range inner {
			if r.Import != nil {
				continue
			}
			filtered = append(filtered, r)
		}
		inner = filtered
	}
	return &css.Rule{SelectorStrs: []string{"@media"}, Media: &css.MediaRule{Condition: condition, Rules: inner}}
}

func cssRulesForCSSOMFlat(text string) []css.Rule {
	parsed := css.Parse(text)
	imports := make([]css.Rule, 0, len(parsed.Imports))
	for i := range parsed.Imports {
		imp := parsed.Imports[i]
		imports = append(imports, css.Rule{SelectorStrs: []string{"@import"}, Import: &imp})
	}
	if len(parsed.Rules) > 0 {
		valid := parsed.Rules[:0]
		for _, rule := range parsed.Rules {
			ok := true
			for _, sel := range rule.SelectorStrs {
				trimmed := strings.TrimSpace(sel)
				if strings.HasPrefix(trimmed, "@") {
					continue
				}
				if strings.Contains(strings.ToLower(trimmed), ":nth-") || strings.Contains(strings.ToLower(trimmed), "::-webkit") {
					if _, err := css.ParseSelectorList(sel); err != nil {
						ok = false
						break
					}
				}
			}
			if ok {
				valid = append(valid, rule)
			}
		}
		parsed.Rules = valid
	}
	if len(parsed.Rules) == 0 {
		rules := make([]css.Rule, 0, len(imports)+len(parsed.FontFaces)+len(parsed.FontFeatureValues)+len(parsed.FontPalettes))
		rules = append(rules, imports...)
		for _, face := range parsed.FontFaces {
			raw := "@font-face {" + face.Raw + "}"
			rules = append(rules, css.Rule{Raw: raw, SelectorStrs: []string{"@font-face"}, Declarations: filterFontFaceDeclarations(face.Declarations)})
		}
		for i := range parsed.FontFeatureValues {
			feature := parsed.FontFeatureValues[i]
			rules = append(rules, css.Rule{SelectorStrs: []string{"@font-feature-values"}, FeatureValues: feature.Values, FeatureValuesRule: &feature})
		}
		for i := range parsed.FontPalettes {
			palette := parsed.FontPalettes[i]
			rules = append(rules, css.Rule{SelectorStrs: []string{"@font-palette-values"}, FontPalette: &palette})
		}
		return rules
	}
	return append(imports, parsed.Rules...)
}

func (r *Runtime) sheetRuleView(owner *dom.Node) *cachedCSSRules {
	text := r.sheetCSSText(owner)
	if owner == nil {
		parsed := cssRulesForCSSOM(text)
		return &cachedCSSRules{text: text, effective: text, parsed: parsed, rules: r.wrapCSSRules(nil, parsed)}
	}
	view, ok := r.cssRuleLists[owner]
	sourceNode := (*dom.Node)(nil)
	if owner.Element() && owner.Data == "style" {
		sourceNode = owner.FirstChild
	}
	if ok && view.text == text && view.sourceNode == sourceNode {
		return view
	}
	view = &cachedCSSRules{owner: owner, object: r.wrapCSSStyleSheet(owner), text: text, sourceNode: sourceNode, base: r.sheetBaseURL(owner)}
	if r.cssRuleLists == nil {
		r.cssRuleLists = make(map[*dom.Node]*cachedCSSRules)
	}
	r.cssRuleLists[owner] = view
	r.resetSheetRuleView(view, text)
	return view
}

func (r *Runtime) sheetRuleObjects(owner *dom.Node) []*goja.Object {
	return r.sheetRuleView(owner).rules
}

func (r *Runtime) wrapCSSRules(view *cachedCSSRules, parsed []css.Rule) []*goja.Object {
	rules := make([]*goja.Object, len(parsed))
	for i := range parsed {
		rules[i] = r.wrapCSSStyleRule(view, i)
	}
	return rules
}

func (r *Runtime) wrapCSSStyleSheet(owner *dom.Node) *goja.Object {
	if owner == nil {
		return r.cssStyleSheetObject(owner)
	}
	if r.cssStyleSheetObjects == nil {
		r.cssStyleSheetObjects = make(map[*dom.Node]*goja.Object)
	}
	if obj := r.cssStyleSheetObjects[owner]; obj != nil {
		return obj
	}
	obj := r.cssStyleSheetObject(owner)
	r.cssStyleSheetObjects[owner] = obj
	return obj
}

func (r *Runtime) cssStyleSheetObject(owner *dom.Node) *goja.Object {
	obj := r.vm.NewObject()
	_ = obj.SetPrototype(r.cssStyleSheetProto)
	if r.cssSheetOwners == nil {
		r.cssSheetOwners = make(map[*goja.Object]*dom.Node)
	}
	r.cssSheetOwners[obj] = owner
	return obj
}

func (r *Runtime) sheetOwner(sheet goja.Value) *dom.Node {
	obj, ok := sheet.(*goja.Object)
	if !ok {
		return nil
	}
	return r.cssSheetOwners[obj]
}

func (r *Runtime) mediaListOf(owner *dom.Node) goja.Value {
	if owner == nil {
		return r.newMediaList(owner)
	}
	if list, ok := r.cssMediaLists[owner]; ok {
		return list
	}
	if r.cssMediaLists == nil {
		r.cssMediaLists = make(map[*dom.Node]goja.Value)
	}
	list := r.newMediaList(owner)
	r.cssMediaLists[owner] = list
	return list
}

type mediaListState struct {
	owner    *dom.Node
	override []string
	base     string
}

func (st *mediaListState) attributeText() string {
	if st == nil || st.owner == nil {
		return ""
	}
	return st.owner.GetAttribute("media")
}

func (st *mediaListState) text() string {
	attr := st.attributeText()
	if st.override != nil && attr == st.base {
		return strings.Join(st.override, ", ")
	}
	st.override = nil
	segs := mediaSegments(attr)
	if len(segs) == 0 {
		return ""
	}
	return strings.Join(segs, ", ")
}

func (st *mediaListState) segments() []string {
	attr := st.attributeText()
	if st.override != nil && attr == st.base {
		return st.override
	}
	st.override = nil
	return mediaSegments(attr)
}

func (r *Runtime) newMediaList(owner *dom.Node) goja.Value {
	state := &mediaListState{owner: owner}
	mediaText := func() string { return state.text() }
	segments := func() []string { return state.segments() }
	proto := r.cssomCollectionProto("MediaList")
	target := r.vm.NewObject()
	_ = target.SetPrototype(proto)
	proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(proxied *goja.Object, property string, _ goja.Value) goja.Value {
			switch property {
			case "mediaText":
				return r.vm.ToValue(mediaText())
			case "length":
				return r.vm.ToValue(len(segments()))
			}
			if isCanonicalIndex(property) {
				parts := segments()
				index, _ := strconv.Atoi(property)
				if index >= 0 && index < len(parts) {
					return r.vm.ToValue(parts[index])
				}
				return goja.Undefined()
			}
			return proxied.Get(property)
		},
		GetIdx: func(_ *goja.Object, index int, _ goja.Value) goja.Value {
			parts := segments()
			if index >= 0 && index < len(parts) {
				return r.vm.ToValue(parts[index])
			}
			return goja.Undefined()
		},
		HasIdx: func(_ *goja.Object, index int) bool { return index >= 0 && index < len(segments()) },
		GetOwnPropertyDescriptorIdx: func(_ *goja.Object, index int) goja.PropertyDescriptor {
			parts := segments()
			if index < 0 || index >= len(parts) {
				return goja.PropertyDescriptor{}
			}
			return goja.PropertyDescriptor{Value: r.vm.ToValue(parts[index]), Writable: goja.FLAG_FALSE, Enumerable: goja.FLAG_TRUE, Configurable: goja.FLAG_TRUE}
		},
		OwnKeys: func(proxied *goja.Object) *goja.Object {
			parts := segments()
			keys := make([]interface{}, 0, len(parts)+len(proxied.Keys()))
			for index := range parts {
				keys = append(keys, strconv.Itoa(index))
			}
			for _, key := range proxied.Keys() {
				keys = append(keys, key)
			}
			return r.vm.NewArray(keys...)
		},
	})
	value := r.vm.ToValue(proxy)
	if r.cssMediaListStates == nil {
		r.cssMediaListStates = map[*goja.Object]*mediaListState{}
	}
	if obj, ok := value.(*goja.Object); ok {
		r.cssMediaListStates[obj] = state
	}
	return r.cssomCollection(value, "MediaList")
}

func (r *Runtime) mediaStateOf(obj *goja.Object) *mediaListState {
	if obj == nil {
		return nil
	}
	return r.cssMediaListStates[obj]
}

func mediaSegments(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			out = append(out, "not all")
			continue
		}
		out = append(out, strings.ToLower(part))
	}
	return out
}

func (st *mediaListState) setMediaText(text string) {
	segs := mediaSegments(text)
	if segs == nil {
		segs = []string{}
	}
	st.override = segs
	st.base = st.attributeText()
}

func (st *mediaListState) appendMedium(medium string) {
	if medium == "" {
		return
	}
	segs := st.segments()
	for _, existing := range segs {
		if strings.EqualFold(existing, medium) {
			return
		}
	}
	st.override = append(append([]string{}, segs...), medium)
	st.base = st.attributeText()
}

func (st *mediaListState) deleteMedium(medium string) bool {
	if medium == "" {
		return true
	}
	segs := st.segments()
	for i, existing := range segs {
		if strings.EqualFold(existing, medium) {
			next := append(append([]string{}, segs[:i]...), segs[i+1:]...)
			st.override = next
			st.base = st.attributeText()
			return true
		}
	}
	return false
}

func (r *Runtime) wrapCSSStyleRule(view *cachedCSSRules, index int) *goja.Object {
	return r.wrapCSSRuleAtPath(view, []int{index})
}

func (r *Runtime) wrapCSSRuleAtPath(view *cachedCSSRules, path []int) *goja.Object {
	obj := r.vm.NewObject()
	_ = obj.SetPrototype(r.cssStyleRuleProto)
	if r.cssRuleWrappers == nil {
		r.cssRuleWrappers = make(map[*goja.Object]cssRuleInfo)
	}
	info := cssRuleInfo{view: view, index: path[0], path: append([]int(nil), path...)}
	if view != nil {
		info.owner = view.owner
	}
	if rule, ok := info.rule(); ok && rule.Media != nil {
		if r.cssMediaRuleProto != nil {
			_ = obj.SetPrototype(r.cssMediaRuleProto)
		}
	} else if rule, ok := info.rule(); ok && rule.Import != nil {
		if r.cssImportRuleProto != nil {
			_ = obj.SetPrototype(r.cssImportRuleProto)
		}
		info.importState = &cssImportRuleState{}
	} else if rule, ok := info.rule(); ok && rule.FeatureValues != nil || ok && rule.FeatureValuesRule != nil {
		_ = obj.SetPrototype(r.cssFontFeatureValuesRuleProto)
		r.installFontFeatureValueMaps(obj, rule)
	} else if rule, ok := info.rule(); ok && rule.FontPalette != nil {
		_ = obj.SetPrototype(r.cssFontPaletteValuesRuleProto)
	} else if rule, ok := info.rule(); ok && isFontFaceCSSRule(rule) {
		if r.cssFontFaceRuleProto != nil {
			_ = obj.SetPrototype(r.cssFontFaceRuleProto)
		}
	}
	r.cssRuleWrappers[obj] = info
	return obj
}

type cssRuleInfo struct {
	owner       *dom.Node
	view        *cachedCSSRules
	index       int
	path        []int
	importState *cssImportRuleState
}

func (i cssRuleInfo) rulePath() []int {
	if len(i.path) > 0 {
		return i.path
	}
	return []int{i.index}
}

func (i cssRuleInfo) rulePtr() *css.Rule {
	if i.view == nil {
		return nil
	}
	path := i.rulePath()
	rules := i.view.parsed
	var current *css.Rule
	for depth, index := range path {
		if index < 0 || index >= len(rules) {
			return nil
		}
		current = &rules[index]
		if depth < len(path)-1 {
			if current.Media == nil {
				return nil
			}
			rules = current.Media.Rules
		}
	}
	return current
}

func (i cssRuleInfo) rule() (css.Rule, bool) {
	rule := i.rulePtr()
	if rule == nil {
		return css.Rule{}, false
	}
	return *rule, true
}

func (i cssRuleInfo) sheetObject() *goja.Object {
	if i.view == nil {
		return nil
	}
	return i.view.object
}

func (r *Runtime) cssRuleInfoOf(value goja.Value) (cssRuleInfo, bool) {
	obj, ok := value.(*goja.Object)
	if !ok {
		return cssRuleInfo{}, false
	}
	info, ok := r.cssRuleWrappers[obj]
	return info, ok
}

func (r *Runtime) requireCSSRuleInfo(value goja.Value) cssRuleInfo {
	info, ok := r.cssRuleInfoOf(value)
	if !ok {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	return info
}

func (r *Runtime) cssomRuleArgument(value goja.Value) string {
	if value == nil {
		return "undefined"
	}
	if _, isSymbol := value.(*goja.Symbol); isSymbol {
		panic(r.vm.NewTypeError("Cannot convert a Symbol value to a string"))
	}
	return value.String()
}

func (r *Runtime) cssomUnsignedLong(value goja.Value) uint32 {
	if value == nil {
		return 0
	}
	if _, isSymbol := value.(*goja.Symbol); isSymbol {
		panic(r.vm.NewTypeError("Cannot convert a Symbol value to a number"))
	}
	return uint32(value.ToInteger())
}

func (r *Runtime) ruleStyleDeclarationOf(value goja.Value) (*ruleStyleDeclaration, bool) {
	obj, ok := value.(*goja.Object)
	if !ok || r.ruleStyleDeclarations == nil {
		return nil, false
	}
	decl, ok := r.ruleStyleDeclarations[obj]
	return decl, ok
}

func (r *Runtime) ruleStyleDeclaration(ruleWrapper *goja.Object) *goja.Object {
	if r.ruleStyleObjects == nil {
		r.ruleStyleObjects = make(map[*goja.Object]*goja.Object)
	}
	if obj := r.ruleStyleObjects[ruleWrapper]; obj != nil {
		return obj
	}
	decl := &ruleStyleDeclaration{runtime: r, ruleWrapper: ruleWrapper}
	obj := r.vm.NewDynamicObject(decl)
	if r.ruleStyleDeclarations == nil {
		r.ruleStyleDeclarations = make(map[*goja.Object]*ruleStyleDeclaration)
	}
	r.ruleStyleDeclarations[obj] = decl
	if info, ok := r.cssRuleWrappers[ruleWrapper]; ok {
		if rule, ok := info.rule(); ok && isFontFaceCSSRule(rule) && r.cssFontFaceDescriptorsProto != nil {
			_ = obj.SetPrototype(r.cssFontFaceDescriptorsProto)
		} else if r.cssStyleDeclarationProto != nil {
			_ = obj.SetPrototype(r.cssStyleDeclarationProto)
		}
	} else if r.cssStyleDeclarationProto != nil {
		_ = obj.SetPrototype(r.cssStyleDeclarationProto)
	}
	r.ruleStyleObjects[ruleWrapper] = obj
	return obj
}

func (r *Runtime) setCSSStyleRuleSelector(this goja.Value, value string) {
	info := r.requireCSSRuleInfo(this)
	rule, ok := info.rule()
	if !ok || info.view == nil {
		return
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		panic(r.domError("SyntaxError", "Failed to set the 'selectorText' property on 'CSSStyleRule': The selector provided is invalid."))
	}
	if _, err := css.ParseSelectorList(trimmed); err != nil {
		lower := strings.ToLower(trimmed)
		if !strings.Contains(lower, ":is(") && !strings.Contains(lower, ":where(") {
			panic(r.domError("SyntaxError", "Failed to set the 'selectorText' property on 'CSSStyleRule': The selector provided is invalid."))
		}
	}
	parsed := css.Parse(trimmed + " {}")
	if len(parsed.Rules) != 1 || len(parsed.Rules[0].SelectorStrs) == 0 {
		panic(r.domError("SyntaxError", "Failed to set the 'selectorText' property on 'CSSStyleRule': The selector provided is invalid."))
	}
	replacement := cssRuleSelectorText(parsed.Rules[0]) + " { " + cssRuleDeclarationText(rule.Declarations) + " }"
	text, ok := mutateCSSOMRuleTextAtPath(info.view.effective, info.rulePath(), replacement, false)
	if !ok {
		return
	}
	r.admitCSSOMText(text)
	info.view.effective = text
	info.view.parsed = cssRulesForCSSOM(text)
	r.notifyCSSOMChange(info.view)
}

func cssRuleSelectorText(rule css.Rule) string {
	parts := make([]string, len(rule.SelectorStrs))
	for i, part := range rule.SelectorStrs {
		parts[i] = normalizeWebkitPseudoElements(canonicalizeNth(canonicalSelectorAtoms(canonicalSelectorCombinators(normalizeSelectorFunctionWhitespace(part)))))
	}
	return strings.Join(parts, ", ")
}

func canonicalizeNth(selector string) string {
	names := []string{"nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type"}
	var out []byte
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if ch != ':' || i+1 >= len(selector) || selector[i+1] == ':' {
			out = append(out, ch)
			continue
		}
		matched := ""
		for _, name := range names {
			if len(selector) >= i+1+len(name) && strings.EqualFold(selector[i+1:i+1+len(name)], name) {
				matched = name
				break
			}
		}
		if matched == "" {
			out = append(out, ch)
			continue
		}
		open := i + 1 + len(matched)
		if open >= len(selector) || selector[open] != '(' {
			out = append(out, ch)
			continue
		}
		depth := 0
		end := -1
		for j := open; j < len(selector); j++ {
			if selector[j] == '(' {
				depth++
			} else if selector[j] == ')' {
				depth--
				if depth == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 {
			out = append(out, ch)
			continue
		}
		inner := selector[open+1 : end]
		if canonical, ok := css.CanonicalNth(strings.TrimSpace(inner)); ok {
			out = append(out, []byte(":"+matched+"("+canonical+")")...)
			i = end
			continue
		}
		out = append(out, selector[i:end+1]...)
		i = end
	}
	return string(out)
}

func normalizeWebkitPseudoElements(selector string) string {
	lower := strings.ToLower(selector)
	idx := strings.Index(lower, "::-webkit-")
	for idx >= 0 {
		start := idx + len("::-")
		end := start
		for end < len(selector) {
			if selector[end] == '\\' && end+1 < len(selector) {
				end += 2
				continue
			}
			if !isIdentByte(selector[end]) {
				break
			}
			end++
		}
		selector = selector[:start] + strings.ToLower(selector[start:end]) + selector[end:]
		idx = strings.Index(strings.ToLower(selector[end:]), "::-webkit-")
		if idx >= 0 {
			idx += end
		}
	}
	return selector
}

func canonicalSelectorAtoms(selector string) string {
	out := make([]byte, 0, len(selector))
	rawSpans := partInvalidArgumentSpans(selector)
	var quote byte
	escaped := false
	compoundStart := true
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			out = append(out, ch)
			escaped = true
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			continue
		}
		if ch == '[' {
			end := i + 1
			var innerQuote byte
			var innerEscape bool
			for end < len(selector) {
				c := selector[end]
				if innerEscape {
					innerEscape = false
				} else if c == '\\' {
					innerEscape = true
				} else if innerQuote != 0 {
					if c == innerQuote {
						innerQuote = 0
					}
				} else if c == '\'' || c == '"' {
					innerQuote = c
				} else if c == ']' {
					break
				}
				end++
			}
			if end < len(selector) {
				if offsetInSpans(rawSpans, i) {
					out = append(out, selector[i:end+1]...)
				} else {
					out = append(out, canonicalAttributeSelector(selector[i+1:end])...)
				}
				i = end
				compoundStart = false
				continue
			}
		}
		if ch == ',' {
			for len(out) > 0 && out[len(out)-1] == ' ' && (len(out) < 2 || out[len(out)-2] != ',') {
				out = out[:len(out)-1]
			}
			out = append(out, ',', ' ')
			for i+1 < len(selector) && selector[i+1] == ' ' {
				i++
			}
			compoundStart = true
			continue
		}
		if ch == '*' && i+2 < len(selector) && selector[i+1] == '|' && selector[i+2] == '*' {
			if compoundStart {
				if i+3 < len(selector) && selector[i+3] == ')' {
					out = append(out, '*')
					i += 2
					compoundStart = false
					continue
				}
				i += 2
				continue
			}
			out = append(out, '*')
			i += 2
			compoundStart = false
			continue
		}
		if ch == ' ' || ch == '>' || ch == '+' || ch == '~' || ch == '(' {
			compoundStart = true
		} else if ch != ')' {
			compoundStart = false
		}
		out = append(out, ch)
	}
	return strings.TrimSpace(string(out))
}

func matchingParenEnd(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 < len(s) {
				i++
			}
		case '"', '\'':
			quote := s[i]
			i++
			for i < len(s) && s[i] != quote {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				i++
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func partInvalidArgumentSpans(selector string) [][2]int {
	var spans [][2]int
	afterPart := false
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if ch == '\\' {
			if i+1 < len(selector) {
				i++
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote := ch
			i++
			for i < len(selector) && selector[i] != quote {
				if selector[i] == '\\' && i+1 < len(selector) {
					i++
				}
				i++
			}
			continue
		}
		if ch == '[' {
			for i < len(selector) {
				if selector[i] == '\\' && i+1 < len(selector) {
					i += 2
					continue
				}
				if selector[i] == '\'' || selector[i] == '"' {
					quote := selector[i]
					i++
					for i < len(selector) && selector[i] != quote {
						if selector[i] == '\\' && i+1 < len(selector) {
							i++
						}
						i++
					}
				}
				if i < len(selector) && selector[i] == ']' {
					break
				}
				i++
			}
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' || ch == ',' || ch == '>' || ch == '+' || ch == '~' {
			afterPart = false
			continue
		}
		if ch != ':' {
			continue
		}
		double := i+1 < len(selector) && selector[i+1] == ':'
		j := i + 1
		if double {
			j++
		}
		start := j
		for j < len(selector) {
			if selector[j] == '\\' && j+1 < len(selector) {
				j += 2
				continue
			}
			if !isIdentByte(selector[j]) {
				break
			}
			j++
		}
		name := strings.ToLower(selector[start:j])
		end := -1
		if j < len(selector) && selector[j] == '(' {
			end = matchingParenEnd(selector, j)
		}
		if double {
			if name == "part" {
				afterPart = true
			}
			if end > j {
				i = end
			} else {
				i = j - 1
			}
			continue
		}
		if afterPart && (name == "is" || name == "where") && end > j {
			spans = append(spans, [2]int{j + 1, end})
		}
		if end > j {
			i = end
		} else {
			i = j - 1
		}
	}
	return spans
}

func offsetInSpans(spans [][2]int, offset int) bool {
	for _, span := range spans {
		if offset >= span[0] && offset < span[1] {
			return true
		}
	}
	return false
}

func canonicalAttributeSelector(body string) string {
	b := strings.TrimSpace(body)
	if strings.HasPrefix(b, "|") {
		b = strings.TrimSpace(b[1:])
	}
	opStart, opEnd := -1, -1
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '=':
			opEnd = i + 1
			opStart = i
			if i > 0 && strings.ContainsRune("~|^$*", rune(b[i-1])) {
				opStart = i - 1
			}
		}
		if opEnd >= 0 {
			break
		}
	}
	if opEnd < 0 {
		return "[" + b + "]"
	}
	name := strings.TrimSpace(b[:opStart])
	op := b[opStart:opEnd]
	rest := strings.TrimSpace(b[opEnd:])
	flag := ""
	if n := len(rest); n >= 2 && (rest[n-2] == ' ' || rest[n-2] == '\t') {
		last := rest[n-1]
		if last == 'i' || last == 'I' || last == 's' || last == 'S' {
			flag = " " + strings.ToLower(string(last))
			rest = strings.TrimSpace(rest[:n-1])
		}
	}
	var value string
	if len(rest) >= 2 && (rest[0] == '"' || rest[0] == '\'') {
		value = css.DecodeEscapes(rest[1 : len(rest)-1])
	} else {
		value = css.DecodeEscapes(rest)
	}
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	return "[" + name + op + "\"" + value + "\"" + flag + "]"
}

func canonicalSelectorCombinators(selector string) string {
	out := make([]byte, 0, len(selector))
	depth := 0
	var quote byte
	escaped := false
	pendingSpace := false
	writePending := func() {
		if pendingSpace && len(out) > 0 && out[len(out)-1] != ' ' {
			out = append(out, ' ')
		}
		pendingSpace = false
	}
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			writePending()
			out = append(out, ch)
			escaped = true
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			writePending()
			quote = ch
			out = append(out, ch)
			continue
		}
		if ch == '(' || ch == '[' {
			writePending()
			depth++
			out = append(out, ch)
			continue
		}
		if ch == ')' || ch == ']' {
			if depth > 0 {
				depth--
			}
			out = append(out, ch)
			continue
		}
		if depth > 0 {
			out = append(out, ch)
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' {
			pendingSpace = true
			continue
		}
		if ch == '>' || ch == '+' || ch == '~' {
			for len(out) > 0 && out[len(out)-1] == ' ' {
				out = out[:len(out)-1]
			}
			if len(out) > 0 {
				out = append(out, ' ')
			}
			out = append(out, ch, ' ')
			pendingSpace = false
			continue
		}
		writePending()
		out = append(out, ch)
	}
	return strings.TrimSpace(string(out))
}

func cssRuleDeclarationText(declarations []css.Declaration) string {
	parts := make([]string, 0, len(declarations))
	for _, important := range []bool{false, true} {
		for _, declaration := range declarations {
			if declaration.Important != important {
				continue
			}
			value := serializeDeclarationValue(declaration.Property, declaration.Value)
			if declaration.Important {
				value += " !important"
			}
			parts = append(parts, declaration.Property+": "+value+";")
		}
	}
	return strings.Join(parts, " ")
}

func normalizeDeclarationValue(value string) string {
	out := make([]byte, 0, len(value)+8)
	var quote byte
	escaped := false
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			continue
		}
		out = append(out, ch)
		if ch == ',' && i+1 < len(value) {
			next := value[i+1]
			if next != ' ' && next != '\t' && next != '\n' && next != '\r' && next != '\f' {
				out = append(out, ' ')
			}
		}
	}
	return string(out)
}

func serializeDeclarationValue(property, value string) string {
	if strings.HasPrefix(property, "--") {
		return normalizeDeclarationValue(value)
	}
	return normalizeDeclarationValue(normalizeNumbers(normalizeHexColors(normalizeHslHwbColors(normalizeUrls(value)))))
}

func normalizeUrls(value string) string {
	out := make([]byte, 0, len(value)+8)
	var quote byte
	escaped := false
	for i := 0; i < len(value); {
		ch := value[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			i++
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			i++
			continue
		}
		if (ch == 'u' || ch == 'U') && strings.EqualFold(value[i:min(i+4, len(value))], "url(") && (i == 0 || !isIdentByte(value[i-1])) {
			if text, consumed, ok := canonicalURLToken(value[i:]); ok {
				out = append(out, text...)
				i += consumed
				continue
			}
			rp := strings.IndexByte(value[i:], ')')
			if rp < 0 {
				out = append(out, value[i:]...)
				break
			}
			end := i + rp + 1
			out = append(out, value[i:end]...)
			i = end
			continue
		}
		out = append(out, ch)
		i++
	}
	return string(out)
}

func canonicalURLToken(s string) (string, int, bool) {
	pos := 4
	for pos < len(s) && isURLSpace(s[pos]) {
		pos++
	}
	if pos >= len(s) {
		return "", 0, false
	}
	var decoded []byte
	switch s[pos] {
	case '"', '\'':
		q := s[pos]
		pos++
		closed := false
		for pos < len(s) {
			c := s[pos]
			if c == '\\' {
				b, n, ok := decodeCSSEscape(s[pos:])
				if !ok {
					pos++
					continue
				}
				decoded = append(decoded, b...)
				pos += n
				continue
			}
			if c == q {
				pos++
				closed = true
				break
			}
			decoded = append(decoded, c)
			pos++
		}
		if !closed {
			return "", 0, false
		}
		for pos < len(s) && isURLSpace(s[pos]) {
			pos++
		}
		if pos >= len(s) || s[pos] != ')' {
			return "", 0, false
		}
		pos++
	default:
		for pos < len(s) {
			c := s[pos]
			if c == '\\' {
				b, n, ok := decodeCSSEscape(s[pos:])
				if !ok {
					pos++
					continue
				}
				decoded = append(decoded, b...)
				pos += n
				continue
			}
			if c == ')' || isURLSpace(c) {
				break
			}
			if c == '"' || c == '\'' || c == '(' {
				return "", 0, false
			}
			decoded = append(decoded, c)
			pos++
		}
		for pos < len(s) && isURLSpace(s[pos]) {
			pos++
		}
		if pos >= len(s) || s[pos] != ')' {
			return "", 0, false
		}
		pos++
	}
	encoded := make([]byte, 0, len(decoded)+2)
	for _, c := range decoded {
		if c == '"' || c == '\\' {
			encoded = append(encoded, '\\')
		}
		encoded = append(encoded, c)
	}
	return "url(\"" + string(encoded) + "\")", pos, true
}

func isURLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func decodeCSSEscape(s string) ([]byte, int, bool) {
	if len(s) < 2 || s[0] != '\\' {
		return nil, 0, false
	}
	c := s[1]
	if c >= 0x80 {
		return []byte{c}, 2, true
	}
	hexDigits := 0
	for hexDigits < len(s)-1 && isHexByte(s[1+hexDigits]) {
		hexDigits++
	}
	if hexDigits > 0 {
		if hexDigits > 6 {
			hexDigits = 6
		}
		cp, err := strconv.ParseUint(s[1:1+hexDigits], 16, 32)
		j := 1 + hexDigits
		if j < len(s) && s[j] == ' ' {
			j++
		}
		if err != nil {
			return []byte{c}, 2, true
		}
		return []byte(string(rune(cp))), j, true
	}
	if c == '\n' || c == '\r' || c == '\f' {
		return nil, 0, false
	}
	return []byte{c}, 2, true
}

func normalizeHexColors(value string) string {
	out := make([]byte, 0, len(value)+8)
	var quote byte
	escaped := false
	for i := 0; i < len(value); {
		ch := value[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			i++
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			i++
			continue
		}
		if (ch == 'u' || ch == 'U') && strings.EqualFold(value[i:min(i+4, len(value))], "url(") {
			rp := strings.IndexByte(value[i:], ')')
			if rp < 0 {
				out = append(out, value[i:]...)
				break
			}
			end := i + rp + 1
			out = append(out, value[i:end]...)
			i = end
			continue
		}
		if ch == '#' && (i == 0 || !isIdentByte(value[i-1])) {
			if consumed, css, ok := parseHexColorToken(value[i:]); ok {
				out = append(out, css...)
				i += consumed
				continue
			}
		}
		out = append(out, ch)
		i++
	}
	return string(out)
}

func parseHexColorToken(s string) (int, string, bool) {
	body := s[1:]
	n := 0
	for n < len(body) && isHexByte(body[n]) {
		n++
	}
	if n != 3 && n != 4 && n != 6 && n != 8 {
		return 0, "", false
	}
	if n < len(body) && isIdentByte(body[n]) {
		return 0, "", false
	}
	var r, g, b, a uint8
	switch n {
	case 3:
		r, g, b = hexVal(body[0])*17, hexVal(body[1])*17, hexVal(body[2])*17
		a = 255
	case 4:
		r, g, b, a = hexVal(body[0])*17, hexVal(body[1])*17, hexVal(body[2])*17, hexVal(body[3])*17
	case 6:
		r, g, b = hexPair(body[0], body[1]), hexPair(body[2], body[3]), hexPair(body[4], body[5])
		a = 255
	case 8:
		r, g, b, a = hexPair(body[0], body[1]), hexPair(body[2], body[3]), hexPair(body[4], body[5]), hexPair(body[6], body[7])
	}
	channels := strconv.Itoa(int(r)) + ", " + strconv.Itoa(int(g)) + ", " + strconv.Itoa(int(b))
	if a == 255 {
		return 1 + n, "rgb(" + channels + ")", true
	}
	return 1 + n, "rgba(" + channels + ", " + formatHexAlpha(a) + ")", true
}

func formatHexAlpha(b uint8) string {
	v := float64(b) / 255
	for d := 1; d <= 4; d++ {
		s := strconv.FormatFloat(v, 'f', d, 64)
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		if int(math.Floor(x*255+0.5)) == int(b) {
			for len(s) > 1 && s[len(s)-1] == '0' {
				s = s[:len(s)-1]
			}
			return strings.TrimSuffix(s, ".")
		}
	}
	return strconv.FormatFloat(v, 'f', 3, 64)
}

func hexVal(c byte) uint8 {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return 0
}

func hexPair(hi, lo byte) uint8 {
	return hexVal(hi)<<4 | hexVal(lo)
}

func normalizeHslHwbColors(value string) string {
	out := make([]byte, 0, len(value)+8)
	var quote byte
	escaped := false
	for i := 0; i < len(value); {
		ch := value[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			i++
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			i++
			continue
		}
		if (ch == 'u' || ch == 'U') && strings.EqualFold(value[i:min(i+4, len(value))], "url(") {
			rp := strings.IndexByte(value[i:], ')')
			if rp < 0 {
				out = append(out, value[i:]...)
				break
			}
			end := i + rp + 1
			out = append(out, value[i:end]...)
			i = end
			continue
		}
		if (ch == 'h' || ch == 'H') && (i == 0 || !isIdentByte(value[i-1])) {
			if consumed, css, ok := serializeHslHwbToken(value[i:]); ok {
				out = append(out, css...)
				i += consumed
				continue
			}
		}
		out = append(out, ch)
		i++
	}
	return string(out)
}

func serializeHslHwbToken(s string) (int, string, bool) {
	rp := strings.IndexByte(s, ')')
	if rp < 0 {
		return 0, "", false
	}
	nameEnd := strings.IndexByte(s, '(')
	if nameEnd < 0 || nameEnd > rp {
		return 0, "", false
	}
	name := strings.ToLower(s[:nameEnd])
	if name != "hsl" && name != "hsla" && name != "hwb" {
		return 0, "", false
	}
	inner := s[nameEnd+1 : rp]
	css, ok := colorFunctionToRGB(name, inner)
	if !ok {
		return 0, "", false
	}
	return rp + 1, css, true
}

func colorFunctionToRGB(name, inner string) (string, bool) {
	list := inner
	alphaToken := ""
	hasAlpha := false
	if i := strings.IndexByte(inner, '/'); i >= 0 {
		list = inner[:i]
		alphaToken = inner[i+1:]
		hasAlpha = true
	}
	var toks []string
	if strings.ContainsRune(list, ',') {
		parts := strings.Split(list, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if !hasAlpha && len(parts) == 4 {
			alphaToken = parts[3]
			hasAlpha = true
			parts = parts[:3]
		}
		toks = parts
	} else {
		toks = strings.Fields(list)
	}
	if len(toks) != 3 {
		return "", false
	}
	h, ok := parseColorHue(toks[0])
	if !ok {
		return "", false
	}
	c1, ok := parseColorPercent(toks[1])
	if !ok {
		return "", false
	}
	c2, ok := parseColorPercent(toks[2])
	if !ok {
		return "", false
	}
	alpha := 1.0
	if hasAlpha {
		a, ok := parseColorAlpha(alphaToken)
		if !ok {
			return "", false
		}
		alpha = a
	}
	var r, g, b float64
	if name == "hwb" {
		r, g, b = hwbToChannels(h, c1, c2)
	} else {
		r, g, b = hslToChannels(h, c1, c2)
	}
	return emitRGB(r, g, b, alpha), true
}

func parseColorHue(tok string) (float64, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" || strings.EqualFold(tok, "none") {
		return 0, true
	}
	num := tok
	mult := 1.0
	switch {
	case strings.HasSuffix(strings.ToLower(tok), "deg"):
		num = tok[:len(tok)-3]
	case strings.HasSuffix(strings.ToLower(tok), "turn"):
		num = tok[:len(tok)-4]
		mult = 360
	case strings.HasSuffix(strings.ToLower(tok), "grad"):
		num = tok[:len(tok)-4]
		mult = 0.9
	case strings.HasSuffix(strings.ToLower(tok), "rad"):
		num = tok[:len(tok)-3]
		mult = 180 / math.Pi
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(num), 64)
	if err != nil {
		return 0, false
	}
	h := math.Mod(f*mult, 360)
	if h < 0 {
		h += 360
	}
	return h, true
}

func parseColorPercent(tok string) (float64, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" || strings.EqualFold(tok, "none") {
		return 0, true
	}
	if strings.HasSuffix(tok, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(tok[:len(tok)-1]), 64)
		if err != nil {
			return 0, false
		}
		return clampUnit(f / 100), true
	}
	f, err := strconv.ParseFloat(tok, 64)
	if err != nil {
		return 0, false
	}
	return clampUnit(f), true
}

func parseColorAlpha(tok string) (float64, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" || strings.EqualFold(tok, "none") {
		return 0, true
	}
	if strings.HasSuffix(tok, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(tok[:len(tok)-1]), 64)
		if err != nil {
			return 0, false
		}
		return clampUnit(f / 100), true
	}
	f, err := strconv.ParseFloat(tok, 64)
	if err != nil {
		return 0, false
	}
	return clampUnit(f), true
}

func clampUnit(x float64) float64 {
	if math.IsNaN(x) || x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

func hslToChannels(h, s, l float64) (float64, float64, float64) {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r1, g1, b1 float64
	switch int(h / 60) {
	case 0:
		r1, g1, b1 = c, x, 0
	case 1:
		r1, g1, b1 = x, c, 0
	case 2:
		r1, g1, b1 = 0, c, x
	case 3:
		r1, g1, b1 = 0, x, c
	case 4:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	return r1 + m, g1 + m, b1 + m
}

func hwbToChannels(h, w, b float64) (float64, float64, float64) {
	if w+b >= 1 {
		grey := w / (w + b)
		return grey, grey, grey
	}
	r1, g1, b1 := hslToChannels(h, 1, 0.5)
	k := 1 - w - b
	return r1*k + w, g1*k + w, b1*k + w
}

func roundColorChannel(x float64) uint8 {
	v := int(math.RoundToEven(float64(float32(x * 255))))
	if v < 0 {
		v = 0
	}
	if v > 255 {
		v = 255
	}
	return uint8(v)
}

func emitRGB(r, g, b, alpha float64) string {
	channels := strconv.Itoa(int(roundColorChannel(r))) + ", " + strconv.Itoa(int(roundColorChannel(g))) + ", " + strconv.Itoa(int(roundColorChannel(b)))
	a := roundColorChannel(alpha)
	if a == 255 {
		return "rgb(" + channels + ")"
	}
	return "rgba(" + channels + ", " + formatHexAlpha(a) + ")"
}

func normalizeNumbers(value string) string {
	out := make([]byte, 0, len(value))
	var quote byte
	escaped := false
	for i := 0; i < len(value); {
		ch := value[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			i++
			continue
		}
		if quote != 0 {
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			out = append(out, ch)
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			i++
			continue
		}
		if numberStart(value, i) && (i == 0 || !isIdentByte(value[i-1])) {
			end, normalized, ok := scanNumberLiteral(value, i)
			if ok {
				out = append(out, normalized...)
				i = end
				continue
			}
		}
		out = append(out, ch)
		i++
	}
	return string(out)
}

func numberStart(value string, i int) bool {
	c := value[i]
	if isDigitByte(c) {
		return true
	}
	if c == '.' {
		return i+1 < len(value) && isDigitByte(value[i+1])
	}
	if c == '+' || c == '-' {
		if i+1 < len(value) && isDigitByte(value[i+1]) {
			return true
		}
		return i+2 < len(value) && value[i+1] == '.' && isDigitByte(value[i+2])
	}
	return false
}

func scanNumberLiteral(value string, start int) (int, []byte, bool) {
	i := start
	if value[i] == '+' || value[i] == '-' {
		i++
	}
	for i < len(value) && isDigitByte(value[i]) {
		i++
	}
	if i < len(value) && value[i] == '.' {
		j := i + 1
		for j < len(value) && isDigitByte(value[j]) {
			j++
		}
		if j > i+1 {
			i = j
		}
	}
	if i >= len(value) {
		return i, []byte(normalizeMantissa(value[start:i])), true
	}
	if value[i] == 'e' || value[i] == 'E' {
		return start, nil, false
	}
	return i, []byte(normalizeMantissa(value[start:i])), true
}

func normalizeMantissa(mantissa string) string {
	negative := false
	digits := mantissa
	if digits[0] == '+' {
		digits = digits[1:]
	} else if digits[0] == '-' {
		negative = true
		digits = digits[1:]
	}
	intPart := digits
	fracPart := ""
	if dot := strings.IndexByte(digits, '.'); dot >= 0 {
		intPart = digits[:dot]
		fracPart = digits[dot+1:]
	}
	if intPart == "" {
		intPart = "0"
	}
	for len(intPart) > 1 && intPart[0] == '0' {
		intPart = intPart[1:]
	}
	for len(fracPart) > 0 && fracPart[len(fracPart)-1] == '0' {
		fracPart = fracPart[:len(fracPart)-1]
	}
	if intPart == "0" && fracPart == "" {
		return "0"
	}
	result := intPart
	if fracPart != "" {
		result += "." + fracPart
	}
	if negative {
		result = "-" + result
	}
	return result
}

func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }

func isIdentByte(c byte) bool {
	return isDigitByte(c) || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '-' || c >= 0x80
}

func normalizeFontFaceRuleText(raw string) string {
	out := raw
	for _, fn := range []string{"local(", "url("} {
		pos := 0
		for {
			rel := strings.Index(out[pos:], fn)
			if rel < 0 {
				break
			}
			start := pos + rel
			depth := 0
			end := start + len(fn) - 1
			for end < len(out) {
				if out[end] == '(' {
					depth++
				} else if out[end] == ')' {
					depth--
					if depth == 0 {
						break
					}
				}
				end++
			}
			if end >= len(out) || depth != 0 {
				break
			}
			inner := strings.TrimSpace(out[start+len(fn) : end])
			if inner == "" {
				pos = end + 1
				continue
			}
			if inner[0] != '"' && inner[0] != '\'' {
				inner = "\"" + inner + "\""
			} else {
				inner = canonicalizeCSSEscapes(inner)
			}
			out = out[:start+len(fn)] + inner + out[end:]
			pos = start + len(fn) + len(inner) + 1
		}
	}
	return out
}

func canonicalizeCSSEscapes(value string) string {
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' || i+1 >= len(value) {
			b.WriteByte(value[i])
			continue
		}
		if value[i+1] == '"' || value[i+1] == '\'' || value[i+1] == '\\' {
			b.WriteByte(value[i])
			b.WriteByte(value[i+1])
			i++
			continue
		}
		j := i + 1
		for j < len(value) && isHexDigit(value[j]) {
			j++
		}
		if j == i+1 {
			b.WriteByte(value[i])
			continue
		}
		b.WriteByte('\\')
		b.WriteString(strings.ToLower(value[i+1 : j]))
		for j < len(value) && (value[j] == ' ' || value[j] == '\t') {
			b.WriteByte(value[j])
			j++
		}
		i = j - 1
	}
	return b.String()
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func cssRuleStyleText(rule css.Rule) string {
	if rule.Media != nil {
		head := "@media"
		if rule.Media.Condition != "" {
			head += " " + rule.Media.Condition
		}
		if len(rule.Media.Rules) == 0 {
			return head + " { }"
		}
		parts := make([]string, len(rule.Media.Rules))
		for i, inner := range rule.Media.Rules {
			parts[i] = cssRuleStyleText(inner)
		}
		return head + " { " + strings.Join(parts, " ") + " }"
	}
	if rule.FontPalette != nil {
		return cssFontPaletteRuleText(*rule.FontPalette)
	}
	if rule.Raw != "" {
		return normalizeFontFaceRuleText(rule.Raw)
	}
	decls := cssRuleDeclarationText(rule.Declarations)
	if decls == "" {
		return cssRuleSelectorText(rule) + " { }"
	}
	return cssRuleSelectorText(rule) + " { " + decls + " }"
}

func cssFontFeatureValuesRuleText(rule css.FontFeatureValuesRule) string {
	family := cssFontFeatureFamilyText(rule)
	var blocks []string
	for _, block := range rule.Blocks {
		if len(block.Entries) == 0 {
			continue
		}
		var decls []string
		for _, entry := range block.Entries {
			nums := make([]string, len(entry.Values))
			for i, n := range entry.Values {
				nums[i] = strconv.Itoa(n)
			}
			decls = append(decls, serializeCSSIdent(entry.Name)+": "+strings.Join(nums, " ")+";")
		}
		blocks = append(blocks, "@"+block.Name+" { "+strings.Join(decls, " ")+" }")
	}
	head := "@font-feature-values"
	if family != "" {
		head += " " + family
	}
	if len(blocks) == 0 {
		return head + " { }"
	}
	return head + " { " + strings.Join(blocks, " ") + " }"
}

func cssFontFeatureFamilyText(rule css.FontFeatureValuesRule) string {
	if len(rule.Families) == 0 {
		return rule.Family
	}
	parts := make([]string, len(rule.Families))
	for i, family := range rule.Families {
		if family.Quoted {
			parts[i] = serializeCSSString(family.Text)
			continue
		}
		tokens := strings.Fields(family.Text)
		for j, token := range tokens {
			tokens[j] = serializeCSSIdent(token)
		}
		parts[i] = strings.Join(tokens, " ")
	}
	return strings.Join(parts, ", ")
}

func serializeCSSString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString("\\a ")
		case '\r':
			b.WriteString("\\d ")
		case '\f':
			b.WriteString("\\c ")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func serializeCSSIdent(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if r == 0 {
			b.WriteRune(0xFFFD)
			continue
		}
		if r >= 0x01 && r <= 0x1F || r == 0x7F {
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
			continue
		}
		if i == 0 && r >= '0' && r <= '9' {
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
			continue
		}
		if i == 1 && r >= '0' && r <= '9' && runes[0] == '-' {
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
			continue
		}
		if i == 0 && r == '-' && len(runes) == 1 {
			b.WriteString("\\-")
			continue
		}
		if r >= 0x80 || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('\\')
		b.WriteRune(r)
	}
	return b.String()
}

func cssFontPaletteRuleText(rule css.FontPaletteValuesRule) string {
	body := ""
	if rule.FontFamily != "" {
		body += "font-family: " + rule.FontFamily + "; "
	}
	if rule.BasePalette != "" {
		body += "base-palette: " + rule.BasePalette + "; "
	}
	if rule.OverrideColors != "" {
		body += "override-colors: " + rule.OverrideColors + "; "
	}
	if body == "" {
		return "@font-palette-values " + rule.Name + " { }"
	}
	return "@font-palette-values " + rule.Name + " { " + body + "}"
}

func normalizeSelectorFunctionWhitespace(selector string) string {
	buf := make([]byte, 0, len(selector))
	type paren struct {
		start int
		quote byte
	}
	stack := make([]paren, 0, 4)
	escaped := false
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if escaped {
			buf = append(buf, ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			buf = append(buf, ch)
			escaped = true
			continue
		}
		if len(stack) > 0 && stack[len(stack)-1].quote != 0 {
			buf = append(buf, ch)
			if ch == stack[len(stack)-1].quote {
				stack[len(stack)-1].quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			buf = append(buf, ch)
			if len(stack) > 0 {
				stack[len(stack)-1].quote = ch
			}
			continue
		}
		if ch == '(' {
			buf = append(buf, ch)
			stack = append(stack, paren{start: len(buf)})
			continue
		}
		if len(stack) > 0 && len(buf) == stack[len(stack)-1].start && (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f') {
			continue
		}
		if ch == ')' && len(stack) > 0 {
			frame := stack[len(stack)-1]
			for len(buf) > frame.start && (buf[len(buf)-1] == ' ' || buf[len(buf)-1] == '\t' || buf[len(buf)-1] == '\n' || buf[len(buf)-1] == '\r' || buf[len(buf)-1] == '\f') {
				buf = buf[:len(buf)-1]
			}
			stack = stack[:len(stack)-1]
		}
		buf = append(buf, ch)
	}
	return string(buf)
}

func hasASCIITokenFold(s, target string) bool {
	n := len(s)
	i := 0
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '\f') {
			i++
		}
		start := i
		for i < n && s[i] != ' ' && s[i] != '\t' && s[i] != '\n' && s[i] != '\r' && s[i] != '\f' {
			i++
		}
		if i > start && len(target) == i-start && strings.EqualFold(s[start:i], target) {
			return true
		}
	}
	return false
}
