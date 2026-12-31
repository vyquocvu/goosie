package js

import (
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type selSeg struct {
	node  *dom.Node
	runes []rune
	utf16 []int
	block *dom.Node
	root  *dom.Node
	pre   bool
	isBR  bool
}

type selFlatRune struct {
	seg     int
	runeIdx int
	r       rune
	sep     bool
}

type selStream struct {
	segs         []selSeg
	flat         []selFlatRune
	segFlatStart []int
}

func selIsBlockTag(tag string) bool {
	switch strings.ToLower(tag) {
	case "address", "article", "aside", "blockquote", "dd", "details", "div", "dl", "dt",
		"fieldset", "figcaption", "figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6",
		"header", "hr", "li", "main", "nav", "ol", "p", "pre", "section", "table", "tbody", "td",
		"tfoot", "th", "thead", "tr", "ul":
		return true
	}
	return false
}

func selEditingRoot(n *dom.Node) *dom.Node {
	for a := n; a != nil; a = a.Parent {
		if a.Element() {
			if _, present := a.NullAttribute("contenteditable"); present {
				return a
			}
		}
	}
	return nil
}

func selBlockAncestor(n *dom.Node) *dom.Node {
	for a := n.Parent; a != nil; a = a.Parent {
		if a.Element() && selIsBlockTag(a.Data) {
			return a
		}
	}
	return nil
}

func (r *Runtime) buildSelStream(root *dom.Node) *selStream {
	st := &selStream{}
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		if n == nil {
			return
		}
		if n.Type == dom.NodeText {
			units := characterDataCodeUnits(n)
			runes := utf16.Decode(units)
			if len(runes) == 0 {
				return
			}
			offs := make([]int, len(runes)+1)
			for i, rn := range runes {
				offs[i+1] = offs[i] + utf16.RuneLen(rn)
			}
			pre := false
			for a := n.Parent; a != nil; a = a.Parent {
				if a.Element() {
					ws := strings.ToLower(strings.TrimSpace(r.computedValuesStyleOnly(a)["white-space"]))
					if ws == "pre" || ws == "pre-wrap" || ws == "break-spaces" {
						pre = true
					} else if ws != "" {
						pre = false
					}
					break
				}
			}
			st.segs = append(st.segs, selSeg{node: n, runes: runes, utf16: offs, block: selBlockAncestor(n), root: selEditingRoot(n), pre: pre})
			return
		}
		if n.Element() {
			switch strings.ToLower(n.Data) {
			case "script", "style", "title", "template", "noscript":
				return
			case "select":
				st.segs = append(st.segs, selSeg{node: n, isBR: true, block: selBlockAncestor(n), root: selEditingRoot(n)})
				return
			case "br":
				st.segs = append(st.segs, selSeg{node: n, isBR: true, block: selBlockAncestor(n), root: selEditingRoot(n)})
				return
			case "img":
				st.segs = append(st.segs, selSeg{node: n, runes: []rune{'�'}, utf16: []int{0, 1}, block: selBlockAncestor(n), root: selEditingRoot(n)})
				return
			}
			if vals := r.computedValuesStyleOnly(n); vals != nil {
				if strings.EqualFold(strings.TrimSpace(vals["display"]), "none") {
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	st.segFlatStart = make([]int, len(st.segs))
	prevText := -1
	for i, seg := range st.segs {
		if seg.isBR {
			st.segFlatStart[i] = len(st.flat)
			st.flat = append(st.flat, selFlatRune{seg: -1, runeIdx: -1, r: '\n', sep: true})
			prevText = -1
			continue
		}
		if prevText >= 0 && seg.block != st.segs[prevText].block || prevText >= 0 && seg.root != st.segs[prevText].root {
			st.flat = append(st.flat, selFlatRune{seg: -1, runeIdx: -1, r: '\n', sep: true})
		}
		st.segFlatStart[i] = len(st.flat)
		for j, rn := range seg.runes {
			st.flat = append(st.flat, selFlatRune{seg: i, runeIdx: j, r: rn})
		}
		prevText = i
	}
	return st
}

func (s *selStream) boundaryToFlat(b rangeBoundary, forward bool) (int, bool) {
	if b.container == nil || len(s.segs) == 0 {
		return 0, false
	}
	for i, seg := range s.segs {
		if seg.isBR {
			continue
		}
		if seg.node == b.container {
			ri := 0
			for ri < len(seg.runes) && seg.utf16[ri+1] <= b.offset {
				ri++
			}
			if b.offset > seg.utf16[len(seg.runes)] {
				ri = len(seg.runes)
			}
			return s.segFlatStart[i] + ri, true
		}
	}
	segStartB := func(i int) rangeBoundary {
		seg := s.segs[i]
		return rangeBoundary{container: seg.node.Parent, offset: childIndex(seg.node.Parent, seg.node)}
	}
	segEndB := func(i int) rangeBoundary {
		seg := s.segs[i]
		return rangeBoundary{container: seg.node.Parent, offset: childIndex(seg.node.Parent, seg.node) + 1}
	}
	segFlatEnd := func(i int) int {
		if s.segs[i].isBR {
			return s.segFlatStart[i] + 1
		}
		return s.segFlatStart[i] + len(s.segs[i].runes)
	}
	if forward {
		for i := range s.segs {
			if compareBoundaryPoints(b, segEndB(i)) < 0 {
				if compareBoundaryPoints(b, segStartB(i)) <= 0 {
					return s.segFlatStart[i], true
				}
				return segFlatEnd(i), true
			}
		}
		return len(s.flat), true
	}
	for i := len(s.segs) - 1; i >= 0; i-- {
		if compareBoundaryPoints(b, segStartB(i)) >= 0 {
			if compareBoundaryPoints(b, segStartB(i)) == 0 {
				return s.segFlatStart[i], true
			}
			return segFlatEnd(i), true
		}
	}
	return 0, true
}

func (s *selStream) flatToBoundary(pos int) (rangeBoundary, bool) {
	if len(s.segs) == 0 {
		return rangeBoundary{}, false
	}
	if pos < 0 {
		pos = 0
	}
	if pos > len(s.flat) {
		pos = len(s.flat)
	}
	for i, seg := range s.segs {
		if seg.isBR {
			if pos == s.segFlatStart[i] {
				return rangeBoundary{container: seg.node.Parent, offset: childIndex(seg.node.Parent, seg.node)}, true
			}
			continue
		}
		start := s.segFlatStart[i]
		end := start + len(seg.runes)
		if pos >= start && pos <= end {
			ri := pos - start
			return rangeBoundary{container: seg.node, offset: seg.utf16[ri]}, true
		}
	}
	for i := len(s.segs) - 1; i >= 0; i-- {
		seg := s.segs[i]
		if seg.isBR {
			if pos > s.segFlatStart[i] {
				return rangeBoundary{container: seg.node.Parent, offset: childIndex(seg.node.Parent, seg.node) + 1}, true
			}
			continue
		}
		return rangeBoundary{container: seg.node, offset: seg.utf16[len(seg.runes)]}, true
	}
	return rangeBoundary{}, false
}

func (s *selStream) blockSegments() (starts []int, ends []int) {
	start := 0
	for i, fr := range s.flat {
		if fr.sep {
			starts = append(starts, start)
			ends = append(ends, i)
			start = i + 1
		}
	}
	starts = append(starts, start)
	ends = append(ends, len(s.flat))
	return starts, ends
}

func selIsWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func selIsCollapsibleSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f'
}

func selIsCombining(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me)
}

func (s *selStream) moveFlat(pos int, sign int, gran string) int {
	n := len(s.flat)
	if pos < 0 {
		pos = 0
	}
	if pos > n {
		pos = n
	}
	switch gran {
	case "word":
		if sign > 0 {
			i := pos
			if i < n && selIsWordRune(s.flat[i].r) && !s.flat[i].sep {
				for i < n && !s.flat[i].sep && selIsWordRune(s.flat[i].r) {
					i++
				}
				return i
			}
			for i < n && (s.flat[i].sep || !selIsWordRune(s.flat[i].r)) {
				i++
			}
			for i < n && !s.flat[i].sep && selIsWordRune(s.flat[i].r) {
				i++
			}
			return i
		}
		i := pos
		if i > 0 && !s.flat[i-1].sep && selIsWordRune(s.flat[i-1].r) {
			for i > 0 && !s.flat[i-1].sep && selIsWordRune(s.flat[i-1].r) {
				i--
			}
			return i
		}
		for i > 0 && (s.flat[i-1].sep || !selIsWordRune(s.flat[i-1].r)) {
			i--
		}
		for i > 0 && !s.flat[i-1].sep && selIsWordRune(s.flat[i-1].r) {
			i--
		}
		return i
	case "lineboundary", "line", "paragraph", "paragraphboundary", "row", "column":
		starts, ends := s.blockSegments()
		cur := 0
		for idx := range starts {
			if pos >= starts[idx] && pos <= ends[idx] {
				cur = idx
				break
			}
			if pos > ends[idx] {
				cur = idx + 1
			}
		}
		if cur >= len(starts) {
			cur = len(starts) - 1
		}
		if gran == "lineboundary" {
			if sign > 0 {
				return ends[cur]
			}
			return starts[cur]
		}
		if sign > 0 {
			if cur+1 < len(starts) {
				return starts[cur+1]
			}
			return n
		}
		if cur-1 >= 0 {
			return ends[cur-1]
		}
		return 0
	case "sentence", "sentenceboundary":
		var startsList []int
		startsList = append(startsList, 0)
		for i, fr := range s.flat {
			if fr.sep {
				if i+1 < n {
					startsList = append(startsList, i+1)
				}
				continue
			}
			if (fr.r == '.' || fr.r == '!' || fr.r == '?') && i+1 < n && (s.flat[i+1].r == ' ' || s.flat[i+1].r == '\t') {
				j := i + 1
				for j < n && (s.flat[j].r == ' ' || s.flat[j].r == '\t') {
					j++
				}
				if j < n {
					startsList = append(startsList, j)
				}
			}
		}
		if sign > 0 {
			for _, st := range startsList {
				if st > pos {
					return st
				}
			}
			return n
		}
		best := 0
		for _, st := range startsList {
			if st < pos {
				best = st
			}
		}
		return best
	case "documentboundary":
		if sign > 0 {
			return n
		}
		return 0
	default:
		if sign > 0 {
			if pos >= n {
				return n
			}
			if s.flat[pos].sep {
				return pos + 1
			}
			if selIsCollapsibleSpace(s.flat[pos].r) && !s.segs[s.flat[pos].seg].pre {
				i := pos
				for i < n && !s.flat[i].sep && selIsCollapsibleSpace(s.flat[i].r) {
					i++
				}
				return i
			}
			i := pos + 1
			for i < n && !s.flat[i].sep && selIsCombining(s.flat[i].r) {
				i++
			}
			return i
		}
		if pos <= 0 {
			return 0
		}
		if s.flat[pos-1].sep {
			return pos - 1
		}
		if selIsCollapsibleSpace(s.flat[pos-1].r) && !s.segs[s.flat[pos-1].seg].pre {
			i := pos
			for i > 0 && !s.flat[i-1].sep && selIsCollapsibleSpace(s.flat[i-1].r) {
				i--
			}
			return i
		}
		i := pos - 1
		for i >= 0 && !s.flat[i].sep && selIsCombining(s.flat[i].r) {
			i--
		}
		return i
	}
}

func (s *selStream) moveBoundary(b rangeBoundary, sign int, gran string) (rangeBoundary, bool) {
	pos, ok := s.boundaryToFlat(b, sign > 0)
	if !ok {
		return b, false
	}
	target := s.moveFlat(pos, sign, gran)
	return s.flatToBoundary(target)
}

func (r *Runtime) selBlockIsRTL(b rangeBoundary) bool {
	n := b.container
	if n == nil {
		return false
	}
	for a := n; a != nil; a = a.Parent {
		if !a.Element() {
			continue
		}
		if vals := r.computedValuesStyleOnly(a); vals != nil {
			if d := strings.ToLower(strings.TrimSpace(vals["direction"])); d == "rtl" {
				return true
			} else if d == "ltr" {
				return false
			}
		}
		if dir := strings.ToLower(strings.TrimSpace(a.GetAttribute("dir"))); dir == "rtl" {
			return true
		} else if dir == "ltr" {
			return false
		}
		for _, d := range parseInlineStyle(a.GetAttribute("style")) {
			if d.name == "direction" {
				v := strings.ToLower(strings.TrimSpace(d.value))
				if v == "rtl" {
					return true
				}
				if v == "ltr" {
					return false
				}
			}
		}
	}
	return false
}

func (r *Runtime) jsSelectionModify(call goja.FunctionCall, sel *jsSelection) goja.Value {
	if len(sel.ranges) == 0 {
		return goja.Undefined()
	}
	if len(call.Arguments) < 3 {
		panic(r.vm.NewTypeError("Failed to execute 'modify' on 'Selection': 3 arguments required, but only " + itoa(len(call.Arguments)) + " present."))
	}
	alter := strings.ToLower(call.Argument(0).String())
	if alter != "move" && alter != "extend" {
		return goja.Undefined()
	}
	direction := strings.ToLower(strings.TrimSpace(call.Argument(1).String()))
	gran := strings.ToLower(strings.TrimSpace(call.Argument(2).String()))
	focus := selectionFocus(sel)
	anchor := selectionAnchor(sel)
	if focus.container == nil || anchor.container == nil {
		return goja.Undefined()
	}
	root := focus.container
	for root.Parent != nil {
		root = root.Parent
	}
	stream := r.buildSelStream(root)
	if len(stream.segs) == 0 {
		return goja.Undefined()
	}
	rtl := r.selBlockIsRTL(focus)
	sign := 1
	switch direction {
	case "backward":
		sign = -1
	case "left":
		if rtl {
			sign = 1
		} else {
			sign = -1
		}
	case "right":
		if rtl {
			sign = -1
		} else {
			sign = 1
		}
	default:
		sign = 1
	}
	ran := sel.ranges[0]
	collapsed := compareBoundaryPoints(ran.start, ran.end) == 0
	setRange := func(start, end rangeBoundary, backward bool) {
		sel.ranges = []*jsRange{{start: start, end: end}}
		sel.backward = backward
		sel.selectedControl = nil
	}
	if alter == "move" {
		if !collapsed {
			if sign > 0 {
				setRange(ran.end, ran.end, false)
			} else {
				setRange(ran.start, ran.start, false)
			}
			return goja.Undefined()
		}
		target, ok := stream.moveBoundary(focus, sign, gran)
		if !ok {
			return goja.Undefined()
		}
		setRange(target, target, false)
		return goja.Undefined()
	}
	target, ok := stream.moveBoundary(focus, sign, gran)
	if !ok {
		return goja.Undefined()
	}
	if compareBoundaryPoints(target, anchor) >= 0 {
		setRange(anchor, target, false)
	} else {
		setRange(target, anchor, true)
	}
	return goja.Undefined()
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [12]byte
	pos := len(buf)
	for v > 0 {
		pos--
		buf[pos] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}
