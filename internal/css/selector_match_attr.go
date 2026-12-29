package css

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func matchTypeNamespace(n *dom.Node, namespace, uri string) bool {
	switch namespace {
	case "":
		if uri == "" {
			return true
		}
		return elementNamespaceURI(n) == uri
	case "*":
		return true
	case "|":
		return elementNamespaceURI(n) == ""
	}
	if uri == "" {
		return false
	}
	return elementNamespaceURI(n) == uri
}

func elementNamespaceURI(n *dom.Node) string {
	if n == nil {
		return ""
	}
	if n.Namespace == dom.NSHTML {
		return "http://www.w3.org/1999/xhtml"
	}
	return n.NamespaceURI
}

type attrMatchValue struct {
	value     string
	namespace string
}

func attributeMatchLocalName(a *dom.Attribute) string {
	if a.NamespaceURI == "" {
		return a.Name
	}
	if idx := strings.LastIndexByte(a.Name, ':'); idx >= 0 {
		return a.Name[idx+1:]
	}
	return a.Name
}

func attributeLocalNameMatches(n *dom.Node, local, name string) bool {
	if local == name {
		return true
	}
	html := n.Namespace == dom.NSHTML && (n.Doc == nil || !n.Doc.IsXML)
	return html && local == asciiLower(name)
}

func lookupCSSAttributes(n *dom.Node, namespaceURI, name string) []attrMatchValue {
	if n == nil || len(n.Attr) == 0 {
		return nil
	}
	var values []attrMatchValue
	for i := range n.Attr {
		a := &n.Attr[i]
		if namespaceURI == "*" {
			if attributeLocalNameMatches(n, attributeMatchLocalName(a), name) {
				values = append(values, attrMatchValue{value: a.Value, namespace: a.NamespaceURI})
			}
			continue
		}
		if a.NamespaceURI != namespaceURI {
			continue
		}
		local := a.Name
		if namespaceURI != "" {
			local = attributeMatchLocalName(a)
		}
		if attributeLocalNameMatches(n, local, name) {
			values = append(values, attrMatchValue{value: a.Value, namespace: a.NamespaceURI})
		}
	}
	return values
}

func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func asciiHasPrefixFold(s, prefix string) bool {
	if len(prefix) > len(s) {
		return false
	}
	return asciiEqualFold(s[:len(prefix)], prefix)
}

func asciiHasSuffixFold(s, suffix string) bool {
	if len(suffix) > len(s) {
		return false
	}
	return asciiEqualFold(s[len(s)-len(suffix):], suffix)
}

func asciiContainsFold(s, sub string) bool {
	if sub == "" {
		return true
	}
	if len(sub) > len(s) {
		return false
	}
	for i := 0; i <= len(s)-len(sub); i++ {
		if asciiEqualFold(s[i:i+len(sub)], sub) {
			return true
		}
	}
	return false
}

func matchAttr(c *Condition, n *dom.Node) bool {
	values := lookupCSSAttributes(n, c.NamespaceURI, c.Attr)
	if len(values) == 0 {
		return false
	}
	if c.Op == "" {
		return true
	}
	for _, attr := range values {
		if matchAttrValue(c, n, attr) {
			return true
		}
	}
	return false
}

func matchAttrValue(c *Condition, n *dom.Node, attr attrMatchValue) bool {
	val := attr.value
	targetVal := c.Value
	foldASCII := c.CaseInsensitive
	foldUnicode := false
	if !foldASCII && !c.CaseSensitive {
		if attr.namespace == "" && n.Namespace == dom.NSHTML && n.Doc != nil && !n.Doc.IsXML && htmlCaseInsensitiveAttribute(c.Attr) {
			foldASCII = true
		} else if attr.namespace == "" && strings.EqualFold(c.Attr, "lang") {
			foldUnicode = true
		}
	}
	if foldUnicode {
		val = strings.ToLower(val)
		targetVal = strings.ToLower(targetVal)
	}
	switch c.Op {
	case "=":
		if foldASCII {
			return asciiEqualFold(val, targetVal)
		}
		return val == targetVal
	case "~=":
		for _, v := range strings.Fields(val) {
			if foldASCII {
				if asciiEqualFold(v, targetVal) {
					return true
				}
			} else if v == targetVal {
				return true
			}
		}
		return false
	case "|=":
		if foldASCII {
			return asciiEqualFold(val, targetVal) || (len(val) > len(targetVal) && asciiHasPrefixFold(val, targetVal) && val[len(targetVal)] == '-')
		}
		return val == targetVal || strings.HasPrefix(val, targetVal+"-")
	case "^=":
		if targetVal == "" {
			return false
		}
		if foldASCII {
			return asciiHasPrefixFold(val, targetVal)
		}
		return strings.HasPrefix(val, targetVal)
	case "$=":
		if targetVal == "" {
			return false
		}
		if foldASCII {
			return asciiHasSuffixFold(val, targetVal)
		}
		return strings.HasSuffix(val, targetVal)
	case "*=":
		if targetVal == "" {
			return false
		}
		if foldASCII {
			return asciiContainsFold(val, targetVal)
		}
		return strings.Contains(val, targetVal)
	}
	return false
}

