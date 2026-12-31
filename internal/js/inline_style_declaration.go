package js

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

type inlineStyleDeclaration struct {
	runtime *Runtime
	node    *dom.Node
}

func (s *inlineStyleDeclaration) Get(key string) goja.Value {
	if s == nil || s.runtime == nil || s.runtime.vm == nil || s.node == nil {
		return nil
	}
	if isJSIntrinsicKey(key) {
		return nil
	}
	switch key {
	case "cssText":
		return s.runtime.vm.ToValue(specifiedInlineStyleText(inlineStyleAttributeValue(s.node)))
	case "length":
		return s.runtime.vm.ToValue(len(inlineStylePropertyNames(s.node)))
	case "parentRule":
		return goja.Null()
	case "item":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			i, err := strconv.Atoi(s.runtime.jsToString(call.Arguments[0]))
			names := inlineStylePropertyNames(s.node)
			if err != nil || i < 0 || i >= len(names) {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue(names[i])
		})
	case "getPropertyValue":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			name := normalizeInlineProperty(s.runtime.jsToString(call.Arguments[0]))
			if value, ok := inlineShorthandValue(s.node, name); ok {
				return s.runtime.vm.ToValue(value)
			}
			if value, ok := derivedBorderValue(s.node, name); ok {
				return s.runtime.vm.ToValue(value)
			}
			if value, ok := derivedFlexValue(s.node, name); ok {
				return s.runtime.vm.ToValue(value)
			}
			if value, ok := derivedRadiusValue(s.node, name); ok {
				return s.runtime.vm.ToValue(value)
			}
			if value, ok := inlineBackgroundLonghandFromShorthand(s.node, name); ok {
				return s.runtime.vm.ToValue(value)
			}
			if value, ok := inlineSystemFontLonghandValue(s.node, name); ok {
				return s.runtime.vm.ToValue(value)
			}
			if value := inlineProperty(s.node, name).value; value != "" {
				return s.runtime.vm.ToValue(specifiedColorReadback(value))
			}
			if name == "font-variation-settings" {
				return s.runtime.vm.ToValue(s.runtime.specifiedFontVariationFor(s.node))
			}
			return s.runtime.vm.ToValue("")
		})
	case "getPropertyPriority":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue(inlineProperty(s.node, s.runtime.jsToString(call.Arguments[0])).priority)
		})
	case "setProperty":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 2 {
				return goja.Undefined()
			}
			priority := ""
			if len(call.Arguments) > 2 {
				priority = s.runtime.jsToString(call.Arguments[2])
			}
			s.setProperty(s.runtime.jsToString(call.Arguments[0]), s.runtime.jsToString(call.Arguments[1]), priority)
			return goja.Undefined()
		})
	case "removeProperty":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			name := normalizeInlineProperty(s.runtime.jsToString(call.Arguments[0]))
			previous := inlineProperty(s.node, name).value
			s.replaceProperty(name, "", "", true)
			return s.runtime.vm.ToValue(specifiedColorReadback(previous))
		})
	}
	if i, err := strconv.Atoi(key); err == nil {
		names := inlineStylePropertyNames(s.node)
		if i >= 0 && i < len(names) {
			return s.runtime.vm.ToValue(names[i])
		}
		return nil
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return nil
	}
	if value, ok := inlineShorthandValue(s.node, name); ok {
		return s.runtime.vm.ToValue(value)
	}
	if value, ok := derivedBorderValue(s.node, name); ok {
		return s.runtime.vm.ToValue(value)
	}
	if value, ok := derivedFlexValue(s.node, name); ok {
		return s.runtime.vm.ToValue(value)
	}
	if value, ok := derivedRadiusValue(s.node, name); ok {
		return s.runtime.vm.ToValue(value)
	}
	if value, ok := inlineBackgroundLonghandFromShorthand(s.node, name); ok {
		return s.runtime.vm.ToValue(value)
	}
	if value, ok := inlineSystemFontLonghandValue(s.node, name); ok {
		return s.runtime.vm.ToValue(value)
	}
	if value := inlineProperty(s.node, name).value; value != "" {
		return s.runtime.vm.ToValue(specifiedColorReadback(value))
	}
	if name == "font-variation-settings" {
		return s.runtime.vm.ToValue(s.runtime.specifiedFontVariationFor(s.node))
	}
	if css.SupportsProperty(name) || isCSSDescriptorName(name) {
		return s.runtime.vm.ToValue("")
	}
	return nil
}

