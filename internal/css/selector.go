package css

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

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
		if lastPseudoElement != "" && strings.HasPrefix(lastPseudoElement, "-webkit-") && cond.Type == CondPseudoElement {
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

func validCondition(c Condition, raw string, b *selBudget) bool {
	switch c.Type {
	case CondUniversal:
		return c.Namespace == "" || c.Namespace == "*" || c.Namespace == "|"
	case CondType:
		if c.Namespace != "" && c.Namespace != "*" && c.Namespace != "|" && c.NamespaceURI == "" {
			return false
		}
		return validIdent(c.Value)
	case CondID, CondClass:
		if len(raw) < 2 {
			return false
		}
		if c.Type == CondClass && strings.HasSuffix(raw, "-*") {
			return validIdent(raw[1 : len(raw)-1])
		}
		if c.Type == CondClass && strings.HasSuffix(raw, "*") {
			return false
		}
		return validIdent(raw[1:])
	case CondAttr:
		return validAttrCondition(c, raw)
	case CondPseudoClass:
		return validPseudoClass(c, b)
	case CondPseudoElement:
		return validPseudoElement(c, b)
	}
	return true
}

func validIdent(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '-' {
		if len(s) < 2 || (s[1] != '-' && !isIdentStart(s[1]) && !isValidCSSEscapeAt(s, 1)) {
			return false
		}
	} else if !isIdentStart(s[0]) && !isValidCSSEscapeAt(s, 0) {
		return false
	}
	_, end, ok := consumeCSSIdent(s, 0)
	return ok && end == len(s)
}

func isValidCSSEscapeAt(s string, i int) bool {
	return i+1 < len(s) && s[i] == '\\' && s[i+1] != '\n' && s[i+1] != '\r' && s[i+1] != '\f'
}

func consumeCSSIdent(s string, start int) (string, int, bool) {
	var out strings.Builder
	i := start
	for i < len(s) {
		if isIdentChar(s[i]) {
			out.WriteByte(s[i])
			i++
			continue
		}
		if s[i] != '\\' {
			break
		}
		if i+1 >= len(s) {
			out.WriteRune(utf8.RuneError)
			i++
			continue
		}
		if s[i+1] == '\n' || s[i+1] == '\r' || s[i+1] == '\f' {
			return out.String(), i, false
		}
		i++
		if isCSSHex(s[i]) {
			begin := i
			for i < len(s) && i-begin < 6 && isCSSHex(s[i]) {
				i++
			}
			value, _ := strconv.ParseUint(s[begin:i], 16, 32)
			r := rune(value)
			if r == 0 || r > utf8.MaxRune || (r >= 0xD800 && r <= 0xDFFF) {
				r = utf8.RuneError
			}
			out.WriteRune(r)
			if i < len(s) && isCSSWhitespace(s[i]) {
				if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
					i++
				}
				i++
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		out.WriteRune(r)
		i += size
	}
	return out.String(), i, true
}

func isCSSHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func isCSSWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func trimAttrValueWhitespace(val string) string {
	val = strings.TrimLeft(val, " \t\r\n")
	for len(val) > 0 && (val[len(val)-1] == ' ' || val[len(val)-1] == '\t' || val[len(val)-1] == '\r' || val[len(val)-1] == '\n') {
		backslashes := 0
		for j := len(val) - 2; j >= 0 && val[j] == '\\'; j-- {
			backslashes++
		}
		if backslashes%2 == 1 {
			break
		}
		val = val[:len(val)-1]
	}
	return val
}

func validAttrCondition(c Condition, raw string) bool {
	if c.Namespace != "" && c.Namespace != "*" && c.NamespaceURI == "" {
		return false
	}
	if !validIdent(c.Attr) {
		return false
	}
	if c.Op == "" {
		return true
	}
	inner := strings.TrimSpace(raw)
	inner = strings.TrimPrefix(inner, "[")
	if end := attrConditionEnd(inner, 0); end < len(inner) {
		inner = inner[:end]
	}
	eq := strings.IndexByte(inner, '=')
	if eq < 0 || eq+1 > len(inner) {
		return false
	}
	val := inner[eq+1:]
	_, _, _, ok := parseAttrValueAndModifier(val)
	return ok
}

func validUnquotedAttrValue(val string) bool {
	if val == "" {
		return false
	}
	runes := []rune(val)
	escaped := false
	for i, r := range runes {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if unicode.IsSpace(r) || r == '"' || r == '\'' || r == '(' || r == ')' || r == ']' || r == ',' {
			return false
		}
		if i == 0 {
			if r == '-' {
				if len(runes) < 2 || runes[1] >= '0' && runes[1] <= '9' {
					return false
				}
				continue
			}
			if !(unicode.IsLetter(r) || r == '_' || r > 127 || r == '\\') {
				return false
			}
			continue
		}
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r > 127) {
			return false
		}
	}
	return !escaped
}

func validPseudoClass(c Condition, b *selBudget) bool {
	switch strings.ToLower(c.Value) {
	case "first-child", "last-child", "only-child", "first-of-type",
		"last-of-type", "only-of-type", "root", "empty",
		"link", "any-link", "visited", "active", "focus-visible",
		"hover", "focus", "focus-within", "scope", "popover-open",
		"checked", "disabled", "enabled", "placeholder-shown",
		"modal", "defined", "target", "valid", "invalid", "required",
		"optional", "read-only", "read-write", "default", "indeterminate",
		"in-range", "out-of-range", "open", "picture-in-picture",
		"fullscreen", "autofill", "user-invalid", "user-valid", "current",
		"past", "future", "active-view-transition":
		return true
	case "host":
		if strings.TrimSpace(c.Pseudo) == "" {
			return true
		}
		alts, ok := splitSelectorListExact(c.Pseudo)
		if !ok || len(alts) == 0 {
			return false
		}
		for _, alt := range alts {
			sel, ok := parseSelector(strings.TrimSpace(alt), b)
			if !ok || len(sel.Parts) != 1 {
				return false
			}
			for _, cond := range sel.Parts[0].Conditions {
				if cond.Type == CondPseudoClass && strings.EqualFold(cond.Value, "not") {
					for _, nested := range splitSelectorList(cond.Pseudo) {
						if inner, ok := parseSelector(strings.TrimSpace(nested), b); !ok || len(inner.Parts) != 1 {
							return false
						}
					}
				}
				if b != nil && b.strict && (cond.Value == "is" || cond.Value == "where") {
					for _, nested := range splitSelectorList(cond.Pseudo) {
						nested = strings.TrimSpace(nested)
						if nested == "" {
							return false
						}
						if inner, ok := parseSelector(nested, b); !ok || len(inner.Parts) != 1 {
							return false
						}
					}
				}
			}
		}
		return true
	case "lang", "host-context", "active-view-transition-type":
		return strings.TrimSpace(c.Pseudo) != ""
	case "dir":
		return validIdent(strings.TrimSpace(c.Pseudo))
	case "state":
		return validIdent(strings.TrimSpace(c.Pseudo))
	case "has-slotted":
		if !c.HasArg {
			return true
		}
		if strings.TrimSpace(c.Pseudo) == "" {
			return false
		}
		arg := strings.TrimSpace(c.Pseudo)
		if hasTopLevelChildCombinator(arg) {
			return false
		}
		_, ok := parseSelector(arg, b)
		return ok
	case "not":
		return validSelectorList(c.Pseudo, false, b)
	case "is", "where":
		return validForgivingSelectorList(c.Pseudo, b)
	case "has":
		if b != nil && b.strict && b.inHas {
			return false
		}
		if b == nil {
			return validSelectorList(c.Pseudo, true, nil)
		}
		wasInHas := b.inHas
		b.inHas = true
		ok := validSelectorList(c.Pseudo, true, b)
		b.inHas = wasInHas
		return ok
	case "heading":
		return validHeadingLevels(c.Pseudo, c.HasArg)
	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
		expr, of := splitNthOf(c.Pseudo)
		if _, _, ok := parseNth(strings.TrimSpace(expr)); !ok {
			return false
		}
		if len(of) == 0 {
			return !nthHasOfClause(c.Pseudo)
		}
		return validSelectorList(strings.Join(of, ","), false, b)
	}
	return false
}

func validHeadingLevels(value string, hasArg bool) bool {
	if strings.TrimSpace(value) == "" {
		return !hasArg
	}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return false
		}
		if part[0] == '+' || part[0] == '-' {
			part = part[1:]
		}
		if part == "" {
			return false
		}
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return false
			}
		}
	}
	return true
}

