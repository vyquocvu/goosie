package js

import (
	"math"
	"strings"
	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func nodeValueOrNull(r *Runtime, node *dom.Node) goja.Value {
	if node == nil {
		return goja.Null()
	}
	return r.wrapNode(node)
}

func compareBoundaryPoints(a, b rangeBoundary) int {
	if a.container == b.container {
		if a.offset < b.offset {
			return -1
		}
		if a.offset > b.offset {
			return 1
		}
		return 0
	}
	if a.container == nil || b.container == nil {
		return 0
	}
	if isAncestorNode(a.container, b.container) {
		child := childBelowAncestor(a.container, b.container)
		index := childIndex(a.container, child)
		if a.offset <= index {
			return -1
		}
		return 1
	}
	if isAncestorNode(b.container, a.container) {
		child := childBelowAncestor(b.container, a.container)
		index := childIndex(b.container, child)
		if index < b.offset {
			return -1
		}
		return 1
	}
	ancestor := commonAncestor(a.container, b.container)
	if ancestor == nil {
		return 0
	}
	aChild := childBelowAncestor(ancestor, a.container)
	bChild := childBelowAncestor(ancestor, b.container)
	aIndex := childIndex(ancestor, aChild)
	bIndex := childIndex(ancestor, bChild)
	if aIndex < bIndex {
		return -1
	}
	if aIndex > bIndex {
		return 1
	}
	return 0
}

func isAncestorNode(ancestor, node *dom.Node) bool {
	for cur := node; cur != nil; cur = cur.Parent {
		if cur == ancestor {
			return true
		}
	}
	return false
}

func childBelowAncestor(ancestor, node *dom.Node) *dom.Node {
	if ancestor == nil || node == nil || ancestor == node {
		return nil
	}
	cur := node
	for cur.Parent != nil && cur.Parent != ancestor {
		cur = cur.Parent
	}
	if cur.Parent == ancestor {
		return cur
	}
	return nil
}

func treePosition(n *dom.Node) int {
	if n == nil {
		return 0
	}
	pos := 0
	var walk func(node *dom.Node) bool
	walk = func(node *dom.Node) bool {
		if node == n {
			return false
		}
		pos++
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			if !walk(c) {
				return false
			}
		}
		return true
	}
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	walk(root)
	return pos
}

func (r *Runtime) jsRangeCompareBoundaryPoints(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'compareBoundaryPoints': 2 arguments required"))
	}
	how := webIDLUnsignedShort(call.Arguments[0])
	otherObj, ok := call.Arguments[1].(*goja.Object)
	if !ok {
		panic(r.vm.NewTypeError("Failed to execute 'compareBoundaryPoints': parameter 2 is not of type 'Range'"))
	}
	other := getRange(otherObj)
	if other == nil {
		panic(r.vm.NewTypeError("Failed to execute 'compareBoundaryPoints': parameter 2 is not of type 'Range'"))
	}

	var a, b rangeBoundary
	switch how {
	case 0:
		a, b = ran.start, other.start
	case 1:
		a, b = ran.end, other.start
	case 2:
		a, b = ran.end, other.end
	case 3:
		a, b = ran.start, other.end
	default:
		panic(r.domError("NotSupportedError", "The how parameter must be one of the Range boundary constants"))
	}
	if nodeRoot(ran.start.container) != nodeRoot(other.start.container) {
		panic(r.domError("WrongDocumentError", "The ranges have different roots"))
	}
	return r.vm.ToValue(compareBoundaryPoints(a, b))
}

func (r *Runtime) jsRangeIsPointInRange(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'isPointInRange': 2 arguments required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'isPointInRange': parameter 1 is not of type 'Node'"))
	}
	if nodeRoot(node) != nodeRoot(ran.start.container) {
		return r.vm.ToValue(false)
	}
	offset := webIDLUnsignedLong(call.Arguments[1])
	r.validateRangePoint(node, offset, "isPointInRange")
	point := rangeBoundary{container: node, offset: offset}
	return r.vm.ToValue(compareBoundaryPoints(ran.start, point) <= 0 && compareBoundaryPoints(point, ran.end) <= 0)
}

