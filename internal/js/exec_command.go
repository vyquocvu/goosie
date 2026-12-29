package js

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) execCommand(doc *dom.Document, args []goja.Value) goja.Value {
	if doc == nil || len(args) == 0 {
		return r.vm.ToValue(false)
	}
	command := strings.ToLower(strings.TrimSpace(args[0].String()))
	sel := r.selectionForDocument(doc)
	if r.opts.ActiveElement != nil {
		if active := r.opts.ActiveElement(); active != nil && dom.IsContentEditable(active) {
			r.EnsureContentEditableSelection(active)
		}
	}
	switch command {
	case "delete":
		inputType := r.userInputType
		if !strings.HasPrefix(inputType, "delete") {
			inputType = "deleteContentBackward"
		}
		return r.execCommandDeleteSelectionWithInputType(sel, inputType)
	case "copy":
		return r.execCommandClipboard(sel, "copy")
	case "cut":
		return r.execCommandClipboard(sel, "cut")
	case "paste":
		return r.execCommandPaste(sel)
	case "inserttext":
		if len(args) < 3 {
			return r.vm.ToValue(false)
		}
		return r.execCommandInsertText(sel, args[2].String())
	case "inserthtml":
		if len(args) < 3 {
			return r.vm.ToValue(false)
		}
		return r.execCommandInsertHTML(sel, args[2].String())
	case "bold":
		return r.execCommandFormat(sel, "b")
	case "italic":
		return r.execCommandFormat(sel, "i")
	case "underline":
		return r.execCommandFormat(sel, "u")
	case "strikethrough":
		return r.execCommandFormat(sel, "strike")
	case "superscript":
		return r.execCommandFormat(sel, "sup")
	case "subscript":
		return r.execCommandFormat(sel, "sub")
	case "insertorderedlist":
		return r.execCommandList(sel, "ol")
	case "insertunorderedlist":
		return r.execCommandList(sel, "ul")
	case "insertlinebreak":
		return r.execCommandInsertMarkup(sel, "<br>", "insertLineBreak")
	case "insertparagraph":
		return r.execCommandInsertMarkup(sel, "<div><br></div>", "insertParagraph")
	case "inserthorizontalrule":
		return r.execCommandInsertMarkup(sel, "<hr>", "insertHorizontalRule")
	case "backcolor", "hilitecolor":
		if len(args) < 3 {
			return r.vm.ToValue(false)
		}
		value := args[2].String()
		data := normalizeExecCommandColor(value)
		return r.execCommandStyle(sel, "background-color", value, "formatBackColor", data)
	case "forecolor":
		if len(args) < 3 {
			return r.vm.ToValue(false)
		}
		value := args[2].String()
		data := normalizeExecCommandColor(value)
		return r.execCommandStyle(sel, "color", value, "formatFontColor", data)
	case "fontname":
		if len(args) < 3 {
			return r.vm.ToValue(false)
		}
		value := args[2].String()
		return r.execCommandAttribute(sel, "font", "face", value, "formatFontName", value)
	case "createlink":
		if len(args) < 3 {
			return r.vm.ToValue(false)
		}
		value := args[2].String()
		return r.execCommandAttribute(sel, "a", "href", value, "insertLink", value)
	case "unlink":
		return r.execCommandUnlink(sel)
	case "justifycenter", "justifyfull", "justifyright", "justifyleft":
		align := map[string]string{"justifycenter": "center", "justifyfull": "justify", "justifyright": "right", "justifyleft": "left"}[command]
		inputType := map[string]string{"justifycenter": "formatJustifyCenter", "justifyfull": "formatJustifyFull", "justifyright": "formatJustifyRight", "justifyleft": "formatJustifyLeft"}[command]
		return r.execCommandJustify(sel, align, inputType)
	case "removeformat":
		return r.execCommandBlockStyle(sel, "", "formatRemove")
	case "indent":
		return r.execCommandBlockStyle(sel, "margin-left: 40px;", "formatIndent")
	case "outdent":
		return r.execCommandBlockStyle(sel, "", "formatOutdent")
	case "formatblock":
		if len(args) < 3 {
			return r.vm.ToValue(false)
		}
		return r.execCommandFormatBlock(sel, args[2].String())
	default:
		return r.vm.ToValue(false)
	}
}

func supportedEditCommand(command string) bool {
	switch strings.ToLower(strings.TrimSpace(command)) {
	case "delete", "copy", "cut", "paste", "inserttext", "inserthtml", "bold", "italic", "underline", "strikethrough", "superscript", "subscript", "insertorderedlist", "insertunorderedlist", "insertlinebreak", "insertparagraph", "inserthorizontalrule", "backcolor", "hilitecolor", "forecolor", "fontname", "createlink", "unlink", "justifycenter", "justifyfull", "justifyright", "justifyleft", "removeformat", "indent", "outdent", "formatblock":
		return true
	default:
		return false
	}
}

func normalizeExecCommandColor(value string) string {
	parsed, ok := css.ParseColor(value)
	if !ok {
		lower := strings.ToLower(strings.TrimSpace(value))
		switch lower {
		case "inherit", "initial", "unset", "reset", "currentcolor":
			return lower
		default:
			return value
		}
	}
	if parsed.A == 255 {
		return fmt.Sprintf("rgb(%d, %d, %d)", parsed.R, parsed.G, parsed.B)
	}
	alpha := strconv.FormatFloat(float64(parsed.A)/255, 'f', 3, 64)
	alpha = strings.TrimRight(strings.TrimRight(alpha, "0"), ".")
	if alpha == "" {
		alpha = "0"
	}
	return fmt.Sprintf("rgba(%d, %d, %d, %s)", parsed.R, parsed.G, parsed.B, alpha)
}

