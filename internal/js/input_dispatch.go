package js

import (
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) DispatchTrustedInputEvent(target *dom.Node, data *string, inputType string) bool {
	return r.DispatchTrustedBeforeInputEvent(target, data, inputType, false, true)
}

func (r *Runtime) inputTargetRangesForTree(ranges []dom.StaticRange, currentTarget *dom.Node) []dom.StaticRange {
	if currentTarget == nil || len(ranges) == 0 {
		return ranges
	}
	rootFor := func(node *dom.Node) any {
		if shadow := r.shadowRootContainingNode(node); shadow != nil {
			return shadow
		}
		if node != nil && node.Doc != nil {
			return node.Doc
		}
		for node != nil && node.Parent != nil {
			node = node.Parent
		}
		return node
	}
	currentShadowRoot := r.shadowRootContainingNode(currentTarget)
	currentRoot := rootFor(currentTarget)
	filtered := make([]dom.StaticRange, 0, len(ranges))
	for _, ran := range ranges {
		if ran.StartContainer == nil || ran.EndContainer == nil {
			continue
		}
		startRoot, endRoot := rootFor(ran.StartContainer), rootFor(ran.EndContainer)
		startShadowRoot := r.shadowRootContainingNode(ran.StartContainer)
		endShadowRoot := r.shadowRootContainingNode(ran.EndContainer)
		if startRoot == currentRoot && endRoot == currentRoot && startShadowRoot == currentShadowRoot && endShadowRoot == currentShadowRoot {
			filtered = append(filtered, ran)
		}
	}
	return filtered
}

func (r *Runtime) inputTargetRangesForShadowRoot(ranges []dom.StaticRange, currentRoot *dom.ShadowRoot) []dom.StaticRange {
	filtered := make([]dom.StaticRange, 0, len(ranges))
	for _, ran := range ranges {
		if ran.StartContainer != nil && ran.EndContainer != nil &&
			r.shadowRootContainingNode(ran.StartContainer) == currentRoot &&
			r.shadowRootContainingNode(ran.EndContainer) == currentRoot {
			filtered = append(filtered, ran)
		}
	}
	return filtered
}

func (r *Runtime) DispatchTrustedBeforeInputEvent(target *dom.Node, data *string, inputType string, isComposing, cancelable bool) bool {
	return r.DispatchTrustedBeforeInputEventWithDataTransfer(target, data, inputType, isComposing, cancelable, nil)
}

func (r *Runtime) DispatchTrustedBeforeInputEventWithDataTransfer(target *dom.Node, data *string, inputType string, isComposing, cancelable bool, dataTransfer *dom.DataTransfer) bool {
	if target == nil {
		return false
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return false
	}
	event := dom.NewTrustedInputEvent("beforeinput", true, cancelable, data, inputType, isComposing)
	event.DataTransfer = dataTransfer
	if dom.IsContentEditable(target) {
		if selection := r.selectionForDocument(target.Doc); selection != nil {
			hasTableCellSelection := false
			if len(selection.ranges) > 1 {
				for _, ran := range selection.ranges {
					if selectedTableCellRange(ran) {
						hasTableCellSelection = true
						break
					}
				}
			}
			for _, ran := range selection.ranges {
				if ran != nil && ran.start.container != nil && ran.end.container != nil {
					if hasTableCellSelection && !selectedTableCellRange(ran) {
						continue
					}
					tracked := &jsRange{start: ran.start, end: ran.end}
					if compareBoundaryPoints(tracked.start, tracked.end) == 0 {
						if start, end, ok := r.deletionTargetRange(target, tracked, inputType); ok {
							if inputType == "deleteContentForward" {
								end = preLineForwardDeleteTargetEnd(r, target, start, end)
							}
							tracked.start, tracked.end = start, end
						}
					} else {
						startHost := editingHostFor(tracked.start.container)
						endHost := editingHostFor(tracked.end.container)
						if startHost == nil || startHost != endHost {
							continue
						}
						if start, end, ok := textChildTargetRange(tracked); ok {
							tracked.start, tracked.end = start, end
						} else if start, end, ok := nonEditableListTargetRange(tracked); ok {
							tracked.start, tracked.end = start, end
						} else if start, end, ok := listItemTextTargetRange(tracked); ok {
							tracked.start, tracked.end = start, end
						} else if start, end, ok := nestedListTextTargetRange(tracked); ok {
							tracked.start, tracked.end = start, end
						} else if start, end, ok := listItemTextBoundaryTargetRange(target, tracked); ok {
							tracked.start, tracked.end = start, end
						} else if start, end, ok := singleDefinitionListSelectionTargetRange(target, tracked); ok {
							tracked.start, tracked.end = start, end
						} else if start, end, ok := normalizeEditingTargetRange(target, tracked); ok {
							tracked.start, tracked.end = start, end
						}
					}
					event.TargetRanges = append(event.TargetRanges, dom.StaticRange{
						StartContainer: tracked.start.container, StartOffset: tracked.start.offset,
						EndContainer: tracked.end.container, EndOffset: tracked.end.offset,
					})
				}
			}
		}
	}
	return r.dispatchWithWindowStep(target, &event.Event)
}

