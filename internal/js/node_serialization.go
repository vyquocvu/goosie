package js

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) serializeChildren(node *dom.Node) string {
	var sb strings.Builder
	r.serializeChildrenSeen(&sb, node, make(map[*dom.Node]struct{}))
	return sb.String()
}

func (r *Runtime) serializeChildrenSeen(sb *strings.Builder, node *dom.Node, seen map[*dom.Node]struct{}) {
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		if _, exists := seen[child]; exists {
			break
		}
		if child.Type == dom.NodeText && rawTextSerializationElement(node) {
			sb.WriteString(child.DataContent)
		} else {
			r.serializeNodeSeen(sb, child, seen)
		}
		child = next
	}
}

func rawTextSerializationElement(node *dom.Node) bool {
	if node == nil || !node.Element() || node.Namespace != dom.NSHTML {
		return false
	}
	switch strings.ToLower(node.Data) {
	case "noscript":
		return !insideTemplateContents(node)
	case "iframe", "noembed", "noframes", "plaintext", "script", "style", "xmp":
		return true
	default:
		return false
	}
}

func insideTemplateContents(node *dom.Node) bool {
	for current := node; current != nil; current = current.Parent {
		if current.Type == dom.NodeDocumentFragment && current.TemplateHost != nil {
			return true
		}
	}
	return false
}

func (r *Runtime) serializeNode(sb *strings.Builder, n *dom.Node) {
	r.serializeNodeSeen(sb, n, make(map[*dom.Node]struct{}))
}

func (r *Runtime) serializeNodeSeen(sb *strings.Builder, n *dom.Node, seen map[*dom.Node]struct{}) {
	if n == nil {
		return
	}
	if _, exists := seen[n]; exists {
		return
	}
	seen[n] = struct{}{}
	switch n.Type {
	case dom.NodeText:
		sb.WriteString(escapeHTML(n.DataContent))
	case dom.NodeElement:
		tag := strings.ToLower(n.Data)
		sb.WriteString("<")
		sb.WriteString(tag)
		if !n.HasAttribute("is") && r.customElementCandidates != nil {
			if is := r.customElementCandidates[n]; is != "" {
				sb.WriteString(` is="`)
				sb.WriteString(escapeAttr(is))
				sb.WriteString(`"`)
			}
		}
		for _, a := range n.Attr {
			sb.WriteString(" ")
			sb.WriteString(a.Name)
			sb.WriteString(`="`)
			sb.WriteString(escapeAttr(a.Value))
			sb.WriteString(`"`)
		}
		if voidElements[tag] {
			sb.WriteString(">")
			return
		}
		sb.WriteString(">")
		children := n
		if n.IsHTMLTemplate() {
			children = n.TemplateContent()
		}
		r.serializeChildrenSeen(sb, children, seen)
		sb.WriteString("</")
		sb.WriteString(tag)
		sb.WriteString(">")
	case dom.NodeComment:
		sb.WriteString("<!--")
		sb.WriteString(n.DataContent)
		sb.WriteString("-->")
	}
}

func escapeHTML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\u00a0", "&nbsp;")
	return s
}

func escapeAttr(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}