func (r *Runtime) jsRangeIntersectsNode(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'intersectsNode': 1 argument required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'intersectsNode': parameter 1 is not of type 'Node'"))
	}
	if nodeRoot(node) != nodeRoot(ran.start.container) {
		return r.vm.ToValue(false)
	}
	if node == nodeRoot(node) {
		return r.vm.ToValue(true)
	}
	parent := node.Parent
	if parent == nil {
		return r.vm.ToValue(false)
	}
	offset := childIndex(parent, node)
	beforeEnd := compareBoundaryPoints(rangeBoundary{container: parent, offset: offset}, ran.end) < 0
	afterStart := compareBoundaryPoints(rangeBoundary{container: parent, offset: offset + nodeChildCount(node)}, ran.start) > 0
	return r.vm.ToValue(beforeEnd && afterStart)
}

func (r *Runtime) jsRangeComparePoint(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'comparePoint': 2 arguments required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'comparePoint': parameter 1 is not of type 'Node'"))
	}
	if nodeRoot(node) != nodeRoot(ran.start.container) {
		panic(r.domError("WrongDocumentError", "The point and range have different roots"))
	}
	offset := webIDLUnsignedLong(call.Arguments[1])
	r.validateRangePoint(node, offset, "comparePoint")
	point := rangeBoundary{container: node, offset: offset}
	if compareBoundaryPoints(point, ran.start) < 0 {
		return r.vm.ToValue(-1)
	}
	if compareBoundaryPoints(point, ran.end) > 0 {
		return r.vm.ToValue(1)
	}
	return r.vm.ToValue(0)
}

func (r *Runtime) validateRangePoint(node *dom.Node, offset int, method string) {
	if node.Type == dom.NodeDoctype {
		panic(r.domError("InvalidNodeTypeError", "A DocumentType node cannot be used as a range boundary"))
	}
	if offset > nodeChildCount(node) {
		panic(r.domError("IndexSizeError", "The offset is greater than the node length"))
	}
	_ = method
}

func webIDLUnsignedShort(value goja.Value) int {
	number := value.ToFloat()
	if math.IsNaN(number) || math.IsInf(number, 0) || number == 0 {
		return 0
	}
	wrapped := math.Mod(math.Trunc(number), 65536)
	if wrapped < 0 {
		wrapped += 65536
	}
	return int(wrapped)
}

func webIDLUnsignedLong(value goja.Value) int {
	number := value.ToFloat()
	if math.IsNaN(number) || math.IsInf(number, 0) || number == 0 {
		return 0
	}
	wrapped := math.Mod(math.Trunc(number), 4294967296)
	if wrapped < 0 {
		wrapped += 4294967296
	}
	return int(wrapped)
}

func nodeRoot(node *dom.Node) *dom.Node {
	for node != nil && node.Parent != nil {
		node = node.Parent
	}
	return node
}

func rangeToString(ran *jsRange) string {
	if ran.start.container == nil || ran.end.container == nil ||
		compareBoundaryPoints(ran.start, ran.end) == 0 {
		return ""
	}
	var sb strings.Builder
	collectTextInRange(ran.start.container, ran.start.offset, ran.end.container, ran.end.offset, &sb)
	return sb.String()
}

