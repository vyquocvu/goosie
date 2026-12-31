package js

import (
	"strings"
	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type jsSelection struct {
	ranges          []*jsRange
	selectedControl *dom.Node
	backward        bool
}

func (r *Runtime) setupSelection() {
	if r.domDoc == nil {
		return
	}

	sel := r.selectionForDocument(r.domDoc)
	r.selection = sel

	win := r.vm.Get("window")
	if win == nil {
		return
	}
	winObj, ok := win.(*goja.Object)
	if !ok {
		return
	}

	_ = winObj.Set("getSelection", func(call goja.FunctionCall) goja.Value {
		return r.wrapSelection(sel)
	})

	_ = r.vm.Set("getSelection", func(call goja.FunctionCall) goja.Value {
		return r.wrapSelection(sel)
	})
}

func (r *Runtime) selectionForDocument(doc *dom.Document) *jsSelection {
	if doc == nil {
		return nil
	}
	if r.documentSelections == nil {
		r.documentSelections = make(map[*dom.Document]*jsSelection)
	}
	if selection := r.documentSelections[doc]; selection != nil {
		return selection
	}
	selection := &jsSelection{}
	r.documentSelections[doc] = selection
	return selection
}

type TextSelectionSpan struct {
	Node       *dom.Node
	Start, End int
}

type DocumentSelection struct {
	Text     []TextSelectionSpan
	Elements []*dom.Node
}

func unitOffsetToRuneIndex(content string, units int) int {
	if units <= 0 {
		return 0
	}
	acc, idx := 0, 0
	for _, r := range content {
		if acc >= units {
			break
		}
		length := utf16.RuneLen(r)
		if length < 0 {
			length = 1
		}
		if acc+length > units {
			break
		}
		acc += length
		idx++
	}
	return idx
}

func (r *Runtime) DocumentSelection(doc *dom.Document) DocumentSelection {
	var out DocumentSelection
	if r == nil || doc == nil {
		return out
	}
	sel := r.selectionForDocument(doc)
	if sel == nil || len(sel.ranges) == 0 {
		return out
	}
	type normRange struct{ start, end rangeBoundary }
	var ranges []normRange
	for _, ran := range sel.ranges {
		if ran == nil || ran.start.container == nil || ran.end.container == nil {
			continue
		}
		if !isAncestorNode(&doc.Node, ran.start.container) || !isAncestorNode(&doc.Node, ran.end.container) {
			continue
		}
		cmp := compareBoundaryPoints(ran.start, ran.end)
		if cmp == 0 {
			continue
		}
		nr := normRange{start: ran.start, end: ran.end}
		if cmp > 0 {
			nr.start, nr.end = ran.end, ran.start
		}
		ranges = append(ranges, nr)
	}
	if len(ranges) == 0 {
		return out
	}
	fullySelected := func(n *dom.Node) bool {
		if n.Parent == nil {
			return false
		}
		idx := childIndex(n.Parent, n)
		ns := rangeBoundary{container: n.Parent, offset: idx}
		ne := rangeBoundary{container: n.Parent, offset: idx + 1}
		for _, rg := range ranges {
			if compareBoundaryPoints(rg.start, ns) <= 0 && compareBoundaryPoints(rg.end, ne) >= 0 {
				return true
			}
		}
		return false
	}
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Element() && fullySelected(c) {
				out.Elements = append(out.Elements, c)
			}
			if c.Type == dom.NodeText && c.Parent != nil {
				idx := childIndex(c.Parent, c)
				ns := rangeBoundary{container: c.Parent, offset: idx}
				ne := rangeBoundary{container: c.Parent, offset: idx + 1}
				totalUnits := len(characterDataCodeUnits(c))
				runes := []rune(c.DataContent)
				for _, rg := range ranges {
					startUnits, endUnits := -1, -1
					if rg.start.container == c {
						startUnits = rg.start.offset
					} else if compareBoundaryPoints(rg.start, ns) <= 0 {
						startUnits = 0
					}
					if rg.end.container == c {
						endUnits = rg.end.offset
					} else if compareBoundaryPoints(rg.end, ne) >= 0 {
						endUnits = totalUnits
					}
					if startUnits < 0 || endUnits < 0 {
						continue
					}
					start := unitOffsetToRuneIndex(c.DataContent, startUnits)
					end := unitOffsetToRuneIndex(c.DataContent, endUnits)
					if start < 0 {
						start = 0
					}
					if end > len(runes) {
						end = len(runes)
					}
					if start < end {
						out.Text = append(out.Text, TextSelectionSpan{Node: c, Start: start, End: end})
					}
				}
			}
			walk(c)
		}
	}
	walk(&doc.Node)
	if len(out.Text) > 1 {
		merged := out.Text[:1]
		for _, sp := range out.Text[1:] {
			last := &merged[len(merged)-1]
			if sp.Node == last.Node && sp.Start <= last.End {
				if sp.End > last.End {
					last.End = sp.End
				}
				continue
			}
			merged = append(merged, sp)
		}
		out.Text = merged
	}
	return out
}

