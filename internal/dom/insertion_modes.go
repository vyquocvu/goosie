package dom

import (
	"mime"
	"strings"

	"golang.org/x/net/html/charset"
)

func isSpecialElement(tag string) bool {
	switch tag {
	case "address", "applet", "area", "article", "aside", "base", "basefont",
		"bgsound", "blockquote", "body", "br", "button", "caption", "center",
		"col", "colgroup", "dd", "details", "dir", "div", "dl", "dt", "embed",
		"fieldset", "figcaption", "figure", "footer", "form", "frame",
		"frameset", "h1", "h2", "h3", "h4", "h5", "h6", "head", "header",
		"hgroup", "hr", "html", "iframe", "img", "input", "li", "link",
		"listing", "main", "marquee", "menu", "meta", "nav", "noembed",
		"noframes", "noscript", "object", "ol", "p", "param", "plaintext",
		"pre", "script", "search", "section", "select", "source", "style",
		"summary", "table", "tbody", "td", "template", "textarea", "tfoot",
		"th", "thead", "title", "tr", "track", "ul", "wbr", "xmp":
		return true
	}
	return false
}

func isFormattingElement(tag string) bool {
	switch tag {
	case "a", "b", "big", "code", "em", "font", "i", "nobr", "s", "small",
		"strike", "strong", "tt", "u":
		return true
	}
	return false
}

func (tb *treeBuilder) setDocumentEncodingFromMeta(n *Node) {
	if n == nil || tb.doc == nil {
		return
	}
	label := n.GetAttribute("charset")
	if label == "" {
		if !strings.EqualFold(strings.TrimSpace(n.GetAttribute("http-equiv")), "content-type") {
			return
		}
		_, params, err := mime.ParseMediaType(n.GetAttribute("content"))
		if err != nil {
			return
		}
		label = params["charset"]
	}
	if _, canonical := charset.Lookup(label); canonical != "" {
		if strings.HasPrefix(canonical, "iso-8859-") {
			canonical = strings.ToUpper(canonical)
		}
		tb.doc.CharacterSet = canonical
	}
}

func isScopeElementTag(tag string) bool {
	switch tag {
	case "applet", "caption", "html", "table", "td", "th",
		"marquee", "object", "template":
		return true
	}
	return false
}

func isButtonScopeElement(tag string) bool {
	return isScopeElementTag(tag) || tag == "button"
}

func isTableScopeElement(tag string) bool {
	switch tag {
	case "table", "html":
		return true
	}
	return false
}

func isListItemScopeElement(tag string) bool {
	return isScopeElementTag(tag) || tag == "ol" || tag == "ul"
}

func (tb *treeBuilder) hasInButtonScope(tag string) bool {
	for i := len(tb.openStack) - 1; i >= 0; i-- {
		n := tb.openStack[i]
		if n.Data == tag {
			return true
		}
		if isButtonScopeElement(n.Data) {
			return false
		}
	}
	return false
}

func (tb *treeBuilder) hasInListItemScope(tag string) bool {
	for i := len(tb.openStack) - 1; i >= 0; i-- {
		n := tb.openStack[i]
		if n.Data == tag {
			return true
		}
		if isListItemScopeElement(n.Data) {
			return false
		}
	}
	return false
}

func (tb *treeBuilder) hasInTableScope(tag string) bool {
	for i := len(tb.openStack) - 1; i >= 0; i-- {
		n := tb.openStack[i]
		if n.Data == tag {
			return true
		}
		if isTableScopeElement(n.Data) {
			return false
		}
	}
	return false
}

func (tb *treeBuilder) hasInSelectScope(tag string) bool {
	for i := len(tb.openStack) - 1; i >= 0; i-- {
		n := tb.openStack[i]
		if n.Data == tag {
			return true
		}
		switch n.Data {
		case "optgroup", "option":
		default:
			return false
		}
	}
	return false
}

func (tb *treeBuilder) pushToActiveFormatting(n *Node, tag string) {
	count := 0
	lastIdx := -1
	for i := len(tb.activeFormattingElems) - 1; i >= 0; i-- {
		e := &tb.activeFormattingElems[i]
		if e.marker {
			break
		}
		if e.tag == tag && sameAttrs(n.Attr, e.node.Attr) {
			count++
			lastIdx = i
		}
	}
	if count >= 3 && lastIdx >= 0 {
		tb.activeFormattingElems = append(tb.activeFormattingElems[:lastIdx], tb.activeFormattingElems[lastIdx+1:]...)
	}
	tb.activeFormattingElems = append(tb.activeFormattingElems, formatEntry{node: n, tag: tag})
}

func sameAttrs(a, b []Attribute) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Value != b[i].Value {
			return false
		}
	}
	return true
}

func (tb *treeBuilder) pushMarker() {
	tb.activeFormattingElems = append(tb.activeFormattingElems, formatEntry{marker: true})
}

func (tb *treeBuilder) removeFromActiveFormatting(n *Node) {
	for i, e := range tb.activeFormattingElems {
		if e.node == n {
			tb.activeFormattingElems = append(tb.activeFormattingElems[:i], tb.activeFormattingElems[i+1:]...)
			return
		}
	}
}

func (tb *treeBuilder) inActiveFormatting(tag string) (*Node, int) {
	for i := len(tb.activeFormattingElems) - 1; i >= 0; i-- {
		e := &tb.activeFormattingElems[i]
		if e.marker {
			return nil, -1
		}
		if e.tag == tag {
			return e.node, i
		}
	}
	return nil, -1
}

func (tb *treeBuilder) activeFormattingIndex(n *Node) int {
	for i, e := range tb.activeFormattingElems {
		if e.node == n {
			return i
		}
	}
	return -1
}

func (tb *treeBuilder) clearActiveFormattingToMarker() {
	for len(tb.activeFormattingElems) > 0 {
		last := tb.activeFormattingElems[len(tb.activeFormattingElems)-1]
		tb.activeFormattingElems = tb.activeFormattingElems[:len(tb.activeFormattingElems)-1]
		if last.marker {
			return
		}
	}
}

func (tb *treeBuilder) reconstructActiveFormattingElements() {
	if len(tb.activeFormattingElems) == 0 {
		return
	}
	last := &tb.activeFormattingElems[len(tb.activeFormattingElems)-1]
	if last.marker {
		return
	}
	for _, o := range tb.openStack {
		if o == last.node {
			return
		}
	}
	i := len(tb.activeFormattingElems) - 1
	for i > 0 {
		i--
		entry := &tb.activeFormattingElems[i]
		if entry.marker {
			i++
			break
		}
		onStack := false
		for _, o := range tb.openStack {
			if o == entry.node {
				onStack = true
				break
			}
		}
		if onStack {
			i++
			break
		}
	}
	for j := i; j < len(tb.activeFormattingElems); j++ {
		entry := &tb.activeFormattingElems[j]
		n := tb.insertElement(entry.tag, entry.node.Attr, false)
		entry.node = n
	}
}
