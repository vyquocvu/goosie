package js

import (
	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type rangeBoundary struct {
	container *dom.Node
	offset    int
}

type jsRange struct {
	start rangeBoundary
	end   rangeBoundary
}

func (r *Runtime) setupRange() {
	if r.domDoc == nil {
		return
	}
	r.installStaticRangeConstructor()
	rangeProto := r.vm.NewObject()
	constructor, ok := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		return r.jsCreateRangeForDocument(r.domDoc)
	}).(*goja.Object)
	if ok {
		_ = constructor.Set("prototype", rangeProto)
		_ = rangeProto.Set("constructor", constructor)
		for name, value := range map[string]int{
			"START_TO_START": 0, "START_TO_END": 1, "END_TO_END": 2, "END_TO_START": 3,
		} {
			_ = constructor.Set(name, value)
			_ = rangeProto.Set(name, value)
		}
		_ = r.vm.Set("Range", constructor)
		_ = rangeProto.Set("cloneContents", func(call goja.FunctionCall) goja.Value {
			obj, _ := call.This.(*goja.Object)
			return r.jsRangeCloneContents(r.rangeFromThis(obj))
		})
	}

	doc := r.docObj()

	_ = doc.Set("createRange", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateRange()
	})
}

func (r *Runtime) jsCreateRange() *goja.Object {
	return r.jsCreateRangeForDocument(r.domDoc)
}

func (r *Runtime) jsCreateRangeForDocument(doc *dom.Document) *goja.Object {
	if doc == nil {
		return r.vm.NewObject()
	}
	ran := &jsRange{
		start: rangeBoundary{container: &doc.Node, offset: 0},
		end:   rangeBoundary{container: &doc.Node, offset: 0},
	}
	r.registerLiveRange(ran)
	obj := r.vm.NewObject()
	if constructor := r.vm.Get("Range"); constructor != nil && !goja.IsUndefined(constructor) {
		if proto := constructor.ToObject(r.vm).Get("prototype"); proto != nil {
			if prototype, ok := proto.(*goja.Object); ok {
				_ = obj.SetPrototype(prototype)
			}
		}
	}
	_ = obj.Set("__range__", ran)
	r.installRangeMethods(obj, ran)
	return obj
}

func (r *Runtime) rangeFromThis(obj *goja.Object) *jsRange {
	if obj == nil {
		return nil
	}
	if ran := getRange(obj); ran != nil {
		return ran
	}
	for _, rt := range r.allRealms() {
		if source := rt.iframeImportedParentValues[obj]; source != nil {
			if ran := getRange(source); ran != nil {
				return ran
			}
		}
		if original, ok := rt.iframeParentObjects[obj].(*goja.Object); ok && original != nil {
			if ran := getRange(original); ran != nil {
				return ran
			}
		}
	}
	if realm := r.importedObjectRealm(obj); realm != nil && realm != r {
		return getRange(obj)
	}
	return nil
}

func getRange(obj *goja.Object) *jsRange {
	if obj == nil {
		return nil
	}
	v := obj.Get("__range__")
	if v == nil || goja.IsUndefined(v) {
		return nil
	}
	if exp := v.Export(); exp != nil {
		if ran, ok := exp.(*jsRange); ok {
			return ran
		}
	}
	return nil
}