func (r *Runtime) EnsureContentEditableSelection(host *dom.Node) bool {
	if host == nil || host.Doc == nil || !dom.IsContentEditable(host) {
		return false
	}
	sel := r.selectionForDocument(host.Doc)
	if sel == nil {
		return false
	}
	if len(sel.ranges) > 0 {
		ran := sel.ranges[0]
		if ran != nil && ran.start.container != nil && ran.end.container != nil &&
			isAncestorNode(host, ran.start.container) && isAncestorNode(host, ran.end.container) {
			return false
		}
	}
	container := host
	var findText func(*dom.Node) *dom.Node
	findText = func(node *dom.Node) *dom.Node {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == dom.NodeText {
				return child
			}
			if child.Element() && child != host && child.HasAttribute("contenteditable") && dom.IsContentEditable(child) {
				continue
			}
			if text := findText(child); text != nil {
				return text
			}
		}
		return nil
	}
	if text := findText(host); text != nil {
		container = text
	}
	caret := rangeBoundary{container: container, offset: 0}
	ran := &jsRange{start: caret, end: caret}
	r.registerLiveRange(ran)
	sel.ranges = []*jsRange{ran}
	sel.selectedControl = nil
	sel.backward = false
	return true
}

func (r *Runtime) MoveSelectionCaret(host *dom.Node, direction string) bool {
	if host == nil || host.Doc == nil {
		return false
	}
	sel := r.selectionForDocument(host.Doc)
	if sel == nil || len(sel.ranges) == 0 {
		return false
	}
	ran := sel.ranges[0]
	if ran == nil || ran.start.container == nil || !isAncestorNode(host, ran.start.container) {
		return false
	}
	texts := make([]*dom.Node, 0, 8)
	var collect func(*dom.Node)
	collect = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Type == dom.NodeText {
			texts = append(texts, node)
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			collect(child)
		}
	}
	collect(host)
	if len(texts) == 0 {
		return false
	}
	units := make([]uint16, 0, 32)
	length := func(node *dom.Node) int {
		if node == nil || node.Type != dom.NodeText {
			return 0
		}
		return len(characterDataCodeUnits(node))
	}
	for _, text := range texts {
		units = append(units, characterDataCodeUnits(text)...)
	}
	var countText func(*dom.Node) int
	countText = func(node *dom.Node) int {
		if node == nil {
			return 0
		}
		if node.Type == dom.NodeText {
			return length(node)
		}
		total := 0
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			total += countText(child)
		}
		return total
	}
	pointOffset := func(boundary rangeBoundary) (int, bool) {
		before := 0
		found := false
		var visit func(*dom.Node)
		visit = func(node *dom.Node) {
			if node == nil || found {
				return
			}
			if node == boundary.container {
				if node.Type == dom.NodeText {
					offset := boundary.offset
					if offset < 0 {
						offset = 0
					}
					if n := length(node); offset > n {
						offset = n
					}
					before += offset
				} else {
					offset := boundary.offset
					if offset < 0 {
						offset = 0
					}
					for child, i := node.FirstChild, 0; child != nil && i < offset; child, i = child.NextSibling, i+1 {
						before += countText(child)
					}
				}
				found = true
				return
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				visit(child)
				if found {
					return
				}
				before += countText(child)
			}
		}
		visit(host)
		return before, found
	}
	start, ok := pointOffset(ran.start)
	if !ok {
		return false
	}
	target := start
	if ran.start != ran.end {
		if direction == "left" || direction == "home" {
			target = start
		} else {
			target, ok = pointOffset(ran.end)
			if !ok {
				return false
			}
		}
	} else {
		switch direction {
		case "left":
			target--
			if target > 0 && target < len(units) && units[target] >= 0xDC00 && units[target] <= 0xDFFF && units[target-1] >= 0xD800 && units[target-1] <= 0xDBFF {
				target--
			}
		case "right":
			if target < len(units) {
				target++
				if target < len(units) && units[target-1] >= 0xD800 && units[target-1] <= 0xDBFF && units[target] >= 0xDC00 && units[target] <= 0xDFFF {
					target++
				}
			}
		case "home", "end":
			if ran.start.container.Type == dom.NodeText {
				base, found := pointOffset(rangeBoundary{container: ran.start.container, offset: 0})
				if !found {
					return false
				}
				if direction == "home" {
					target = base
				} else {
					target = base + length(ran.start.container)
				}
			} else if direction == "home" {
				target = 0
			} else {
				target = countText(host)
			}
		default:
			return false
		}
	}
	if target < 0 {
		target = 0
	}
	total := countText(host)
	if target > total {
		target = total
	}
	if target == start && ran.start == ran.end {
		return false
	}
	var container *dom.Node
	var offset int
	cumulative := 0
	for _, text := range texts {
		n := length(text)
		if direction == "left" || direction == "home" {
			if target <= cumulative+n && n > 0 {
				container, offset = text, target-cumulative
				break
			}
		} else if target >= cumulative && target < cumulative+n {
			container, offset = text, target-cumulative
			break
		}
		cumulative += n
	}
	if container == nil {
		for i := len(texts) - 1; i >= 0; i-- {
			if n := length(texts[i]); n > 0 {
				container, offset = texts[i], n
				break
			}
		}
	}
	if container == nil {
		return false
	}
	caret := rangeBoundary{container: container, offset: offset}
	ran.start, ran.end = caret, caret
	return true
}

