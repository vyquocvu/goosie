package dom

func (tb *treeBuilder) handleInBody(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		tb.reconstructActiveFormattingElements()
		tb.insertText(data)
		return false

	case tokenComment:
		tb.insertComment(data)
		return false
	case tokenProcessingInstruction:
		tb.insertProcessingInstruction(tag, data)
		return false

	case tokenDoctype:
		return false

	case tokenStartTag:
		return tb.handleInBodyStartTag(tag, attrs, selfClose)

	case tokenEndTag:
		return tb.handleInBodyEndTag(tag)
	}
	return false
}

func (tb *treeBuilder) handleInBodyStartTag(tag string, attrs []Attribute, selfClose bool) bool {
	switch tag {
	case "html":
		if tb.hasOpenTag("template") {
			return false
		}
		tb.mergeAttrs(tb.htmlElem, attrs)
		return false

	case "head", "frame", "frameset":
		return false

	case "base", "link", "meta":
		return tb.handleInHead(tokenStartTag, tag, attrs, selfClose, "")

	case "title":
		return tb.handleInHead(tokenStartTag, tag, attrs, selfClose, "")

	case "style", "script":
		return tb.handleInHead(tokenStartTag, tag, attrs, selfClose, "")

	case "template":
		return tb.handleInHead(tokenStartTag, tag, attrs, selfClose, "")

	case "body":
		if tb.bodyElem != nil {
			tb.mergeAttrs(tb.bodyElem, attrs)
		}
		return false

	case "address", "article", "aside", "blockquote", "center",
		"dir", "div", "dl", "figcaption", "figure",
		"footer", "header", "hgroup", "main", "nav", "ol", "search",
		"section", "summary", "ul":
		tb.closeParagraph()
		tb.insertElement(tag, attrs, false)
		return false

	case "h1", "h2", "h3", "h4", "h5", "h6":
		tb.closeParagraph()
		top := tb.current()
		if headingTags[top.Data] {
			tb.pop()
		}
		tb.insertElement(tag, attrs, false)
		return false

	case "p":
		tb.closeParagraph()
		tb.insertElement("p", attrs, false)
		return false

	case "pre", "listing":
		tb.closeParagraph()
		tb.insertElement(tag, attrs, false)
		return false

	case "form":
		tb.closeParagraph()
		if len(tb.templateStack) == 0 && tb.formElem != nil {
			return false
		}
		elem := tb.insertElement("form", attrs, false)
		if len(tb.templateStack) == 0 {
			tb.formElem = elem
		}
		return false

	case "li":
		for i := len(tb.openStack) - 1; i >= 0; i-- {
			n := tb.openStack[i]
			if n.Data == "li" {
				tb.generateImpliedEndTagsExcept("li")
				tb.popUntil("li")
				break
			}
			if isSpecialElement(n.Data) && n.Data != "address" && n.Data != "div" && n.Data != "p" {
				break
			}
		}
		tb.closeParagraph()
		tb.insertElement("li", attrs, false)
		return false

	case "dd", "dt":
		for i := len(tb.openStack) - 1; i >= 0; i-- {
			n := tb.openStack[i]
			if n.Data == "dd" {
				tb.generateImpliedEndTagsExcept("dd")
				tb.popUntil("dd")
				break
			}
			if n.Data == "dt" {
				tb.generateImpliedEndTagsExcept("dt")
				tb.popUntil("dt")
				break
			}
			if isSpecialElement(n.Data) && n.Data != "address" && n.Data != "div" && n.Data != "p" {
				break
			}
		}
		tb.closeParagraph()
		tb.insertElement(tag, attrs, false)
		return false

	case "table":
		tb.closeParagraph()
		tb.insertElement("table", attrs, false)
		tb.mode = modeInTable
		return false

	case "input":
		tb.reconstructActiveFormattingElements()
		tb.insertElement("input", attrs, true)
		return false

	case "br":
		tb.reconstructActiveFormattingElements()
		tb.insertElement("br", attrs, true)
		return false

	case "img", "hr", "embed", "wbr", "area", "source", "track":
		tb.reconstructActiveFormattingElements()
		tb.insertElement(tag, attrs, true)
		return false

	case "textarea":
		tb.insertElement("textarea", attrs, false)
		tb.prevMode = tb.mode
		tb.mode = modeText
		return false

	case "select":
		tb.reconstructActiveFormattingElements()
		tb.insertElement("select", attrs, false)
		tb.mode = modeInSelect
		return false

	case "option", "optgroup":
		if tb.current().Data == "option" {
			tb.pop()
			if tb.customizableSelectFor(tb.current()) != nil {
				tb.mode = modeInSelect
				return true
			}
		}
		tb.reconstructActiveFormattingElements()
		tb.insertElement(tag, attrs, false)
		if tag == "option" && tb.customizableSelectFor(tb.current()) != nil {
			tb.mode = modeInBody
		}
		return false

	case "button":
		if tb.hasInScope("button") {
			tb.generateImpliedEndTags()
			tb.popUntil("button")
		}
		tb.reconstructActiveFormattingElements()
		tb.insertElement("button", attrs, false)
		return false

	case "a", "b", "big", "code", "em", "font", "i", "s", "small",
		"strike", "strong", "tt", "u":
		tb.reconstructActiveFormattingElements()
		n := tb.insertElement(tag, attrs, false)
		if n != nil {
			tb.pushToActiveFormatting(n, tag)
		}
		return false

	case "nobr":
		tb.reconstructActiveFormattingElements()
		if tb.hasInScope("nobr") {
			tb.adoptionAgency("nobr")
			tb.reconstructActiveFormattingElements()
		}
		n := tb.insertElement("nobr", attrs, false)
		if n != nil {
			tb.pushToActiveFormatting(n, "nobr")
		}
		return false

	case "marquee", "object":
		tb.closeParagraph()
		tb.insertElement(tag, attrs, false)
		tb.pushMarker()
		return false

	case "caption":
		tb.closeParagraph()
		tb.insertElement("caption", attrs, false)
		tb.mode = modeInCaption
		return false

	case "colgroup":
		tb.closeParagraph()
		tb.insertElement("colgroup", attrs, false)
		tb.mode = modeInColumnGroup
		return false

	case "col":
		tb.closeParagraph()
		tb.insertElement("colgroup", nil, false)
		tb.mode = modeInColumnGroup
		return true

	case "tbody", "thead", "tfoot":
		tb.closeParagraph()
		tb.insertElement(tag, attrs, false)
		tb.mode = modeInTableBody
		return false

	case "tr":
		tb.closeParagraph()
		tb.insertElement("tbody", nil, false)
		tb.mode = modeInTableBody
		return true

	case "td", "th":
		tb.closeParagraph()
		tb.insertElement("tbody", nil, false)
		tb.mode = modeInTableBody
		return true

	case "fieldset":
		tb.closeParagraph()
		tb.insertElement("fieldset", attrs, false)
		return false

	case "legend":
		tb.reconstructActiveFormattingElements()
		tb.insertElement("legend", attrs, false)
		return false

	case "datalist", "label", "output", "progress", "meter":
		tb.reconstructActiveFormattingElements()
		tb.insertElement(tag, attrs, false)
		return false

	case "details", "dialog", "menu":
		tb.closeParagraph()
		tb.insertElement(tag, attrs, false)
		return false

	case "iframe", "noembed", "noframes":
		tb.closeParagraph()
		tb.insertElement(tag, attrs, false)
		tb.prevMode = tb.mode
		tb.mode = modeText
		return false

	case "xmp":
		tb.closeParagraph()
		tb.reconstructActiveFormattingElements()
		tb.insertElement("xmp", attrs, false)
		tb.prevMode = tb.mode
		tb.mode = modeText
		return false

	case "plaintext":
		tb.closeParagraph()
		tb.insertElement("plaintext", attrs, false)
		tb.prevMode = tb.mode
		tb.mode = modeText
		return false

	case "noscript":
		tb.insertElement("noscript", attrs, false)
		if tb.scriptingEnabled {
			tb.prevMode = tb.mode
			tb.mode = modeText
		}
		return false

	case "image":
		tag = "img"
		tb.reconstructActiveFormattingElements()
		tb.insertElement("img", attrs, true)
		return false

	case "svg", "math":
		tb.reconstructActiveFormattingElements()
		tb.processStartTag(tag, attrs, selfClose)
		return false
	}

	tb.reconstructActiveFormattingElements()
	tb.insertElement(tag, attrs, selfClose)
	return false
}

