package css

import (
	"strconv"
	"strings"
)

func (p *parser) handleNestedAtRule(atName, prelude, innerBody string, parentSelectors []string) []Rule {
	var rules []Rule
	switch atName {
	case "media":
		cond := prelude
		if !p.mediaConditionTrue(cond) {
			return nil
		}
		inner := &parser{
			input:                 innerBody,
			mediaWidth:            p.mediaWidth,
			darkMode:              p.darkMode,
			highContrast:          p.highContrast,
			currentLayer:          p.currentLayer,
			currentContainerQuery: p.currentContainerQuery,
			currentScopeRoot:      p.currentScopeRoot,
			currentScopeLimit:     p.currentScopeLimit,
			anonLayerCount:        p.anonLayerCount,
		}
		decls, nested := inner.parseBlockWithRules(innerBody, parentSelectors)
		if len(decls) > 0 && len(parentSelectors) > 0 {
			var r Rule
			for _, sel := range parentSelectors {
				r.Selectors = append(r.Selectors, ParseSelector(sel))
				r.SelectorStrs = append(r.SelectorStrs, sel)
			}
			r.Declarations = decls
			r.Layer = p.currentLayer
			r.ContainerQuery = p.currentContainerQuery
			r.ScopeRoot = p.currentScopeRoot
			r.ScopeLimit = p.currentScopeLimit
			rules = append(rules, r)
		}
		rules = append(rules, nested...)
		p.anonLayerCount = inner.anonLayerCount
	case "container":
		cq := prelude
		if p.currentContainerQuery != "" {
			cq = p.currentContainerQuery + " and " + cq
		}
		inner := &parser{
			input:                 innerBody,
			mediaWidth:            p.mediaWidth,
			darkMode:              p.darkMode,
			highContrast:          p.highContrast,
			currentLayer:          p.currentLayer,
			currentContainerQuery: cq,
			currentScopeRoot:      p.currentScopeRoot,
			currentScopeLimit:     p.currentScopeLimit,
			anonLayerCount:        p.anonLayerCount,
		}
		decls, nested := inner.parseBlockWithRules(innerBody, parentSelectors)
		if len(decls) > 0 && len(parentSelectors) > 0 {
			var r Rule
			for _, sel := range parentSelectors {
				r.Selectors = append(r.Selectors, ParseSelector(sel))
				r.SelectorStrs = append(r.SelectorStrs, sel)
			}
			r.Declarations = decls
			r.Layer = p.currentLayer
			r.ContainerQuery = cq
			r.ScopeRoot = p.currentScopeRoot
			r.ScopeLimit = p.currentScopeLimit
			rules = append(rules, r)
		}
		rules = append(rules, nested...)
		p.anonLayerCount = inner.anonLayerCount
	case "layer":
		layerName := prelude
		if layerName == "" {
			p.anonLayerCount++
			layerName = "anon#" + strconv.Itoa(p.anonLayerCount)
		} else if p.currentLayer != "" {
			layerName = p.currentLayer + "." + layerName
		}
		inner := &parser{
			input:                 innerBody,
			mediaWidth:            p.mediaWidth,
			darkMode:              p.darkMode,
			highContrast:          p.highContrast,
			currentLayer:          layerName,
			currentContainerQuery: p.currentContainerQuery,
			currentScopeRoot:      p.currentScopeRoot,
			currentScopeLimit:     p.currentScopeLimit,
			anonLayerCount:        p.anonLayerCount,
		}
		decls, nested := inner.parseBlockWithRules(innerBody, parentSelectors)
		if len(decls) > 0 && len(parentSelectors) > 0 {
			var r Rule
			for _, sel := range parentSelectors {
				r.Selectors = append(r.Selectors, ParseSelector(sel))
				r.SelectorStrs = append(r.SelectorStrs, sel)
			}
			r.Declarations = decls
			r.Layer = layerName
			r.ContainerQuery = p.currentContainerQuery
			r.ScopeRoot = p.currentScopeRoot
			r.ScopeLimit = p.currentScopeLimit
			rules = append(rules, r)
		}
		rules = append(rules, nested...)
		p.anonLayerCount = inner.anonLayerCount
	case "supports":
		cond := prelude
		if !supportsConditionTrue(cond) {
			return nil
		}
		inner := &parser{
			input:                 innerBody,
			mediaWidth:            p.mediaWidth,
			darkMode:              p.darkMode,
			highContrast:          p.highContrast,
			currentLayer:          p.currentLayer,
			currentContainerQuery: p.currentContainerQuery,
			currentScopeRoot:      p.currentScopeRoot,
			currentScopeLimit:     p.currentScopeLimit,
			anonLayerCount:        p.anonLayerCount,
		}
		decls, nested := inner.parseBlockWithRules(innerBody, parentSelectors)
		if len(decls) > 0 && len(parentSelectors) > 0 {
			var r Rule
			for _, sel := range parentSelectors {
				r.Selectors = append(r.Selectors, ParseSelector(sel))
				r.SelectorStrs = append(r.SelectorStrs, sel)
			}
			r.Declarations = decls
			r.Layer = p.currentLayer
			r.ContainerQuery = p.currentContainerQuery
			r.ScopeRoot = p.currentScopeRoot
			r.ScopeLimit = p.currentScopeLimit
			rules = append(rules, r)
		}
		rules = append(rules, nested...)
		p.anonLayerCount = inner.anonLayerCount
	case "starting-style":
		inner := &parser{
			input:                 innerBody,
			mediaWidth:            p.mediaWidth,
			darkMode:              p.darkMode,
			highContrast:          p.highContrast,
			currentLayer:          p.currentLayer,
			currentContainerQuery: p.currentContainerQuery,
			currentScopeRoot:      p.currentScopeRoot,
			currentScopeLimit:     p.currentScopeLimit,
			anonLayerCount:        p.anonLayerCount,
		}
		decls, nested := inner.parseBlockWithRules(innerBody, parentSelectors)
		if len(decls) > 0 && len(parentSelectors) > 0 {
			var r Rule
			for _, sel := range parentSelectors {
				r.Selectors = append(r.Selectors, ParseSelector(sel))
				r.SelectorStrs = append(r.SelectorStrs, sel)
			}
			r.Declarations = decls
			r.Layer = p.currentLayer
			r.ContainerQuery = p.currentContainerQuery
			r.ScopeRoot = p.currentScopeRoot
			r.ScopeLimit = p.currentScopeLimit
			r.StartingStyle = true
			rules = append(rules, r)
		}
		for i := range nested {
			nested[i].StartingStyle = true
		}
		rules = append(rules, nested...)
		p.anonLayerCount = inner.anonLayerCount
	}
	return rules
}

