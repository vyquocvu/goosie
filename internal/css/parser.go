package css

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

const defaultMediaViewportWidth float32 = 1280

const mediaDevicePixelRatio float32 = 1

type Declaration struct {
	Property  string
	Value     string
	Parsed    Value
	Important bool
}

type Rule struct {
	Raw               string
	AtRule            string
	FeatureValues     map[string]map[string][]int
	FeatureValuesRule *FontFeatureValuesRule
	Selectors         []Selector
	SelectorStrs      []string
	Declarations      []Declaration
	Layer             string
	ContainerQuery    string
	ScopeRoot         string
	ScopeLimit        string
	StartingStyle     bool
	Import            *ImportRule
	FontPalette       *FontPaletteValuesRule
	Media             *MediaRule
}

type MediaRule struct {
	Condition string
	Rules     []Rule
}

type ImportRule struct {
	Href        string
	Media       string
	Layer       string
	HasLayer    bool
	Supports    string
	HasSupports bool
}

type FontFaceRule struct {
	Declarations []Declaration
	Raw          string
}

type FontFeatureFamily struct {
	Text   string
	Quoted bool
}

type FontFeatureValuesEntry struct {
	Name   string
	Values []int
}

type FontFeatureValuesBlock struct {
	Name    string
	Entries []FontFeatureValuesEntry
}

type FontFeatureValuesRule struct {
	Family   string
	Families []FontFeatureFamily
	Values   map[string]map[string][]int
	Blocks   []FontFeatureValuesBlock
	Raw      string
}

type FontPaletteValuesRule struct {
	Name           string
	FontFamily     string
	BasePalette    string
	OverrideColors string
}

type Stylesheet struct {
	Rules             []Rule
	Imports           []ImportRule
	FontFaces         []FontFaceRule
	FontFeatureValues []FontFeatureValuesRule
	Keyframes         []KeyframesRule
	Layers            []string
	Properties        []dom.PropertyDefinition
	FontPalettes      []FontPaletteValuesRule
}

type MediaOptions struct {
	ViewportWidth float32
	DarkMode      bool
	HighContrast  bool
}

func Parse(input string) *Stylesheet {
	return ParseForViewport(input, defaultMediaViewportWidth)
}

func ParseWithOptions(input string, opts MediaOptions) *Stylesheet {
	vw := opts.ViewportWidth
	if vw <= 0 {
		vw = defaultMediaViewportWidth
	}
	p := &parser{
		input:        stripComments(stripCDATAMarkers(input)),
		mediaWidth:   vw,
		darkMode:     opts.DarkMode,
		highContrast: opts.HighContrast,
		topLevel:     true,
	}
	return p.parse()
}

func ParseForViewport(input string, viewportWidthPx float32) *Stylesheet {
	return ParseWithOptions(input, MediaOptions{ViewportWidth: viewportWidthPx})
}

func stripCDATAMarkers(in string) string {
	if !strings.Contains(in, "<![CDATA[") {
		return in
	}
	s := strings.ReplaceAll(in, "<![CDATA[", " ")
	return strings.ReplaceAll(s, "]]>", " ")
}

