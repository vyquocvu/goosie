package js

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func expandInternalEntities(src string) string {
	lower := strings.ToLower(src)
	doctype := strings.Index(lower, "<!doctype")
	if doctype < 0 {
		return src
	}
	open := strings.IndexByte(src[doctype:], '[')
	if open < 0 {
		return src
	}
	open += doctype
	closing := strings.IndexByte(src[open:], ']')
	if closing < 0 {
		return src
	}
	closing += open
	subset := src[open+1 : closing]
	entity := regexp.MustCompile(`(?s)<!ENTITY\s+([A-Za-z_][A-Za-z0-9_.:-]*)\s+(?:"([^"]*)"|'([^']*)')>`)
	entities := make(map[string]string)
	for _, match := range entity.FindAllStringSubmatch(subset, -1) {
		value := match[2]
		if value == "" {
			value = match[3]
		}
		entities[match[1]] = value
	}
	if len(entities) == 0 {
		return src
	}
	body := src[closing+1:]
	for name, value := range entities {
		body = strings.ReplaceAll(body, "&"+name+";", value)
	}
	return src[:closing+1] + body
}

func ParseXMLDocumentIntoBoundedWithParserCallbacks(doc *dom.Document, src string, mime string, limits dom.ParseLimits,
	onElement func(*dom.Node, []dom.Attribute), onInserted func(*dom.Node), onScript func(*dom.Document, *dom.Node),
) error {
	if doc == nil {
		return fmt.Errorf("XML document is nil")
	}
	if limits.Nodes <= 0 || limits.Depth <= 0 || limits.Attributes <= 0 || limits.AttributeBytes <= 0 {
		return fmt.Errorf("XML parse limits must all be positive")
	}
	if strings.Contains(strings.ToLower(mime), "xhtml") {
		src = expandInternalEntities(src)
	}
	doc.IsXML = true
	doc.CharacterSet = "UTF-8"
	doc.ContentType = mime
	entities := parseXMLInternalEntities(src)
	if err := validateXMLDocumentWithLimits(src, entities, limits); err != nil {
		return err
	}
	nodes, err := parseXMLNodesWithCallbacks(src, doc, entities, onElement, onInserted, onScript)
	if err != nil {
		return err
	}
	for _, n := range nodes {
		if n.Parent != &doc.Node {
			doc.Node.AppendChild(n)
		}
	}
	setDocShortcuts(doc)
	return nil
}

func ParseXMLFragmentBounded(context *dom.Node, src string, limits dom.ParseLimits) (*dom.Node, error) {
	if context == nil || !context.Element() {
		return nil, fmt.Errorf("XML fragment parsing requires an element context")
	}
	if len(src) > maxXMLFragmentBytes {
		return nil, fmt.Errorf("XML fragment input byte limit exceeded")
	}
	bindings := map[string]string{}
	var ancestors []*dom.Node
	for node := context; node != nil; node = node.Parent {
		ancestors = append(ancestors, node)
	}
	for i := len(ancestors) - 1; i >= 0; i-- {
		for _, attr := range ancestors[i].Attr {
			switch {
			case attr.Name == "xmlns":
				bindings[""] = attr.Value
			case strings.HasPrefix(attr.Name, "xmlns:"):
				bindings[strings.TrimPrefix(attr.Name, "xmlns:")] = attr.Value
			}
		}
	}
	if _, declared := bindings[""]; !declared && context.NamespaceURI != "" {
		bindings[""] = context.NamespaceURI
	}
	var wrapper strings.Builder
	wrapper.WriteString("<goosie-fragment")
	prefixes := make([]string, 0, len(bindings))
	for prefix := range bindings {
		if prefix != "xml" && prefix != "xmlns" {
			prefixes = append(prefixes, prefix)
		}
	}
	sort.Strings(prefixes)
	for _, prefix := range prefixes {
		if prefix == "" {
			wrapper.WriteString(` xmlns="`)
		} else {
			wrapper.WriteString(" xmlns:")
			wrapper.WriteString(prefix)
			wrapper.WriteString(`="`)
		}
		wrapper.WriteString(escapeXMLAttr(bindings[prefix]))
		wrapper.WriteByte('"')
	}
	wrapper.WriteByte('>')
	wrapper.WriteString(src)
	wrapper.WriteString("</goosie-fragment>")
	doc, err := ParseXMLDocumentBounded(wrapper.String(), "application/xml", limits)
	if err != nil {
		return nil, err
	}
	parsedWrapper := doc.HTML
	if parsedWrapper == nil || parsedWrapper.Data != "goosie-fragment" {
		return nil, fmt.Errorf("XML fragment wrapper was not parsed")
	}
	fragment := doc.NewDocumentFragment()
	const htmlNamespace = "http://www.w3.org/1999/xhtml"
	var appendChildren func(*dom.Node)
	appendChildren = func(parent *dom.Node) {
		for child := parent.FirstChild; child != nil; {
			next := child.NextSibling
			if child.Element() && child.NamespaceURI == htmlNamespace &&
				(child.Data == "html" || child.Data == "head" || child.Data == "body") {
				appendChildren(child)
			} else {
				fragment.AppendChild(child)
			}
			child = next
		}
	}
	appendChildren(parsedWrapper)
	return fragment, nil
}

const maxXMLFragmentBytes = 1 << 20

func xmlParserErrorDocument(mime string, err error, source string, limits dom.ParseLimits) *dom.Document {
	doc := dom.NewDocument()
	doc.IsXML = true
	doc.CharacterSet = "UTF-8"
	doc.ContentType = mime
	p := &xmlParser{input: source, doc: doc}
	nodeCount := 0
parseProlog:
	for p.pos < len(source) && nodeCount < limits.Nodes {
		p.skipWhitespace()
		if p.pos+1 >= len(source) || p.input[p.pos] != '<' {
			break
		}
		switch p.input[p.pos+1] {
		case '?':
			node, perr := p.parseProcessingInstruction()
			if perr != nil {
				break parseProlog
			}
			if node != nil {
				doc.Node.AppendChild(node)
				nodeCount++
			}
		case '!':
			if strings.HasPrefix(p.input[p.pos:], "<!--") {
				p.pos += 4
				end := strings.Index(p.input[p.pos:], "-->")
				if end < 0 {
					break parseProlog
				}
				doc.Node.AppendChild(doc.NewComment(p.input[p.pos : p.pos+end]))
				p.pos += end + 3
				nodeCount++
				continue
			}
			if strings.HasPrefix(p.input[p.pos:], "<!DOCTYPE") {
				doctype, derr := p.parseDoctype()
				if derr != nil {
					break parseProlog
				}
				doc.Node.AppendChild(doctype)
				nodeCount++
				continue
			}
			break parseProlog
		default:
			break parseProlog
		}
	}
	root := doc.NewElement("parsererror")
	root.Namespace = dom.NSOther
	root.NamespaceURI = "http://www.mozilla.org/newlayout/xml/parsererror.xml"
	root.AppendChild(doc.NewText(err.Error()))
	doc.Node.AppendChild(root)
	doc.HTML = root
	return doc
}

func markParsedScriptsStarted(root *dom.Node) {
	if root == nil {
		return
	}
	if root.Type == dom.NodeElement && root.Data == "script" {
		root.ScriptAlreadyStarted = true
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		markParsedScriptsStarted(child)
	}
}
