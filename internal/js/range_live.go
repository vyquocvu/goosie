package js

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) registerLiveRange(ran *jsRange) {
	if ran == nil {
		return
	}
	if r.liveRanges == nil {
		r.liveRanges = make(map[*jsRange]struct{})
	}
	r.liveRanges[ran] = struct{}{}
}

func (r *Runtime) adjustLiveRangesForCharacterData(node *dom.Node, offset, end, insertedLength int) {
	root := r
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	visited := make(map[*Runtime]bool)
	var visit func(*Runtime)
	visit = func(runtime *Runtime) {
		if runtime == nil || visited[runtime] {
			return
		}
		visited[runtime] = true
		for ran := range runtime.liveRanges {
			adjust := func(boundary *rangeBoundary) {
				if boundary.container != node {
					return
				}
				switch {
				case boundary.offset > offset && boundary.offset <= end:
					boundary.offset = offset
				case boundary.offset > end:
					boundary.offset += insertedLength - (end - offset)
				}
			}
			adjust(&ran.start)
			adjust(&ran.end)
		}
		for _, child := range runtime.iframeChildRuntimes {
			visit(child)
		}
	}
	visit(root)
}

func (r *Runtime) adjustLiveRangesForTextMerge(parent, target, merged *dom.Node, index, offset, mergedLength int) {
	root := r
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	visited := make(map[*Runtime]bool)
	var visit func(*Runtime)
	visit = func(runtime *Runtime) {
		if runtime == nil || visited[runtime] {
			return
		}
		visited[runtime] = true
		for ran := range runtime.liveRanges {
			adjust := func(boundary *rangeBoundary) {
				if boundary.container == merged {
					boundary.container = target
					boundary.offset += offset
					return
				}
				if boundary.container != parent {
					return
				}
				switch boundary.offset {
				case index:
					boundary.container = target
					boundary.offset = offset
				case index + 1:
					boundary.container = target
					boundary.offset = mergedLength
				}
			}
			adjust(&ran.start)
			adjust(&ran.end)
		}
		for _, child := range runtime.iframeChildRuntimes {
			visit(child)
		}
	}
	visit(root)
}

type moveSelectionOrder struct {
	selection *jsSelection
	anchor    rangeBoundary
	focus     rangeBoundary
	wasAfter  bool
}

func (r *Runtime) captureSelectionOrderForMove(doc *dom.Document) *moveSelectionOrder {
	sel := r.selectionForDocument(doc)
	if sel == nil || len(sel.ranges) == 0 || sel.selectedControl != nil {
		return nil
	}
	anchor := selectionAnchor(sel)
	focus := selectionFocus(sel)
	if anchor.container == nil || focus.container == nil {
		return nil
	}
	return &moveSelectionOrder{
		selection: sel,
		anchor:    anchor,
		focus:     focus,
		wasAfter:  treePosition(anchor.container) > treePosition(focus.container),
	}
}

func (r *Runtime) restoreSelectionOrderAfterMove(order *moveSelectionOrder) {
	if order == nil || order.selection == nil || len(order.selection.ranges) == 0 {
		return
	}
	nowAfter := treePosition(order.anchor.container) > treePosition(order.focus.container)
	if nowAfter == order.wasAfter {
		return
	}
	ran := order.selection.ranges[0]
	ran.start = order.anchor
	ran.end = order.anchor
	order.selection.backward = false
}

func (r *Runtime) normalizeSelectionBoundaryAfterMove(b rangeBoundary) rangeBoundary {
	if b.container == nil || isRangeCharacterData(b.container) {
		return b
	}
	children := b.container.ChildNodes()
	if b.offset < 0 {
		b.offset = 0
	}
	if b.offset > len(children) {
		b.offset = len(children)
	}
	for i := b.offset; i < len(children); i++ {
		if text := firstSignificantTextDescendant(children[i]); text != nil {
			return rangeBoundary{container: text, offset: 0}
		}
	}
	for i := b.offset - 1; i >= 0; i-- {
		if text := lastSignificantTextDescendant(children[i]); text != nil {
			return rangeBoundary{container: text, offset: len(characterDataCodeUnits(text))}
		}
	}
	return b
}

func firstSignificantTextDescendant(node *dom.Node) *dom.Node {
	if node == nil {
		return nil
	}
	if node.Text() {
		if strings.TrimSpace(node.DataContent) != "" {
			return node
		}
		return nil
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if text := firstSignificantTextDescendant(child); text != nil {
			return text
		}
	}
	return nil
}

func lastSignificantTextDescendant(node *dom.Node) *dom.Node {
	if node == nil {
		return nil
	}
	if node.Text() {
		if strings.TrimSpace(node.DataContent) != "" {
			return node
		}
		return nil
	}
	for child := node.LastChild; child != nil; child = child.PrevSibling {
		if text := lastSignificantTextDescendant(child); text != nil {
			return text
		}
	}
	return nil
}

func (r *Runtime) normalizeSelectionAfterMove(doc *dom.Document, oldParent *dom.Node) {
	if r == nil || oldParent == nil {
		return
	}
	sel := r.selectionForDocument(doc)
	if sel == nil || sel.selectedControl != nil {
		return
	}
	for _, ran := range sel.ranges {
		if ran == nil {
			continue
		}
		if ran.start.container == oldParent {
			ran.start = r.normalizeSelectionBoundaryAfterMove(ran.start)
		}
		if ran.end.container == oldParent {
			ran.end = r.normalizeSelectionBoundaryAfterMove(ran.end)
		}
	}
}

func (r *Runtime) hasLiveRanges() bool {
	root := r
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	visited := make(map[*Runtime]bool)
	var visit func(*Runtime) bool
	visit = func(runtime *Runtime) bool {
		if runtime == nil || visited[runtime] {
			return false
		}
		visited[runtime] = true
		if len(runtime.liveRanges) > 0 {
			return true
		}
		for _, child := range runtime.iframeChildRuntimes {
			if visit(child) {
				return true
			}
		}
		return false
	}
	return visit(root)
}

func (r *Runtime) adjustLiveRangesForNodeRemoval(parent, removed *dom.Node, index int) {
	root := r
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	visited := make(map[*Runtime]bool)
	var visit func(*Runtime)
	visit = func(runtime *Runtime) {
		if runtime == nil || visited[runtime] {
			return
		}
		visited[runtime] = true
		for ran := range runtime.liveRanges {
			adjust := func(boundary *rangeBoundary) {
				if boundary.container == parent {
					if boundary.offset > index {
						boundary.offset--
					}
					return
				}
				for node := boundary.container; node != nil; node = node.Parent {
					if node == removed {
						boundary.container = parent
						boundary.offset = index
						return
					}
				}
			}
			adjust(&ran.start)
			adjust(&ran.end)
		}
		for _, child := range runtime.iframeChildRuntimes {
			visit(child)
		}
	}
	visit(root)
}
