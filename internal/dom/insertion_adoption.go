package dom

import "strings"

func (tb *treeBuilder) generateImpliedEndTags() {
	for len(tb.openStack) > 0 {
		top := tb.openStack[len(tb.openStack)-1]
		switch top.Data {
		case "dd", "dt", "li", "optgroup", "option", "p", "rb", "rp", "rt", "rtc":
			tb.pop()
		default:
			return
		}
	}
}

func (tb *treeBuilder) generateImpliedEndTagsExcept(except string) {
	for len(tb.openStack) > 0 {
		top := tb.openStack[len(tb.openStack)-1]
		if top.Data == except {
			return
		}
		switch top.Data {
		case "dd", "dt", "li", "optgroup", "option", "p", "rb", "rp", "rt", "rtc":
			tb.pop()
		default:
			return
		}
	}
}

func (tb *treeBuilder) clearStackToTableContext() {
	for len(tb.openStack) > 0 {
		top := tb.openStack[len(tb.openStack)-1]
		switch top.Data {
		case "table", "template", "html":
			return
		}
		tb.pop()
	}
}

func (tb *treeBuilder) clearStackToTableBodyContext() {
	for len(tb.openStack) > 0 {
		top := tb.openStack[len(tb.openStack)-1]
		switch top.Data {
		case "tbody", "thead", "tfoot", "template", "html":
			return
		}
		tb.pop()
	}
}

func (tb *treeBuilder) clearStackToTableRowContext() {
	for len(tb.openStack) > 0 {
		top := tb.openStack[len(tb.openStack)-1]
		switch top.Data {
		case "tr", "template", "html":
			return
		}
		tb.pop()
	}
}

func (tb *treeBuilder) insertTemplateElement(attrs []Attribute, selfClose bool) *Node {
	elem := tb.insertElement("template", attrs, selfClose)
	if elem != nil {
		var mode string
		var clonable, delegatesFocus, nullCustomElementRegistry bool
		for _, a := range attrs {
			switch {
			case strings.EqualFold(a.Name, "shadowrootmode") || strings.EqualFold(a.Name, "shadowroot"):
				mode = strings.ToLower(a.Value)
				if mode != "closed" {
					mode = "open"
				}
			case strings.EqualFold(a.Name, "shadowrootclonable"):
				clonable = strings.EqualFold(a.Value, "true") || a.Value == ""
			case strings.EqualFold(a.Name, "shadowrootdelegatesfocus"):
				delegatesFocus = true
			case strings.EqualFold(a.Name, "shadowrootcustomelementregistry"):
				nullCustomElementRegistry = true
			}
		}
		if mode != "" && elem.Parent != nil {
			host := elem.Parent
			if host.ShadowRoot == nil {
				host.ShadowRoot = &ShadowRoot{
					Host:                                 host,
					Mode:                                 mode,
					Declarative:                          true,
					DelegatesFocus:                       delegatesFocus,
					SlotAssignment:                       "named",
					Clonable:                             clonable,
					CustomElementRegistryNull:            nullCustomElementRegistry,
					CustomElementRegistryNullDeclarative: nullCustomElementRegistry,
				}
			}
			if selfClose {
				host.RemoveChild(elem)
			}
		}
	}
	return elem
}

func (tb *treeBuilder) closeParagraph() {
	if tb.hasInButtonScope("p") {
		tb.generateImpliedEndTagsExcept("p")
		tb.popUntil("p")
	}
}

func (tb *treeBuilder) closeCell() {
	tb.generateImpliedEndTags()
	if tb.hasOpenTag("td") {
		tb.popUntil("td")
	} else if tb.hasOpenTag("th") {
		tb.popUntil("th")
	}
}

func (tb *treeBuilder) closeCellFor(tag string) {
	tb.generateImpliedEndTags()
	tb.popUntil(tag)
}

func (tb *treeBuilder) hasTableSectionInScope() bool {
	for i := len(tb.openStack) - 1; i >= 0; i-- {
		n := tb.openStack[i]
		switch n.Data {
		case "tbody", "thead", "tfoot":
			return true
		case "table", "html":
			return false
		}
	}
	return false
}

func (tb *treeBuilder) resetInsertionMode() {
	for i := len(tb.openStack) - 1; i >= 0; i-- {
		node := tb.openStack[i]
		last := i == 0
		if last && tb.fragmentContext != nil {
			node = tb.fragmentContext
		}
		switch node.Data {
		case "select":
			tb.mode = modeInSelect
			return
		case "td", "th":
			if !last {
				tb.mode = modeInCell
				return
			}
		case "tr":
			tb.mode = modeInRow
			return
		case "tbody", "thead", "tfoot":
			tb.mode = modeInTableBody
			return
		case "caption":
			tb.mode = modeInCaption
			return
		case "colgroup":
			tb.mode = modeInColumnGroup
			return
		case "table":
			tb.mode = modeInTable
			return
		case "template":
			if len(tb.templateStack) > 0 {
				tb.mode = tb.templateStack[len(tb.templateStack)-1]
			} else {
				tb.mode = modeInBody
			}
			return
		case "head":
			if !last {
				tb.mode = modeInHead
				return
			}
		case "body":
			tb.mode = modeInBody
			return
		case "frameset":
			tb.mode = modeInFrameset
			return
		case "html":
			if tb.headElem == nil {
				tb.mode = modeBeforeHead
			} else {
				tb.mode = modeAfterHead
			}
			return
		}
		if last {
			tb.mode = modeInBody
			return
		}
	}
}

func (tb *treeBuilder) popUntilInBody() {
	tb.generateImpliedEndTags()
}

