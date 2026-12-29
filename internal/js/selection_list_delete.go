package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) execCommandDeleteSelection(sel *jsSelection) goja.Value {
	return r.execCommandDeleteSelectionWithInputType(sel, "deleteContentBackward")
}

func (r *Runtime) execCommandDeleteSelectionWithInputType(sel *jsSelection, inputType string) goja.Value {
	if sel == nil || len(sel.ranges) == 0 {
		return r.vm.ToValue(false)
	}
	if len(sel.ranges) > 1 {
		allTableCells := true
		for _, selected := range sel.ranges {
			if !selectedTableCellRange(selected) {
				allTableCells = false
				break
			}
		}
		if allTableCells && (inputType == "deleteContentBackward" || inputType == "deleteContentForward" || inputType == "deleteWordBackward" || inputType == "deleteWordForward" || inputType == "deleteByCut") {
			host := editingHostFor(sel.ranges[0].start.container)
			if host != nil {
				valid := true
				for _, selected := range sel.ranges {
					if editingHostFor(selected.start.container) != host || editingHostFor(selected.end.container) != host {
						valid = false
						break
					}
				}
				if valid {
					for index := len(sel.ranges) - 1; index >= 0; index-- {
						selected := sel.ranges[index]
						start, end := selected.start, selected.end
						if compareBoundaryPoints(start, end) > 0 {
							start, end = end, start
						}
						if !deleteTableCellSelection(r, selected, start, end, host, inputType) {
							return r.vm.ToValue(false)
						}
					}
					r.dispatchInputEvent(host, nil, inputType)
					return r.vm.ToValue(true)
				}
			}
		}
	}
	ran := sel.ranges[0]
	if ran.start.container == nil || ran.end.container == nil {
		return r.vm.ToValue(false)
	}
	if compareBoundaryPoints(ran.start, ran.end) == 0 {
		host := editingHostFor(ran.start.container)
		forward := inputType == "deleteContentForward" || inputType == "deleteWordForward"
		backward := inputType == "deleteContentBackward" || inputType == "deleteWordBackward"
		if forward || backward {
			if forward || r.userInput {
				start, end, ok := r.deletionTargetRange(host, ran, inputType)
				if ok && compareBoundaryPoints(start, end) != 0 {
					ran.start, ran.end = start, end
				} else if forward {
					return r.vm.ToValue(false)
				}
			}
			if compareBoundaryPoints(ran.start, ran.end) == 0 {
				if previous, ok := previousEditableTextBoundary(host, ran.start.container, ran.start.offset); ok {
					ran.start = previous
					ran.end = rangeBoundary{container: previous.container, offset: nextCharacterBoundary(previous.container, previous.offset)}
				} else {
					container := ran.start.container
					offset := ran.start.offset
					if container == nil || !container.Element() || offset <= 0 {
						return r.vm.ToValue(false)
					}
					childCount := 0
					for child := container.FirstChild; child != nil; child = child.NextSibling {
						childCount++
					}
					if offset > childCount {
						return r.vm.ToValue(false)
					}
					child := container.FirstChild
					for i := 1; i < offset && child != nil; i++ {
						child = child.NextSibling
					}
					if child == nil || !child.Element() || editingHostFor(child) != host {
						return r.vm.ToValue(false)
					}
					ran.start = rangeBoundary{container: container, offset: offset - 1}
					ran.end = rangeBoundary{container: container, offset: offset}
				}
			}
		}
	}
	start, end := ran.start, ran.end
	if compareBoundaryPoints(start, end) > 0 {
		start, end = end, start
	}
	host := editingHostFor(start.container)
	if host == nil || editingHostFor(end.container) != host ||
		!isAncestorNode(host, start.container) || !isAncestorNode(host, end.container) {
		return r.vm.ToValue(false)
	}
	if deleteTableCellSelection(r, ran, start, end, host, inputType) {
		r.dispatchInputEvent(host, nil, inputType)
		return r.vm.ToValue(true)
	}
	if start.container == end.container && start.container.Element() && end.offset == start.offset+1 &&
		(start.container.Data == "li" || start.container.Data == "ul" || start.container.Data == "ol") {
		selected := childAt(start.container, start.offset)
		if selected != nil && selected.Element() && (strings.EqualFold(selected.Data, "ul") || strings.EqualFold(selected.Data, "ol")) {
			if nestedStart, nestedEnd, ok := nestedListTextTargetRange(ran); ok {
				ran.start, ran.end = nestedStart, nestedEnd
				start, end = nestedStart, nestedEnd
			}
		}
	}
	startBlock := nearestEditingBlock(host, start.container)
	endBlock := nearestEditingBlock(host, end.container)
	preserveTrailingBreakOnJoin := inputType == "deleteContentForward" && startBlock != nil && start.container == startBlock &&
		start.offset > 0 && childAt(startBlock, start.offset-1) != nil && childAt(startBlock, start.offset-1).Element() &&
		strings.EqualFold(childAt(startBlock, start.offset-1).Data, "br")
	preservedList := selectedListWithNoneditableItem(ran)
	trailingNestedList := selectedTrailingNestedListOwner(ran)
	definitionItemStartsAt := func(block *dom.Node, boundary rangeBoundary) bool {
		if block == nil {
			return false
		}
		if boundary.container == block {
			return boundary.offset == 0
		}
		return boundary.container == firstEditableTextInSubtree(block, host) && boundary.offset == 0
	}
	discardEmptyDefinitionTerm := startBlock != nil && endBlock != nil && startBlock != endBlock &&
		strings.EqualFold(startBlock.Data, "dt") && strings.EqualFold(endBlock.Data, "dd") &&
		startBlock.Parent != nil && endBlock.Parent != nil && startBlock.Parent != endBlock.Parent &&
		strings.EqualFold(startBlock.Parent.Data, "dl") && strings.EqualFold(endBlock.Parent.Data, "dl") &&
		definitionItemStartsAt(startBlock, start) && definitionItemStartsAt(endBlock, end)
	if preservedList != nil {
		ran.start = rangeBoundary{container: preservedList, offset: 0}
		ran.end = rangeBoundary{container: preservedList, offset: nodeChildCount(preservedList)}
		start, end = ran.start, ran.end
		startBlock, endBlock = preservedList, preservedList
	}
	if item, ok := selectedSoleListItemContents(ran); ok && editingHostFor(item) == host {
		ran.start = rangeBoundary{container: item, offset: 0}
		ran.end = rangeBoundary{container: item, offset: nodeChildCount(item)}
		start, end = ran.start, ran.end
		startBlock, endBlock = item, item
	}
	nestedListsToClean := selectedNestedListsWhoseTextIsDeleted(host, ran)
	nestedListItemsToClean := selectedListItemsAdjacentToNestedContent(host, ran)
	endBlockJoinOffset := 0
	if inputType == "deleteContentForward" && endBlock != nil && end.container == firstEditableTextInSubtree(endBlock, host) && end.container.Type == dom.NodeText {
		endBlockJoinOffset = leadingTargetSpaceEnd(r, endBlock, end.container)
	}
	horizontalRuleParent, horizontalRuleOffset := selectedHorizontalRulePosition(host, start, end)
	selectedCells := selectedTableCellPlaceholders(host, start, end)
	r.jsRangeDeleteContents(ran)
	restoreSelectedTableCellPlaceholders(r, selectedCells)
	mergedInlineBeforeBlock := endBlock != nil && boundaryAtEditingBlockStart(host, endBlock, end) &&
		mergeInlineBeforeListItem(r, start, endBlock, end, host)
	if !mergedInlineBeforeBlock && endBlock != nil && boundaryAtEditingBlockStart(host, endBlock, end) {
		mergedInlineBeforeBlock = mergeInlineBeforeBlock(r, start, endBlock, host)
	}
	if startBlock != nil && boundaryAtEditingBlockEnd(host, startBlock, start) {
		mergedInlineAfterBlock := mergeInlineAfterBlock(r, startBlock, start, end, host)
		if !mergedInlineAfterBlock && startBlock.Element() && strings.EqualFold(startBlock.Data, "li") {
			mergeInlineAfterListItem(r, startBlock, start, end, host)
		}
	}
	if discardEmptyDefinitionTerm && removeEmptyDefinitionListEndBlock(r, endBlock, startBlock, host) {
		startBlock = nil
		caret := rangeBoundary{container: endBlock, offset: 0}
		ran.start, ran.end = caret, caret
	}
	if horizontalRuleParent != nil {
		trimHorizontalRuleBoundaryWhitespace(r, horizontalRuleParent, horizontalRuleOffset)
	}
	if inputType == "deleteContentForward" {
		for current := end.container; current != nil && current != host; {
			parent := current.Parent
			if current.Element() && !isEditingBlockElement(current) && current.TextContent() == "" && parent != nil {
				r.rangeRemoveNode(current)
			}
			current = parent
		}
	}
	if inputType == "deleteContentForward" && endBlock != nil && startBlock != endBlock && end.container == firstEditableTextInSubtree(endBlock, host) && end.offset == endBlockJoinOffset {
		mergeInlineBeforeBlock(r, start, endBlock, host)
	}
	if inputType == "deleteWordBackward" && start.container.Type == dom.NodeText && end.container.Type == dom.NodeText {
		units := characterDataCodeUnits(start.container)
		if len(units) > 0 && units[len(units)-1] == ' ' {
			r.replaceCharacterDataUnits(start.container, len(units)-1, 1, []uint16{0x00a0})
		}
		for empty := end.container.Parent; empty != nil && empty != host && empty.Element() && empty.TextContent() == "" && !isEditingBlockElement(empty); empty = empty.Parent {
			r.rangeRemoveNode(empty)
		}
	}
	mergedNestedList := false
	if startBlock != nil && endBlock != nil && startBlock != endBlock {
		if !removeEmptyLeadingListRoot(r, startBlock, endBlock, host) {
			mergeAdjacentEditingBlocksWithTrailingBreak(r, startBlock, endBlock, host, preserveTrailingBreakOnJoin)
			mergedNestedList = mergeNestedListIntoPreviousItem(r, startBlock, endBlock, host)
		}
	}
	for _, list := range nestedListsToClean {
		if list.IsConnected() && list.TextContent() == "" {
			if mergedNestedList && isAncestorNode(startBlock, list) {
				ensureNestedListPlaceholder(r, list)
			} else {
				r.rangeRemoveNode(list)
			}
		}
	}
	for _, item := range nestedListItemsToClean {
		if item.IsConnected() && item.TextContent() == "" && !(mergedNestedList && isAncestorNode(startBlock, item)) {
			r.rangeRemoveNode(item)
		}
	}
	removeEmptyDefinitionListEndBlock(r, startBlock, endBlock, host)
	if trailingNestedList != nil && trailingNestedList.IsConnected() {
		item := trailingNestedList.Doc.NewElement("li")
		item.AppendChild(trailingNestedList.Doc.NewElement("br"))
		trailingNestedList.AppendChild(item)
		r.notifyMutation()
	} else if preservedList != nil && preservedList.IsConnected() && preservedList.FirstChild == nil {
		item := preservedList.Doc.NewElement("li")
		item.AppendChild(preservedList.Doc.NewElement("br"))
		preservedList.AppendChild(item)
		r.notifyMutation()
	} else if startBlock != nil && startBlock.IsConnected() {
		r.ensureEditingBlockPlaceholder(startBlock)
	}
	if start.container.Type == dom.NodeText && isAncestorNode(host, start.container) {
		offset := start.offset
		if length := len(characterDataCodeUnits(start.container)); offset > length {
			offset = length
		}
		if offset < 0 {
			offset = 0
		}
		collapsed := rangeBoundary{container: start.container, offset: offset}
		ran.start, ran.end = collapsed, collapsed
	}
	r.dispatchInputEvent(host, nil, inputType)
	return r.vm.ToValue(true)
}

