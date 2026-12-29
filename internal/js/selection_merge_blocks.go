package js

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func mergeAdjacentEditingBlocksWithTrailingBreak(r *Runtime, start, end, host *dom.Node, preserveTrailingBreak bool) bool {
	sameKind := start != nil && end != nil && strings.EqualFold(start.Data, end.Data)
	preParagraphJoin := start != nil && end != nil &&
		((strings.EqualFold(start.Data, "pre") && strings.EqualFold(end.Data, "p")) ||
			(strings.EqualFold(start.Data, "p") && strings.EqualFold(end.Data, "pre")))
	definitionListJoin := start != nil && end != nil && start != end && !sameKind && start.Parent != nil && end.Parent != nil &&
		start.Parent != end.Parent && strings.EqualFold(start.Parent.Data, "dl") && strings.EqualFold(end.Parent.Data, "dl") &&
		(strings.EqualFold(start.Data, "dt") || strings.EqualFold(start.Data, "dd")) &&
		(strings.EqualFold(end.Data, "dt") || strings.EqualFold(end.Data, "dd"))
	if r == nil || start == nil || end == nil || start == end || start.Parent == nil || end.Parent == nil ||
		!start.Element() || !end.Element() || (!sameKind && !preParagraphJoin && !definitionListJoin) ||
		!start.IsConnected() || !end.IsConnected() {
		return false
	}
	startParent, endParent := start.Parent, end.Parent
	crossListJoin := false
	var between []*dom.Node
	var containerBetween []*dom.Node
	if startParent == endParent {
		foundEnd := false
		for sibling := start.NextSibling; sibling != nil; sibling = sibling.NextSibling {
			if sibling == end {
				foundEnd = true
				break
			}
			if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.Data) != "" {
				return false
			}
			between = append(between, sibling)
		}
		if !foundEnd {
			return false
		}
	} else if isListContainer(startParent) && isListContainer(endParent) && startParent.Parent != nil && startParent.Parent == endParent.Parent {
		for sibling := start.NextSibling; sibling != nil; sibling = sibling.NextSibling {
			if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
				return false
			}
		}
		for sibling := endParent.FirstChild; sibling != nil && sibling != end; sibling = sibling.NextSibling {
			if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
				return false
			}
		}
		foundEndList := false
		for sibling := startParent.NextSibling; sibling != nil; sibling = sibling.NextSibling {
			if sibling == endParent {
				foundEndList = true
				break
			}
			if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
				return false
			}
			containerBetween = append(containerBetween, sibling)
		}
		if !foundEndList {
			return false
		}
		crossListJoin = true
	} else if nestedBetween, ok := adjacentNestedListRootsForJoin(start, end, host); ok {
		containerBetween = nestedBetween
		crossListJoin = true
	} else {
		if !strings.EqualFold(startParent.Data, "dl") || !strings.EqualFold(endParent.Data, "dl") ||
			startParent.Parent == nil || startParent.Parent != endParent.Parent {
			return false
		}
		foundEnd := false
		for sibling := startParent.NextSibling; sibling != nil; sibling = sibling.NextSibling {
			if sibling == endParent {
				foundEnd = true
				break
			}
			if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
				return false
			}
			containerBetween = append(containerBetween, sibling)
		}
		if !foundEnd {
			return false
		}
	}
	lastText := lastEditableTextInSubtree(start, host)
	firstText := firstEditableTextInSubtree(end, host)
	preserveWhitespace := func(block *dom.Node) bool {
		if block == nil {
			return false
		}
		whiteSpace := strings.ToLower(strings.TrimSpace(r.computedValues(block)["white-space"]))
		if whiteSpace == "pre" || whiteSpace == "pre-wrap" || whiteSpace == "break-spaces" {
			return true
		}
		return strings.EqualFold(block.Data, "pre")
	}
	if !preserveWhitespace(start) && lastText != nil {
		units := characterDataCodeUnits(lastText)
		cut := len(units)
		for cut > 0 && isHTMLSpaceCodeUnit(units[cut-1]) {
			cut--
		}
		if cut < len(units) {
			r.replaceCharacterData(lastText, cut, len(units)-cut, "")
		}
	}
	if !preserveWhitespace(end) && firstText != nil {
		units := characterDataCodeUnits(firstText)
		cut := 0
		for cut < len(units) && isHTMLSpaceCodeUnit(units[cut]) {
			cut++
		}
		if cut > 0 {
			r.replaceCharacterData(firstText, 0, cut, "")
		}
	} else if preParagraphJoin && strings.EqualFold(end.Data, "pre") && firstText != nil {
		units := characterDataCodeUnits(firstText)
		spaceCount := 0
		for spaceCount < len(units) && units[spaceCount] == ' ' {
			spaceCount++
		}
		if spaceCount > 1 {
			preserved := make([]uint16, spaceCount)
			for i := range preserved {
				if i%2 == 1 {
					preserved[i] = '\u00a0'
				} else {
					preserved[i] = ' '
				}
			}
			r.replaceCharacterDataUnits(firstText, 0, spaceCount, preserved)
		}
	}
	if !preserveTrailingBreak && start.LastChild != nil && start.LastChild.Element() && strings.EqualFold(start.LastChild.Data, "br") {
		r.rangeRemoveNode(start.LastChild)
	}
	var splitBreak *dom.Node
	if crossListJoin {
		for child := end.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && strings.EqualFold(child.Data, "br") && child.NextSibling != nil && child != end.FirstChild {
				splitBreak = child
				break
			}
		}
	}
	for end.FirstChild != nil && end.FirstChild != splitBreak {
		child := end.FirstChild
		wasConnected := child.IsConnected()
		end.RemoveChild(child)
		start.AppendChild(child)
		r.markRadioGroupsDirtyForNodes([]*dom.Node{child})
		r.notifyMutation()
		if wasConnected {
			r.invokeDisconnectedCallbacks(child)
			r.activateDOMInsertedSubtree(child)
		}
	}
	if splitBreak != nil {
		r.rangeRemoveNode(splitBreak)
	}
	for _, whitespace := range between {
		r.rangeRemoveNode(whitespace)
	}
	if splitBreak == nil {
		r.rangeRemoveNode(end)
	}
	if splitBreak == nil && endParent != startParent && crossListJoin {
		prunedRightRoot := false
		for current := endParent; current != nil && current != host && current != startParent; {
			if current.FirstChild != nil || (!isListContainer(current) && !(current.Element() && strings.EqualFold(current.Data, "li"))) {
				break
			}
			parent := current.Parent
			if isListContainer(current) && parent == startParent.Parent {
				prunedRightRoot = true
			}
			r.rangeRemoveNode(current)
			current = parent
		}
		if prunedRightRoot {
			for _, whitespace := range containerBetween {
				r.rangeRemoveNode(whitespace)
			}
		}
	} else if splitBreak == nil && endParent != startParent && endParent.FirstChild == nil {
		r.rangeRemoveNode(endParent)
		for _, whitespace := range containerBetween {
			r.rangeRemoveNode(whitespace)
		}
	}
	if startParent != start.Parent || start.Parent == nil {
		return false
	}
	return true
}