func selectedSingleTableCellRange(ran *jsRange) bool {
	if ran == nil || ran.start.container == nil || ran.start.container != ran.end.container ||
		!ran.start.container.Element() || ran.end.offset != ran.start.offset+1 {
		return false
	}
	parent := ran.start.container
	if !strings.EqualFold(parent.Data, "tr") {
		return false
	}
	cell := childAt(parent, ran.start.offset)
	return cell != nil && cell.Element() && (strings.EqualFold(cell.Data, "td") || strings.EqualFold(cell.Data, "th"))
}

func selectedTableCellRange(ran *jsRange) bool {
	if selectedSingleTableCellRange(ran) {
		return true
	}
	if ran == nil || ran.start.container == nil || ran.end.container == nil || compareBoundaryPoints(ran.start, ran.end) == 0 {
		return false
	}
	cellAncestor := func(node *dom.Node) *dom.Node {
		for current := node; current != nil; current = current.Parent {
			if current.Element() && (strings.EqualFold(current.Data, "td") || strings.EqualFold(current.Data, "th")) {
				return current
			}
		}
		return nil
	}
	cell := cellAncestor(ran.start.container)
	return cell != nil && cellAncestor(ran.end.container) == cell
}

func preLineForwardDeleteTargetEnd(r *Runtime, host *dom.Node, start, end rangeBoundary) rangeBoundary {
	if r == nil || host == nil || start.container == nil || start.container != end.container || start.container.Type != dom.NodeText {
		return end
	}
	block := nearestEditingBlock(host, start.container)
	if block == nil || strings.ToLower(strings.TrimSpace(r.computedValues(block)["white-space"])) != "pre-line" {
		return end
	}
	units := characterDataCodeUnits(start.container)
	if start.offset < 0 || end.offset <= start.offset || end.offset > len(units) || end.offset == len(units) || units[end.offset-1] != '\n' {
		return end
	}
	for index := start.offset + 1; index < end.offset; index++ {
		if units[index] == '\n' && isHTMLSpaceCodeUnit(units[index-1]) && units[index-1] != '\n' {
			end.offset++
			return end
		}
	}
	return end
}

func (r *Runtime) DispatchTrustedInput(target *dom.Node, data *string, inputType string, isComposing bool) bool {
	if target == nil {
		return false
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return false
	}
	if target.Data == "input" || target.Data == "textarea" {
		target.ValueChangedByUser = true
	}
	r.RefreshInputPatternMismatch(target)
	event := dom.NewTrustedInputEvent("input", true, false, data, inputType, isComposing)
	dispatched := r.dispatchWithWindowStep(target, &event.Event)
	if dispatched && target.Element() && (target.DataAtom == dom.AtomInput || target.DataAtom == dom.AtomTextarea) {
		r.revealNodeNearest(target)
	}
	return dispatched
}