func (r *Runtime) execCommandStyle(sel *jsSelection, property, value, inputType, eventData string) goja.Value {
	return r.execCommandAttribute(sel, "span", "style", property+": "+value+";", inputType, eventData)
}

func (r *Runtime) execCommandAttribute(sel *jsSelection, tag, attribute, value, inputType, eventData string) goja.Value {
	selection, ok := selectedTextRange(sel)
	if !ok || selection.text.Parent == nil || selection.text.Doc == nil || selection.start == selection.end {
		return r.vm.ToValue(false)
	}
	units := characterDataCodeUnits(selection.text)
	prefix := string(utf16.Decode(units[:selection.start]))
	suffix := string(utf16.Decode(units[selection.end:]))
	parent := selection.text.Parent
	index := childIndex(parent, selection.text)
	parent.RemoveChild(selection.text)
	if prefix != "" {
		parent.InsertNode(selection.text.Doc.NewText(prefix), childAt(parent, index))
		index++
	}
	setCharacterDataCodeUnits(selection.text, units[selection.start:selection.end])
	wrapper := selection.text.Doc.NewElement(tag)
	wrapper.SetAttribute(attribute, value)
	wrapper.AppendChild(selection.text)
	parent.InsertNode(wrapper, childAt(parent, index))
	index++
	if suffix != "" {
		parent.InsertNode(selection.text.Doc.NewText(suffix), childAt(parent, index))
	}
	selection.rangeObj.start = rangeBoundary{container: selection.text, offset: 0}
	selection.rangeObj.end = rangeBoundary{container: selection.text, offset: selection.end - selection.start}
	r.notifyMutation()
	r.dispatchInputEvent(selection.host, &eventData, inputType)
	return r.vm.ToValue(true)
}

func (r *Runtime) execCommandUnlink(sel *jsSelection) goja.Value {
	selection, ok := selectedTextRange(sel)
	if !ok {
		return r.vm.ToValue(false)
	}
	var anchor *dom.Node
	for current := selection.text.Parent; current != nil && current != selection.host; current = current.Parent {
		if current.Element() && current.Data == "a" {
			anchor = current
			break
		}
	}
	if anchor == nil || anchor.Parent == nil {
		return r.vm.ToValue(false)
	}
	parent := anchor.Parent
	for anchor.FirstChild != nil {
		parent.InsertNode(anchor.FirstChild, anchor)
	}
	parent.RemoveChild(anchor)
	r.notifyMutation()
	r.dispatchInputEvent(selection.host, nil, "")
	return r.vm.ToValue(true)
}

func (r *Runtime) execCommandClipboard(sel *jsSelection, typ string) goja.Value {
	if sel == nil || len(sel.ranges) == 0 || sel.ranges[0] == nil {
		return r.vm.ToValue(false)
	}
	ran := sel.ranges[0]
	if ran.start.container == nil || ran.end.container == nil {
		return r.vm.ToValue(false)
	}
	host := editingHostFor(ran.start.container)
	if host == nil || editingHostFor(ran.end.container) != host {
		return r.vm.ToValue(false)
	}
	plain := rangeToString(ran)
	if plain == "" {
		return r.vm.ToValue(false)
	}
	transfer := dom.NewDataTransfer()
	transfer.SetData("text/plain", plain)
	transfer.SetMode(dom.DataTransferReadWrite)
	accepted := r.DispatchTrustedClipboardEvent(host, typ, transfer)
	plain = transfer.GetData("text/plain")
	transfer.Disassociate()
	if !accepted {
		return r.vm.ToValue(false)
	}
	r.mu.Lock()
	clipboard := r.clipboardProvider
	r.mu.Unlock()
	if clipboard != nil {
		clipboard.Write(plain)
	}
	if typ == "cut" {
		return r.execCommandDeleteSelectionWithInputType(sel, "deleteByCut")
	}
	return r.vm.ToValue(true)
}

func (r *Runtime) execCommandPaste(sel *jsSelection) goja.Value {
	if sel == nil || len(sel.ranges) == 0 || sel.ranges[0] == nil {
		return r.vm.ToValue(false)
	}
	ran := sel.ranges[0]
	if ran.start.container == nil || ran.end.container == nil {
		return r.vm.ToValue(false)
	}
	host := editingHostFor(ran.start.container)
	if host == nil || editingHostFor(ran.end.container) != host {
		return r.vm.ToValue(false)
	}
	r.mu.Lock()
	clipboard := r.clipboardProvider
	r.mu.Unlock()
	if clipboard == nil {
		return r.vm.ToValue(false)
	}
	plain := clipboard.Read()
	transfer := dom.NewDataTransfer()
	if plain != "" {
		transfer.SetData("text/plain", plain)
	}
	transfer.SetMode(dom.DataTransferReadOnly)
	if !r.DispatchTrustedClipboardEvent(host, "paste", transfer) {
		transfer.Disassociate()
		return r.vm.ToValue(false)
	}
	return r.execCommandInsertTextFromPaste(sel, plain, transfer)
}