func (r *Runtime) SelectionTextCaret(host *dom.Node) (*dom.Node, int, bool) {
	if host == nil || host.Doc == nil {
		return nil, 0, false
	}
	sel := r.selectionForDocument(host.Doc)
	if sel == nil || len(sel.ranges) == 0 {
		return nil, 0, false
	}
	ran := sel.ranges[0]
	if ran == nil || ran.start != ran.end || ran.start.container == nil || ran.start.container.Type != dom.NodeText || !isAncestorNode(host, ran.start.container) {
		return nil, 0, false
	}
	offset := ran.start.offset
	if offset < 0 {
		offset = 0
	}
	if length := len(characterDataCodeUnits(ran.start.container)); offset > length {
		offset = length
	}
	return ran.start.container, offset, true
}

func (r *Runtime) CompositionCaret(host *dom.Node) (*dom.Node, int, bool) {
	if node, at, ok := r.SelectionTextCaret(host); ok {
		return node, at, true
	}
	if host == nil || host.Doc == nil || !dom.IsContentEditable(host) {
		return nil, 0, false
	}
	if host.FirstChild == nil {
		text := host.Doc.NewText("")
		host.AppendChild(text)
		if sel := r.selectionForDocument(host.Doc); sel != nil {
			caret := rangeBoundary{container: text, offset: 0}
			ran := &jsRange{start: caret, end: caret}
			r.registerLiveRange(ran)
			sel.ranges = []*jsRange{ran}
			sel.selectedControl = nil
			sel.backward = false
		}
		r.queueInsertionMutation(host, []*dom.Node{text}, nil)
		r.notifyMutation()
		return text, 0, true
	}
	if text := lastTextDescendant(host); text != nil {
		offset := len(characterDataCodeUnits(text))
		if sel := r.selectionForDocument(host.Doc); sel != nil {
			caret := rangeBoundary{container: text, offset: offset}
			ran := &jsRange{start: caret, end: caret}
			r.registerLiveRange(ran)
			sel.ranges = []*jsRange{ran}
			sel.selectedControl = nil
			sel.backward = false
		}
		return text, offset, true
	}
	return nil, 0, false
}

