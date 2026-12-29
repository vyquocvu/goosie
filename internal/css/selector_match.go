package css

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func (s Selector) Matches(n *dom.Node) bool {
	return s.MatchesIndexed(n, nil)
}

func (s Selector) MatchesPart(host, target *dom.Node) bool {
	if host == nil || target == nil || len(s.Parts) == 0 {
		return false
	}
	partName := ""
	partPart, partCond := -1, -1
	for i, part := range s.Parts {
		for j, cond := range part.Conditions {
			if cond.Type == CondPseudoElement && cond.Value == "part" {
				partPart, partCond, partName = i, j, cond.Pseudo
				break
			}
		}
	}
	if partPart < 0 || partName == "" {
		return false
	}
	found := false
	for _, name := range strings.Fields(target.GetAttribute("part")) {
		if name == partName {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	before := Selector{Parts: make([]SelectorPart, partPart+1)}
	copy(before.Parts, s.Parts[:partPart+1])
	before.Parts[partPart].Conditions = append([]Condition(nil), s.Parts[partPart].Conditions[:partCond]...)
	if len(before.Parts[partPart].Conditions) == 0 {
		before.Parts[partPart].Conditions = []Condition{{Type: CondUniversal}}
	}
	if !before.MatchesIndexed(host, nil) {
		return false
	}
	return matchConditions(s.Parts[partPart].Conditions[partCond+1:], target, nil)
}

func (s Selector) MatchesSlotted(n *dom.Node, ix *SiblingIndex) bool {
	if n == nil || len(s.Parts) == 0 {
		return false
	}
	slot := n.AssignedSlot()
	if slot == nil {
		return false
	}
	slottedPart, slottedCond, argument := -1, -1, ""
	for i, part := range s.Parts {
		for j, cond := range part.Conditions {
			if cond.Type == CondPseudoElement && cond.Value == "slotted" {
				slottedPart, slottedCond, argument = i, j, cond.Pseudo
				break
			}
		}
	}
	if slottedPart < 0 {
		return false
	}
	arg := ParseSelector(strings.TrimSpace(argument))
	if len(arg.Parts) != 1 || !arg.MatchesIndexed(n, ix) {
		return false
	}
	before := Selector{Parts: make([]SelectorPart, slottedPart+1)}
	copy(before.Parts, s.Parts[:slottedPart+1])
	before.Parts[slottedPart].Conditions = append([]Condition(nil), s.Parts[slottedPart].Conditions[:slottedCond]...)
	if len(before.Parts[slottedPart].Conditions) == 0 {
		before.Parts[slottedPart].Conditions = []Condition{{Type: CondUniversal}}
	}
	return before.MatchesIndexed(slot, ix)
}

func (s Selector) WithScope(root *dom.Node) Selector {
	out := Selector{Parts: make([]SelectorPart, len(s.Parts))}
	for i, part := range s.Parts {
		p := SelectorPart{Combinator: part.Combinator, Conditions: make([]Condition, len(part.Conditions))}
		for j, c := range part.Conditions {
			c.scope = root
			c.compiled = scopeCompiled(c.compiled, root)
			p.Conditions[j] = c
		}
		out.Parts[i] = p
	}
	return out
}

func scopeCompiled(pc *pseudoCompiled, root *dom.Node) *pseudoCompiled {
	if pc == nil {
		return nil
	}
	out := &pseudoCompiled{nthExpr: pc.nthExpr, hasNth: pc.hasNth}
	for _, sel := range pc.sels {
		out.sels = append(out.sels, sel.WithScope(root))
	}
	for _, arg := range pc.has {
		out.has = append(out.has, hasArg{combinator: arg.combinator, sel: arg.sel.WithScope(root)})
	}
	for _, sel := range pc.of {
		out.of = append(out.of, sel.WithScope(root))
	}
	return out
}

func (s Selector) UsesScope() bool {
	for _, part := range s.Parts {
		for _, c := range part.Conditions {
			if c.Type != CondPseudoClass {
				continue
			}
			if c.Value == "scope" {
				return true
			}
			if c.compiled == nil {
				continue
			}
			for _, sub := range c.compiled.sels {
				if sub.UsesScope() {
					return true
				}
			}
			for _, arg := range c.compiled.has {
				if arg.sel.UsesScope() {
					return true
				}
			}
			for _, sub := range c.compiled.of {
				if sub.UsesScope() {
					return true
				}
			}
		}
	}
	return false
}

func SelectorsUseScope(sels []Selector) bool {
	for _, sel := range sels {
		if sel.UsesScope() {
			return true
		}
	}
	return false
}

func (s Selector) MatchesIndexed(n *dom.Node, ix *SiblingIndex) bool {
	if len(s.Parts) == 0 {
		return false
	}
	return matchParts(s.Parts, len(s.Parts)-1, n, ix)
}

func (s Selector) MatchesPseudoElement(n *dom.Node, pseudo string) bool {
	return s.MatchesPseudoElementIndexed(n, pseudo, nil)
}

func (s Selector) MatchesPseudoElementIndexed(n *dom.Node, pseudo string, ix *SiblingIndex) bool {
	if len(s.Parts) == 0 {
		return false
	}
	key := s.Parts[len(s.Parts)-1]
	hasPseudo := false
	for _, c := range key.Conditions {
		if c.Type == CondPseudoElement && c.Value == pseudo {
			hasPseudo = true
			break
		}
	}
	if !hasPseudo {
		return false
	}
	return matchPartsPseudo(s.Parts, len(s.Parts)-1, n, pseudo, ix)
}

func matchPartsPseudo(parts []SelectorPart, idx int, n *dom.Node, pseudo string, ix *SiblingIndex) bool {
	if idx < 0 || n == nil || !n.Element() {
		return false
	}

	part := parts[idx]
	if !matchConditionsPseudo(part.Conditions, n, pseudo, idx == len(parts)-1, ix) {
		return false
	}

	if idx == 0 {
		return true
	}

	switch part.Combinator {
	case ' ':
		for p := n.Parent; p != nil; p = p.Parent {
			if matchPartsPseudo(parts, idx-1, p, pseudo, ix) {
				return true
			}
		}
		return false
	case '>':
		return matchPartsPseudo(parts, idx-1, n.Parent, pseudo, ix)
	case '+':
		sib := prevElement(n)
		return sib != nil && matchPartsPseudo(parts, idx-1, sib, pseudo, ix)
	case '~':
		for sib := prevElement(n); sib != nil; sib = prevElement(sib) {
			if matchPartsPseudo(parts, idx-1, sib, pseudo, ix) {
				return true
			}
		}
		return false
	}

	return false
}

func matchConditionsPseudo(conds []Condition, n *dom.Node, pseudo string, isKey bool, ix *SiblingIndex) bool {
	for i := range conds {
		c := &conds[i]
		if isKey && c.Type == CondPseudoElement && c.Value == pseudo {
			continue
		}
		if c.Type == CondPseudoElement && c.Value == "slotted" {
			if n == nil || n.AssignedSlot() == nil {
				return false
			}
			arg := ParseSelector(strings.TrimSpace(c.Pseudo))
			if len(arg.Parts) != 1 || !arg.MatchesIndexed(n, ix) {
				return false
			}
			continue
		}
		if !matchCondition(c, n, ix) {
			return false
		}
	}
	return true
}

func matchParts(parts []SelectorPart, idx int, n *dom.Node, ix *SiblingIndex) bool {
	if idx < 0 || n == nil || !n.Element() {
		return false
	}

	part := &parts[idx]
	if !matchConditions(part.Conditions, n, ix) {
		return false
	}

	if idx == 0 {
		return true
	}

	switch part.Combinator {
	case ' ':
		child := n
		for p := n.Parent; p != nil; p = p.Parent {
			if ix != nil && ix.shadowStyle && isShadowRootChild(p, child) && !selectorPartHasHostPseudo(parts[idx-1]) {
				break
			}
			if matchParts(parts, idx-1, p, ix) {
				return true
			}
			child = p
		}
		return false
	case '>':
		parent := n.Parent
		if parent != nil && ix != nil && ix.shadowStyle && isShadowRootChild(parent, n) && !selectorPartHasHostPseudo(parts[idx-1]) {
			return false
		}
		return matchParts(parts, idx-1, parent, ix)
	case '+':
		sib := prevElement(n)
		return sib != nil && matchParts(parts, idx-1, sib, ix)
	case '~':
		for sib := prevElement(n); sib != nil; sib = prevElement(sib) {
			if matchParts(parts, idx-1, sib, ix) {
				return true
			}
		}
		return false
	}

	return false
}

func isShadowRootChild(host, child *dom.Node) bool {
	if host == nil || host.ShadowRoot == nil || child == nil || child.Parent != host {
		return false
	}
	for c := host.ShadowRoot.FirstChild; c != nil; c = c.NextSibling {
		if c == child {
			return true
		}
	}
	return false
}

func selectorPartHasHostPseudo(part SelectorPart) bool {
	for i := range part.Conditions {
		c := &part.Conditions[i]
		if c.Type == CondPseudoClass && (c.Value == "host" || c.Value == "host-context") {
			return true
		}
	}
	return false
}

func prevElement(n *dom.Node) *dom.Node {
	for s := n.PrevSibling; s != nil; s = s.PrevSibling {
		if s.Element() {
			return s
		}
	}
	return nil
}

func matchConditions(conds []Condition, n *dom.Node, ix *SiblingIndex) bool {
	for i := range conds {
		if !matchCondition(&conds[i], n, ix) {
			return false
		}
	}
	return true
}

func matchCondition(c *Condition, n *dom.Node, ix *SiblingIndex) bool {
	switch c.Type {
	case CondUniversal:
		if c.Namespace == "|" {
			return n.NamespaceURI == ""
		}
		return true
	case CondType:
		if c.Namespace != "" && !matchTypeNamespace(n, c.Namespace, c.NamespaceURI) {
			return false
		}
		local := n.Data
		if local == c.Value {
			return true
		}
		if n.Namespace == dom.NSHTML && (n.Doc == nil || !n.Doc.IsXML) && len(local) != len(c.Value) {
			return false
		}
		if idx := strings.LastIndexByte(local, ':'); idx >= 0 {
			local = local[idx+1:]
			if local == c.Value {
				return true
			}
		}
		if n.Doc != nil && n.Doc.IsXML {
			return false
		}
		return len(local) == len(c.Value) && strings.EqualFold(local, c.Value)
	case CondClass:
		if len(n.Attr) == 0 {
			return false
		}
		quirks := n.Doc != nil && n.Doc.QuirksMode
		if !c.ClassPrefix && !quirks {
			want := c.Value
			for _, cls := range n.ClassList() {
				if cls == want {
					return true
				}
			}
			return false
		}
		for _, cls := range n.ClassList() {
			if c.ClassPrefix {
				value := cls
				if quirks {
					value = strings.ToLower(value)
				}
				if len(value) > len(c.Value) && strings.HasPrefix(value, c.Value) && value[len(c.Value)] != '-' {
					return true
				}
				continue
			}
			if cls == c.Value || (quirks && strings.EqualFold(cls, c.Value)) {
				return true
			}
		}
		return false
	case CondID:
		if len(n.Attr) == 0 {
			return false
		}
		id := n.GetAttribute("id")
		if id == c.Value {
			return true
		}
		return n.Doc != nil && n.Doc.QuirksMode && strings.EqualFold(id, c.Value)
	case CondAttr:
		return matchAttr(c, n)
	case CondPseudoClass:
		return matchPseudoClass(c, n, ix)
	case CondPseudoElement:
		return false
	}
	return false
}
