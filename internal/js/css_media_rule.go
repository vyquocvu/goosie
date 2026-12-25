package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
)

func (r *Runtime) setupCSSMediaRuleProto() {
	r.cssGroupingRuleProto = r.vm.NewObject()
	_ = r.cssGroupingRuleProto.SetPrototype(r.cssRuleProto)
	r.cssMediaRuleProto = r.vm.NewObject()
	_ = r.cssMediaRuleProto.SetPrototype(r.cssGroupingRuleProto)
	_ = r.cssGroupingRuleProto.DefineAccessorProperty("cssRules", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		r.requireCSSRuleInfo(call.This)
		return r.mediaRuleList(call.This.(*goja.Object))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.cssGroupingRuleProto.Set("insertRule", r.cssomMethod("insertRule", true, func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'insertRule' on 'CSSGroupingRule': 1 argument required, but only 0 present."))
		}
		source := r.cssomRuleArgument(call.Argument(0))
		index := uint32(0)
		if len(call.Arguments) >= 2 {
			index = r.cssomUnsignedLong(call.Argument(1))
		}
		r.insertMediaRule(call.This.(*goja.Object), source, index)
		return r.vm.ToValue(index)
	}))
	_ = r.cssGroupingRuleProto.Set("deleteRule", r.cssomMethod("deleteRule", true, func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'deleteRule' on 'CSSGroupingRule': 1 argument required, but only 0 present."))
		}
		r.deleteMediaRule(call.This.(*goja.Object), r.cssomUnsignedLong(call.Argument(0)))
		return goja.Undefined()
	}))
	_ = r.cssMediaRuleProto.DefineAccessorProperty("conditionText", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		if rule, ok := info.rule(); ok && rule.Media != nil {
			return r.vm.ToValue(rule.Media.Condition)
		}
		return r.vm.ToValue("")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.cssMediaRuleProto.DefineAccessorProperty("media", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		info := r.requireCSSRuleInfo(call.This)
		return r.mediaRuleMediaList(call.This.(*goja.Object), info)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	r.defineInterfaceToStringTag("CSSGroupingRule", r.cssGroupingRuleProto)
	r.defineInterfaceToStringTag("CSSMediaRule", r.cssMediaRuleProto)
	r.defineConstructor("CSSGroupingRule", r.cssGroupingRuleProto)
	r.defineConstructor("CSSMediaRule", r.cssMediaRuleProto)
}

func (r *Runtime) mediaRuleMediaList(mediaObj *goja.Object, info cssRuleInfo) goja.Value {
	if r.cssMediaRuleLists == nil {
		r.cssMediaRuleLists = make(map[*goja.Object]goja.Value)
	}
	if list, ok := r.cssMediaRuleLists[mediaObj]; ok {
		return list
	}
	list := r.newMediaList(nil)
	if obj, ok := list.(*goja.Object); ok {
		if state := r.mediaStateOf(obj); state != nil {
			if rule, rok := info.rule(); rok && rule.Media != nil {
				state.setMediaText(rule.Media.Condition)
			}
		}
	}
	r.cssMediaRuleLists[mediaObj] = list
	return list
}

func (r *Runtime) mediaInnerRuleObjects(mediaObj *goja.Object) []*goja.Object {
	if cached, ok := r.cssMediaInnerRules[mediaObj]; ok {
		return cached
	}
	info, ok := r.cssRuleWrappers[mediaObj]
	if !ok || info.view == nil {
		return nil
	}
	rule, ok := info.rule()
	if !ok || rule.Media == nil {
		return nil
	}
	parentPath := info.rulePath()
	objects := make([]*goja.Object, len(rule.Media.Rules))
	for i := range rule.Media.Rules {
		path := append(append([]int(nil), parentPath...), i)
		objects[i] = r.wrapCSSRuleAtPath(info.view, path)
	}
	if r.cssMediaInnerRules == nil {
		r.cssMediaInnerRules = make(map[*goja.Object][]*goja.Object)
	}
	r.cssMediaInnerRules[mediaObj] = objects
	return objects
}

func (r *Runtime) mediaRuleList(mediaObj *goja.Object) goja.Value {
	if r.cssMediaInnerLists == nil {
		r.cssMediaInnerLists = make(map[*goja.Object]goja.Value)
	}
	if list, ok := r.cssMediaInnerLists[mediaObj]; ok {
		return list
	}
	list := r.newCSSRuleListItems(func() []*goja.Object {
		return r.mediaInnerRuleObjects(mediaObj)
	})
	r.cssMediaInnerLists[mediaObj] = list
	return list
}

func (r *Runtime) insertMediaRule(mediaObj *goja.Object, source string, index uint32) {
	info := r.requireCSSRuleInfo(mediaObj)
	rule, ok := info.rule()
	if !ok || rule.Media == nil || info.view == nil {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	if uint64(index) > uint64(len(rule.Media.Rules)) {
		panic(r.domError("IndexSizeError", "Failed to execute 'insertRule' on 'CSSGroupingRule': The index provided ("+strconv.FormatUint(uint64(index), 10)+") is larger than the maximum index ("+strconv.Itoa(len(rule.Media.Rules))+")."))
	}
	if len(cssRulesForCSSOM(source)) != 1 {
		panic(r.domError("SyntaxError", "Failed to execute 'insertRule' on 'CSSGroupingRule': Failed to parse the rule '"+source+"'."))
	}
	for _, selector := range css.Parse(source).Rules {
		for _, sel := range selector.SelectorStrs {
			if strings.HasPrefix(strings.TrimSpace(sel), "@") {
				continue
			}
			if _, err := css.ParseSelectorList(sel); err != nil {
				panic(r.domError("SyntaxError", "Failed to execute 'insertRule' on 'CSSGroupingRule': Failed to parse the rule '"+source+"'."))
			}
		}
	}
	r.admitCSSOMText(source)
	text, ok := insertCSSOMRuleTextAtPath(info.view.effective, info.rulePath(), int(index), source)
	if !ok {
		panic(r.domError("SyntaxError", "Failed to execute 'insertRule' on 'CSSGroupingRule': Failed to parse the rule '"+source+"'."))
	}
	r.admitCSSOMText(text)
	next := cssRulesForCSSOM(text)
	view := info.view
	nextInfo := cssRuleInfo{view: &cachedCSSRules{parsed: next}, index: info.rulePath()[0], path: info.rulePath()}
	nextRule, ok := nextInfo.rule()
	if !ok || nextRule.Media == nil || len(nextRule.Media.Rules) != len(rule.Media.Rules)+1 {
		panic(r.domError("SyntaxError", "Failed to execute 'insertRule' on 'CSSGroupingRule': Failed to parse the rule '"+source+"'."))
	}
	at := int(index)
	parentPath := info.rulePath()
	inner := r.mediaInnerRuleObjects(mediaObj)
	r.shiftCSSRulePaths(view, parentPath, at, 1, false)
	view.effective = text
	view.parsed = next
	created := r.wrapCSSRuleAtPath(view, append(append([]int(nil), parentPath...), at))
	inner = append(inner, nil)
	copy(inner[at+1:], inner[at:])
	inner[at] = created
	if r.cssMediaInnerRules == nil {
		r.cssMediaInnerRules = make(map[*goja.Object][]*goja.Object)
	}
	r.cssMediaInnerRules[mediaObj] = inner
	r.notifyCSSOMChange(view)
}

func (r *Runtime) deleteMediaRule(mediaObj *goja.Object, index uint32) {
	info := r.requireCSSRuleInfo(mediaObj)
	rule, ok := info.rule()
	if !ok || rule.Media == nil || info.view == nil {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	if uint64(index) >= uint64(len(rule.Media.Rules)) {
		max := int64(len(rule.Media.Rules)) - 1
		panic(r.domError("IndexSizeError", "Failed to execute 'deleteRule' on 'CSSGroupingRule': The index provided ("+strconv.FormatUint(uint64(index), 10)+") is larger than the maximum index ("+strconv.FormatInt(max, 10)+")."))
	}
	at := int(index)
	parentPath := info.rulePath()
	path := append(append([]int(nil), parentPath...), at)
	text, ok := mutateCSSOMRuleTextAtPath(info.view.effective, path, "", true)
	if !ok {
		panic(r.domError("SyntaxError", "Failed to execute 'deleteRule' on 'CSSGroupingRule': The rule could not be removed."))
	}
	r.admitCSSOMText(text)
	next := cssRulesForCSSOM(text)
	nextInfo := cssRuleInfo{view: &cachedCSSRules{parsed: next}, index: parentPath[0], path: parentPath}
	nextRule, ok := nextInfo.rule()
	if !ok || nextRule.Media == nil || len(nextRule.Media.Rules) != len(rule.Media.Rules)-1 {
		panic(r.domError("SyntaxError", "Failed to execute 'deleteRule' on 'CSSGroupingRule': The rule could not be removed."))
	}
	view := info.view
	inner := r.mediaInnerRuleObjects(mediaObj)
	var removed *goja.Object
	if at < len(inner) {
		removed = inner[at]
	}
	if removed != nil {
		if removedInfo, rok := r.cssRuleWrappers[removed]; rok {
			removedInfo.index = -1
			removedInfo.path = nil
			r.cssRuleWrappers[removed] = removedInfo
		}
		delete(r.cssMediaInnerRules, removed)
		delete(r.cssMediaInnerLists, removed)
		delete(r.cssMediaRuleLists, removed)
	}
	r.shiftCSSRulePaths(view, parentPath, at, -1, true)
	view.effective = text
	view.parsed = next
	if at < len(inner) {
		inner = append(inner[:at], inner[at+1:]...)
	}
	if r.cssMediaInnerRules == nil {
		r.cssMediaInnerRules = make(map[*goja.Object][]*goja.Object)
	}
	r.cssMediaInnerRules[mediaObj] = inner
	r.notifyCSSOMChange(view)
}