func lastTextDescendant(node *dom.Node) *dom.Node {
	if node == nil {
		return nil
	}
	for child := node.LastChild; child != nil; child = child.PrevSibling {
		if child.Type == dom.NodeText {
			return child
		}
		if found := lastTextDescendant(child); found != nil {
			return found
		}
	}
	return nil
}

type selectedTextSelection struct {
	rangeObj *jsRange
	text     *dom.Node
	host     *dom.Node
	start    int
	end      int
}

func selectedTextRange(sel *jsSelection) (selectedTextSelection, bool) {
	if sel == nil || len(sel.ranges) == 0 {
		return selectedTextSelection{}, false
	}
	ran := sel.ranges[0]
	if ran.start.container == nil || ran.start.container != ran.end.container {
		return selectedTextSelection{}, false
	}
	textNode := ran.start.container
	start, end := ran.start.offset, ran.end.offset
	if textNode.Type != dom.NodeText {
		lo, hi := start, end
		if lo > hi {
			lo, hi = hi, lo
		}
		if !textNode.Element() || hi-lo != 1 || lo < 0 {
			return selectedTextSelection{}, false
		}
		textNode = childAt(textNode, lo)
		if textNode == nil || textNode.Type != dom.NodeText {
			return selectedTextSelection{}, false
		}
		start, end = 0, len(characterDataCodeUnits(textNode))
	}
	host := editingHostFor(textNode)
	if host == nil {
		return selectedTextSelection{}, false
	}
	if start > end {
		start, end = end, start
	}
	units := characterDataCodeUnits(textNode)
	if start < 0 {
		start = 0
	}
	if end < 0 {
		end = 0
	}
	if start > len(units) {
		start = len(units)
	}
	if end > len(units) {
		end = len(units)
	}
	return selectedTextSelection{rangeObj: ran, text: textNode, host: host, start: start, end: end}, true
}

func editingHostFor(node *dom.Node) *dom.Node {
	for cur := node; cur != nil; cur = cur.Parent {
		if !cur.Element() {
			continue
		}
		if cur.Doc != nil && cur.Doc.DesignMode && cur == cur.Doc.Body {
			return cur
		}
		state := dom.ContentEditableState(cur)
		switch state {
		case "false":
			return nil
		case "true", "plaintext-only":
			if cur.Parent == nil || !dom.IsContentEditable(cur.Parent) {
				return cur
			}
		}
	}
	return nil
}