func (r *Runtime) execCommandJustify(sel *jsSelection, align, inputType string) goja.Value {
	block, host, ok := r.execCommandBlock(sel)
	if !ok {
		return r.vm.ToValue(false)
	}
	if block == nil {
		block = host.Doc.NewElement("div")
		for host.FirstChild != nil {
			block.AppendChild(host.FirstChild)
		}
		host.AppendChild(block)
		rangeInBlock(sel.ranges[0], block, host)
	}
	block.SetAttribute("style", "text-align: "+align+";")
	r.notifyMutation()
	r.dispatchInputEvent(host, nil, inputType)
	return r.vm.ToValue(true)
}

func (r *Runtime) execCommandBlockStyle(sel *jsSelection, style, inputType string) goja.Value {
	block, host, ok := r.execCommandBlock(sel)
	if !ok {
		return r.vm.ToValue(false)
	}
	if block == nil {
		block = host.Doc.NewElement("div")
		for host.FirstChild != nil {
			block.AppendChild(host.FirstChild)
		}
		host.AppendChild(block)
		rangeInBlock(sel.ranges[0], block, host)
	}
	block.SetAttribute("style", style)
	r.notifyMutation()
	r.dispatchInputEvent(host, nil, inputType)
	return r.vm.ToValue(true)
}

func isFormattableBlockTag(tag string) bool {
	switch tag {
	case "address", "article", "aside", "blockquote", "dd", "div", "dl", "dt",
		"footer", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hgroup",
		"main", "nav", "p", "pre", "section":
		return true
	default:
		return false
	}
}

func (r *Runtime) execCommandFormatBlock(sel *jsSelection, rawTag string) goja.Value {
	tag := strings.ToLower(strings.TrimSpace(rawTag))
	if len(tag) >= 2 && tag[0] == '<' && tag[len(tag)-1] == '>' {
		tag = strings.TrimSpace(tag[1 : len(tag)-1])
	}
	if !isFormattableBlockTag(tag) {
		return r.vm.ToValue(false)
	}
	block, host, ok := r.execCommandBlock(sel)
	if !ok {
		return r.vm.ToValue(false)
	}
	newBlock := host.Doc.NewElement(tag)
	if block == nil || block == host {
		for host.FirstChild != nil {
			newBlock.AppendChild(host.FirstChild)
		}
		host.AppendChild(newBlock)
		rangeInBlock(sel.ranges[0], newBlock, host)
	} else {
		for _, a := range block.Attr {
			newBlock.SetAttribute(a.Name, a.Value)
		}
		for block.FirstChild != nil {
			newBlock.AppendChild(block.FirstChild)
		}
		if block.Parent != nil {
			block.Parent.InsertBefore(newBlock, block)
			block.Parent.RemoveChild(block)
		}
		rangeInBlock(sel.ranges[0], newBlock, host)
	}
	r.notifyMutation()
	r.dispatchInputEvent(host, nil, "formatBlock")
	return r.vm.ToValue(true)
}

func (r *Runtime) execCommandBlock(sel *jsSelection) (*dom.Node, *dom.Node, bool) {
	if sel == nil || len(sel.ranges) == 0 || sel.ranges[0] == nil {
		return nil, nil, false
	}
	ran := sel.ranges[0]
	if ran.start.container == nil || ran.end.container == nil {
		return nil, nil, false
	}
	host := editingHostFor(ran.start.container)
	if host == nil || editingHostFor(ran.end.container) != host {
		return nil, nil, false
	}
	block := nearestEditingBlock(host, ran.start.container)
	if block == nil {
		if ran.start.container == host {
			block = childAt(host, ran.start.offset)
		}
		if !isEditingBlockElement(block) {
			block = nil
		}
	}
	return block, host, true
}

func rangeInBlock(ran *jsRange, block, host *dom.Node) {
	if ran == nil || block == nil || host == nil {
		return
	}
	text := firstEditableTextInSubtree(block, host)
	if text == nil {
		return
	}
	start := rangeBoundary{container: text, offset: 0}
	end := rangeBoundary{container: text, offset: len(characterDataCodeUnits(text))}
	ran.start, ran.end = start, end
}

func (r *Runtime) execCommandList(sel *jsSelection, tag string) goja.Value {
	if sel == nil || len(sel.ranges) == 0 || sel.ranges[0] == nil {
		return r.vm.ToValue(false)
	}
	ran := sel.ranges[0]
	if ran.start.container == nil || ran.end.container == nil {
		return r.vm.ToValue(false)
	}
	host := editingHostFor(ran.start.container)
	if host == nil || editingHostFor(ran.end.container) != host {
		return r.vm.ToValue(false)
	}
	var list *dom.Node
	for child := host.FirstChild; child != nil; child = child.NextSibling {
		if child.Element() && (child.Data == "ol" || child.Data == "ul") {
			list = child
			break
		}
	}
	if list != nil {
		if list.Data == tag {
			return r.vm.ToValue(false)
		}
		replacement := host.Doc.NewElement(tag)
		for child := list.FirstChild; child != nil; {
			next := child.NextSibling
			list.RemoveChild(child)
			replacement.AppendChild(child)
			child = next
		}
		if parent := list.Parent; parent != nil {
			parent.InsertNode(replacement, list)
			parent.RemoveChild(list)
		}
	} else {
		list = host.Doc.NewElement(tag)
		item := host.Doc.NewElement("li")
		for child := host.FirstChild; child != nil; {
			next := child.NextSibling
			host.RemoveChild(child)
			item.AppendChild(child)
			child = next
		}
		list.AppendChild(item)
		host.AppendChild(list)
	}
	r.notifyMutation()
	inputType := "insertUnorderedList"
	if tag == "ol" {
		inputType = "insertOrderedList"
	}
	r.dispatchInputEvent(host, nil, inputType)
	return r.vm.ToValue(true)
}