func removeEmptyDefinitionListEndBlock(r *Runtime, start, end, host *dom.Node) bool {
	if r == nil || start == nil || end == nil || start == end || host == nil || !end.IsConnected() ||
		!end.Element() || !(strings.EqualFold(end.Data, "dt") || strings.EqualFold(end.Data, "dd")) ||
		end.Parent == nil || !strings.EqualFold(end.Parent.Data, "dl") || editingHostFor(end) != host {
		return false
	}
	for child := end.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != dom.NodeText || child.Data != "" {
			return false
		}
	}
	list := end.Parent
	r.rangeRemoveNode(end)
	for child := list.FirstChild; child != nil; child = child.NextSibling {
		if child.Element() && (strings.EqualFold(child.Data, "dt") || strings.EqualFold(child.Data, "dd")) {
			return true
		}
		if child.Type != dom.NodeText || strings.TrimSpace(child.Data) != "" {
			return true
		}
	}
	r.rangeRemoveNode(list)
	return true
}

func deleteTableCellSelection(r *Runtime, ran *jsRange, start, end rangeBoundary, host *dom.Node, inputType string) bool {
	switch inputType {
	case "deleteContentBackward", "deleteContentForward", "deleteWordBackward", "deleteWordForward", "deleteByCut", "insertText":
	default:
		return false
	}
	tableAncestor := func(node *dom.Node) *dom.Node {
		for current := node; current != nil; current = current.Parent {
			if current.Element() && strings.EqualFold(current.Data, "table") {
				return current
			}
		}
		return nil
	}
	startTable, endTable := tableAncestor(start.container), tableAncestor(end.container)
	if startTable == nil || endTable == nil || !isAncestorNode(host, startTable) || !isAncestorNode(host, endTable) {
		return false
	}
	crossTable := startTable != endTable
	if inputType == "insertText" && !crossTable {
		return false
	}
	type cellRange struct {
		cell          *dom.Node
		before, after rangeBoundary
	}
	var cells []cellRange
	var collect func(*dom.Node)
	collect = func(node *dom.Node) {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && (strings.EqualFold(child.Data, "td") || strings.EqualFold(child.Data, "th")) &&
				(crossTable || tableAncestor(child) == startTable) {
				index := childIndex(child.Parent, child)
				before := rangeBoundary{container: child.Parent, offset: index}
				after := rangeBoundary{container: child.Parent, offset: index + 1}
				if compareBoundaryPoints(end, before) > 0 && compareBoundaryPoints(start, after) < 0 {
					cells = append(cells, cellRange{cell: child, before: before, after: after})
				}
				continue
			}
			collect(child)
		}
	}
	collect(host)
	if len(cells) == 0 {
		return false
	}
	for _, entry := range cells {
		if editingHostFor(entry.cell) != host {
			return false
		}
	}
	for _, entry := range cells {
		cell := entry.cell
		cellStart := start
		if compareBoundaryPoints(start, entry.before) <= 0 {
			cellStart = rangeBoundary{container: cell, offset: 0}
		}
		cellEnd := end
		if compareBoundaryPoints(end, entry.after) >= 0 {
			cellEnd = rangeBoundary{container: cell, offset: nodeChildCount(cell)}
		}
		if compareBoundaryPoints(cellStart, cellEnd) < 0 {
			cellRange := &jsRange{start: cellStart, end: cellEnd}
			r.jsRangeDeleteContents(cellRange)
		}
		if cell.FirstChild == nil {
			cell.AppendChild(cell.Doc.NewElement("br"))
			r.notifyMutation()
		}
	}
	caret := rangeBoundary{container: cells[0].cell, offset: 0}
	ran.start, ran.end = caret, caret
	return true
}