func hasTopLevelChildCombinator(value string) bool {
	depth := 0
	var quote byte
	escaped := false
	for i := 0; i < len(value); i++ {
		ch := value[i]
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
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '>':
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

func validPseudoElement(c Condition, b *selBudget) bool {
	switch strings.ToLower(c.Value) {
	case "before", "after", "first-line", "first-letter", "marker",
		"placeholder", "backdrop", "file-selector-button", "cue",
		"grammar-error", "spelling-error", "target-text", "view-transition",
		"selection":
		return c.Pseudo == ""
	case "slotted":
		if strings.TrimSpace(c.Pseudo) == "" {
			return false
		}
		sel, ok := parseSelector(strings.TrimSpace(c.Pseudo), b)
		if !ok || len(sel.Parts) != 1 {
			return false
		}
		for _, cond := range sel.Parts[0].Conditions {
			if cond.Type == CondPseudoElement {
				return false
			}
		}
		return true
	case "part", "highlight",
		"view-transition-group", "view-transition-image-pair",
		"view-transition-old", "view-transition-new":
		return strings.TrimSpace(c.Pseudo) != ""
	}
	if strings.HasPrefix(strings.ToLower(c.Value), "-webkit-") && len(c.Value) > len("-webkit-") && c.Pseudo == "" {
		return true
	}
	return false
}

func PseudoElementName(token string) (string, bool) {
	name, argument := token, ""
	if open := strings.IndexByte(token, '('); open >= 0 {
		if open+1 >= len(token) || token[len(token)-1] != ')' {
			return "", false
		}
		name, argument = token[:open], token[open+1:len(token)-1]
	}
	name = strings.ToLower(name)
	if !validIdent(name) {
		return "", false
	}
	if !validPseudoElement(Condition{Value: name, Pseudo: argument}, &selBudget{}) {
		return "", false
	}
	return name, true
}

func validSelectorList(s string, relative bool, b *selBudget) bool {
	alts, ok := splitSelectorListExact(s)
	if !ok || len(alts) == 0 {
		return false
	}
	for _, alt := range alts {
		if alt == "" {
			return false
		}
		if relative {
			alt = strings.TrimSpace(alt)
			if alt == "" {
				return false
			}
			if alt[0] == '>' || alt[0] == '+' || alt[0] == '~' {
				alt = strings.TrimSpace(alt[1:])
			}
			if alt == "" {
				return false
			}
		}
		if sel, ok := parseSelector(alt, b); !ok || hasPseudoElement(sel) {
			return false
		}
	}
	return true
}

func validForgivingSelectorList(s string, b *selBudget) bool {
	alts, splitOK := splitSelectorListExact(s)
	if !splitOK {
		return false
	}
	if b == nil || !b.strict {
		return true
	}
	if len(alts) == 0 {
		return false
	}
	for _, alt := range alts {
		alt = strings.TrimSpace(alt)
		if alt == "" {
			return false
		}
		if sel, ok := parseSelector(alt, b); !ok || hasPseudoElement(sel) {
			return false
		}
	}
	return true
}

func selectorHasNonPseudoClass(sel Selector) bool {
	for _, part := range sel.Parts {
		for _, c := range part.Conditions {
			if c.Type != CondPseudoClass {
				return true
			}
		}
	}
	return false
}

func hasPseudoElement(sel Selector) bool {
	for _, part := range sel.Parts {
		for _, c := range part.Conditions {
			if c.Type == CondPseudoElement {
				return true
			}
		}
	}
	return false
}

func nthHasOfClause(arg string) bool {
	for i := 0; i+4 <= len(arg); i++ {
		if arg[i] != ' ' && arg[i] != '\t' && arg[i] != '\n' {
			continue
		}
		j := i + 1
		for j < len(arg) && (arg[j] == ' ' || arg[j] == '\t' || arg[j] == '\n') {
			j++
		}
		if j+2 <= len(arg) && strings.EqualFold(arg[j:j+2], "of") {
			if j+2 == len(arg) || arg[j+2] == ' ' || arg[j+2] == '\t' || arg[j+2] == '\n' {
				return true
			}
		}
	}
	return false
}

func parseAttrValueAndModifier(raw string) (value string, caseInsensitive bool, caseSensitive bool, ok bool) {
	s := raw
	i := 0
	skipAttrWSComments := func() {
		for i < len(s) {
			if isCSSWhitespace(s[i]) {
				i++
				continue
			}
			if i+1 < len(s) && s[i] == '/' && s[i+1] == '*' {
				j := i + 2
				for j+1 < len(s) && !(s[j] == '*' && s[j+1] == '/') {
					j++
				}
				if j+1 >= len(s) {
					i = len(s)
					return
				}
				i = j + 2
				continue
			}
			break
		}
	}
	skipAttrWSComments()
	if i >= len(s) {
		return "", false, false, false
	}
	if s[i] == '"' || s[i] == '\'' {
		end, closed := quotedAttrEnd(s, i)
		if !closed && end != len(s) {
			return "", false, false, false
		}
		innerEnd := end
		if closed {
			innerEnd = end - 1
		}
		value = DecodeEscapes(s[i+1 : innerEnd])
		i = end
	} else {
		start := i
		for i < len(s) {
			if s[i] == '\\' {
				j := i + 1
				if j >= len(s) {
					return "", false, false, false
				}
				if isCSSHex(s[j]) {
					j++
					for k := 0; k < 5 && j < len(s) && isCSSHex(s[j]); k++ {
						j++
					}
					if j < len(s) && isCSSWhitespace(s[j]) {
						// consume one whitespace after hex escape
						j++
					}
					i = j
					continue
				}
				r, size := utf8.DecodeRuneInString(s[j:])
				if r == utf8.RuneError && size <= 1 {
					return "", false, false, false
				}
				if r == '\n' || r == '\r' || r == '\f' {
					return "", false, false, false
				}
				i = j + size
				continue
			}
			if isCSSWhitespace(s[i]) || (i+1 < len(s) && s[i] == '/' && s[i+1] == '*') || s[i] == ']' {
				break
			}
			r, size := utf8.DecodeRuneInString(s[i:])
			if unicode.IsSpace(r) || r == '"' || r == '\'' || r == '(' || r == ')' || r == ',' {
				return "", false, false, false
			}
			if size == 0 {
				return "", false, false, false
			}
			i += size
		}
		if i == start {
			return "", false, false, false
		}
		rawVal := s[start:i]
		if !validUnquotedAttrValue(rawVal) {
			return "", false, false, false
		}
		value = DecodeEscapes(rawVal)
	}
	skipAttrWSComments()
	if i >= len(s) {
		return value, false, false, true
	}
	mod, modEnd, modOK := consumeCSSIdentLike(s, i)
	if !modOK {
		return "", false, false, false
	}
	if len(mod) != 1 {
		return "", false, false, false
	}
	c := mod[0]
	if c != 'i' && c != 'I' && c != 's' && c != 'S' {
		return "", false, false, false
	}
	i = modEnd
	skipAttrWSComments()
	if i != len(s) {
		return "", false, false, false
	}
	return value, c == 'i' || c == 'I', c == 's' || c == 'S', true
}

func consumeCSSIdentLike(s string, i int) (string, int, bool) {
	start := i
	if i >= len(s) {
		return "", start, false
	}
	if i < len(s) && s[i] == '-' {
		// could be ident starting with -
		// but only valid if followed by ident-start or escape; for our use (i/s) not needed
	}
	// parse ident
	j := i
	var b strings.Builder
	// optional leading --
	if j+1 < len(s) && s[j] == '-' && s[j+1] == '-' {
		b.WriteString("--")
		j += 2
	} else if j < len(s) && s[j] == '-' {
		// - followed by ident-start/escape
		if j+1 < len(s) && (isIdentStart(s[j+1]) || s[j+1] == '\\' || s[j+1] == '-') {
			b.WriteByte('-')
			j++
		} else {
			return "", start, false
		}
	}
	if j >= len(s) {
		return "", start, false
	}
	// first char
	if isIdentStart(s[j]) || s[j] > 127 {
		r, size := utf8.DecodeRuneInString(s[j:])
		b.WriteRune(r)
		j += size
	} else if s[j] == '\\' {
		r, nj, ok := consumeCSSEscape(s, j)
		if !ok {
			return "", start, false
		}
		b.WriteRune(r)
		j = nj
	} else {
		return "", start, false
	}
	for j < len(s) {
		if isIdentChar(s[j]) || s[j] > 127 {
			r, size := utf8.DecodeRuneInString(s[j:])
			b.WriteRune(r)
			j += size
			continue
		}
		if s[j] == '\\' {
			r, nj, ok := consumeCSSEscape(s, j)
			if !ok {
				return "", start, false
			}
			b.WriteRune(r)
			j = nj
			continue
		}
		break
	}
	if b.Len() == 0 {
		return "", start, false
	}
	return b.String(), j, true
}

func consumeCSSEscape(s string, i int) (rune, int, bool) {
	// i points at backslash
	if i+1 >= len(s) {
		return 0, i, false
	}
	j := i + 1
	if isCSSHex(s[j]) {
		hex := 0
		k := j
		for k < len(s) && k < j+6 && isCSSHex(s[k]) {
			h := s[k]
			hex <<= 4
			switch {
			case h >= '0' && h <= '9':
				hex += int(h - '0')
			case h >= 'a' && h <= 'f':
				hex += int(h-'a') + 10
			default:
				hex += int(h-'A') + 10
			}
			k++
		}
		if hex == 0 || hex > 0x10FFFF || (hex >= 0xD800 && hex <= 0xDFFF) {
			r := rune('\uFFFD')
			if k < len(s) && isCSSWhitespace(s[k]) {
				k++
				if s[k-1] == '\r' && k < len(s) && s[k] == '\n' {
					k++
				}
			}
			return r, k, true
		}
		r := rune(hex)
		if k < len(s) && isCSSWhitespace(s[k]) {
			// consume one whitespace; CRLF counts as one
			if s[k] == '\r' && k+1 < len(s) && s[k+1] == '\n' {
				k += 2
			} else {
				k++
			}
		}
		return r, k, true
	}
	// not hex, not newline
	r, size := utf8.DecodeRuneInString(s[j:])
	if r == '\n' || r == '\r' || r == '\f' {
		return 0, i, false
	}
	if r == utf8.RuneError && size <= 1 {
		return 0, i, false
	}
	return r, j + size, true
}

func unquoteCSSValue(v string) string {
	if n := len(v); n >= 2 && (v[0] == '"' || v[0] == '\'') && v[n-1] == v[0] && quotedRunEnd(v, 0) == n {
		return DecodeEscapes(v[1 : n-1])
	}
	return DecodeEscapes(v)
}

func quotedAttrEnd(s string, i int) (int, bool) {
	quote := s[i]
	i++
	for i < len(s) {
		if s[i] == '\n' || s[i] == '\r' || s[i] == '\f' {
			return i, false
		}
		if s[i] == '\\' {
			i++
			if i >= len(s) {
				return len(s), false
			}
			if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
				i += 2
				continue
			}
			i++
			continue
		}
		if s[i] == quote {
			return i + 1, true
		}
		i++
	}
	return len(s), false
}

func quotedRunEnd(s string, i int) int {
	quote := s[i]
	i++
	for i < len(s) && s[i] != quote {
		if s[i] == '\\' {
			i++
			if i >= len(s) {
				break
			}
		}
		i++
	}
	if i < len(s) {
		i++
	}
	return i
}

func attrConditionEnd(s string, i int) int {
	for i < len(s) {
		switch c := s[i]; c {
		case '\\':
			i += 2
		case '"', '\'':
			i = quotedRunEnd(s, i)
		case ']':
			return i
		default:
			i++
		}
	}
	return len(s)
}

func parseCondition(s string, i int, b *selBudget) (Condition, int) {
	if i >= len(s) {
		return Condition{}, i
	}

	switch s[i] {
	case '#':
		i++
		value, end, _ := consumeCSSIdent(s, i)
		return Condition{Type: CondID, Value: value}, end

	case '.':
		i++
		value, end, _ := consumeCSSIdent(s, i)
		if end < len(s) && s[end] == '*' {
			start := end
			for end < len(s) && s[end] == '*' {
				end++
			}
			if strings.HasSuffix(value, "-") && end-start == 1 {
				return Condition{Type: CondClass, Value: value, ClassPrefix: true}, end
			}
			return Condition{Type: CondClass, Value: value + s[start:end]}, end
		}
		return Condition{Type: CondClass, Value: value}, end

	case '[':
		i++
		start := i
		end := attrConditionEnd(s, i)
		i = end
		attr := trimAttrValueWhitespace(s[start:i])
		if i < len(s) {
			i++
		}
		ns := ""
		body := attr
		if strings.HasPrefix(body, "*|") {
			ns = "*"
			body = body[2:]
		} else if strings.HasPrefix(body, "|") {
			body = body[1:]
		} else if idx := strings.IndexByte(body, '|'); idx >= 0 && idx+1 < len(body) && body[idx+1] != '=' {
			ns = body[:idx]
			body = body[idx+1:]
		}
		nsURI := b.attrNamespace(ns)
		if eqIdx := strings.IndexAny(body, "=~|^$*"); eqIdx >= 0 {
			name := strings.TrimSpace(body[:eqIdx])
			rest := body[eqIdx:]
			op := "="
			val := rest[1:]
			if len(rest) > 1 && rest[1] == '=' {
				op = rest[:2]
				val = rest[2:]
			}
			valStr, caseInsensitive, caseSensitive, ok := parseAttrValueAndModifier(val)
			if !ok {
				// Keep raw for validation to reject.
				return Condition{Type: CondAttr, Attr: name, Namespace: ns, NamespaceURI: nsURI, Op: op, Value: trimAttrValueWhitespace(val)}, i
			}
			return Condition{Type: CondAttr, Attr: name, Namespace: ns, NamespaceURI: nsURI, Op: op, Value: valStr, CaseInsensitive: caseInsensitive, CaseSensitive: caseSensitive}, i
		}
		body = trimAttrValueWhitespace(body)
		return Condition{Type: CondAttr, Attr: body, Namespace: ns, NamespaceURI: nsURI}, i

	case ':':
		colon := i
		i++
		if i < len(s) && s[i] == ':' {
			i++
			start := i
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				if !isIdentChar(s[i]) {
					break
				}
				i++
			}
			name := s[start:i]
			arg := ""
			if i < len(s) && s[i] == '(' {
				i++
				depth := 1
				argStart := i
				for i < len(s) && depth > 0 {
					if s[i] == '\\' && i+1 < len(s) {
						i += 2
						continue
					}
					if s[i] == '(' {
						depth++
					} else if s[i] == ')' {
						depth--
					}
					if depth > 0 {
						i++
					}
				}
				arg = s[argStart:i]
				if i < len(s) {
					i++
				}
			}
			return Condition{Type: CondPseudoElement, Value: name, Pseudo: arg}, i
		}
		start := i
		for i < len(s) && isIdentChar(s[i]) {
			i++
		}
		name := strings.ToLower(s[start:i])
		if i < len(s) && s[i] == '(' {
			i++
			depth := 1
			argStart := i
			for i < len(s) && depth > 0 {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				if s[i] == '(' {
					depth++
				} else if s[i] == ')' {
					depth--
				}
				if depth > 0 {
					i++
				}
			}
			arg := strings.TrimSpace(s[argStart:i])
			if i < len(s) {
				i++
			}
			cond := Condition{Type: CondPseudoClass, Value: name, Pseudo: arg, HasArg: true}
			if name == "has" && b != nil {
				if b.inHas {
					return Condition{}, colon
				}
				b.inHas = true
				cond.precompile(b)
				b.inHas = false
				return cond, i
			}
			cond.precompile(b)
			return cond, i
		}
		switch name {
		case "before", "after", "first-line", "first-letter":
			return Condition{Type: CondPseudoElement, Value: name}, i
		}
		return Condition{Type: CondPseudoClass, Value: name}, i

	case '*':
		i++
		if i < len(s) && s[i] == '|' {
			i++
			if i < len(s) && s[i] == '*' {
				i++
				return Condition{Type: CondUniversal, Namespace: "*"}, i
			}
			value, end, _ := consumeCSSIdent(s, i)
			return Condition{Type: CondType, Value: value, Namespace: "*"}, end
		}
		return Condition{Type: CondUniversal}, i

	case '|':
		i++
		if i < len(s) && s[i] == '*' {
			i++
			return Condition{Type: CondUniversal, Namespace: "|"}, i
		}
		value, end, _ := consumeCSSIdent(s, i)
		return Condition{Type: CondType, Value: value, Namespace: "|"}, end

	default:
		if isIdentStart(s[i]) || s[i] == '-' || s[i] == '\\' {
			value, end, _ := consumeCSSIdent(s, i)
			if end < len(s) && s[end] == '|' && (end+1 >= len(s) || (s[end+1] != '=' && s[end+1] != '|')) {
				local, next, _ := consumeCSSIdent(s, end+1)
				return Condition{Type: CondType, Value: local, Namespace: value, NamespaceURI: b.typeNamespace(value)}, next
			}
			return Condition{Type: CondType, Value: value}, end
		}
	}

	return Condition{}, i
}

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