func (r *Runtime) wrapSelection(sel *jsSelection) *goja.Object {
	if sel == nil {
		return nil
	}
	if r.selectionWrappers == nil {
		r.selectionWrappers = make(map[*jsSelection]*goja.Object)
	}
	if wrapper := r.selectionWrappers[sel]; wrapper != nil {
		return wrapper
	}
	obj := r.vm.NewObject()
	_ = obj.Set("__sel__", sel)

	_ = obj.Set("__getAnchorNode__", func() goja.Value {
		if len(sel.ranges) == 0 {
			return goja.Null()
		}
		return r.wrapNode(selectionAnchor(sel).container)
	})
	_ = obj.Set("__getAnchorOffset__", func() int {
		if len(sel.ranges) == 0 {
			return 0
		}
		return selectionAnchor(sel).offset
	})
	_ = obj.Set("__getFocusNode__", func() goja.Value {
		if len(sel.ranges) == 0 {
			return goja.Null()
		}
		return r.wrapNode(selectionFocus(sel).container)
	})
	_ = obj.Set("__getFocusOffset__", func() int {
		if len(sel.ranges) == 0 {
			return 0
		}
		return selectionFocus(sel).offset
	})
	_ = obj.Set("__getIsCollapsed__", func() bool {
		if len(sel.ranges) == 0 {
			return true
		}
		ran := sel.ranges[0]
		return ran.start.container == ran.end.container && ran.start.offset == ran.end.offset
	})
	_ = obj.Set("__getRangeCount__", func() int {
		return len(sel.ranges)
	})
	_ = obj.Set("__getType__", func() string {
		if len(sel.ranges) == 0 {
			return "None"
		}
		ran := sel.ranges[0]
		if ran.start.container == ran.end.container && ran.start.offset == ran.end.offset {
			return "Caret"
		}
		return "Range"
	})

	_ = obj.Set("getRangeAt", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionGetRangeAt(call, sel)
	})
	_ = obj.Set("addRange", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionAddRange(call, sel)
	})
	_ = obj.Set("removeRange", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionRemoveRange(call, sel)
	})
	_ = obj.Set("removeAllRanges", func(call goja.FunctionCall) goja.Value {
		sel.ranges = nil
		sel.selectedControl = nil
		sel.backward = false
		return goja.Undefined()
	})
	_ = obj.Set("deleteFromDocument", func(call goja.FunctionCall) goja.Value {
		if len(sel.ranges) == 0 {
			return goja.Undefined()
		}
		r.jsRangeDeleteContents(sel.ranges[0])
		sel.selectedControl = nil
		return goja.Undefined()
	})
	_ = obj.Set("collapse", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionCollapse(call, sel)
	})
	_ = obj.Set("extend", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionExtend(call, sel)
	})
	_ = obj.Set("modify", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionModify(call, sel)
	})
	_ = obj.Set("setBaseAndExtent", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionSetBaseAndExtent(call, sel)
	})
	_ = obj.Set("selectAllChildren", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionSelectAllChildren(call, sel)
	})
	_ = obj.Set("collapseToStart", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionCollapseToStart(sel)
	})
	_ = obj.Set("collapseToEnd", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionCollapseToEnd(sel)
	})
	_ = obj.Set("containsNode", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionContainsNode(call, sel)
	})
	_ = obj.Set("toString", func(call goja.FunctionCall) goja.Value {
		return r.jsSelectionToString(sel)
	})

	_ = r.vm.Set("__selTarget__", obj)
	_, _ = r.vm.RunString(`
		(function() {
			var o = __selTarget__;
			Object.defineProperty(o, 'anchorNode', {
				get: function() { return o.__getAnchorNode__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'anchorOffset', {
				get: function() { return o.__getAnchorOffset__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'focusNode', {
				get: function() { return o.__getFocusNode__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'focusOffset', {
				get: function() { return o.__getFocusOffset__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'isCollapsed', {
				get: function() { return o.__getIsCollapsed__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'rangeCount', {
				get: function() { return o.__getRangeCount__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'type', {
				get: function() { return o.__getType__(); },
				configurable: true, enumerable: true
			});
		})();
	`)
	_ = r.vm.Set("__selTarget__", nil)

	r.selectionWrappers[sel] = obj
	return obj
}

func (r *Runtime) jsSelectionGetRangeAt(call goja.FunctionCall, sel *jsSelection) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'getRangeAt': 1 argument required"))
	}
	idx := int(call.Arguments[0].ToInteger())
	if idx < 0 || idx >= len(sel.ranges) {
		panic(r.vm.NewTypeError("Failed to execute 'getRangeAt': index " + strings.Repeat("0", 0) + " is out of bounds"))
	}
	ran := sel.ranges[idx]
	obj := r.vm.NewObject()
	_ = obj.Set("__range__", ran)
	r.installRangeMethods(obj, ran)
	return obj
}

func (r *Runtime) jsSelectionAddRange(call goja.FunctionCall, sel *jsSelection) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'addRange': 1 argument required"))
	}
	rangeObj, ok := call.Arguments[0].(*goja.Object)
	if !ok {
		panic(r.vm.NewTypeError("Failed to execute 'addRange': parameter 1 is not of type 'Range'"))
	}
	ran := getRange(rangeObj)
	if ran == nil {
		panic(r.vm.NewTypeError("Failed to execute 'addRange': parameter 1 is not of type 'Range'"))
	}
	for _, existing := range sel.ranges {
		if existing == ran {
			return goja.Undefined()
		}
	}
	if len(sel.ranges) == 0 {
		sel.backward = false
		sel.selectedControl = nil
	}
	sel.ranges = append(sel.ranges, ran)
	return goja.Undefined()
}

