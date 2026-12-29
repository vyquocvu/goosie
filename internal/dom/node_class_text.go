package dom

import "strings"

func IsImageInput(n *Node) bool {
	return n != nil && n.Element() && n.Namespace == NSHTML && n.Data == "input" &&
		strings.EqualFold(strings.TrimSpace(n.GetAttribute("type")), "image")
}

func IsDraggable(n *Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	switch strings.ToLower(n.GetAttribute("draggable")) {
	case "true":
		return true
	case "false":
		return false
	}
	switch n.Data {
	case "img":
		return true
	case "a":
		return n.GetAttribute("href") != ""
	}
	return false
}

func SplitClassNames(s string) []string {
	var out []string
	var seen map[string]bool
	start := -1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\t', '\n', '\f', '\r', ' ':
			if start >= 0 {
				out, seen = appendUniqueClass(out, seen, s[start:i])
				start = -1
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		out, seen = appendUniqueClass(out, seen, s[start:])
	}
	return out
}

func appendUniqueClass(out []string, seen map[string]bool, token string) ([]string, map[string]bool) {
	if token == "" {
		return out, seen
	}
	if seen != nil {
		if seen[token] {
			return out, seen
		}
		seen[token] = true
		return append(out, token), seen
	}
	for _, existing := range out {
		if existing == token {
			return out, seen
		}
	}
	if len(out) >= 16 {
		seen = make(map[string]bool, len(out)+1)
		for _, existing := range out {
			seen[existing] = true
		}
		seen[token] = true
		return append(out, token), seen
	}
	return append(out, token), seen
}

func ClassNamesMatchFold(have, want []string) bool {
	for _, w := range want {
		wl := asciiLower(w)
		found := false
		for _, h := range have {
			if asciiLower(h) == wl {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func ClassNamesMatch(have, want []string) bool {
	for _, w := range want {
		found := false
		for _, h := range have {
			if h == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (n *Node) ClassList() []string {
	if n.classValid {
		return n.classNames
	}
	if len(n.Attr) == 0 {
		n.classNames = nil
		n.classValid = true
		return nil
	}
	value := ""
	for _, a := range n.Attr {
		if a.Name == "class" {
			value = a.Value
			break
		}
	}
	if value == "" {
		n.classNames = nil
		n.classValid = true
		return nil
	}
	names := SplitClassNames(value)
	n.classNames = names
	n.classValid = true
	return names
}

func (n *Node) ChildElements() []*Node {
	var els []*Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Element() {
			els = append(els, c)
		}
	}
	return els
}

func (n *Node) TextContent() string {
	if n == nil {
		return ""
	}
	if n.Type == NodeText || n.Type == NodeCDATASection {
		return n.DataContent
	}
	if n.FirstChild == nil {
		return ""
	}
	if n.FirstChild == n.LastChild && (n.FirstChild.Type == NodeText || n.FirstChild.Type == NodeCDATASection) {
		return n.FirstChild.DataContent
	}
	var sb strings.Builder
	n.collectText(&sb)
	return sb.String()
}

func (n *Node) collectText(sb *strings.Builder) {
	if n.Type == NodeText || n.Type == NodeCDATASection {
		sb.WriteString(n.DataContent)
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		c.collectText(sb)
	}
}

func (n *Node) Walk(fn func(*Node) bool) bool {
	if n == nil {
		return true
	}
	if !fn(n) {
		return false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if !c.Walk(fn) {
			return false
		}
	}
	return true
}