func matchesReadWrite(n *dom.Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	if n.Namespace == dom.NSHTML && n.Data == "input" {
		if isDisabled(n) || n.HasAttribute("readonly") {
			return false
		}
		switch strings.ToLower(n.GetAttribute("type")) {
		case "", "text", "search", "url", "tel", "email", "password", "date", "month", "week", "time", "datetime-local", "number":
			return true
		default:
			return false
		}
	}
	if n.Namespace == dom.NSHTML && n.Data == "textarea" {
		return !isDisabled(n) && !n.HasAttribute("readonly")
	}
	return dom.IsContentEditable(n)
}

func isConstraintCandidate(n *dom.Node) bool {
	if !isConstraintControl(n) {
		return false
	}
	if isDisabled(n) || n.HasAttribute("readonly") {
		return false
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Element() && p.Namespace == dom.NSHTML && strings.EqualFold(p.Data, "datalist") {
			return false
		}
	}
	return true
}

func isDefaultCheckedControl(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Namespace != dom.NSHTML || n.Data != "input" {
		return false
	}
	typ := strings.ToLower(n.GetAttribute("type"))
	if typ != "checkbox" && typ != "radio" {
		return false
	}
	return n.HasAttribute("checked")
}

func matchesIndeterminate(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Namespace != dom.NSHTML {
		return false
	}
	switch n.Data {
	case "input":
		return strings.EqualFold(n.GetAttribute("type"), "checkbox") && n.InputIndeterminate
	case "progress":
		return !n.HasAttribute("value")
	}
	return false
}

