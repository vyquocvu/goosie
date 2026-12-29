package dom

import "strings"

func (tb *treeBuilder) handleTextMode(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		tb.insertText(data)
		return false
	case tokenEndTag:
		tb.pop()
		tb.mode = tb.prevMode
		return false
	}
	return false
}

func (tb *treeBuilder) handleInTable(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		tb.prevMode = tb.mode
		tb.mode = modeInTableText
		return true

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
		case "template", "style", "script":
			return tb.handleInHead(tokenType, tag, attrs, selfClose, data)
		case "caption":
			tb.clearStackToTableContext()
			tb.pushMarker()
			tb.insertElement("caption", attrs, false)
			tb.mode = modeInCaption
			return false
		case "colgroup":
			tb.clearStackToTableContext()
			tb.insertElement("colgroup", attrs, false)
			tb.mode = modeInColumnGroup
			return false
		case "col":
			tb.clearStackToTableContext()
			tb.insertElement("colgroup", nil, false)
			tb.mode = modeInColumnGroup
			return true
		case "tbody", "thead", "tfoot":
			tb.clearStackToTableContext()
			tb.insertElement(tag, attrs, false)
			tb.mode = modeInTableBody
			return false
		case "tr":
			tb.clearStackToTableContext()
			tb.insertElement("tbody", nil, false)
			tb.mode = modeInTableBody
			return true
		case "td", "th":
			tb.clearStackToTableContext()
			tb.insertElement("tbody", nil, false)
			tb.mode = modeInTableBody
			return true
		case "table":
			if tb.hasInTableScope("table") {
				tb.popUntil("table")
				tb.resetInsertionMode()
				return true
			}
			return false
		case "input":
			for _, a := range attrs {
				if strings.EqualFold(a.Name, "type") && strings.EqualFold(a.Value, "hidden") {
					tb.reconstructActiveFormattingElements()
					tb.insertElement("input", attrs, true)
					return false
				}
			}
		case "form":
			if tb.formElem != nil && len(tb.templateStack) == 0 {
				return false
			}
			tb.closeParagraph()
			form := tb.insertElement("form", attrs, false)
			if len(tb.templateStack) == 0 {
				tb.formElem = form
			}
			tb.removeOpenElement(form)
			return false
		}
		tb.fosterParent = true
		tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		tb.fosterParent = false
		return false

	case tokenEndTag:
		switch tag {
		case "table":
			if tb.hasInTableScope("table") {
				tb.popUntil("table")
				tb.resetInsertionMode()
			}
			return false
		case "body", "caption", "col", "colgroup", "html", "tbody", "td",
			"tfoot", "th", "thead", "tr":
			return false
		}
		tb.fosterParent = true
		tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		tb.fosterParent = false
		return false
	}
	return false
}

func (tb *treeBuilder) handleInTableText(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		if !hasNonSpace(data) {
			tb.insertText(data)
		} else {
			tb.fosterParent = true
			tb.insertText(data)
			tb.fosterParent = false
		}
		return false
	}
	tb.mode = tb.prevMode
	return true
}

func (tb *treeBuilder) handleInCaption(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenEndTag:
		if tag == "caption" {
			if tb.hasInTableScope("caption") {
				tb.generateImpliedEndTags()
				tb.popUntil("caption")
				tb.clearActiveFormattingToMarker()
				tb.mode = modeInTable
			}
			return false
		}
		switch tag {
		case "table", "col", "colgroup", "tbody", "td", "tfoot", "th",
			"thead", "tr":
			if tb.hasInTableScope("caption") {
				tb.generateImpliedEndTags()
				tb.popUntil("caption")
				tb.clearActiveFormattingToMarker()
				tb.mode = modeInTable
				return true
			}
			return false
		}
	case tokenStartTag:
		switch tag {
		case "caption", "col", "colgroup", "tbody", "td", "tfoot", "th",
			"thead", "tr":
			if tb.hasInTableScope("caption") {
				tb.generateImpliedEndTags()
				tb.popUntil("caption")
				tb.clearActiveFormattingToMarker()
				tb.mode = modeInTable
				return true
			}
			return false
		}
	}
	return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
}

