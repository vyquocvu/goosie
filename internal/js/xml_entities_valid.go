package js

import (
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vyquocvu/goosie/internal/dom"
)

func decodeXMLEntities(source string, entities map[string]string) (string, error) {
	return decodeXMLEntitiesDepth(source, entities, 0)
}

func decodeXMLEntitiesDepth(source string, entities map[string]string, depth int) (string, error) {
	if depth > 8 {
		return "", fmt.Errorf("XML entity expansion depth exceeded")
	}
	if !strings.ContainsRune(source, '&') {
		return source, nil
	}
	var result strings.Builder
	for len(source) != 0 {
		amp := strings.IndexByte(source, '&')
		if amp < 0 {
			result.WriteString(source)
			break
		}
		result.WriteString(source[:amp])
		source = source[amp+1:]
		semi := strings.IndexByte(source, ';')
		if semi < 0 {
			return "", fmt.Errorf("unterminated XML entity reference")
		}
		name := source[:semi]
		replacement, err := decodeXMLEntity(name, entities, depth)
		if err != nil {
			return "", err
		}
		result.WriteString(replacement)
		source = source[semi+1:]
		if result.Len() > 1<<20 {
			return "", fmt.Errorf("XML entity expansion size exceeded")
		}
	}
	return result.String(), nil
}

func decodeXMLEntity(name string, entities map[string]string, depth int) (string, error) {
	switch name {
	case "amp":
		return "&", nil
	case "lt":
		return "<", nil
	case "gt":
		return ">", nil
	case "quot":
		return `"`, nil
	case "apos":
		return "'", nil
	}
	if strings.HasPrefix(name, "#") {
		base := 10
		digits := name[1:]
		if strings.HasPrefix(digits, "x") || strings.HasPrefix(digits, "X") {
			base = 16
			digits = digits[1:]
		}
		if digits == "" {
			return "", fmt.Errorf("malformed XML character reference")
		}
		codePoint, err := strconv.ParseInt(digits, base, 32)
		if err != nil || !isXMLCharacter(rune(codePoint)) {
			return "", fmt.Errorf("invalid XML character reference")
		}
		return string(rune(codePoint)), nil
	}
	value, ok := entities[name]
	if !ok {
		return "", fmt.Errorf("undefined XML entity %q", name)
	}
	return decodeXMLEntitiesDepth(value, entities, depth+1)
}

func isXMLCharacter(r rune) bool {
	return r == 0x9 || r == 0xA || r == 0xD || r >= 0x20 && r <= 0xD7FF ||
		r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF
}

func validateXMLDocument(source string, entities map[string]string) error {
	return validateXMLDocumentWithLimits(source, entities, dom.ParseLimits{
		Nodes: 4096, Depth: 64, Attributes: 256, AttributeBytes: 8192,
	})
}

func validateXMLDocumentWithLimits(source string, entities map[string]string, limits dom.ParseLimits) error {
	if !utf8.ValidString(source) {
		return fmt.Errorf("invalid UTF-8 in XML document")
	}
	for _, character := range source {
		if !isXMLCharacter(character) {
			return fmt.Errorf("invalid XML character U+%04X", character)
		}
	}
	decoder := xml.NewDecoder(strings.NewReader(source))
	decoder.Strict = true
	decoder.Entity = entities
	depth, roots, doctypes, nodes, attributeCount, attributeBytes := 0, 0, 0, 0, 0, 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch token := token.(type) {
		case xml.StartElement:
			nodes++
			attributeCount += len(token.Attr)
			for _, attr := range token.Attr {
				attributeBytes += len(attr.Name.Local) + len(attr.Name.Space) + len(attr.Value)
			}
			if nodes > limits.Nodes {
				return fmt.Errorf("XML node limit exceeded (%d)", limits.Nodes)
			}
			if attributeCount > limits.Attributes {
				return fmt.Errorf("XML attribute limit exceeded (%d)", limits.Attributes)
			}
			if attributeBytes > limits.AttributeBytes {
				return fmt.Errorf("XML attribute byte limit exceeded (%d)", limits.AttributeBytes)
			}
			if depth == 0 {
				roots++
			}
			depth++
			if depth > limits.Depth {
				return fmt.Errorf("XML depth limit exceeded (%d)", limits.Depth)
			}
		case xml.EndElement:
			depth--
			if depth < 0 {
				return fmt.Errorf("unexpected XML end element")
			}
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(token)) != "" {
				return fmt.Errorf("character data outside XML document element")
			}
			if depth > 0 {
				nodes++
			}
			if nodes > limits.Nodes {
				return fmt.Errorf("XML node limit exceeded (%d)", limits.Nodes)
			}
		case xml.Directive:
			if strings.HasPrefix(strings.TrimSpace(string(token)), "DOCTYPE") {
				doctypes++
				if doctypes > 1 || roots > 0 {
					return fmt.Errorf("misplaced XML doctype")
				}
			}
		case xml.Comment, xml.ProcInst:
			nodes++
			if nodes > limits.Nodes {
				return fmt.Errorf("XML node limit exceeded (%d)", limits.Nodes)
			}
		}
	}
	if roots != 1 || depth != 0 {
		return fmt.Errorf("XML document must contain exactly one complete document element")
	}
	return nil
}