func (r *Runtime) installRangeMethods(obj *goja.Object, ran *jsRange) {
	_ = obj.Set("__getStartContainer__", func() goja.Value {
		return r.wrapNode(ran.start.container)
	})
	_ = obj.Set("__getStartOffset__", func() int {
		return ran.start.offset
	})
	_ = obj.Set("__getEndContainer__", func() goja.Value {
		return r.wrapNode(ran.end.container)
	})
	_ = obj.Set("__getEndOffset__", func() int {
		return ran.end.offset
	})
	_ = obj.Set("__getCollapsed__", func() bool {
		return ran.start.container == ran.end.container && ran.start.offset == ran.end.offset
	})
	_ = obj.Set("__getCommonAncestorContainer__", func() goja.Value {
		return r.wrapNode(commonAncestor(ran.start.container, ran.end.container))
	})

	_ = obj.Set("setStart", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeSetStart(call, ran)
	})
	_ = obj.Set("setEnd", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeSetEnd(call, ran)
	})
	_ = obj.Set("setStartBefore", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeSetStartBefore(call, ran)
	})
	_ = obj.Set("setStartAfter", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeSetStartAfter(call, ran)
	})
	_ = obj.Set("setEndBefore", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeSetEndBefore(call, ran)
	})
	_ = obj.Set("setEndAfter", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeSetEndAfter(call, ran)
	})
	_ = obj.Set("collapse", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeCollapse(call, ran)
	})
	_ = obj.Set("selectNode", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeSelectNode(call, ran)
	})
	_ = obj.Set("selectNodeContents", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeSelectNodeContents(call, ran)
	})
	_ = obj.Set("cloneRange", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeCloneRange(ran)
	})
	_ = obj.Set("detach", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	_ = obj.Set("deleteContents", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeDeleteContents(ran)
	})
	_ = obj.Set("extractContents", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeExtractContents(ran)
	})
	_ = obj.Set("cloneContents", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeCloneContents(ran)
	})
	_ = obj.Set("createContextualFragment", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeCreateContextualFragment(call, ran)
	})
	_ = obj.Set("insertNode", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeInsertNode(call, ran)
	})
	_ = obj.Set("surroundContents", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeSurroundContents(call, ran)
	})
	_ = obj.Set("compareBoundaryPoints", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeCompareBoundaryPoints(call, ran)
	})
	_ = obj.Set("isPointInRange", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeIsPointInRange(call, ran)
	})
	_ = obj.Set("comparePoint", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeComparePoint(call, ran)
	})
	_ = obj.Set("intersectsNode", func(call goja.FunctionCall) goja.Value {
		return r.jsRangeIntersectsNode(call, ran)
	})
	_ = obj.Set("toString", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(rangeToString(ran))
	})

	_ = r.vm.Set("__rangeTarget__", obj)
	_, _ = r.vm.RunString(`
		(function() {
			var o = __rangeTarget__;
			Object.defineProperty(o, 'startContainer', {
				get: function() { return o.__getStartContainer__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'startOffset', {
				get: function() { return o.__getStartOffset__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'endContainer', {
				get: function() { return o.__getEndContainer__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'endOffset', {
				get: function() { return o.__getEndOffset__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'collapsed', {
				get: function() { return o.__getCollapsed__(); },
				configurable: true, enumerable: true
			});
			Object.defineProperty(o, 'commonAncestorContainer', {
				get: function() { return o.__getCommonAncestorContainer__(); },
				configurable: true, enumerable: true
			});
		})();
	`)
	_ = r.vm.Set("__rangeTarget__", nil)
}

func (r *Runtime) jsRangeCreateContextualFragment(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'createContextualFragment': 1 argument required"))
	}
	if ran == nil || ran.start.container == nil || ran.start.container.Doc == nil {
		panic(r.vm.NewTypeError("Failed to execute 'createContextualFragment': Range has no owner document"))
	}
	context := ran.start.container
	if !context.Element() {
		context = context.Parent
	}
	if context == nil || !context.Element() {
		doc := ran.start.container.Doc
		context = doc.Body
		if context == nil {
			context = doc.HTML
		}
	}
	if context == nil || !context.Element() {
		panic(r.domError("InvalidStateError", "The Range has no element context for fragment parsing"))
	}
	parseContext := *context
	isXML := context.Doc != nil && context.Doc.IsXML
	if !isXML {
		if parseContext.Namespace == dom.NSHTML && parseContext.Data == "html" {
			parseContext.Data = "body"
		} else if parseContext.Namespace != dom.NSHTML && parseContext.Data == "html" {
			parseContext.Data = "div"
		}
		if parseContext.Namespace == dom.NSSVG && parseContext.Data == "div" {
			parseContext.Namespace = dom.NSHTML
			parseContext.NamespaceURI = ""
		}
	}
	limits := dom.ParseLimits{
		Nodes: 4096, Depth: 64, Attributes: 256, AttributeBytes: 8192,
	}
	var fragment *dom.Node
	var err error
	if isXML {
		fragment, err = ParseXMLFragmentBounded(&parseContext, call.Arguments[0].String(), limits)
	} else {
		fragment, err = dom.ParseFragmentBounded(&parseContext, call.Arguments[0].String(), limits)
	}
	if err != nil || fragment == nil {
		panic(r.domError("SyntaxError", "The contextual fragment could not be parsed"))
	}
	fragment.AdoptInto(context.Doc)
	registry := (*CustomElementRegistry)(nil)
	preserveNullRegistry := true
	if !context.IsHTMLTemplate() {
		registry = r.customElementRegistryForNode(context)
		r.associateScopedRegistryWithDocument(registry, context.Doc)
	}
	r.associateParsedSubtreeWithRegistry(fragment, registry, preserveNullRegistry)
	return r.wrapNode(fragment)
}

