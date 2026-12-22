// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package parser

import (
	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func span(start, end int32) ast.Span {
	return ast.Span{
		StartOff: start,
		EndOff:   end,
	}
}

// parseExpression parses a comma expression.
func (p *parser) parseExpression() ast.Expr {
	e := p.parseAssign()
	if p.t.kind != tComma {
		return e
	}
	exprs := []ast.Expr{e}
	for p.eat(tComma) {
		exprs = append(exprs, p.parseAssign())
	}
	return &ast.SequenceExpr{
		Span:  span(e.Start(), p.prevEnd),
		Exprs: exprs,
	}
}

// parseExpressionIn parses a comma expression in which the in operator is allowed.
func (p *parser) parseExpressionIn() ast.Expr {
	noIn := p.f.noIn
	p.f.noIn = false
	e := p.parseExpression()
	p.f.noIn = noIn
	return e
}

// parseAssignIn parses an assignment expression in which the in operator is allowed.
func (p *parser) parseAssignIn() ast.Expr {
	noIn := p.f.noIn
	p.f.noIn = false
	e := p.parseAssign()
	p.f.noIn = noIn
	return e
}

// parseAssign parses an assignment expression.
func (p *parser) parseAssign() ast.Expr {
	deferred := len(p.deferred)
	e, cover := p.parseAssignCover(false)
	if cover != 0 {
		p.failCover(cover)
	}
	p.commitDeferred(deferred)
	return e
}

// parseAssignCover parses an assignment expression that may turn out to be a pattern.
// cover is zero for none, the offset plus one of a shorthand initializer, or the negation of the
// offset plus one of a duplicate __proto__ (see failCover). The error applies unless the result
// is converted to a pattern.
// inPattern reports that the result can become part of a pattern, which defers the names that it
// assigns to.
func (p *parser) parseAssignCover(inPattern bool) (result ast.Expr, cover int32) {
	p.enter()
	savedCover := p.pushCover()

	if p.f.yield && p.isWord("yield") {
		result = p.parseYield()
	} else {
		p.arrowStart = p.t.start
		left := p.parseConditional()
		result = left
		if isAssignOp(p.t.kind) && !p.isArrowEnd(left) {
			op := assignOps[p.t.kind-tAssign]
			var target ast.Pattern
			if op == ast.OpNone {
				target = p.toAssignTarget(left)
				if p.coverNode == left {
					p.cover = 0
				}
			} else if op != ast.OpAnd && op != ast.OpOr && op != ast.OpCoalesce && p.isCallTarget(left) {
				target = left.(*ast.CallExpr)
			} else {
				target = p.toSimpleTarget(left)
			}
			p.next()
			value := p.parseAssign()
			node := alloc(&p.nodes.assign)
			node.Span = span(left.Start(), p.prevEnd)
			node.Op = op
			node.Target = target
			node.Value = value
			result = node
			if inPattern {
				p.deferred = p.appendTargetNames(p.deferred, target)
			} else {
				p.noteAssigned(target)
			}
		}
	}

	cover = p.cover
	if cover != 0 && p.coverNode != result {
		p.failCover(cover)
	}
	p.popCover(savedCover)
	p.leave()
	return result, cover
}

// isArrowEnd reports whether e is an arrow function whose last token is the previous token.
// No operator can be applied to such an expression.
func (p *parser) isArrowEnd(e ast.Expr) bool {
	f, ok := e.(*ast.Function)
	return ok && f.Arrow && f.EndOff == p.prevEnd
}

func (p *parser) parseYield() ast.Expr {
	start := p.t.start
	if p.f.inParams {
		p.failTok("yield expression is not allowed in formal parameters")
	}
	if p.f.yieldPos == 0 {
		p.f.yieldPos = start + 1
	}
	p.next()
	y := &ast.YieldExpr{}
	if !p.t.nl {
		switch p.t.kind {
		case tMul:
			p.next()
			y.Delegate = true
			y.Arg = p.parseAssign()
		case tRParen, tRBrack, tRBrace, tComma, tSemi, tColon, tEOF, tIn:
		default:
			y.Arg = p.parseAssign()
		}
	}
	y.Span = span(start, p.prevEnd)
	return y
}

func (p *parser) parseConditional() ast.Expr {
	test := p.parseBinary(1)
	if p.t.kind != tQuestion || p.isArrowEnd(test) {
		return test
	}
	p.next()
	cons := p.parseAssignIn()
	p.expect(tColon)
	alt := p.parseAssign()
	return &ast.CondExpr{
		Span:       span(test.Start(), p.prevEnd),
		Test:       test,
		Consequent: cons,
		Alternate:  alt,
	}
}

func isLogical(e ast.Expr, coalesce bool) bool {
	l, ok := e.(*ast.LogicalExpr)
	return ok && (l.Op == ast.OpCoalesce) == coalesce
}

func (p *parser) parseBinary(minPrec int) ast.Expr {
	var left ast.Expr
	if p.t.kind == tPrivateName {
		if minPrec > precRel || p.f.noIn {
			p.unexpected()
		}
		name := &ast.PrivateName{
			Span: span(p.t.start, p.t.end),
			Name: p.t.str,
		}
		p.privateRef(name.Name, name.StartOff)
		p.next()
		if p.t.kind != tIn {
			p.unexpected()
		}
		p.next()
		right := p.parseBinary(precRel + 1)
		left = &ast.PrivateInExpr{
			Span:  span(name.StartOff, p.prevEnd),
			Name:  name,
			Right: right,
		}
	} else {
		left = p.parseExponent()
		if p.isArrowEnd(left) {
			return left
		}
	}

	// Each operator nests the tree one level deeper on the left.
	links := p.links
	for {
		k := p.t.kind
		info := binaryOps[k]
		if info.prec == 0 || int(info.prec) < minPrec || k == tIn && p.f.noIn {
			break
		}
		leftParen := left == p.lastParen
		p.enterLink()
		p.next()
		right := p.parseBinary(int(info.prec) + 1)
		switch info.op {
		case ast.OpCoalesce:
			if isLogical(left, false) && !leftParen || isLogical(right, false) && right != p.lastParen {
				p.fail(int(left.Start()), "?? cannot be mixed with || or && without parentheses")
			}
		case ast.OpOr, ast.OpAnd:
			if isLogical(left, true) && !leftParen {
				p.fail(int(left.Start()), "?? cannot be mixed with || or && without parentheses")
			}
		default:
			node := alloc(&p.nodes.binary)
			node.Span = span(left.Start(), p.prevEnd)
			node.Op = info.op
			node.Left = left
			node.Right = right
			left = node
			continue
		}
		node := alloc(&p.nodes.logical)
		node.Span = span(left.Start(), p.prevEnd)
		node.Op = info.op
		node.Left = left
		node.Right = right
		left = node
	}
	p.links = links
	return left
}

func (p *parser) parseExponent() ast.Expr {
	e := p.parseUnary()
	if p.t.kind != tExp || p.isArrowEnd(e) {
		return e
	}
	if e != p.lastParen {
		switch e.(type) {
		case *ast.UnaryExpr, *ast.AwaitExpr:
			p.failTok("unary operator used immediately before exponentiation expression")
		}
	}
	p.next()
	p.enter()
	right := p.parseExponent()
	p.leave()
	node := alloc(&p.nodes.binary)
	node.Span = span(e.Start(), p.prevEnd)
	node.Op = ast.OpExp
	node.Left = e
	node.Right = right
	return node
}

func (p *parser) parseUnary() ast.Expr {
	start := p.t.start
	var op ast.Op
	switch p.t.kind {
	case tNot:
		op = ast.OpNot
	case tTilde:
		op = ast.OpBitNot
	case tAdd:
		op = ast.OpPos
	case tSub:
		op = ast.OpNeg
	case tTypeof:
		op = ast.OpTypeof
	case tVoid:
		op = ast.OpVoid
	case tDelete:
		op = ast.OpDelete
	case tInc, tDec:
		op = ast.OpInc
		if p.t.kind == tDec {
			op = ast.OpDec
		}
		p.next()
		p.enter()
		arg := p.parseUnary()
		p.leave()
		p.checkUpdateTarget(arg)
		p.noteUpdate(arg)
		return &ast.UpdateExpr{
			Span:   span(start, p.prevEnd),
			Op:     op,
			Prefix: true,
			Arg:    arg,
		}
	case tIdent:
		if p.f.await && p.isWord("await") {
			if p.f.inParams {
				p.failTok("await expression is not allowed in formal parameters")
			}
			if p.f.awaitPos == 0 {
				p.f.awaitPos = start + 1
			}
			p.next()
			p.enter()
			arg := p.parseUnary()
			p.leave()
			return &ast.AwaitExpr{
				Span: span(start, p.prevEnd),
				Arg:  arg,
			}
		}
		return p.parsePostfix()
	default:
		return p.parsePostfix()
	}

	p.next()
	p.enter()
	arg := p.parseUnary()
	p.leave()
	if op == ast.OpDelete {
		target := arg
		if c, ok := target.(*ast.OptionalChain); ok {
			target = c.Expr
		}
		switch t := target.(type) {
		case *ast.Identifier:
			if p.f.strict {
				p.fail(int(start), "delete of an unqualified identifier in strict mode")
			}
		case *ast.MemberExpr:
			if _, ok := t.Property.(*ast.PrivateName); ok && !t.Computed {
				p.fail(int(start), "private fields cannot be deleted")
			}
		}
	}
	return &ast.UnaryExpr{
		Span: span(start, p.prevEnd),
		Op:   op,
		Arg:  arg,
	}
}

func (p *parser) parsePostfix() ast.Expr {
	e := p.parseLeftHandSide()
	if (p.t.kind != tInc && p.t.kind != tDec) || p.t.nl || p.isArrowEnd(e) {
		return e
	}
	p.checkUpdateTarget(e)
	p.noteUpdate(e)
	op := ast.OpInc
	if p.t.kind == tDec {
		op = ast.OpDec
	}
	p.next()
	return &ast.UpdateExpr{
		Span: span(e.Start(), p.prevEnd),
		Op:   op,
		Arg:  e,
	}
}

func (p *parser) checkUpdateTarget(e ast.Expr) {
	switch e := e.(type) {
	case *ast.Identifier:
		if p.f.strict && (e.Name == "eval" || e.Name == "arguments") {
			p.fail(int(e.StartOff), "'"+e.Name+"' cannot be bound or assigned in strict mode")
		}
	case *ast.MemberExpr:
	default:
		if p.isCallTarget(e) {
			return
		}
		p.fail(int(e.Start()), "invalid operand of an increment or decrement")
	}
}

// noteUpdate notes the variable that an update expression of the operand e assigns to.
func (p *parser) noteUpdate(e ast.Expr) {
	if id, ok := e.(*ast.Identifier); ok {
		p.noteAssigned(id)
	}
}

// parseMemberName parses the property name after a dot.
func (p *parser) parseMemberName() ast.Expr {
	if p.t.kind == tPrivateName {
		name := &ast.PrivateName{
			Span: span(p.t.start, p.t.end),
			Name: p.t.str,
		}
		p.privateRef(name.Name, name.StartOff)
		p.next()
		return name
	}
	if !p.t.kind.isWord() {
		p.unexpected()
	}
	id := newNode(&p.nodes.identifier, ast.Identifier{
		Span: span(p.t.start, p.t.end),
		Name: p.t.str,
	})
	p.next()
	return id
}

func (p *parser) parseLeftHandSide() ast.Expr {
	start := p.t.start
	var e ast.Expr
	switch p.t.kind {
	case tNew:
		e = p.parseNew()
	case tSuper:
		e = p.parseSuper(true)
	case tImport:
		e = p.parseImportExpr(true)
	default:
		e = p.parsePrimary()
		if p.isArrowEnd(e) {
			return e
		}
	}

	// Each property access, call and tagged template nests the tree one level deeper.
	links := p.links
	var chain bool
	for {
		switch p.t.kind {
		case tDot, tQuestionDot, tLBrack, tLParen, tTemplate:
			p.enterLink()
		}
		switch p.t.kind {
		case tDot:
			p.next()
			prop := p.parseMemberName()
			node := alloc(&p.nodes.member)
			node.Span = span(start, p.prevEnd)
			node.Object = e
			node.Property = prop
			e = node
		case tQuestionDot:
			chain = true
			p.next()
			switch p.t.kind {
			case tLParen:
				args := p.parseArguments()
				node := alloc(&p.nodes.call)
				node.Span = span(start, p.prevEnd)
				node.Callee = e
				node.Args = args
				node.Optional = true
				e = node
			case tLBrack:
				p.next()
				prop := p.parseExpressionIn()
				p.expect(tRBrack)
				node := alloc(&p.nodes.member)
				node.Span = span(start, p.prevEnd)
				node.Object = e
				node.Property = prop
				node.Computed = true
				node.Optional = true
				e = node
			case tTemplate:
				p.failTok("tagged template cannot be used in an optional chain")
			default:
				prop := p.parseMemberName()
				node := alloc(&p.nodes.member)
				node.Span = span(start, p.prevEnd)
				node.Object = e
				node.Property = prop
				node.Optional = true
				e = node
			}
		case tLBrack:
			p.next()
			prop := p.parseExpressionIn()
			p.expect(tRBrack)
			node := alloc(&p.nodes.member)
			node.Span = span(start, p.prevEnd)
			node.Object = e
			node.Property = prop
			node.Computed = true
			e = node
		case tLParen:
			if id, ok := e.(*ast.Identifier); ok && id == p.plainAsync && start == p.arrowStart && !id.Parenthesized && !p.t.nl {
				var arrow bool
				e, arrow = p.parseAsyncCall(id)
				if arrow {
					p.links = links
					return e
				}
				continue
			}
			args := p.parseArguments()
			if id, ok := e.(*ast.Identifier); ok && id.Name == "eval" {
				p.f.use |= useDirectEval
				p.scope.ast.ContainsDirectEval = true
			}
			node := alloc(&p.nodes.call)
			node.Span = span(start, p.prevEnd)
			node.Callee = e
			node.Args = args
			e = node
		case tTemplate:
			if chain {
				p.failTok("tagged template cannot be used in an optional chain")
			}
			quasi := p.parseTemplate(true)
			e = &ast.TaggedTemplate{
				Span:  span(start, p.prevEnd),
				Tag:   e,
				Quasi: quasi,
			}
		default:
			if chain {
				e = &ast.OptionalChain{
					Span: span(start, p.prevEnd),
					Expr: e,
				}
			}
			p.links = links
			return e
		}
	}
}

func (p *parser) parseArguments() []ast.Expr {
	p.next()
	noIn := p.f.noIn
	p.f.noIn = false
	mark := p.exprs.mark()
	for p.t.kind != tRParen {
		if p.t.kind == tEllipsis {
			start := p.t.start
			p.next()
			arg := p.parseAssign()
			p.exprs.push(&ast.SpreadElement{
				Span: span(start, p.prevEnd),
				Arg:  arg,
			})
		} else {
			p.exprs.push(p.parseAssign())
		}
		if p.t.kind != tRParen {
			p.expect(tComma)
		}
	}
	p.next()
	p.f.noIn = noIn
	return p.exprs.take(p.opts.Poll, mark)
}

// arrowHead is the state saved around a construct that can turn out to be an arrow function head.
type arrowHead struct {
	base *scope
	mark int

	// assigned and deferred are the lengths of parser.assigned and parser.deferred, and funcs is
	// parser.funcs, at the start of the construct.
	assigned int
	deferred int
	funcs    int32

	use           usage
	yieldPos      int32
	awaitPos      int32
	awaitIdentPos int32
	noIn          bool
}

func (p *parser) beginArrowHead() arrowHead {
	h := arrowHead{
		base:          p.arrowBase,
		mark:          len(p.pending),
		assigned:      len(p.assigned),
		deferred:      len(p.deferred),
		funcs:         p.funcs,
		use:           p.f.use,
		yieldPos:      p.f.yieldPos,
		awaitPos:      p.f.awaitPos,
		awaitIdentPos: p.f.awaitIdentPos,
		noIn:          p.f.noIn,
	}
	p.arrowBase = p.scope
	p.f.use = 0
	p.f.yieldPos = 0
	p.f.awaitPos = 0
	p.f.awaitIdentPos = 0
	p.f.noIn = false
	return h
}

// endArrowHead restores the state saved in h and returns the usage collected inside the construct.
// It reports the errors that apply when the construct is an arrow function head.
func (p *parser) endArrowHead(h *arrowHead, arrow, async bool) usage {
	inner := p.f.use
	if arrow {
		if p.f.yieldPos != 0 {
			p.fail(int(p.f.yieldPos-1), "yield expression is not allowed in formal parameters")
		}
		if p.f.awaitPos != 0 {
			p.fail(int(p.f.awaitPos-1), "await expression is not allowed in formal parameters")
		}
		if async && p.f.awaitIdentPos != 0 {
			p.fail(int(p.f.awaitIdentPos-1), "await is not a valid identifier here")
		}
	}
	p.arrowBase = h.base
	if !arrow {
		if h.base != p.scope {
			p.pending = p.pending[:h.mark]
		}
		if p.skipsAssigned() {
			p.assigned = p.assigned[:h.assigned]
		}
	}
	p.f.use = h.use | inner
	if h.yieldPos != 0 {
		p.f.yieldPos = h.yieldPos
	}
	if h.awaitPos != 0 {
		p.f.awaitPos = h.awaitPos
	}
	if h.awaitIdentPos != 0 {
		p.f.awaitIdentPos = h.awaitIdentPos
	}
	p.f.noIn = h.noIn
	return inner
}

// patErrOf returns the offset plus one of the error that applies when e, which was just parsed
// as an element of a possible pattern, becomes part of a pattern. Zero means none.
func (p *parser) patErrOf(e ast.Expr) int32 {
	if e == p.lastParen {
		switch e.(type) {
		case *ast.ObjectLit, *ast.ArrayLit, *ast.AssignExpr:
			return e.Start() + 1
		}
	}
	if e == p.patNode {
		return p.patErr
	}
	return 0
}

// parseAsyncCall parses the arguments after the identifier async, which are either the arguments of
// a call or the parameters of an async arrow function. The current token is '('.
func (p *parser) parseAsyncCall(id *ast.Identifier) (e ast.Expr, arrow bool) {
	h := p.beginArrowHead()
	p.next()
	var args []ast.Expr
	var cover, patErr int32
	for p.t.kind != tRParen {
		if p.t.kind == tEllipsis {
			start := p.t.start
			p.next()
			arg, c := p.parseAssignCover(true)
			if cover == 0 {
				cover = c
			}
			if patErr == 0 {
				patErr = p.patErrOf(arg)
			}
			args = append(args, &ast.SpreadElement{
				Span: span(start, p.prevEnd),
				Arg:  arg,
			})
			if p.t.kind == tComma && patErr == 0 {
				patErr = p.t.start + 1
			}
		} else {
			arg, c := p.parseAssignCover(true)
			if cover == 0 {
				cover = c
			}
			if patErr == 0 {
				patErr = p.patErrOf(arg)
			}
			args = append(args, arg)
		}
		if p.t.kind != tRParen {
			p.expect(tComma)
		}
	}
	p.next()

	if p.t.kind != tArrow || p.t.nl {
		p.endArrowHead(&h, false, false)
		if cover != 0 {
			p.failCover(cover)
		}
		node := alloc(&p.nodes.call)
		node.Span = span(id.StartOff, p.prevEnd)
		node.Callee = id
		node.Args = args
		return node, false
	}

	inner := p.endArrowHead(&h, true, true)
	if patErr != 0 {
		p.fail(int(patErr-1), "invalid destructuring target")
	}
	params := make([]ast.Pattern, len(args))
	for i, a := range args {
		if s, ok := a.(*ast.SpreadElement); ok {
			if i != len(args)-1 {
				p.fail(int(s.StartOff), "rest parameter must be the last parameter")
			}
			params[i] = &ast.RestElement{
				Span:   s.Span,
				Target: p.toPattern(s.Arg, true),
			}
			continue
		}
		params[i] = p.toElement(a, true)
	}
	return p.parseArrow(id.StartOff, params, true, inner, &h), true
}

func (p *parser) parseParen() ast.Expr {
	start := p.t.start
	canArrow := p.arrowStart == start
	h := p.beginArrowHead()
	p.next()

	var first ast.Expr
	var exprs []ast.Expr
	var rest *ast.RestElement
	var cover, patErr, trailingComma int32
	for p.t.kind != tRParen {
		if p.t.kind == tEllipsis {
			restStart := p.t.start
			p.next()
			target := p.parseBindingTarget()
			rest = &ast.RestElement{
				Span:   span(restStart, p.prevEnd),
				Target: target,
			}
			if p.t.kind != tRParen {
				p.unexpected()
			}
			break
		}
		e, c := p.parseAssignCover(true)
		if cover == 0 {
			cover = c
		}
		if patErr == 0 {
			patErr = p.patErrOf(e)
		}
		if first == nil {
			first = e
		} else {
			if exprs == nil {
				exprs = append(exprs, first)
			}
			exprs = append(exprs, e)
		}
		if p.t.kind != tComma {
			break
		}
		commaPos := p.t.start
		p.next()
		if p.t.kind == tRParen {
			trailingComma = commaPos + 1
		}
	}
	end := p.t.end
	p.expect(tRParen)

	if canArrow && p.t.kind == tArrow && !p.t.nl {
		inner := p.endArrowHead(&h, true, false)
		if patErr != 0 {
			p.fail(int(patErr-1), "invalid destructuring target")
		}
		var params []ast.Pattern
		if exprs != nil {
			params = make([]ast.Pattern, 0, len(exprs)+1)
			for _, e := range exprs {
				params = append(params, p.toElement(e, true))
			}
		} else if first != nil {
			params = append(params, p.toElement(first, true))
		}
		if rest != nil {
			params = append(params, rest)
		}
		return p.parseArrow(start, params, false, inner, &h)
	}

	p.endArrowHead(&h, false, false)
	if rest != nil {
		p.fail(int(rest.StartOff), "unexpected token '...'")
	}
	if first == nil {
		p.fail(int(end-1), "unexpected token ')'")
	}
	if trailingComma != 0 {
		p.fail(int(trailingComma-1), "unexpected token ','")
	}
	if cover != 0 {
		p.failCover(cover)
	}
	result := first
	if exprs != nil {
		result = &ast.SequenceExpr{
			Span:  span(first.Start(), exprs[len(exprs)-1].End()),
			Exprs: exprs,
		}
	}
	if id, ok := result.(*ast.Identifier); ok {
		id.Parenthesized = true
	}
	p.lastParen = result
	return result
}

// parseArrow parses an arrow function from its '=>' token on.
// use is the usage collected in the parameters, and h is the state saved around them, or nil when they
// are a single identifier.
func (p *parser) parseArrow(start int32, params []ast.Pattern, async bool, use usage, h *arrowHead) ast.Expr {
	fn := alloc(&p.nodes.function)
	fn.Params = params
	fn.Arrow = true
	fn.Async = async
	fn.StartOff = start
	p.setParamInfo(fn)

	outer := p.scope
	noIn := p.f.noIn
	saved := p.enterFunction(fn)
	if h != nil {
		n := len(p.pending)
		registered := outer == p.arrowBase
		if registered {
			n--
		}
		for _, s := range p.pending[h.mark:n] {
			p.step()
			s.Parent = fn.Scope
			if s.ContainsDirectEval {
				fn.Scope.ContainsDirectEval = true
			}
		}
		p.pending = p.pending[:h.mark]
		if registered {
			p.pending = append(p.pending, fn.Scope)
		}

		// The parameters are code of the arrow function. The assignment expressions that became
		// parameters assign to nothing.
		p.f.assignedBase = h.assigned
		p.f.funcsBefore = h.funcs
		p.deferred = p.deferred[:h.deferred]
	}
	p.f.use = use
	if use&useDirectEval != 0 {
		fn.Scope.ContainsDirectEval = true
	}

	p.next()
	if p.t.kind == tLBrace {
		p.next()
		body := p.parseDirectives(fn)
		p.declareArrowParams(fn, saved)
		fn.Body = p.parseStatementList(body, tRBrace)
		fn.EndOff = p.t.end
		p.leaveFunction(fn, saved)
		p.next()
		return fn
	}
	p.declareArrowParams(fn, saved)
	p.f.noIn = noIn
	fn.ExprBody = p.parseAssign()
	fn.EndOff = p.prevEnd
	p.leaveFunction(fn, saved)
	return fn
}

// declareArrowParams declares the parameters of the arrow function fn, which are in the
// function whose state is outer as far as await and yield are concerned.
func (p *parser) declareArrowParams(fn *ast.Function, outer fnState) {
	reserved, yield := p.f.awaitReserved, p.f.yield
	p.f.awaitReserved, p.f.yield = outer.awaitIsReserved(), outer.yield
	p.declareParams(fn)
	p.f.awaitReserved, p.f.yield = reserved, yield
}

func (p *parser) parseNew() ast.Expr {
	start := p.t.start
	p.enter()
	p.next()
	if p.eat(tDot) {
		if !p.isWord("target") {
			p.unexpected()
		}
		if !p.f.newTarget {
			p.fail(int(start), "new.target is not allowed here")
		}
		p.f.use |= useNewTarget
		p.next()
		p.leave()
		return &ast.NewTargetExpr{
			Span: span(start, p.prevEnd),
		}
	}

	calleeStart := p.t.start
	var callee ast.Expr
	switch p.t.kind {
	case tNew:
		callee = p.parseNew()
	case tSuper:
		callee = p.parseSuper(false)
	case tImport:
		callee = p.parseImportExpr(false)
	default:
		callee = p.parsePrimary()
	}
	links := p.links
loop:
	for {
		switch p.t.kind {
		case tDot, tLBrack, tTemplate:
			p.enterLink()
		}
		switch p.t.kind {
		case tDot:
			p.next()
			prop := p.parseMemberName()
			node := alloc(&p.nodes.member)
			node.Span = span(calleeStart, p.prevEnd)
			node.Object = callee
			node.Property = prop
			callee = node
		case tLBrack:
			p.next()
			prop := p.parseExpressionIn()
			p.expect(tRBrack)
			node := alloc(&p.nodes.member)
			node.Span = span(calleeStart, p.prevEnd)
			node.Object = callee
			node.Property = prop
			node.Computed = true
			callee = node
		case tTemplate:
			quasi := p.parseTemplate(true)
			callee = &ast.TaggedTemplate{
				Span:  span(calleeStart, p.prevEnd),
				Tag:   callee,
				Quasi: quasi,
			}
		case tQuestionDot:
			p.failTok("optional chain cannot be used as the operand of new")
		default:
			break loop
		}
	}
	p.links = links
	var args []ast.Expr
	if p.t.kind == tLParen {
		args = p.parseArguments()
	}
	p.leave()
	node := alloc(&p.nodes.newExpr)
	node.Span = span(start, p.prevEnd)
	node.Callee = callee
	node.Args = args
	return node
}

// parseSuper parses super together with the property access or call that must follow it.
func (p *parser) parseSuper(allowCall bool) ast.Expr {
	start := p.t.start
	sup := &ast.SuperExpr{
		Span: span(start, p.t.end),
	}
	p.next()
	switch p.t.kind {
	case tLParen:
		if !allowCall || !p.f.superCall {
			p.fail(int(start), "super call is not allowed here")
		}
		p.f.use |= useSuperCall
		args := p.parseArguments()
		node := alloc(&p.nodes.call)
		node.Span = span(start, p.prevEnd)
		node.Callee = sup
		node.Args = args
		return node
	case tDot:
		if !p.f.superProp {
			p.fail(int(start), "super property access is not allowed here")
		}
		// A super property reference resolves the this binding.
		p.f.use |= useSuperProp | useThis
		p.next()
		if !p.t.kind.isWord() {
			p.unexpected()
		}
		prop := p.parseMemberName()
		node := alloc(&p.nodes.member)
		node.Span = span(start, p.prevEnd)
		node.Object = sup
		node.Property = prop
		return node
	case tLBrack:
		if !p.f.superProp {
			p.fail(int(start), "super property access is not allowed here")
		}
		// A super property reference resolves the this binding.
		p.f.use |= useSuperProp | useThis
		p.next()
		prop := p.parseExpressionIn()
		p.expect(tRBrack)
		node := alloc(&p.nodes.member)
		node.Span = span(start, p.prevEnd)
		node.Object = sup
		node.Property = prop
		node.Computed = true
		return node
	}
	p.fail(int(start), "super must be followed by a property access or a call")
	return nil
}

// parseImportExpr parses import.meta or, when allowCall is set, a dynamic import.
func (p *parser) parseImportExpr(allowCall bool) ast.Expr {
	start := p.t.start
	p.next()
	switch p.t.kind {
	case tDot:
		p.next()
		phase := ast.PhaseEvaluation
		switch {
		case p.isWord("defer"):
			phase = ast.PhaseDefer
		case p.isWord("source"):
			phase = ast.PhaseSource
		case p.isWord("meta"):
			if !p.module || p.propertyNameOnly {
				p.fail(int(start), "import.meta is only allowed in a module")
			}
			p.next()
			return &ast.ImportMetaExpr{
				Span: span(start, p.prevEnd),
			}
		default:
			p.unexpected()
		}
		p.next()
		if p.t.kind != tLParen {
			p.unexpected()
		}
		return p.parseImportCall(start, phase, allowCall)
	case tLParen:
		return p.parseImportCall(start, ast.PhaseEvaluation, allowCall)
	}
	p.unexpected()
	return nil
}

// parseImportCall parses the arguments of a dynamic import of the phase, which started at start.
// The current token is the opening parenthesis.
func (p *parser) parseImportCall(start int32, phase ast.ImportPhase, allowCall bool) ast.Expr {
	if !allowCall {
		p.fail(int(start), "import call cannot be the operand of new")
	}
	p.next()
	c := &ast.ImportCall{
		Phase: phase,
	}
	c.Source = p.parseAssignIn()
	if p.eat(tComma) && p.t.kind != tRParen {
		c.Options = p.parseAssignIn()
		p.eat(tComma)
	}
	p.expect(tRParen)
	c.Span = span(start, p.prevEnd)
	return c
}

func (p *parser) checkOctal() {
	if p.t.octal && p.f.strict {
		p.failTok("octal literals and octal escape sequences are not allowed in strict mode")
	}
}

func (p *parser) parseStringLit() *ast.StringLit {
	start, end := p.t.start, p.t.end
	lit := newNode(&p.nodes.str, ast.StringLit{
		Span:  span(start, end),
		Value: wtf8.String(p.consumeString()),
	})
	return lit
}

func (p *parser) parsePrimary() ast.Expr {
	start := p.t.start
	switch p.t.kind {
	case tIdent:
		return p.parseIdentPrimary()
	case tNumber:
		p.checkOctal()
		lit := newNode(&p.nodes.number, ast.NumberLit{
			Span:  span(start, p.t.end),
			Value: p.t.num,
		})
		p.next()
		return lit
	case tBigInt:
		lit := p.bigIntLit()
		p.next()
		return lit
	case tString:
		return p.parseStringLit()
	case tTemplate:
		return p.parseTemplate(false)
	case tDiv, tDivAssign:
		p.rescanRegExp()
		pattern, flags := wtf8.String(p.t.str), wtf8.String(p.t.raw)
		if err := regexp.Validate(p.opts.Poll, pattern, flags); err != nil {
			p.fail(int(start), err.Error())
		}
		lit := &ast.RegExpLit{
			Span:    span(start, p.t.end),
			Pattern: pattern,
			Flags:   flags,
		}
		p.next()
		return lit
	case tThis:
		p.f.use |= useThis
		p.next()
		return newNode(&p.nodes.this, ast.ThisExpr{
			Span: span(start, p.prevEnd),
		})
	case tNull:
		p.next()
		return &ast.NullLit{
			Span: span(start, p.prevEnd),
		}
	case tTrue, tFalse:
		lit := &ast.BoolLit{
			Span:  span(start, p.t.end),
			Value: p.t.kind == tTrue,
		}
		p.next()
		return lit
	case tLParen:
		return p.parseParen()
	case tLBrack:
		return p.parseArray()
	case tLBrace:
		return p.parseObject()
	case tFunction:
		return p.parseFunctionExpr(start, false)
	case tClass:
		return p.parseClass(false, false)
	case tAt:
		decorators := p.parseDecorators()
		if p.t.kind != tClass {
			p.unexpected()
		}
		cls := p.parseClass(false, false)
		cls.Decorators = decorators
		cls.StartOff = start
		return cls
	}
	p.unexpected()
	return nil
}

func (p *parser) parseIdentPrimary() ast.Expr {
	start := p.t.start
	canArrow := p.arrowStart == start
	id := newNode(&p.nodes.identifier, ast.Identifier{
		Span: span(start, p.t.end),
		Name: p.t.str,
	})
	async := p.isWord("async")
	p.next()
	if async {
		p.plainAsync = id
		if p.t.kind == tFunction && !p.t.nl {
			return p.parseFunctionExpr(start, true)
		}
		if canArrow && p.t.kind == tIdent && !p.t.nl {
			param := newNode(&p.nodes.identifier, ast.Identifier{
				Span: span(p.t.start, p.t.end),
				Name: p.t.str,
			})
			p.next()
			if p.t.kind != tArrow || p.t.nl {
				p.unexpected()
			}
			return p.parseArrow(start, []ast.Pattern{param}, true, 0, nil)
		}
	}
	if canArrow && p.t.kind == tArrow && !p.t.nl {
		p.noteAwaitIdent(id.Name, start)
		return p.parseArrow(start, []ast.Pattern{id}, false, 0, nil)
	}
	p.checkIdent(id.Name, start, false)
	if id.Name == "arguments" {
		if p.f.noArguments {
			p.fail(int(start), "arguments is not allowed in a class field initializer or a static block")
		}
		p.f.use |= useArguments
	}
	return id
}

func (p *parser) parseTemplate(tagged bool) *ast.TemplateLit {
	t := &ast.TemplateLit{}
	t.StartOff = p.t.start
	for {
		if !p.t.cooked && !tagged {
			p.failTok("invalid escape sequence in template literal")
		}
		t.Quasis = append(t.Quasis, ast.TemplateElement{
			Span:      span(p.t.start, p.t.end),
			Cooked:    wtf8.String(p.t.str),
			Raw:       wtf8.String(p.t.raw),
			HasCooked: p.t.cooked,
		})
		tail := p.t.tail
		p.next()
		if tail {
			break
		}
		t.Exprs = append(t.Exprs, p.parseExpressionIn())
		if p.t.kind != tRBrace {
			p.unexpected()
		}
		p.rescanTemplateContinuation()
	}
	t.EndOff = p.prevEnd
	return t
}

func (p *parser) parseArray() ast.Expr {
	arr := newNode(&p.nodes.array, ast.ArrayLit{})
	arr.StartOff = p.t.start
	p.next()
	noIn := p.f.noIn
	p.f.noIn = false
	var cover, patErr int32
	mark := p.exprs.mark()
	for p.t.kind != tRBrack {
		if p.t.kind == tComma {
			p.next()
			p.exprs.push(nil)
			continue
		}
		if p.t.kind == tEllipsis {
			start := p.t.start
			p.next()
			arg, c := p.parseAssignCover(true)
			if cover == 0 {
				cover = c
			}
			if patErr == 0 {
				patErr = p.patErrOf(arg)
			}
			p.exprs.push(&ast.SpreadElement{
				Span: span(start, p.prevEnd),
				Arg:  arg,
			})
			if p.t.kind == tComma && patErr == 0 {
				patErr = p.t.start + 1
			}
		} else {
			e, c := p.parseAssignCover(true)
			if cover == 0 {
				cover = c
			}
			if patErr == 0 {
				patErr = p.patErrOf(e)
			}
			p.exprs.push(e)
		}
		if p.t.kind != tRBrack {
			p.expect(tComma)
		}
	}
	p.next()
	arr.Elements = p.exprs.take(p.opts.Poll, mark)
	p.f.noIn = noIn
	arr.EndOff = p.prevEnd
	if cover != 0 {
		p.cover, p.coverNode = cover, arr
	}
	p.patNode, p.patErr = arr, patErr
	return arr
}

func (p *parser) parseObject() ast.Expr {
	obj := newNode(&p.nodes.object, ast.ObjectLit{})
	obj.StartOff = p.t.start
	p.next()
	noIn := p.f.noIn
	p.f.noIn = false
	var cover, patErr int32
	var hasProto bool
	mark := p.props.mark()
	for p.t.kind != tRBrace {
		var prop ast.Property
		p.parseProperty(&prop, &cover, &patErr, &hasProto)
		p.props.push(prop)
		if p.t.kind != tRBrace {
			if prop.Kind == ast.PropertySpread && p.t.kind == tComma && patErr == 0 {
				patErr = p.t.start + 1
			}
			p.expect(tComma)
		}
	}
	p.next()
	p.f.noIn = noIn
	obj.Properties = p.props.take(p.opts.Poll, mark)
	obj.EndOff = p.prevEnd
	if cover != 0 {
		p.cover, p.coverNode = cover, obj
	}
	p.patNode, p.patErr = obj, patErr
	return obj
}

func isPropertyKeyEnd(k tokKind) bool {
	switch k {
	case tLParen, tColon, tComma, tRBrace, tAssign:
		return true
	}
	return false
}

// parsePropertyKey parses a property name and reports whether it is computed.
func (p *parser) parsePropertyKey(allowPrivate bool) (ast.Expr, bool) {
	start := p.t.start
	switch k := p.t.kind; {
	case k.isWord():
		id := newNode(&p.nodes.identifier, ast.Identifier{
			Span: span(start, p.t.end),
			Name: p.t.str,
		})
		p.next()
		return id, false
	case k == tString:
		return p.parseStringLit(), false
	case k == tNumber:
		p.checkOctal()
		lit := newNode(&p.nodes.number, ast.NumberLit{
			Span:  span(start, p.t.end),
			Value: p.t.num,
		})
		p.next()
		return lit, false
	case k == tBigInt:
		lit := p.bigIntLit()
		p.next()
		return lit, false
	case k == tLBrack:
		p.next()
		e := p.parseAssignIn()
		p.expect(tRBrack)
		return e, true
	case k == tPrivateName && allowPrivate:
		name := &ast.PrivateName{
			Span: span(start, p.t.end),
			Name: p.t.str,
		}
		p.next()
		return name, false
	}
	p.unexpected()
	return nil, false
}

func (p *parser) parseProperty(prop *ast.Property, cover, patErr *int32, hasProto *bool) {
	start := p.t.start
	if p.t.kind == tEllipsis {
		p.next()
		arg, c := p.parseAssignCover(true)
		if *cover == 0 {
			*cover = c
		}
		if *patErr == 0 {
			*patErr = p.patErrOf(arg)
		}
		prop.Span = span(start, p.prevEnd)
		prop.Kind = ast.PropertySpread
		prop.Value = arg
		return
	}

	var async, generator bool
	keyKind := p.t.kind
	if p.t.kind == tIdent && !p.t.esc && (p.t.str == "get" || p.t.str == "set" || p.t.str == "async") {
		id := newNode(&p.nodes.identifier, ast.Identifier{
			Span: span(start, p.t.end),
			Name: p.t.str,
		})
		p.next()
		switch {
		case isPropertyKeyEnd(p.t.kind) || id.Name == "async" && p.t.nl:
			prop.Key = id
		case id.Name == "get":
			prop.Kind = ast.PropertyGet
		case id.Name == "set":
			prop.Kind = ast.PropertySet
		default:
			async = true
			generator = p.eat(tMul)
		}
	} else if p.eat(tMul) {
		generator = true
	}
	if prop.Key == nil {
		keyKind = p.t.kind
		prop.Key, prop.Computed = p.parsePropertyKey(false)
	}

	switch {
	case prop.Kind != ast.PropertyInit || async || generator || p.t.kind == tLParen:
		fn := alloc(&p.nodes.function)
		fn.Method = true
		fn.Async = async
		fn.Generator = generator
		fn.Getter = prop.Kind == ast.PropertyGet
		fn.Setter = prop.Kind == ast.PropertySet
		if prop.Kind == ast.PropertyInit {
			prop.Kind = ast.PropertyMethod
		}
		p.parseMethod(fn, start)
		prop.Value = fn
	case p.t.kind == tColon:
		p.next()
		value, c := p.parseAssignCover(true)
		if *cover == 0 {
			*cover = c
		}
		if *patErr == 0 {
			*patErr = p.patErrOf(value)
		}
		prop.Value = value
		if !prop.Computed {
			var isProto bool
			switch k := prop.Key.(type) {
			case *ast.Identifier:
				isProto = k.Name == "__proto__"
			case *ast.StringLit:
				isProto = k.Value == "__proto__"
			}
			if isProto {
				if *hasProto && *cover == 0 {
					*cover = -(prop.Key.Start() + 1)
				}
				*hasProto = true
			}
		}
	default:
		if keyKind != tIdent {
			if keyKind.isWord() {
				p.fail(int(start), "unexpected token '"+prop.Key.(*ast.Identifier).Name+"'")
			}
			p.unexpected()
		}
		id := prop.Key.(*ast.Identifier)
		p.checkIdent(id.Name, id.StartOff, false)
		if id.Name == "arguments" {
			if p.f.noArguments {
				p.fail(int(id.StartOff), "arguments is not allowed in a class field initializer or a static block")
			}
			p.f.use |= useArguments
		}
		prop.Shorthand = true
		prop.Value = id
		if p.t.kind == tAssign {
			if *cover == 0 {
				*cover = p.t.start + 1
			}
			p.next()
			def := p.parseAssignIn()
			node := alloc(&p.nodes.assign)
			node.Span = span(id.StartOff, p.prevEnd)
			node.Target = p.toSimpleTarget(id)
			node.Value = def
			prop.Value = node
		}
	}
	prop.Span = span(start, p.prevEnd)
}

// bigIntLit returns the literal of the current token, a BigInt.
func (p *parser) bigIntLit() *ast.BigIntLit {
	v, _ := numconv.ParseBigInt(p.opts.Poll, p.t.str, int(p.t.radix))
	return &ast.BigIntLit{
		Span:  span(p.t.start, p.t.end),
		Value: v,
	}
}
