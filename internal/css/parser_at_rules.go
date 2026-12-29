package css

import (
	"strconv"
	"strings"
)

func (p *parser) layerStatementAhead() bool {
	for i := p.pos; i < len(p.input); i++ {
		switch p.input[i] {
		case '"', '\'':
			i = quotedRunEnd(p.input, i) - 1
		case ';':
			return true
		case '{':
			return false
		}
	}
	return false
}

func (p *parser) parseImportRule(sheet *Stylesheet) {
	start := p.pos
	end := importStatementEnd(p.input, start)
	if end < 0 {
		p.pos = len(p.input)
		return
	}
	stmt := p.input[start:end]
	p.pos = end
	imp, ok := parseImportStatement(stmt)
	if !ok {
		return
	}
	if imp.HasSupports && !supportsConditionTrue("("+imp.Supports+")") {
		return
	}
	sheet.Imports = append(sheet.Imports, imp)
}

func (p *parser) parseNamespaceRule(sheet *Stylesheet) {
	p.pos++
	for p.pos < len(p.input) && !isCSSWhitespace(p.input[p.pos]) {
		p.pos++
	}
	start := p.pos
	for p.pos < len(p.input) && p.input[p.pos] != ';' && p.input[p.pos] != '{' {
		if p.input[p.pos] == '"' || p.input[p.pos] == '\'' {
			p.pos = quotedRunEnd(p.input, p.pos)
			continue
		}
		p.pos++
	}
	prelude := strings.TrimSpace(p.input[start:p.pos])
	if p.pos < len(p.input) && p.input[p.pos] == ';' {
		p.pos++
	} else {
		p.skipAtRule()
	}
	prefix, uri, ok := parseNamespacePrelude(prelude)
	if !ok {
		return
	}
	if p.namespaces == nil {
		p.namespaces = make(map[string]string)
	}
	p.namespaces[prefix] = uri
	sheet.Rules = append(sheet.Rules, Rule{AtRule: "@namespace " + prelude})
}

func parseNamespacePrelude(prelude string) (prefix, uri string, ok bool) {
	s := strings.TrimSpace(prelude)
	if s == "" {
		return "", "", false
	}
	if s[0] != '"' && s[0] != '\'' && !strings.HasPrefix(strings.ToLower(s), "url(") {
		id, end, identOK := consumeCSSIdent(s, 0)
		if !identOK || id == "" {
			return "", "", false
		}
		prefix = id
		s = strings.TrimSpace(s[end:])
	}
	if len(s) >= 4 && strings.EqualFold(s[:4], "url(") {
		tok, urlOK := ScanURLAt(s, 0)
		if !urlOK || strings.TrimSpace(s[tok.End:]) != "" {
			return "", "", false
		}
		return prefix, URLPayload(tok), true
	}
	if len(s) > 1 && (s[0] == '"' || s[0] == '\'') {
		end := quotedRunEnd(s, 0)
		if end <= 1 || end > len(s) || s[end-1] != s[0] || strings.TrimSpace(s[end:]) != "" {
			return "", "", false
		}
		return prefix, DecodeEscapes(s[1 : end-1]), true
	}
	return "", "", false
}

