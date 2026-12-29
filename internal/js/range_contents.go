package js

import (
	"sort"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) jsRangeDeleteContents(ran *jsRange) goja.Value {
	if ran.start.container == ran.end.container && ran.start.offset == ran.end.offset {
		return goja.Undefined()
	}
	start, end := ran.start, ran.end
	if compareBoundaryPoints(start, end) > 0 {
		start, end = end, start
	}
	root := commonAncestor(start.container, end.container)
	if root == nil {
		return goja.Undefined()
	}
	if isRangeCharacterData(root) {
		units := characterDataCodeUnits(root)
		from, to := start.offset, end.offset
		if from < 0 {
			from = 0
		}
		if from > len(units) {
			from = len(units)
		}
		if to < from {
			to = from
		}
		if to > len(units) {
			to = len(units)
		}
		r.replaceCharacterData(root, from, to-from, "")
		collapse := rangeBoundary{container: root, offset: from}
		ran.start, ran.end = collapse, collapse
		return goja.Undefined()
	}
	collapse := rangeContentsCollapsePoint(start, end)
	ran.start, ran.end = collapse, collapse
	var fullyContained []*dom.Node
	type partialCharacterData struct {
		node     *dom.Node
		from, to int
	}
	var textNodes []partialCharacterData
	var collect func(*dom.Node)
	collect = func(node *dom.Node) {
		if node == nil {
			return
		}
		if fullyContainedByRange(node, start, end) {
			fullyContained = append(fullyContained, node)
			return
		}
		if isRangeCharacterData(node) {
			units := characterDataCodeUnits(node)
			textStart := rangeBoundary{container: node, offset: 0}
			textEnd := rangeBoundary{container: node, offset: len(units)}
			if compareBoundaryPoints(textEnd, start) > 0 && compareBoundaryPoints(textStart, end) < 0 {
				from, to := 0, len(units)
				if node == start.container {
					from = start.offset
				}
				if node == end.container {
					to = end.offset
				}
				if from < 0 {
					from = 0
				}
				if from > len(units) {
					from = len(units)
				}
				if to < from {
					to = from
				}
				if to > len(units) {
					to = len(units)
				}
				if from < to {
					textNodes = append(textNodes, partialCharacterData{node: node, from: from, to: to})
				}
			}
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			collect(child)
		}
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		collect(child)
	}
	for _, node := range fullyContained {
		if node.Parent != nil {
			r.rangeRemoveNode(node)
		}
	}
	for _, partial := range textNodes {
		r.replaceCharacterData(partial.node, partial.from, partial.to-partial.from, "")
		if partial.node == start.container {
			collapse = rangeBoundary{container: partial.node, offset: partial.from}
		}
	}
	r.notifyMutation()
	return goja.Undefined()
}

func rangeContentsCollapsePoint(start, end rangeBoundary) rangeBoundary {
	if isAncestorNode(start.container, end.container) {
		return start
	}
	reference := start.container
	for reference != nil && reference.Parent != nil && !isAncestorNode(reference.Parent, end.container) {
		reference = reference.Parent
	}
	if reference == nil || reference.Parent == nil {
		return start
	}
	parent := reference.Parent
	return rangeBoundary{container: parent, offset: childIndex(parent, reference) + 1}
}

func fullyContainedByRange(node *dom.Node, start, end rangeBoundary) bool {
	if node == nil || node.Parent == nil {
		return false
	}
	index := childIndex(node.Parent, node)
	before := rangeBoundary{container: node.Parent, offset: index}
	after := rangeBoundary{container: node.Parent, offset: index + 1}
	return compareBoundaryPoints(start, before) <= 0 && compareBoundaryPoints(after, end) <= 0
}

type selectedCellPlaceholder struct {
	row   *dom.Node
	index int
	tag   string
}

