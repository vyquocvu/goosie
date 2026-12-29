package css

import (
	"strconv"
	"strings"
)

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
