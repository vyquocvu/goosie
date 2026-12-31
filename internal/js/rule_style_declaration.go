package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
)

type ruleStyleDeclaration struct {
	runtime     *Runtime
	ruleWrapper *goja.Object
}

func (s *ruleStyleDeclaration) declarations() []css.Declaration {
	if s == nil || s.runtime == nil {
		return nil
	}
	info, ok := s.runtime.cssRuleWrappers[s.ruleWrapper]
	if !ok {
		return nil
	}
	rule, ok := info.rule()
	if !ok {
		return nil
	}
	return rule.Declarations
}

func (s *ruleStyleDeclaration) store(decls []css.Declaration) {
	if s == nil || s.runtime == nil {
		return
	}
	info, ok := s.runtime.cssRuleWrappers[s.ruleWrapper]
	if !ok {
		return
	}
	rule, ok := info.rule()
	if !ok {
		return
	}
	replacement := cssRuleSelectorText(rule) + " { " + cssRuleDeclarationText(decls) + " }"
	text, ok := mutateCSSOMRuleTextAtPath(info.view.effective, info.rulePath(), replacement, false)
	if !ok {
		return
	}
	s.runtime.admitCSSOMText(text)
	info.view.effective = text
	if target := info.rulePtr(); target != nil {
		target.Declarations = decls
	}
	s.runtime.notifyCSSOMChange(info.view)
}

func ruleDeclarationListFromText(text string) []css.Declaration {
	parsed := css.Parse("s{" + text + "}")
	if len(parsed.Rules) == 0 {
		return nil
	}
	return parsed.Rules[0].Declarations
}

func ruleStyleArgumentText(value goja.Value) string {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return ""
	}
	return value.String()
}

func (s *ruleStyleDeclaration) mutateSet(rawName, value, priority string) {
	name := cssNameFromJS(rawName)
	if name == "" {
		return
	}
	value = strings.TrimSpace(value)
	important := strings.EqualFold(strings.TrimSpace(priority), "important")
	if i := strings.LastIndex(value, "!"); i >= 0 && strings.EqualFold(strings.TrimSpace(value[i:]), "!important") {
		value = strings.TrimSpace(value[:i])
		important = true
	}
	if value == "" {
		s.mutateRemove(name)
		return
	}
	if s.isFontFaceRule() {
		switch name {
		case "font-weight":
			canonical, ok := css.FontWeightDescriptorValue(value)
			if !ok {
				return
			}
			value = canonical
		case "font-width", "font-stretch":
			canonical, ok := css.FontStretchValue(value, true, true)
			if !ok {
				return
			}
			name = "font-width"
			value = canonical
		case "font-style":
			canonical, ok := css.FontStyleValue(value, true, true)
			if !ok {
				return
			}
			value = canonical
		}
	}
	if !s.isFontFaceRule() {
		canonical, ok := s.runtime.canonicalCSSOMDeclaration(name, value)
		if !ok {
			return
		}
		value = canonical
	}
	decls := s.declarations()
	out := make([]css.Declaration, 0, len(decls)+1)
	replaced := false
	for _, declaration := range decls {
		if sameInlineProperty(declaration.Property, name) {
			if !replaced {
				out = append(out, css.Declaration{Property: name, Value: value, Important: important})
				replaced = true
			}
			continue
		}
		out = append(out, declaration)
	}
	if !replaced {
		out = append(out, css.Declaration{Property: name, Value: value, Important: important})
	}
	s.store(out)
}

func isFontFaceDescriptorName(key string) bool {
	switch cssNameFromJS(key) {
	case "src", "font-family", "font-style", "font-weight", "font-stretch", "font-width", "font-size", "size-adjust", "unicode-range", "font-feature-settings", "font-variation-settings", "font-named-instance", "font-display", "font-language-override", "ascent-override", "descent-override", "line-gap-override", "superscript-position-override", "subscript-position-override", "superscript-size-override", "subscript-size-override":
		return true
	}
	return false
}

func (s *ruleStyleDeclaration) isFontFaceRule() bool {
	if s == nil || s.runtime == nil || s.ruleWrapper == nil {
		return false
	}
	info, ok := s.runtime.cssRuleWrappers[s.ruleWrapper]
	if !ok {
		return false
	}
	rule, ok := info.rule()
	return ok && isFontFaceCSSRule(rule)
}

func (s *ruleStyleDeclaration) mutateRemove(rawName string) string {
	name := cssNameFromJS(rawName)
	if name == "" {
		return ""
	}
	decls := s.declarations()
	previous := ""
	out := make([]css.Declaration, 0, len(decls))
	removed := false
	for _, declaration := range decls {
		if sameInlineProperty(declaration.Property, name) {
			previous = serializeDeclarationValue(declaration.Property, declaration.Value)
			removed = true
			continue
		}
		out = append(out, declaration)
	}
	if removed {
		s.store(out)
	}
	return previous
}