func mergeInlineBeforeBlock(r *Runtime, start rangeBoundary, block, host *dom.Node) bool {
	if r == nil || start.container == nil || block == nil || host == nil ||
		!block.Element() || !block.IsConnected() || block.Parent == nil || editingHostFor(start.container) != host || editingHostFor(block) != host {
		return false
	}
	var startRoot *dom.Node
	if start.container.Element() && start.offset > 0 {
		if previous := childAt(start.container, start.offset-1); previous != nil {
			if text := lastEditableTextInSubtree(previous, host); text != nil {
				start = rangeBoundary{container: text, offset: len(characterDataCodeUnits(text))}
			} else if !isEditingBlockElement(previous) && editingHostFor(previous) == host {
				startRoot = previous
			}
		}
	}
	if startRoot == nil && start.container.Type != dom.NodeText {
		return false
	}
	if startRoot == nil {
		startRoot = start.container
		for startRoot != nil && startRoot.Parent != block.Parent {
			startRoot = startRoot.Parent
		}
	}
	if startRoot == nil || startRoot.Parent != block.Parent || startRoot == block || isEditingBlockElement(startRoot) {
		return false
	}
	var separators []*dom.Node
	lineBreaks := 0
	next := startRoot.NextSibling
	for next != nil && next != block {
		if next.Type == dom.NodeText && strings.TrimSpace(next.DataContent) == "" {
			separators = append(separators, next)
			next = next.NextSibling
			continue
		}
		if next.Element() && strings.EqualFold(next.Data, "br") && lineBreaks == 0 {
			lineBreaks++
			separators = append(separators, next)
			next = next.NextSibling
			continue
		}
		return false
	}
	if next != block {
		return false
	}
	if start.container.Type == dom.NodeText {
		if lastEditableTextInSubtree(startRoot, host) != start.container || start.offset != len(characterDataCodeUnits(start.container)) {
			return false
		}
	} else if start.container.Element() && startRoot.Parent != start.container && startRoot != start.container {
		return false
	}
	parent := block.Parent
	reference := block
	preservesWhitespace := func(node *dom.Node) bool {
		if node == nil {
			return false
		}
		whiteSpace := strings.ToLower(strings.TrimSpace(r.computedValues(node)["white-space"]))
		return whiteSpace == "pre" || whiteSpace == "pre-wrap" || whiteSpace == "break-spaces" || strings.EqualFold(node.Data, "pre")
	}
	if !preservesWhitespace(startRoot) {
		if text := lastEditableTextInSubtree(startRoot, host); text != nil {
			units := characterDataCodeUnits(text)
			cut := len(units)
			for cut > 0 && isHTMLSpaceCodeUnit(units[cut-1]) {
				cut--
			}
			if cut < len(units) {
				r.replaceCharacterData(text, cut, len(units)-cut, "")
			}
		}
	}
	if !preservesWhitespace(block) {
		if text := firstEditableTextInSubtree(block, host); text != nil {
			units := characterDataCodeUnits(text)
			cut := 0
			for cut < len(units) && isHTMLSpaceCodeUnit(units[cut]) {
				cut++
			}
			if cut > 0 {
				r.replaceCharacterData(text, 0, cut, "")
			}
		}
	}
	for _, separator := range separators {
		if separator.Parent != nil {
			r.rangeRemoveNode(separator)
		}
	}
	for child := block.FirstChild; child != nil; {
		if child.Element() && strings.EqualFold(child.Data, "br") {
			r.rangeRemoveNode(child)
			break
		}
		nextChild := child.NextSibling
		wasConnected := child.IsConnected()
		block.RemoveChild(child)
		parent.InsertNode(child, reference)
		r.markRadioGroupsDirtyForNodes([]*dom.Node{child})
		r.notifyMutation()
		if wasConnected {
			r.invokeDisconnectedCallbacks(child)
			r.activateDOMInsertedSubtree(child)
		}
		child = nextChild
	}
	if block.FirstChild == nil {
		r.rangeRemoveNode(block)
	}
	return true
}