func (s *inlineStyleDeclaration) Set(key string, value goja.Value) bool {
	if s == nil || s.runtime == nil || s.node == nil || value == nil {
		return false
	}
	text := s.runtime.jsToString(value)
	if key == "cssText" {
		s.runtime.setInlineStyleText(s.node, text)
		return true
	}
	if key == "length" || key == "item" || key == "getPropertyValue" || key == "getPropertyPriority" || key == "setProperty" || key == "removeProperty" || key == "parentRule" {
		return false
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return false
	}
	if name == "list-style" && text != "" && !s.runtime.acceptsCSSOMDeclaration(name, text) {
		return true
	}
	text = s.quirksLengthValue(name, text)
	if !preserveWholeShorthandValue(text) {
		if longhands, values, ok := expandInlineShorthand(name, text); ok {
			s.setProperty(name, "", "")
			for i, longhand := range longhands {
				s.setProperty(longhand, values[i], "")
			}
			return true
		}
	}
	s.setProperty(name, text, "")
	return true
}

func (s *inlineStyleDeclaration) Has(key string) bool {
	switch key {
	case "cssText", "length", "item", "getPropertyValue", "getPropertyPriority", "setProperty", "removeProperty", "parentRule":
		return true
	}
	if i, err := strconv.Atoi(key); err == nil {
		return i >= 0 && i < len(inlineStylePropertyNames(s.node))
	}
	return idlCSSPropertyName(key) != ""
}

func (s *inlineStyleDeclaration) Delete(key string) bool {
	if key == "cssText" || key == "length" {
		return false
	}
	if i, err := strconv.Atoi(key); err == nil {
		names := inlineStylePropertyNames(s.node)
		if i >= 0 && i < len(names) {
			s.replaceProperty(names[i], "", "", true)
		}
		return true
	}
	name := idlCSSPropertyName(key)
	if name != "" {
		s.replaceProperty(name, "", "", true)
	}
	return true
}

func (s *inlineStyleDeclaration) Keys() []string {
	decls := inlineStylePropertyNames(s.node)
	keys := make([]string, len(decls))
	for i := range decls {
		keys[i] = strconv.Itoa(i)
	}
	return keys
}

func (s *inlineStyleDeclaration) setProperty(name, value, priority string) {
	name = normalizeInlineProperty(name)
	priority = strings.ToLower(strings.TrimSpace(priority))
	if name == "" || priority != "" && priority != "important" {
		return
	}
	value = strings.TrimSpace(value)
	if i := strings.LastIndex(value, "!"); i >= 0 && strings.EqualFold(strings.TrimSpace(value[i:]), "!important") {
		value = strings.TrimSpace(value[:i])
		priority = "important"
	}
	if value != "" {
		value = s.quirksLengthValue(name, value)
		canonical, ok := s.runtime.canonicalCSSOMDeclaration(name, value)
		if !ok {
			return
		}
		value = canonical
	}
	for _, shorthand := range borderShorthandsForClear(name) {
		s.replaceProperty(shorthand, "", "", true)
	}
	if name == "flex-flow" && value == "" {
		s.replaceProperty("flex-direction", "", "", true)
		s.replaceProperty("flex-wrap", "", "", true)
	}
	if name == "background-clip" {
		if background := inlineProperty(s.node, "background").value; background != "" {
			if merged, ok := rewriteBackgroundClip(background, value); ok {
				s.replaceProperty("background-clip", "", "", true)
				s.replaceProperty("background", merged, priority, merged == "")
				return
			}
		}
	}
	if name == "font" && value != "" {
		for _, longhand := range fontLonghandProperties {
			s.replaceProperty(longhand, "", "", true)
		}
		s.replaceProperty("font-variant", "", "", true)
		s.replaceProperty("font-width", "", "", true)
	}
	if !preserveWholeShorthandValue(value) {
		if longhands, values, ok := expandInlineShorthand(name, value); ok {
			s.replaceProperty(name, "", "", true)
			for i, longhand := range longhands {
				s.replaceProperty(longhand, values[i], priority, values[i] == "")
			}
			return
		}
	}
	if longhands, ok := inlineShorthandLonghands[name]; ok && value != "" {
		for _, longhand := range longhands {
			s.replaceProperty(longhand, "", "", true)
			if side, _, _, ok := borderSidePartIndex(longhand); ok {
				s.replaceProperty("border-"+side, "", "", true)
			}
		}
		if name == "border-color" {
			if tokens, ok := borderGroupTokens(value); ok {
				for i, token := range tokens {
					if canonical, ok := s.runtime.canonicalCSSOMDeclaration("border-top-color", token); ok {
						tokens[i] = canonical
					}
				}
				s.replaceProperty(name, collapseInlineBox(tokens), priority, false)
				return
			}
		}
	}
	if _, part, index, ok := borderSidePartIndex(name); ok && value == "" {
		group := "border-" + part
		groupDecl := inlineProperty(s.node, group)
		if groupDecl.value != "" {
			if values, ok := borderGroupTokens(groupDecl.value); ok {
				s.replaceProperty(group, "", "", true)
				for i, longhand := range inlineShorthandLonghands[group] {
					if i != index {
						s.replaceProperty(longhand, values[i], groupDecl.priority, false)
					}
				}
				return
			}
		}
	}
	if _, part, index, ok := borderSidePartIndex(name); ok && value != "" {
		group := "border-" + part
		if groupValue := inlineProperty(s.node, group).value; groupValue != "" {
			if updated, ok := updateBorderGroupValue(groupValue, index, value); ok {
				s.replaceProperty(group, updated, priority, false)
				return
			}
		}
	}
	if corner, ok := radiusCornerIndex(name); ok {
		if shorthand := inlineProperty(s.node, "border-radius").value; shorthand != "" {
			if updated, ok := updateRadiusCorner(shorthand, corner, value); ok {
				s.replaceProperty(name, "", "", true)
				s.replaceProperty("border-radius", updated, priority, false)
				return
			}
		}
	}
	s.replaceProperty(name, value, priority, value == "")
}