func (r *Runtime) jsSelectionRemoveRange(call goja.FunctionCall, sel *jsSelection) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'removeRange': 1 argument required"))
	}
	rangeObj, ok := call.Arguments[0].(*goja.Object)
	if !ok {
		panic(r.vm.NewTypeError("Failed to execute 'removeRange': parameter 1 is not of type 'Range'"))
	}
	ran := getRange(rangeObj)
	if ran == nil {
		panic(r.vm.NewTypeError("Failed to execute 'removeRange': parameter 1 is not of type 'Range'"))
	}
	for i, existing := range sel.ranges {
		if existing == ran {
			sel.ranges = append(sel.ranges[:i], sel.ranges[i+1:]...)
			if len(sel.ranges) == 0 {
				sel.backward = false
				sel.selectedControl = nil
			}
			return goja.Undefined()
		}
	}
	panic(r.vm.NewTypeError("Failed to execute 'removeRange': the range is not in the selection"))
}

func (r *Runtime) jsSelectionCollapse(call goja.FunctionCall, sel *jsSelection) goja.Value {
	if len(call.Arguments) < 1 {
		sel.ranges = nil
		sel.selectedControl = nil
		sel.backward = false
		return goja.Undefined()
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		sel.ranges = nil
		sel.selectedControl = nil
		sel.backward = false
		return goja.Undefined()
	}
	offset := 0
	if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) {
		offset = int(call.Arguments[1].ToInteger())
	}
	ran := &jsRange{
		start: rangeBoundary{container: node, offset: offset},
		end:   rangeBoundary{container: node, offset: offset},
	}
	r.registerLiveRange(ran)
	sel.ranges = []*jsRange{ran}
	sel.selectedControl = nil
	sel.backward = false
	return goja.Undefined()
}

func (r *Runtime) jsSelectionExtend(call goja.FunctionCall, sel *jsSelection) goja.Value {
	if len(sel.ranges) == 0 {
		return goja.Undefined()
	}
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'extend': 1 argument required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'extend': parameter 1 is not of type 'Node'"))
	}
	offset := 0
	if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
		offset = webIDLUnsignedLong(call.Argument(1))
	}
	ran := sel.ranges[0]
	anchor := selectionAnchor(sel)
	if nodeRoot(node) != nodeRoot(anchor.container) {
		panic(r.domError("WrongDocumentError", "The nodes have different roots"))
	}
	r.validateRangePoint(node, offset, "extend")
	focus := rangeBoundary{container: node, offset: offset}
	if compareBoundaryPoints(anchor, focus) <= 0 {
		ran.start, ran.end = anchor, focus
		sel.backward = false
	} else {
		ran.start, ran.end = focus, anchor
		sel.backward = true
	}
	return goja.Undefined()
}

func (r *Runtime) jsSelectionSetBaseAndExtent(call goja.FunctionCall, sel *jsSelection) goja.Value {
	if len(call.Arguments) < 4 {
		panic(r.vm.NewTypeError("Failed to execute 'setBaseAndExtent': 4 arguments required"))
	}
	baseNode := r.getNode(call.Argument(0))
	if baseNode == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setBaseAndExtent': parameter 1 is not of type 'Node'"))
	}
	baseOffset := webIDLUnsignedLong(call.Argument(1))
	extentNode := r.getNode(call.Argument(2))
	if extentNode == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setBaseAndExtent': parameter 3 is not of type 'Node'"))
	}
	extentOffset := webIDLUnsignedLong(call.Argument(3))
	if nodeRoot(baseNode) != nodeRoot(extentNode) {
		panic(r.domError("WrongDocumentError", "The boundary points have different roots"))
	}
	r.validateRangePoint(baseNode, baseOffset, "setBaseAndExtent")
	r.validateRangePoint(extentNode, extentOffset, "setBaseAndExtent")
	base := rangeBoundary{container: baseNode, offset: baseOffset}
	extent := rangeBoundary{container: extentNode, offset: extentOffset}
	backward := compareBoundaryPoints(base, extent) > 0
	start, end := base, extent
	if backward {
		start, end = extent, base
	}
	ran := &jsRange{start: start, end: end}
	r.registerLiveRange(ran)
	sel.ranges = []*jsRange{ran}
	sel.selectedControl = nil
	sel.backward = backward
	return goja.Undefined()
}