func selectedTableCellPlaceholders(root *dom.Node, start, end rangeBoundary) []selectedCellPlaceholder {
	if root == nil || compareBoundaryPoints(start, end) >= 0 {
		return nil
	}
	var cells []selectedCellPlaceholder
	var visit func(*dom.Node)
	visit = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Element() && (strings.EqualFold(node.Data, "td") || strings.EqualFold(node.Data, "th")) &&
			node.Parent != nil && strings.EqualFold(node.Parent.Data, "tr") && fullyContainedByRange(node, start, end) {
			cells = append(cells, selectedCellPlaceholder{row: node.Parent, index: childIndex(node.Parent, node), tag: strings.ToLower(node.Data)})
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
	return cells
}

func restoreSelectedTableCellPlaceholders(r *Runtime, cells []selectedCellPlaceholder) {
	if r == nil || len(cells) == 0 {
		return
	}
	sort.SliceStable(cells, func(i, j int) bool {
		return cells[i].index > cells[j].index
	})
	for _, selected := range cells {
		row := selected.row
		if row == nil || !row.IsConnected() || row.Doc == nil {
			continue
		}
		cell := row.Doc.NewElement(selected.tag)
		cell.AppendChild(row.Doc.NewElement("br"))
		index := selected.index
		if count := nodeChildCount(row); index > count {
			index = count
		}
		row.InsertNode(cell, childAt(row, index))
		r.notifyMutation()
	}
}

func (r *Runtime) jsRangeExtractContents(ran *jsRange) goja.Value {
	frag, _, changed := r.rangeContents(ran, true, r.domDoc)
	if changed {
		r.notifyMutation()
	}
	return r.wrapNode(frag)
}

func (r *Runtime) jsRangeCloneContents(ran *jsRange) goja.Value {
	frag, _, _ := r.rangeContents(ran, false, r.domDoc)
	return r.wrapNode(frag)
}

func (r *Runtime) rangeContents(ran *jsRange, extract bool, fallbackDoc *dom.Document) (*dom.Node, rangeBoundary, bool) {
	doc := fallbackDoc
	if ran != nil && ran.start.container != nil && ran.start.container.Doc != nil {
		doc = ran.start.container.Doc
	}
	if doc == nil {
		return nil, rangeBoundary{}, false
	}
	fragment := doc.NewDocumentFragment()
	if ran == nil || ran.start.container == nil || ran.end.container == nil {
		return fragment, rangeBoundary{}, false
	}
	start, end := ran.start, ran.end
	if compareBoundaryPoints(start, end) > 0 {
		start, end = end, start
	}
	if compareBoundaryPoints(start, end) == 0 {
		return fragment, start, false
	}
	root := commonAncestor(start.container, end.container)
	if root == nil {
		return fragment, start, false
	}
	collapsed := start
	changed := false
	if isRangeCharacterData(root) {
		part, modified, collapse := r.rangeContentsNode(root, start, end, extract, nil, nil)
		if part != nil {
			fragment.AppendChild(part)
		}
		changed = modified
		if collapse.container != nil {
			collapsed = collapse
		}
		return fragment, collapsed, changed
	}
	if extract {
		collapsed = rangeContentsCollapsePoint(start, end)
		ran.start, ran.end = collapsed, collapsed
	}
	contained, intersects := rangeContentsSelection(root, start, end)
	for child := root.FirstChild; child != nil; {
		next := child.NextSibling
		part, modified, collapse := r.rangeContentsNode(child, start, end, extract, contained, intersects)
		if part != nil {
			fragment.AppendChild(part)
		}
		changed = changed || modified
		if collapse.container != nil {
			collapsed = collapse
		}
		child = next
	}
	return fragment, collapsed, changed
}

func rangeContentsSelection(root *dom.Node, start, end rangeBoundary) (map[*dom.Node]bool, map[*dom.Node]bool) {
	contained := make(map[*dom.Node]bool)
	intersects := make(map[*dom.Node]bool)
	var visit func(*dom.Node)
	visit = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node != root && node.Parent != nil {
			index := childIndex(node.Parent, node)
			before := rangeBoundary{container: node.Parent, offset: index}
			after := rangeBoundary{container: node.Parent, offset: index + 1}
			contained[node] = compareBoundaryPoints(start, before) <= 0 && compareBoundaryPoints(after, end) <= 0
			intersects[node] = compareBoundaryPoints(after, start) > 0 && compareBoundaryPoints(before, end) < 0
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
	for _, boundary := range []rangeBoundary{start, end} {
		if !isRangeCharacterData(boundary.container) {
			continue
		}
		for node := boundary.container; node != nil && node != root; node = node.Parent {
			intersects[node] = true
		}
	}
	return contained, intersects
}

func (r *Runtime) rangeContentsNode(node *dom.Node, start, end rangeBoundary, extract bool, contained, intersects map[*dom.Node]bool) (*dom.Node, bool, rangeBoundary) {
	if node == nil {
		return nil, false, rangeBoundary{}
	}
	if node.Parent != nil {
		if intersects != nil && !intersects[node] {
			return nil, false, rangeBoundary{}
		}
		fullyContained := fullyContainedByRange(node, start, end)
		if contained != nil {
			fullyContained = contained[node]
		}
		if fullyContained {
			if node.Type == dom.NodeDoctype {
				panic(r.domError("HierarchyRequestError", "A DocumentType node cannot be cloned into a DocumentFragment"))
			}
			if extract {
				r.rangeRemoveNode(node)
				return node, true, rangeBoundary{}
			}
			cloneValue := r.jsCloneNode(goja.FunctionCall{
				This:      r.wrapNode(node),
				Arguments: []goja.Value{r.vm.ToValue(true)},
			})
			return r.getNode(cloneValue), false, rangeBoundary{}
		}
	} else if !isRangeCharacterData(node) {
		return nil, false, rangeBoundary{}
	}
	if isRangeCharacterData(node) {
		units := characterDataCodeUnits(node)
		from, to := 0, len(units)
		if node == start.container {
			from = start.offset
		}
		if node == end.container {
			to = end.offset
		}
		if from < 0 {
			from = 0
		}
		if from > len(units) {
			from = len(units)
		}
		if to < from {
			to = from
		}
		if to > len(units) {
			to = len(units)
		}
		part := node.CloneNode(false)
		setCharacterDataCodeUnits(part, units[from:to])
		var collapse rangeBoundary
		changed := extract && from < to
		if extract && changed {
			r.replaceCharacterData(node, from, to-from, "")
			if node == start.container {
				collapse = rangeBoundary{container: node, offset: from}
			}
		}
		if !changed && from == to && node != start.container && node != end.container {
			return nil, false, rangeBoundary{}
		}
		return part, changed, collapse
	}
	var partial *dom.Node
	if node.Type == dom.NodeElement {
		value := r.jsCloneNode(goja.FunctionCall{
			This:      r.wrapNode(node),
			Arguments: []goja.Value{r.vm.ToValue(false)},
		})
		partial = r.getNode(value)
	} else {
		partial = node.CloneNode(false)
	}
	changed := false
	var collapse rangeBoundary
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		part, modified, point := r.rangeContentsNode(child, start, end, extract, contained, intersects)
		if part != nil {
			partial.AppendChild(part)
		}
		changed = changed || modified
		if point.container != nil {
			collapse = point
		}
		child = next
	}
	return partial, changed, collapse
}

func (r *Runtime) rangeRemoveNode(node *dom.Node) {
	if node == nil || node.Parent == nil {
		return
	}
	parent := node.Parent
	wasLive := r.nodeIsLive(node)
	wasConnected := node.IsConnected()
	removal := snapshotChildRemovals([]*dom.Node{node})[0]
	parent.RemoveChild(node)
	r.queueChildRemoval(parent, node, removal.previous, removal.next)
	r.markRadioGroupsDirtyForNodes([]*dom.Node{node})
	if wasLive {
		r.releaseNodes([]*dom.Node{node})
	}
	r.notifyMutation()
	if wasConnected {
		r.invokeDisconnectedCallbacks(node)
	}
}

func isRangeCharacterData(node *dom.Node) bool {
	if node == nil {
		return false
	}
	switch node.Type {
	case dom.NodeText, dom.NodeComment, dom.NodeCDATASection, dom.NodeProcessingInstruction:
		return true
	default:
		return false
	}
}
