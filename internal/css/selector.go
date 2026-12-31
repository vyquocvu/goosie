package css

import (
	"errors"
	"fmt"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func formatSel(sel Selector) string {
	var b strings.Builder
	for i, part := range sel.Parts {
		if i > 0 && part.Combinator != 0 {
			b.WriteByte(part.Combinator)
			b.WriteByte(' ')
		}
		for _, cond := range part.Conditions {
			switch cond.Type {
			case CondType:
				b.WriteString(cond.Value)
			case CondID:
				b.WriteByte('#')
				b.WriteString(cond.Value)
			case CondClass:
				b.WriteByte('.')
				b.WriteString(cond.Value)
				if cond.ClassPrefix {
					b.WriteByte('*')
				}
			case CondPseudoClass:
				b.WriteByte(':')
				b.WriteString(cond.Pseudo)
				if cond.Pseudo == "has" && cond.compiled != nil && len(cond.compiled.has) > 0 {
					b.WriteByte('(')
					for h, arg := range cond.compiled.has {
						if h > 0 {
							b.WriteString(", ")
						}
						b.WriteString(formatSel(arg.sel))
					}
					b.WriteByte(')')
				}
			}
		}
	}
	return b.String()
}

type Selector struct {
	Parts []SelectorPart
}

func (s Selector) String() string {
	return formatSel(s)
}

type SelectorPart struct {
	Combinator byte
	Conditions []Condition
}

type Condition struct {
	Type            ConditionType
	Value           string
	Namespace       string
	NamespaceURI    string
	Attr            string
	Op              string
	Pseudo          string
	HasArg          bool
	CaseInsensitive bool
	CaseSensitive   bool
	ClassPrefix     bool
	compiled        *pseudoCompiled
	scope           *dom.Node
}

type pseudoCompiled struct {
	sels    []Selector
	has     []hasArg
	of      []Selector
	nthExpr string
	hasNth  bool
}

type hasArg struct {
	combinator byte
	sel        Selector
}

func (c *Condition) precompile(b *selBudget) {
	if c.Type != CondPseudoClass || c.Pseudo == "" || !b.spend(len(c.Pseudo)) {
		return
	}
	b.depth++
	defer func() { b.depth-- }()
	switch c.Value {
	case "is", "where":
		var sels []Selector
		for _, selStr := range splitSelectorList(c.Pseudo) {
			if sel, ok := parseSelector(selStr, b); ok && !hasPseudoElement(sel) {
				sels = append(sels, sel)
			}
		}
		c.compiled = &pseudoCompiled{sels: sels}
	case "not", "host", "host-context":
		var sels []Selector
		for _, selStr := range splitSelectorList(c.Pseudo) {
			if sel, ok := parseSelector(selStr, b); ok {
				sels = append(sels, sel)
			}
		}
		c.compiled = &pseudoCompiled{sels: sels}
	case "has":
		c.compiled = &pseudoCompiled{has: compileHasArgs(c.Pseudo, b)}
	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
		if _, of := splitNthOf(c.Pseudo); len(of) > 0 {
			pc := &pseudoCompiled{hasNth: true}
			pc.nthExpr, _ = splitNthOf(c.Pseudo)
			for _, selStr := range of {
				if sel, ok := parseSelector(selStr, b); ok {
					pc.of = append(pc.of, sel)
				}
			}
			c.compiled = pc
		}
	}
}

func compileHasArgs(arg string, b *selBudget) []hasArg {
	var out []hasArg
	for _, selStr := range splitSelectorList(arg) {
		selStr = strings.TrimSpace(selStr)
		if selStr == "" {
			continue
		}
		combinator := byte(' ')
		rest := selStr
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
		if rest == "" {
			continue
		}
		if sel, ok := parseSelector(rest, b); ok {
			out = append(out, hasArg{combinator: combinator, sel: sel})
		}
	}
	return out
}

type ConditionType uint8

const (
	CondUniversal ConditionType = iota
	CondType
	CondClass
	CondID
	CondAttr
	CondPseudoClass
	CondPseudoElement
)

func (s Selector) Specificity() (a, b, c int) {
	for _, part := range s.Parts {
		for _, cond := range part.Conditions {
			switch cond.Type {
			case CondID:
				a++
			case CondClass, CondAttr:
				b++
			case CondPseudoClass:
				if cond.Value == "where" {
					continue
				}
				if cond.Value == "is" || cond.Value == "not" || cond.Value == "host" {
					if cond.Value == "host" {
						b++
					}
					var sels []Selector
					if cond.compiled != nil {
						sels = cond.compiled.sels
					} else if cond.Pseudo != "" {
						for _, selStr := range splitSelectorList(cond.Pseudo) {
							sels = append(sels, ParseSelector(selStr))
						}
					}
					maxA, maxB, maxC := 0, 0, 0
					for _, sel := range sels {
						sa, sb, sc := sel.Specificity()
						if CompareSpecificity(sa, sb, sc, maxA, maxB, maxC) > 0 {
							maxA, maxB, maxC = sa, sb, sc
						}
					}
					a += maxA
					b += maxB
					c += maxC
					continue
				}
				if cond.Value == "has" {
					var args []hasArg
					if cond.compiled != nil && len(cond.compiled.has) > 0 {
						args = cond.compiled.has
					} else if cond.Pseudo != "" {
						args = compileHasArgs(cond.Pseudo, &selBudget{})
					}
					maxA, maxB, maxC := 0, 0, 0
					for _, arg := range args {
						sa, sb, sc := arg.sel.Specificity()
						if CompareSpecificity(sa, sb, sc, maxA, maxB, maxC) > 0 {
							maxA, maxB, maxC = sa, sb, sc
						}
					}
					a += maxA
					b += maxB
					c += maxC
					continue
				}
				b++
				switch cond.Value {
				case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
					if _, of := splitNthOf(cond.Pseudo); len(of) > 0 {
						maxA, maxB, maxC := 0, 0, 0
						for _, selStr := range of {
							sel := ParseSelector(selStr)
							sa, sb, sc := sel.Specificity()
							if CompareSpecificity(sa, sb, sc, maxA, maxB, maxC) > 0 {
								maxA, maxB, maxC = sa, sb, sc
							}
						}
						a += maxA
						b += maxB
						c += maxC
					}
				}
			case CondType:
				c++
			case CondPseudoElement:
				c++
				if cond.Value == "slotted" {
					sa, sb, sc := ParseSelector(strings.TrimSpace(cond.Pseudo)).Specificity()
					a += sa
					b += sb
					c += sc
				}
			}
		}
	}
	return
}

func CompareSpecificity(a1, b1, c1, a2, b2, c2 int) int {
	if a1 != a2 {
		if a1 > a2 {
			return 1
		}
		return -1
	}
	if b1 != b2 {
		if b1 > b2 {
			return 1
		}
		return -1
	}
	if c1 != c2 {
		if c1 > c2 {
			return 1
		}
		return -1
	}
	return 0
}

type selBudget struct {
	depth      int
	work       int
	inHas      bool
	strict     bool
	namespaces map[string]string
}

const (
	maxSelectorDepth = 32
	maxSelectorWork  = 1 << 14
)

func (b *selBudget) attrNamespace(prefix string) string {
	switch prefix {
	case "", "|":
		return ""
	case "*":
		return "*"
	}
	if b == nil || b.namespaces == nil {
		return ""
	}
	return b.namespaces[prefix]
}

func (b *selBudget) typeNamespace(prefix string) string {
	if prefix == "|" || prefix == "*" {
		return b.attrNamespace(prefix)
	}
	if b == nil || b.namespaces == nil {
		return ""
	}
	return b.namespaces[prefix]
}

func (b *selBudget) spend(n int) bool {
	if b == nil {
		return true
	}
	b.work += n
	return b.work <= maxSelectorWork && b.depth <= maxSelectorDepth
}

func ParseSelector(s string) Selector {
	sel, _ := parseSelector(s, &selBudget{})
	return sel
}

func ParseSelectorList(s string) ([]Selector, error) {
	if s == "" {
		return nil, errors.New("css: the provided selector is empty")
	}
	s = stripComments(s)
	s = strings.ReplaceAll(s, "\x00", "\uFFFD")
	alts, ok := splitSelectorListExact(s)
	if !ok || len(alts) == 0 {
		return nil, fmt.Errorf("css: %q is not a valid selector list", s)
	}
	out := make([]Selector, 0, len(alts))
	for _, alt := range alts {
		sel, ok := parseSelector(alt, &selBudget{})
		if !ok {
			return nil, fmt.Errorf("css: %q is not a valid selector", s)
		}
		out = append(out, sel)
	}
	return out, nil
}

func ParseSelectorListStrict(s string) ([]Selector, error) {
	if s == "" {
		return nil, errors.New("css: the provided selector is empty")
	}
	s = stripComments(s)
	alts, ok := splitSelectorListExact(s)
	if !ok || len(alts) == 0 {
		return nil, fmt.Errorf("css: %q is not a valid selector list", s)
	}
	out := make([]Selector, 0, len(alts))
	for _, alt := range alts {
		sel, ok := parseSelector(alt, &selBudget{strict: true})
		if !ok {
			return nil, fmt.Errorf("css: %q is not a valid selector", s)
		}
		out = append(out, sel)
	}
	return out, nil
}

func trimSelectorWhitespace(s string) string {
	return strings.Trim(s, " \t\n\r\f")
}

func parseSelector(s string, b *selBudget) (Selector, bool) {
	if !b.spend(len(s)) {
		return Selector{}, false
	}
	s = trimSelectorWhitespace(s)
	if s == "" {
		return Selector{}, false
	}

	var parts []SelectorPart
	var current SelectorPart
	lastPseudoElement := ""
	i := 0
	ok := true

	for i < len(s) {
		skipSpace := false
		for i < len(s) && isCSSWhitespace(s[i]) {
			skipSpace = true
			i++
		}

		if i >= len(s) {
			break
		}

		combinator := byte(0)
		if skipSpace && len(current.Conditions) > 0 {
			combinator = ' '
		}

		if i < len(s) {
			switch s[i] {
			case '>', '+', '~':
				if len(current.Conditions) == 0 || lastPseudoElement != "" {
					ok = false
				}
				combinator = s[i]
				i++
				for i < len(s) && isCSSWhitespace(s[i]) {
					i++
				}
			}
		}

		if i >= len(s) {
			ok = false
			break
		}

		if combinator != 0 && len(current.Conditions) > 0 {
			if lastPseudoElement != "" {
				ok = false
			}
			parts = append(parts, current)
			current = SelectorPart{Combinator: combinator}
			lastPseudoElement = ""
		}

		condStart := i
		cond, newI := parseCondition(s, i, b)
		if newI == i {
			ok = false
			break
		}
		i = newI
		if (cond.Type == CondType || cond.Type == CondUniversal) && len(current.Conditions) > 0 {
			ok = false
		}
		if !validCondition(cond, s[condStart:newI], b) {
			ok = false
		}
		if ok && b != nil && b.strict && lastPseudoElement == "part" && cond.Type == CondPseudoClass &&
			(cond.Value == "is" || cond.Value == "where") {
			for _, nested := range splitSelectorList(cond.Pseudo) {
				nested = strings.TrimSpace(nested)
				inner, innerOK := parseSelector(nested, b)
				if !innerOK || len(inner.Parts) != 1 || selectorHasNonPseudoClass(inner) {
					ok = false
					break
				}
			}
		}
		if lastPseudoElement != "" && cond.Type == CondPseudoClass {
			if lastPseudoElement == "slotted" || cond.Value == "state" && lastPseudoElement != "part" || cond.Value == "has" {
				ok = false
			}
		}
		if lastPseudoElement != "" && (strings.HasPrefix(lastPseudoElement, "-webkit-") || lastPseudoElement == "slotted" || (b != nil && b.strict && lastPseudoElement != "part")) && cond.Type == CondPseudoElement {
			ok = false
		}
		if cond.Type == CondPseudoElement {
			lastPseudoElement = strings.ToLower(cond.Value)
		}
		current.Conditions = append(current.Conditions, cond)
	}

	if len(current.Conditions) > 0 {
		parts = append(parts, current)
	}

	return Selector{Parts: parts}, ok
}
