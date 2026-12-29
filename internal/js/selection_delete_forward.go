package js

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) softLineForwardTargetRange(host *dom.Node, point rangeBoundary) (rangeBoundary, rangeBoundary, bool) {
	if r == nil || host == nil || point.container == nil || !isAncestorNode(host, point.container) {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	block := editingBlockForBoundary(host, point.container)
	if block == nil {
		block = host
	}
	var breakBoundary rangeBoundary
	foundBreak := false
	var findBreak func(*dom.Node)
	findBreak = func(node *dom.Node) {
		if node == nil || foundBreak {
			return
		}
		if node != block && node.Element() && dom.ContentEditableState(node) == "false" {
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && strings.EqualFold(child.Data, "br") {
				before := rangeBoundary{container: node, offset: childIndex(node, child)}
				if compareBoundaryPoints(point, before) < 0 {
					breakBoundary, foundBreak = before, true
					return
				}
				continue
			}
			findBreak(child)
			if foundBreak {
				return
			}
		}
	}
	findBreak(block)
	if foundBreak {
		if compareBoundaryPoints(point, breakBoundary) < 0 {
			return point, breakBoundary, true
		}
		return point, point, true
	}
	text := lastEditableTextInSubtree(block, host)
	if text == nil {
		return point, point, true
	}
	end := rangeBoundary{container: text, offset: len(characterDataCodeUnits(text))}
	if compareBoundaryPoints(point, end) >= 0 {
		return point, point, true
	}
	return point, end, true
}

func (r *Runtime) emptyPlaceholderBeforeNonEditableBlockTargetRange(host *dom.Node, point rangeBoundary) (rangeBoundary, rangeBoundary, bool) {
	block := point.container
	if host == nil || block == nil || !block.Element() || point.offset != 0 || editingHostFor(block) != host || !isEditingBlockElement(block) {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	previous := block.PrevSibling
	for previous != nil && previous.Type == dom.NodeText && strings.TrimSpace(previous.DataContent) == "" {
		previous = previous.PrevSibling
	}
	if previous == nil || !previous.Element() || dom.ContentEditableState(previous) != "false" {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	empty := previous.PrevSibling
	for empty != nil && empty.Type == dom.NodeText && strings.TrimSpace(empty.DataContent) == "" {
		empty = empty.PrevSibling
	}
	if empty == nil || empty.Parent != block.Parent {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	return r.emptyEditingBlockTargetRange(host, rangeBoundary{container: empty, offset: 0})
}

func trimHorizontalRuleBoundaryWhitespace(r *Runtime, parent *dom.Node, offset int) {
	if r == nil || parent == nil || !parent.Element() {
		return
	}
	if previous := childAt(parent, offset-1); previous != nil && previous.Type == dom.NodeText {
		units := characterDataCodeUnits(previous)
		cut := len(units)
		for cut > 0 && isHTMLSpaceCodeUnit(units[cut-1]) {
			cut--
		}
		if cut < len(units) {
			r.replaceCharacterData(previous, cut, len(units)-cut, "")
		}
	}
	if next := childAt(parent, offset); next != nil && next.Type == dom.NodeText {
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

func selectedHorizontalRulePosition(root *dom.Node, start, end rangeBoundary) (*dom.Node, int) {
	if root == nil || compareBoundaryPoints(start, end) >= 0 {
		return nil, 0
	}
	var parent *dom.Node
	offset := 0
	var visit func(*dom.Node)
	visit = func(node *dom.Node) {
		if node == nil || parent != nil {
			return
		}
		if node.Element() && strings.EqualFold(node.Data, "hr") && node.Parent != nil && fullyContainedByRange(node, start, end) {
			parent = node.Parent
			offset = childIndex(node.Parent, node)
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
			if parent != nil {
				return
			}
		}
	}
	visit(root)
	return parent, offset
}

func (r *Runtime) forwardBlockWhitespaceTargetRange(host, container *dom.Node, point rangeBoundary) (rangeBoundary, rangeBoundary, bool) {
	if r == nil || host == nil || container == nil || container.Type != dom.NodeText || point.container != container {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	block := editingBlockForBoundary(host, container)
	units := characterDataCodeUnits(container)
	if point.offset < 0 || point.offset > len(units) {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	for i := point.offset; i < len(units); i++ {
		if !isHTMLSpaceCodeUnit(units[i]) {
			return rangeBoundary{}, rangeBoundary{}, false
		}
	}
	for current := container; current != nil && current != host; current = current.Parent {
		parent := current.Parent
		if parent == nil {
			break
		}
		first := current.NextSibling
		for first != nil && first.Type == dom.NodeText && strings.TrimSpace(first.DataContent) == "" {
			first = first.NextSibling
		}
		if first == nil {
			continue
		}
		last := first
		if first.Element() && strings.EqualFold(first.Data, "br") {
			for last.NextSibling != nil && last.NextSibling.Element() && strings.EqualFold(last.NextSibling.Data, "br") {
				last = last.NextSibling
			}
		}
		if last.NextSibling != nil && last.NextSibling.Element() && strings.EqualFold(last.NextSibling.Data, "hr") {
			last = last.NextSibling
		} else if first.Element() && strings.EqualFold(first.Data, "hr") {
			last = first
		} else {
			break
		}
		return rangeBoundary{container: parent, offset: childIndex(parent, first)},
			rangeBoundary{container: parent, offset: childIndex(parent, last) + 1}, true
	}
	nextBoundary, ok := nextEditableTextBoundary(host, container, len(units))
	if !ok || nextBoundary.container == nil || nextBoundary.container.Type != dom.NodeText {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	nextText := nextBoundary.container
	nextBlock := editingBlockForBoundary(host, nextText)
	if nextBlock == block || editingHostFor(nextText) != host {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	startOffset := point.offset
	currentWhiteSpace := strings.ToLower(strings.TrimSpace(r.computedValues(block)["white-space"]))
	preservesSpaces := func(value string) bool {
		return value == "pre" || value == "pre-wrap" || value == "break-spaces"
	}
	if !preservesSpaces(currentWhiteSpace) && !strings.EqualFold(block.Data, "pre") {
		for startOffset > 0 && isHTMLSpaceCodeUnit(units[startOffset-1]) {
			startOffset--
		}
	}
	endOffset := 0
	nextWhiteSpace := strings.ToLower(strings.TrimSpace(r.computedValues(nextBlock)["white-space"]))
	if !preservesSpaces(nextWhiteSpace) && !strings.EqualFold(nextBlock.Data, "pre") {
		endOffset = leadingHTMLSpaceEnd(characterDataCodeUnits(nextText))
	}
	startBoundary := rangeBoundary{container: container, offset: startOffset}
	if startOffset == len(units) && !strings.EqualFold(block.Data, "li") &&
		!(strings.EqualFold(block.Data, "p") && strings.EqualFold(nextBlock.Data, "p")) {
		if next := container.NextSibling; next != nil && next.Element() && strings.EqualFold(next.Data, "br") {
			startBoundary = rangeBoundary{container: container.Parent, offset: childIndex(container.Parent, next)}
		}
	}
	return startBoundary, rangeBoundary{container: nextText, offset: endOffset}, true
}

func (r *Runtime) forwardElementTargetRange(host *dom.Node, point rangeBoundary) (rangeBoundary, rangeBoundary, bool) {
	container := point.container
	if host == nil || container == nil || !container.Element() || !isAncestorNode(host, container) ||
		point.offset < 0 || point.offset > nodeChildCount(container) {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	child := childAt(container, point.offset)
	if child == nil {
		if isInsideTableCellOrCaption(container, host) {
			return point, point, true
		}
		block := nearestEditingBlock(host, container)
		if block == nil {
			block = host
		}
		if next := nextSiblingEditingBlock(host, block); next != nil {
			if strings.EqualFold(next.Data, "table") || hasNonEditableLeadingChild(next) {
				return point, point, true
			}
			if text := firstEditableTextInSubtree(next, host); text != nil {
				start := point
				if container != block && container.TextContent() == "" {
					empty := container
					for empty.Parent != nil && empty.Parent != block && empty.Parent.Element() && empty.Parent.TextContent() == "" {
						empty = empty.Parent
					}
					if empty.Parent == block {
						start = rangeBoundary{container: block, offset: childIndex(block, empty)}
					}
				}
				return start, rangeBoundary{container: text, offset: leadingTargetSpaceEnd(r, next, text)}, true
			}
		}
		return rangeBoundary{}, rangeBoundary{}, false
	}
	if !child.Element() || editingHostFor(child) != host {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	if strings.EqualFold(child.Data, "br") && child.NextSibling == nil && isInsideTableCellOrCaption(container, host) {
		return point, point, true
	}
	if !strings.EqualFold(child.Data, "br") {
		if isAtomicEditingElement(child) {
			return rangeBoundary{container: container, offset: point.offset}, rangeBoundary{container: container, offset: point.offset + 1}, true
		}
		return rangeBoundary{}, rangeBoundary{}, false
	}
	endIndex := point.offset + 1
	for next := child.NextSibling; next != nil && next.Element() && strings.EqualFold(next.Data, "br"); next = next.NextSibling {
		endIndex++
	}
	if next := child.NextSibling; next != nil && next.Element() && strings.EqualFold(next.Data, "hr") {
		endIndex++
	}
	if child.NextSibling != nil {
		if nextText := firstEditableTextInSubtree(child.NextSibling, host); nextText != nil {
			leading := leadingTargetSpaceEnd(r, nearestEditingBlock(host, nextText), nextText)
			if leading > 0 {
				return rangeBoundary{container: container, offset: point.offset}, rangeBoundary{container: nextText, offset: leading}, true
			}
			if editingBlockForBoundary(host, nextText) != editingBlockForBoundary(host, container) {
				return rangeBoundary{container: container, offset: point.offset}, rangeBoundary{container: nextText, offset: 0}, true
			}
			return rangeBoundary{container: container, offset: point.offset}, rangeBoundary{container: container, offset: endIndex}, true
		}
	}
	if child.NextSibling == nil {
		for current := container; current != nil && current != host; current = current.Parent {
			next := current.NextSibling
			for next != nil && next.Type == dom.NodeText && strings.TrimSpace(next.DataContent) == "" {
				next = next.NextSibling
			}
			if next == nil {
				continue
			}
			if next.Element() && (strings.EqualFold(next.Data, "table") || dom.ContentEditableState(next) == "false" || hasNonEditableLeadingChild(next)) {
				if hasNonEditableLeadingChild(next) && dom.ContentEditableState(next) != "false" {
					return point, rangeBoundary{container: next, offset: 0}, true
				}
				return point, point, true
			}
			if text := firstEditableTextInSubtree(next, host); text != nil {
				return rangeBoundary{container: container, offset: point.offset}, rangeBoundary{container: text, offset: leadingTargetSpaceEnd(r, nearestEditingBlock(host, text), text)}, true
			}
			return point, point, true
		}
	}
	block := nearestEditingBlock(host, container)
	if next := nextSiblingEditingBlock(host, block); next != nil {
		if hasNonEditableLeadingChild(next) {
			return rangeBoundary{container: container, offset: point.offset}, rangeBoundary{container: next, offset: 0}, true
		}
		if strings.EqualFold(next.Data, "table") {
			return point, point, true
		}
		if text := firstEditableTextInSubtree(next, host); text != nil {
			return rangeBoundary{container: container, offset: point.offset}, rangeBoundary{container: text, offset: leadingTargetSpaceEnd(r, next, text)}, true
		}
	}
	if endIndex == nodeChildCount(container) {
		return point, point, true
	}
	return rangeBoundary{container: container, offset: point.offset}, rangeBoundary{container: container, offset: endIndex}, true
}

func isInsideTableCellOrCaption(node, host *dom.Node) bool {
	for current := node; current != nil && current != host; current = current.Parent {
		if current.Element() {
			switch strings.ToLower(current.Data) {
			case "td", "th", "caption":
				return true
			}
		}
	}
	return false
}

func leadingTargetSpaceEnd(r *Runtime, block, text *dom.Node) int {
	if r == nil || text == nil || text.Type != dom.NodeText {
		return 0
	}
	whiteSpace := ""
	if block != nil {
		whiteSpace = strings.ToLower(strings.TrimSpace(r.computedValues(block)["white-space"]))
	}
	if whiteSpace == "pre" || whiteSpace == "pre-wrap" || whiteSpace == "break-spaces" || (block != nil && strings.EqualFold(block.Data, "pre")) {
		return 0
	}
	return leadingHTMLSpaceEnd(characterDataCodeUnits(text))
}

func editingBlockForBoundary(host, node *dom.Node) *dom.Node {
	if block := nearestEditingBlock(host, node); block != nil {
		return block
	}
	return host
}

func hasNonEditableLeadingChild(node *dom.Node) bool {
	if node == nil {
		return false
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == dom.NodeText && strings.TrimSpace(child.DataContent) == "" {
			continue
		}
		return child.Element() && dom.ContentEditableState(child) == "false"
	}
	return false
}

func emptyListItemTargetRange(host *dom.Node, point rangeBoundary) (rangeBoundary, rangeBoundary, bool) {
	if host == nil || point.container == nil {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	item := point.container
	for item != nil && item != host && (!item.Element() || !strings.EqualFold(item.Data, "li")) {
		item = item.Parent
	}
	if item == nil || item == host || editingHostFor(item) != host {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	if point.container != item && !isAncestorNode(item, point.container) {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	if point.container == item && point.offset != 0 {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	hasPlaceholder := false
	for child := item.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == dom.NodeText && strings.TrimSpace(child.DataContent) == "" {
			continue
		}
		if child.Element() && strings.EqualFold(child.Data, "br") {
			hasPlaceholder = true
			continue
		}
		return rangeBoundary{}, rangeBoundary{}, false
	}
	if !hasPlaceholder || item.Parent == nil || !item.Parent.Element() ||
		(!strings.EqualFold(item.Parent.Data, "ul") && !strings.EqualFold(item.Parent.Data, "ol")) {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	list := item.Parent
	owner := list.Parent
	if owner == nil || !isAncestorNode(host, owner) {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	index := childIndex(owner, list)
	return rangeBoundary{container: owner, offset: index}, rangeBoundary{container: owner, offset: index + 1}, true
}

func (r *Runtime) emptyEditingBlockTargetRange(host *dom.Node, point rangeBoundary) (rangeBoundary, rangeBoundary, bool) {
	block := point.container
	if host == nil || block == nil || point.offset != 0 {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	for block != nil && block != host && (!block.Element() || !isEditingBlockElement(block)) {
		block = block.Parent
	}
	if block == nil || block == host || editingHostFor(block) != host || block.Parent == nil {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	hasPlaceholder := false
	var inspect func(*dom.Node) bool
	inspect = func(node *dom.Node) bool {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == dom.NodeText {
				if strings.TrimSpace(child.DataContent) != "" {
					return false
				}
				continue
			}
			if !child.Element() {
				continue
			}
			if strings.EqualFold(child.Data, "br") {
				hasPlaceholder = true
				continue
			}
			if dom.ContentEditableState(child) == "false" {
				return false
			}
			if !inspect(child) {
				return false
			}
		}
		return true
	}
	if !inspect(block) || !hasPlaceholder {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	previous := block.PrevSibling
	for previous != nil && previous.Type == dom.NodeText && strings.TrimSpace(previous.DataContent) == "" {
		previous = previous.PrevSibling
	}
	if previous == nil {
		next := block.NextSibling
		for next != nil && next.Type == dom.NodeText && strings.TrimSpace(next.DataContent) == "" {
			next = next.NextSibling
		}
		if next != nil && next.Element() && dom.ContentEditableState(next) == "false" {
			after := next.NextSibling
			for after != nil && after.Type == dom.NodeText && strings.TrimSpace(after.DataContent) == "" {
				after = after.NextSibling
			}
			if after != nil && isEditingBlockElement(after) && dom.ContentEditableState(after) != "false" {
				return point, rangeBoundary{container: block.Parent, offset: childIndex(block.Parent, block) + 1}, true
			}
		}
	}
	if previous == nil || !isEditingBlockElement(previous) ||
		strings.EqualFold(previous.Data, "table") || strings.EqualFold(previous.Data, "ul") ||
		strings.EqualFold(previous.Data, "ol") || strings.EqualFold(previous.Data, "dl") {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	start := rangeBoundary{}
	if dom.ContentEditableState(previous) == "false" {
		start = rangeBoundary{container: previous.Parent, offset: childIndex(previous.Parent, previous) + 1}
	} else if editingHostFor(previous) != host {
		return rangeBoundary{}, rangeBoundary{}, false
	} else if previous.LastChild != nil && previous.LastChild.Element() && dom.ContentEditableState(previous.LastChild) == "false" {
		start = rangeBoundary{container: previous, offset: childIndex(previous, previous.LastChild) + 1}
	} else if previous.LastChild != nil && previous.LastChild.Element() && strings.EqualFold(previous.LastChild.Data, "br") {
		start = rangeBoundary{container: previous, offset: childIndex(previous, previous.LastChild)}
	} else if text := lastEditableTextInSubtree(previous, host); text != nil {
		offset := len(characterDataCodeUnits(text))
		start = rangeBoundary{container: text, offset: offset}
	} else {
		return rangeBoundary{}, rangeBoundary{}, false
	}
	return start, rangeBoundary{container: block, offset: nodeChildCount(block)}, true
}

func firstEditableTextInSubtree(node, host *dom.Node) *dom.Node {
	if node == nil {
		return nil
	}
	if node.Type == dom.NodeText {
		return node
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Element() && child != host && child.HasAttribute("contenteditable") && dom.IsContentEditable(child) {
			continue
		}
		if text := firstEditableTextInSubtree(child, host); text != nil {
			return text
		}
	}
	return nil
}

func nextEditableTextBoundary(host, container *dom.Node, offset int) (rangeBoundary, bool) {
	if host == nil || container == nil || !isAncestorNode(host, container) {
		return rangeBoundary{}, false
	}
	if container.Type == dom.NodeText {
		units := characterDataCodeUnits(container)
		if offset < 0 {
			offset = 0
		}
		if offset < len(units) {
			end := offset + 1
			if units[offset] >= 0xD800 && units[offset] <= 0xDBFF && end < len(units) && units[end] >= 0xDC00 && units[end] <= 0xDFFF {
				end++
			}
			return rangeBoundary{container: container, offset: end}, true
		}
	}
	if container.Element() {
		child := childAt(container, offset)
		if child != nil {
			if text := firstEditableTextInSubtree(child, host); text != nil {
				return rangeBoundary{container: text, offset: nextCharacterBoundary(text, 0)}, true
			}
		}
	}
	for node := container; node != nil && node != host; {
		if sibling := node.NextSibling; sibling != nil {
			node = sibling
			if text := firstEditableTextInSubtree(node, host); text != nil {
				return rangeBoundary{container: text, offset: nextCharacterBoundary(text, 0)}, true
			}
			continue
		}
		node = node.Parent
	}
	return rangeBoundary{}, false
}

func nearestEditingBlock(host, node *dom.Node) *dom.Node {
	for current := node; current != nil && current != host; current = current.Parent {
		if isEditingBlockElement(current) {
			return current
		}
	}
	return nil
}

func boundaryAtEditingBlockStart(host, block *dom.Node, boundary rangeBoundary) bool {
	if host == nil || block == nil || editingHostFor(block) != host {
		return false
	}
	if boundary.container == block {
		return boundary.offset == 0
	}
	firstText := firstEditableTextInSubtree(block, host)
	return firstText != nil && boundary.container == firstText && boundary.offset == 0
}

func boundaryAtEditingBlockEnd(host, block *dom.Node, boundary rangeBoundary) bool {
	if host == nil || block == nil || editingHostFor(block) != host {
		return false
	}
	if boundary.container == block {
		return boundary.offset >= nodeChildCount(block)
	}
	lastText := lastEditableTextInSubtree(block, host)
	return lastText != nil && boundary.container == lastText && boundary.offset >= len(characterDataCodeUnits(lastText))
}

func previousSiblingEditingBlock(host, block *dom.Node) *dom.Node {
	for current := block; current != nil && current != host; current = current.Parent {
		previous := current.PrevSibling
		for previous != nil && previous.Type == dom.NodeText && strings.TrimSpace(previous.Data) == "" {
			previous = previous.PrevSibling
		}
		if previous != nil && isEditingBlockElement(previous) {
			return previous
		}
	}
	return nil
}

func nextSiblingEditingBlock(host, block *dom.Node) *dom.Node {
	for current := block; current != nil && current != host; current = current.Parent {
		next := current.NextSibling
		for next != nil && next.Type == dom.NodeText && strings.TrimSpace(next.Data) == "" {
			next = next.NextSibling
		}
		if next != nil && isEditingBlockElement(next) {
			return next
		}
	}
	return nil
}

func isEditingBlockElement(node *dom.Node) bool {
	if node == nil || !node.Element() {
		return false
	}
	switch strings.ToLower(node.Data) {
	case "address", "article", "aside", "blockquote", "dd", "div", "dl", "dt", "fieldset", "figcaption", "figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "li", "main", "nav", "ol", "p", "pre", "section", "table", "ul":
		return true
	default:
		return false
	}
}

func mergeAdjacentEditingBlocks(r *Runtime, start, end, host *dom.Node) bool {
	return mergeAdjacentEditingBlocksWithTrailingBreak(r, start, end, host, false)
}
