package js

import "strings"

func (r *Runtime) evalXPathPath(path *xpathPath, ctx xpathEvalCtx) []xpathRef {
	if path.rootOnly {
		return []xpathRef{xpathRootRef(ctx.current)}
	}
	var inputs []xpathRef
	if path.absolute {
		inputs = []xpathRef{xpathRootRef(ctx.current)}
	} else {
		inputs = []xpathRef{ctx.current}
	}
	for _, step := range path.steps {
		var out []xpathRef
		for _, input := range inputs {
			contexts := []xpathRef{input}
			if step.descendant {
				contexts = xpathSelfAndDescendants(input)
			}
			for _, context := range contexts {
				group := xpathStepCandidates(context, step)
				group = r.xpathApplyPredicates(group, step.preds)
				out = append(out, group...)
			}
		}
		inputs = xpathSortDedup(out)
	}
	return inputs
}

func (r *Runtime) xpathApplyPredicates(group []xpathRef, preds []*xpathExpr) []xpathRef {
	for _, pred := range preds {
		var filtered []xpathRef
		for i, ref := range group {
			value := r.evalXPathExpr(pred, xpathEvalCtx{current: ref, pos: i + 1, size: len(group)})
			if value.kind == xpathValueNumber {
				if float64(i+1) == value.num {
					filtered = append(filtered, ref)
				}
			} else if value.toBool() {
				filtered = append(filtered, ref)
			}
		}
		group = filtered
	}
	return group
}

func xpathCompareNumber(op string, left, right float64) bool {
	switch op {
	case "=":
		return left == right
	case "!=":
		return left != right
	case "<":
		return left < right
	case "<=":
		return left <= right
	case ">":
		return left > right
	case ">=":
		return left >= right
	}
	return false
}

func xpathValuesEqual(a, b xpathValue) bool {
	if a.kind == xpathValueNodeset && b.kind == xpathValueNodeset {
		for _, left := range a.nodes {
			for _, right := range b.nodes {
				if xpathRefStringValue(left) == xpathRefStringValue(right) {
					return true
				}
			}
		}
		return false
	}
	if a.kind == xpathValueNodeset || b.kind == xpathValueNodeset {
		nodeset, other := a, b
		if b.kind == xpathValueNodeset {
			nodeset, other = b, a
		}
		if other.kind == xpathValueBoolean {
			return nodeset.toBool() == other.boolean
		}
		if other.kind == xpathValueNumber {
			for _, ref := range nodeset.nodes {
				if xpathStringToNumber(xpathRefStringValue(ref)) == other.num {
					return true
				}
			}
			return false
		}
		for _, ref := range nodeset.nodes {
			if xpathRefStringValue(ref) == other.toString() {
				return true
			}
		}
		return false
	}
	if a.kind == xpathValueBoolean || b.kind == xpathValueBoolean {
		return a.toBool() == b.toBool()
	}
	if a.kind == xpathValueNumber || b.kind == xpathValueNumber {
		return a.toNumber() == b.toNumber()
	}
	return a.toString() == b.toString()
}

func xpathValuesNotEqual(a, b xpathValue) bool {
	if a.kind == xpathValueNodeset && b.kind == xpathValueNodeset {
		for _, left := range a.nodes {
			for _, right := range b.nodes {
				if xpathRefStringValue(left) != xpathRefStringValue(right) {
					return true
				}
			}
		}
		return false
	}
	if a.kind == xpathValueNodeset || b.kind == xpathValueNodeset {
		nodeset, other := a, b
		if b.kind == xpathValueNodeset {
			nodeset, other = b, a
		}
		if other.kind == xpathValueBoolean {
			return nodeset.toBool() != other.boolean
		}
		if other.kind == xpathValueNumber {
			for _, ref := range nodeset.nodes {
				if xpathStringToNumber(xpathRefStringValue(ref)) != other.num {
					return true
				}
			}
			return false
		}
		for _, ref := range nodeset.nodes {
			if xpathRefStringValue(ref) != other.toString() {
				return true
			}
		}
		return false
	}
	return !xpathValuesEqual(a, b)
}

func xpathValuesRelational(op string, a, b xpathValue) bool {
	if a.kind == xpathValueNodeset && b.kind == xpathValueNodeset {
		for _, left := range a.nodes {
			for _, right := range b.nodes {
				if xpathCompareNumber(op, xpathStringToNumber(xpathRefStringValue(left)), xpathStringToNumber(xpathRefStringValue(right))) {
					return true
				}
			}
		}
		return false
	}
	if a.kind == xpathValueNodeset || b.kind == xpathValueNodeset {
		nodeset, other := a, b
		if b.kind == xpathValueNodeset {
			nodeset, other = b, a
			for _, ref := range nodeset.nodes {
				if xpathCompareNumber(op, other.toNumber(), xpathStringToNumber(xpathRefStringValue(ref))) {
					return true
				}
			}
			return false
		}
		for _, ref := range nodeset.nodes {
			if xpathCompareNumber(op, xpathStringToNumber(xpathRefStringValue(ref)), other.toNumber()) {
				return true
			}
		}
		return false
	}
	return xpathCompareNumber(op, a.toNumber(), b.toNumber())
}