func (r *Runtime) execCommandInsertHTML(sel *jsSelection, markup string) goja.Value {
	return r.execCommandInsertMarkup(sel, markup, "insertFromPaste")
}

func (r *Runtime) execCommandInsertMarkup(sel *jsSelection, markup, inputType string) goja.Value {
	if sel == nil || len(sel.ranges) == 0 || len(markup) > 1<<20 {
		return r.vm.ToValue(false)
	}
	ran := sel.ranges[0]
	if ran == nil || ran.start.container == nil || ran.end.container == nil {
		return r.vm.ToValue(false)
	}
	start, end := ran.start, ran.end
	if compareBoundaryPoints(start, end) > 0 {
		start, end = end, start
	}
	host := editingHostFor(start.container)
	if host == nil || editingHostFor(end.container) != host || !isAncestorNode(host, start.container) || !isAncestorNode(host, end.container) {
		return r.vm.ToValue(false)
	}
	parsed, err := dom.ParseFragmentBounded(host, markup, dom.ParseLimits{
		Nodes: 1024, Depth: 64, Attributes: 256, AttributeBytes: 4096,
	})
	if err != nil || parsed == nil {
		return r.vm.ToValue(false)
	}
	hasParsedNodes := len(parsed.ChildNodes()) > 0
	deleted := compareBoundaryPoints(start, end) != 0
	if deleted {
		r.jsRangeDeleteContents(ran)
	}
	point := ran.start
	parent, reference, ok := r.insertionPointForBoundary(point)
	if !ok {
		return r.vm.ToValue(false)
	}
	if hasParsedNodes {
		args := []goja.Value{r.wrapNode(parsed)}
		if reference == nil {
			args = append(args, goja.Null())
		} else {
			args = append(args, r.wrapNode(reference))
		}
		r.jsInsertBefore(goja.FunctionCall{This: r.wrapNode(parent), Arguments: args})
		if reference != nil {
			offset := childIndex(parent, reference)
			ran.start = rangeBoundary{container: parent, offset: offset}
		} else {
			ran.start = rangeBoundary{container: parent, offset: nodeChildCount(parent)}
		}
		ran.end = ran.start
	}
	changed := deleted || hasParsedNodes
	if changed {
		r.dispatchInputEvent(host, nil, inputType)
	}
	return r.vm.ToValue(changed)
}

func (r *Runtime) insertionPointForBoundary(point rangeBoundary) (*dom.Node, *dom.Node, bool) {
	if point.container == nil {
		return nil, nil, false
	}
	if point.container.Type != dom.NodeText {
		offset := point.offset
		if offset < 0 {
			offset = 0
		}
		if count := nodeChildCount(point.container); offset > count {
			offset = count
		}
		return point.container, childAt(point.container, offset), true
	}
	text := point.container
	parent := text.Parent
	if parent == nil {
		return nil, nil, false
	}
	units := characterDataCodeUnits(text)
	offset := point.offset
	if offset < 0 {
		offset = 0
	}
	if offset > len(units) {
		offset = len(units)
	}
	if offset == 0 {
		return parent, text, true
	}
	if offset == len(units) {
		return parent, text.NextSibling, true
	}
	left := string(utf16.Decode(units[:offset]))
	right := string(utf16.Decode(units[offset:]))
	r.replaceCharacterData(text, 0, len(units), left)
	rightNode := text.Doc.NewText(right)
	args := []goja.Value{r.wrapNode(rightNode)}
	if text.NextSibling == nil {
		args = append(args, goja.Null())
	} else {
		args = append(args, r.wrapNode(text.NextSibling))
	}
	r.jsInsertBefore(goja.FunctionCall{This: r.wrapNode(parent), Arguments: args})
	return parent, rightNode, true
}

func (r *Runtime) execCommandInsertText(sel *jsSelection, value string) goja.Value {
	return r.execCommandInsertTextWithInputType(sel, value, "insertText", &value, nil)
}

func (r *Runtime) execCommandInsertTextFromPaste(sel *jsSelection, value string, transfer *dom.DataTransfer) goja.Value {
	return r.execCommandInsertTextWithInputType(sel, value, "insertFromPaste", nil, transfer)
}

func (r *Runtime) execCommandInsertTextWithInputType(sel *jsSelection, value, inputType string, eventData *string, transfer *dom.DataTransfer) goja.Value {
	if inputType == "insertText" {
		if result, handled := r.execCommandInsertTextWithTypingStyles(sel, value); handled {
			return result
		}
	}
	selection, ok := selectedTextRange(sel)
	if !ok {
		return r.execCommandInsertTextAcrossNodesWithInputType(sel, value, inputType, eventData, transfer)
	}
	units := characterDataCodeUnits(selection.text)
	start, end := selection.start, selection.end
	if start > len(units) {
		start = len(units)
	}
	if end > len(units) {
		end = len(units)
	}
	inserted := utf16.Encode([]rune(value))
	updated := make([]uint16, 0, len(units)-(end-start)+len(inserted))
	updated = append(updated, units[:start]...)
	updated = append(updated, inserted...)
	updated = append(updated, units[end:]...)
	if unitsEqual(units, updated) {
		return r.vm.ToValue(false)
	}
	setCharacterDataCodeUnits(selection.text, updated)
	cursor := start + len(inserted)
	selection.rangeObj.start = rangeBoundary{container: selection.text, offset: cursor}
	selection.rangeObj.end = selection.rangeObj.start
	r.notifyMutation()
	r.dispatchInputEventWithDataTransfer(selection.host, eventData, inputType, transfer)
	return r.vm.ToValue(true)
}