func isConstraintControl(n *dom.Node) bool {
	if n == nil || n.Namespace != dom.NSHTML {
		return false
	}
	if n.FormAssociatedCustomElement {
		return true
	}
	switch n.Data {
	case "textarea", "select":
		return true
	case "input":
		switch strings.ToLower(n.GetAttribute("type")) {
		case "hidden", "button", "reset", "submit", "image":
			return false
		default:
			return true
		}
	default:
		return false
	}
}

func constraintControlInvalid(n *dom.Node) bool {
	if n.FormAssociatedCustomElement {
		return !n.CustomElementValid
	}
	if n.HasAttribute("disabled") || n.HasAttribute("readonly") {
		return false
	}
	if n.CustomValidityMessage != "" || n.PatternMismatch || n.TypeMismatch || n.RangeUnderflow || n.RangeOverflow || n.StepMismatch || dom.IsTooLong(n) || dom.IsTooShort(n) {
		return true
	}
	if !n.HasAttribute("required") {
		return false
	}
	if n.Data == "input" {
		switch strings.ToLower(n.GetAttribute("type")) {
		case "checkbox":
			return !n.InputChecked()
		case "radio":
			name := n.GetAttribute("name")
			root := n
			for root.Parent != nil {
				root = root.Parent
			}
			checked := false
			_ = root.Walk(func(candidate *dom.Node) bool {
				if candidate.Data == "input" && strings.EqualFold(candidate.GetAttribute("type"), "radio") && candidate.GetAttribute("name") == name && candidate.InputChecked() {
					checked = true
					return false
				}
				return true
			})
			return !checked
		case "file":
			return n.InputFileCount == 0
		}
	}
	value := n.InputControlValue()
	if n.Data == "select" {
		value = ""
		for _, option := range dom.SelectOptions(n) {
			if option.OptionSelected() {
				value = option.GetAttribute("value")
				if value == "" {
					value = strings.TrimSpace(option.TextContent())
				}
				break
			}
		}
	}
	return value == ""
}