func selectedSoleListItemContents(ran *jsRange) (*dom.Node, bool) {
	if ran == nil || ran.start.container == nil || ran.start.container != ran.end.container || !ran.start.container.Element() || ran.start.offset < 0 || ran.end.offset != ran.start.offset+1 {
		return nil, false
	}
	list := ran.start.container
	if !strings.EqualFold(list.Data, "ul") && !strings.EqualFold(list.Data, "ol") {
		return nil, false
	}
	item := childAt(list, ran.start.offset)
	if item == nil || item.NextSibling != nil || !item.Element() || !strings.EqualFold(item.Data, "li") {
		return nil, false
	}
	return item, true
}

func selectedTrailingNestedListOwner(ran *jsRange) *dom.Node {
	if ran == nil || ran.start.container == nil || ran.start.container != ran.end.container || !ran.start.container.Element() || ran.start.offset < 0 || ran.end.offset != ran.start.offset+1 {
		return nil
	}
	owner := ran.start.container
	if !strings.EqualFold(owner.Data, "ul") && !strings.EqualFold(owner.Data, "ol") {
		return nil
	}
	selected := childAt(owner, ran.start.offset)
	if selected == nil || selected.NextSibling != nil || !selected.Element() || (!strings.EqualFold(selected.Data, "ul") && !strings.EqualFold(selected.Data, "ol")) {
		return nil
	}
	return owner
}