func stripComments(in string) string {
	if !strings.Contains(in, "/*") {
		return in
	}
	var b strings.Builder
	b.Grow(len(in))
	for i := 0; i < len(in); {
		c := in[i]
		if c == '\'' || c == '"' {
			quote := c
			b.WriteByte(c)
			i++
			for i < len(in) {
				if in[i] == '\\' && i+1 < len(in) {
					b.WriteByte(in[i])
					b.WriteByte(in[i+1])
					i += 2
					continue
				}
				b.WriteByte(in[i])
				if in[i] == quote {
					i++
					break
				}
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(in) && in[i+1] == '*' {
			end := strings.Index(in[i+2:], "*/")
			if end < 0 {
				break
			}
			i += 2 + end + 2
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func StripComments(in string) string {
	return stripComments(in)
}

type parser struct {
	input                 string
	pos                   int
	mediaWidth            float32
	darkMode              bool
	highContrast          bool
	topLevel              bool
	currentLayer          string
	currentContainerQuery string
	currentScopeRoot      string
	currentScopeLimit     string
	anonLayerCount        int
	namespaces            map[string]string
}

func (p *parser) parse() *Stylesheet {
	sheet := &Stylesheet{}
	p.parseInto(sheet)
	return sheet
}

func (p *parser) parseInto(sheet *Stylesheet) {
	seenOther := false
	for p.pos < len(p.input) {
		p.skipWhitespace()
		if p.pos >= len(p.input) {
			break
		}
		if p.input[p.pos] == '@' {
			atName := p.atRuleName()
			switch atName {
			case "import":
				if p.topLevel && !seenOther {
					p.parseImportRule(sheet)
				} else {
					p.skipAtRule()
				}
			case "namespace":
				p.parseNamespaceRule(sheet)
			case "media":
				seenOther = true
				p.parseMediaRule(sheet)
			case "supports":
				seenOther = true
				p.parseSupportsRule(sheet)
			case "layer":
				if !p.layerStatementAhead() {
					seenOther = true
				}
				p.parseLayerRule(sheet)
			case "container":
				seenOther = true
				p.parseContainerRule(sheet)
			case "scope":
				seenOther = true
				p.parseScopeRule(sheet)
			case "font-face":
				seenOther = true
				p.parseFontFaceRule(sheet)
			case "font-feature-values":
				seenOther = true
				p.parseFontFeatureValuesRule(sheet)
			case "keyframes", "-webkit-keyframes":
				seenOther = true
				p.parseKeyframesRule(sheet)
			case "property":
				seenOther = true
				p.parsePropertyRule(sheet)
			case "font-palette-values":
				seenOther = true
				p.parseFontPaletteValuesRule(sheet)
			case "starting-style":
				seenOther = true
				p.parseStartingStyleRule(sheet)
			default:
				if atName != "charset" {
					seenOther = true
				}
				p.skipAtRule()
			}
			continue
		}
		seenOther = true
		rule, nestedRules := p.parseRule()
		if len(rule.Selectors) > 0 {
			if p.currentLayer != "" && rule.Layer == "" {
				rule.Layer = p.currentLayer
			}
			if p.currentContainerQuery != "" && rule.ContainerQuery == "" {
				rule.ContainerQuery = p.currentContainerQuery
			}
			if p.currentScopeRoot != "" && rule.ScopeRoot == "" {
				rule.ScopeRoot = p.currentScopeRoot
			}
			if p.currentScopeLimit != "" && rule.ScopeLimit == "" {
				rule.ScopeLimit = p.currentScopeLimit
			}
			sheet.Rules = append(sheet.Rules, rule)
		}
		sheet.Rules = append(sheet.Rules, nestedRules...)
	}
}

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

func (p *parser) parseFontFeatureValuesRule(sheet *Stylesheet) {
	p.pos++
	nameStart := p.pos
	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' {
		p.pos++
	}
	if p.pos >= len(p.input) || p.input[p.pos] == ';' {
		if p.pos < len(p.input) {
			p.pos++
		}
		return
	}
	family := strings.TrimSpace(p.input[nameStart:p.pos])
	family = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(family), "font-feature-values"))
	p.pos++
	bodyStart := p.pos
	depth := 1
	for p.pos < len(p.input) && depth > 0 {
		switch p.input[p.pos] {
		case '{':
			depth++
		case '}':
			depth--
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
	families, ok := parseFontFeatureFamilies(family)
	if !ok {
		return
	}
	values := map[string]map[string][]int{}
	var blocks []FontFeatureValuesBlock
	i := 0
	for i < len(body) {
		for i < len(body) && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r' || body[i] == '\f') {
			i++
		}
		if i >= len(body) {
			break
		}
		if body[i] != '@' {
			next := strings.IndexByte(body[i:], '@')
			if next < 0 {
				break
			}
			i += next
		}
		j := i + 1
		for j < len(body) && isFeatureIdentByte(body[j]) {
			j++
		}
		feature := strings.ToLower(body[i+1 : j])
		for j < len(body) && body[j] != '{' && body[j] != ';' {
			j++
		}
		if j >= len(body) || body[j] == ';' {
			i = j + 1
			continue
		}
		j++
		declStart := j
		depth = 1
		for j < len(body) && depth > 0 {
			switch body[j] {
			case '{':
				depth++
			case '}':
				depth--
			}
			if depth == 0 {
				break
			}
			j++
		}
		declBody := body[declStart:j]
		if j < len(body) {
			j++
		}
		i = j
		canonical, atName, maxValues := featureValuesBlockKind(feature)
		if canonical == "" {
			continue
		}
		if values[canonical] == nil {
			values[canonical] = map[string][]int{}
		}
		entries := parseFontFeatureValuesBlock(declBody, maxValues)
		for _, entry := range entries {
			values[canonical][entry.Name] = entry.Values
		}
		if len(entries) > 0 {
			blocks = append(blocks, FontFeatureValuesBlock{Name: atName, Entries: entries})
		}
	}
	sheet.FontFeatureValues = append(sheet.FontFeatureValues, FontFeatureValuesRule{Family: family, Families: families, Values: values, Blocks: blocks, Raw: body})
}

func featureValuesBlockKind(name string) (string, string, int) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "annotation":
		return "annotation", "annotation", 1
	case "ornaments":
		return "ornaments", "ornaments", 1
	case "stylistic":
		return "stylistic", "stylistic", 1
	case "swash":
		return "swash", "swash", 1
	case "styleset":
		return "styleset", "styleset", 0
	case "character-variant", "charactervariant":
		return "characterVariant", "character-variant", 2
	}
	return "", "", 0
}

func isFeatureIdentByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c >= 0x80
}

func consumeFeatureEscape(s string, i int) (int, bool) {
	if i+1 >= len(s) {
		return i, false
	}
	next := s[i+1]
	if next == '\n' || next == '\r' || next == '\f' {
		return i, false
	}
	if isHex(next) {
		j := i + 1
		for j < len(s) && j-(i+1) < 6 && isHex(s[j]) {
			j++
		}
		if j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n' || s[j] == '\f') {
			j++
		} else if j+1 < len(s) && s[j] == '\r' && s[j+1] == '\n' {
			j += 2
		}
		return j, true
	}
	return i + 2, true
}

func scanFeatureIdent(s string, i int) (int, string, bool) {
	start := i
	if i < len(s) && s[i] == '-' {
		i++
	}
	if i >= len(s) {
		return i, "", false
	}
	if s[i] == '\\' {
		next, ok := consumeFeatureEscape(s, i)
		if !ok {
			return i, "", false
		}
		i = next
	} else if c := s[i]; c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c >= 0x80 || c == '-' && start < i {
		i++
	} else {
		return i, "", false
	}
	for i < len(s) {
		if s[i] == '\\' {
			next, ok := consumeFeatureEscape(s, i)
			if !ok {
				return i, "", false
			}
			i = next
			continue
		}
		if !isFeatureIdentByte(s[i]) {
			break
		}
		i++
	}
	return i, DecodeEscapes(s[start:i]), true
}