func importStatementEnd(s string, start int) int {
	depth := 0
	for j := start; j < len(s); j++ {
		switch s[j] {
		case '"', '\'':
			j = quotedRunEnd(s, j) - 1
		case '\\':
			j++
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				return j + 1
			}
		case '}':
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func parseImportStatement(stmt string) (ImportRule, bool) {
	rest := strings.TrimSpace(stmt[len("@import"):])
	rest = strings.TrimSpace(strings.TrimSuffix(rest, ";"))
	var imp ImportRule
	var remainder string
	if len(rest) >= 4 && strings.EqualFold(rest[:4], "url(") {
		tok, ok := ScanURLAt(rest, 0)
		if !ok {
			return ImportRule{}, false
		}
		imp.Href = URLPayload(tok)
		remainder = strings.TrimSpace(rest[tok.End:])
	} else if len(rest) > 0 && (rest[0] == '"' || rest[0] == '\'') {
		end := quotedRunEnd(rest, 0)
		if end < 2 || end > len(rest) || rest[end-1] != rest[0] {
			return ImportRule{}, false
		}
		imp.Href = DecodeEscapes(rest[1 : end-1])
		remainder = strings.TrimSpace(rest[end:])
	} else {
		return ImportRule{}, false
	}
	if imp.Href == "" {
		return ImportRule{}, false
	}
	s := remainder
	if after, ok := consumeImportKeyword(s, "layer"); ok {
		imp.HasLayer = true
		s = strings.TrimSpace(after)
		if strings.HasPrefix(s, "(") {
			close := importParenEnd(s, 0)
			if close < 0 {
				return ImportRule{}, false
			}
			imp.Layer = strings.TrimSpace(s[1 : close-1])
			s = strings.TrimSpace(s[close:])
		}
	}
	if after, ok := consumeImportKeyword(s, "supports"); ok {
		s = strings.TrimSpace(after)
		if !strings.HasPrefix(s, "(") {
			return ImportRule{}, false
		}
		close := importParenEnd(s, 0)
		if close < 0 {
			return ImportRule{}, false
		}
		imp.HasSupports = true
		imp.Supports = strings.TrimSpace(s[1 : close-1])
		s = strings.TrimSpace(s[close:])
	}
	imp.Media = strings.TrimSpace(s)
	return imp, true
}

func consumeImportKeyword(s, keyword string) (string, bool) {
	if len(s) < len(keyword) || !strings.EqualFold(s[:len(keyword)], keyword) {
		return s, false
	}
	if len(s) > len(keyword) {
		c := s[len(keyword)]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '(' {
			return s, false
		}
	}
	return s[len(keyword):], true
}

func importParenEnd(s string, start int) int {
	depth := 0
	for j := start; j < len(s); j++ {
		switch s[j] {
		case '"', '\'':
			j = quotedRunEnd(s, j) - 1
		case '\\':
			j++
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return j + 1
			}
		}
	}
	return -1
}

func (p *parser) parseLayerRule(sheet *Stylesheet) {
	p.pos++
	for p.pos < len(p.input) && p.input[p.pos] != ' ' && p.input[p.pos] != '\t' && p.input[p.pos] != '\n' && p.input[p.pos] != '\r' && p.input[p.pos] != '{' && p.input[p.pos] != ';' {
		p.pos++
	}
	p.skipWhitespace()
	preludeStart := p.pos
	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' {
		p.pos++
	}
	if p.pos >= len(p.input) {
		return
	}
	prelude := strings.TrimSpace(p.input[preludeStart:p.pos])
	if p.input[p.pos] == ';' {
		p.pos++
		if prelude != "" {
			parts := strings.Split(prelude, ",")
			for _, part := range parts {
				name := strings.TrimSpace(part)
				if name != "" {
					if p.currentLayer != "" {
						name = p.currentLayer + "." + name
					}
					sheet.Layers = append(sheet.Layers, name)
				}
			}
		}
		return
	}
	p.pos++
	layerName := prelude
	if layerName == "" {
		p.anonLayerCount++
		layerName = "anon#" + strconv.Itoa(p.anonLayerCount)
	} else if p.currentLayer != "" {
		layerName = p.currentLayer + "." + layerName
	}
	bodyStart := p.pos
	depth := 1
	for p.pos < len(p.input) && depth > 0 {
		switch p.input[p.pos] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				break
			}
		}
		if depth == 0 {
			break
		}
		p.pos++
	}
	body := p.input[bodyStart:p.pos]
	if p.pos < len(p.input) {
		p.pos++
	}
	inner := &parser{
		input:                 body,
		mediaWidth:            p.mediaWidth,
		darkMode:              p.darkMode,
		highContrast:          p.highContrast,
		currentLayer:          layerName,
		currentContainerQuery: p.currentContainerQuery,
		currentScopeRoot:      p.currentScopeRoot,
		currentScopeLimit:     p.currentScopeLimit,
		anonLayerCount:        p.anonLayerCount,
	}
	inner.parseInto(sheet)
	p.anonLayerCount = inner.anonLayerCount
}

