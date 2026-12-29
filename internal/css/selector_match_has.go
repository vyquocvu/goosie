package css

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func matchHas(arg string, n *dom.Node, ix *SiblingIndex) bool {
	for _, selStr := range splitSelectorList(arg) {
		selStr = strings.TrimSpace(selStr)
		if selStr == "" {
			continue
		}
		combinator := byte(' ')
		rest := selStr
		if len(selStr) > 0 {
			switch selStr[0] {
			case '>':
				combinator = '>'
				rest = strings.TrimSpace(selStr[1:])
			case '+':
				combinator = '+'
				rest = strings.TrimSpace(selStr[1:])
			case '~':
				combinator = '~'
				rest = strings.TrimSpace(selStr[1:])
			}
		}
		if rest == "" {
			continue
		}
		if sel, ok := parseSelector(rest, &selBudget{inHas: true}); ok && matchHasSelector(sel, combinator, n, ix) {
			return true
		}
	}
	return false
}

func matchHasCompiled(compiled *pseudoCompiled, n *dom.Node, ix *SiblingIndex) bool {
	for i, a := range compiled.has {
		if ix != nil {
			key := hasCacheKey{anchor: n, compiled: compiled, arg: int32(i), shadow: ix.shadowStyle}
			if cached, ok := ix.hasCache[key]; ok {
				if cached {
					return true
				}
				continue
			}
			matched := matchHasSelector(a.sel, a.combinator, n, ix)
			if ix.hasCache == nil {
				ix.hasCache = make(map[hasCacheKey]bool, 256)
			}
			ix.hasCache[key] = matched
			if matched {
				return true
			}
			continue
		}
		if matchHasSelector(a.sel, a.combinator, n, ix) {
			return true
		}
	}
	return false
}

func walkHasDescendantCond(root *dom.Node, conds []Condition, ix *SiblingIndex) bool {
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if !child.Element() {
			continue
		}
		if matchConditions(conds, child, ix) {
			return true
		}
		if walkHasDescendantCond(child, conds, ix) {
			return true
		}
		if child.Data == "slot" {
			for _, assigned := range child.AssignedNodes() {
				if assigned.Element() && (matchConditions(conds, assigned, ix) || walkHasDescendantCond(assigned, conds, ix)) {
					return true
				}
			}
		}
	}
	return false
}

func matchHasSelector(sel Selector, combinator byte, n *dom.Node, ix *SiblingIndex) bool {
	if n == nil || !n.Element() || len(sel.Parts) == 0 {
		return false
	}
	if ix != nil && ix.shadowStyle && n.ShadowRoot != nil {
		if combinator == '+' || combinator == '~' {
			return false
		}
		visit := func(candidate *dom.Node) bool {
			return candidate != nil && candidate.Element() && matchRelativeParts(sel.Parts, len(sel.Parts)-1, candidate, n, combinator, ix)
		}
		if combinator == '>' && len(sel.Parts) == 1 {
			return walkHasShadowChildren(n.ShadowRoot, visit)
		}
		for c := n.ShadowRoot.FirstChild; c != nil; c = c.NextSibling {
			if walkHasCandidate(c, visit) {
				return true
			}
		}
		return false
	}
	if len(sel.Parts) == 1 {
		conds := sel.Parts[0].Conditions
		switch combinator {
		case '>':
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Element() && matchConditions(conds, c, ix) {
					return true
				}
				if c.Element() && c.Data == "slot" {
					for _, assigned := range c.AssignedNodes() {
						if assigned.Element() && matchConditions(conds, assigned, ix) {
							return true
						}
					}
				}
			}
			return false
		case '+':
			for sib := n.NextSibling; sib != nil; sib = sib.NextSibling {
				if !sib.Element() {
					continue
				}
				return matchConditions(conds, sib, ix)
			}
			return false
		case '~':
			for sib := n.NextSibling; sib != nil; sib = sib.NextSibling {
				if sib.Element() && matchConditions(conds, sib, ix) {
					return true
				}
			}
			return false
		default:
			if combinator == ' ' || combinator == 0 {
				return walkHasDescendantCond(n, conds, ix)
			}
		}
	}
	visit := func(candidate *dom.Node) bool {
		return candidate != nil && candidate.Element() && matchRelativeParts(sel.Parts, len(sel.Parts)-1, candidate, n, combinator, ix)
	}
	switch combinator {
	case '+':
		for sib := n.NextSibling; sib != nil; sib = sib.NextSibling {
			if !sib.Element() {
				continue
			}
			for cand := sib; cand != nil; cand = cand.NextSibling {
				if !cand.Element() {
					continue
				}
				if walkHasCandidate(cand, visit) {
					return true
				}
			}
			return false
		}
		return false
	case '~':
		for sib := n.NextSibling; sib != nil; sib = sib.NextSibling {
			if !sib.Element() {
				continue
			}
			if walkHasCandidate(sib, visit) {
				return true
			}
		}
		return false
	default:
		return walkHasCandidate(n, visit)
	}
}