func validFeatureCustomIdent(name string) bool {
	if name == "" || strings.HasPrefix(name, "--") {
		return false
	}
	switch strings.ToLower(name) {
	case "initial", "inherit", "unset", "revert", "revert-layer", "default":
		return false
	}
	return true
}

func parseFontFeatureFamilies(family string) ([]FontFeatureFamily, bool) {
	if strings.TrimSpace(family) == "" {
		return nil, false
	}
	parts := splitFontFeatureFamilyList(family)
	if parts == nil {
		return nil, false
	}
	out := make([]FontFeatureFamily, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, false
		}
		if part[0] == '"' || part[0] == '\'' {
			name, rest, ok := scanFeatureString(part)
			if !ok || strings.TrimSpace(rest) != "" {
				return nil, false
			}
			out = append(out, FontFeatureFamily{Text: name, Quoted: true})
			continue
		}
		var tokens []string
		pos := 0
		for pos < len(part) {
			for pos < len(part) && (part[pos] == ' ' || part[pos] == '\t' || part[pos] == '\n' || part[pos] == '\r' || part[pos] == '\f') {
				pos++
			}
			if pos >= len(part) {
				break
			}
			end, decoded, ok := scanFeatureIdent(part, pos)
			if !ok || strings.HasPrefix(decoded, "--") {
				return nil, false
			}
			tokens = append(tokens, decoded)
			pos = end
		}
		if len(tokens) == 0 {
			return nil, false
		}
		joined := strings.Join(tokens, " ")
		switch strings.ToLower(joined) {
		case "serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui", "ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded", "emoji", "math", "fangsong", "inherit", "initial", "unset", "revert", "revert-layer":
			return nil, false
		}
		out = append(out, FontFeatureFamily{Text: joined})
	}
	return out, true
}

func splitFontFeatureFamilyList(family string) []string {
	var parts []string
	start := 0
	var quote byte
	for i := 0; i < len(family); i++ {
		c := family[i]
		if c == '\\' && i+1 < len(family) {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case ',':
			parts = append(parts, family[start:i])
			start = i + 1
		}
	}
	if quote != 0 {
		return nil
	}
	return append(parts, family[start:])
}

func scanFeatureString(s string) (string, string, bool) {
	quote := s[0]
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if c == '\n' || c == '\r' || c == '\f' {
			return "", "", false
		}
		if c == quote {
			return DecodeEscapes(s[1:i]), s[i+1:], true
		}
	}
	return "", "", false
}

func parseFontFeatureValuesBlock(body string, maxValues int) []FontFeatureValuesEntry {
	var out []FontFeatureValuesEntry
	i := 0
	for i < len(body) {
		for i < len(body) && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r' || body[i] == '\f' || body[i] == ';') {
			i++
		}
		if i >= len(body) {
			break
		}
		end, name, ok := scanFeatureIdent(body, i)
		if !ok || !validFeatureCustomIdent(name) {
			i = skipFontFeatureDeclaration(body, i)
			continue
		}
		i = end
		for i < len(body) && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r' || body[i] == '\f') {
			i++
		}
		if i >= len(body) || body[i] != ':' {
			i = skipFontFeatureDeclaration(body, i)
			continue
		}
		i++
		valueStart := i
		i = fontFeatureValueEnd(body, i)
		value := body[valueStart:i]
		if i < len(body) && body[i] == ';' {
			i++
		}
		nums, valid := parseFontFeatureValuesNumbers(value)
		if !valid || len(nums) == 0 || maxValues > 0 && len(nums) > maxValues {
			continue
		}
		out = append(out, FontFeatureValuesEntry{Name: name, Values: nums})
	}
	return out
}

