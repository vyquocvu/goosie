package js

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func nextCharacterBoundary(text *dom.Node, offset int) int {
	units := characterDataCodeUnits(text)
	if offset < 0 {
		offset = 0
	}
	if offset >= len(units) {
		return len(units)
	}
	if units[offset] >= 0xD800 && units[offset] <= 0xDBFF && offset+1 < len(units) && units[offset+1] >= 0xDC00 && units[offset+1] <= 0xDFFF {
		return offset + 2
	}
	return offset + 1
}

func previousEditableTextBoundary(host, container *dom.Node, offset int) (rangeBoundary, bool) {
	if host == nil || container == nil || !isAncestorNode(host, container) {
		return rangeBoundary{}, false
	}
	if container.Type == dom.NodeText {
		units := characterDataCodeUnits(container)
		if offset > len(units) {
			offset = len(units)
		}
		if offset > 0 {
			start := offset - 1
			if units[start] >= 0xDC00 && units[start] <= 0xDFFF && start > 0 && units[start-1] >= 0xD800 && units[start-1] <= 0xDBFF {
				start--
			}
			return rangeBoundary{container: container, offset: start}, true
		}
	}
	if container.Element() {
		child := container.FirstChild
		var previous *dom.Node
		for i := 0; i < offset && child != nil; i++ {
			previous = child
			child = child.NextSibling
		}
		if previous != nil {
			if text := lastEditableTextInSubtree(previous, host); text != nil {
				if start, ok := previousCharacterStart(text); ok {
					return rangeBoundary{container: text, offset: start}, true
				}
			}
		}
	}
	for node := container; node != nil && node != host; {
		if sibling := node.PrevSibling; sibling != nil {
			node = sibling
			if text := lastEditableTextInSubtree(node, host); text != nil {
				if start, ok := previousCharacterStart(text); ok {
					return rangeBoundary{container: text, offset: start}, true
				}
			}
			continue
		}
		node = node.Parent
	}
	return rangeBoundary{}, false
}