func (r *Runtime) execCommandInsertTextAcrossNodes(sel *jsSelection, value string) goja.Value {
	data := value
	return r.execCommandInsertTextAcrossNodesWithInputType(sel, value, "", &data, nil)
}

func (r *Runtime) execCommandInsertTextAcrossNodesWithInputType(sel *jsSelection, value, requestedInputType string, requestedData *string, transfer *dom.DataTransfer) goja.Value {
	if requestedInputType == "insertText" {
		if result, handled := r.execCommandInsertTextWithTypingStyles(sel, value); handled {
			return result
		}
	}
	if sel == nil || len(sel.ranges) == 0 {
		return r.vm.ToValue(false)
	}
	ran := sel.ranges[0]
	if ran.start.container == nil || ran.end.container == nil {
		return r.vm.ToValue(false)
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
	deleted := compareBoundaryPoints(start, end) != 0
	startBlock := nearestEditingBlock(host, start.container)
	endBlock := nearestEditingBlock(host, end.container)
	horizontalRuleParent, horizontalRuleOffset := selectedHorizontalRulePosition(host, start, end)
	tableCellsHandled := deleted && requestedInputType == "insertText" && deleteTableCellSelection(r, ran, start, end, host, requestedInputType)
	var selectedCells []selectedCellPlaceholder
	if !tableCellsHandled {
		selectedCells = selectedTableCellPlaceholders(host, start, end)
	}
	if deleted {
		if !tableCellsHandled {
			r.jsRangeDeleteContents(ran)
			restoreSelectedTableCellPlaceholders(r, selectedCells)
		}
		if horizontalRuleParent != nil {
			trimHorizontalRuleBoundaryWhitespace(r, horizontalRuleParent, horizontalRuleOffset)
		}
		if !tableCellsHandled {
			mergedInlineBeforeBlock := endBlock != nil && boundaryAtEditingBlockStart(host, endBlock, end) &&
				(mergeInlineBeforeListItem(r, start, endBlock, end, host) || mergeInlineBeforeBlock(r, start, endBlock, host))
			mergedInlineAfterBlock := !mergedInlineBeforeBlock && startBlock != nil &&
				boundaryAtEditingBlockEnd(host, startBlock, start) && mergeInlineAfterBlock(r, startBlock, start, end, host)
			mergedInlineAfterListItem := !mergedInlineBeforeBlock && !mergedInlineAfterBlock && startBlock != nil &&
				startBlock.Element() && strings.EqualFold(startBlock.Data, "li") && boundaryAtEditingBlockEnd(host, startBlock, start) &&
				mergeInlineAfterListItem(r, startBlock, start, end, host)
			if !mergedInlineBeforeBlock && !mergedInlineAfterBlock && !mergedInlineAfterListItem && startBlock != nil && endBlock != nil && startBlock != endBlock {
				mergeAdjacentEditingBlocks(r, startBlock, endBlock, host)
			}
		}
	}
	boundary := ran.start
	if start.container.Type == dom.NodeText {
		boundary = rangeBoundary{container: start.container, offset: start.offset}
		if boundary.offset > len(characterDataCodeUnits(start.container)) {
			boundary.offset = len(characterDataCodeUnits(start.container))
		}
	}
	inserted := utf16.Encode([]rune(value))
	if len(inserted) == 0 && !deleted {
		return r.vm.ToValue(false)
	}
	if boundary.container == nil {
		return r.vm.ToValue(false)
	}
	if boundary.container.Type == dom.NodeText {
		units := characterDataCodeUnits(boundary.container)
		offset := boundary.offset
		if offset < 0 {
			offset = 0
		}
		if offset > len(units) {
			offset = len(units)
		}
		updated := make([]uint16, 0, len(units)+len(inserted))
		updated = append(updated, units[:offset]...)
		updated = append(updated, inserted...)
		updated = append(updated, units[offset:]...)
		setCharacterDataCodeUnits(boundary.container, updated)
		boundary = rangeBoundary{container: boundary.container, offset: offset + len(inserted)}
	} else {
		if boundary.container.Doc == nil {
			return r.vm.ToValue(false)
		}
		text := boundary.container.Doc.NewText(string(utf16.Decode(inserted)))
		index := boundary.offset
		if index < 0 {
			index = 0
		}
		if index > nodeChildCount(boundary.container) {
			index = nodeChildCount(boundary.container)
		}
		boundary.container.InsertNode(text, childAt(boundary.container, index))
		boundary = rangeBoundary{container: text, offset: len(inserted)}
	}
	ran.start, ran.end = boundary, boundary
	if len(inserted) > 0 {
		r.notifyMutation()
	}
	if deleted || len(inserted) > 0 {
		inputType := requestedInputType
		inputData := requestedData
		if inputType == "" {
			inputType = "deleteContentBackward"
			inputData = nil
			if len(inserted) > 0 {
				inputType = "insertText"
				if deleted {
					inputType = "insertReplacementText"
				}
				inputData = &value
			}
		}
		r.dispatchInputEventWithDataTransfer(host, inputData, inputType, transfer)
		return r.vm.ToValue(true)
	}
	return r.vm.ToValue(false)
}

func (r *Runtime) execCommandFormat(sel *jsSelection, tag string) goja.Value {
	selection, ok := selectedTextRange(sel)
	if !ok {
		return r.execCommandFormatAcrossNodes(sel, tag)
	}
	if selection.start == selection.end {
		return r.execCommandToggleTypingStyle(sel.ranges[0], tag)
	}
	if selection.text.Parent == nil || selection.text.Doc == nil {
		return r.vm.ToValue(false)
	}
	units := characterDataCodeUnits(selection.text)
	prefix := string(utf16.Decode(units[:selection.start]))
	suffix := string(utf16.Decode(units[selection.end:]))
	parent := selection.text.Parent
	opposite := ""
	if tag == "sub" {
		opposite = "sup"
	} else if tag == "sup" {
		opposite = "sub"
	}
	if opposite != "" && parent != nil && parent.Element() && parent.Data == opposite && parent.Parent != nil && prefix == "" && suffix == "" && parent.FirstChild == selection.text && parent.LastChild == selection.text {
		outer := parent.Parent
		replacement := selection.text.Doc.NewElement(tag)
		replacement.AppendChild(selection.text)
		outer.InsertNode(replacement, parent)
		outer.RemoveChild(parent)
		selection.rangeObj.start = rangeBoundary{container: selection.text, offset: 0}
		selection.rangeObj.end = rangeBoundary{container: selection.text, offset: len(units)}
		r.notifyMutation()
		r.dispatchInputEvent(selection.host, nil, editingFormatInputType(tag))
		return r.vm.ToValue(true)
	}
	index := childIndex(parent, selection.text)
	parent.RemoveChild(selection.text)
	if prefix != "" {
		parent.InsertNode(selection.text.Doc.NewText(prefix), childAt(parent, index))
		index++
	}
	setCharacterDataCodeUnits(selection.text, units[selection.start:selection.end])
	wrapper := selection.text.Doc.NewElement(tag)
	wrapper.AppendChild(selection.text)
	parent.InsertNode(wrapper, childAt(parent, index))
	index++
	if suffix != "" {
		parent.InsertNode(selection.text.Doc.NewText(suffix), childAt(parent, index))
	}
	selection.rangeObj.start = rangeBoundary{container: selection.text, offset: 0}
	selection.rangeObj.end = rangeBoundary{container: selection.text, offset: selection.end - selection.start}
	r.notifyMutation()
	r.dispatchInputEvent(selection.host, nil, editingFormatInputType(tag))
	return r.vm.ToValue(true)
}

func (r *Runtime) execCommandFormatAcrossNodes(sel *jsSelection, tag string) goja.Value {
	if sel == nil || len(sel.ranges) == 0 {
		return r.vm.ToValue(false)
	}
	ran := sel.ranges[0]
	if ran.start.container == nil || ran.end.container == nil {
		return r.vm.ToValue(false)
	}
	start, end := ran.start, ran.end
	if compareBoundaryPoints(start, end) > 0 {
		start, end = end, start
	}
	if compareBoundaryPoints(start, end) == 0 {
		return r.execCommandToggleTypingStyle(ran, tag)
	}
	host := editingHostFor(start.container)
	if host == nil || editingHostFor(end.container) != host ||
		!isAncestorNode(host, start.container) || !isAncestorNode(host, end.container) {
		return r.vm.ToValue(false)
	}
	textNodes := make([]*dom.Node, 0)
	var collect func(*dom.Node)
	collect = func(node *dom.Node) {
		if node == nil || (node != host && editingHostFor(node) != host) {
			return
		}
		if node.Type == dom.NodeText {
			textNodes = append(textNodes, node)
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			collect(child)
		}
	}
	collect(host)
	var firstSelected, lastSelected *dom.Node
	for _, text := range textNodes {
		units := characterDataCodeUnits(text)
		textStart := rangeBoundary{container: text, offset: 0}
		textEnd := rangeBoundary{container: text, offset: len(units)}
		if compareBoundaryPoints(textEnd, start) <= 0 || compareBoundaryPoints(textStart, end) >= 0 {
			continue
		}
		from, to := 0, len(units)
		if text == start.container {
			from = start.offset
		}
		if text == end.container {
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
		if from == to || text.Parent == nil || text.Doc == nil {
			continue
		}
		parent := text.Parent
		index := childIndex(parent, text)
		prefix := string(utf16.Decode(units[:from]))
		suffix := string(utf16.Decode(units[to:]))
		parent.RemoveChild(text)
		if prefix != "" {
			parent.InsertNode(text.Doc.NewText(prefix), childAt(parent, index))
			index++
		}
		setCharacterDataCodeUnits(text, units[from:to])
		wrapper := text.Doc.NewElement(tag)
		wrapper.AppendChild(text)
		parent.InsertNode(wrapper, childAt(parent, index))
		index++
		if suffix != "" {
			parent.InsertNode(text.Doc.NewText(suffix), childAt(parent, index))
		}
		if firstSelected == nil {
			firstSelected = text
		}
		lastSelected = text
	}
	if firstSelected == nil || lastSelected == nil {
		return r.vm.ToValue(false)
	}
	ran.start = rangeBoundary{container: firstSelected, offset: 0}
	ran.end = rangeBoundary{container: lastSelected, offset: len(characterDataCodeUnits(lastSelected))}
	r.notifyMutation()
	r.dispatchInputEvent(host, nil, editingFormatInputType(tag))
	return r.vm.ToValue(true)
}

type execCommandTypingStyle struct {
	enabled bool
	node    *dom.Node
	offset  int
}

func editingFormatInputType(tag string) string {
	switch tag {
	case "b":
		return "formatBold"
	case "i":
		return "formatItalic"
	case "u":
		return "formatUnderline"
	case "strike":
		return "formatStrikeThrough"
	case "sup":
		return "formatSuperscript"
	case "sub":
		return "formatSubscript"
	default:
		return "formatBlock"
	}
}

func (r *Runtime) execCommandToggleTypingStyle(ran *jsRange, tag string) goja.Value {
	if ran == nil || ran.start.container == nil || ran.end.container == nil ||
		compareBoundaryPoints(ran.start, ran.end) != 0 {
		return r.vm.ToValue(false)
	}
	host := editingHostFor(ran.start.container)
	if host == nil || !isAncestorNode(host, ran.start.container) || ran.start.container.Doc == nil {
		return r.vm.ToValue(false)
	}
	doc := ran.start.container.Doc
	if r.execCommandTypingStyles == nil {
		r.execCommandTypingStyles = make(map[*dom.Document]map[string]execCommandTypingStyle)
	}
	states := r.execCommandTypingStyles[doc]
	if states == nil {
		states = make(map[string]execCommandTypingStyle)
		r.execCommandTypingStyles[doc] = states
	}
	state, known := states[tag]
	enabled := !hasEditingFormatAncestor(ran.start.container, host, tag)
	if known && state.node == ran.start.container && state.offset == ran.start.offset {
		enabled = !state.enabled
	}
	states[tag] = execCommandTypingStyle{enabled: enabled, node: ran.start.container, offset: ran.start.offset}
	return r.vm.ToValue(true)
}

func hasEditingFormatAncestor(node, host *dom.Node, tag string) bool {
	for current := node; current != nil; current = current.Parent {
		if current.Element() && editingFormatTagMatches(current.Data, tag) {
			return true
		}
		if current == host {
			break
		}
	}
	return false
}

func editingFormatTagMatches(name, command string) bool {
	switch command {
	case "b":
		return name == "b" || name == "strong"
	case "i":
		return name == "i" || name == "em"
	case "u":
		return name == "u"
	default:
		return name == command
	}
}

func editingFormatCommandTag(command string) string {
	switch strings.ToLower(strings.TrimSpace(command)) {
	case "bold":
		return "b"
	case "italic":
		return "i"
	case "underline":
		return "u"
	default:
		return ""
	}
}

func (r *Runtime) queryEditingFormatState(doc *dom.Document, command string) (bool, bool) {
	tag := editingFormatCommandTag(command)
	if doc == nil || tag == "" {
		return false, false
	}
	sel := r.selectionForDocument(doc)
	if sel == nil || len(sel.ranges) == 0 {
		return false, false
	}
	ran := sel.ranges[0]
	if ran.start.container == nil || ran.end.container == nil {
		return false, false
	}
	start, end := ran.start, ran.end
	if compareBoundaryPoints(start, end) > 0 {
		start, end = end, start
	}
	if compareBoundaryPoints(start, end) == 0 {
		if states := r.execCommandTypingStyles[doc]; states != nil {
			if state, ok := states[tag]; ok && state.node == start.container && state.offset == start.offset {
				return state.enabled, false
			}
		}
		return hasEditingFormatAncestor(start.container, editingHostFor(start.container), tag), false
	}
	host := editingHostFor(start.container)
	if host == nil || editingHostFor(end.container) != host {
		return false, false
	}
	selected, formatted := 0, 0
	var visit func(*dom.Node)
	visit = func(node *dom.Node) {
		if node == nil || (node != host && editingHostFor(node) != host) {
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
			if from == to {
				return
			}
			selected++
			if hasEditingFormatAncestor(node, host, tag) {
				formatted++
			}
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(host)
	if selected == 0 || formatted == 0 {
		return false, false
	}
	if formatted != selected {
		return false, true
	}
	return true, false
}

func (r *Runtime) execCommandInsertTextWithTypingStyles(sel *jsSelection, value string) (goja.Value, bool) {
	if sel == nil || len(sel.ranges) == 0 {
		return nil, false
	}
	ran := sel.ranges[0]
	if ran.start.container == nil || ran.end.container == nil ||
		compareBoundaryPoints(ran.start, ran.end) != 0 {
		return nil, false
	}
	text := ran.start.container
	host := editingHostFor(text)
	if host == nil || !isAncestorNode(host, text) || text.Parent == nil || text.Doc == nil {
		return nil, false
	}
	states := r.execCommandTypingStyles[text.Doc]
	if len(states) == 0 {
		return nil, false
	}
	var active, disabled []string
	for _, tag := range []string{"b", "i", "u"} {
		state, known := states[tag]
		if !known {
			if hasEditingFormatAncestor(text, host, tag) {
				active = append(active, tag)
			}
			continue
		}
		if state.enabled {
			if !hasEditingFormatAncestor(text, host, tag) {
				active = append(active, tag)
			}
		} else if hasEditingFormatAncestor(text, host, tag) {
			disabled = append(disabled, tag)
		}
	}
	if len(active) == 0 && len(disabled) == 0 {
		return nil, false
	}
	if text.Type != dom.NodeText {
		if len(active) == 0 || len(disabled) != 0 || text.Doc == nil || !text.Element() {
			return nil, false
		}
		insertedUnits := utf16.Encode([]rune(value))
		if len(insertedUnits) == 0 {
			return r.vm.ToValue(false), true
		}
		inserted := text.Doc.NewText(string(utf16.Decode(insertedUnits)))
		var wrapper *dom.Node = inserted
		for _, tag := range active {
			outer := newEditingFormatWrapper(text.Doc, text, host, tag)
			outer.AppendChild(wrapper)
			wrapper = outer
		}
		index := ran.start.offset
		if index < 0 {
			index = 0
		}
		if index > nodeChildCount(text) {
			index = nodeChildCount(text)
		}
		text.InsertNode(wrapper, childAt(text, index))
		ran.start = rangeBoundary{container: inserted, offset: len(insertedUnits)}
		ran.end = ran.start
		r.notifyMutation()
		inputData := value
		r.dispatchInputEvent(host, &inputData, "insertText")
		return r.vm.ToValue(true), true
	}
	units := characterDataCodeUnits(text)
	offset := ran.start.offset
	if offset < 0 {
		offset = 0
	}
	if offset > len(units) {
		offset = len(units)
	}
	insertedUnits := utf16.Encode([]rune(value))
	if len(insertedUnits) == 0 {
		return r.vm.ToValue(false), true
	}

	if len(disabled) > 0 {
		target := editingFormatAncestor(text, host, disabled[0])
		if target == nil || target == host || target.Parent == nil {
			return nil, false
		}
		inserted := text.Doc.NewText(string(utf16.Decode(insertedUnits)))
		var wrapper *dom.Node = inserted
		for _, tag := range active {
			existing := editingFormatAncestor(text, host, tag)
			if existing != nil && !isAncestorNode(target, existing) {
				continue
			}
			outer := newEditingFormatWrapper(text.Doc, text, host, tag)
			outer.AppendChild(wrapper)
			wrapper = outer
		}
		if !splitTextOutOfFormattingAncestor(text, target, offset) {
			return nil, false
		}
		formatParent := target.Parent
		formatParent.InsertNode(wrapper, target.NextSibling)
		ran.start = rangeBoundary{container: inserted, offset: len(insertedUnits)}
		ran.end = ran.start
		r.notifyMutation()
		inputData := value
		r.dispatchInputEvent(host, &inputData, "insertText")
		return r.vm.ToValue(true), true
	}

	parent := text.Parent
	index := childIndex(parent, text)
	prefix := units[:offset]
	suffix := units[offset:]
	parent.RemoveChild(text)
	if len(prefix) > 0 {
		parent.InsertNode(text.Doc.NewText(string(utf16.Decode(prefix))), childAt(parent, index))
		index++
	}
	inserted := text.Doc.NewText(string(utf16.Decode(insertedUnits)))
	var wrapper *dom.Node = inserted
	for _, tag := range active {
		outer := newEditingFormatWrapper(text.Doc, text, host, tag)
		outer.AppendChild(wrapper)
		wrapper = outer
	}
	parent.InsertNode(wrapper, childAt(parent, index))
	if len(suffix) > 0 {
		parent.InsertNode(text.Doc.NewText(string(utf16.Decode(suffix))), childAt(parent, index+1))
	}
	ran.start = rangeBoundary{container: inserted, offset: len(insertedUnits)}
	ran.end = ran.start
	r.notifyMutation()
	inputData := value
	r.dispatchInputEvent(host, &inputData, "insertText")
	return r.vm.ToValue(true), true
}

func newEditingFormatWrapper(doc *dom.Document, context, host *dom.Node, tag string) *dom.Node {
	if existing := editingFormatAncestor(context, host, tag); existing != nil {
		clone := existing.CloneNode(false)
		clone.RemoveAttribute("id")
		return clone
	}
	return doc.NewElement(tag)
}

func editingFormatAncestor(node, host *dom.Node, tag string) *dom.Node {
	for current := node; current != nil; current = current.Parent {
		if current.Element() && editingFormatTagMatches(current.Data, tag) {
			return current
		}
		if current == host {
			break
		}
	}
	return nil
}

func splitTextOutOfFormattingAncestor(text, target *dom.Node, offset int) bool {
	if text == nil || target == nil || text.Type != dom.NodeText || text.Parent == nil ||
		target.Parent == nil || text.Doc == nil {
		return false
	}
	type splitLevel struct {
		node      *dom.Node
		following []*dom.Node
	}
	var levels []splitLevel
	child := text
	for current := text.Parent; current != nil; current = current.Parent {
		if current.Type != dom.NodeElement || child.Parent != current {
			return false
		}
		level := splitLevel{node: current}
		for sibling := child.NextSibling; sibling != nil; sibling = sibling.NextSibling {
			level.following = append(level.following, sibling)
		}
		levels = append(levels, level)
		if current == target {
			break
		}
		child = current
	}
	if len(levels) == 0 || levels[len(levels)-1].node != target {
		return false
	}
	units := characterDataCodeUnits(text)
	if offset < 0 {
		offset = 0
	}
	if offset > len(units) {
		offset = len(units)
	}
	prefix, trailingText := units[:offset], units[offset:]
	if len(prefix) > 0 {
		setCharacterDataCodeUnits(text, prefix)
	} else {
		text.Parent.RemoveChild(text)
	}
	var suffix *dom.Node
	if len(trailingText) > 0 {
		suffix = text.Doc.NewText(string(utf16.Decode(trailingText)))
	}
	for _, level := range levels {
		clone := level.node.CloneNode(false)
		clone.RemoveAttribute("id")
		if suffix != nil {
			clone.AppendChild(suffix)
		}
		for _, sibling := range level.following {
			if sibling.Parent == level.node {
				level.node.RemoveChild(sibling)
				clone.AppendChild(sibling)
			}
		}
		suffix = nil
		if clone.FirstChild != nil {
			parent := level.node.Parent
			if parent == nil {
				return false
			}
			parent.InsertNode(clone, level.node.NextSibling)
			suffix = clone
		}
	}
	return target.Parent != nil
}