func selectedNestedListsWhoseTextIsDeleted(host *dom.Node, ran *jsRange) []*dom.Node {
	if host == nil || ran == nil || ran.start.container == nil || ran.end.container == nil ||
		compareBoundaryPoints(ran.start, ran.end) == 0 {
		return nil
	}
	start, end := ran.start, ran.end
	if compareBoundaryPoints(start, end) > 0 {
		start, end = end, start
	}
	var candidates []*dom.Node
	var visit func(*dom.Node, bool)
	visit = func(node *dom.Node, insideList bool) {
		if node == nil {
			return
		}
		isList := node.Element() && (strings.EqualFold(node.Data, "ul") || strings.EqualFold(node.Data, "ol"))
		if isList && insideList && isAncestorNode(node, end.container) && !isAncestorNode(node, start.container) {
			allTextSelected := true
			hasText := false
			var inspect func(*dom.Node) bool
			inspect = func(child *dom.Node) bool {
				if child != node && child.Element() && dom.ContentEditableState(child) == "false" {
					return false
				}
				if child.Type == dom.NodeText {
					if child.DataContent == "" {
						return true
					}
					hasText = true
					textStart := rangeBoundary{container: child, offset: 0}
					textEnd := rangeBoundary{container: child, offset: len(characterDataCodeUnits(child))}
					return compareBoundaryPoints(start, textStart) <= 0 && compareBoundaryPoints(textEnd, end) <= 0
				}
				for descendant := child.FirstChild; descendant != nil; descendant = descendant.NextSibling {
					if !inspect(descendant) {
						return false
					}
				}
				return true
			}
			allTextSelected = inspect(node)
			if allTextSelected && hasText {
				candidates = append(candidates, node)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child, insideList || isList)
		}
	}
	visit(host, false)
	return candidates
}