func (s *inlineStyleDeclaration) quirksLengthValue(name, value string) string {
	if s == nil || s.runtime == nil || s.runtime.domDoc == nil || !s.runtime.domDoc.QuirksMode {
		return value
	}
	if !quirksUnitlessLengthProperty(name) {
		return value
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || trimmed == "0" {
		return value
	}
	fields := strings.Fields(trimmed)
	if len(fields) > 1 {
		converted := make([]string, len(fields))
		changed := false
		for i, field := range fields {
			converted[i] = field
			if _, unit, ok := cssNumberUnit(field); ok && unit == "" {
				converted[i] = field + "px"
				changed = true
			}
		}
		if changed {
			return strings.Join(converted, " ")
		}
		return value
	}
	if _, unit, ok := cssNumberUnit(trimmed); ok && unit == "" {
		return trimmed + "px"
	}
	return value
}

func quirksUnitlessLengthProperty(name string) bool {
	switch name {
	case "padding", "padding-top", "padding-right", "padding-bottom", "padding-left",
		"margin", "margin-top", "margin-right", "margin-bottom", "margin-left",
		"width", "height", "min-width", "min-height", "max-width", "max-height",
		"top", "right", "bottom", "left",
		"border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		return true
	}
	return false
}

func cssNumberUnit(value string) (float64, string, bool) {
	n, err := strconv.ParseFloat(value, 64)
	if err == nil {
		return n, "", true
	}
	for _, unit := range []string{"px", "em", "rem", "%"} {
		if strings.HasSuffix(strings.ToLower(value), unit) {
			if n, err := strconv.ParseFloat(value[:len(value)-len(unit)], 64); err == nil {
				return n, unit, true
			}
		}
	}
	return 0, "", false
}

func (s *inlineStyleDeclaration) replaceProperty(name, value, priority string, remove bool) {
	decls := parseInlineStyle(inlineStyleAttributeValue(s.node))
	updated := make([]inlineDeclaration, 0, len(decls)+1)
	inserted := false
	for _, decl := range decls {
		if sameInlineProperty(decl.name, name) {
			if !remove && !inserted {
				updated = append(updated, inlineDeclaration{name: name, value: value, priority: priority})
				inserted = true
			}
			continue
		}
		updated = append(updated, decl)
	}
	if !remove && !inserted {
		updated = append(updated, inlineDeclaration{name: name, value: value, priority: priority})
	}
	parts := make([]string, 0, len(updated))
	for _, decl := range updated {
		part := decl.name + ": " + decl.value
		if decl.priority != "" {
			part += " !important"
		}
		parts = append(parts, part)
	}
	s.runtime.setInlineStyleText(s.node, strings.Join(parts, "; ")+";")
}

func parseInlineStyle(text string) []inlineDeclaration {
	var decls []inlineDeclaration
	for _, part := range splitInlineDeclarations(text) {
		colon := topLevelColon(part)
		if colon < 0 {
			continue
		}
		name := normalizeInlineProperty(strings.TrimSpace(part[:colon]))
		value := strings.TrimSpace(part[colon+1:])
		if name == "" || value == "" {
			continue
		}
		priority := ""
		if i := strings.LastIndex(value, "!"); i >= 0 && strings.EqualFold(strings.TrimSpace(value[i:]), "!important") {
			value = strings.TrimSpace(value[:i])
			priority = "important"
		}
		if !validInlineStyleValue(name, value) {
			continue
		}
		decls = append(decls, inlineDeclaration{name: name, value: value, priority: priority})
	}
	return decls
}

func isInlineSystemColor(value string) bool {
	switch value {
	case "activetext", "buttonborder", "buttonface", "buttontext", "canvas", "canvastext",
		"field", "fieldtext", "graytext", "highlight", "highlighttext", "linktext",
		"mark", "marktext", "visitedtext", "selecteditem", "selecteditemtext",
		"accentcolor", "accentcolortext":
		return true
	}
	return false
}

func validInlineStyleValue(name, value string) bool {
	if value == "" || strings.HasPrefix(value, ":") {
		return false
	}
	if strings.HasPrefix(name, "--") {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "inherit", "initial", "unset", "revert", "revert-layer", "currentcolor":
		return true
	}
	lowerValue := strings.ToLower(value)
	if strings.Contains(lowerValue, "var(") || strings.Contains(lowerValue, "env(") {
		return true
	}
	if name == "color" || (strings.HasSuffix(name, "-color") && name != "border-color") {
		lowerValue := strings.ToLower(strings.TrimSpace(value))
		if isInlineSystemColor(lowerValue) {
			return true
		}
		if strings.HasPrefix(lowerValue, "alpha(") || strings.HasPrefix(lowerValue, "color-layers(") || strings.HasPrefix(lowerValue, "color-mix(") || strings.HasPrefix(lowerValue, "color(") || strings.Contains(lowerValue, "contrast-color(") || (strings.Contains(lowerValue, "from ") && strings.HasSuffix(lowerValue, ")")) {
			return true
		}
		_, ok := css.ParseColor(value)
		return ok
	}
	if _, handled, ok := css.ValidateDeclaration(name, value); handled {
		return ok
	}
	switch name {
	case "font-weight":
		_, ok := css.FontWeightValue(value, false, false)
		return ok
	case "font-stretch", "font-width":
		_, ok := css.FontStretchValue(value, false, false)
		return ok
	case "font-style":
		_, ok := css.FontStyleValue(value, false, false)
		return ok
	case "font-family":
		_, ok := css.FontFamilyList(value)
		return ok
	}
	return true
}

func specifiedInlineStyleText(text string) string {
	decls := parseInlineStyle(text)
	parts := make([]string, 0, len(decls))
	for _, decl := range decls {
		part := decl.name + ": " + specifiedColorReadback(decl.value)
		if decl.priority != "" {
			part += " !important"
		}
		parts = append(parts, part+";")
	}
	return strings.Join(parts, " ")
}

func serializeInlineStyle(text string) string {
	decls := parseInlineStyle(text)
	parts := make([]string, 0, len(decls))
	for _, decl := range decls {
		part := decl.name + ": " + decl.value
		if decl.priority != "" {
			part += " !important"
		}
		parts = append(parts, part+";")
	}
	return strings.Join(parts, " ")
}

func splitInlineDeclarations(text string) []string {
	parts := make([]string, 0, 4)
	start, depth := 0, 0
	var quote rune
	for i, r := range text {
		if quote != 0 {
			if r == quote && (i == 0 || text[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				parts = append(parts, text[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, text[start:])
}

func topLevelColon(text string) int {
	depth := 0
	var quote rune
	for i, r := range text {
		if quote != 0 {
			if r == quote && (i == 0 || text[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func specifiedColorReadback(value string) string {
	lower := strings.ToLower(value)
	if !strings.Contains(lower, "color-mix(") && !strings.Contains(lower, "from ") {
		return value
	}
	if strings.Contains(lower, "var(") || strings.Contains(lower, "currentcolor") || strings.Contains(lower, "env(") {
		return value
	}
	if s, ok := css.SpecifiedColorComponent(value); ok {
		return s
	}
	return value
}

func inlineProperty(node *dom.Node, name string) inlineDeclaration {
	name = normalizeInlineProperty(name)
	decls := parseInlineStyle(inlineStyleAttributeValue(node))
	for i := len(decls) - 1; i >= 0; i-- {
		if sameInlineProperty(decls[i].name, name) {
			return decls[i]
		}
	}
	return inlineDeclaration{name: name}
}

func normalizeInlineProperty(name string) string {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "--") {
		return name
	}
	lower := strings.ToLower(name)
	if lower == "font-stretch" {
		return "font-width"
	}
	if lower == "-webkit-border-radius" {
		return "border-radius"
	}
	if lower == "-webkit-filter" || lower == "webkit-filter" {
		return "filter"
	}
	if lower == "-webkit-perspective" || lower == "webkit-perspective" {
		return "-webkit-perspective"
	}
	for _, corner := range []string{"top-left", "top-right", "bottom-right", "bottom-left"} {
		if lower == "-webkit-border-"+corner+"-radius" {
			return "border-" + corner + "-radius"
		}
	}
	if alias, ok := webkitLegacyNameAliases[lower]; ok {
		return alias
	}
	if strings.HasPrefix(lower, "webkit-") {
		if alias, ok := webkitLegacyNameAliases[lower]; ok {
			return alias
		}
		if alias, ok := webkitLegacyNameAliases["-"+lower]; ok {
			return alias
		}
		return "-" + lower
	}
	return lower
}

var webkitLegacyNameAliases = map[string]string{
	"-webkit-align-content":              "align-content",
	"-webkit-align-items":                "align-items",
	"-webkit-align-self":                 "align-self",
	"-webkit-flex":                       "flex",
	"-webkit-flex-basis":                 "flex-basis",
	"-webkit-flex-direction":             "flex-direction",
	"-webkit-flex-flow":                  "flex-flow",
	"-webkit-flex-grow":                  "flex-grow",
	"-webkit-flex-shrink":                "flex-shrink",
	"-webkit-flex-wrap":                  "flex-wrap",
	"-webkit-justify-content":            "justify-content",
	"-webkit-order":                      "order",
	"-webkit-backface-visibility":        "backface-visibility",
	"-webkit-perspective":                "perspective",
	"-webkit-perspective-origin":         "perspective-origin",
	"-webkit-transform":                  "transform",
	"-webkit-transform-origin":           "transform-origin",
	"-webkit-transform-style":            "transform-style",
	"-webkit-border-radius":              "border-radius",
	"-webkit-border-top-left-radius":     "border-top-left-radius",
	"-webkit-border-top-right-radius":    "border-top-right-radius",
	"-webkit-border-bottom-right-radius": "border-bottom-right-radius",
	"-webkit-border-bottom-left-radius":  "border-bottom-left-radius",
	"-webkit-animation":                  "animation",
	"-webkit-animation-name":             "animation-name",
	"-webkit-animation-duration":         "animation-duration",
	"-webkit-animation-timing-function":  "animation-timing-function",
	"-webkit-animation-delay":            "animation-delay",
	"-webkit-animation-iteration-count":  "animation-iteration-count",
	"-webkit-animation-direction":        "animation-direction",
	"-webkit-animation-fill-mode":        "animation-fill-mode",
	"-webkit-animation-play-state":       "animation-play-state",
	"-webkit-transition":                 "transition",
	"-webkit-transition-property":        "transition-property",
	"-webkit-transition-duration":        "transition-duration",
	"-webkit-transition-timing-function": "transition-timing-function",
	"-webkit-transition-delay":           "transition-delay",
}

func sameInlineProperty(a, b string) bool {
	if strings.HasPrefix(a, "--") || strings.HasPrefix(b, "--") {
		return a == b
	}
	return strings.EqualFold(a, b)
}

func isJSIntrinsicKey(key string) bool {
	switch key {
	case "constructor", "hasOwnProperty", "isPrototypeOf", "propertyIsEnumerable",
		"toLocaleString", "toString", "valueOf", "__defineGetter__", "__defineSetter__",
		"__lookupGetter__", "__lookupSetter__", "__proto__":
		return true
	}
	return false
}

func idlCSSPropertyName(key string) string {
	if key == "cssFloat" {
		return "float"
	}
	return cssNameFromJS(key)
}

func cssNameFromJS(name string) string {
	if name == "" {
		return ""
	}
	if strings.HasPrefix(name, "--") || strings.ContainsRune(name, '-') {
		return normalizeInlineProperty(name)
	}
	var b strings.Builder
	for _, r := range name {
		if unicode.IsUpper(r) {
			b.WriteByte('-')
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return normalizeInlineProperty(b.String())
}

func isCSSDescriptorName(name string) bool {
	switch name {
	case "src", "unicode-range", "font-display":
		return true
	}
	return false
}