func (r *Runtime) evalXPathFunc(expr *xpathExpr, ctx xpathEvalCtx) xpathValue {
	args := make([]xpathValue, len(expr.args))
	for i, arg := range expr.args {
		args[i] = r.evalXPathExpr(arg, ctx)
	}
	stringArg := func(index int) string {
		if index < len(args) {
			return args[index].toString()
		}
		return xpathRefStringValue(ctx.current)
	}
	refArg := func() (xpathRef, bool) {
		if len(args) == 0 {
			return ctx.current, true
		}
		if args[0].kind == xpathValueNodeset && len(args[0].nodes) > 0 {
			return args[0].nodes[0], true
		}
		return xpathRef{}, false
	}
	switch expr.str {
	case "true":
		return xpathValue{kind: xpathValueBoolean, boolean: true}
	case "false":
		return xpathValue{kind: xpathValueBoolean}
	case "count":
		count := 0
		if len(args) > 0 && args[0].kind == xpathValueNodeset {
			count = len(args[0].nodes)
		}
		return xpathValue{kind: xpathValueNumber, num: float64(count)}
	case "string":
		return xpathValue{kind: xpathValueString, str: stringArg(0)}
	case "boolean":
		return xpathValue{kind: xpathValueBoolean, boolean: args[0].toBool()}
	case "number":
		if len(args) == 0 {
			return xpathValue{kind: xpathValueNumber, num: xpathStringToNumber(xpathRefStringValue(ctx.current))}
		}
		return xpathValue{kind: xpathValueNumber, num: args[0].toNumber()}
	case "not":
		return xpathValue{kind: xpathValueBoolean, boolean: !args[0].toBool()}
	case "name":
		if ref, ok := refArg(); ok {
			return xpathValue{kind: xpathValueString, str: xpathRefName(ref)}
		}
		return xpathValue{kind: xpathValueString}
	case "local-name":
		if ref, ok := refArg(); ok {
			return xpathValue{kind: xpathValueString, str: xpathLocalName(xpathRefName(ref))}
		}
		return xpathValue{kind: xpathValueString}
	case "namespace-uri":
		if ref, ok := refArg(); ok {
			return xpathValue{kind: xpathValueString, str: xpathRefNamespaceURI(ref)}
		}
		return xpathValue{kind: xpathValueString}
	case "position":
		return xpathValue{kind: xpathValueNumber, num: float64(ctx.pos)}
	case "last":
		return xpathValue{kind: xpathValueNumber, num: float64(ctx.size)}
	case "contains":
		return xpathValue{kind: xpathValueBoolean, boolean: strings.Contains(stringArg(0), args[1].toString())}
	case "starts-with":
		return xpathValue{kind: xpathValueBoolean, boolean: strings.HasPrefix(stringArg(0), args[1].toString())}
	case "normalize-space":
		return xpathValue{kind: xpathValueString, str: strings.Join(strings.Fields(stringArg(0)), " ")}
	case "string-length":
		return xpathValue{kind: xpathValueNumber, num: float64(len([]rune(stringArg(0))))}
	case "concat":
		var sb strings.Builder
		for _, arg := range args {
			sb.WriteString(arg.toString())
		}
		return xpathValue{kind: xpathValueString, str: sb.String()}
	}
	return xpathValue{kind: xpathValueNodeset}
}

func (r *Runtime) evalXPathExpr(expr *xpathExpr, ctx xpathEvalCtx) xpathValue {
	switch expr.kind {
	case xpathExprLiteralString:
		return xpathValue{kind: xpathValueString, str: expr.str}
	case xpathExprLiteralNumber:
		return xpathValue{kind: xpathValueNumber, num: expr.num}
	case xpathExprPath:
		var nodes []xpathRef
		for _, path := range expr.paths {
			nodes = append(nodes, r.evalXPathPath(path, ctx)...)
		}
		return xpathValue{kind: xpathValueNodeset, nodes: xpathSortDedup(nodes)}
	case xpathExprFunc:
		return r.evalXPathFunc(expr, ctx)
	case xpathExprBinary:
		switch expr.str {
		case "or":
			return xpathValue{kind: xpathValueBoolean, boolean: r.evalXPathExpr(expr.left, ctx).toBool() || r.evalXPathExpr(expr.right, ctx).toBool()}
		case "and":
			return xpathValue{kind: xpathValueBoolean, boolean: r.evalXPathExpr(expr.left, ctx).toBool() && r.evalXPathExpr(expr.right, ctx).toBool()}
		case "=":
			return xpathValue{kind: xpathValueBoolean, boolean: xpathValuesEqual(r.evalXPathExpr(expr.left, ctx), r.evalXPathExpr(expr.right, ctx))}
		case "!=":
			return xpathValue{kind: xpathValueBoolean, boolean: xpathValuesNotEqual(r.evalXPathExpr(expr.left, ctx), r.evalXPathExpr(expr.right, ctx))}
		default:
			return xpathValue{kind: xpathValueBoolean, boolean: xpathValuesRelational(expr.str, r.evalXPathExpr(expr.left, ctx), r.evalXPathExpr(expr.right, ctx))}
		}
	}
	return xpathValue{kind: xpathValueNodeset}
}