func ExpandNestedSelectors(parentSelectors, nestedSelectors []string) []string {
	if len(parentSelectors) == 0 {
		return nestedSelectors
	}
	var result []string
	for _, nested := range nestedSelectors {
		nested = strings.TrimSpace(nested)
		if nested == "" {
			continue
		}
		for _, parent := range parentSelectors {
			parent = strings.TrimSpace(parent)
			if parent == "" {
				continue
			}
			exp := ExpandSingleNestedSelector(parent, nested)
			if exp != "" {
				result = append(result, exp)
			}
		}
	}
	return result
}

func selectorFunctionAt(selector string, pos int) string {
	var stack []string
	var quote byte
	escaped := false
	for i := 0; i < pos && i < len(selector); i++ {
		ch := selector[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		switch ch {
		case '(':
			start := i
			for start > 0 && isIdentChar(selector[start-1]) {
				start--
			}
			stack = append(stack, strings.ToLower(selector[start:i]))
		case ')':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if len(stack) == 0 {
		return ""
	}
	return stack[len(stack)-1]
}

func ExpandSingleNestedSelector(parent, nested string) string {
	hasAmpersand := false
	var quote byte
	for i := 0; i < len(nested); i++ {
		c := nested[i]
		if startsEscape(c) && i+1 < len(nested) {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
		} else if c == '\'' || c == '"' {
			quote = c
		} else if c == '&' {
			hasAmpersand = true
			break
		}
	}

	if hasAmpersand {
		var buf strings.Builder
		quote = 0
		for i := 0; i < len(nested); i++ {
			c := nested[i]
			if startsEscape(c) && i+1 < len(nested) {
				i++
				continue
			}
			if quote != 0 {
				if c == quote {
					quote = 0
				}
				buf.WriteByte(c)
			} else if c == '\'' || c == '"' {
				quote = c
				buf.WriteByte(c)
			} else if c == '&' {
				if selectorFunctionAt(nested, i) == "has" {
					buf.WriteString(":is(" + parent + ")")
				} else {
					buf.WriteString(parent)
				}
			} else {
				buf.WriteByte(c)
			}
		}
		return buf.String()
	}

	trimmed := strings.TrimLeft(nested, " \t\r\n")
	if len(trimmed) > 0 && (trimmed[0] == '>' || trimmed[0] == '+' || trimmed[0] == '~') {
		return parent + " " + trimmed
	}
	if len(trimmed) > 0 && trimmed[0] == ':' {
		return parent + trimmed
	}
	return parent + " " + trimmed
}

func isVendorPrefixedSelector(sel string) bool {
	lower := strings.ToLower(sel)
	for _, prefix := range []string{":-webkit-", "::-webkit-", ":-moz-", "::-moz-", ":-ms-", "::-ms-", ":-o-", "::-o-", ":-internal-", "::-internal-"} {
		if strings.Contains(lower, prefix) {
			return true
		}
	}
	return false
}