func walkHasShadowChildren(root *dom.ShadowRoot, visit func(*dom.Node) bool) bool {
	if root == nil {
		return false
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if !c.Element() {
			continue
		}
		if visit(c) {
			return true
		}
		if c.Data == "slot" {
			for _, assigned := range c.AssignedNodes() {
				if assigned.Element() && visit(assigned) {
					return true
				}
			}
		}
	}
	return false
}

func walkHasCandidate(root *dom.Node, visit func(*dom.Node) bool) bool {
	if root == nil || !root.Element() {
		return false
	}
	if visit(root) {
		return true
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if !child.Element() {
			continue
		}
		if walkHasCandidate(child, visit) {
			return true
		}
		if child.Data == "slot" {
			for _, assigned := range child.AssignedNodes() {
				if walkHasCandidate(assigned, visit) {
					return true
				}
			}
		}
	}
	return false
}

func matchRelativeParts(parts []SelectorPart, idx int, n, anchor *dom.Node, anchorCombinator byte, ix *SiblingIndex) bool {
	if idx < 0 || n == nil || !n.Element() {
		return false
	}
	if !matchConditions(parts[idx].Conditions, n, ix) {
		return false
	}
	if idx == 0 {
		return relativeAnchorMatches(anchor, n, anchorCombinator)
	}
	switch parts[idx].Combinator {
	case ' ':
		child := n
		for p := n.Parent; p != nil; p = p.Parent {
			if ix != nil && ix.shadowStyle && isShadowRootChild(p, child) && !selectorPartHasHostPseudo(parts[idx-1]) {
				break
			}
			if matchRelativeParts(parts, idx-1, p, anchor, anchorCombinator, ix) {
				return true
			}
			child = p
		}
	case '>':
		parent := n.Parent
		if parent != nil && ix != nil && ix.shadowStyle && isShadowRootChild(parent, n) && !selectorPartHasHostPseudo(parts[idx-1]) {
			return false
		}
		return matchRelativeParts(parts, idx-1, parent, anchor, anchorCombinator, ix)
	case '+':
		return matchRelativeParts(parts, idx-1, prevElement(n), anchor, anchorCombinator, ix)
	case '~':
		for sib := prevElement(n); sib != nil; sib = prevElement(sib) {
			if matchRelativeParts(parts, idx-1, sib, anchor, anchorCombinator, ix) {
				return true
			}
		}
	}
	return false
}

func relativeAnchorMatches(anchor, candidate *dom.Node, combinator byte) bool {
	if anchor == nil || candidate == nil {
		return false
	}
	switch combinator {
	case '>':
		return candidate.Parent == anchor
	case '+':
		return nextElement(anchor) == candidate
	case '~':
		for sib := nextElement(anchor); sib != nil; sib = nextElement(sib) {
			if sib == candidate {
				return true
			}
		}
		return false
	default:
		for p := candidate.Parent; p != nil; p = p.Parent {
			if p == anchor {
				return true
			}
		}
		return false
	}
}

