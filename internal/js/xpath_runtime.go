package js

import (
	"errors"
	"strconv"

	"github.com/dop251/goja"
)

func (r *Runtime) xpathRefFromValue(v goja.Value) (xpathRef, bool) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return xpathRef{}, false
	}
	if obj, ok := v.(*goja.Object); ok {
		if state := r.attributeValues[obj]; state != nil {
			ref := xpathRef{isAttr: true, attrName: state.name, attrNS: state.namespace, attrValue: state.value, attrIndex: -1}
			if state.owner != nil {
				ref.node = state.owner
				ref.attrValue = state.currentValue()
				for i, attr := range state.owner.Attr {
					if attr.Name == state.name && attr.NamespaceURI == state.namespace {
						ref.attrIndex = i
						ref.attrValue = attr.Value
						break
					}
				}
			}
			return ref, true
		}
	}
	node := r.getNode(v)
	if node == nil {
		return xpathRef{}, false
	}
	return xpathRef{node: node}, true
}

func (r *Runtime) xpathWrapRef(ref xpathRef) goja.Value {
	if ref.isAttr {
		if ref.node != nil {
			for _, attr := range ref.node.Attr {
				if attr.Name == ref.attrName && attr.NamespaceURI == ref.attrNS {
					return r.jsAttributeForNode(ref.node, attr)
				}
			}
		}
		value := r.newJSAttribute(ref.attrName, ref.attrNS)
		if obj, ok := value.(*goja.Object); ok {
			if state := r.attributeValues[obj]; state != nil {
				state.owner = ref.node
				state.value = ref.attrValue
				if ref.node != nil && ref.node.Doc != nil {
					state.document = ref.node.Doc
				}
			}
		}
		return value
	}
	return r.wrapNode(ref.node)
}

func (r *Runtime) xpathResolverFunc(v goja.Value) func(string) (string, bool) {
	none := func(string) (string, bool) { return "", false }
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return none
	}
	callResolver := func(fn goja.Callable, this goja.Value, prefix string) (string, bool) {
		result, err := fn(this, r.vm.ToValue(prefix))
		if err != nil {
			var exception *goja.Exception
			if errors.As(err, &exception) {
				panic(exception.Value())
			}
			panic(r.vm.NewGoError(err))
		}
		if result == nil || goja.IsUndefined(result) || goja.IsNull(result) {
			return "", false
		}
		value := result.String()
		if value == "" {
			return "", false
		}
		return value, true
	}
	if fn, ok := goja.AssertFunction(v); ok {
		return func(prefix string) (string, bool) { return callResolver(fn, v, prefix) }
	}
	obj, ok := v.(*goja.Object)
	if !ok {
		return none
	}
	fn, ok := goja.AssertFunction(obj.Get("lookupNamespaceURI"))
	if !ok {
		return none
	}
	return func(prefix string) (string, bool) { return callResolver(fn, obj, prefix) }
}

func (r *Runtime) xpathCompile(src string, resolver goja.Value) (*xpathExpr, bool) {
	expr, nsErr, ok := parseXPathExpression(src, r.xpathResolverFunc(resolver))
	if nsErr {
		return nil, true
	}
	if !ok {
		return nil, false
	}
	return expr, false
}

func (r *Runtime) xpathResultStateFor(this goja.Value) *xpathResultState {
	obj, ok := this.(*goja.Object)
	if !ok || r.xpathResults == nil {
		return nil
	}
	return r.xpathResults[obj]
}

