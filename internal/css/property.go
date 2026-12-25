package css

import (
	"math"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func CleanSyntax(syntax string) string {
	return dom.CleanSyntax(syntax)
}

func ValidatePropertySyntax(syntax string) error {
	return dom.ValidatePropertySyntax(syntax)
}

func MatchesPropertySyntax(syntax, val string) bool {
	syntax = CleanSyntax(syntax)
	val = strings.TrimSpace(val)
	if syntax == "<color>" {
		_, ok := ParseColor(val)
		return ok
	}
	return dom.MatchesPropertySyntax(syntax, val)
}

func (p *parser) parsePropertyRule(sheet *Stylesheet) {
	p.pos++
	for p.pos < len(p.input) && p.input[p.pos] != ' ' && p.input[p.pos] != '\t' && p.input[p.pos] != '\n' && p.input[p.pos] != '\r' && p.input[p.pos] != '{' {
		p.pos++
	}
	p.skipWhitespace()
	preludeStart := p.pos
	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' {
		if p.input[p.pos] == '\\' && p.pos+1 < len(p.input) {
			p.pos++
		}
		p.pos++
	}
	if p.pos >= len(p.input) || p.input[p.pos] != '{' {
		return
	}
	name := strings.TrimSpace(p.input[preludeStart:p.pos])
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
		p.pos++
	}
	bodyEnd := p.pos - 1
	if depth > 0 {
		return
	}
	body := p.input[bodyStart:bodyEnd]

	if !strings.HasPrefix(name, "--") || len(name) <= 2 {
		return
	}

	var syntax, initialValue string
	hasInherits := false
	inherits := false
	hasSyntax := false
	hasInitialValue := false

	for _, declStr := range splitDeclarations(body) {
		declStr = strings.TrimSpace(declStr)
		if declStr == "" {
			continue
		}
		colon := strings.IndexByte(declStr, ':')
		if colon < 0 {
			continue
		}
		desc := strings.TrimSpace(strings.ToLower(declStr[:colon]))
		val := strings.TrimSpace(declStr[colon+1:])

		switch desc {
		case "syntax":
			syntax = CleanSyntax(val)
			hasSyntax = true
		case "inherits":
			lowerVal := strings.ToLower(val)
			if lowerVal == "true" {
				inherits = true
				hasInherits = true
			} else if lowerVal == "false" {
				inherits = false
				hasInherits = true
			}
		case "initial-value":
			initialValue = val
			hasInitialValue = true
		}
	}

	if !hasSyntax || !hasInherits {
		return
	}
	if err := ValidatePropertySyntax(syntax); err != nil {
		return
	}
	if syntax != "*" {
		if !hasInitialValue || !MatchesPropertySyntax(syntax, initialValue) {
			return
		}
	}

	sheet.Properties = append(sheet.Properties, dom.PropertyDefinition{
		Name:         name,
		Syntax:       syntax,
		Inherits:     inherits,
		InitialValue: initialValue,
	})
}

func (p *parser) parseStartingStyleRule(sheet *Stylesheet) {
	p.pos++
	for p.pos < len(p.input) && p.input[p.pos] != ' ' && p.input[p.pos] != '\t' && p.input[p.pos] != '\n' && p.input[p.pos] != '\r' && p.input[p.pos] != '{' {
		p.pos++
	}
	p.skipWhitespace()
	if p.pos >= len(p.input) || p.input[p.pos] != '{' {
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
		}
		p.pos++
	}
	bodyEnd := p.pos - 1
	if depth > 0 {
		return
	}
	body := p.input[bodyStart:bodyEnd]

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
	}

	innerSheet := inner.parse()
	for i := range innerSheet.Rules {
		innerSheet.Rules[i].StartingStyle = true
		sheet.Rules = append(sheet.Rules, innerSheet.Rules[i])
	}
	sheet.Properties = append(sheet.Properties, innerSheet.Properties...)
}

func (p *parser) parseFontPaletteValuesRule(sheet *Stylesheet) {
	p.pos++
	for p.pos < len(p.input) && p.input[p.pos] != ' ' && p.input[p.pos] != '\t' && p.input[p.pos] != '\n' && p.input[p.pos] != '\r' && p.input[p.pos] != '{' {
		p.pos++
	}
	p.skipWhitespace()
	preludeStart := p.pos
	for p.pos < len(p.input) && p.input[p.pos] != '{' && p.input[p.pos] != ';' {
		if p.input[p.pos] == '\\' && p.pos+1 < len(p.input) {
			p.pos++
		}
		p.pos++
	}
	if p.pos >= len(p.input) || p.input[p.pos] != '{' {
		return
	}
	name := strings.TrimSpace(p.input[preludeStart:p.pos])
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
		p.pos++
	}
	bodyEnd := p.pos - 1
	if depth > 0 {
		return
	}
	body := p.input[bodyStart:bodyEnd]
	if !strings.HasPrefix(name, "--") || !validIdent(name) {
		return
	}

	rule := FontPaletteValuesRule{Name: name}
	for _, d := range parseDeclarations(body) {
		switch strings.ToLower(strings.TrimSpace(d.Property)) {
		case "font-family":
			if family, ok := fontPaletteFamily(d.Value); ok {
				rule.FontFamily = family
			}
		case "base-palette":
			if base, ok := fontPaletteBase(d.Value); ok {
				rule.BasePalette = base
			}
		case "override-colors":
			if colors, ok := fontPaletteOverrideColors(d.Value); ok {
				rule.OverrideColors = colors
			}
		}
	}
	sheet.FontPalettes = append(sheet.FontPalettes, rule)
}