func collectTextInRange(startContainer *dom.Node, startOffset int, endContainer *dom.Node, endOffset int, sb *strings.Builder) {
	start := rangeBoundary{container: startContainer, offset: startOffset}
	end := rangeBoundary{container: endContainer, offset: endOffset}
	if compareBoundaryPoints(start, end) > 0 {
		start, end = end, start
	}
	ancestor := commonAncestor(start.container, end.container)
	if ancestor == nil {
		return
	}
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Type == dom.NodeText {
			units := characterDataCodeUnits(node)
			textStart := rangeBoundary{container: node, offset: 0}
			textEnd := rangeBoundary{container: node, offset: len(units)}
			if compareBoundaryPoints(textEnd, start) <= 0 || compareBoundaryPoints(textStart, end) >= 0 {
				return
			}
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
				sb.WriteString(string(utf16.Decode(units[from:to])))
			}
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(ancestor)
}

func commonAncestor(a, b *dom.Node) *dom.Node {
	if a == nil || b == nil {
		return nil
	}
	if a == b {
		return a
	}
	ancestors := make(map[*dom.Node]bool)
	for n := a; n != nil; n = n.Parent {
		ancestors[n] = true
	}
	for n := b; n != nil; n = n.Parent {
		if ancestors[n] {
			return n
		}
	}
	return nil
}

func childIndex(parent, child *dom.Node) int {
	idx := 0
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c == child {
			return idx
		}
		idx++
	}
	return idx
}

func nodeChildCount(node *dom.Node) int {
	if isRangeCharacterData(node) {
		return len(characterDataCodeUnits(node))
	}
	count := 0
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		count++
	}
	return count
}

func (r *Runtime) normalizeNode(node *dom.Node) {
	if node == nil {
		return
	}
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		if !child.Text() {
			r.normalizeNode(child)
			child = next
			continue
		}
		if child.DataContent == "" {
			index := childIndex(node, child)
			removal := snapshotChildRemovals([]*dom.Node{child})[0]
			r.adjustLiveRangesForNodeRemoval(node, child, index)
			node.RemoveChild(child)
			r.queueChildRemoval(node, child, removal.previous, removal.next)
			child = next
			continue
		}
		for next != nil && next.Text() {
			following := next.NextSibling
			appendAt := nodeChildCount(child)
			r.replaceCharacterDataUnits(child, appendAt, 0, characterDataCodeUnits(next))
			index := childIndex(node, next)
			removal := snapshotChildRemovals([]*dom.Node{next})[0]
			r.adjustLiveRangesForTextMerge(node, child, next, index, appendAt, appendAt+len(characterDataCodeUnits(next)))
			r.adjustLiveRangesForNodeRemoval(node, next, index)
			node.RemoveChild(next)
			r.queueChildRemoval(node, next, removal.previous, removal.next)
			next = following
		}
		child = next
	}
}

func childAt(parent *dom.Node, index int) *dom.Node {
	idx := 0
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if idx == index {
			return c
		}
		idx++
	}
	return nil
}

func collectRangeNodes(ran *jsRange) []*dom.Node {
	var nodes []*dom.Node
	start := ran.start.container
	end := ran.end.container

	if start == end {
		if start.Type == dom.NodeText {
			nodes = append(nodes, start)
		} else {
			idx := 0
			for c := start.FirstChild; c != nil; c = c.NextSibling {
				if idx >= ran.start.offset && idx < ran.end.offset {
					nodes = append(nodes, c)
				}
				idx++
			}
		}
		return nodes
	}

	ancestor := commonAncestor(start, end)
	if ancestor == nil {
		return nil
	}

	collecting := false
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		if n == start {
			collecting = true
			if n.Type != dom.NodeText {
				idx := 0
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if idx >= ran.start.offset {
						nodes = append(nodes, c)
					}
					idx++
				}
			} else {
				nodes = append(nodes, n)
			}
			return
		}
		if n == end {
			if n.Type != dom.NodeText {
				idx := 0
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if idx >= ran.end.offset {
						break
					}
					nodes = append(nodes, c)
					idx++
				}
			} else {
				nodes = append(nodes, n)
			}
			collecting = false
			return
		}
		if collecting {
			nodes = append(nodes, n)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
			if !collecting && len(nodes) > 0 {
				break
			}
		}
	}
	walk(ancestor)
	return nodes
}
