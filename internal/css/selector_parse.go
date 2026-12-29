package css

import "strings"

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
