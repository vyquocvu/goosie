package dom

func (tb *treeBuilder) handleInSelect(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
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
		switch tag {
		case "html":
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		case "option":
			if tb.current().Data == "option" {
				tb.pop()
			}
			tb.insertElement("option", attrs, false)
			if tb.customizableSelectFor(tb.current()) != nil {
				tb.mode = modeInBody
			}
			return false
		case "optgroup":
			if tb.current().Data == "option" {
				tb.pop()
			}
			if tb.current().Data == "optgroup" {
				tb.pop()
			}
			tb.insertElement("optgroup", attrs, false)
			return false
		case "select":
			tb.popUntil("select")
			tb.resetInsertionMode()
			return false
		case "button":
			if tb.current().Data == "select" {
				tb.insertElement("button", attrs, false)
				tb.mode = modeInBody
			}
			return false
		case "input", "textarea":
			tb.popUntil("select")
			tb.resetInsertionMode()
			return true
		case "script", "template":
			return tb.handleInHead(tokenType, tag, attrs, selfClose, data)
		}
		return false
	case tokenEndTag:
		switch tag {
		case "optgroup":
			if tb.current().Data == "option" {
				tb.pop()
			}
			if tb.current().Data == "optgroup" {
				tb.pop()
			}
			return false
		case "option":
			if tb.current().Data == "option" {
				tb.pop()
			}
			return false
		case "select":
			if tb.hasInSelectScope("select") {
				tb.popUntil("select")
				tb.resetInsertionMode()
			}
			return false
		case "template":
			return tb.handleInHead(tokenEndTag, tag, nil, false, "")
		}
		return false
	}
	return false
}

func (tb *treeBuilder) handleInSelectInTable(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenStartTag:
		switch tag {
		case "caption", "table", "tbody", "tfoot", "thead", "tr", "td", "th":
			tb.popUntil("select")
			tb.resetInsertionMode()
			return true
		}
	case tokenEndTag:
		switch tag {
		case "caption", "table", "tbody", "tfoot", "thead", "tr", "td", "th":
			if tb.hasInTableScope(tag) {
				tb.popUntil("select")
				tb.resetInsertionMode()
				return true
			}
			return false
		}
	}
	return tb.handleInSelect(tokenType, tag, attrs, selfClose, data)
}

func (tb *treeBuilder) handleInTemplate(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
	case tokenComment:
		return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
	case tokenProcessingInstruction:
		return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
	case tokenDoctype:
		return false
	case tokenStartTag:
		switch tag {
		case "style", "script":
			return tb.handleInHead(tokenType, tag, attrs, selfClose, data)
		case "caption", "colgroup", "tbody", "tfoot", "thead":
			tb.setTemplateInsertionMode(modeInTable)
			tb.mode = modeInTable
			return true
		case "col":
			tb.setTemplateInsertionMode(modeInColumnGroup)
			tb.mode = modeInColumnGroup
			return true
		case "tr":
			tb.setTemplateInsertionMode(modeInTableBody)
			tb.mode = modeInTableBody
			return true
		case "td", "th":
			tb.setTemplateInsertionMode(modeInRow)
			tb.mode = modeInRow
			return true
		default:
			tb.setTemplateInsertionMode(modeInBody)
			tb.mode = modeInBody
			return true
		}
	case tokenEndTag:
		if tag == "template" {
			return tb.handleInHead(tokenEndTag, tag, nil, false, "")
		}
		return false
	}
	if tb.hasOpenTag("template") {
		tb.popUntil("template")
		tb.clearActiveFormattingToMarker()
		if len(tb.templateStack) > 0 {
			tb.templateStack = tb.templateStack[:len(tb.templateStack)-1]
		}
		tb.resetInsertionMode()
		return true
	}
	return false
}

func (tb *treeBuilder) setTemplateInsertionMode(mode insertionMode) {
	if len(tb.templateStack) == 0 {
		tb.templateStack = append(tb.templateStack, mode)
		return
	}
	tb.templateStack[len(tb.templateStack)-1] = mode
}

func (tb *treeBuilder) handleAfterBody(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		if !hasNonSpace(data) {
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		}
		tb.mode = modeInBody
		return true
	case tokenComment:
		if tb.htmlElem != nil {
			if !tb.allowNode(tb.htmlElem) {
				return false
			}
			n := tb.doc.NewComment(data)
			tb.htmlElem.AppendChild(n)
		}
		return false
	case tokenProcessingInstruction:
		if tb.htmlElem != nil {
			tb.appendProcessingInstructionTo(tb.htmlElem, tag, data)
		}
		return false
	case tokenDoctype:
		return false
	case tokenStartTag:
		if tag == "html" {
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		}
		tb.mode = modeInBody
		return true
	case tokenEndTag:
		if tag == "html" {
			tb.mode = modeAfterAfterBody
			return false
		}
		tb.mode = modeInBody
		return true
	}
	return false
}

func (tb *treeBuilder) handleInFrameset(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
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
		switch tag {
		case "html":
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		case "frameset":
			tb.insertElement("frameset", attrs, false)
			return false
		case "frame":
			tb.insertElement("frame", attrs, true)
			return false
		case "noframes":
			return tb.handleInHead(tokenType, tag, attrs, selfClose, data)
		}
		return false
	case tokenEndTag:
		if tag == "frameset" {
			if tb.current().Data != "html" {
				tb.pop()
				if tb.current().Data != "frameset" {
					tb.mode = modeAfterFrameset
				}
			}
			return false
		}
		return false
	}
	return false
}

func (tb *treeBuilder) handleAfterFrameset(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		if !hasNonSpace(data) {
			tb.insertText(data)
		}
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
		if tag == "html" {
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		}
		if tag == "noframes" {
			return tb.handleInHead(tokenType, tag, attrs, selfClose, data)
		}
		return false
	case tokenEndTag:
		if tag == "html" {
			tb.mode = modeAfterAfterFrameset
			return false
		}
		return false
	}
	return false
}

func (tb *treeBuilder) handleAfterAfterBody(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenComment:
		if !tb.allowNode(&tb.doc.Node) {
			return false
		}
		n := tb.doc.NewComment(data)
		tb.doc.Node.AppendChild(n)
		return false
	case tokenProcessingInstruction:
		tb.appendDocumentProcessingInstruction(tag, data)
		return false
	case tokenDoctype:
		return false
	case tokenChars:
		if !hasNonSpace(data) {
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		}
		tb.mode = modeInBody
		return true
	case tokenStartTag:
		if tag == "html" {
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		}
		tb.mode = modeInBody
		return true
	case tokenEndTag:
		if tag == "html" {
			return false
		}
		tb.mode = modeInBody
		return true
	}
	return false
}

func (tb *treeBuilder) handleAfterAfterFrameset(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenComment:
		if !tb.allowNode(&tb.doc.Node) {
			return false
		}
		n := tb.doc.NewComment(data)
		tb.doc.Node.AppendChild(n)
		return false
	case tokenProcessingInstruction:
		tb.appendDocumentProcessingInstruction(tag, data)
		return false
	case tokenDoctype:
		return false
	case tokenChars:
		if !hasNonSpace(data) {
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		}
		tb.mode = modeInBody
		return true
	case tokenStartTag:
		if tag == "html" {
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		}
		tb.mode = modeInBody
		return true
	case tokenEndTag:
		return false
	}
	return false
}