func constraintControlInRange(n *dom.Node, outOfRange bool) bool {
	if n == nil {
		return false
	}
	typ := strings.ToLower(n.GetAttribute("type"))
	if !isConstraintControl(n) || isDisabled(n) || n.HasAttribute("readonly") || n.Data != "input" || !isRangeLimitedInputType(typ) {
		return false
	}
	limited, out := false, false
	if typ == "number" {
		minAttr, hasMin := n.GetAttribute("min"), n.HasAttribute("min")
		maxAttr, hasMax := n.GetAttribute("max"), n.HasAttribute("max")
		value, valueErr := strconv.ParseFloat(strings.TrimSpace(n.InputControlValue()), 64)
		if hasMin {
			if minimum, minErr := strconv.ParseFloat(strings.TrimSpace(minAttr), 64); minErr == nil {
				limited = true
				if valueErr == nil && value < minimum {
					out = true
				}
			}
		}
		if hasMax {
			if maximum, maxErr := strconv.ParseFloat(strings.TrimSpace(maxAttr), 64); maxErr == nil {
				limited = true
				if valueErr == nil && value > maximum {
					out = true
				}
			}
		}
	} else {
		limited, out = n.RangeLimited, n.RangeUnderflow || n.RangeOverflow
	}
	if !limited {
		return false
	}
	if outOfRange {
		return out
	}
	return !out
}

