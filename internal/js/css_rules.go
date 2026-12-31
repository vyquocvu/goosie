package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) wrapCSSStyleRule(view *cachedCSSRules, index int) *goja.Object {
	return r.wrapCSSRuleAtPath(view, []int{index})
}

func (r *Runtime) wrapCSSRuleAtPath(view *cachedCSSRules, path []int) *goja.Object {
	obj := r.vm.NewObject()
	_ = obj.SetPrototype(r.cssStyleRuleProto)
	if r.cssRuleWrappers == nil {
		r.cssRuleWrappers = make(map[*goja.Object]cssRuleInfo)
	}
	info := cssRuleInfo{view: view, index: path[0], path: append([]int(nil), path...)}
	if view != nil {
		info.owner = view.owner
	}
	if rule, ok := info.rule(); ok && rule.Media != nil {
		if r.cssMediaRuleProto != nil {
			_ = obj.SetPrototype(r.cssMediaRuleProto)
		}
	} else if rule, ok := info.rule(); ok && rule.Import != nil {
		if r.cssImportRuleProto != nil {
			_ = obj.SetPrototype(r.cssImportRuleProto)
		}
		info.importState = &cssImportRuleState{}
	} else if rule, ok := info.rule(); ok && rule.FeatureValues != nil || ok && rule.FeatureValuesRule != nil {
		_ = obj.SetPrototype(r.cssFontFeatureValuesRuleProto)
		r.installFontFeatureValueMaps(obj, rule)
	} else if rule, ok := info.rule(); ok && isNamespaceCSSRule(rule) {
		_ = obj.SetPrototype(r.cssRuleProto)
		prefix, uri := parseCSSNamespaceAtRule(rule.AtRule)
		_ = obj.Set("prefix", prefix)
		_ = obj.Set("namespaceURI", uri)
		_ = obj.DefineDataPropertySymbol(goja.SymToStringTag, r.vm.ToValue("CSSNamespaceRule"), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	} else if rule, ok := info.rule(); ok && rule.FontPalette != nil {
		_ = obj.SetPrototype(r.cssFontPaletteValuesRuleProto)
	} else if rule, ok := info.rule(); ok && isFontFaceCSSRule(rule) {
		if r.cssFontFaceRuleProto != nil {
			_ = obj.SetPrototype(r.cssFontFaceRuleProto)
		}
	}
	r.cssRuleWrappers[obj] = info
	return obj
}

type cssRuleInfo struct {
	owner       *dom.Node
	view        *cachedCSSRules
	index       int
	path        []int
	importState *cssImportRuleState
}

func (i cssRuleInfo) rulePath() []int {
	if len(i.path) > 0 {
		return i.path
	}
	return []int{i.index}
}

func (i cssRuleInfo) rulePtr() *css.Rule {
	if i.view == nil {
		return nil
	}
	path := i.rulePath()
	rules := i.view.parsed
	var current *css.Rule
	for depth, index := range path {
		if index < 0 || index >= len(rules) {
			return nil
		}
		current = &rules[index]
		if depth < len(path)-1 {
			if current.Media == nil {
				return nil
			}
			rules = current.Media.Rules
		}
	}
	return current
}

func (i cssRuleInfo) rule() (css.Rule, bool) {
	rule := i.rulePtr()
	if rule == nil {
		return css.Rule{}, false
	}
	return *rule, true
}

func (i cssRuleInfo) sheetObject() *goja.Object {
	if i.view == nil {
		return nil
	}
	return i.view.object
}

func (r *Runtime) cssRuleInfoOf(value goja.Value) (cssRuleInfo, bool) {
	obj, ok := value.(*goja.Object)
	if !ok {
		return cssRuleInfo{}, false
	}
	info, ok := r.cssRuleWrappers[obj]
	return info, ok
}

func (r *Runtime) requireCSSRuleInfo(value goja.Value) cssRuleInfo {
	info, ok := r.cssRuleInfoOf(value)
	if !ok {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	return info
}

func (r *Runtime) cssomRuleArgument(value goja.Value) string {
	if value == nil {
		return "undefined"
	}
	if _, isSymbol := value.(*goja.Symbol); isSymbol {
		panic(r.vm.NewTypeError("Cannot convert a Symbol value to a string"))
	}
	return value.String()
}

func (r *Runtime) cssomUnsignedLong(value goja.Value) uint32 {
	if value == nil {
		return 0
	}
	if _, isSymbol := value.(*goja.Symbol); isSymbol {
		panic(r.vm.NewTypeError("Cannot convert a Symbol value to a number"))
	}
	return uint32(value.ToInteger())
}

func (r *Runtime) ruleStyleDeclarationOf(value goja.Value) (*ruleStyleDeclaration, bool) {
	obj, ok := value.(*goja.Object)
	if !ok || r.ruleStyleDeclarations == nil {
		return nil, false
	}
	decl, ok := r.ruleStyleDeclarations[obj]
	return decl, ok
}

func (r *Runtime) ruleStyleDeclaration(ruleWrapper *goja.Object) *goja.Object {
	if r.ruleStyleObjects == nil {
		r.ruleStyleObjects = make(map[*goja.Object]*goja.Object)
	}
	if obj := r.ruleStyleObjects[ruleWrapper]; obj != nil {
		return obj
	}
	decl := &ruleStyleDeclaration{runtime: r, ruleWrapper: ruleWrapper}
	obj := r.vm.NewDynamicObject(decl)
	if r.ruleStyleDeclarations == nil {
		r.ruleStyleDeclarations = make(map[*goja.Object]*ruleStyleDeclaration)
	}
	r.ruleStyleDeclarations[obj] = decl
	if info, ok := r.cssRuleWrappers[ruleWrapper]; ok {
		if rule, ok := info.rule(); ok && isFontFaceCSSRule(rule) && r.cssFontFaceDescriptorsProto != nil {
			_ = obj.SetPrototype(r.cssFontFaceDescriptorsProto)
		} else if r.cssStyleDeclarationProto != nil {
			_ = obj.SetPrototype(r.cssStyleDeclarationProto)
		}
	} else if r.cssStyleDeclarationProto != nil {
		_ = obj.SetPrototype(r.cssStyleDeclarationProto)
	}
	r.ruleStyleObjects[ruleWrapper] = obj
	return obj
}

func (r *Runtime) setCSSStyleRuleSelector(this goja.Value, value string) {
	info := r.requireCSSRuleInfo(this)
	rule, ok := info.rule()
	if !ok || info.view == nil {
		return
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		panic(r.domError("SyntaxError", "Failed to set the 'selectorText' property on 'CSSStyleRule': The selector provided is invalid."))
	}
	if _, err := css.ParseSelectorList(trimmed); err != nil {
		lower := strings.ToLower(trimmed)
		if !strings.Contains(lower, ":is(") && !strings.Contains(lower, ":where(") {
			panic(r.domError("SyntaxError", "Failed to set the 'selectorText' property on 'CSSStyleRule': The selector provided is invalid."))
		}
	}
	parsed := css.Parse(trimmed + " {}")
	if len(parsed.Rules) != 1 || len(parsed.Rules[0].SelectorStrs) == 0 {
		panic(r.domError("SyntaxError", "Failed to set the 'selectorText' property on 'CSSStyleRule': The selector provided is invalid."))
	}
	replacement := cssRuleSelectorText(parsed.Rules[0]) + " { " + cssRuleDeclarationText(rule.Declarations) + " }"
	text, ok := mutateCSSOMRuleTextAtPath(info.view.effective, info.rulePath(), replacement, false)
	if !ok {
		return
	}
	r.admitCSSOMText(text)
	info.view.effective = text
	info.view.parsed = cssRulesForCSSOM(text)
	r.notifyCSSOMChange(info.view)
}

func isNamespaceCSSRule(rule css.Rule) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(rule.AtRule)), "@namespace ")
}