func parseXMLInternalEntities(source string) map[string]string {
	doctype := strings.Index(source, "<!DOCTYPE")
	if doctype < 0 {
		return nil
	}
	start := doctype + len("<!DOCTYPE")
	quote := byte(0)
	open := -1
	for i := start; i < len(source); i++ {
		c := source[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
		} else if c == '[' {
			open = i
			break
		} else if c == '>' {
			return nil
		}
	}
	if open < 0 {
		return nil
	}
	quote = 0
	depth := 1
	close := -1
	for i := open + 1; i < len(source); i++ {
		c := source[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
		} else if c == '[' {
			depth++
		} else if c == ']' {
			depth--
			if depth == 0 {
				close = i
				break
			}
		}
	}
	if close < 0 {
		return nil
	}
	subset := source[open+1 : close]
	entities := make(map[string]string)
	for offset := 0; offset < len(subset); {
		if strings.HasPrefix(subset[offset:], "<!--") {
			if end := strings.Index(subset[offset+4:], "-->"); end >= 0 {
				offset += 4 + end + len("-->")
				continue
			}
			break
		}
		rel := strings.Index(subset[offset:], "<!ENTITY")
		if rel < 0 {
			break
		}
		offset += rel + len("<!ENTITY")
		for offset < len(subset) && isXMLSpace(subset[offset]) {
			offset++
		}
		if offset < len(subset) && subset[offset] == '%' {
			if end := strings.IndexByte(subset[offset:], '>'); end >= 0 {
				offset += end + 1
				continue
			}
			break
		}
		nameStart := offset
		for offset < len(subset) && isXMLNameByte(subset[offset]) {
			offset++
		}
		name := subset[nameStart:offset]
		for offset < len(subset) && isXMLSpace(subset[offset]) {
			offset++
		}
		if name == "" || offset >= len(subset) || subset[offset] != '\'' && subset[offset] != '"' {
			if end := strings.IndexByte(subset[offset:], '>'); end >= 0 {
				offset += end + 1
				continue
			}
			break
		}
		q := subset[offset]
		offset++
		valueStart := offset
		for offset < len(subset) && subset[offset] != q {
			offset++
		}
		if offset >= len(subset) {
			break
		}
		entities[name] = subset[valueStart:offset]
		offset++
	}
	return entities
}

func isXMLSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func isXMLNameByte(c byte) bool {
	return c == ':' || c == '_' || c == '-' || c == '.' || c >= '0' && c <= '9' ||
		c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= 0x80
}

func validXMLQName(name string) bool {
	parts := strings.Split(name, ":")
	if len(parts) > 2 || len(parts) == 0 {
		return false
	}
	for _, part := range parts {
		if !validXMLNCName(part) {
			return false
		}
	}
	return true
}

func validateDOMElementQName(namespace, qualifiedName string) (prefix, localName, exception string) {
	localName = qualifiedName
	if colon := strings.IndexByte(qualifiedName, ':'); colon >= 0 {
		prefix = qualifiedName[:colon]
		localName = qualifiedName[colon+1:]
		if !validDOMNamespacePrefix(prefix) {
			return prefix, localName, "InvalidCharacterError"
		}
	}
	if !validDOMElementLocalName(localName) {
		return prefix, localName, "InvalidCharacterError"
	}

	if prefix != "" && namespace == "" {
		return prefix, localName, "NamespaceError"
	}
	if prefix == "xml" && namespace != "http://www.w3.org/XML/1998/namespace" {
		return prefix, localName, "NamespaceError"
	}
	const xmlnsNamespace = "http://www.w3.org/2000/xmlns/"
	if (qualifiedName == "xmlns" || prefix == "xmlns") && namespace != xmlnsNamespace {
		return prefix, localName, "NamespaceError"
	}
	if namespace == xmlnsNamespace && qualifiedName != "xmlns" && prefix != "xmlns" {
		return prefix, localName, "NamespaceError"
	}
	return prefix, localName, ""
}

func validDOMNamespacePrefix(prefix string) bool {
	if prefix == "" {
		return false
	}
	for _, r := range prefix {
		if r == 0 || r == '/' || r == '>' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			return false
		}
	}
	return true
}

func validDOMElementLocalName(name string) bool {
	if name == "" {
		return false
	}
	runes := []rune(name)
	first := runes[0]
	if first >= 'A' && first <= 'Z' || first >= 'a' && first <= 'z' {
		for _, r := range runes {
			if r == 0 || r == '/' || r == '>' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
				return false
			}
		}
		return true
	}
	if first != ':' && first != '_' && first < 0x80 {
		return false
	}
	for _, r := range runes[1:] {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' ||
			r == '-' || r == '.' || r == ':' || r == '_' || r >= 0x80 {
			continue
		}
		return false
	}
	return true
}

func validXMLNCName(name string) bool {
	if name == "" {
		return false
	}
	first := true
	for _, character := range name {
		if first {
			if !isXMLNameStart(character) {
				return false
			}
			first = false
			continue
		}
		if !isXMLNameStart(character) && !unicode.IsDigit(character) && character != '-' && character != '.' &&
			character != 0xB7 && !(character >= 0x0300 && character <= 0x036F) && !(character >= 0x203F && character <= 0x2040) {
			return false
		}
	}
	return true
}

func isXMLNameStart(character rune) bool {
	return character == '_' || unicode.IsLetter(character) ||
		character >= 0xC0 && character <= 0xD6 || character >= 0xD8 && character <= 0xF6 ||
		character >= 0xF8 && character <= 0x2FF || character >= 0x370 && character <= 0x37D ||
		character >= 0x37F && character <= 0x1FFF || character >= 0x200C && character <= 0x200D ||
		character >= 0x2070 && character <= 0x218F || character >= 0x2C00 && character <= 0x2FEF ||
		character >= 0x3001 && character <= 0xD7FF || character >= 0xF900 && character <= 0xFDCF ||
		character >= 0xFDF0 && character <= 0xFFFD || character >= 0x10000 && character <= 0xEFFFF
}
