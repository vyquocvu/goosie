package js

import (
	"fmt"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

type xmlParser struct {
	input           string
	pos             int
	doc             *dom.Document
	namespaceScopes []map[string]string
	entities        map[string]string
	onElement       func(*dom.Node, []dom.Attribute)
	onInserted      func(*dom.Node)
	onScript        func(*dom.Document, *dom.Node)
}

func parseXMLNodes(src string, doc *dom.Document, entities map[string]string) ([]*dom.Node, error) {
	return parseXMLNodesWithCallbacks(src, doc, entities, nil, nil, nil)
}

func parseXMLNodesWithCallbacks(src string, doc *dom.Document, entities map[string]string,
	onElement func(*dom.Node, []dom.Attribute), onInserted func(*dom.Node), onScript func(*dom.Document, *dom.Node),
) ([]*dom.Node, error) {
	p := &xmlParser{
		input:      src,
		doc:        doc,
		entities:   entities,
		onElement:  onElement,
		onInserted: onInserted,
		onScript:   onScript,
		namespaceScopes: []map[string]string{{
			"xml":   "http://www.w3.org/XML/1998/namespace",
			"xmlns": "http://www.w3.org/2000/xmlns/",
		}},
	}
	var nodes []*dom.Node
	for p.pos < len(p.input) {
		p.skipWhitespace()
		if p.pos >= len(p.input) {
			break
		}
		if p.input[p.pos] == '<' {
			if p.pos+1 < len(p.input) {
				switch p.input[p.pos+1] {
				case '?':
					node, err := p.parseProcessingInstruction()
					if err != nil {
						return nil, err
					}
					if node != nil {
						nodes = append(nodes, node)
					}
					continue
				case '!':
					if p.pos+3 < len(p.input) && p.input[p.pos+2] == '-' && p.input[p.pos+3] == '-' {
						p.pos += 4
						end := strings.Index(p.input[p.pos:], "-->")
						if end >= 0 {
							data := p.input[p.pos : p.pos+end]
							nodes = append(nodes, doc.NewComment(data))
							p.pos += end + 3
						} else {
							p.pos = len(p.input)
						}
						continue
					}
					if p.pos+8 < len(p.input) && strings.HasPrefix(p.input[p.pos+2:], "DOCTYPE") {
						doctype, err := p.parseDoctype()
						if err != nil {
							return nil, err
						}
						nodes = append(nodes, doctype)
						continue
					}
					if strings.HasPrefix(p.input[p.pos+2:], "[CDATA[") {
						p.pos += 9
						end := strings.Index(p.input[p.pos:], "]]>")
						if end >= 0 {
							data := p.input[p.pos : p.pos+end]
							nodes = append(nodes, doc.NewCDATASection(data))
							p.pos += end + 3
						} else {
							p.pos = len(p.input)
						}
						continue
					}
					p.pos += 2
					end := strings.Index(p.input[p.pos:], ">")
					if end >= 0 {
						p.pos += end + 1
					} else {
						p.pos = len(p.input)
					}
					continue
				case '/':
					return nil, fmt.Errorf("unexpected XML closing tag")
				default:
					for _, pending := range nodes {
						if pending.Parent == nil {
							doc.Node.AppendChild(pending)
						}
					}
					n, err := p.parseElement(&doc.Node)
					if err != nil {
						return nil, err
					}
					if n != nil {
						nodes = append(nodes, n)
					}
				}
			} else {
				p.pos++
			}
		} else {
			start := p.pos
			for p.pos < len(p.input) && p.input[p.pos] != '<' {
				p.pos++
			}
			text := p.input[start:p.pos]
			if strings.TrimSpace(text) != "" {
				nodes = append(nodes, doc.NewText(text))
			}
		}
	}
	for _, pending := range nodes {
		if pending.Parent == nil {
			doc.Node.AppendChild(pending)
		}
	}
	return nodes, nil
}

func (p *xmlParser) parseProcessingInstruction() (*dom.Node, error) {
	start := p.pos
	p.pos += 2
	contentStart := p.pos
	end := strings.Index(p.input[p.pos:], "?>")
	if end < 0 {
		return nil, fmt.Errorf("unterminated XML processing instruction")
	}
	content := p.input[contentStart : contentStart+end]
	p.pos = contentStart + end + 2
	targetEnd := strings.IndexAny(content, " \t\r\n")
	target, data := content, ""
	if targetEnd >= 0 {
		target, data = content[:targetEnd], strings.TrimLeft(content[targetEnd:], " \t\r\n")
	}
	if !validXMLQName(target) {
		return nil, fmt.Errorf("invalid XML processing instruction target %q", target)
	}
	if start == 0 && strings.EqualFold(target, "xml") {
		return nil, nil
	}
	return p.doc.NewProcessingInstruction(target, data), nil
}

func (p *xmlParser) parseDoctype() (*dom.Node, error) {
	const opener = "<!DOCTYPE"
	p.pos += len(opener)
	start := p.pos
	quote := byte(0)
	subsetDepth := 0
	for p.pos < len(p.input) {
		c := p.input[p.pos]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
		} else {
			switch c {
			case '\'', '"':
				quote = c
			case '[':
				subsetDepth++
			case ']':
				if subsetDepth > 0 {
					subsetDepth--
				}
			case '>':
				if subsetDepth == 0 {
					body := strings.TrimSpace(p.input[start:p.pos])
					p.pos++
					return parseXMLDoctypeBody(body, p.doc)
				}
			}
		}
		p.pos++
	}
	return nil, fmt.Errorf("unterminated XML doctype")
}