func mergeInlineBeforeListItem(r *Runtime, start rangeBoundary, item *dom.Node, end rangeBoundary, host *dom.Node) bool {
	if r == nil || item == nil || !item.Element() || !strings.EqualFold(item.Data, "li") || item.Parent == nil ||
		!item.IsConnected() || editingHostFor(item) != host {
		return false
	}
	list := item.Parent
	if !isListContainer(list) || list.Parent == nil || firstElementChildNode(list) != item {
		return false
	}
	firstText := firstEditableTextInSubtree(item, host)
	if firstText == nil || end.container != firstText || end.offset != 0 {
		return false
	}
	parent := list.Parent
	var startRoot *dom.Node
	if start.container != nil && start.container.Type == dom.NodeText {
		startRoot = start.container
		for startRoot != nil && startRoot.Parent != parent {
			startRoot = startRoot.Parent
		}
		if startRoot == nil || startRoot.Parent != parent || lastEditableTextInSubtree(startRoot, host) != start.container ||
			start.offset != len(characterDataCodeUnits(start.container)) || isEditingBlockElement(startRoot) {
			return false
		}
	} else {
		return false
	}
	var separators []*dom.Node
	for next := startRoot.NextSibling; next != nil && next != list; next = next.NextSibling {
		if next.Type == dom.NodeText && strings.TrimSpace(next.DataContent) == "" {
			separators = append(separators, next)
			continue
		}
		if next.Element() && strings.EqualFold(next.Data, "br") && len(separators) == 0 {
			separators = append(separators, next)
			continue
		}
		return false
	}
	foundList := false
	for next := startRoot.NextSibling; next != nil; next = next.NextSibling {
		if next == list {
			foundList = true
			break
		}
	}
	if !foundList {
		return false
	}
	lineChildren := make([]*dom.Node, 0, nodeChildCount(item))
	lineLastText := lastEditableTextInSubtree(item, host)
	for child := item.FirstChild; child != nil; child = child.NextSibling {
		if child.Element() && strings.EqualFold(child.Data, "br") {
			break
		}
		if isEditingBlockElement(child) || child.Type == dom.NodeComment || child.Type == dom.NodeDoctype {
			return false
		}
		lineChildren = append(lineChildren, child)
	}
	preservesWhitespace := func(node *dom.Node) bool {
		whiteSpace := strings.ToLower(strings.TrimSpace(r.computedValues(node)["white-space"]))
		return whiteSpace == "pre" || whiteSpace == "pre-wrap" || whiteSpace == "break-spaces" || strings.EqualFold(node.Data, "pre")
	}
	if !preservesWhitespace(startRoot) {
		if text := lastEditableTextInSubtree(startRoot, host); text != nil {
			units := characterDataCodeUnits(text)
			cut := len(units)
			for cut > 0 && isHTMLSpaceCodeUnit(units[cut-1]) {
				cut--
			}
			if cut < len(units) {
				r.replaceCharacterData(text, cut, len(units)-cut, "")
			}
		}
	}
	if !preservesWhitespace(item) {
		units := characterDataCodeUnits(firstText)
		cut := 0
		for cut < len(units) && isHTMLSpaceCodeUnit(units[cut]) {
			cut++
		}
		if lineLastText != nil {
			units := characterDataCodeUnits(lineLastText)
			cut := len(units)
			for cut > 0 && isHTMLSpaceCodeUnit(units[cut-1]) {
				cut--
			}
			if cut < len(units) {
				r.replaceCharacterData(lineLastText, cut, len(units)-cut, "")
			}
		}
		if cut > 0 {
			r.replaceCharacterData(firstText, 0, cut, "")
		}
	}
	for _, separator := range separators {
		r.rangeRemoveNode(separator)
	}
	for _, child := range lineChildren {
		if child.Parent != item {
			continue
		}
		wasConnected := child.IsConnected()
		item.RemoveChild(child)
		parent.InsertNode(child, list)
		r.markRadioGroupsDirtyForNodes([]*dom.Node{child})
		r.notifyMutation()
		if wasConnected {
			r.invokeDisconnectedCallbacks(child)
			r.activateDOMInsertedSubtree(child)
		}
	}
	if item.FirstChild != nil && item.FirstChild.Element() && strings.EqualFold(item.FirstChild.Data, "br") {
		r.rangeRemoveNode(item.FirstChild)
	}
	if item.FirstChild == nil {
		r.rangeRemoveNode(item)
	}
	if firstElementChildNode(list) == nil {
		next := list.NextSibling
		r.rangeRemoveNode(list)
		for next != nil && next.Type == dom.NodeText && strings.TrimSpace(next.DataContent) == "" {
			following := next.NextSibling
			r.rangeRemoveNode(next)
			next = following
		}
		if next != nil && next.Type == dom.NodeText && !preservesWhitespace(next) {
			units := characterDataCodeUnits(next)
			cut := 0
			for cut < len(units) && isHTMLSpaceCodeUnit(units[cut]) {
				cut++
			}
			if cut > 0 {
				r.replaceCharacterData(next, 0, cut, "")
			}
		}
	}
	return true
}