func selectionAnchor(sel *jsSelection) rangeBoundary {
	ran := sel.ranges[0]
	if sel.backward {
		return ran.end
	}
	return ran.start
}

func selectionFocus(sel *jsSelection) rangeBoundary {
	ran := sel.ranges[0]
	if sel.backward {
		return ran.start
	}
	return ran.end
}

func (r *Runtime) jsSelectionSelectAllChildren(call goja.FunctionCall, sel *jsSelection) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'selectAllChildren': 1 argument required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'selectAllChildren': parameter 1 is not of type 'Node'"))
	}
	length := nodeChildCount(node)
	ran := &jsRange{
		start: rangeBoundary{container: node, offset: 0},
		end:   rangeBoundary{container: node, offset: length},
	}
	r.registerLiveRange(ran)
	sel.ranges = []*jsRange{ran}
	sel.selectedControl = nil
	sel.backward = false
	return goja.Undefined()
}

func (r *Runtime) jsSelectionCollapseToStart(sel *jsSelection) goja.Value {
	if len(sel.ranges) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'collapseToStart': the selection has no range"))
	}
	ran := sel.ranges[0]
	ran.end = ran.start
	sel.selectedControl = nil
	sel.backward = false
	return goja.Undefined()
}

func (r *Runtime) jsSelectionCollapseToEnd(sel *jsSelection) goja.Value {
	if len(sel.ranges) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'collapseToEnd': the selection has no range"))
	}
	ran := sel.ranges[0]
	ran.start = ran.end
	sel.selectedControl = nil
	sel.backward = false
	return goja.Undefined()
}

func (r *Runtime) jsSelectionContainsNode(call goja.FunctionCall, sel *jsSelection) goja.Value {
	if len(call.Arguments) < 1 {
		return r.vm.ToValue(false)
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		return r.vm.ToValue(false)
	}
	allowPartial := false
	if len(call.Arguments) > 1 {
		allowPartial = call.Arguments[1].ToBoolean()
	}
	_ = allowPartial
	for _, ran := range sel.ranges {
		startPos := treePosition(ran.start.container)
		endPos := treePosition(ran.end.container)
		nodePos := treePosition(node)
		if nodePos >= startPos && nodePos <= endPos {
			return r.vm.ToValue(true)
		}
	}
	return r.vm.ToValue(false)
}

func (r *Runtime) jsSelectionToString(sel *jsSelection) goja.Value {
	if sel.selectedControl != nil && (r.opts.ActiveElement == nil || r.opts.ActiveElement() == sel.selectedControl) {
		value := sel.selectedControl.InputControlValue()
		if sel.selectedControl.InputUserEditValueActive {
			value = sel.selectedControl.InputUserEditValue
		}
		startOffset, endOffset, _, hasSelection := r.TextControlSelection(sel.selectedControl)
		if !hasSelection {
			return r.vm.ToValue(value)
		}
		units := utf16.Encode([]rune(value))
		start, end := startOffset, endOffset
		if start < 0 {
			start = 0
		}
		if end > len(units) {
			end = len(units)
		}
		if start > end {
			start = end
		}
		return r.vm.ToValue(string(utf16.Decode(units[start:end])))
	}
	if len(sel.ranges) == 0 {
		return r.vm.ToValue("")
	}
	var sb strings.Builder
	for _, ran := range sel.ranges {
		sb.WriteString(rangeToString(ran))
	}
	return r.vm.ToValue(sb.String())
}