func isRangeLimitedInputType(typ string) bool {
	switch typ {
	case "number", "date", "month", "week", "time", "datetime-local":
		return true
	default:
		return false
	}
}

func formHasInvalidControl(form *dom.Node) bool {
	if form == nil {
		return false
	}
	invalid := false
	var walk func(*dom.Node)
	walk = func(parent *dom.Node) {
		for child := parent.FirstChild; child != nil && !invalid; child = child.NextSibling {
			if isConstraintControl(child) && constraintControlInvalid(child) {
				if form.Data == "fieldset" {
					invalid = true
					return
				}
				owner := child
				if id, hasForm := child.GetAttributeNS("", "form"); hasForm && id != "" && child.Doc != nil {
					owner = child.Doc.ElementByID(id)
				} else {
					for ancestor := child.Parent; ancestor != nil; ancestor = ancestor.Parent {
						if ancestor.Data == "form" {
							owner = ancestor
							break
						}
					}
				}
				if owner == form {
					invalid = true
					return
				}
			}
			walk(child)
		}
	}
	walk(form)
	return invalid
}

func matchesDirectionality(n *dom.Node, argument string) bool {
	want := strings.ToLower(strings.TrimSpace(argument))
	if want != "ltr" && want != "rtl" {
		return false
	}
	return n != nil && n.Directionality() == want
}

func matchesChecked(n *dom.Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	switch n.Data {
	case "input":
		typ := strings.ToLower(n.GetAttribute("type"))
		return (typ == "checkbox" || typ == "radio") && n.InputChecked()
	case "option":
		if selectNode := dom.NearestSelect(n); selectNode != nil {
			dom.NormalizeSelectSelectedness(selectNode)
		}
		return n.OptionSelected()
	}
	return false
}

func matchesFocusWithin(n *dom.Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	if IsFocused(n) {
		return true
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.IsTopLayerElement() {
			continue
		}
		if matchesFocusWithin(child) {
			return true
		}
	}
	return false
}

func isDisableable(n *dom.Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	switch n.Data {
	case "button", "fieldset", "input", "optgroup", "option", "select", "textarea":
		return true
	default:
		return n.FormAssociatedCustomElement
	}
}

func isDisabled(n *dom.Node) bool {
	if n == nil || !isDisableable(n) {
		return false
	}
	if n.HasAttribute("disabled") {
		return true
	}
	if dom.IsDisabledByFieldset(n) {
		return true
	}
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		switch n.Data {
		case "option":
			switch parent.Data {
			case "optgroup", "select", "fieldset":
				if parent.HasAttribute("disabled") || dom.IsDisabledByFieldset(parent) {
					return true
				}
			}
		case "optgroup":
			switch parent.Data {
			case "select", "fieldset":
				if parent.HasAttribute("disabled") || dom.IsDisabledByFieldset(parent) {
					return true
				}
			}
		}
	}
	return false
}

func placeholderIsShown(n *dom.Node) bool {
	if n == nil || !n.Element() || !n.HasAttribute("placeholder") {
		return false
	}
	switch n.Data {
	case "input":
		typ := strings.ToLower(n.GetAttribute("type"))
		switch typ {
		case "", "text", "password", "email", "tel", "url", "search", "number":
			return n.InputControlValue() == ""
		default:
			return false
		}
	case "textarea":
		return n.InputControlValue() == ""
	default:
		return false
	}
}

func IsPlaceholderShown(n *dom.Node) bool { return placeholderIsShown(n) }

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

type SiblingIndex struct {
	lists       map[*dom.Node]*siblingList
	shadow      map[*dom.ShadowRoot]*dom.Node
	filt        map[filterKey]*filteredSibs
	hasDesc     map[descCacheKey]bool
	hasCache    map[hasCacheKey]bool
	shadowStyle bool
}

func (ix *SiblingIndex) SetShadowStyle(v bool) {
	if ix != nil {
		ix.shadowStyle = v
	}
}

func (ix *SiblingIndex) InShadowStyle() bool {
	return ix != nil && ix.shadowStyle
}

type elemTypeKey struct {
	ns    string
	local string
}

type siblingList struct {
	elems    []*dom.Node
	pos      map[*dom.Node]int
	tagRank  map[*dom.Node]int
	tagTotal map[elemTypeKey]int
}

type descCacheKey struct {
	parent *dom.Node
	sel    string
}

type hasCacheKey struct {
	anchor   *dom.Node
	compiled *pseudoCompiled
	arg      int32
	shadow   bool
}

type filterKey struct {
	parent *dom.Node
	cond   any
}

type filteredSibs struct {
	rank  []int
	total int
}

func NewSiblingIndex() *SiblingIndex {
	return &SiblingIndex{
		lists:    make(map[*dom.Node]*siblingList),
		shadow:   make(map[*dom.ShadowRoot]*dom.Node),
		filt:     make(map[filterKey]*filteredSibs),
		hasDesc:  make(map[descCacheKey]bool),
		hasCache: make(map[hasCacheKey]bool),
	}
}

func (ix *SiblingIndex) listOf(parent *dom.Node) *siblingList {
	if l, ok := ix.lists[parent]; ok {
		return l
	}
	l := &siblingList{}
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Element() {
			l.elems = append(l.elems, c)
		}
	}
	if len(l.elems) > 8 {
		l.pos = make(map[*dom.Node]int, len(l.elems))
		for i, c := range l.elems {
			l.pos[c] = i + 1
		}
	}
	ix.lists[parent] = l
	return l
}

func (l *siblingList) posOf(n *dom.Node) int {
	if l.pos != nil {
		return l.pos[n]
	}
	for i, c := range l.elems {
		if c == n {
			return i + 1
		}
	}
	return 0
}