func firstElementChildNode(parent *dom.Node) *dom.Node {
	if parent == nil {
		return nil
	}
	for child := parent.FirstChild; child != nil; child = child.NextSibling {
		if child.Element() {
			return child
		}
	}
	return nil
}

func mergeInlineAfterBlock(r *Runtime, block *dom.Node, start, end rangeBoundary, host *dom.Node) bool {
	if r == nil || block == nil || block.Parent == nil || host == nil || !block.Element() || !block.IsConnected() ||
		editingHostFor(block) != host || !boundaryAtEditingBlockEnd(host, block, start) {
		return false
	}
	if end.container == nil || editingHostFor(end.container) != host {
		return false
	}
	parent := block.Parent
	endRoot := end.container
	for endRoot != nil && endRoot.Parent != parent {
		endRoot = endRoot.Parent
	}
	if endRoot == nil || endRoot.Parent != parent || isEditingBlockElement(endRoot) {
		return false
	}
	firstText := firstEditableTextInSubtree(endRoot, host)
	if end.container.Type == dom.NodeText {
		if end.container != firstText || end.offset != 0 {
			return false
		}
	} else if end.container != endRoot || end.offset != 0 {
		return false
	}
	var separators []*dom.Node
	for next := block.NextSibling; next != nil && next != endRoot; next = next.NextSibling {
		if next.Type == dom.NodeText && strings.TrimSpace(next.DataContent) == "" {
			separators = append(separators, next)
			continue
		}
		if next.Element() && strings.EqualFold(next.Data, "br") && len(separators) == 0 {
			separators = append(separators, next)
			continue
		}
		return false
	}
	found := false
	for next := block.NextSibling; next != nil; next = next.NextSibling {
		if next == endRoot {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	preservesWhitespace := func(node *dom.Node) bool {
		if node == nil {
			return false
		}
		whiteSpace := strings.ToLower(strings.TrimSpace(r.computedValues(node)["white-space"]))
		return whiteSpace == "pre" || whiteSpace == "pre-wrap" || whiteSpace == "break-spaces" || strings.EqualFold(node.Data, "pre")
	}
	if !preservesWhitespace(block) {
		if text := lastEditableTextInSubtree(block, host); text != nil {
			units := characterDataCodeUnits(text)
			cut := len(units)
			for cut > 0 && isHTMLSpaceCodeUnit(units[cut-1]) {
				cut--
			}
			if cut < len(units) {
				r.replaceCharacterData(text, cut, len(units)-cut, "")
			}
		}
	}
	if !preservesWhitespace(endRoot) && firstText != nil {
		units := characterDataCodeUnits(firstText)
		cut := 0
		for cut < len(units) && isHTMLSpaceCodeUnit(units[cut]) {
			cut++
		}
		if cut > 0 {
			r.replaceCharacterData(firstText, 0, cut, "")
		}
	}
	for _, separator := range separators {
		r.rangeRemoveNode(separator)
	}
	if endRoot.Type == dom.NodeText {
		parent.RemoveChild(endRoot)
		block.AppendChild(endRoot)
		r.notifyMutation()
	} else {
		for endRoot.FirstChild != nil {
			child := endRoot.FirstChild
			wasConnected := child.IsConnected()
			endRoot.RemoveChild(child)
			block.AppendChild(child)
			r.markRadioGroupsDirtyForNodes([]*dom.Node{child})
			r.notifyMutation()
			if wasConnected {
				r.invokeDisconnectedCallbacks(child)
				r.activateDOMInsertedSubtree(child)
			}
		}
		r.rangeRemoveNode(endRoot)
	}
	return true
}

func mergeInlineAfterListItem(r *Runtime, item *dom.Node, start, end rangeBoundary, host *dom.Node) bool {
	if r == nil || item == nil || item.Parent == nil || !item.Element() || !strings.EqualFold(item.Data, "li") ||
		!item.IsConnected() || editingHostFor(item) != host || !boundaryAtEditingBlockEnd(host, item, start) {
		return false
	}
	list := item.Parent
	if !isListContainer(list) || list.Parent == nil || lastElementChildNode(list) != item || end.container == nil || editingHostFor(end.container) != host {
		return false
	}
	parent := list.Parent
	endRoot := end.container
	for endRoot != nil && endRoot.Parent != parent {
		endRoot = endRoot.Parent
	}
	if endRoot == nil || endRoot.Parent != parent || isEditingBlockElement(endRoot) {
		return false
	}
	firstText := firstEditableTextInSubtree(endRoot, host)
	if end.container.Type == dom.NodeText {
		if end.container != firstText || end.offset != 0 {
			return false
		}
	} else if end.container != endRoot || end.offset != 0 {
		return false
	}
	var separators []*dom.Node
	for next := list.NextSibling; next != nil && next != endRoot; next = next.NextSibling {
		if next.Type == dom.NodeText && strings.TrimSpace(next.DataContent) == "" {
			separators = append(separators, next)
			continue
		}
		return false
	}
	found := false
	for next := list.NextSibling; next != nil; next = next.NextSibling {
		if next == endRoot {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	preservesWhitespace := func(node *dom.Node) bool {
		if node == nil {
			return false
		}
		whiteSpace := strings.ToLower(strings.TrimSpace(r.computedValues(node)["white-space"]))
		return whiteSpace == "pre" || whiteSpace == "pre-wrap" || whiteSpace == "break-spaces" || strings.EqualFold(node.Data, "pre")
	}
	if !preservesWhitespace(item) {
		if text := lastEditableTextInSubtree(item, host); text != nil {
			units := characterDataCodeUnits(text)
			cut := len(units)
			for cut > 0 && isHTMLSpaceCodeUnit(units[cut-1]) {
				cut--
			}
			if cut < len(units) {
				r.replaceCharacterData(text, cut, len(units)-cut, "")
			}
		}
	}
	if !preservesWhitespace(endRoot) && firstText != nil {
		units := characterDataCodeUnits(firstText)
		cut := 0
		for cut < len(units) && isHTMLSpaceCodeUnit(units[cut]) {
			cut++
		}
		if cut > 0 {
			r.replaceCharacterData(firstText, 0, cut, "")
		}
	}
	for _, separator := range separators {
		r.rangeRemoveNode(separator)
	}
	if endRoot.Type == dom.NodeText {
		parent.RemoveChild(endRoot)
		item.AppendChild(endRoot)
		r.notifyMutation()
	} else {
		for endRoot.FirstChild != nil {
			child := endRoot.FirstChild
			wasConnected := child.IsConnected()
			endRoot.RemoveChild(child)
			item.AppendChild(child)
			r.markRadioGroupsDirtyForNodes([]*dom.Node{child})
			r.notifyMutation()
			if wasConnected {
				r.invokeDisconnectedCallbacks(child)
				r.activateDOMInsertedSubtree(child)
			}
		}
		r.rangeRemoveNode(endRoot)
	}
	return true
}

func lastElementChildNode(parent *dom.Node) *dom.Node {
	if parent == nil {
		return nil
	}
	for child := parent.LastChild; child != nil; child = child.PrevSibling {
		if child.Element() {
			return child
		}
	}
	return nil
}

func mergeNestedListIntoPreviousItem(r *Runtime, start, end, host *dom.Node) bool {
	if r == nil || start == nil || end == nil || host == nil || start == end ||
		!start.Element() || !end.Element() || !strings.EqualFold(start.Data, "li") || !strings.EqualFold(end.Data, "li") ||
		start.Parent == nil || !isListContainer(start.Parent) || !start.IsConnected() || !end.IsConnected() {
		return false
	}
	for owner := end.Parent; owner != nil && owner != host; owner = owner.Parent {
		if !owner.Element() || !strings.EqualFold(owner.Data, "li") || owner.Parent != start.Parent {
			continue
		}
		next := start.NextSibling
		for next != nil && next.Type == dom.NodeText && strings.TrimSpace(next.DataContent) == "" {
			next = next.NextSibling
		}
		if next != owner {
			return false
		}
		var nestedList *dom.Node
		for child := owner.FirstChild; child != nil; child = child.NextSibling {
			if isListContainer(child) && isAncestorNode(child, end) {
				nestedList = child
				continue
			}
			if child.Type == dom.NodeText && strings.TrimSpace(child.DataContent) == "" {
				continue
			}
			return false
		}
		if nestedList == nil {
			return false
		}
		wasConnected := nestedList.IsConnected()
		owner.RemoveChild(nestedList)
		start.AppendChild(nestedList)
		r.markRadioGroupsDirtyForNodes([]*dom.Node{nestedList})
		r.notifyMutation()
		if wasConnected {
			r.invokeDisconnectedCallbacks(nestedList)
			r.activateDOMInsertedSubtree(nestedList)
		}
		r.rangeRemoveNode(owner)
		ensureNestedListPlaceholder(r, nestedList)
		return true
	}
	return false
}

func removeEmptyLeadingListRoot(r *Runtime, start, end, host *dom.Node) bool {
	if r == nil || start == nil || end == nil || host == nil || start == end ||
		!start.Element() || !end.Element() || !strings.EqualFold(start.Data, "li") || !strings.EqualFold(end.Data, "li") ||
		start.TextContent() != "" || end.TextContent() == "" {
		return false
	}
	rootFor := func(node *dom.Node) *dom.Node {
		var root *dom.Node
		for current := node.Parent; current != nil && current != host; current = current.Parent {
			if isListContainer(current) {
				root = current
			}
		}
		return root
	}
	leftRoot, rightRoot := rootFor(start), rootFor(end)
	if leftRoot == nil || rightRoot == nil || leftRoot == rightRoot || leftRoot.Parent == nil || leftRoot.Parent != rightRoot.Parent || end.Parent == rightRoot {
		return false
	}
	for current := start; current != leftRoot; current = current.Parent {
		if current == nil || current.Parent == nil {
			return false
		}
		for sibling := current.Parent.FirstChild; sibling != nil; sibling = sibling.NextSibling {
			if sibling == current {
				continue
			}
			if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
				return false
			}
		}
	}
	for sibling := leftRoot.NextSibling; sibling != nil && sibling != rightRoot; sibling = sibling.NextSibling {
		if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
			return false
		}
	}
	rootParent := leftRoot.Parent
	r.rangeRemoveNode(leftRoot)
	for current := rootParent; current != nil && current != host; {
		if current.FirstChild != nil || (!isListContainer(current) && !(current.Element() && strings.EqualFold(current.Data, "li"))) {
			break
		}
		parent := current.Parent
		r.rangeRemoveNode(current)
		current = parent
	}
	return true
}

func ensureNestedListPlaceholder(r *Runtime, list *dom.Node) {
	if r == nil || !isListContainer(list) || list.TextContent() != "" {
		return
	}
	var item *dom.Node
	for child := list.FirstChild; child != nil; child = child.NextSibling {
		if child.Element() && strings.EqualFold(child.Data, "li") {
			item = child
			break
		}
	}
	if item == nil {
		item = list.Doc.NewElement("li")
		list.AppendChild(item)
		r.notifyMutation()
	}
	hasContent, hasBreak := false, false
	for child := item.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == dom.NodeText && strings.TrimSpace(child.DataContent) == "" {
			continue
		}
		if child.Element() && strings.EqualFold(child.Data, "br") {
			hasBreak = true
			continue
		}
		hasContent = true
	}
	if !hasContent && !hasBreak {
		item.AppendChild(list.Doc.NewElement("br"))
		r.notifyMutation()
	}
}

func adjacentNestedListRootsForJoin(start, end, host *dom.Node) ([]*dom.Node, bool) {
	if start == nil || end == nil || host == nil || !strings.EqualFold(start.Data, "li") || !strings.EqualFold(end.Data, "li") ||
		!isListContainer(start.Parent) || !isListContainer(end.Parent) {
		return nil, false
	}
	rootFor := func(node *dom.Node) *dom.Node {
		var root *dom.Node
		for current := node.Parent; current != nil && current != host; current = current.Parent {
			if isListContainer(current) {
				root = current
			}
		}
		return root
	}
	leftRoot, rightRoot := rootFor(start), rootFor(end)
	if leftRoot == nil || rightRoot == nil {
		return nil, false
	}
	if leftRoot == rightRoot && end.Parent == rightRoot {
		for sibling := start.NextSibling; sibling != nil; sibling = sibling.NextSibling {
			if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
				return nil, false
			}
		}
		for anchor := start.Parent; anchor != nil && anchor != host; anchor = anchor.Parent {
			isContainingItem := anchor.Element() && strings.EqualFold(anchor.Data, "li") && anchor.Parent == end.Parent
			isNestedList := isListContainer(anchor) && anchor != leftRoot && anchor.Parent == end.Parent
			if !isContainingItem && !isNestedList {
				continue
			}
			foundEnd := false
			for sibling := anchor.NextSibling; sibling != nil; sibling = sibling.NextSibling {
				if sibling == end {
					foundEnd = true
					break
				}
				if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
					return nil, false
				}
			}
			if !foundEnd {
				return nil, false
			}
			for current := start; current != anchor; current = current.Parent {
				if current == nil || current.Parent == nil {
					return nil, false
				}
				for sibling := current.NextSibling; sibling != nil; sibling = sibling.NextSibling {
					if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
						return nil, false
					}
				}
			}
			return nil, true
		}
		return nil, false
	}
	if leftRoot == rightRoot || leftRoot.Parent == nil || leftRoot.Parent != rightRoot.Parent {
		return nil, false
	}
	for sibling := start.NextSibling; sibling != nil; sibling = sibling.NextSibling {
		if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
			return nil, false
		}
	}
	for current := end; current != rightRoot; current = current.Parent {
		if current == nil || current.Parent == nil {
			return nil, false
		}
		for sibling := current.PrevSibling; sibling != nil; sibling = sibling.PrevSibling {
			if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
				return nil, false
			}
		}
	}
	for current := start; current != leftRoot; current = current.Parent {
		if current == nil || current.Parent == nil {
			return nil, false
		}
		for sibling := current.NextSibling; sibling != nil; sibling = sibling.NextSibling {
			if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
				return nil, false
			}
		}
	}
	var between []*dom.Node
	for sibling := leftRoot.NextSibling; sibling != nil; sibling = sibling.NextSibling {
		if sibling == rightRoot {
			return between, true
		}
		if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.DataContent) != "" {
			return nil, false
		}
		between = append(between, sibling)
	}
	return nil, false
}