func parseXMLDoctypeBody(body string, doc *dom.Document) (*dom.Node, error) {
	nameEnd := strings.IndexAny(body, " \t\r\n[")
	if nameEnd < 0 {
		nameEnd = len(body)
	}
	name := body[:nameEnd]
	if name == "" {
		return nil, fmt.Errorf("XML doctype is missing a name")
	}
	rest := strings.TrimSpace(body[nameEnd:])
	var publicID, systemID string
	if strings.HasPrefix(rest, "PUBLIC") {
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "PUBLIC"))
		var ok bool
		publicID, rest, ok = takeXMLQuoted(rest)
		if !ok {
			return nil, fmt.Errorf("XML doctype PUBLIC identifier is malformed")
		}
		systemID, rest, ok = takeXMLQuoted(rest)
		if !ok {
			return nil, fmt.Errorf("XML doctype SYSTEM identifier is missing")
		}
	} else if strings.HasPrefix(rest, "SYSTEM") {
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "SYSTEM"))
		var ok bool
		systemID, rest, ok = takeXMLQuoted(rest)
		if !ok {
			return nil, fmt.Errorf("XML doctype SYSTEM identifier is malformed")
		}
	}
	node := doc.NewDoctype(name)
	node.DoctypeName = name
	node.PublicID = publicID
	node.SystemID = systemID
	return node, nil
}

func takeXMLQuoted(src string) (value, rest string, ok bool) {
	src = strings.TrimSpace(src)
	if len(src) < 2 || src[0] != '\'' && src[0] != '"' {
		return "", src, false
	}
	quote := src[0]
	end := strings.IndexByte(src[1:], quote)
	if end < 0 {
		return "", src, false
	}
	end++
	return src[1:end], src[end+1:], true
}