func (tb *treeBuilder) handleInColumnGroup(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		if !hasNonSpace(data) {
			tb.insertText(data)
			return false
		}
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
		case "col":
			tb.insertElement("col", attrs, true)
			return false
		}
	case tokenEndTag:
		if tag == "colgroup" {
			if tb.current().Data != "html" {
				tb.pop()
				tb.mode = modeInTable
			}
			return false
		}
		if tag == "col" {
			return false
		}
	}
	if tb.current().Data != "html" {
		tb.pop()
		tb.mode = modeInTable
		return true
	}
	return false
}

func (tb *treeBuilder) handleInTableBody(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenStartTag:
		switch tag {
		case "tr":
			tb.clearStackToTableBodyContext()
			tb.insertElement("tr", attrs, false)
			tb.mode = modeInRow
			return false
		case "td", "th":
			tb.clearStackToTableBodyContext()
			tb.insertElement("tr", nil, false)
			tb.mode = modeInRow
			return true
		case "caption", "col", "colgroup", "tbody", "tfoot", "thead":
			if tb.hasTableSectionInScope() {
				tb.clearStackToTableBodyContext()
				tb.pop()
				tb.mode = modeInTable
				return true
			}
			return false
		}
	case tokenEndTag:
		switch tag {
		case "tbody", "thead", "tfoot":
			if tb.hasInTableScope(tag) {
				tb.clearStackToTableBodyContext()
				tb.pop()
				tb.mode = modeInTable
			}
			return false
		case "table":
			if tb.hasTableSectionInScope() {
				tb.clearStackToTableBodyContext()
				tb.pop()
				tb.mode = modeInTable
				return true
			}
			return false
		case "body", "caption", "col", "colgroup", "html", "td", "th", "tr":
			return false
		}
	}
	return tb.handleInTable(tokenType, tag, attrs, selfClose, data)
}

func (tb *treeBuilder) handleInRow(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenStartTag:
		switch tag {
		case "td", "th":
			tb.clearStackToTableRowContext()
			tb.insertElement(tag, attrs, false)
			tb.mode = modeInCell
			tb.pushMarker()
			return false
		case "caption", "col", "colgroup", "tbody", "tfoot", "thead", "tr":
			if tb.hasInTableScope("tr") {
				tb.clearStackToTableRowContext()
				tb.pop()
				tb.mode = modeInTableBody
				return true
			}
			return false
		}
	case tokenEndTag:
		switch tag {
		case "tr":
			if tb.hasInTableScope("tr") {
				tb.clearStackToTableRowContext()
				tb.pop()
				tb.mode = modeInTableBody
			}
			return false
		case "table":
			if tb.hasInTableScope("tr") {
				tb.clearStackToTableRowContext()
				tb.pop()
				tb.mode = modeInTableBody
				return true
			}
			return false
		case "tbody", "thead", "tfoot":
			if tb.hasInTableScope(tag) {
				if tb.hasInTableScope("tr") {
					tb.clearStackToTableRowContext()
					tb.pop()
					tb.mode = modeInTableBody
					return true
				}
			}
			return false
		case "body", "caption", "col", "colgroup", "html", "td", "th":
			return false
		}
	}
	return tb.handleInTable(tokenType, tag, attrs, selfClose, data)
}

func (tb *treeBuilder) handleInCell(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenEndTag:
		switch tag {
		case "td", "th":
			if tb.hasInTableScope(tag) {
				tb.generateImpliedEndTags()
				tb.clearActiveFormattingToMarker()
				tb.popUntil(tag)
				tb.mode = modeInRow
			}
			return false
		case "body", "caption", "col", "colgroup", "html":
			return false
		case "table", "tbody", "tfoot", "thead", "tr":
			if tb.hasInTableScope(tag) {
				tb.closeCell()
				tb.mode = modeInRow
				return true
			}
			return false
		}
	case tokenStartTag:
		switch tag {
		case "caption", "col", "colgroup", "tbody", "td", "tfoot", "th",
			"thead", "tr":
			if tb.hasInTableScope("td") || tb.hasInTableScope("th") {
				tb.closeCell()
				tb.mode = modeInRow
				return true
			}
			return false
		}
	}
	return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
}