func isListContainer(node *dom.Node) bool {
	return node != nil && node.Element() && (strings.EqualFold(node.Data, "ul") || strings.EqualFold(node.Data, "ol"))
}

func isAtomicEditingElement(node *dom.Node) bool {
	if node == nil || !node.Element() {
		return false
	}
	switch strings.ToLower(node.Data) {
	case "br", "hr", "img", "input", "video", "audio", "iframe", "object", "embed":
		return true
	default:
		return false
	}
}

func isHTMLSpaceCodeUnit(unit uint16) bool {
	switch unit {
	case 0x0009, 0x000A, 0x000C, 0x000D, 0x0020:
		return true
	default:
		return false
	}
}

func isLeadingHTMLSpaceRun(units []uint16, offset int) bool {
	if offset < 0 || offset > len(units) {
		return false
	}
	for i := 0; i < offset; i++ {
		if !isHTMLSpaceCodeUnit(units[i]) {
			return false
		}
	}
	return offset > 0
}

func leadingHTMLSpaceEnd(units []uint16) int {
	end := 0
	for end < len(units) && isHTMLSpaceCodeUnit(units[end]) {
		end++
	}
	return end
}

func previousCharacterStart(text *dom.Node) (int, bool) {
	if text == nil || text.Type != dom.NodeText {
		return 0, false
	}
	units := characterDataCodeUnits(text)
	if len(units) == 0 {
		return 0, false
	}
	start := len(units) - 1
	if units[start] >= 0xDC00 && units[start] <= 0xDFFF && start > 0 && units[start-1] >= 0xD800 && units[start-1] <= 0xDBFF {
		start--
	}
	return start, true
}

func lastEditableTextInSubtree(node, host *dom.Node) *dom.Node {
	if node == nil || editingHostFor(node) != host {
		return nil
	}
	for child := node.LastChild; child != nil; child = child.PrevSibling {
		if text := lastEditableTextInSubtree(child, host); text != nil {
			return text
		}
	}
	if node.Type == dom.NodeText {
		return node
	}
	return nil
}