func (p *parser) parseContainerRule(sheet *Stylesheet) {
	p.pos++
	for p.pos < len(p.input) && p.input[p.pos] != ' ' && p.input[p.pos] != '\t' && p.input[p.pos] != '\n' && p.input[p.pos] != '\r' && p.input[p.pos] != '{' && p.input[p.pos] != ';' && p.input[p.pos] != '(' {
		p.pos++
	}
	p.skipWhitespace()
	preludeStart := p.pos
	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' {
		p.pos++
	}
	if p.pos >= len(p.input) {
		return
	}
	if p.input[p.pos] == ';' {
		p.pos++
		return
	}
	prelude := strings.TrimSpace(p.input[preludeStart:p.pos])
	p.pos++
	bodyStart := p.pos
	depth := 1
	for p.pos < len(p.input) && depth > 0 {
		switch p.input[p.pos] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				break
			}
		}
		if depth == 0 {
			break
		}
		p.pos++
	}
	body := p.input[bodyStart:p.pos]
	if p.pos < len(p.input) {
		p.pos++
	}
	cq := prelude
	if p.currentContainerQuery != "" {
		cq = p.currentContainerQuery + " and " + prelude
	}
	inner := &parser{
		input:                 body,
		mediaWidth:            p.mediaWidth,
		darkMode:              p.darkMode,
		highContrast:          p.highContrast,
		currentLayer:          p.currentLayer,
		currentContainerQuery: cq,
		currentScopeRoot:      p.currentScopeRoot,
		currentScopeLimit:     p.currentScopeLimit,
		anonLayerCount:        p.anonLayerCount,
	}
	inner.parseInto(sheet)
	p.anonLayerCount = inner.anonLayerCount
}

func (p *parser) parseScopeRule(sheet *Stylesheet) {
	p.pos++
	for p.pos < len(p.input) && p.input[p.pos] != ' ' && p.input[p.pos] != '\t' && p.input[p.pos] != '\n' && p.input[p.pos] != '\r' && p.input[p.pos] != '{' && p.input[p.pos] != ';' && p.input[p.pos] != '(' {
		p.pos++
	}
	p.skipWhitespace()
	preludeStart := p.pos
	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' {
		p.pos++
	}
	if p.pos >= len(p.input) {
		return
	}
	if p.input[p.pos] == ';' {
		p.pos++
		return
	}
	prelude := strings.TrimSpace(p.input[preludeStart:p.pos])
	p.pos++

	var root, limit string
	open1 := strings.Index(prelude, "(")
	if open1 >= 0 {
		close1 := strings.Index(prelude[open1:], ")")
		if close1 >= 0 {
			close1 += open1
			before := strings.TrimSpace(prelude[:open1])
			if before == "to" {
				limit = strings.TrimSpace(prelude[open1+1 : close1])
			} else {
				root = strings.TrimSpace(prelude[open1+1 : close1])
				rest := strings.TrimSpace(prelude[close1+1:])
				if strings.HasPrefix(rest, "to") {
					rest = strings.TrimSpace(rest[2:])
					open2 := strings.Index(rest, "(")
					if open2 >= 0 {
						close2 := strings.Index(rest[open2:], ")")
						if close2 >= 0 {
							limit = strings.TrimSpace(rest[open2+1 : open2+close2])
						}
					}
				}
			}
		}
	}

	bodyStart := p.pos
	depth := 1
	for p.pos < len(p.input) && depth > 0 {
		switch p.input[p.pos] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				break
			}
		}
		if depth == 0 {
			break
		}
		p.pos++
	}
	body := p.input[bodyStart:p.pos]
	if p.pos < len(p.input) {
		p.pos++
	}

	inner := &parser{
		input:                 body,
		mediaWidth:            p.mediaWidth,
		darkMode:              p.darkMode,
		highContrast:          p.highContrast,
		currentLayer:          p.currentLayer,
		currentContainerQuery: p.currentContainerQuery,
		currentScopeRoot:      root,
		currentScopeLimit:     limit,
		anonLayerCount:        p.anonLayerCount,
	}
	inner.parseInto(sheet)
	p.anonLayerCount = inner.anonLayerCount
}

