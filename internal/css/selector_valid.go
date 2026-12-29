package css

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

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