func skipFontFeatureDeclaration(body string, i int) int {
	depth := 0
	var quote byte
	for i < len(body) {
		c := body[i]
		if c == '\\' && i+1 < len(body) {
			i += 2
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			i++
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return i
}

func fontFeatureValueEnd(body string, i int) int {
	depth := 0
	var quote byte
	for i < len(body) {
		c := body[i]
		if c == '\\' && i+1 < len(body) {
			i += 2
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			i++
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		case '}':
			if depth == 0 {
				return i
			}
			depth--
		case ';':
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return i
}

func parseFontFeatureValuesNumbers(value string) ([]int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, false
	}
	fields := strings.Fields(value)
	out := make([]int, 0, len(fields))
	for _, field := range fields {
		for j := 0; j < len(field); j++ {
			if field[j] < '0' || field[j] > '9' {
				return nil, false
			}
		}
		n, err := strconv.Atoi(field)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

func (p *parser) parseFontFaceRule(sheet *Stylesheet) {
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
	decls := parseDeclarations(body)
	sheet.FontFaces = append(sheet.FontFaces, FontFaceRule{Declarations: decls, Raw: body})
}

func (p *parser) parseKeyframesRule(sheet *Stylesheet) {
	p.pos++
	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' && p.input[p.pos] != ' ' && p.input[p.pos] != '\t' && p.input[p.pos] != '\n' && p.input[p.pos] != '\r' {
		p.pos++
	}
	for p.pos < len(p.input) && (p.input[p.pos] == ' ' || p.input[p.pos] == '\t' || p.input[p.pos] == '\n' || p.input[p.pos] == '\r') {
		p.pos++
	}
	nameStart := p.pos
	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' && p.input[p.pos] != ' ' && p.input[p.pos] != '\t' && p.input[p.pos] != '\n' && p.input[p.pos] != '\r' {
		p.pos++
	}
	name := strings.TrimSpace(p.input[nameStart:p.pos])

	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' {
		p.pos++
	}
	if p.pos >= len(p.input) || p.input[p.pos] == ';' {
		if p.pos < len(p.input) {
			p.pos++
		}
		return
	}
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

	if name == "" {
		return
	}

	stops, err := ParseKeyframes(body)
	if err != nil || len(stops) == 0 {
		return
	}

	sheet.Keyframes = append(sheet.Keyframes, KeyframesRule{
		Name:  name,
		Stops: stops,
	})
}

func supportsConditionTrue(cond string) bool {
	cond = strings.TrimSpace(strings.ToLower(cond))
	if strings.HasPrefix(cond, "not") {
		return !supportsConditionTrue(strings.TrimSpace(strings.TrimPrefix(cond, "not")))
	}
	if groups := splitOutsideParens(cond, " or "); len(groups) > 1 {
		for _, g := range groups {
			if supportsConditionTrue(g) {
				return true
			}
		}
		return false
	}
	if groups := splitOutsideParens(cond, " and "); len(groups) > 1 {
		for _, g := range groups {
			if !supportsConditionTrue(g) {
				return false
			}
		}
		return true
	}
	return supportsFeatureTrue(cond)
}

func SupportsSelector(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	selectors, err := ParseSelectorListStrict(text)
	return err == nil && len(selectors) > 0
}

func supportsFeatureTrue(test string) bool {
	test = strings.TrimSpace(test)
	if strings.HasPrefix(test, "selector(") && strings.HasSuffix(test, ")") {
		return SupportsSelector(test[len("selector(") : len(test)-1])
	}
	if !strings.HasPrefix(test, "(") || !strings.HasSuffix(test, ")") {
		return false
	}
	inner := strings.TrimSpace(test[1 : len(test)-1])
	colon := strings.IndexByte(inner, ':')
	if colon < 0 {
		return false
	}
	prop := strings.TrimSpace(inner[:colon])
	value := strings.TrimSpace(inner[colon+1:])
	if prop == "color" {
		_, ok := ParseColor(value)
		return ok
	}
	if !SupportsProperty(prop) {
		return false
	}
	if value == "" {
		return false
	}
	switch prop {
	case "font-weight":
		_, ok := FontWeightValue(value, false, false)
		return ok
	case "font-stretch", "font-width":
		_, ok := FontStretchValue(value, false, false)
		return ok
	case "font-style":
		_, ok := FontStyleValue(value, false, false)
		return ok
	case "font-family":
		_, ok := FontFamilyList(value)
		return ok
	case "font":
		_, ok := FontShorthandValue(value)
		return ok
	}
	if prop == "display" {
		switch value {
		case "grid", "inline-grid", "flex", "inline-flex", "subgrid":
			return value != "subgrid"
		case "block", "inline-block", "table", "table-row", "table-cell", "table-row-group":
			return true
		}
	}
	return true
}

func SplitOutsideParens(s, sep string) []string {
	return splitOutsideParens(s, sep)
}

func splitOutsideParens(s, sep string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); {
		switch s[i] {
		case '(':
			depth++
			i++
		case ')':
			if depth > 0 {
				depth--
			}
			i++
		default:
			if depth == 0 && i+len(sep) <= len(s) && s[i:i+len(sep)] == sep {
				out = append(out, strings.TrimSpace(s[start:i]))
				i += len(sep)
				start = i
				continue
			}
			i++
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

func MatchMediaWithOptions(cond string, opts MediaOptions) bool {
	cond = strings.TrimSpace(cond)
	if cond == "" || strings.EqualFold(cond, "all") {
		return true
	}
	vw := opts.ViewportWidth
	if vw <= 0 {
		vw = defaultMediaViewportWidth
	}
	p := &parser{
		mediaWidth:   vw,
		darkMode:     opts.DarkMode,
		highContrast: opts.HighContrast,
	}
	return p.mediaConditionTrue(cond)
}

func MatchMedia(cond string, viewportWidth float32) bool {
	return MatchMediaWithOptions(cond, MediaOptions{ViewportWidth: viewportWidth})
}

func (p *parser) mediaConditionTrue(cond string) bool {
	for _, group := range splitTopLevel(cond, ',') {
		if p.mediaGroupTrue(group) {
			return true
		}
	}
	return false
}

func (p *parser) mediaGroupTrue(group string) bool {
	group = strings.TrimSpace(strings.ToLower(group))
	if group == "" || group == "all" {
		return true
	}
	negate := false
	if strings.HasPrefix(group, "not") && !mediaIdentContinues(group, len("not")) && !mediaFunctionAt(group, len("not")) {
		negate = true
		group = strings.TrimSpace(group[len("not"):])
	}
	result := p.mediaPartsValue(group)
	if negate {
		result = mediaInvert(result)
	}
	return result == mediaTrue
}

type mediaTruth int

const (
	mediaFalse mediaTruth = iota
	mediaTrue
	mediaUnknown
)

func mediaInvert(v mediaTruth) mediaTruth {
	switch v {
	case mediaTrue:
		return mediaFalse
	case mediaFalse:
		return mediaTrue
	}
	return mediaUnknown
}

func mediaConjoin(a, b mediaTruth) mediaTruth {
	if a == mediaFalse || b == mediaFalse {
		return mediaFalse
	}
	if a == mediaUnknown || b == mediaUnknown {
		return mediaUnknown
	}
	return mediaTrue
}

func mediaDisjoin(a, b mediaTruth) mediaTruth {
	if a == mediaTrue || b == mediaTrue {
		return mediaTrue
	}
	if a == mediaUnknown || b == mediaUnknown {
		return mediaUnknown
	}
	return mediaFalse
}

func (p *parser) mediaPartsValue(group string) mediaTruth {
	value := mediaUnknown
	connected := false
	operator := byte(0)
	kind := byte(0)
	for _, part := range splitMediaParts(group) {
		switch part {
		case "and", "or":
			if !connected || operator != 0 {
				return mediaUnknown
			}
			operator = part[0]
			if kind != 0 && kind != operator {
				return mediaUnknown
			}
			kind = operator
			continue
		case "only":
			continue
		case "not":
			return mediaUnknown
		}
		next := p.mediaPartValue(part)
		if !connected {
			value = next
			connected = true
			continue
		}
		if operator == 0 {
			return mediaUnknown
		}
		if operator == 'o' {
			value = mediaDisjoin(value, next)
		} else {
			value = mediaConjoin(value, next)
		}
		operator = 0
	}
	if !connected || operator != 0 {
		return mediaUnknown
	}
	return value
}

func (p *parser) mediaPartValue(part string) mediaTruth {
	if holds, ok := p.mediaRangeHolds(part); ok {
		if holds {
			return mediaTrue
		}
		return mediaFalse
	}
	if part == "" {
		return mediaUnknown
	}
	if !strings.Contains(part, "(") {
		if part == "print" {
			return mediaFalse
		}
		return mediaTrue
	}
	name, val, ok := mediaFeature(part)
	if !ok {
		return mediaUnknown
	}
	switch name {
	case "all":
		if val == "" {
			return mediaTrue
		}
	case "min-width", "min-device-width":
		if px, isLen := cssPx(val); isLen {
			if p.mediaWidth < px {
				return mediaFalse
			}
			return mediaTrue
		}
		return mediaUnknown
	case "max-width", "max-device-width":
		if px, isLen := cssPx(val); isLen {
			if p.mediaWidth > px {
				return mediaFalse
			}
			return mediaTrue
		}
		return mediaUnknown
	case "orientation":
		if val == "portrait" {
			return mediaFalse
		}
	case "prefers-color-scheme":
		switch val {
		case "":
			return mediaTrue
		case "light":
			if p.darkMode {
				return mediaFalse
			}
			return mediaTrue
		case "dark":
			if !p.darkMode {
				return mediaFalse
			}
			return mediaTrue
		default:
			return mediaFalse
		}
	case "prefers-reduced-motion":
		switch val {
		case "no-preference":
			return mediaTrue
		default:
			return mediaFalse
		}
	case "prefers-contrast":
		if p.highContrast {
			switch val {
			case "", "more", "custom":
				return mediaTrue
			default:
				return mediaFalse
			}
		}
		switch val {
		case "no-preference":
			return mediaTrue
		default:
			return mediaFalse
		}
	case "forced-colors":
		switch val {
		case "none":
			return mediaTrue
		default:
			return mediaFalse
		}
	case "min-device-pixel-ratio", "-webkit-min-device-pixel-ratio":
		if f, err := strconv.ParseFloat(val, 32); err == nil && mediaDevicePixelRatio < float32(f) {
			return mediaFalse
		}
	case "pointer", "any-pointer":
		if val == "coarse" {
			return mediaFalse
		}
	case "hover", "any-hover":
		if val == "none" {
			return mediaFalse
		}
	case "-moz-touch-enabled":
		return mediaFalse
	}
	if mediaFeatureKnown(name) {
		return mediaTrue
	}
	return mediaUnknown
}

func mediaFeatureKnown(name string) bool {
	name = strings.TrimPrefix(strings.TrimPrefix(name, "min-"), "max-")
	switch name {
	case "width", "height", "device-width", "device-height", "aspect-ratio", "device-aspect-ratio",
		"orientation", "overflow-block", "overflow-inline", "display-mode",
		"color", "color-index", "monochrome", "color-gamut", "dynamic-range", "video-dynamic-range",
		"resolution", "scan", "grid", "update", "script", "forced-colors", "invert-colors",
		"prefers-color-scheme", "prefers-contrast", "prefers-reduced-motion", "prefers-reduced-transparency",
		"pointer", "hover", "any-pointer", "any-hover", "device-posture",
		"horizontal-viewport-segments", "vertical-viewport-segments", "nav-controls",
		"device-pixel-ratio", "-webkit-device-pixel-ratio", "-webkit-min-device-pixel-ratio",
		"-webkit-max-device-pixel-ratio", "-moz-touch-enabled":
		return true
	}
	return false
}

func splitMediaParts(group string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(group); {
		switch group[i] {
		case '(':
			depth++
			i++
		case ')':
			if depth > 0 {
				depth--
			}
			i++
		default:
			if depth > 0 {
				i++
				continue
			}
			if isMediaSpace(group[i]) {
				if i > start {
					parts = append(parts, group[start:i])
				}
				i++
				start = i
				continue
			}
			kw, n := mediaOperatorAt(group, i)
			if n == 0 {
				i++
				continue
			}
			if i > start {
				parts = append(parts, group[start:i])
			}
			parts = append(parts, kw)
			i += n
			start = i
		}
	}
	if start < len(group) {
		parts = append(parts, group[start:])
	}
	return parts
}

func mediaOperatorAt(s string, i int) (string, int) {
	for _, kw := range []string{"and", "or", "not", "only"} {
		if i+len(kw) > len(s) || !strings.EqualFold(s[i:i+len(kw)], kw) {
			continue
		}
		if i > 0 && isMediaIdentByte(s[i-1]) {
			continue
		}
		if mediaIdentContinues(s, i+len(kw)) || mediaFunctionAt(s, i+len(kw)) {
			continue
		}
		return kw, len(kw)
	}
	return "", 0
}

func mediaIdentContinues(s string, i int) bool {
	return i < len(s) && isMediaIdentByte(s[i])
}

func mediaFunctionAt(s string, i int) bool {
	return i < len(s) && s[i] == '('
}

func isMediaIdentByte(c byte) bool {
	return c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isMediaSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func cssPx(v string) (float32, bool) {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "calc(") && strings.HasSuffix(v, ")") {
		return calcPx(v[len("calc(") : len(v)-1])
	}
	if f, err := strconv.ParseFloat(v, 32); err == nil {
		return 0, f == 0
	}
	switch {
	case strings.HasSuffix(v, "px"):
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 32)
		return float32(f), err == nil
	case strings.HasSuffix(v, "rem"), strings.HasSuffix(v, "em"):
		unit := "rem"
		if strings.HasSuffix(v, "em") && !strings.HasSuffix(v, "rem") {
			unit = "em"
		}
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, unit), 32)
		return float32(f) * 16, err == nil
	}
	return 0, false
}

func mediaFeature(part string) (name, value string, ok bool) {
	if !strings.HasPrefix(part, "(") || !strings.HasSuffix(part, ")") {
		return "", "", false
	}
	inner := part[1 : len(part)-1]
	if colon := strings.Index(inner, ":"); colon >= 0 {
		return strings.TrimSpace(inner[:colon]), strings.TrimSpace(inner[colon+1:]), true
	}
	return strings.TrimSpace(inner), "", true
}

func calcPx(expr string) (float32, bool) {
	return EvalCalc(expr, 16, 0, 0)
}

func splitRange(inner string) (operands, ops []string) {
	start, depth := 0, 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			depth--
		case '<', '>':
			if depth != 0 {
				continue
			}
			operands = append(operands, inner[start:i])
			k := i
			for k < len(inner) && (inner[k] == '<' || inner[k] == '>' || inner[k] == '=') {
				k++
			}
			ops = append(ops, inner[i:k])
			start = k
			i = k - 1
		}
	}
	return append(operands, inner[start:]), ops
}