func (p *parser) atRuleName() string {
	save := p.pos
	p.pos++
	for p.pos < len(p.input) {
		c := p.input[p.pos]
		if c == '{' || c == ';' || c == '(' || c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			break
		}
		p.pos++
	}
	name := strings.ToLower(p.input[save+1 : p.pos])
	p.pos = save
	return name
}

func atRuleCondition(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "@") {
		return text
	}
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '(', '{', ';', ' ', '\t', '\n', '\r':
			return strings.TrimSpace(text[i:])
		}
	}
	return ""
}

func (p *parser) parseMediaRule(sheet *Stylesheet) {
	at := p.pos
	p.pos++
	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' {
		p.pos++
	}
	if p.pos >= len(p.input) {
		return
	}
	if p.input[p.pos] == ';' {
		p.pos++
		return
	}
	cond := atRuleCondition(p.input[at:p.pos])
	p.pos++
	depth := 1
	bodyStart := p.pos
	for p.pos < len(p.input) && depth > 0 {
		switch p.input[p.pos] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				break
			}
		}
		if depth == 0 {
			break
		}
		p.pos++
	}
	body := p.input[bodyStart:p.pos]
	if p.pos < len(p.input) {
		p.pos++
	}
	if p.mediaConditionTrue(cond) {
		inner := &parser{
			input:                 body,
			mediaWidth:            p.mediaWidth,
			darkMode:              p.darkMode,
			highContrast:          p.highContrast,
			currentLayer:          p.currentLayer,
			currentContainerQuery: p.currentContainerQuery,
			currentScopeRoot:      p.currentScopeRoot,
			currentScopeLimit:     p.currentScopeLimit,
			anonLayerCount:        p.anonLayerCount,
			namespaces:            p.namespaces,
		}
		inner.parseInto(sheet)
		p.anonLayerCount = inner.anonLayerCount
	}
}

func (p *parser) parseSupportsRule(sheet *Stylesheet) {
	at := p.pos
	p.pos++
	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' {
		p.pos++
	}
	if p.pos >= len(p.input) {
		return
	}
	if p.input[p.pos] == ';' {
		p.pos++
		return
	}
	cond := atRuleCondition(p.input[at:p.pos])
	p.pos++
	bodyStart := p.pos
	depth := 1
	for p.pos < len(p.input) && depth > 0 {
		switch p.input[p.pos] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				break
			}
		}
		if depth == 0 {
			break
		}
		p.pos++
	}
	body := p.input[bodyStart:p.pos]
	if p.pos < len(p.input) {
		p.pos++
	}
	if supportsConditionTrue(cond) {
		inner := &parser{
			input:                 body,
			mediaWidth:            p.mediaWidth,
			darkMode:              p.darkMode,
			highContrast:          p.highContrast,
			currentLayer:          p.currentLayer,
			currentContainerQuery: p.currentContainerQuery,
			currentScopeRoot:      p.currentScopeRoot,
			currentScopeLimit:     p.currentScopeLimit,
			anonLayerCount:        p.anonLayerCount,
			namespaces:            p.namespaces,
		}
		inner.parseInto(sheet)
		p.anonLayerCount = inner.anonLayerCount
	}
}