func htmlCaseInsensitiveAttribute(name string) bool {
	switch strings.ToLower(name) {
	case "accept", "accept-charset", "align", "alink", "axis", "bgcolor", "charset", "checked",
		"clear", "codetype", "color", "compact", "declare", "defer", "dir", "direction", "disabled",
		"enctype", "face", "frame", "hreflang", "http-equiv", "lang", "language", "link", "media",
		"method", "multiple", "nohref", "noresize", "noshade", "nowrap", "readonly", "rel", "rev",
		"rules", "scope", "scrolling", "selected", "shape", "target", "text", "type", "valign",
		"valuetype", "vlink":
		return true
	}
	return false
}

func matchPseudoClass(c *Condition, n *dom.Node, ix *SiblingIndex) bool {
	switch c.Value {
	case "first-child":
		return isFirstElementChild(n)
	case "last-child":
		return isLastElementChild(n)
	case "only-child":
		return isFirstElementChild(n) && isLastElementChild(n)
	case "root":
		return n.Parent != nil && n.Parent.Type == dom.NodeDocument
	case "empty":
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case dom.NodeElement:
				return false
			case dom.NodeText, dom.NodeCDATASection:
				if c.DataContent != "" {
					return false
				}
			}
		}
		return true
	case "defined":
		return n.Namespace != dom.NSHTML || !n.CustomElementUndefined
	case "not":
		if c.Pseudo == "" {
			return true
		}
		if c.compiled != nil && len(c.compiled.sels) > 0 {
			for _, sel := range c.compiled.sels {
				if sel.MatchesIndexed(n, ix) {
					return false
				}
			}
			return true
		}
		selectors := splitSelectorList(c.Pseudo)
		for _, selStr := range selectors {
			sel := ParseSelector(selStr)
			if sel.MatchesIndexed(n, ix) {
				return false
			}
		}
		return true
	case "is", "where":
		if c.Pseudo == "" {
			return false
		}
		if c.compiled != nil {
			for _, sel := range c.compiled.sels {
				if sel.MatchesIndexed(n, ix) {
					return true
				}
			}
			return false
		}
		selectors := splitSelectorList(c.Pseudo)
		for _, selStr := range selectors {
			sel := ParseSelector(selStr)
			if sel.MatchesIndexed(n, ix) {
				return true
			}
		}
		return false
	case "link", "any-link":
		tag := strings.ToLower(n.Data)
		_, hasHref := n.NullAttribute("href")
		return (tag == "a" || tag == "area") && hasHref
	case "lang":
		return matchLang(c.Pseudo, n)
	case "dir":
		return matchesDirectionality(n, c.Pseudo)
	case "default":
		return isDefaultButton(n) || isDefaultCheckedControl(n)
	case "state":
		return n.CustomStates != nil && n.CustomStates[c.Pseudo]
	case "heading":
		return matchHeading(n, c.Pseudo)
	case "visited":
		return false
	case "active":
		return IsActive(n)
	case "focus-visible":
		return IsFocusVisible(n)
	case "host":
		if n.ShadowRoot == nil {
			return false
		}
		if c.Pseudo == "" {
			return true
		}
		if c.compiled != nil && len(c.compiled.sels) > 0 {
			for _, sel := range c.compiled.sels {
				if sel.MatchesIndexed(n, ix) {
					return true
				}
			}
			return false
		}
		selectors := splitSelectorList(c.Pseudo)
		for _, selStr := range selectors {
			sel := ParseSelector(selStr)
			if sel.MatchesIndexed(n, ix) {
				return true
			}
		}
		return false
	case "host-context":
		if n.ShadowRoot == nil || c.Pseudo == "" {
			return false
		}
		if c.compiled != nil && len(c.compiled.sels) > 0 {
			for current := n; current != nil; current = current.Parent {
				for _, sel := range c.compiled.sels {
					if sel.MatchesIndexed(current, ix) {
						return true
					}
				}
			}
			return false
		}
		selectors := splitSelectorList(c.Pseudo)
		for current := n; current != nil; current = current.Parent {
			for _, selStr := range selectors {
				sel := ParseSelector(selStr)
				if sel.MatchesIndexed(current, ix) {
					return true
				}
			}
		}
		return false
	case "hover":
		return IsHovered(n)
	case "focus":
		return IsFocused(n)
	case "focus-within":
		return matchesFocusWithin(n)
	case "scope":
		if c.scope != nil {
			return n == c.scope
		}
		return n.IsScopeRoot
	case "target":
		if n.Doc == nil || n.Doc.TargetID == "" || !n.IsConnected() {
			return false
		}
		if id, _ := n.NullAttribute("id"); id == n.Doc.TargetID {
			return true
		}
		name, _ := n.NullAttribute("name")
		return strings.EqualFold(n.Data, "a") && name == n.Doc.TargetID
	case "popover-open":
		return n.IsPopoverOpen
	case "open":
		switch strings.ToLower(n.Data) {
		case "dialog", "details":
			return n.HasAttribute("open")
		case "select":
			return n.PickerOpen
		}
		return false
	case "modal":
		if n.Doc != nil && n.Doc.FullscreenElement == n {
			return true
		}
		return n.Data == "dialog" && n.IsModal && n.HasAttribute("open") && n.IsConnected()
	case "fullscreen":
		return n.Doc != nil && n.Doc.FullscreenElement == n
	case "checked":
		return matchesChecked(n)
	case "indeterminate":
		return matchesIndeterminate(n)
	case "required":
		return isConstraintControl(n) && n.HasAttribute("required")
	case "optional":
		return isConstraintControl(n) && !n.HasAttribute("required")
	case "invalid":
		if n.Data == "form" || n.Data == "fieldset" {
			return formHasInvalidControl(n)
		}
		return isConstraintCandidate(n) && constraintControlInvalid(n)
	case "valid":
		if n.Data == "form" || n.Data == "fieldset" {
			return !formHasInvalidControl(n)
		}
		return isConstraintCandidate(n) && !constraintControlInvalid(n)
	case "user-invalid":
		if n.Data == "form" || n.Data == "fieldset" {
			return false
		}
		return isConstraintCandidate(n) && n.UserInteracted && constraintControlInvalid(n)
	case "user-valid":
		if n.Data == "form" || n.Data == "fieldset" {
			return false
		}
		return isConstraintCandidate(n) && n.UserInteracted && !constraintControlInvalid(n)
	case "in-range":
		return constraintControlInRange(n, false)
	case "out-of-range":
		return constraintControlInRange(n, true)
	case "disabled":
		return isDisableable(n) && isDisabled(n)
	case "enabled":
		return isDisableable(n) && !isDisabled(n)
	case "read-write":
		return matchesReadWrite(n)
	case "read-only":
		return n != nil && n.Element() && !matchesReadWrite(n)
	case "placeholder-shown":
		return placeholderIsShown(n)
	case "has":
		if c.Pseudo == "" {
			return false
		}
		if c.compiled != nil {
			return matchHasCompiled(c.compiled, n, ix)
		}
		return matchHas(c.Pseudo, n, ix)
	case "nth-child":
		return matchNthC(c, n, false, false, ix)
	case "nth-last-child":
		return matchNthC(c, n, false, true, ix)
	case "nth-of-type":
		return matchNthC(c, n, true, false, ix)
	case "nth-last-of-type":
		return matchNthC(c, n, true, true, ix)
	case "first-of-type":
		return matchNth("1", n, true, false, ix)
	case "last-of-type":
		return matchNth("1", n, true, true, ix)
	case "only-of-type":
		return matchNth("1", n, true, false, ix) && matchNth("1", n, true, true, ix)
	}
	return false
}
