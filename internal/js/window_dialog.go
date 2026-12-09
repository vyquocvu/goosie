package js

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type DialogHandler interface {
	Alert(string)
	Confirm(string) bool
	Prompt(string, string) (string, bool)
}

type DialogProvider = DialogHandler

type FindProvider func(text string, caseSensitive, preventScroll bool) bool

type PrintProvider func()

func (r *Runtime) SetDialogHandler(h DialogHandler) {
	r.mu.Lock()
	r.dialogProvider = h
	r.opts.DialogHandler = h
	r.opts.DialogProvider = h
	r.mu.Unlock()
}

func (r *Runtime) SetDialogProvider(p DialogProvider) {
	r.SetDialogHandler(p)
}

func (r *Runtime) SetFindProvider(fn FindProvider) {
	r.mu.Lock()
	r.findProvider = fn
	r.opts.FindProvider = fn
	r.mu.Unlock()
}

func (r *Runtime) SetPrintProvider(fn PrintProvider) {
	r.mu.Lock()
	r.printProvider = fn
	r.opts.PrintProvider = fn
	r.mu.Unlock()
}

func (r *Runtime) dialogHandler() DialogHandler {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dialogProvider
}

func (r *Runtime) findProviderFunc() FindProvider {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.findProvider
}

func (r *Runtime) printProviderFunc() PrintProvider {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.printProvider
}

func (r *Runtime) setupWindowDialogAndFind() {
	r.installWindowDialogAndFind(r.vm.GlobalObject(), nil)
}

func (r *Runtime) installWindowDialogAndFind(win *goja.Object, docFor func() *dom.Document) {
	_ = win.Set("alert", func(call goja.FunctionCall) goja.Value {
		return r.jsWindowAlert(call)
	})
	_ = win.Set("confirm", func(call goja.FunctionCall) goja.Value {
		return r.jsWindowConfirm(call)
	})
	_ = win.Set("prompt", func(call goja.FunctionCall) goja.Value {
		return r.jsWindowPrompt(call)
	})
	_ = win.Set("print", func(call goja.FunctionCall) goja.Value {
		if docFor != nil {
			r.printWindow(docFor())
			return goja.Undefined()
		}
		return r.jsWindowPrint(call)
	})
	_ = win.Set("find", func(call goja.FunctionCall) goja.Value {
		if docFor != nil {
			return r.vm.ToValue(r.windowFind(call, docFor(), false))
		}
		return r.jsWindowFind(call)
	})
}

func dialogStringArg(call goja.FunctionCall, index int, fallback string) string {
	if index >= len(call.Arguments) {
		return fallback
	}
	arg := call.Arguments[index]
	if arg == nil || goja.IsUndefined(arg) {
		return fallback
	}
	return arg.String()
}

func dialogBoolArg(call goja.FunctionCall, index int) bool {
	if index >= len(call.Arguments) {
		return false
	}
	arg := call.Arguments[index]
	if arg == nil || goja.IsUndefined(arg) {
		return false
	}
	return arg.ToBoolean()
}

func (r *Runtime) jsWindowAlert(call goja.FunctionCall) goja.Value {
	if h := r.dialogHandler(); h != nil {
		h.Alert(dialogStringArg(call, 0, ""))
	}
	return goja.Undefined()
}

func (r *Runtime) jsWindowConfirm(call goja.FunctionCall) goja.Value {
	if h := r.dialogHandler(); h != nil {
		return r.vm.ToValue(h.Confirm(dialogStringArg(call, 0, "")))
	}
	return r.vm.ToValue(false)
}

func (r *Runtime) jsWindowPrompt(call goja.FunctionCall) goja.Value {
	if h := r.dialogHandler(); h != nil {
		value, ok := h.Prompt(dialogStringArg(call, 0, ""), dialogStringArg(call, 1, ""))
		if ok {
			return r.vm.ToValue(value)
		}
	}
	return goja.Null()
}

func (r *Runtime) jsWindowPrint(call goja.FunctionCall) goja.Value {
	r.printWindow(r.domDoc)
	return goja.Undefined()
}

func (r *Runtime) printWindow(doc *dom.Document) {
	if doc != nil {
		r.dispatchWithWindowStep(&doc.Node, dom.NewTrustedEvent("beforeprint", false, false))
	}
	if fn := r.printProviderFunc(); fn != nil {
		fn()
	}
	if doc != nil {
		r.dispatchWithWindowStep(&doc.Node, dom.NewTrustedEvent("afterprint", false, false))
	}
}

func (r *Runtime) jsWindowFind(call goja.FunctionCall) goja.Value {
	return r.vm.ToValue(r.windowFind(call, r.domDoc, true))
}

func (r *Runtime) windowFind(call goja.FunctionCall, doc *dom.Document, useProvider bool) bool {
	text := dialogStringArg(call, 0, "")
	caseSensitive := dialogBoolArg(call, 1)
	preventScroll := dialogBoolArg(call, 2)
	if text == "" {
		return false
	}
	if useProvider {
		if fn := r.findProviderFunc(); fn != nil {
			return fn(text, caseSensitive, preventScroll)
		}
	}
	return r.findTextInDocument(doc, text, caseSensitive, preventScroll)
}

func (r *Runtime) FindText(query string, caseSensitive, preventScroll bool) bool {
	if r == nil {
		return false
	}
	return r.findTextInDocument(r.domDoc, query, caseSensitive, preventScroll)
}