func (l *siblingList) tagRankOf(n *dom.Node) (int, int) {
	if len(l.elems) <= 1 {
		return 1, len(l.elems)
	}
	if l.tagRank == nil {
		l.tagRank = make(map[*dom.Node]int, len(l.elems))
		l.tagTotal = make(map[elemTypeKey]int, len(l.elems))
		for _, c := range l.elems {
			key := elementTypeKey(c)
			l.tagTotal[key]++
			l.tagRank[c] = l.tagTotal[key]
		}
	}
	return l.tagRank[n], l.tagTotal[elementTypeKey(n)]
}

func elementTypeKey(n *dom.Node) elemTypeKey {
	namespace := n.NamespaceURI
	if n.Namespace == dom.NSHTML {
		namespace = "http://www.w3.org/1999/xhtml"
	}
	local := n.Data
	if n.Prefix != "" && strings.HasPrefix(local, n.Prefix+":") {
		local = local[len(n.Prefix)+1:]
	}
	return elemTypeKey{ns: namespace, local: local}
}

func (ix *SiblingIndex) filteredOf(parent *dom.Node, key any, filters []Selector) *filteredSibs {
	if key != nil {
		k := filterKey{parent: parent, cond: key}
		if f, ok := ix.filt[k]; ok {
			return f
		}
		f := buildFiltered(ix.listOf(parent), filters, ix)
		ix.filt[k] = f
		return f
	}
	return buildFiltered(ix.listOf(parent), filters, ix)
}

func buildFiltered(l *siblingList, filters []Selector, ix *SiblingIndex) *filteredSibs {
	f := &filteredSibs{rank: make([]int, len(l.elems))}
	for i, c := range l.elems {
		for _, s := range filters {
			if s.MatchesIndexed(c, ix) {
				f.total++
				f.rank[i] = f.total
				break
			}
		}
	}
	return f
}

func nthIndex(n *dom.Node, ofType bool) (index, total int) {
	return nthIndexFiltered(n, ofType, nil)
}

func nthIndexFiltered(n *dom.Node, ofType bool, of []string) (index, total int) {
	var filters []Selector
	for _, selStr := range of {
		filters = append(filters, ParseSelector(selStr))
	}
	return nthIndexFilteredSel(n, ofType, filters, nil, nil)
}

func nthIndexFilteredSel(n *dom.Node, ofType bool, filters []Selector, ix *SiblingIndex, fkey any) (index, total int) {
	if n.Parent == nil {
		if len(filters) == 0 {
			return 1, 1
		}
		for _, f := range filters {
			if f.MatchesIndexed(n, ix) {
				return 1, 1
			}
		}
		return 0, 0
	}
	if ix == nil {
		return nthIndexLive(n, ofType, filters)
	}
	scope := ix.siblingScope(n)
	if scope == nil {
		return 0, 0
	}
	l := ix.listOf(scope)
	if len(filters) == 0 {
		if ofType {
			return l.tagRankOf(n)
		}
		return l.posOf(n), len(l.elems)
	}
	f := ix.filteredOf(scope, fkey, filters)
	p := l.posOf(n)
	if p < 1 || p > len(f.rank) {
		return 0, f.total
	}
	return f.rank[p-1], f.total
}

func shadowSubtreeContains(root, target *dom.Node) bool {
	for node := root; node != nil; node = node.NextSibling {
		if node == target || shadowSubtreeContains(node.FirstChild, target) {
			return true
		}
	}
	return false
}

func shadowRootContaining(n *dom.Node) *dom.ShadowRoot {
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.ShadowRoot != nil && shadowSubtreeContains(parent.ShadowRoot.FirstChild, n) {
			return parent.ShadowRoot
		}
	}
	return nil
}

func siblingScope(n *dom.Node) *dom.Node {
	if n == nil {
		return nil
	}
	if sr := shadowRootContaining(n); sr != nil {
		return &dom.Node{Type: dom.NodeDocumentFragment, Doc: n.Doc, FirstChild: sr.FirstChild, LastChild: sr.LastChild}
	}
	return n.Parent
}

func (ix *SiblingIndex) siblingScope(n *dom.Node) *dom.Node {
	if n == nil {
		return nil
	}
	if sr := shadowRootContaining(n); sr != nil {
		if scope := ix.shadow[sr]; scope != nil {
			return scope
		}
		scope := &dom.Node{Type: dom.NodeDocumentFragment, Doc: n.Doc, FirstChild: sr.FirstChild, LastChild: sr.LastChild}
		if ix.shadow == nil {
			ix.shadow = make(map[*dom.ShadowRoot]*dom.Node)
		}
		ix.shadow[sr] = scope
		return scope
	}
	return n.Parent
}

func nthIndexLive(n *dom.Node, ofType bool, filters []Selector) (index, total int) {
	counts := func(c *dom.Node) bool {
		if !c.Element() || (ofType && elementTypeKey(c) != elementTypeKey(n)) {
			return false
		}
		if len(filters) == 0 {
			return true
		}
		for _, f := range filters {
			if f.Matches(c) {
				return true
			}
		}
		return false
	}
	scope := siblingScope(n)
	if scope == nil {
		if !counts(n) {
			return 0, 0
		}
		return 1, 1
	}
	for c := scope.FirstChild; c != nil; c = c.NextSibling {
		if !counts(c) {
			continue
		}
		total++
		if c == n {
			index = total
		}
	}
	return index, total
}