func ruleDeclarationValue(decls []css.Declaration, name string) (css.Declaration, bool) {
	name = normalizeInlineProperty(name)
	for i := len(decls) - 1; i >= 0; i-- {
		if sameInlineProperty(decls[i].Property, name) {
			return decls[i], true
		}
	}
	return css.Declaration{}, false
}

func (s *ruleStyleDeclaration) Get(key string) goja.Value {
	if s == nil || s.runtime == nil || s.runtime.vm == nil {
		return nil
	}
	decls := s.declarations()
	switch key {
	case "cssText":
		return s.runtime.vm.ToValue(cssRuleDeclarationText(decls))
	case "length":
		return s.runtime.vm.ToValue(len(decls))
	case "parentRule":
		if s.ruleWrapper != nil {
			return s.ruleWrapper
		}
		return goja.Null()
	case "item":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			i, err := strconv.Atoi(call.Arguments[0].String())
			if err != nil || i < 0 || i >= len(decls) {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue(decls[i].Property)
		})
	case "getPropertyValue":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			decl, ok := ruleDeclarationValue(decls, call.Arguments[0].String())
			if !ok {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue(serializeDeclarationValue(decl.Property, decl.Value))
		})
	case "getPropertyPriority":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			decl, ok := ruleDeclarationValue(decls, call.Arguments[0].String())
			if !ok || !decl.Important {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue("important")
		})
	case "setProperty":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 2 {
				return goja.Undefined()
			}
			priority := ""
			if len(call.Arguments) > 2 {
				priority = ruleStyleArgumentText(call.Arguments[2])
			}
			s.mutateSet(ruleStyleArgumentText(call.Arguments[0]), ruleStyleArgumentText(call.Arguments[1]), priority)
			return goja.Undefined()
		})
	case "removeProperty":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue(s.mutateRemove(ruleStyleArgumentText(call.Arguments[0])))
		})
	}
	if i, err := strconv.Atoi(key); err == nil {
		if i >= 0 && i < len(decls) {
			return s.runtime.vm.ToValue(decls[i].Property)
		}
		return nil
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return nil
	}
	decl, ok := ruleDeclarationValue(decls, name)
	if !ok {
		if s.isFontFaceRule() && isFontFaceDescriptorName(key) {
			return s.runtime.vm.ToValue("")
		}
		if css.SupportsProperty(name) {
			return s.runtime.vm.ToValue("")
		}
		return nil
	}
	return s.runtime.vm.ToValue(serializeDeclarationValue(decl.Property, decl.Value))
}

func (s *ruleStyleDeclaration) Set(key string, value goja.Value) bool {
	if s == nil || s.runtime == nil || value == nil {
		return false
	}
	switch key {
	case "length", "item", "getPropertyValue", "getPropertyPriority", "setProperty", "removeProperty", "parentRule":
		return false
	}
	text := value.String()
	if key == "cssText" {
		s.store(ruleDeclarationListFromText(text))
		return true
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return false
	}
	s.mutateSet(name, text, "")
	return true
}

func (s *ruleStyleDeclaration) Has(key string) bool {
	switch key {
	case "cssText", "length", "item", "getPropertyValue", "getPropertyPriority", "setProperty", "removeProperty", "parentRule":
		return true
	}
	if i, err := strconv.Atoi(key); err == nil {
		return i >= 0 && i < len(s.declarations())
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return false
	}
	if s.isFontFaceRule() && isFontFaceDescriptorName(key) {
		return true
	}
	_, ok := ruleDeclarationValue(s.declarations(), name)
	return ok
}

func (s *ruleStyleDeclaration) Delete(key string) bool {
	if key == "cssText" || key == "length" {
		return false
	}
	if i, err := strconv.Atoi(key); err == nil {
		decls := s.declarations()
		if i < 0 || i >= len(decls) {
			return false
		}
		out := make([]css.Declaration, 0, len(decls)-1)
		out = append(out, decls[:i]...)
		out = append(out, decls[i+1:]...)
		s.store(out)
		return true
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return false
	}
	before := len(s.declarations())
	s.mutateRemove(name)
	return len(s.declarations()) < before
}

func (s *ruleStyleDeclaration) Keys() []string {
	decls := s.declarations()
	keys := make([]string, len(decls))
	for i := range decls {
		keys[i] = strconv.Itoa(i)
	}
	return keys
}