func (p *xmlParser) parseElement(parent *dom.Node) (*dom.Node, error) {
	if p.pos >= len(p.input) || p.input[p.pos] != '<' {
		return nil, nil
	}
	p.pos++

	tagStart := p.pos
	for p.pos < len(p.input) {
		c := p.input[p.pos]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '>' || c == '/' {
			break
		}
		p.pos++
	}
	tag := p.input[tagStart:p.pos]
	if !validXMLQName(tag) {
		return nil, fmt.Errorf("invalid XML element name %q", tag)
	}

	n := p.doc.NewElement(tag)
	if colon := strings.IndexByte(tag, ':'); colon >= 0 {
		n.Prefix = tag[:colon]
	}
	selfClosing := false

	seenAttributes := make(map[string]bool)
	for {
		p.skipWhitespace()
		if p.pos >= len(p.input) {
			break
		}
		if p.input[p.pos] == '>' {
			p.pos++
			break
		}
		if p.input[p.pos] == '/' && p.pos+1 < len(p.input) && p.input[p.pos+1] == '>' {
			p.pos += 2
			selfClosing = true
			break
		}
		name, value := p.parseAttr()
		if !validXMLQName(name) {
			return nil, fmt.Errorf("invalid XML attribute name %q", name)
		}
		if seenAttributes[name] {
			return nil, fmt.Errorf("duplicate XML attribute %q", name)
		}
		seenAttributes[name] = true
		n.Attr = append(n.Attr, dom.Attribute{Name: name, Value: value})
	}

	parentNamespaces := p.namespaceScopes[len(p.namespaceScopes)-1]
	namespaces := make(map[string]string, len(parentNamespaces)+len(n.Attr))
	for prefix, uri := range parentNamespaces {
		namespaces[prefix] = uri
	}
	for i := range n.Attr {
		a := &n.Attr[i]
		switch {
		case a.Name == "xmlns":
			if a.Value == "http://www.w3.org/2000/xmlns/" || a.Value == "http://www.w3.org/XML/1998/namespace" {
				return nil, fmt.Errorf("invalid default XML namespace declaration")
			}
			a.Namespace = dom.NSOther
			a.NamespaceURI = "http://www.w3.org/2000/xmlns/"
			namespaces[""] = a.Value
		case strings.HasPrefix(a.Name, "xmlns:"):
			prefix := strings.TrimPrefix(a.Name, "xmlns:")
			if prefix == "xmlns" || a.Value == "" || a.Value == "http://www.w3.org/2000/xmlns/" ||
				prefix == "xml" && a.Value != "http://www.w3.org/XML/1998/namespace" ||
				prefix != "xml" && a.Value == "http://www.w3.org/XML/1998/namespace" {
				return nil, fmt.Errorf("invalid XML namespace binding for prefix %q", prefix)
			}
			a.Namespace = dom.NSOther
			a.NamespaceURI = "http://www.w3.org/2000/xmlns/"
			namespaces[prefix] = a.Value
		}
	}
	if colon := strings.IndexByte(tag, ':'); colon >= 0 {
		prefix := tag[:colon]
		n.NamespaceURI = namespaces[prefix]
		if n.NamespaceURI == "" {
			return nil, fmt.Errorf("unbound XML namespace prefix %q", prefix)
		}
	} else {
		n.NamespaceURI = namespaces[""]
	}
	switch n.NamespaceURI {
	case "":
		n.Namespace = dom.NSOther
	case "http://www.w3.org/1999/xhtml":
		n.Namespace = dom.NSHTML
	case "http://www.w3.org/2000/svg":
		n.Namespace = dom.NSSVG
	case "http://www.w3.org/1998/Math/MathML":
		n.Namespace = dom.NSMathML
	case "http://www.w3.org/XML/1998/namespace":
		n.Namespace = dom.NSXML
	default:
		if n.NamespaceURI != "" {
			n.Namespace = dom.NSOther
		}
	}
	if n.Namespace == dom.NSHTML {
		if dom.IsValidCustomElementName(n.Data) {
			n.CustomElementUndefined = true
		} else {
			for _, attr := range n.Attr {
				if attr.Namespace == dom.NSHTML && attr.NamespaceURI == "" && attr.Name == "is" {
					n.CustomElementUndefined = true
					break
				}
			}
		}
	}
	for i := range n.Attr {
		a := &n.Attr[i]
		if a.NamespaceURI == "http://www.w3.org/2000/xmlns/" {
			continue
		}
		if colon := strings.IndexByte(a.Name, ':'); colon >= 0 {
			prefix := a.Name[:colon]
			a.NamespaceURI = namespaces[prefix]
			if a.NamespaceURI == "" {
				return nil, fmt.Errorf("unbound XML namespace prefix %q", prefix)
			}
			switch a.NamespaceURI {
			case "http://www.w3.org/XML/1998/namespace":
				a.Namespace = dom.NSXML
			case "":
				a.Namespace = dom.NSHTML
			default:
				a.Namespace = dom.NSOther
			}
		}
	}
	if p.onElement != nil {
		p.onElement(n, append([]dom.Attribute(nil), n.Attr...))
	}
	if parent != nil {
		parent.AppendChild(n)
		if n.Namespace == dom.NSHTML {
			switch n.Data {
			case "html":
				if parent == &p.doc.Node {
					p.doc.HTML = n
				}
			case "head":
				if p.doc.Head == nil {
					p.doc.Head = n
				}
			case "body":
				if p.doc.Body == nil {
					p.doc.Body = n
				}
			}
		}
		if p.onInserted != nil {
			p.onInserted(n)
		}
	}
	if selfClosing {
		if p.onScript != nil && n.Data == "script" {
			p.onScript(p.doc, n)
		}
		return n, nil
	}
	p.namespaceScopes = append(p.namespaceScopes, namespaces)
	defer func() { p.namespaceScopes = p.namespaceScopes[:len(p.namespaceScopes)-1] }()

	for p.pos < len(p.input) {
		if p.input[p.pos] == '<' {
			if p.pos+1 < len(p.input) && p.input[p.pos+1] == '/' {
				p.pos += 2
				endTag := p.readName()
				if endTag != tag {
					return nil, fmt.Errorf("mismatched XML closing tag %q for %q", endTag, tag)
				}
				p.skipWhitespace()
				if p.pos >= len(p.input) || p.input[p.pos] != '>' {
					return nil, fmt.Errorf("malformed XML closing tag")
				}
				p.pos++
				if p.onScript != nil && n.Data == "script" {
					p.onScript(p.doc, n)
				}
				return n, nil
			}
			if p.pos+1 < len(p.input) && p.input[p.pos+1] == '?' {
				pi, err := p.parseProcessingInstruction()
				if err != nil {
					return nil, err
				}
				if pi != nil {
					n.AppendChild(pi)
				}
				continue
			}
			if p.pos+1 < len(p.input) && p.input[p.pos+1] == '!' {
				if p.pos+3 < len(p.input) && p.input[p.pos+2] == '-' && p.input[p.pos+3] == '-' {
					p.pos += 4
					end := strings.Index(p.input[p.pos:], "-->")
					if end >= 0 {
						data := p.input[p.pos : p.pos+end]
						n.AppendChild(p.doc.NewComment(data))
						p.pos += end + 3
					} else {
						p.pos = len(p.input)
					}
					continue
				}
				if strings.HasPrefix(p.input[p.pos+2:], "[CDATA[") {
					p.pos += 9
					end := strings.Index(p.input[p.pos:], "]]>")
					if end >= 0 {
						data := p.input[p.pos : p.pos+end]
						n.AppendChild(p.doc.NewCDATASection(data))
						p.pos += end + 3
					} else {
						p.pos = len(p.input)
					}
					continue
				}
				p.pos += 2
				end := strings.Index(p.input[p.pos:], ">")
				if end >= 0 {
					p.pos += end + 1
				} else {
					p.pos = len(p.input)
				}
				continue
			}
			_, err := p.parseElement(n)
			if err != nil {
				return nil, err
			}
		} else {
			start := p.pos
			for p.pos < len(p.input) && p.input[p.pos] != '<' {
				p.pos++
			}
			text := p.input[start:p.pos]
			decoded, err := decodeXMLEntities(text, p.entities)
			if err != nil {
				return nil, err
			}
			text = decoded
			if text != "" {
				n.AppendChild(p.doc.NewText(text))
			}
		}
	}
	return nil, fmt.Errorf("unterminated XML element %q", tag)
}