func (p *parser) mediaRangeHolds(part string) (holds bool, ok bool) {
	if !strings.HasPrefix(part, "(") || !strings.HasSuffix(part, ")") {
		return false, false
	}
	operands, ops := splitRange(part[1 : len(part)-1])
	for i := range operands {
		operands[i] = strings.TrimSpace(operands[i])
	}
	switch len(operands) {
	case 2:
		if operands[0] == "width" {
			px, isLen := cssPx(operands[1])
			return isLen && p.widthSatisfies(ops[0], px), isLen
		}
		if operands[1] == "width" {
			px, isLen := cssPx(operands[0])
			return isLen && p.widthSatisfies(flipOp(ops[0]), px), isLen
		}
	case 3:
		if operands[1] != "width" {
			return false, false
		}
		lo, okLo := cssPx(operands[0])
		hi, okHi := cssPx(operands[2])
		if !okLo || !okHi {
			return false, false
		}
		return p.widthSatisfies(flipOp(ops[0]), lo) && p.widthSatisfies(ops[1], hi), true
	}
	return false, false
}

func (p *parser) widthSatisfies(op string, px float32) bool {
	switch op {
	case "<":
		return p.mediaWidth < px
	case "<=":
		return p.mediaWidth <= px
	case ">":
		return p.mediaWidth > px
	case ">=":
		return p.mediaWidth >= px
	case "=":
		return p.mediaWidth == px
	}
	return false
}