func (r *Runtime) newXPathResult(value xpathValue, typ int) *goja.Object {
	state := &xpathResultState{}
	switch typ {
	case xpathResultNumberType:
		state.resultType = typ
		state.num = value.toNumber()
	case xpathResultStringType:
		state.resultType = typ
		state.str = value.toString()
	case xpathResultBooleanType:
		state.resultType = typ
		state.boolean = value.toBool()
	case xpathResultUnorderedIteratorType, xpathResultOrderedIteratorType, xpathResultUnorderedSnapshotType, xpathResultOrderedSnapshotType:
		state.resultType = typ
		if value.kind == xpathValueNodeset {
			state.nodes = value.nodes
		}
	case xpathResultAnyUnorderedNodeType, xpathResultFirstOrderedNodeType:
		state.resultType = typ
		if value.kind == xpathValueNodeset && len(value.nodes) > 0 {
			state.single = value.nodes[0]
			state.hasSingle = true
			state.nodes = value.nodes
		}
	default:
		switch value.kind {
		case xpathValueNumber:
			state.resultType = xpathResultNumberType
			state.num = value.num
		case xpathValueString:
			state.resultType = xpathResultStringType
			state.str = value.str
		case xpathValueBoolean:
			state.resultType = xpathResultBooleanType
			state.boolean = value.boolean
		default:
			state.resultType = xpathResultUnorderedIteratorType
			state.nodes = value.nodes
		}
	}
	obj := r.vm.NewObject()
	if r.xpathResultProto != nil {
		_ = obj.SetPrototype(r.xpathResultProto)
	}
	if r.xpathResults == nil {
		r.xpathResults = make(map[*goja.Object]*xpathResultState)
	}
	r.xpathResults[obj] = state
	return obj
}

func (r *Runtime) xpathEvaluateCompiled(expr *xpathExpr, context xpathRef, typ int) *goja.Object {
	value := r.evalXPathExpr(expr, xpathEvalCtx{current: context, pos: 1, size: 1})
	return r.newXPathResult(value, typ)
}