type windowFindSegment struct {
	node  *dom.Node
	start int
	runes []rune
}

func windowFindBlockElement(name string) bool {
	switch name {
	case "address", "article", "aside", "blockquote", "br", "dd", "details", "div", "dl", "dt",
		"fieldset", "figcaption", "figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6",
		"header", "hr", "li", "main", "nav", "ol", "p", "pre", "section", "summary", "table", "td", "th", "tr", "ul":
		return true
	}
	return false
}

func (r *Runtime) findTextInDocument(doc *dom.Document, query string, caseSensitive, preventScroll bool) bool {
	if doc == nil || query == "" {
		return false
	}
	var stream []rune
	var segments []windowFindSegment
	var walk func(node *dom.Node)
	walk = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Type == dom.NodeText {
			if node.DataContent == "" {
				return
			}
			runes := []rune(node.DataContent)
			segments = append(segments, windowFindSegment{node: node, start: len(stream), runes: runes})
			stream = append(stream, runes...)
			return
		}
		if node.Element() {
			switch node.Data {
			case "script", "style", "noscript", "template", "head", "title":
				return
			}
			if windowFindBlockElement(node.Data) {
				stream = append(stream, '\n')
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if node.Element() && windowFindBlockElement(node.Data) {
			stream = append(stream, '\n')
		}
	}
	walk(&doc.Node)
	if len(segments) == 0 || len(stream) == 0 {
		return false
	}
	foldRunes := func(runes []rune) []rune {
		if caseSensitive {
			return runes
		}
		out := make([]rune, len(runes))
		for i, rn := range runes {
			out[i] = unicode.ToLower(rn)
		}
		return out
	}
	folded := foldRunes(stream)
	haystack := string(folded)
	needle := string(foldRunes([]rune(query)))
	if needle == "" {
		return false
	}
	startRune := 0
	if sel := r.selectionForDocument(doc); sel != nil && len(sel.ranges) > 0 && sel.ranges[0] != nil {
		end := sel.ranges[0].end
		if index := windowFindSegmentIndex(segments, end.container); index >= 0 {
			startRune = segments[index].start + windowFindRuneOffset(segments[index].runes, end.offset)
		}
	}
	if startRune > len(stream) {
		startRune = len(stream)
	}
	startByte := len(string(folded[:startRune]))
	matchAt := -1
	if startRune < len(stream) {
		if at := indexFrom(haystack, needle, startByte); at >= 0 {
			matchAt = utf8.RuneCountInString(haystack[:at])
		}
	}
	if matchAt < 0 && startByte > 0 {
		if at := indexFrom(haystack, needle, 0); at >= 0 && at < startByte {
			matchAt = utf8.RuneCountInString(haystack[:at])
		}
	}
	if matchAt < 0 {
		return false
	}
	matchEnd := matchAt + len([]rune(query))
	firstIndex := windowFindSegmentIndexAt(segments, matchAt)
	lastIndex := windowFindSegmentIndexAt(segments, matchEnd-1)
	if firstIndex < 0 {
		return false
	}
	if lastIndex < firstIndex {
		lastIndex = firstIndex
	}
	first := segments[firstIndex]
	last := segments[lastIndex]
	firstOffset := matchAt - first.start
	if firstOffset > len(first.runes) {
		firstOffset = len(first.runes)
	}
	lastOffset := matchEnd - last.start
	if lastOffset > len(last.runes) {
		lastOffset = len(last.runes)
	}
	if lastOffset < 0 {
		lastOffset = 0
	}
	sel := r.selectionForDocument(doc)
	if sel != nil {
		ran := &jsRange{
			start: rangeBoundary{container: first.node, offset: windowFindUTF16Offset(first.runes[:firstOffset])},
			end:   rangeBoundary{container: last.node, offset: windowFindUTF16Offset(last.runes[:lastOffset])},
		}
		r.registerLiveRange(ran)
		sel.ranges = []*jsRange{ran}
		sel.selectedControl = nil
		sel.backward = false
	}
	if !preventScroll {
		element := first.node
		for element != nil && !element.Element() {
			element = element.Parent
		}
		if element != nil {
			r.scrollElementIntoView(element, goja.FunctionCall{})
		}
	}
	return true
}

func indexFrom(s, sub string, from int) int {
	if from < 0 {
		from = 0
	}
	if from > len(s) {
		return -1
	}
	at := strings.Index(s[from:], sub)
	if at < 0 {
		return -1
	}
	return from + at
}

func windowFindUTF16Offset(runes []rune) int {
	n := 0
	for _, rn := range runes {
		if rn > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func windowFindRuneOffset(runes []rune, utf16Offset int) int {
	n := 0
	for i, rn := range runes {
		if n >= utf16Offset {
			return i
		}
		if rn > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return len(runes)
}

func windowFindSegmentIndex(segments []windowFindSegment, node *dom.Node) int {
	for i, segment := range segments {
		if segment.node == node {
			return i
		}
	}
	return -1
}

func windowFindSegmentIndexAt(segments []windowFindSegment, runeIndex int) int {
	if runeIndex < 0 {
		return -1
	}
	index := sort.Search(len(segments), func(i int) bool {
		return segments[i].start > runeIndex
	}) - 1
	if index < 0 {
		return -1
	}
	segment := segments[index]
	if runeIndex >= segment.start+len(segment.runes) {
		return -1
	}
	return index
}