func (r *Runtime) jsRangeSetStart(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'setStart': 2 arguments required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setStart': parameter 1 is not of type 'Node'"))
	}
	offset := int(call.Arguments[1].ToInteger())
	ran.start = rangeBoundary{container: node, offset: offset}
	if compareBoundaryPoints(ran.start, ran.end) > 0 {
		ran.end = ran.start
	}
	return goja.Undefined()
}

func (r *Runtime) jsRangeSetEnd(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'setEnd': 2 arguments required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setEnd': parameter 1 is not of type 'Node'"))
	}
	offset := int(call.Arguments[1].ToInteger())
	ran.end = rangeBoundary{container: node, offset: offset}
	if compareBoundaryPoints(ran.end, ran.start) < 0 {
		ran.start = ran.end
	}
	return goja.Undefined()
}

func (r *Runtime) jsRangeSetStartBefore(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'setStartBefore': 1 argument required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setStartBefore': parameter 1 is not of type 'Node'"))
	}
	if node.Parent == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setStartBefore': Node has no parent"))
	}
	offset := childIndex(node.Parent, node)
	ran.start = rangeBoundary{container: node.Parent, offset: offset}
	if compareBoundaryPoints(ran.start, ran.end) > 0 {
		ran.end = ran.start
	}
	return goja.Undefined()
}

func (r *Runtime) jsRangeSetStartAfter(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'setStartAfter': 1 argument required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setStartAfter': parameter 1 is not of type 'Node'"))
	}
	if node.Parent == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setStartAfter': Node has no parent"))
	}
	offset := childIndex(node.Parent, node) + 1
	ran.start = rangeBoundary{container: node.Parent, offset: offset}
	if compareBoundaryPoints(ran.start, ran.end) > 0 {
		ran.end = ran.start
	}
	return goja.Undefined()
}

func (r *Runtime) jsRangeSetEndBefore(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'setEndBefore': 1 argument required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setEndBefore': parameter 1 is not of type 'Node'"))
	}
	if node.Parent == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setEndBefore': Node has no parent"))
	}
	offset := childIndex(node.Parent, node)
	ran.end = rangeBoundary{container: node.Parent, offset: offset}
	if compareBoundaryPoints(ran.end, ran.start) < 0 {
		ran.start = ran.end
	}
	return goja.Undefined()
}

func (r *Runtime) jsRangeSetEndAfter(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'setEndAfter': 1 argument required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setEndAfter': parameter 1 is not of type 'Node'"))
	}
	if node.Parent == nil {
		panic(r.vm.NewTypeError("Failed to execute 'setEndAfter': Node has no parent"))
	}
	offset := childIndex(node.Parent, node) + 1
	ran.end = rangeBoundary{container: node.Parent, offset: offset}
	if compareBoundaryPoints(ran.end, ran.start) < 0 {
		ran.start = ran.end
	}
	return goja.Undefined()
}

func (r *Runtime) jsRangeCollapse(call goja.FunctionCall, ran *jsRange) goja.Value {
	toStart := true
	if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
		toStart = call.Arguments[0].ToBoolean()
	}
	if toStart {
		ran.end = ran.start
	} else {
		ran.start = ran.end
	}
	return goja.Undefined()
}

func (r *Runtime) jsRangeSelectNode(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'selectNode': 1 argument required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'selectNode': parameter 1 is not of type 'Node'"))
	}
	if node.Parent == nil {
		panic(r.vm.NewTypeError("Failed to execute 'selectNode': Node has no parent"))
	}
	idx := childIndex(node.Parent, node)
	ran.start = rangeBoundary{container: node.Parent, offset: idx}
	ran.end = rangeBoundary{container: node.Parent, offset: idx + 1}
	return goja.Undefined()
}

func (r *Runtime) jsRangeSelectNodeContents(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'selectNodeContents': 1 argument required"))
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'selectNodeContents': parameter 1 is not of type 'Node'"))
	}
	length := nodeChildCount(node)
	ran.start = rangeBoundary{container: node, offset: 0}
	ran.end = rangeBoundary{container: node, offset: length}
	return goja.Undefined()
}