func flipOp(op string) string {
	switch op {
	case "<":
		return ">"
	case "<=":
		return ">="
	case ">":
		return "<"
	case ">=":
		return "<="
	}
	return op
}

func SplitTopLevel(s string, sep byte) []string {
	return splitTopLevel(s, sep)
}

func splitTopLevel(s string, sep byte) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		case sep:
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, s[start:])
}

func (p *parser) skipWhitespace() {
	for p.pos < len(p.input) {
		if p.input[p.pos] == ' ' || p.input[p.pos] == '\t' ||
			p.input[p.pos] == '\n' || p.input[p.pos] == '\r' {
			p.pos++
			continue
		}
		if p.pos+1 < len(p.input) && p.input[p.pos] == '/' && p.input[p.pos+1] == '*' {
			p.pos += 2
			for p.pos+1 < len(p.input) {
				if p.input[p.pos] == '*' && p.input[p.pos+1] == '/' {
					p.pos += 2
					break
				}
				p.pos++
			}
			continue
		}
		break
	}
}

func (p *parser) skipAtRule() {
	p.pos++
	for p.pos < len(p.input) && p.input[p.pos] != ';' && p.input[p.pos] != '{' {
		p.pos++
	}
	if p.pos < len(p.input) && p.input[p.pos] == '{' {
		depth := 1
		p.pos++
		for p.pos < len(p.input) && depth > 0 {
			if p.input[p.pos] == '{' {
				depth++
			} else if p.input[p.pos] == '}' {
				depth--
			}
			p.pos++
		}
	} else if p.pos < len(p.input) {
		p.pos++
	}
}