func nextElement(n *dom.Node) *dom.Node {
	if n == nil {
		return nil
	}
	for s := n.NextSibling; s != nil; s = s.NextSibling {
		if s.Element() {
			return s
		}
	}
	return nil
}

func hasDescendantMatching(n *dom.Node, sel Selector, ix *SiblingIndex) bool {
	if ix != nil {
		selKey := formatSel(sel)
		key := descCacheKey{parent: n, sel: selKey}
		if cached := ix.hasDesc[key]; cached {
			return true
		}
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == dom.NodeElement {
			if sel.MatchesIndexed(c, ix) {
				if ix != nil {
					ix.hasDesc[descCacheKey{parent: n, sel: formatSel(sel)}] = true
				}
				return true
			}
			if hasDescendantMatching(c, sel, ix) {
				if ix != nil {
					ix.hasDesc[descCacheKey{parent: n, sel: formatSel(sel)}] = true
				}
				return true
			}
		}
	}

	if ix != nil {
		ix.hasDesc[descCacheKey{parent: n, sel: formatSel(sel)}] = false
	}
	return false
}

func matchNth(arg string, n *dom.Node, ofType, fromEnd bool, ix *SiblingIndex) bool {
	expr, ofStrs := splitNthOf(arg)
	var of []Selector
	for _, selStr := range ofStrs {
		of = append(of, ParseSelector(selStr))
	}
	return matchNthParsed(expr, of, n, ofType, fromEnd, ix, nil)
}

func matchNthC(c *Condition, n *dom.Node, ofType, fromEnd bool, ix *SiblingIndex) bool {
	if c.compiled != nil && c.compiled.hasNth {
		return matchNthParsed(c.compiled.nthExpr, c.compiled.of, n, ofType, fromEnd, ix, any(c.compiled))
	}
	return matchNth(c.Pseudo, n, ofType, fromEnd, ix)
}