func parseNth(arg string) (a, b int, ok bool) {
	s := strings.ToLower(strings.TrimSpace(arg))
	switch s {
	case "":
		return 0, 0, false
	case "odd":
		return 2, 1, true
	case "even":
		return 2, 0, true
	}
	i := 0
	sign := 1
	if s[0] == '+' || s[0] == '-' {
		if s[0] == '-' {
			sign = -1
		}
		i++
		if i >= len(s) {
			return 0, 0, false
		}
	}
	hasN := false
	if i < len(s) && s[i] == 'n' {
		a = sign
		i++
		hasN = true
	} else {
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return 0, 0, false
		}
		v, ok := parseNthInt(s[start:i])
		if !ok {
			return 0, 0, false
		}
		a = sign * v
		if i < len(s) && s[i] == 'n' {
			hasN = true
			i++
		} else {
			if strings.TrimSpace(s[i:]) != "" {
				return 0, 0, false
			}
			return 0, a, true
		}
	}
	if !hasN {
		return 0, 0, false
	}
	rest := strings.TrimLeft(s[i:], " \t\r\n")
	if rest == "" {
		return a, 0, true
	}
	bsign := 1
	if rest[0] == '+' || rest[0] == '-' {
		if rest[0] == '-' {
			bsign = -1
		}
		rest = strings.TrimLeft(rest[1:], " \t\r\n")
	} else {
		return 0, 0, false
	}
	start := 0
	for start < len(rest) && rest[start] >= '0' && rest[start] <= '9' {
		start++
	}
	if start == 0 {
		return 0, 0, false
	}
	v, ok := parseNthInt(rest[:start])
	if !ok || strings.TrimSpace(rest[start:]) != "" {
		return 0, 0, false
	}
	return a, bsign * v, true
}

func parseNthInt(value string) (int, bool) {
	const maxNth = int64(1<<31 - 1)
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err == nil {
		if parsed > maxNth {
			parsed = maxNth
		} else if parsed < -maxNth {
			parsed = -maxNth
		}
		return int(parsed), true
	}
	negative := strings.HasPrefix(value, "-")
	digits := strings.TrimPrefix(strings.TrimPrefix(value, "-"), "+")
	if digits == "" {
		return 0, false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	if negative {
		return int(-maxNth), true
	}
	return int(maxNth), true
}

func CanonicalNth(arg string) (string, bool) {
	a, b, ok := parseNth(arg)
	if !ok {
		return "", false
	}
	var out string
	switch a {
	case 0:
		out = strconv.Itoa(b)
	case 1:
		out = "n"
	case -1:
		out = "-n"
	default:
		out = strconv.Itoa(a) + "n"
	}
	if a != 0 {
		if b > 0 {
			out += "+" + strconv.Itoa(b)
		} else if b < 0 {
			out += strconv.Itoa(b)
		}
	}
	return out, true
}

func isFirstElementChild(n *dom.Node) bool {
	if n.Parent == nil {
		return true
	}
	for c := n.Parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Element() {
			return c == n
		}
	}
	return false
}

func isLastElementChild(n *dom.Node) bool {
	if n.Parent == nil {
		return true
	}
	for c := n.Parent.LastChild; c != nil; c = c.PrevSibling {
		if c.Element() {
			return c == n
		}
	}
	return false
}

func splitSelectorList(s string) []string {
	all, _ := splitSelectorListExact(s)
	result := make([]string, 0, len(all))
	for _, sel := range all {
		if sel != "" {
			result = append(result, sel)
		}
	}
	return result
}

func splitSelectorListExact(s string) ([]string, bool) {
	var result []string
	var current strings.Builder
	var closers []byte
	ok := true

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\\' && i+1 < len(s) {
			current.WriteByte(ch)
			i++
			current.WriteByte(s[i])
			continue
		}
		switch ch {
		case '"', '\'':
			end := quotedRunEnd(s, i)
			current.WriteString(s[i:end])
			i = end - 1
		case '(':
			closers = append(closers, ')')
			current.WriteByte(ch)
		case '[':
			closers = append(closers, ']')
			current.WriteByte(ch)
		case ')', ']':
			if len(closers) == 0 || closers[len(closers)-1] != ch {
				ok = false
			} else {
				closers = closers[:len(closers)-1]
			}
			current.WriteByte(ch)
		case ',':
			if len(closers) == 0 {
				result = append(result, trimSelectorWhitespace(current.String()))
				current.Reset()
			} else {
				current.WriteByte(ch)
			}
		default:
			current.WriteByte(ch)
		}
	}
	result = append(result, trimSelectorWhitespace(current.String()))
	return result, ok
}

func SplitSelectorList(s string) []string {
	return splitSelectorList(s)
}

func isDefaultButton(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Namespace != dom.NSHTML {
		return false
	}
	if !isSubmitButtonCandidate(n) {
		return false
	}
	form := formOwnerForDefault(n)
	if form == nil {
		return false
	}
	return firstDefaultButtonInForm(form) == n
}

func isSubmitButtonCandidate(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Namespace != dom.NSHTML {
		return false
	}
	if n.CustomSubmitBehavior {
		return n.FormAssociatedCustomElement
	}
	switch strings.ToLower(n.Data) {
	case "button":
		typ := strings.ToLower(n.GetAttribute("type"))
		return typ == "" || typ == "submit"
	case "input":
		typ := strings.ToLower(n.GetAttribute("type"))
		return typ == "submit" || typ == "image"
	default:
		return false
	}
}

func formOwnerForDefault(n *dom.Node) *dom.Node {
	if n == nil {
		return nil
	}
	if id := n.GetAttribute("form"); id != "" && n.Doc != nil {
		if owner := findElementByID(&n.Doc.Node, id); owner != nil && owner.Element() && strings.EqualFold(owner.Data, "form") {
			return owner
		}
		return nil
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Element() && p.Namespace == dom.NSHTML && strings.EqualFold(p.Data, "form") {
			return p
		}
	}
	return nil
}

func findElementByID(root *dom.Node, id string) *dom.Node {
	if root == nil {
		return nil
	}
	var found *dom.Node
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil || found != nil {
			return
		}
		if node.Element() && node.GetAttribute("id") == id {
			found = node
			return
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
			if found != nil {
				return
			}
		}
	}
	walk(root)
	return found
}

func firstDefaultButtonInForm(form *dom.Node) *dom.Node {
	if form == nil {
		return nil
	}
	var found *dom.Node
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil || found != nil {
			return
		}
		if node.Element() && node != form {
			if isSubmitButtonCandidate(node) && formOwnerForDefault(node) == form {
				found = node
				return
			}
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
			if found != nil {
				return
			}
		}
	}
	walk(form)
	return found
}