func (r *Runtime) setupXPath() {
	if r.ifaceCtors == nil {
		r.ifaceCtors = make(map[string]*goja.Object)
	}
	if r.xpathExpressions == nil {
		r.xpathExpressions = make(map[*goja.Object]*xpathCompiled)
	}
	if r.xpathResults == nil {
		r.xpathResults = make(map[*goja.Object]*xpathResultState)
	}
	evaluatorProto := r.vm.NewObject()
	expressionProto := r.vm.NewObject()
	resultProto := r.vm.NewObject()
	r.xpathEvaluatorProto = evaluatorProto
	r.xpathExpressionProto = expressionProto
	r.xpathResultProto = resultProto

	_ = evaluatorProto.Set("createExpression", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'createExpression' on 'XPathEvaluator': 1 argument required, but only 0 present."))
		}
		src := call.Argument(0).String()
		var resolver goja.Value = goja.Undefined()
		if len(call.Arguments) > 1 {
			resolver = call.Arguments[1]
		}
		expr, nsErr := r.xpathCompile(src, resolver)
		if expr == nil {
			if nsErr {
				panic(r.domError("NamespaceError", "Failed to execute 'createExpression' on 'XPathEvaluator': The string '"+src+"' contains unresolvable namespaces."))
			}
			panic(r.domError("SyntaxError", "Failed to execute 'createExpression' on 'XPathEvaluator': The string '"+src+"' is not a valid XPath expression."))
		}
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(expressionProto)
		r.xpathExpressions[obj] = &xpathCompiled{expr: expr, src: src}
		return obj
	})
	_ = expressionProto.Set("evaluate", func(call goja.FunctionCall) goja.Value {
		obj, ok := call.This.(*goja.Object)
		compiled := (*xpathCompiled)(nil)
		if ok && r.xpathExpressions != nil {
			compiled = r.xpathExpressions[obj]
		}
		if compiled == nil {
			panic(r.vm.NewTypeError("Failed to execute 'evaluate' on 'XPathExpression': Illegal invocation"))
		}
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'evaluate' on 'XPathExpression': 1 argument required, but only 0 present."))
		}
		context, ok := r.xpathRefFromValue(call.Arguments[0])
		if !ok {
			panic(r.vm.NewTypeError("Failed to execute 'evaluate' on 'XPathExpression': parameter 1 is not of type 'Node'."))
		}
		typ := xpathResultAnyType
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			typ = int(call.Argument(1).ToInteger())
		}
		return r.xpathEvaluateCompiled(compiled.expr, context, typ)
	})
	_ = resultProto.Set("iterateNext", func(call goja.FunctionCall) goja.Value {
		state := r.xpathResultStateFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if state.resultType != xpathResultUnorderedIteratorType && state.resultType != xpathResultOrderedIteratorType {
			panic(r.vm.NewTypeError("Failed to execute 'iterateNext' on 'XPathResult': The result type is not an iterator."))
		}
		if state.iterIndex >= len(state.nodes) {
			return goja.Null()
		}
		ref := state.nodes[state.iterIndex]
		state.iterIndex++
		return r.xpathWrapRef(ref)
	})
	_ = resultProto.Set("snapshotItem", func(call goja.FunctionCall) goja.Value {
		state := r.xpathResultStateFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if state.resultType != xpathResultUnorderedSnapshotType && state.resultType != xpathResultOrderedSnapshotType {
			panic(r.vm.NewTypeError("Failed to execute 'snapshotItem' on 'XPathResult': The result type is not a snapshot."))
		}
		index := 0
		if len(call.Arguments) > 0 {
			index = int(call.Argument(0).ToInteger())
		}
		if index < 0 || index >= len(state.nodes) {
			return goja.Null()
		}
		return r.xpathWrapRef(state.nodes[index])
	})
	getter := func(read func(*xpathResultState) goja.Value) goja.Value {
		return r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			state := r.xpathResultStateFor(call.This)
			if state == nil {
				panic(r.vm.NewTypeError("Illegal invocation"))
			}
			return read(state)
		})
	}
	_ = resultProto.DefineAccessorProperty("resultType", getter(func(state *xpathResultState) goja.Value {
		return r.vm.ToValue(state.resultType)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("numberValue", getter(func(state *xpathResultState) goja.Value {
		if state.resultType != xpathResultNumberType {
			panic(r.vm.NewTypeError("Failed to read the 'numberValue' property from 'XPathResult': The result type is not a number."))
		}
		return r.vm.ToValue(state.num)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("stringValue", getter(func(state *xpathResultState) goja.Value {
		if state.resultType != xpathResultStringType {
			panic(r.vm.NewTypeError("Failed to read the 'stringValue' property from 'XPathResult': The result type is not a string."))
		}
		return r.vm.ToValue(state.str)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("booleanValue", getter(func(state *xpathResultState) goja.Value {
		if state.resultType != xpathResultBooleanType {
			panic(r.vm.NewTypeError("Failed to read the 'booleanValue' property from 'XPathResult': The result type is not a boolean."))
		}
		return r.vm.ToValue(state.boolean)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("singleNodeValue", getter(func(state *xpathResultState) goja.Value {
		if state.resultType != xpathResultAnyUnorderedNodeType && state.resultType != xpathResultFirstOrderedNodeType {
			panic(r.vm.NewTypeError("Failed to read the 'singleNodeValue' property from 'XPathResult': The result type is not a single node."))
		}
		if !state.hasSingle {
			return goja.Null()
		}
		return r.xpathWrapRef(state.single)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("invalidIteratorState", getter(func(state *xpathResultState) goja.Value {
		return r.vm.ToValue(false)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("snapshotLength", getter(func(state *xpathResultState) goja.Value {
		if state.resultType != xpathResultUnorderedSnapshotType && state.resultType != xpathResultOrderedSnapshotType {
			panic(r.vm.NewTypeError("Failed to read the 'snapshotLength' property from 'XPathResult': The result type is not a snapshot."))
		}
		return r.vm.ToValue(len(state.nodes))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	r.defineConstructibleNodeConstructor("XPathEvaluator", evaluatorProto, func(goja.FunctionCall) goja.Value {
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(evaluatorProto)
		return obj
	})
	r.defineConstructor("XPathExpression", expressionProto)
	resultCtor := r.defineConstructor("XPathResult", resultProto)
	for _, constant := range []struct {
		name  string
		value int
	}{
		{"ANY_TYPE", xpathResultAnyType},
		{"NUMBER_TYPE", xpathResultNumberType},
		{"STRING_TYPE", xpathResultStringType},
		{"BOOLEAN_TYPE", xpathResultBooleanType},
		{"UNORDERED_NODE_ITERATOR_TYPE", xpathResultUnorderedIteratorType},
		{"ORDERED_NODE_ITERATOR_TYPE", xpathResultOrderedIteratorType},
		{"UNORDERED_NODE_SNAPSHOT_TYPE", xpathResultUnorderedSnapshotType},
		{"ORDERED_NODE_SNAPSHOT_TYPE", xpathResultOrderedSnapshotType},
		{"ANY_UNORDERED_NODE_TYPE", xpathResultAnyUnorderedNodeType},
		{"FIRST_ORDERED_NODE_TYPE", xpathResultFirstOrderedNodeType},
	} {
		_ = resultProto.Set(constant.name, r.vm.ToValue(constant.value))
		if resultCtor != nil {
			_ = resultCtor.Set(constant.name, r.vm.ToValue(constant.value))
		}
	}
	if r.documentProto != nil {
		_ = r.documentProto.Set("evaluate", func(call goja.FunctionCall) goja.Value {
			return r.jsXPathDocumentEvaluate(call)
		})
		_ = r.documentProto.Set("createNSResolver", func(call goja.FunctionCall) goja.Value {
			return r.jsXPathCreateNSResolver(call)
		})
	}
}

func (r *Runtime) jsXPathDocumentEvaluate(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'evaluate' on 'Document': 2 arguments required, but only " + strconv.Itoa(len(call.Arguments)) + " present."))
	}
	src := call.Arguments[0].String()
	context, ok := r.xpathRefFromValue(call.Arguments[1])
	if !ok {
		panic(r.vm.NewTypeError("Failed to execute 'evaluate' on 'Document': parameter 2 is not of type 'Node'."))
	}
	var resolver goja.Value = goja.Undefined()
	if len(call.Arguments) > 2 {
		resolver = call.Arguments[2]
	}
	typ := xpathResultAnyType
	if len(call.Arguments) > 3 && !goja.IsUndefined(call.Arguments[3]) && !goja.IsNull(call.Arguments[3]) {
		typ = int(call.Argument(3).ToInteger())
	}
	expr, nsErr := r.xpathCompile(src, resolver)
	if expr == nil {
		if nsErr {
			panic(r.domError("NamespaceError", "Failed to execute 'evaluate' on 'Document': The string '"+src+"' contains unresolvable namespaces."))
		}
		panic(r.domError("SyntaxError", "Failed to execute 'evaluate' on 'Document': The string '"+src+"' is not a valid XPath expression."))
	}
	return r.xpathEvaluateCompiled(expr, context, typ)
}

func (r *Runtime) jsXPathCreateNSResolver(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'createNSResolver' on 'Document': 1 argument required, but only 0 present."))
	}
	ref, ok := r.xpathRefFromValue(call.Arguments[0])
	if !ok {
		panic(r.vm.NewTypeError("Failed to execute 'createNSResolver' on 'Document': parameter 1 is not of type 'Node'."))
	}
	obj := r.vm.NewObject()
	_ = obj.Set("lookupNamespaceURI", func(call goja.FunctionCall) goja.Value {
		prefix := ""
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			prefix = call.Arguments[0].String()
		}
		if prefix == "xml" {
			return r.vm.ToValue("http://www.w3.org/XML/1998/namespace")
		}
		if prefix == "xmlns" {
			return r.vm.ToValue("http://www.w3.org/2000/xmlns/")
		}
		node := ref.node
		if ref.isAttr {
			node = ref.node
		}
		for current := node; current != nil; current = current.Parent {
			if !current.Element() {
				continue
			}
			want := "xmlns"
			if prefix != "" {
				want = "xmlns:" + prefix
			}
			if current.HasAttribute(want) {
				return r.vm.ToValue(current.GetAttribute(want))
			}
		}
		return goja.Null()
	})
	return obj
}