func (tb *treeBuilder) handleInBodyEndTag(tag string) bool {
	switch tag {
	case "option":
		if tb.hasInScope("option") {
			tb.popUntil("option")
			if tb.customizableSelectFor(tb.current()) != nil {
				tb.resetInsertionMode()
			}
		}
		return false

	case "body":
		if tb.hasInScope("body") {
			tb.mode = modeAfterBody
		}
		return false

	case "html":
		if tb.hasInScope("body") {
			tb.mode = modeAfterBody
			return true
		}
		return false

	case "button":
		if tb.hasInScope("button") {
			tb.generateImpliedEndTags()
			tb.popUntil("button")
			if tb.current().Data == "select" {
				tb.resetInsertionMode()
			}
		}
		return false

	case "address", "article", "aside", "blockquote", "center",
		"details", "dialog", "dir", "div", "dl", "fieldset", "figcaption",
		"figure", "footer", "header", "hgroup", "listing", "main", "menu",
		"nav", "ol", "pre", "search", "section", "summary", "ul":
		if tb.hasInScope(tag) {
			tb.generateImpliedEndTags()
			tb.popUntil(tag)
		}
		return false

	case "form":
		if len(tb.templateStack) != 0 {
			if !tb.hasInScope("form") {
				return false
			}
			tb.generateImpliedEndTags()
			tb.popUntil("form")
			return false
		}
		if tb.formElem == nil {
			return false
		}
		form := tb.formElem
		tb.formElem = nil
		if !tb.hasInScope("form") {
			return false
		}
		tb.generateImpliedEndTags()
		tb.removeOpenElement(form)
		return false

	case "p":
		if !tb.hasInButtonScope("p") {
			tb.insertElement("p", nil, false)
		}
		tb.closeParagraph()
		return false

	case "li":
		if tb.hasInListItemScope("li") {
			tb.generateImpliedEndTagsExcept("li")
			tb.popUntil("li")
		}
		return false

	case "dd", "dt":
		if tb.hasInScope(tag) {
			tb.generateImpliedEndTagsExcept(tag)
			tb.popUntil(tag)
		}
		return false

	case "h1", "h2", "h3", "h4", "h5", "h6":
		for i := len(tb.openStack) - 1; i >= 0; i-- {
			n := tb.openStack[i]
			if headingTags[n.Data] {
				tb.generateImpliedEndTags()
				tb.popUntil(n.Data)
				return false
			}
			if isSpecialElement(n.Data) && !headingTags[n.Data] {
				return false
			}
		}
		return false

	case "a", "b", "big", "code", "em", "font", "i", "nobr", "s", "small",
		"strike", "strong", "tt", "u":
		tb.adoptionAgency(tag)
		return false

	case "applet", "marquee", "object":
		if tb.hasInScope(tag) {
			tb.generateImpliedEndTags()
			tb.popUntil(tag)
			tb.clearActiveFormattingToMarker()
		}
		return false

	case "br":
		return tb.handleInBodyStartTag("br", nil, false)

	case "template":
		return tb.handleInHead(tokenEndTag, tag, nil, false, "")
	}

	tb.handleInBodyEndTagAnyOther(tag)
	return false
}

func (tb *treeBuilder) customizableSelectFor(node *Node) *Node {
	for current := node; current != nil; current = current.Parent {
		if current.Data != "select" {
			continue
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != NodeElement {
				continue
			}
			if child.Data == "button" {
				return current
			}
			return nil
		}
		return nil
	}
	return nil
}

func (tb *treeBuilder) handleInBodyEndTagAnyOther(tag string) {
	for i := len(tb.openStack) - 1; i >= 0; i-- {
		node := tb.openStack[i]
		if node.Data == tag {
			tb.generateImpliedEndTagsExcept(tag)
			for len(tb.openStack) > i {
				tb.pop()
			}
			return
		}
		if isSpecialElement(node.Data) {
			return
		}
	}
}