func fontPaletteFamily(value string) (string, bool) {
	canonical, ok := FontFamilyList(value)
	if !ok {
		return "", false
	}
	for _, part := range splitFontFamilyParts(canonical) {
		part = strings.TrimSpace(part)
		if part == "" {
			return "", false
		}
		if part[0] == '"' || part[0] == '\'' {
			continue
		}
		for _, tok := range splitFontTokens(part) {
			if fontGenericFamilies[strings.ToLower(tok)] {
				return "", false
			}
		}
	}
	return canonical, true
}

func fontPaletteBase(value string) (string, bool) {
	v := strings.TrimSpace(value)
	if v == "" {
		return "", false
	}
	lower := strings.ToLower(v)
	switch lower {
	case "normal", "light", "dark":
		return lower, true
	}
	if strings.HasPrefix(lower, "calc(") {
		f, ok := evalFontCalcKinds(v, false, fontCalcNumber)
		if !ok || f < 0 || f != math.Trunc(f) {
			return "", false
		}
		return strconv.Itoa(int(f)), true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return "", false
	}
	return strconv.Itoa(n), true
}

func paletteColorValid(value string) bool {
	v := strings.TrimSpace(value)
	lower := strings.ToLower(v)
	if v == "" || strings.Contains(lower, "currentcolor") || strings.HasPrefix(lower, "light-dark(") {
		return false
	}
	if _, ok := parseSystemColor(lower, ""); ok {
		return false
	}
	if strings.HasPrefix(lower, "color-mix(") {
		if !strings.HasSuffix(v, ")") {
			return false
		}
		inner := v[len("color-mix(") : len(v)-1]
		parts := splitTopLevel(inner, ',')
		if len(parts) < 3 {
			return false
		}
		for _, part := range parts[1:] {
			fields := splitFontTokens(strings.TrimSpace(part))
			if len(fields) == 0 || !paletteColorValid(fields[0]) {
				return false
			}
		}
		return true
	}
	if strings.HasPrefix(lower, "lab(") || strings.HasPrefix(lower, "lch(") || strings.HasPrefix(lower, "oklab(") ||
		strings.HasPrefix(lower, "oklch(") || strings.HasPrefix(lower, "color(") || strings.HasPrefix(lower, "hwb(") {
		_, ok := CanonicalSpecifiedColor(v)
		return ok
	}
	_, ok := ParseColor(v)
	return ok
}

func fontPaletteOverrideColors(value string) (string, bool) {
	items := splitTopLevel(value, ',')
	out := make([]string, 0, len(items))
	for _, item := range items {
		fields := splitFontTokens(strings.TrimSpace(item))
		if len(fields) < 2 {
			return "", false
		}
		index, err := strconv.Atoi(fields[0])
		if err != nil {
			f, ok := evalFontCalcKinds(fields[0], false, fontCalcNumber)
			if !ok || f < 0 || f != math.Trunc(f) {
				return "", false
			}
			index = int(f)
		}
		if index < 0 {
			return "", false
		}
		color, ok := fontPaletteColor(strings.Join(fields[1:], " "))
		if !ok {
			return "", false
		}
		out = append(out, strconv.Itoa(index)+" "+color)
	}
	return strings.Join(out, ", "), true
}

func fontPaletteColor(value string) (string, bool) {
	v := strings.TrimSpace(value)
	lower := strings.ToLower(v)
	if !paletteColorValid(v) {
		return "", false
	}
	if strings.HasPrefix(lower, "color-mix(") {
		return v, true
	}
	if strings.HasPrefix(lower, "lab(") || strings.HasPrefix(lower, "lch(") || strings.HasPrefix(lower, "oklab(") ||
		strings.HasPrefix(lower, "oklch(") || strings.HasPrefix(lower, "color(") || strings.HasPrefix(lower, "hwb(") {
		if canonical, ok := CanonicalSpecifiedColor(v); ok {
			return canonical, true
		}
		return "", false
	}
	c, ok := ParseColor(v)
	if !ok {
		return "", false
	}
	if c.A == 0 && c.R == 0 && c.G == 0 && c.B == 0 {
		return "rgba(0, 0, 0, 0)", true
	}
	if c.A == 255 {
		return "rgb(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ")", true
	}
	return "rgba(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ", " + strconv.Itoa(int(c.A)) + ")", true
}