func closesStringAt(quote, c byte) bool { return c == quote || c == '\n' }

func startsEscape(c byte) bool { return c == '\\' }

func stripEscapedNewlines(s string) string {
	var b []byte
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) && (s[i+1] == '\n' || s[i+1] == '\r') {
				i++
				if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
					i++
				}
				continue
			}
			if c == quote {
				quote = 0
			}
		} else if c == '\'' || c == '"' {
			quote = c
		}
		b = append(b, c)
	}
	return string(b)
}

func (p *parser) parseRule() (Rule, []Rule) {
	var rule Rule

	selectorStart := p.pos
	var quote byte
	for p.pos < len(p.input) {
		c := p.input[p.pos]
		if startsEscape(c) && p.pos+1 < len(p.input) {
			p.pos += 2
			continue
		}
		if quote != 0 {
			if closesStringAt(quote, c) {
				quote = 0
			}
		} else if c == '\'' || c == '"' {
			quote = c
		} else if c == '{' {
			break
		}
		p.pos++
	}
	selectorText := strings.TrimSpace(p.input[selectorStart:p.pos])

	if p.pos >= len(p.input) {
		return rule, nil
	}
	p.pos++

	p.skipWhitespace()
	declStart := p.pos
	depth := 0
	parens := 0
	quote = 0
	for p.pos < len(p.input) {
		c := p.input[p.pos]
		if startsEscape(c) && p.pos+1 < len(p.input) {
			p.pos += 2
			continue
		}
		if quote != 0 {
			if closesStringAt(quote, c) {
				quote = 0
			}
		} else if (c == '\'' || c == '"') && parens == 0 {
			quote = c
		} else if c == '(' {
			parens++
		} else if c == ')' {
			if parens > 0 {
				parens--
			}
		} else if c == '{' {
			depth++
		} else if c == '}' {
			if depth == 0 {
				break
			}
			depth--
		}
		p.pos++
	}
	declText := p.input[declStart:p.pos]
	if p.pos < len(p.input) {
		p.pos++
	}

	selectorValid := true
	for _, sel := range splitSelectors(selectorText) {
		sel = strings.TrimSpace(sel)
		if sel == "" {
			continue
		}
		parsed, ok := parseSelector(sel, &selBudget{namespaces: p.namespaces})
		if !ok {
			if !isVendorPrefixedSelector(sel) {
				selectorValid = false
				break
			}
			rule.Selectors = append(rule.Selectors, ParseSelector(sel))
			rule.SelectorStrs = append(rule.SelectorStrs, sel)
			continue
		}
		rule.Selectors = append(rule.Selectors, parsed)
		rule.SelectorStrs = append(rule.SelectorStrs, sel)
	}
	if !selectorValid {
		rule.Selectors = nil
		rule.SelectorStrs = nil
	}

	decls, nestedRules := p.parseBlockWithRules(declText, rule.SelectorStrs)
	rule.Declarations = decls
	return rule, nestedRules
}