func (tb *treeBuilder) adoptionAgency(tag string) {
	current := tb.current()
	if current.Data == tag && tb.activeFormattingIndex(current) < 0 {
		tb.pop()
		return
	}

	for outer := 0; outer < 8; outer++ {
		fmtNode, fmtIdx := tb.inActiveFormatting(tag)
		if fmtNode == nil {
			tb.handleInBodyEndTagAnyOther(tag)
			return
		}

		fmtStackIdx := -1
		for i, o := range tb.openStack {
			if o == fmtNode {
				fmtStackIdx = i
				break
			}
		}
		if fmtStackIdx < 0 {
			tb.activeFormattingElems = append(tb.activeFormattingElems[:fmtIdx], tb.activeFormattingElems[fmtIdx+1:]...)
			return
		}

		if !tb.hasInScope(tag) {
			return
		}

		furthestIdx := -1
		for i := fmtStackIdx + 1; i < len(tb.openStack); i++ {
			if isSpecialElement(tb.openStack[i].Data) {
				furthestIdx = i
				break
			}
		}
		if furthestIdx < 0 {
			for len(tb.openStack) > 0 {
				popped := tb.pop()
				if popped == fmtNode {
					break
				}
			}
			tb.activeFormattingElems = append(tb.activeFormattingElems[:fmtIdx], tb.activeFormattingElems[fmtIdx+1:]...)
			return
		}

		furthestBlock := tb.openStack[furthestIdx]

		commonParent := tb.openStack[fmtStackIdx-1]

		bookmark := fmtIdx

		nodeIdx := furthestIdx
		lastNode := furthestBlock

		for inner := 0; inner < 3; inner++ {
			nodeIdx--
			if nodeIdx < fmtStackIdx {
				break
			}
			nodeAbove := tb.openStack[nodeIdx]
			if nodeAbove == fmtNode {
				break
			}

			afIdx := tb.activeFormattingIndex(nodeAbove)
			if afIdx < 0 {
				tb.openStack = append(tb.openStack[:nodeIdx], tb.openStack[nodeIdx+1:]...)
				continue
			}

			if !tb.allowNode(nodeAbove) {
				return
			}
			ownerDoc := nodeAbove.Doc
			if ownerDoc == nil {
				ownerDoc = tb.doc
			}
			newElem := ownerDoc.NewElement(nodeAbove.Data)
			newElem.Attr = make([]Attribute, len(nodeAbove.Attr))
			copy(newElem.Attr, nodeAbove.Attr)

			tb.activeFormattingElems[afIdx] = formatEntry{node: newElem, tag: nodeAbove.Data}

			tb.openStack[nodeIdx] = newElem

			if lastNode == furthestBlock {
				bookmark = afIdx + 1
			}
			newElem.AppendChild(lastNode)
			lastNode = newElem
		}

		if lastNode.Parent != nil {
			lastNode.Parent.RemoveChild(lastNode)
		}
		insertParent, insertBefore := commonParent, (*Node)(nil)
		if isTableElement(commonParent) {
			insertParent, insertBefore = tb.fosterInsertionLocation()
		} else if commonParent.IsHTMLTemplate() {
			insertParent = commonParent.TemplateContent()
		}
		if !hostIncludingInclusiveAncestor(lastNode, insertParent) {
			insertAtFosterLocation(insertParent, insertBefore, lastNode)
		}

		if !tb.allowNode(furthestBlock) {
			return
		}
		ownerDoc := tb.doc
		if fmtNode != nil && fmtNode.Doc != nil {
			ownerDoc = fmtNode.Doc
		}
		newFmt := ownerDoc.NewElement(tag)
		if fmtNode != nil {
			newFmt.Attr = make([]Attribute, len(fmtNode.Attr))
			copy(newFmt.Attr, fmtNode.Attr)
		}

		for child := furthestBlock.FirstChild; child != nil; {
			next := child.NextSibling
			furthestBlock.RemoveChild(child)
			newFmt.AppendChild(child)
			child = next
		}

		furthestBlock.AppendChild(newFmt)

		if oldIdx := tb.activeFormattingIndex(fmtNode); oldIdx >= 0 {
			tb.activeFormattingElems = append(tb.activeFormattingElems[:oldIdx], tb.activeFormattingElems[oldIdx+1:]...)
			if oldIdx < bookmark {
				bookmark--
			}
		}
		if bookmark < 0 {
			bookmark = 0
		}
		if bookmark > len(tb.activeFormattingElems) {
			bookmark = len(tb.activeFormattingElems)
		}
		tb.activeFormattingElems = append(tb.activeFormattingElems, formatEntry{})
		copy(tb.activeFormattingElems[bookmark+1:], tb.activeFormattingElems[bookmark:])
		tb.activeFormattingElems[bookmark] = formatEntry{node: newFmt, tag: tag}

		for i, open := range tb.openStack {
			if open == fmtNode {
				tb.openStack = append(tb.openStack[:i], tb.openStack[i+1:]...)
				break
			}
		}
		for i, o := range tb.openStack {
			if o == furthestBlock {
				newStack := make([]*Node, 0, len(tb.openStack)+1)
				newStack = append(newStack, tb.openStack[:i+1]...)
				newStack = append(newStack, newFmt)
				newStack = append(newStack, tb.openStack[i+1:]...)
				tb.openStack = newStack
				break
			}
		}

	}
}

func hostIncludingInclusiveAncestor(ancestor, node *Node) bool {
	seen := make(map[*Node]struct{})
	for current := node; current != nil; {
		if current == ancestor {
			return true
		}
		if _, exists := seen[current]; exists {
			return false
		}
		seen[current] = struct{}{}
		if current.Parent != nil {
			current = current.Parent
		} else if current.Type == NodeDocumentFragment {
			current = current.TemplateHost
		} else {
			current = nil
		}
	}
	return false
}
