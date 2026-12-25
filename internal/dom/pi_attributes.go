package dom

import (
	"strings"
	"unicode/utf8"
)

func (n *Node) PIHasAttributes() bool {
	return n != nil && len(n.PIAttributes) > 0
}

func (n *Node) PIAttributeNames() []string {
	if n == nil || len(n.PIAttributes) == 0 {
		return nil
	}
	names := make([]string, len(n.PIAttributes))
	for i, a := range n.PIAttributes {
		names[i] = a.Name
	}
	return names
}

func (n *Node) PIGetAttribute(name string) (string, bool) {
	if n == nil {
		return "", false
	}
	for _, a := range n.PIAttributes {
		if a.Name == name {
			return a.Value, true
		}
	}
	return "", false
}

func (n *Node) PISetAttribute(name, value string) {
	if n == nil {
		return
	}
	for i := range n.PIAttributes {
		if n.PIAttributes[i].Name == name {
			n.PIAttributes[i].Value = value
			return
		}
	}
	n.PIAttributes = append(n.PIAttributes, Attribute{Name: name, Value: value})
}

func (n *Node) PIRemoveAttribute(name string) bool {
	if n == nil {
		return false
	}
	for i := range n.PIAttributes {
		if n.PIAttributes[i].Name == name {
			n.PIAttributes = append(n.PIAttributes[:i], n.PIAttributes[i+1:]...)
			return true
		}
	}
	return false
}

func (n *Node) PIDataFromAttributes() string {
	if n == nil || len(n.PIAttributes) == 0 {
		return ""
	}
	var b strings.Builder
	for i, a := range n.PIAttributes {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(a.Name)
		b.WriteString(`="`)
		b.WriteString(escapePIAttributeValue(a.Value))
		b.WriteByte('"')
	}
	return b.String()
}

func escapePIAttributeValue(value string) string {
	value = strings.ReplaceAll(value, "&", "&amp;")
	value = strings.ReplaceAll(value, `"`, "&quot;")
	value = strings.ReplaceAll(value, "<", "&lt;")
	value = strings.ReplaceAll(value, ">", "&gt;")
	return value
}

func (n *Node) UpdatePIAttributesFromData() {
	if n == nil {
		return
	}
	n.PIAttributes = nil
	attrs, ok := parsePIAttributes(n.DataContent)
	if !ok {
		return
	}
	n.PIAttributes = attrs
}

func parsePIAttributes(data string) ([]Attribute, bool) {
	i := 0
	skipS := func() {
		for i < len(data) && isXMLWhitespace(data[i]) {
			i++
		}
	}
	skipS()
	if i >= len(data) {
		return nil, true
	}
	var attrs []Attribute
	seen := make(map[string]bool)
	for {
		name, consumed, ok := parseXMLName(data[i:])
		if !ok {
			return nil, false
		}
		i += consumed
		skipS()
		if i >= len(data) || data[i] != '=' {
			return nil, false
		}
		i++
		skipS()
		if i >= len(data) || data[i] != '"' && data[i] != '\'' {
			return nil, false
		}
		quote := data[i]
		i++
		var value strings.Builder
		closed := false
		for i < len(data) {
			c := data[i]
			if c == quote {
				i++
				closed = true
				break
			}
			if c == '<' {
				return nil, false
			}
			if c == '&' {
				decoded, consumed, ok := parsePIPseudoAttributeReference(data, i)
				if !ok {
					return nil, false
				}
				value.WriteString(decoded)
				i += consumed
				continue
			}
			value.WriteByte(c)
			i++
		}
		if !closed {
			return nil, false
		}
		if seen[name] {
			return nil, false
		}
		seen[name] = true
		attrs = append(attrs, Attribute{Name: name, Value: value.String()})
		if i >= len(data) {
			return attrs, true
		}
		if !isXMLWhitespace(data[i]) {
			return nil, false
		}
		skipS()
		if i >= len(data) {
			return attrs, true
		}
	}
}

func isXMLWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func parseXMLName(s string) (string, int, bool) {
	if s == "" {
		return "", 0, false
	}
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && size == 1 || !isXMLNameStartChar(r) {
		return "", 0, false
	}
	i := size
	for i < len(s) {
		r, size = utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 || !isXMLNameChar(r) {
			break
		}
		i += size
	}
	return s[:i], i, true
}

func isXMLNameStartChar(r rune) bool {
	return r == ':' || r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' ||
		r >= 0xC0 && r <= 0xD6 || r >= 0xD8 && r <= 0xF6 || r >= 0xF8 && r <= 0x2FF ||
		r >= 0x370 && r <= 0x37D || r >= 0x37F && r <= 0x1FFF ||
		r >= 0x200C && r <= 0x200D || r >= 0x2070 && r <= 0x218F ||
		r >= 0x2C00 && r <= 0x2FEF || r >= 0x3001 && r <= 0xD7FF ||
		r >= 0xF900 && r <= 0xFDCF || r >= 0xFDF0 && r <= 0xFFFD ||
		r >= 0x10000 && r <= 0xEFFFF
}

func isXMLNameChar(r rune) bool {
	return isXMLNameStartChar(r) || r == '-' || r == '.' || r >= '0' && r <= '9' ||
		r == 0xB7 || r >= 0x300 && r <= 0x36F || r >= 0x203F && r <= 0x2040
}

func isXMLChar(r rune) bool {
	return r == 0x9 || r == 0xA || r == 0xD || r >= 0x20 && r <= 0xD7FF ||
		r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF
}

func parsePIPseudoAttributeReference(data string, i int) (string, int, bool) {
	if i+1 >= len(data) || data[i] != '&' {
		return "", 0, false
	}
	if data[i+1] != '#' {
		for _, ent := range []struct{ raw, value string }{
			{"&amp;", "&"},
			{"&lt;", "<"},
			{"&gt;", ">"},
			{"&quot;", `"`},
			{"&apos;", "'"},
		} {
			if strings.HasPrefix(data[i:], ent.raw) {
				return ent.value, len(ent.raw), true
			}
		}
		return "", 0, false
	}
	j := i + 2
	base := 10
	if j < len(data) && data[j] == 'x' {
		base = 16
		j++
	}
	digitStart := j
	value := 0
	for j < len(data) {
		c := data[j]
		d := -1
		switch {
		case c >= '0' && c <= '9':
			d = int(c - '0')
		case base == 16 && c >= 'a' && c <= 'f':
			d = int(c-'a') + 10
		case base == 16 && c >= 'A' && c <= 'F':
			d = int(c-'A') + 10
		}
		if d < 0 || d >= base {
			break
		}
		if value <= 0x10FFFF {
			value = value*base + d
		}
		j++
	}
	if j == digitStart || j >= len(data) || data[j] != ';' {
		return "", 0, false
	}
	r := rune(value)
	if !isXMLChar(r) {
		return "", 0, false
	}
	return string(r), j - i + 1, true
}
