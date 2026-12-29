package css

import (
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