func (p *xmlParser) readName() string {
	start := p.pos
	for p.pos < len(p.input) {
		c := p.input[p.pos]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '>' || c == '/' || c == '=' || c == '"' || c == '\'' {
			break
		}
		p.pos++
	}
	return p.input[start:p.pos]
}

func (p *xmlParser) parseAttr() (name, value string) {
	name = p.readName()
	if name == "" {
		if p.pos < len(p.input) {
			p.pos++
		}
		return "", ""
	}
	p.skipWhitespace()
	if p.pos >= len(p.input) || p.input[p.pos] != '=' {
		return name, ""
	}
	p.pos++
	p.skipWhitespace()
	if p.pos >= len(p.input) {
		return name, ""
	}
	quote := p.input[p.pos]
	if quote == '"' || quote == '\'' {
		p.pos++
		start := p.pos
		for p.pos < len(p.input) && p.input[p.pos] != quote {
			p.pos++
		}
		value = p.input[start:p.pos]
		if p.pos < len(p.input) {
			p.pos++
		}
	} else {
		start := p.pos
		for p.pos < len(p.input) {
			c := p.input[p.pos]
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '>' || c == '/' {
				break
			}
			p.pos++
		}
		value = p.input[start:p.pos]
	}
	value, _ = decodeXMLEntities(value, p.entities)
	return name, value
}

func (p *xmlParser) skipWhitespace() {
	for p.pos < len(p.input) {
		c := p.input[p.pos]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			break
		}
		p.pos++
	}
}