func (p *parser) parseBlockWithRules(body string, parentSelectors []string) ([]Declaration, []Rule) {
	var decls []Declaration
	var nestedRules []Rule
	i := 0
	n := len(body)
	for i < n {
		for i < n && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r') {
			i++
		}
		if i >= n {
			break
		}
		if i+1 < n && body[i] == '/' && body[i+1] == '*' {
			end := strings.Index(body[i+2:], "*/")
			if end < 0 {
				break
			}
			i += end + 4
			continue
		}
		if body[i] == '@' {
			atStart := i
			for i < n && body[i] != ' ' && body[i] != '\t' && body[i] != '\n' && body[i] != '\r' && body[i] != '{' && body[i] != ';' {
				i++
			}
			atName := strings.ToLower(strings.TrimSpace(body[atStart+1 : i]))
			preludeStart := i
			var quote byte
			for i < n {
				c := body[i]
				if startsEscape(c) && i+1 < n {
					i += 2
					continue
				}
				if quote != 0 {
					if c == quote {
						quote = 0
					}
				} else if c == '\'' || c == '"' {
					quote = c
				} else if c == '{' || c == ';' {
					break
				}
				i++
			}
			prelude := strings.TrimSpace(body[preludeStart:i])
			if i < n && body[i] == ';' {
				i++
				continue
			}
			if i >= n {
				break
			}
			i++
			innerBodyStart := i
			depth := 1
			quote = 0
			for i < n && depth > 0 {
				c := body[i]
				if startsEscape(c) && i+1 < n {
					i += 2
					continue
				}
				if quote != 0 {
					if c == quote {
						quote = 0
					}
				} else if c == '\'' || c == '"' {
					quote = c
				} else if c == '{' {
					depth++
				} else if c == '}' {
					depth--
					if depth == 0 {
						break
					}
				}
				i++
			}
			innerBody := body[innerBodyStart:i]
			if i < n {
				i++
			}
			atRules := p.handleNestedAtRule(atName, prelude, innerBody, parentSelectors)
			nestedRules = append(nestedRules, atRules...)
			continue
		}

		stmtStart := i
		var quote byte
		depth := 0
		stmtBadString := false
		hitChar := byte(0)
		hitPos := -1
		for i < n {
			c := body[i]
			if startsEscape(c) && i+1 < n {
				i += 2
				continue
			}
			if quote != 0 {
				if c == quote {
					quote = 0
				} else if c == '\n' {
					quote = 0
					stmtBadString = true
				}
			} else if (c == '\'' || c == '"') && depth == 0 {
				quote = c
			} else if c == '(' {
				depth++
			} else if c == ')' {
				if depth > 0 {
					depth--
				}
			} else if depth == 0 {
				if c == ';' || c == '{' {
					hitChar = c
					hitPos = i
					break
				}
			}
			i++
		}

		if hitChar == ';' {
			stmt := strings.TrimSpace(body[stmtStart:hitPos])
			i = hitPos + 1
			if stmt != "" && !stmtBadString {
				decls = append(decls, parseDeclarations(stmt)...)
			}
		} else if hitChar == '{' {
			nestedSelText := strings.TrimSpace(body[stmtStart:hitPos])
			i = hitPos + 1
			innerBodyStart := i
			depth := 1
			quote = 0
			for i < n && depth > 0 {
				c := body[i]
				if startsEscape(c) && i+1 < n {
					i += 2
					continue
				}
				if quote != 0 {
					if c == quote {
						quote = 0
					}
				} else if c == '\'' || c == '"' {
					quote = c
				} else if c == '{' {
					depth++
				} else if c == '}' {
					depth--
					if depth == 0 {
						break
					}
				}
				i++
			}
			innerBody := body[innerBodyStart:i]
			if i < n {
				i++
			}
			expandedSelectors := ExpandNestedSelectors(parentSelectors, splitSelectors(nestedSelText))
			if len(expandedSelectors) > 0 {
				rules := p.parseNestedStyleRule(expandedSelectors, innerBody)
				nestedRules = append(nestedRules, rules...)
			}
		} else {
			trailing := strings.TrimSpace(body[stmtStart:])
			if trailing != "" && strings.Contains(trailing, ":") && !stmtBadString {
				decls = append(decls, parseDeclarations(trailing)...)
			}
			break
		}
	}
	return decls, nestedRules
}

func (p *parser) parseNestedStyleRule(expandedSelectors []string, innerBody string) []Rule {
	var rules []Rule
	var rule Rule
	for _, sel := range expandedSelectors {
		sel = strings.TrimSpace(sel)
		if sel != "" {
			rule.Selectors = append(rule.Selectors, ParseSelector(sel))
			rule.SelectorStrs = append(rule.SelectorStrs, sel)
		}
	}
	rule.Layer = p.currentLayer
	rule.ContainerQuery = p.currentContainerQuery
	rule.ScopeRoot = p.currentScopeRoot
	rule.ScopeLimit = p.currentScopeLimit

	innerDecls, deeperRules := p.parseBlockWithRules(innerBody, expandedSelectors)
	rule.Declarations = innerDecls

	if len(rule.Selectors) > 0 && len(rule.Declarations) > 0 {
		rules = append(rules, rule)
	}
	rules = append(rules, deeperRules...)
	return rules
}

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

func splitSelectors(s string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"', '\'':
			i = quotedRunEnd(s, i) - 1
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func parseDeclarations(s string) []Declaration {
	var decls []Declaration
	for _, part := range splitDeclarations(s) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		colonIdx := strings.Index(part, ":")
		if colonIdx < 0 {
			continue
		}
		prop := strings.TrimSpace(part[:colonIdx])
		val := strings.TrimSpace(part[colonIdx+1:])
		val = stripEscapedNewlines(val)

		important := false
		if idx := strings.Index(strings.ToLower(val), "!important"); idx >= 0 {
			important = true
			val = strings.TrimSpace(val[:idx])
		}

		if !strings.HasPrefix(prop, "--") {
			prop = strings.ToLower(prop)
		}
		if !strings.HasPrefix(prop, "--") {
			switch prop {
			case "font-family":
				if _, ok := FontFamilyList(val); !ok {
					continue
				}
			case "font":
				if _, ok := FontShorthandValue(val); !ok {
					continue
				}
			}
		}
		decls = append(decls, Declaration{
			Property:  prop,
			Value:     val,
			Parsed:    ParseValue(val),
			Important: important,
		})
	}
	return decls
}

func splitDeclarations(s string) []string {
	return SplitDeclarations(s)
}

func SplitDeclarations(s string) []string {
	var parts []string
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if startsEscape(c) && i+1 < len(s) {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			if depth == 0 {
				quote = c
			}
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	if start < len(s) {
		parts = append(parts, s[start:])
	}
	return parts
}

func (s *Stylesheet) Merge(other *Stylesheet) {
	if other == nil {
		return
	}
	s.Rules = append(s.Rules, other.Rules...)
	s.Imports = append(s.Imports, other.Imports...)
	s.Keyframes = append(s.Keyframes, other.Keyframes...)
	s.Properties = append(s.Properties, other.Properties...)
}