func (r *Runtime) jsRangeCloneRange(ran *jsRange) *goja.Object {
	clone := &jsRange{
		start: rangeBoundary{container: ran.start.container, offset: ran.start.offset},
		end:   rangeBoundary{container: ran.end.container, offset: ran.end.offset},
	}
	r.registerLiveRange(clone)
	obj := r.vm.NewObject()
	_ = obj.Set("__range__", clone)
	r.installRangeMethods(obj, clone)
	return obj
}

func (r *Runtime) jsRangeInsertNode(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'insertNode': 1 argument required"))
	}
	newNode := r.getNode(call.Arguments[0])
	if newNode == nil {
		panic(r.vm.NewTypeError("Failed to execute 'insertNode': parameter 1 is not of type 'Node'"))
	}
	parent := ran.start.container
	if parent.Type == dom.NodeText {
		textNode := ran.start.container
		parent = textNode.Parent
		if parent == nil {
			return goja.Undefined()
		}
		offset := ran.start.offset
		units := characterDataCodeUnits(textNode)
		if offset < 0 {
			offset = 0
		}
		if offset > len(units) {
			offset = len(units)
		}
		oldValue := string(utf16.Decode(units))
		newText := textNode.Doc.NewText("")
		setCharacterDataCodeUnits(newText, append([]uint16(nil), units[offset:]...))
		previous, next := textNode, textNode.NextSibling
		r.admitInsert("Range.insertNode", parent, []*dom.Node{newText}, func() {
			parent.InsertBefore(newText, next)
			setCharacterDataCodeUnits(textNode, units[:offset])
		})
		r.queueMutationRecord(MutationRecord{Type: "childList", Target: parent, AddedNodes: []*dom.Node{newText}, PreviousSibling: previous, NextSibling: next})
		r.queueMutationRecord(MutationRecord{Type: "characterData", Target: textNode, OldValue: &oldValue})
		r.adjustLiveRangesForTextSplit(textNode, newText, offset)
		return r.jsInsertBefore(goja.FunctionCall{This: r.wrapNode(parent), Arguments: []goja.Value{call.Arguments[0], r.wrapNode(newText)}})
	}
	ref := childAt(parent, ran.start.offset)
	return r.jsInsertBefore(goja.FunctionCall{
		This:      r.wrapNode(parent),
		Arguments: []goja.Value{call.Arguments[0], nodeValueOrNull(r, ref)},
	})
}

func (r *Runtime) adjustLiveRangesForTextSplit(original, remainder *dom.Node, offset int) {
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
			for _, boundary := range []*rangeBoundary{&ran.start, &ran.end} {
				if boundary.container == original && boundary.offset > offset {
					boundary.container = remainder
					boundary.offset -= offset
				}
			}
		}
		for _, child := range runtime.iframeChildRuntimes {
			visit(child)
		}
	}
	visit(root)
}

func (r *Runtime) jsRangeSurroundContents(call goja.FunctionCall, ran *jsRange) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'surroundContents': 1 argument required"))
	}
	newParent := r.getNode(call.Arguments[0])
	if newParent == nil {
		panic(r.vm.NewTypeError("Failed to execute 'surroundContents': parameter 1 is not of type 'Node'"))
	}
	nodes := collectRangeNodes(ran)
	if len(nodes) == 0 {
		return goja.Undefined()
	}
	firstParent := nodes[0].Parent
	for _, n := range nodes {
		if n.Parent != firstParent {
			panic(r.vm.NewTypeError("Failed to execute 'surroundContents': the Range has partially selected a non-text node"))
		}
	}
	for _, n := range nodes {
		if n.Parent != nil {
			r.rangeRemoveNode(n)
		}
		newParent.AppendChild(n)
	}
	ref := childAt(firstParent, ran.start.offset)
	r.jsInsertBefore(goja.FunctionCall{
		This:      r.wrapNode(firstParent),
		Arguments: []goja.Value{r.wrapNode(newParent), nodeValueOrNull(r, ref)},
	})
	if newParent.Parent != nil {
		idx := childIndex(newParent.Parent, newParent)
		ran.start = rangeBoundary{container: newParent.Parent, offset: idx}
		ran.end = rangeBoundary{container: newParent.Parent, offset: idx + 1}
	}
	r.notifyMutation()
	return goja.Undefined()
}