func matchNthParsed(expr string, of []Selector, n *dom.Node, ofType, fromEnd bool, ix *SiblingIndex, fkey any) bool {
	a, b, ok := parseNth(expr)
	if !ok {
		return false
	}
	if len(of) > 0 {
		matched := false
		for _, sel := range of {
			if sel.MatchesIndexed(n, ix) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	i, total := nthIndexFilteredSel(n, ofType, of, ix, fkey)
	if i == 0 {
		return false
	}
	if fromEnd {
		i = total - i + 1
	}
	if a == 0 {
		return i == b
	}
	d := i - b
	return d%a == 0 && d/a >= 0
}

func matchHeading(n *dom.Node, levels string) bool {
	if n == nil || !n.Element() {
		return false
	}
	local := n.Data
	if i := strings.LastIndexByte(local, ':'); i >= 0 {
		local = local[i+1:]
	}
	if len(local) != 2 || local[0] != 'h' || local[1] < '1' || local[1] > '6' {
		return false
	}
	level := int(local[1] - '0')
	offset := 0
	var chain []*dom.Node
	for anc := n; anc != nil; anc = anc.Parent {
		if anc.Element() {
			chain = append(chain, anc)
		}
	}
	for i := len(chain) - 1; i >= 0; i-- {
		anc := chain[i]
		if anc.HasAttribute("headingreset") {
			offset = 0
		}
		if v := strings.TrimSpace(anc.GetAttribute("headingoffset")); v != "" {
			if iv, err := strconv.Atoi(v); err == nil {
				offset += iv
			}
		}
	}
	level += offset
	if level < 1 {
		level = 1
	}
	if level > 6 {
		level = 6
	}
	if strings.TrimSpace(levels) == "" {
		return true
	}
	for _, part := range strings.Split(levels, ",") {
		value := 0
		negative := false
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "-") {
			negative = true
			part = part[1:]
		} else if strings.HasPrefix(part, "+") {
			part = part[1:]
		}
		for i := 0; i < len(part); i++ {
			value = value*10 + int(part[i]-'0')
		}
		if negative {
			value = -value
		}
		if value == level {
			return true
		}
	}
	return false
}

func matchLang(arg string, n *dom.Node) bool {
	matched := false
	for _, part := range splitSelectorList(arg) {
		lang := strings.ToLower(strings.TrimSpace(part))
		if lang == "" {
			continue
		}
		if lang == "*" {
			return true
		}
		if matchOneLang(lang, n) {
			matched = true
			break
		}
	}
	return matched
}

func matchOneLang(lang string, n *dom.Node) bool {
	for el := n; el != nil; el = el.Parent {
		if !el.Element() {
			continue
		}
		if v, present := xmlLangOf(el); present {
			return v != "" && langMatches(v, lang)
		}
		if el.HasAttribute("lang") {
			v := el.GetAttribute("lang")
			return v != "" && langMatches(v, lang)
		}
	}
	if n == nil || n.Doc == nil {
		return false
	}
	if value, present := documentContentLanguage(n.Doc); present {
		return value != "" && langMatches(value, lang)
	}
	return n.Doc.ContentLanguage != "" && langMatches(firstLanguageTag(n.Doc.ContentLanguage), lang)
}

func xmlLangOf(el *dom.Node) (string, bool) {
	for _, a := range el.Attr {
		if a.Namespace == dom.NSXML && strings.EqualFold(a.Name, "xml:lang") {
			return a.Value, true
		}
	}
	return "", false
}

func documentContentLanguage(doc *dom.Document) (string, bool) {
	if doc == nil || doc.Head == nil {
		return "", false
	}
	var language string
	doc.Head.Walk(func(n *dom.Node) bool {
		if !n.Element() || n.Data != "meta" || !strings.EqualFold(strings.TrimSpace(n.GetAttribute("http-equiv")), "content-language") {
			return true
		}
		language = firstLanguageTag(n.GetAttribute("content"))
		return false
	})
	return language, language != ""
}

func firstLanguageTag(value string) string {
	value = strings.TrimSpace(value)
	if i := strings.IndexByte(value, ','); i >= 0 {
		value = value[:i]
	}
	return strings.TrimSpace(value)
}

func langMatches(have, want string) bool {
	have = strings.ToLower(strings.TrimSpace(have))
	want = strings.ToLower(strings.TrimSpace(want))
	if have == want || want == "*" {
		return true
	}
	h := strings.Split(have, "-")
	w := strings.Split(want, "-")
	if len(h) == 0 || len(w) == 0 || h[0] != w[0] {
		return false
	}
	for _, sub := range h[1:] {
		if len(sub) > 8 {
			return false
		}
	}
	i, j := 1, 1
	for i < len(w) {
		matched := false
		for j < len(h) {
			if h[j] == w[i] {
				i++
				j++
				matched = true
				break
			}
			if len(h[j]) == 1 {
				return false
			}
			j++
		}
		if !matched {
			return false
		}
	}
	return true
}

func splitNthOf(arg string) (expr string, of []string) {
	lower := strings.ToLower(arg)
	for i := 0; i+4 <= len(arg); i++ {
		if lower[i] != ' ' && lower[i] != '\t' && lower[i] != '\n' {
			continue
		}
		j := i + 1
		for j < len(arg) && (arg[j] == ' ' || arg[j] == '\t' || arg[j] == '\n') {
			j++
		}
		if j+2 < len(arg) && lower[j] == 'o' && lower[j+1] == 'f' {
			k := j + 2
			if k < len(arg) && arg[k] != ' ' && arg[k] != '\t' && arg[k] != '\n' {
				continue
			}
			return strings.TrimSpace(arg[:i]), splitSelectorList(strings.TrimSpace(arg[k:]))
		}
	}
	return arg, nil
}