func textChildTargetRange(ran *jsRange) (rangeBoundary, rangeBoundary, bool) {
	if ran == nil || ran.start.container == nil || ran.start.container != ran.end.container || !ran.start.container.Element() {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	parent := ran.start.container
	if ran.start.offset < 0 || ran.end.offset != ran.start.offset+1 {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	child := parent.FirstChild
	for i := 0; i < ran.start.offset && child != nil; i++ {
		child = child.NextSibling
	}
	if child == nil || child.Type != dom.NodeText {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	return rangeBoundary{container: child, offset: 0}, rangeBoundary{container: child, offset: len(characterDataCodeUnits(child))}, true
}

func nonEditableListTargetRange(ran *jsRange) (rangeBoundary, rangeBoundary, bool) {
	if ran == nil || ran.start.container == nil || ran.start.container != ran.end.container || !ran.start.container.Element() {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	parent := ran.start.container
	if ran.start.offset < 0 || ran.end.offset != ran.start.offset+1 {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	list := childAt(parent, ran.start.offset)
	if list == nil || !list.Element() || (!strings.EqualFold(list.Data, "ul") && !strings.EqualFold(list.Data, "ol")) {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	first, last := list.FirstChild, list.LastChild
	if first == nil || last == nil || !first.Element() || !last.Element() || !strings.EqualFold(first.Data, "li") || !strings.EqualFold(last.Data, "li") {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	hasNoneditable := false
	for item := list.FirstChild; item != nil; item = item.NextSibling {
		if item.Element() && strings.EqualFold(item.Data, "li") && dom.ContentEditableState(item) == "false" {
			hasNoneditable = true
			break
		}
	}
	if !hasNoneditable {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	start := rangeBoundary{container: first, offset: 0}
	if dom.ContentEditableState(first) == "false" {
		start = rangeBoundary{container: list, offset: 0}
	} else if boundary, ok := listItemEdgeBoundary(first, true); ok {
		start = boundary
	}
	end := rangeBoundary{container: last, offset: nodeChildCount(last)}
	if dom.ContentEditableState(last) == "false" {
		end = rangeBoundary{container: list, offset: nodeChildCount(list)}
	} else if boundary, ok := listItemEdgeBoundary(last, false); ok {
		end = boundary
	}
	return start, end, true
}

func listItemEdgeBoundary(item *dom.Node, start bool) (rangeBoundary, bool) {
	var visit func(*dom.Node) (rangeBoundary, bool)
	visit = func(node *dom.Node) (rangeBoundary, bool) {
		if node != item && node.Element() && dom.ContentEditableState(node) == "false" {
			return rangeBoundary{}, false
		}
		if node.Type == dom.NodeText {
			if start {
				return rangeBoundary{container: node, offset: 0}, true
			}
			return rangeBoundary{container: node, offset: len(characterDataCodeUnits(node))}, true
		}
		if node.Element() && strings.EqualFold(node.Data, "br") {
			if start {
				return rangeBoundary{container: node, offset: 0}, true
			}
			parent := node.Parent
			if parent != nil {
				return rangeBoundary{container: parent, offset: childIndex(parent, node) + 1}, true
			}
		}
		if start {
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if boundary, ok := visit(child); ok {
					return boundary, true
				}
			}
		} else {
			for child := node.LastChild; child != nil; child = child.PrevSibling {
				if boundary, ok := visit(child); ok {
					return boundary, true
				}
			}
		}
		return rangeBoundary{}, false
	}
	return visit(item)
}

func listItemTextTargetRange(ran *jsRange) (rangeBoundary, rangeBoundary, bool) {
	if ran == nil || ran.start.container == nil || ran.start.container != ran.end.container || !ran.start.container.Element() {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	list := ran.start.container
	if !strings.EqualFold(list.Data, "ul") && !strings.EqualFold(list.Data, "ol") {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	if ran.start.offset < 0 || ran.end.offset != ran.start.offset+1 {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	item := childAt(list, ran.start.offset)
	if item == nil || item.NextSibling != nil || !item.Element() || !strings.EqualFold(item.Data, "li") || dom.ContentEditableState(item) == "false" {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	text := item.FirstChild
	if text == nil || text != item.LastChild || text.Type != dom.NodeText {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	return rangeBoundary{container: text, offset: 0}, rangeBoundary{container: text, offset: len(characterDataCodeUnits(text))}, true
}

func nestedListTextTargetRange(ran *jsRange) (rangeBoundary, rangeBoundary, bool) {
	if ran == nil || ran.start.container == nil || ran.start.container != ran.end.container || !ran.start.container.Element() || ran.start.offset < 0 || ran.end.offset != ran.start.offset+1 {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	selected := childAt(ran.start.container, ran.start.offset)
	if selected == nil || !selected.Element() || (!strings.EqualFold(selected.Data, "ul") && !strings.EqualFold(selected.Data, "ol")) {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	var text *dom.Node
	stack := []*dom.Node{selected}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node != selected && node.Element() && dom.ContentEditableState(node) == "false" {
			return rangeBoundary{}, rangeBoundary{}, false
		}
		if node.Type == dom.NodeText {
			if text != nil {
				return rangeBoundary{}, rangeBoundary{}, false
			}
			text = node
			continue
		}
		if node.Element() && strings.EqualFold(node.Data, "br") {
			return rangeBoundary{}, rangeBoundary{}, false
		}
		for child := node.LastChild; child != nil; child = child.PrevSibling {
			stack = append(stack, child)
		}
	}
	if text == nil {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	return rangeBoundary{container: text, offset: 0}, rangeBoundary{container: text, offset: len(characterDataCodeUnits(text))}, true
}

func listItemTextBoundaryTargetRange(host *dom.Node, ran *jsRange) (rangeBoundary, rangeBoundary, bool) {
	if host == nil || ran == nil || ran.start.container == nil || ran.end.container == nil || compareBoundaryPoints(ran.start, ran.end) == 0 {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	start, end := ran.start, ran.end
	if start.container.Type == dom.NodeText && end.container.Element() && strings.EqualFold(end.container.Data, "li") && end.offset == 0 {
		if text := firstEditableTextInSubtree(end.container, host); text != nil && separateEditingListRoots(start.container, end.container, host) {
			return start, rangeBoundary{container: text, offset: 0}, true
		}
	}
	if end.container.Type == dom.NodeText && start.container.Element() && strings.EqualFold(start.container.Data, "li") && start.offset == nodeChildCount(start.container) {
		if text := lastEditableTextInSubtree(start.container, host); text != nil && separateEditingListRoots(end.container, start.container, host) {
			return rangeBoundary{container: text, offset: len(characterDataCodeUnits(text))}, end, true
		}
	}
	return rangeBoundary{}, rangeBoundary{}, false
}

func singleDefinitionListSelectionTargetRange(host *dom.Node, ran *jsRange) (rangeBoundary, rangeBoundary, bool) {
	if host == nil || ran == nil || ran.start.container == nil || ran.end.container == nil ||
		ran.start.container.Type != dom.NodeText || ran.end.container.Type != dom.NodeText ||
		compareBoundaryPoints(ran.start, ran.end) >= 0 ||
		ran.start.offset != len(characterDataCodeUnits(ran.start.container)) ||
		ran.end.offset != len(characterDataCodeUnits(ran.end.container)) {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	definitionItemFor := func(node *dom.Node) *dom.Node {
		for current := node; current != nil && current != host; current = current.Parent {
			if current.Element() && (strings.EqualFold(current.Data, "dt") || strings.EqualFold(current.Data, "dd")) &&
				current.Parent != nil && strings.EqualFold(current.Parent.Data, "dl") {
				return current
			}
		}
		return nil
	}
	startItem, endItem := definitionItemFor(ran.start.container), definitionItemFor(ran.end.container)
	if startItem == nil || endItem == nil || startItem == endItem ||
		firstEditableTextInSubtree(startItem, host) != ran.start.container ||
		lastEditableTextInSubtree(endItem, host) != ran.end.container {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	startList, endList := startItem.Parent, endItem.Parent
	definitionItemCount := func(list *dom.Node) int {
		count := 0
		for child := list.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && (strings.EqualFold(child.Data, "dt") || strings.EqualFold(child.Data, "dd")) {
				count++
				continue
			}
			if child.Type != dom.NodeText || strings.TrimSpace(child.Data) != "" {
				return 0
			}
		}
		return count
	}
	startItemCount, endItemCount := definitionItemCount(startList), definitionItemCount(endList)
	if startList == endList || startList.Parent == nil || startList.Parent != endList.Parent ||
		startItemCount == 0 || endItemCount == 0 {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	for sibling := startList.NextSibling; sibling != nil; sibling = sibling.NextSibling {
		if sibling == endList {
			if startItemCount > 1 && endItemCount == 1 {
				return ran.start, rangeBoundary{container: endItem, offset: 0}, true
			}
			if startItemCount == 1 && endItemCount == 1 {
				start := ran.start
				start.offset = 0
				return start, ran.end, true
			}
			return rangeBoundary{}, rangeBoundary{}, false
		}
		if sibling.Type != dom.NodeText || strings.TrimSpace(sibling.Data) != "" {
			return rangeBoundary{}, rangeBoundary{}, false
		}
	}
	return rangeBoundary{}, rangeBoundary{}, false
}

func separateEditingListRoots(start, end, host *dom.Node) bool {
	rootFor := func(node *dom.Node) *dom.Node {
		var root *dom.Node
		for current := node; current != nil && current != host; current = current.Parent {
			if current.Element() && (strings.EqualFold(current.Data, "ul") || strings.EqualFold(current.Data, "ol")) {
				root = current
			}
		}
		return root
	}
	startRoot, endRoot := rootFor(start), rootFor(end)
	if startRoot == nil || endRoot == nil || startRoot == endRoot {
		return false
	}
	stack := []*dom.Node{startRoot}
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

func normalizeEditingTargetRange(host *dom.Node, ran *jsRange) (rangeBoundary, rangeBoundary, bool) {
	if host == nil || ran == nil || ran.start.container == nil || ran.end.container == nil {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	if ran.start.container == ran.end.container && ran.start.container.Element() && ran.end.offset == ran.start.offset+1 {
		parent := ran.start.container
		child := childAt(parent, ran.start.offset)
		if isAtomicEditingElement(child) && !strings.EqualFold(child.Data, "br") && child.PrevSibling != nil && child.NextSibling != nil &&
			child.PrevSibling.Type == dom.NodeText && child.NextSibling.Type == dom.NodeText {
			previous, next := child.PrevSibling, child.NextSibling
			adjacent := &jsRange{
				start: rangeBoundary{container: previous, offset: len(characterDataCodeUnits(previous))},
				end:   rangeBoundary{container: next, offset: 0},
			}
			return normalizeEditingTargetRange(host, adjacent)
		}
	}
	if ran.start.container.Type != dom.NodeText || ran.end.container.Type != dom.NodeText {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	start, end := ran.start, ran.end
	if compareBoundaryPoints(start, end) > 0 {
		start, end = end, start
	}
	startBlock := nearestEditingBlock(host, start.container)
	endBlock := nearestEditingBlock(host, end.container)
	structural := startBlock != nil && endBlock != nil && startBlock != endBlock
	if !structural {
		root := commonAncestor(start.container, end.container)
		var findAtomic func(*dom.Node) bool
		findAtomic = func(node *dom.Node) bool {
			if node == nil {
				return false
			}
			if isAtomicEditingElement(node) && fullyContainedByRange(node, start, end) {
				return true
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if findAtomic(child) {
					return true
				}
			}
			return false
		}
		structural = findAtomic(root)
	}
	if !structural {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	startUnits := characterDataCodeUnits(start.container)
	if start.offset >= len(startUnits) {
		start.offset = len(startUnits)
		for start.offset > 0 && isHTMLSpaceCodeUnit(startUnits[start.offset-1]) {
			start.offset--
		}
	}
	endUnits := characterDataCodeUnits(end.container)
	if end.offset <= 0 {
		end.offset = 0
		for end.offset < len(endUnits) && isHTMLSpaceCodeUnit(endUnits[end.offset]) {
			end.offset++
		}
	}
	return start, end, true
}

func (r *Runtime) deletionTargetRange(host *dom.Node, ran *jsRange, inputType string) (rangeBoundary, rangeBoundary, bool) {
	if host == nil || ran == nil || ran.start.container == nil || compareBoundaryPoints(ran.start, ran.end) != 0 {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	backward := inputType == "deleteContentBackward" || inputType == "deleteWordBackward"
	forward := inputType == "deleteContentForward" || inputType == "deleteWordForward" || inputType == "deleteSoftLineForward"
	if !backward && !forward {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	if forward {
		if inputType == "deleteSoftLineForward" {
			return r.softLineForwardTargetRange(host, ran.start)
		}
		if start, end, ok := r.emptyPlaceholderBeforeNonEditableBlockTargetRange(host, ran.start); ok {
			return start, end, true
		}
	}
	if backward && ran.start.container.Type == dom.NodeText && ran.start.offset == 0 {
		item := ran.start.container.Parent
		for item != nil && item != host && (!item.Element() || !strings.EqualFold(item.Data, "li")) {
			item = item.Parent
		}
		if item != nil && item != host && item.Parent != nil && item.Parent.Element() &&
			(strings.EqualFold(item.Parent.Data, "ul") || strings.EqualFold(item.Parent.Data, "ol")) {
			hasBreak := false
			for child := item.FirstChild; child != nil; child = child.NextSibling {
				if child.Element() && strings.EqualFold(child.Data, "br") {
					hasBreak = true
					break
				}
			}
			previous := item.PrevSibling
			if hasBreak && previous != nil && previous.Element() && strings.EqualFold(previous.Data, "li") && editingHostFor(previous) == host &&
				(previous.LastChild == nil || !previous.LastChild.Element() || !strings.EqualFold(previous.LastChild.Data, "br")) {
				return rangeBoundary{container: previous, offset: nodeChildCount(previous)}, ran.start, true
			}
		}
	}
	if start, end, ok := emptyListItemTargetRange(host, ran.start); ok {
		return start, end, true
	}
	if start, end, ok := r.emptyEditingBlockTargetRange(host, ran.start); ok {
		return start, end, true
	}
	point := ran.start
	container := point.container
	if forward && container.Element() {
		if start, end, ok := r.forwardElementTargetRange(host, point); ok {
			return start, end, true
		}
	}
	if backward && container.Element() && point.offset > 0 {
		previous := childAt(container, point.offset-1)
		if previous != nil && isAtomicEditingElement(previous) && editingHostFor(previous) == host {
			index := childIndex(container, previous)
			return rangeBoundary{container: container, offset: index}, rangeBoundary{container: container, offset: index + 1}, true
		}
	}
	if container.Type == dom.NodeText {
		units := characterDataCodeUnits(container)
		offset := point.offset
		if offset < 0 {
			offset = 0
		}
		if offset > len(units) {
			offset = len(units)
		}
		point.offset = offset
		if backward && (offset == 0 || isLeadingHTMLSpaceRun(units, offset)) {
			var previous *dom.Node
			for current := container; current != nil && current != host && previous == nil; current = current.Parent {
				candidate := current.PrevSibling
				for candidate != nil && candidate.Type == dom.NodeText && strings.TrimSpace(candidate.DataContent) == "" {
					candidate = candidate.PrevSibling
				}
				if candidate != nil && isEditingBlockElement(candidate) {
					previous = candidate
				}
			}
			if previous != nil && editingHostFor(previous) == host &&
				(previous.LastChild == nil || !previous.LastChild.Element() || !strings.EqualFold(previous.LastChild.Data, "br")) {
				if previousText := lastEditableTextInSubtree(previous, host); previousText != nil {
					previousUnits := characterDataCodeUnits(previousText)
					start := len(previousUnits)
					previousWhiteSpace := strings.ToLower(strings.TrimSpace(r.computedValues(previous)["white-space"]))
					currentBlock := nearestEditingBlock(host, container)
					currentWhiteSpace := ""
					if currentBlock != nil {
						currentWhiteSpace = strings.ToLower(strings.TrimSpace(r.computedValues(currentBlock)["white-space"]))
					}
					preserveWhitespace := func(value string) bool {
						return value == "pre" || value == "pre-wrap" || value == "break-spaces"
					}
					if !preserveWhitespace(previousWhiteSpace) && !preserveWhitespace(currentWhiteSpace) && !strings.EqualFold(previous.Data, "pre") && (currentBlock == nil || !strings.EqualFold(currentBlock.Data, "pre")) {
						for start > 0 && isHTMLSpaceCodeUnit(previousUnits[start-1]) {
							start--
						}
					}
					end := offset
					if !preserveWhitespace(currentWhiteSpace) && (currentBlock == nil || !strings.EqualFold(currentBlock.Data, "pre")) {
						end = leadingHTMLSpaceEnd(units)
					}
					return rangeBoundary{container: previousText, offset: start}, rangeBoundary{container: container, offset: end}, true
				}
			}
		}
		if backward && (offset == 0 || isLeadingHTMLSpaceRun(units, offset)) {
			for block := nearestEditingBlock(host, container); block != nil; block = nearestEditingBlock(host, block.Parent) {
				if firstEditableTextInSubtree(block, host) != container {
					if block.Parent == nil || block.Parent == host {
						break
					}
					continue
				}
				previous := block.PrevSibling
				for previous != nil && previous.Type == dom.NodeText && strings.TrimSpace(previous.DataContent) == "" {
					previous = previous.PrevSibling
				}
				if previous != nil && !isEditingBlockElement(previous) && editingHostFor(previous) == host {
					if previousText := lastEditableTextInSubtree(previous, host); previousText != nil {
						previousUnits := characterDataCodeUnits(previousText)
						start := len(previousUnits)
						whiteSpace := strings.ToLower(strings.TrimSpace(r.computedValues(block)["white-space"]))
						if whiteSpace != "pre" && whiteSpace != "pre-wrap" && whiteSpace != "break-spaces" && !strings.EqualFold(block.Data, "pre") {
							for start > 0 && isHTMLSpaceCodeUnit(previousUnits[start-1]) {
								start--
							}
						}
						end := offset
						if end == 0 {
							end = leadingHTMLSpaceEnd(units)
						}
						return rangeBoundary{container: previousText, offset: start}, rangeBoundary{container: container, offset: end}, true
					}
				}
				if block.Parent == nil || block.Parent == host {
					break
				}
			}
		}
		if backward && container.Parent != nil && len(units) > 0 && isHTMLSpaceCodeUnit(units[0]) {
			if previous := container.PrevSibling; previous != nil && previous.Element() && strings.EqualFold(previous.Data, "br") {
				spaceEnd := leadingHTMLSpaceEnd(units)
				if offset <= spaceEnd {
					end := offset
					if end == 0 {
						end = spaceEnd
					}
					index := childIndex(container.Parent, previous)
					return rangeBoundary{container: container.Parent, offset: index}, rangeBoundary{container: container, offset: end}, true
				}
			}
		}
		if backward && isLeadingHTMLSpaceRun(units, offset) && container.Parent != nil {
			if previous := container.PrevSibling; previous != nil && previous.Element() && strings.EqualFold(previous.Data, "hr") {
				index := childIndex(container.Parent, previous)
				return rangeBoundary{container: container.Parent, offset: index}, point, true
			}
		}
		if backward && offset > 0 && isLeadingHTMLSpaceRun(units, offset) {
			block := nearestEditingBlock(host, container)
			if block != nil {
				previous := block.PrevSibling
				for previous != nil && previous.Type == dom.NodeText && strings.TrimSpace(previous.Data) == "" {
					previous = previous.PrevSibling
				}
				if previous != nil && isEditingBlockElement(previous) {
					if previous.LastChild != nil && previous.LastChild.Element() && strings.EqualFold(previous.LastChild.Data, "br") {
						index := childIndex(previous, previous.LastChild)
						return rangeBoundary{container: previous, offset: index}, rangeBoundary{container: container, offset: leadingHTMLSpaceEnd(units)}, true
					}
					if strings.EqualFold(previous.Data, "pre") || strings.EqualFold(block.Data, "pre") {
						if previousText := lastEditableTextInSubtree(previous, host); previousText != nil {
							return rangeBoundary{container: previousText, offset: len(characterDataCodeUnits(previousText))}, rangeBoundary{container: container, offset: leadingHTMLSpaceEnd(units)}, true
						}
					} else if previousText := lastEditableTextInSubtree(previous, host); previousText != nil {
						previousUnits := characterDataCodeUnits(previousText)
						start := len(previousUnits)
						for start > 0 && isHTMLSpaceCodeUnit(previousUnits[start-1]) {
							start--
						}
						return rangeBoundary{container: previousText, offset: start}, rangeBoundary{container: container, offset: leadingHTMLSpaceEnd(units)}, true
					}
				}
			}
		}
		if forward {
			if start, end, ok := r.forwardBlockWhitespaceTargetRange(host, container, point); ok {
				return start, end, true
			}
			if offset < len(units) && isHTMLSpaceCodeUnit(units[offset]) {
				block := nearestEditingBlock(host, container)
				whiteSpace := ""
				if block != nil {
					whiteSpace = strings.ToLower(strings.TrimSpace(r.computedValues(block)["white-space"]))
				}
				if whiteSpace == "pre-line" {
					end := offset
					for end < len(units) && isHTMLSpaceCodeUnit(units[end]) {
						end++
					}
					return point, rangeBoundary{container: container, offset: end}, true
				}
			}
		}
		if backward && offset > 0 {
			start := offset - 1
			if units[start] >= 0xDC00 && units[start] <= 0xDFFF && start > 0 && units[start-1] >= 0xD800 && units[start-1] <= 0xDBFF {
				start--
			}
			if isHTMLSpaceCodeUnit(units[offset-1]) {
				block := nearestEditingBlock(host, container)
				whiteSpace := ""
				if block != nil {
					whiteSpace = strings.ToLower(r.computedValues(block)["white-space"])
				}
				if whiteSpace == "pre-line" {
					crossedLineBreak := false
					for start > 0 && isHTMLSpaceCodeUnit(units[start-1]) {
						if units[start-1] == '\n' {
							if crossedLineBreak {
								break
							}
							crossedLineBreak = true
						}
						start--
					}
				} else {
					for start > 0 && isHTMLSpaceCodeUnit(units[start-1]) {
						start--
					}
				}
			}
			if inputType == "deleteWordBackward" {
				for start > 0 && isHTMLSpaceCodeUnit(units[start-1]) {
					start--
				}
				for start > 0 && !isHTMLSpaceCodeUnit(units[start-1]) {
					start--
				}
				if start == 0 {
					cursor := rangeBoundary{container: container, offset: 0}
					for previous, ok := previousEditableTextBoundary(host, cursor.container, cursor.offset); ok; previous, ok = previousEditableTextBoundary(host, cursor.container, cursor.offset) {
						if previous.container == nil || previous.container.Type != dom.NodeText {
							break
						}
						previousUnits := characterDataCodeUnits(previous.container)
						if previous.offset < len(previousUnits) && isHTMLSpaceCodeUnit(previousUnits[previous.offset]) {
							break
						}
						start = previous.offset
						container = previous.container
						cursor = rangeBoundary{container: container, offset: start}
					}
				}
			}
			if inputType != "deleteWordBackward" && offset == len(units) {
				for ancestor := container.Parent; ancestor != nil && ancestor != host; ancestor = ancestor.Parent {
					if isEditingBlockElement(ancestor) {
						break
					}
					if ancestor.Element() && lastEditableTextInSubtree(ancestor, host) == container && ancestor.Parent != nil {
						index := childIndex(ancestor.Parent, ancestor)
						return rangeBoundary{container: ancestor.Parent, offset: index}, rangeBoundary{container: ancestor.Parent, offset: index + 1}, true
					}
				}
			}
			return rangeBoundary{container: container, offset: start}, point, true
		}
		if forward && offset < len(units) {
			end := offset + 1
			if units[offset] >= 0xD800 && units[offset] <= 0xDBFF && end < len(units) && units[end] >= 0xDC00 && units[end] <= 0xDFFF {
				end++
			}
			if inputType == "deleteWordForward" {
				for end < len(units) && !isHTMLSpaceCodeUnit(units[end]) {
					end++
				}
				spaceStart := end
				for end < len(units) && isHTMLSpaceCodeUnit(units[end]) {
					end++
				}
				block := nearestEditingBlock(host, container)
				whiteSpace := ""
				if block != nil {
					whiteSpace = strings.ToLower(strings.TrimSpace(r.computedValues(block)["white-space"]))
				}
				preservesSpaces := whiteSpace == "pre" || whiteSpace == "pre-wrap" || whiteSpace == "break-spaces" || (block != nil && strings.EqualFold(block.Data, "pre"))
				if !preservesSpaces && end < len(units) && end-spaceStart > 1 {
					end--
				}
			}
			if offset == 0 {
				for ancestor := container.Parent; ancestor != nil && ancestor != host; ancestor = ancestor.Parent {
					if isEditingBlockElement(ancestor) {
						break
					}
					if ancestor.Element() && firstEditableTextInSubtree(ancestor, host) == container && ancestor.Parent != nil {
						index := childIndex(ancestor.Parent, ancestor)
						return rangeBoundary{container: ancestor.Parent, offset: index}, rangeBoundary{container: ancestor.Parent, offset: index + 1}, true
					}
				}
			}
			return point, rangeBoundary{container: container, offset: end}, true
		}
	}
	if backward {
		if container.Type == dom.NodeText && point.offset == 0 {
			units := characterDataCodeUnits(container)
			if parent := container.Parent; parent != nil {
				if previous := container.PrevSibling; previous != nil && previous.Element() && strings.EqualFold(previous.Data, "br") {
					index := childIndex(parent, previous)
					return rangeBoundary{container: parent, offset: index}, rangeBoundary{container: parent, offset: index + 1}, true
				}
				if previous := container.PrevSibling; previous != nil && previous.Element() && dom.ContentEditableState(previous) == "false" {
					return point, point, true
				}
				if previous := container.PrevSibling; previous != nil && previous.Element() && isAtomicEditingElement(previous) {
					if strings.EqualFold(previous.Data, "hr") && previous.PrevSibling != nil && previous.PrevSibling.Element() && strings.EqualFold(previous.PrevSibling.Data, "br") {
						index := childIndex(parent, previous.PrevSibling)
						return rangeBoundary{container: parent, offset: index}, rangeBoundary{container: parent, offset: index + 2}, true
					}
					if strings.EqualFold(previous.Data, "hr") && previous.PrevSibling != nil && previous.PrevSibling.Type == dom.NodeText {
						previousText := previous.PrevSibling
						units := characterDataCodeUnits(previousText)
						start := len(units)
						for start > 0 && isHTMLSpaceCodeUnit(units[start-1]) {
							start--
						}
						if start < len(units) {
							index := childIndex(parent, previous)
							return rangeBoundary{container: previousText, offset: start}, rangeBoundary{container: parent, offset: index + 1}, true
						}
					}
					index := childIndex(parent, previous)
					return rangeBoundary{container: parent, offset: index}, rangeBoundary{container: parent, offset: index + 1}, true
				} else if previous != nil && previous.Element() && !isEditingBlockElement(previous) {
					index := childIndex(parent, previous)
					return rangeBoundary{container: parent, offset: index}, point, true
				}
			}
			block := nearestEditingBlock(host, container)
			if previous := previousSiblingEditingBlock(host, block); previous != nil {
				hasLineBreak := false
				if block != nil && strings.EqualFold(block.Data, "li") {
					for child := block.FirstChild; child != nil; child = child.NextSibling {
						if child.Element() && strings.EqualFold(child.Data, "br") {
							hasLineBreak = true
							break
						}
					}
				}
				if hasLineBreak && block != nil && strings.EqualFold(block.Data, "li") && strings.EqualFold(previous.Data, "li") && previous.Parent == block.Parent &&
					(previous.LastChild == nil || !previous.LastChild.Element() || !strings.EqualFold(previous.LastChild.Data, "br")) {
					return rangeBoundary{container: previous, offset: nodeChildCount(previous)}, point, true
				}
				if previous.LastChild != nil && previous.LastChild.Element() && strings.EqualFold(previous.LastChild.Data, "br") {
					lastBreak := previous.LastChild
					firstTrailingBreak := lastBreak
					if block != nil && strings.EqualFold(block.Data, "li") && strings.EqualFold(previous.Data, "li") {
						for sibling := firstTrailingBreak.PrevSibling; sibling != nil && sibling.Element() && strings.EqualFold(sibling.Data, "br"); sibling = sibling.PrevSibling {
							firstTrailingBreak = sibling
						}
					}
					index := childIndex(previous, lastBreak)
					if firstTrailingBreak != lastBreak {
						index = childIndex(previous, firstTrailingBreak)
					}
					return rangeBoundary{container: previous, offset: index}, point, true
				}
				if previousText := lastEditableTextInSubtree(previous, host); previousText != nil {
					start := len(characterDataCodeUnits(previousText))
					end := 0
					if leadingHTMLSpaceEnd(units) > 0 && !strings.EqualFold(previous.Data, "pre") && !strings.EqualFold(block.Data, "pre") {
						previousUnits := characterDataCodeUnits(previousText)
						for start > 0 && isHTMLSpaceCodeUnit(previousUnits[start-1]) {
							start--
						}
						end = leadingHTMLSpaceEnd(units)
					}
					return rangeBoundary{container: previousText, offset: start}, rangeBoundary{container: container, offset: end}, true
				}
			}
			if previous, ok := previousEditableTextBoundary(host, container, point.offset); ok {
				return previous, point, true
			}
		}
		return point, point, true
	}
	if forward && container.Type == dom.NodeText && point.offset >= len(characterDataCodeUnits(container)) {
		if parent := container.Parent; parent != nil {
			if next := container.NextSibling; next != nil && next.Element() && strings.EqualFold(next.Data, "br") {
				index := childIndex(parent, next)
				if next.NextSibling == nil {
					if block := nearestEditingBlock(host, parent); block != nil {
						if following := nextSiblingEditingBlock(host, block); following != nil {
							if text := firstEditableTextInSubtree(following, host); text != nil {
								return point, rangeBoundary{container: text, offset: leadingTargetSpaceEnd(r, following, text)}, true
							}
						}
					}
					return point, point, true
				}
				if nextText := next.NextSibling; nextText != nil && nextText.Type == dom.NodeText {
					end := rangeBoundary{container: nextText, offset: leadingTargetSpaceEnd(r, nearestEditingBlock(host, nextText), nextText)}
					if end.offset > 0 {
						return rangeBoundary{container: parent, offset: index}, end, true
					}
					return rangeBoundary{container: parent, offset: index}, rangeBoundary{container: parent, offset: index + 1}, true
				}
				return rangeBoundary{container: parent, offset: index}, rangeBoundary{container: parent, offset: index + 1}, true
			}
			if next := container.NextSibling; next != nil && isAtomicEditingElement(next) && editingHostFor(next) == host {
				index := childIndex(parent, next)
				return rangeBoundary{container: parent, offset: index}, rangeBoundary{container: parent, offset: index + 1}, true
			}
			if next := container.NextSibling; next != nil && next.Element() && dom.ContentEditableState(next) == "false" {
				return point, point, true
			}
			if parent.Element() && strings.EqualFold(parent.Data, "li") && parent.Parent != nil && parent.Parent.Element() &&
				(strings.EqualFold(parent.Parent.Data, "ul") || strings.EqualFold(parent.Parent.Data, "ol")) {
				trailingBreaks := true
				hasBreak := false
				for sibling := container.NextSibling; sibling != nil; sibling = sibling.NextSibling {
					if sibling.Type == dom.NodeText && strings.TrimSpace(sibling.DataContent) == "" {
						continue
					}
					if sibling.Element() && strings.EqualFold(sibling.Data, "br") {
						hasBreak = true
						continue
					}
					trailingBreaks = false
					break
				}
				if hasBreak && trailingBreaks {
					nextItem := parent.NextSibling
					for nextItem != nil && nextItem.Type == dom.NodeText && strings.TrimSpace(nextItem.DataContent) == "" {
						nextItem = nextItem.NextSibling
					}
					if nextItem != nil && nextItem.Element() && strings.EqualFold(nextItem.Data, "li") && dom.ContentEditableState(nextItem) != "false" {
						if nextText := firstEditableTextInSubtree(nextItem, host); nextText != nil {
							return point, rangeBoundary{container: nextText, offset: 0}, true
						}
					}
				}
			}
			if next := container.NextSibling; next != nil && next.Element() && !isEditingBlockElement(next) {
				index := childIndex(parent, next)
				return point, rangeBoundary{container: parent, offset: index + 1}, true
			}
		}
		block := editingBlockForBoundary(host, container)
		if next := nextSiblingEditingBlock(host, block); next != nil {
			if nextText := firstEditableTextInSubtree(next, host); nextText != nil {
				return point, rangeBoundary{container: nextText, offset: 0}, true
			}
		}
		if next, ok := nextEditableTextBoundary(host, container, point.offset); ok {
			if next.container != nil && next.container.Type == dom.NodeText && editingBlockForBoundary(host, next.container) != block {
				nextBlock := editingBlockForBoundary(host, next.container)
				return point, rangeBoundary{container: next.container, offset: leadingTargetSpaceEnd(r, nextBlock, next.container)}, true
			}
			return point, next, true
		}
	}
	return point, point, true
}