func (r *Runtime) DispatchTrustedClipboardEvent(target *dom.Node, typ string, data *dom.DataTransfer) bool {
	if target == nil {
		return false
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return false
	}
	event := dom.NewTrustedClipboardEvent(typ, true, true, data)
	return r.dispatchWithWindowStep(target, &event.Event)
}

func (r *Runtime) DispatchTrustedCompositionEvent(target *dom.Node, typ, data string) bool {
	if target == nil {
		return false
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return false
	}
	event := dom.NewTrustedCompositionEvent(typ, true, true, data)
	return r.dispatchWithWindowStep(target, &event.Event)
}

func (r *Runtime) ReplaceCompositionText(target *dom.Node, nodeID dom.NodeID, offset int, oldText, newText string) bool {
	if target == nil || target.Doc == nil || offset < 0 {
		return false
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return false
	}
	var textNode *dom.Node
	var find func(*dom.Node)
	find = func(n *dom.Node) {
		if n == nil || textNode != nil {
			return
		}
		if n.ID == nodeID && n.Text() {
			textNode = n
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			find(child)
		}
	}
	find(target)
	if textNode == nil {
		return false
	}
	units := characterDataCodeUnits(textNode)
	oldUnits := utf16.Encode([]rune(oldText))
	if offset > len(units) || len(oldUnits) > len(units)-offset || !unitsEqual(units[offset:offset+len(oldUnits)], oldUnits) {
		return false
	}
	newUnits := utf16.Encode([]rune(newText))
	r.replaceCharacterDataUnits(textNode, offset, len(oldUnits), newUnits)
	selection := r.selectionForDocument(target.Doc)
	if selection != nil {
		if len(selection.ranges) == 0 {
			ran := &jsRange{}
			r.registerLiveRange(ran)
			selection.ranges = append(selection.ranges, ran)
		}
		caret := rangeBoundary{container: textNode, offset: offset + len(newUnits)}
		selection.ranges[0].start = caret
		selection.ranges[0].end = caret
		selection.ranges = selection.ranges[:1]
	}
	return true
}

func (r *Runtime) EvaluateUserInput(expr, inputType string) (string, error) {
	r.userInput = true
	r.userInputType = inputType
	defer func() {
		r.userInput = false
		r.userInputType = ""
	}()
	return r.Evaluate(expr)
}

func (r *Runtime) dispatchInputEvent(target *dom.Node, data *string, inputType string) {
	r.dispatchInputEventWithDataTransfer(target, data, inputType, nil)
}

func (r *Runtime) dispatchInputEventWithDataTransfer(target *dom.Node, data *string, inputType string, transfer *dom.DataTransfer) {
	if target == nil {
		return
	}
	var event *dom.InputEvent
	if r.userInput {
		r.userInput = false
		if r.userInputType != "" {
			inputType = r.userInputType
		}
		event = dom.NewTrustedInputEvent("input", true, false, data, inputType, false)
	} else {
		event = dom.NewInputEvent("input", true, false, data, inputType, false)
	}
	event.DataTransfer = transfer
	dom.DispatchEvent(target, &event.Event)
}

func eventPorts(value goja.Value, vm *goja.Runtime) []any {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil
	}
	array := value.ToObject(vm)
	length := int(array.Get("length").ToInteger())
	if length <= 0 || length > 1024 {
		return nil
	}
	ports := make([]any, length)
	for i := range ports {
		ports[i] = array.Get(fmt.Sprint(i))
	}
	return ports
}

func (r *Runtime) jsToString(v goja.Value) string {
	if v == nil {
		return ""
	}
	fn, ok := goja.AssertFunction(r.vm.Get("String"))
	if !ok {
		return v.String()
	}
	res, err := fn(goja.Undefined(), v)
	if err != nil {
		panic(err)
	}
	return res.String()
}