func selectedListItemsAdjacentToNestedContent(host *dom.Node, ran *jsRange) []*dom.Node {
	if host == nil || ran == nil || ran.start.container == nil || ran.end.container == nil ||
		compareBoundaryPoints(ran.start, ran.end) == 0 {
		return nil
	}
	start, end := ran.start, ran.end
	if compareBoundaryPoints(start, end) > 0 {
		start, end = end, start
	}
	containsList := func(root *dom.Node) bool {
		stack := []*dom.Node{root}
		for len(stack) > 0 {
			node := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.Element() && (strings.EqualFold(child.Data, "ul") || strings.EqualFold(child.Data, "ol")) {
					return true
				}
				stack = append(stack, child)
			}
		}
		return false
	}
	var selected []*dom.Node
	var visit func(*dom.Node)
	visit = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Element() && strings.EqualFold(node.Data, "li") && node.Parent != nil && node.Parent.Element() &&
			(strings.EqualFold(node.Parent.Data, "ul") || strings.EqualFold(node.Parent.Data, "ol")) {
			hasNestedPredecessor := false
			for previous := node.PrevSibling; previous != nil; previous = previous.PrevSibling {
				if previous.Element() && (strings.EqualFold(previous.Data, "ul") || strings.EqualFold(previous.Data, "ol") ||
					(strings.EqualFold(previous.Data, "li") && containsList(previous))) {
					hasNestedPredecessor = true
					break
				}
			}
			if following := node.NextSibling; following != nil && following.Element() &&
				(strings.EqualFold(following.Data, "ul") || strings.EqualFold(following.Data, "ol")) &&
				end.container != nil && end.container.Element() && end.offset == 0 && isAncestorNode(following, end.container) {
				hasNestedPredecessor = true
			}
			if hasNestedPredecessor {
				allTextSelected := true
				hasText := false
				var inspect func(*dom.Node) bool
				inspect = func(child *dom.Node) bool {
					if child != node && child.Element() && dom.ContentEditableState(child) == "false" {
						return false
					}
					if child.Type == dom.NodeText {
						if child.DataContent == "" {
							return true
						}
						hasText = true
						textStart := rangeBoundary{container: child, offset: 0}
						textEnd := rangeBoundary{container: child, offset: len(characterDataCodeUnits(child))}
						return compareBoundaryPoints(start, textStart) <= 0 && compareBoundaryPoints(textEnd, end) <= 0
					}
					for descendant := child.FirstChild; descendant != nil; descendant = descendant.NextSibling {
						if !inspect(descendant) {
							return false
						}
					}
					return true
				}
				allTextSelected = inspect(node)
				if allTextSelected && hasText {
					selected = append(selected, node)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(host)
	return selected
}

func selectedListWithNoneditableItem(ran *jsRange) *dom.Node {
	if ran == nil || ran.start.container == nil || ran.start.container != ran.end.container || !ran.start.container.Element() || ran.start.offset < 0 || ran.end.offset != ran.start.offset+1 {
		return nil
	}
	list := childAt(ran.start.container, ran.start.offset)
	if list == nil || !list.Element() || (!strings.EqualFold(list.Data, "ul") && !strings.EqualFold(list.Data, "ol")) {
		return nil
	}
	for item := list.FirstChild; item != nil; item = item.NextSibling {
		if item.Element() && strings.EqualFold(item.Data, "li") && dom.ContentEditableState(item) == "false" {
			return list
		}
	}
	return nil
}

func (r *Runtime) ensureEditingBlockPlaceholder(block *dom.Node) {
	if r == nil || block == nil || block.Doc == nil {
		return
	}
	if block.FirstChild == nil {
		block.AppendChild(block.Doc.NewElement("br"))
		r.notifyMutation()
		return
	}
	for child := block.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != dom.NodeText || child.DataContent != "" {
			return
		}
	}
	for child := block.FirstChild; child != nil; {
		next := child.NextSibling
		index := childIndex(block, child)
		r.adjustLiveRangesForNodeRemoval(block, child, index)
		block.RemoveChild(child)
		child = next
	}
	block.AppendChild(block.Doc.NewElement("br"))
	r.notifyMutation()
}