func parseCSSNamespaceAtRule(atRule string) (string, string) {
	s := strings.TrimSpace(atRule)
	if len(s) < 11 || !strings.EqualFold(s[:10], "@namespace") {
		return "", ""
	}
	s = strings.TrimSpace(s[10:])
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return "", ""
	}
	prefix := ""
	rawURI := fields[0]
	if len(fields) >= 2 {
		prefix = fields[0]
		rawURI = strings.Join(fields[1:], " ")
	}
	rawURI = strings.TrimSpace(rawURI)
	if len(rawURI) >= 5 && strings.EqualFold(rawURI[:4], "url(") && strings.HasSuffix(rawURI, ")") {
		rawURI = strings.TrimSpace(rawURI[4 : len(rawURI)-1])
	}
	if len(rawURI) >= 2 && ((rawURI[0] == '"' && rawURI[len(rawURI)-1] == '"') || (rawURI[0] == '\'' && rawURI[len(rawURI)-1] == '\'')) {
		rawURI = rawURI[1 : len(rawURI)-1]
	}
	return prefix, rawURI
}

func decodeSelectorHexEscapes(selector string) string {
	if !strings.ContainsRune(selector, '\\') {
		return selector
	}
	var b strings.Builder
	b.Grow(len(selector))
	var quote byte
	inTypeIdent := true
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if quote != 0 {
			b.WriteByte(ch)
			if ch == '\\' && i+1 < len(selector) {
				i++
				b.WriteByte(selector[i])
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			inTypeIdent = false
			b.WriteByte(ch)
			continue
		}
		if ch == '\\' {
			if r, next, ok := consumeCSSHexEscape(selector, i); ok && r > 0x7f {
				b.WriteRune(r)
				i = next - 1
				continue
			}
			b.WriteByte(ch)
			if i+1 < len(selector) {
				i++
				b.WriteByte(selector[i])
			}
			continue
		}
		if ch == ' ' || ch == '>' || ch == '+' || ch == '~' || ch == ',' || ch == '(' {
			inTypeIdent = true
			b.WriteByte(ch)
			continue
		}
		if ch == '.' || ch == '#' || ch == '[' || ch == ':' {
			inTypeIdent = false
			b.WriteByte(ch)
			continue
		}
		if inTypeIdent && ch >= 'A' && ch <= 'Z' {
			b.WriteByte(ch + ('a' - 'A'))
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func cssRuleSelectorText(rule css.Rule) string {
	parts := make([]string, len(rule.SelectorStrs))
	for i, part := range rule.SelectorStrs {
		parts[i] = decodeSelectorHexEscapes(normalizeWebkitPseudoElements(canonicalizeNth(canonicalSelectorAtoms(canonicalSelectorCombinators(normalizeSelectorFunctionWhitespace(part))))))
	}
	return strings.Join(parts, ", ")
}

func canonicalizeNth(selector string) string {
	names := []string{"nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type"}
	var out []byte
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if ch != ':' || i+1 >= len(selector) || selector[i+1] == ':' {
			out = append(out, ch)
			continue
		}
		matched := ""
		for _, name := range names {
			if len(selector) >= i+1+len(name) && strings.EqualFold(selector[i+1:i+1+len(name)], name) {
				matched = name
				break
			}
		}
		if matched == "" {
			out = append(out, ch)
			continue
		}
		open := i + 1 + len(matched)
		if open >= len(selector) || selector[open] != '(' {
			out = append(out, ch)
			continue
		}
		depth := 0
		end := -1
		for j := open; j < len(selector); j++ {
			if selector[j] == '(' {
				depth++
			} else if selector[j] == ')' {
				depth--
				if depth == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 {
			out = append(out, ch)
			continue
		}
		inner := selector[open+1 : end]
		if canonical, ok := css.CanonicalNth(strings.TrimSpace(inner)); ok {
			out = append(out, []byte(":"+matched+"("+canonical+")")...)
			i = end
			continue
		}
		out = append(out, selector[i:end+1]...)
		i = end
	}
	return string(out)
}

func normalizeWebkitPseudoElements(selector string) string {
	lower := strings.ToLower(selector)
	idx := strings.Index(lower, "::-webkit-")
	for idx >= 0 {
		start := idx + len("::-")
		end := start
		for end < len(selector) {
			if selector[end] == '\\' && end+1 < len(selector) {
				end += 2
				continue
			}
			if !isIdentByte(selector[end]) {
				break
			}
			end++
		}
		selector = selector[:start] + strings.ToLower(selector[start:end]) + selector[end:]
		idx = strings.Index(strings.ToLower(selector[end:]), "::-webkit-")
		if idx >= 0 {
			idx += end
		}
	}
	return selector
}

func canonicalSelectorAtoms(selector string) string {
	out := make([]byte, 0, len(selector))
	rawSpans := partInvalidArgumentSpans(selector)
	var quote byte
	escaped := false
	compoundStart := true
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			out = append(out, ch)
			escaped = true
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			continue
		}
		if ch == '[' {
			end := i + 1
			var innerQuote byte
			var innerEscape bool
			for end < len(selector) {
				c := selector[end]
				if innerEscape {
					innerEscape = false
				} else if c == '\\' {
					innerEscape = true
				} else if innerQuote != 0 {
					if c == innerQuote {
						innerQuote = 0
					}
				} else if c == '\'' || c == '"' {
					innerQuote = c
				} else if c == ']' {
					break
				}
				end++
			}
			if end < len(selector) {
				if offsetInSpans(rawSpans, i) {
					out = append(out, selector[i:end+1]...)
				} else {
					out = append(out, canonicalAttributeSelector(selector[i+1:end])...)
				}
				i = end
				compoundStart = false
				continue
			}
		}
		if ch == ',' {
			for len(out) > 0 && out[len(out)-1] == ' ' && (len(out) < 2 || out[len(out)-2] != ',') {
				out = out[:len(out)-1]
			}
			out = append(out, ',', ' ')
			for i+1 < len(selector) && selector[i+1] == ' ' {
				i++
			}
			compoundStart = true
			continue
		}
		if ch == '*' && i+2 < len(selector) && selector[i+1] == '|' && selector[i+2] == '*' {
			if compoundStart {
				if i+3 < len(selector) && selector[i+3] == ')' {
					out = append(out, '*')
					i += 2
					compoundStart = false
					continue
				}
				i += 2
				continue
			}
			out = append(out, '*')
			i += 2
			compoundStart = false
			continue
		}
		if ch == '*' && compoundStart && i+1 < len(selector) {
			next := selector[i+1]
			if next == ':' || next == '.' || next == '#' || next == '[' {
				continue
			}
		}
		if ch == ' ' || ch == '>' || ch == '+' || ch == '~' || ch == '(' {
			compoundStart = true
		} else if ch != ')' {
			compoundStart = false
		}
		out = append(out, ch)
	}
	return strings.TrimSpace(string(out))
}

func matchingParenEnd(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 < len(s) {
				i++
			}
		case '"', '\'':
			quote := s[i]
			i++
			for i < len(s) && s[i] != quote {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				i++
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func partInvalidArgumentSpans(selector string) [][2]int {
	var spans [][2]int
	afterPart := false
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if ch == '\\' {
			if i+1 < len(selector) {
				i++
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote := ch
			i++
			for i < len(selector) && selector[i] != quote {
				if selector[i] == '\\' && i+1 < len(selector) {
					i++
				}
				i++
			}
			continue
		}
		if ch == '[' {
			for i < len(selector) {
				if selector[i] == '\\' && i+1 < len(selector) {
					i += 2
					continue
				}
				if selector[i] == '\'' || selector[i] == '"' {
					quote := selector[i]
					i++
					for i < len(selector) && selector[i] != quote {
						if selector[i] == '\\' && i+1 < len(selector) {
							i++
						}
						i++
					}
				}
				if i < len(selector) && selector[i] == ']' {
					break
				}
				i++
			}
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' || ch == ',' || ch == '>' || ch == '+' || ch == '~' {
			afterPart = false
			continue
		}
		if ch != ':' {
			continue
		}
		double := i+1 < len(selector) && selector[i+1] == ':'
		j := i + 1
		if double {
			j++
		}
		start := j
		for j < len(selector) {
			if selector[j] == '\\' && j+1 < len(selector) {
				j += 2
				continue
			}
			if !isIdentByte(selector[j]) {
				break
			}
			j++
		}
		name := strings.ToLower(selector[start:j])
		end := -1
		if j < len(selector) && selector[j] == '(' {
			end = matchingParenEnd(selector, j)
		}
		if double {
			if name == "part" {
				afterPart = true
			}
			if end > j {
				i = end
			} else {
				i = j - 1
			}
			continue
		}
		if afterPart && (name == "is" || name == "where") && end > j {
			spans = append(spans, [2]int{j + 1, end})
		}
		if end > j {
			i = end
		} else {
			i = j - 1
		}
	}
	return spans
}

func offsetInSpans(spans [][2]int, offset int) bool {
	for _, span := range spans {
		if offset >= span[0] && offset < span[1] {
			return true
		}
	}
	return false
}

func canonicalAttributeSelector(body string) string {
	b := strings.TrimSpace(body)
	if strings.HasPrefix(b, "|") {
		b = strings.TrimSpace(b[1:])
	}
	opStart, opEnd := -1, -1
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '=':
			opEnd = i + 1
			opStart = i
			if i > 0 && strings.ContainsRune("~|^$*", rune(b[i-1])) {
				opStart = i - 1
			}
		}
		if opEnd >= 0 {
			break
		}
	}
	if opEnd < 0 {
		return "[" + b + "]"
	}
	name := strings.TrimSpace(b[:opStart])
	op := b[opStart:opEnd]
	rest := strings.TrimSpace(b[opEnd:])
	flag := ""
	if n := len(rest); n >= 2 && (rest[n-2] == ' ' || rest[n-2] == '\t') {
		last := rest[n-1]
		if last == 'i' || last == 'I' || last == 's' || last == 'S' {
			flag = " " + strings.ToLower(string(last))
			rest = strings.TrimSpace(rest[:n-1])
		}
	}
	var value string
	if len(rest) >= 2 && (rest[0] == '"' || rest[0] == '\'') {
		value = css.DecodeEscapes(rest[1 : len(rest)-1])
	} else {
		value = css.DecodeEscapes(rest)
	}
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	return "[" + name + op + "\"" + value + "\"" + flag + "]"
}

func canonicalSelectorCombinators(selector string) string {
	out := make([]byte, 0, len(selector))
	depth := 0
	var quote byte
	escaped := false
	pendingSpace := false
	writePending := func() {
		if pendingSpace && len(out) > 0 && out[len(out)-1] != ' ' {
			out = append(out, ' ')
		}
		pendingSpace = false
	}
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			writePending()
			out = append(out, ch)
			escaped = true
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			writePending()
			quote = ch
			out = append(out, ch)
			continue
		}
		if ch == '(' || ch == '[' {
			writePending()
			depth++
			out = append(out, ch)
			continue
		}
		if ch == ')' || ch == ']' {
			if depth > 0 {
				depth--
			}
			out = append(out, ch)
			continue
		}
		if depth > 0 {
			out = append(out, ch)
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' {
			pendingSpace = true
			continue
		}
		if ch == '>' || ch == '+' || ch == '~' {
			for len(out) > 0 && out[len(out)-1] == ' ' {
				out = out[:len(out)-1]
			}
			if len(out) > 0 {
				out = append(out, ' ')
			}
			out = append(out, ch, ' ')
			pendingSpace = false
			continue
		}
		writePending()
		out = append(out, ch)
	}
	return strings.TrimSpace(string(out))
}
