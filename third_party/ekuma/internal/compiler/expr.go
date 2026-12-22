// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler

import (
	"math"
	"slices"
	"strconv"

	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

var binaryOps = [ast.OpDec + 1]bytecode.Opcode{
	ast.OpAdd:        bytecode.OpAdd,
	ast.OpSub:        bytecode.OpSub,
	ast.OpMul:        bytecode.OpMul,
	ast.OpDiv:        bytecode.OpDiv,
	ast.OpMod:        bytecode.OpMod,
	ast.OpExp:        bytecode.OpExp,
	ast.OpShl:        bytecode.OpShl,
	ast.OpShr:        bytecode.OpShr,
	ast.OpUShr:       bytecode.OpUShr,
	ast.OpBitAnd:     bytecode.OpBitAnd,
	ast.OpBitOr:      bytecode.OpBitOr,
	ast.OpBitXor:     bytecode.OpBitXor,
	ast.OpEq:         bytecode.OpEq,
	ast.OpNe:         bytecode.OpNe,
	ast.OpStrictEq:   bytecode.OpStrictEq,
	ast.OpStrictNe:   bytecode.OpStrictNe,
	ast.OpLt:         bytecode.OpLt,
	ast.OpLe:         bytecode.OpLe,
	ast.OpGt:         bytecode.OpGt,
	ast.OpGe:         bytecode.OpGe,
	ast.OpIn:         bytecode.OpIn,
	ast.OpInstanceof: bytecode.OpInstanceof,
}

// constOps are the operators that have a form with a constant right operand.
var constOps = [ast.OpDec + 1]bytecode.Opcode{
	ast.OpAdd:    bytecode.OpAddK,
	ast.OpSub:    bytecode.OpSubK,
	ast.OpMul:    bytecode.OpMulK,
	ast.OpDiv:    bytecode.OpDivK,
	ast.OpMod:    bytecode.OpModK,
	ast.OpBitOr:  bytecode.OpBitOrK,
	ast.OpBitAnd: bytecode.OpBitAndK,
	ast.OpShl:    bytecode.OpShlK,
	ast.OpShr:    bytecode.OpShrK,
	ast.OpUShr:   bytecode.OpUShrK,
}

// constArg returns the C operand for op with the constant right operand k: an immediate int32
// for bitwise and shift operators (masked below 32 for shifts), or a Consts index otherwise.
func (f *fn) constArg(op bytecode.Opcode, k float64) int32 {
	switch op {
	case bytecode.OpBitOrK, bytecode.OpBitAndK:
		return numconv.ToInt32(k)
	case bytecode.OpShlK, bytecode.OpShrK, bytecode.OpUShrK:
		return int32(numconv.ToUint32(k) & 31)
	}
	return f.constNum(k)
}

// numberLit returns the value of e when it is a numeric literal, possibly negated.
func numberLit(e ast.Expr) (float64, bool) {
	switch e := e.(type) {
	case *ast.NumberLit:
		return e.Value, true
	case *ast.UnaryExpr:
		if e.Op == ast.OpNeg {
			if n, ok := e.Arg.(*ast.NumberLit); ok {
				return -n.Value, true
			}
		}
	}
	return 0, false
}

// pure reports whether evaluating e cannot run any other code.
func (f *fn) pure(e ast.Expr) bool {
	f.c.step()
	switch e := e.(type) {
	case *ast.NumberLit, *ast.StringLit, *ast.BoolLit, *ast.NullLit, *ast.ThisExpr, *ast.BigIntLit:
		return true
	case *ast.Identifier:
		return f.localReg(e.Name) >= 0
	case *ast.UnaryExpr:
		if e.Op == ast.OpNot {
			return f.pure(e.Arg)
		}
		_, ok := numberLit(e)
		return ok
	}
	return false
}

// inert reports whether evaluating e can neither run other code nor throw, and gives a value
// that other code cannot change.
func (f *fn) inert(e ast.Expr) bool {
	f.c.step()
	switch e := e.(type) {
	case *ast.NumberLit, *ast.StringLit, *ast.BoolLit, *ast.NullLit, *ast.BigIntLit:
		return true
	case *ast.Identifier:
		if e.Name == "undefined" && f.resolve(e.Name).kind == refGlobal && f.dynDepth(e.Name) == 0 {
			// The global undefined cannot be changed.
			return true
		}
		return f.localReg(e.Name) >= 0 && !f.otherCodeAssigns(e.Name)
	case *ast.UnaryExpr:
		if e.Op == ast.OpNot || e.Op == ast.OpVoid {
			return f.inert(e.Arg)
		}
		_, ok := numberLit(e)
		return ok
	}
	return false
}

// singleWrite reports whether compiling e into a register writes that register only
// after everything e reads was read, so that the register may be one that e reads.
func (f *fn) singleWrite(e ast.Expr) bool {
	f.c.step()
	if f.c.conservativeAssignments {
		return false
	}
	switch e := e.(type) {
	case *ast.NumberLit, *ast.StringLit, *ast.BoolLit, *ast.NullLit, *ast.Identifier, *ast.ThisExpr,
		*ast.BigIntLit, *ast.BinaryExpr, *ast.CallExpr, *ast.NewExpr, *ast.Function, *ast.RegExpLit,
		*ast.ObjectLit, *ast.ArrayLit, *ast.TemplateLit:
		return true
	case *ast.MemberExpr:
		return !e.Optional
	case *ast.SequenceExpr:
		// The expressions before the last one are evaluated for their effects only.
		return f.singleWrite(e.Exprs[len(e.Exprs)-1])
	case *ast.CondExpr:
		return f.singleWrite(e.Consequent) && f.singleWrite(e.Alternate)
	case *ast.AssignExpr:
		switch target := e.Target.(type) {
		case *ast.MemberExpr:
			// The assignment publishes its held result after the store succeeds.
			return true
		case *ast.Identifier:
			// The assignment writes the local variable, and writes the register only when it
			// copies the variable to it at the end.
			if f.assignableReg(target.Name) < 0 {
				return false
			}
			switch e.Op {
			case ast.OpNone:
				return true
			case ast.OpAnd, ast.OpOr, ast.OpCoalesce:
				return false
			}
			return !f.clobbers(target.Name, e.Value)
		}
		return false
	case *ast.UnaryExpr:
		return e.Op != ast.OpDelete
	}
	return false
}

// clobbers reports whether evaluating e can change the local variable name.
func (f *fn) clobbers(name string, e ast.Expr) bool {
	f.c.step()
	return e != nil && !f.pure(e) && (f.otherCodeAssigns(name) || f.c.assignsTo(e, name))
}

// otherCodeAssigns reports whether code run by an operation, such as a getter or a function
// called from it, can change the local variable name.
func (f *fn) otherCodeAssigns(name string) bool {
	return f.mutated[name] || f.anyMutated || f.nestedAssigns(name)
}

// bindingOperand evaluates e in a local binding when possible. A negative register
// means e still needs to be evaluated. An empty name marks an immutable value.
func (f *fn) bindingOperand(e ast.Expr) (reg int32, name string) {
	if f.c.conservativeAssignments {
		return -1, ""
	}
	switch e := e.(type) {
	case *ast.ThisExpr:
		// localReg excludes the uninitialized this of a derived constructor.
		return f.localReg("this"), ""
	case *ast.Identifier:
		return f.localReg(e.Name), e.Name
	case *ast.AssignExpr:
		if id, ok := e.Target.(*ast.Identifier); ok {
			if r := f.assignableReg(id.Name); r >= 0 {
				f.assign(e, -1)
				return r, id.Name
			}
		}
	case *ast.UpdateExpr:
		if id, ok := e.Arg.(*ast.Identifier); ok && e.Prefix {
			if r := f.assignableReg(id.Name); r >= 0 {
				f.expr(e, r)
				return r, id.Name
			}
		}
	}
	return -1, ""
}

// heldOperand evaluates e and keeps its value through the operations that follow.
// clobbers reports whether those operations can overwrite the named binding.
func (f *fn) heldOperand(e ast.Expr, clobbers func(name string) bool) int32 {
	r, name := f.bindingOperand(e)
	if r < 0 {
		return f.exprNew(e)
	}
	if name != "" && clobbers != nil && clobbers(name) {
		t := f.newReg()
		f.emit(bytecode.OpMove, t, r, 0)
		return t
	}
	return r
}

// immediateOperand evaluates e for an instruction that reads its operands next.
func (f *fn) immediateOperand(e ast.Expr) int32 {
	return f.heldOperand(e, nil)
}

// operandBefore evaluates e and keeps its value through evaluation of next.
func (f *fn) operandBefore(e, next ast.Expr) int32 {
	return f.heldOperand(e, func(name string) bool {
		return f.clobbers(name, next)
	})
}

// exprNew compiles e into a newly allocated register and returns it.
func (f *fn) exprNew(e ast.Expr) int32 {
	r := f.newReg()
	f.exprInto(e, r, true)
	return r
}

// condNew compiles the conditional n into the register dst, which nothing else reads before n is
// done, when n is x ? x : y for a local variable x, and reports whether it did.
func (f *fn) condNew(n *ast.CondExpr, dst int32) bool {
	if t, ok := n.Test.(*ast.Identifier); ok {
		// Reading a local variable twice is reading it once, so x ? x : y is x || y. y cannot
		// read dst, which x is written to first.
		if c, ok := n.Consequent.(*ast.Identifier); ok && c.Name == t.Name && f.localReg(t.Name) >= 0 {
			f.expr(n.Test, dst)
			skip := f.emit(bytecode.OpJumpIf, 0, dst, 0)
			f.expr(n.Alternate, dst)
			f.patch(skip)
			return true
		}
	}
	return false
}

// effect compiles e for its side effects only.
func (f *fn) effect(e ast.Expr) {
	mark := f.top
	switch e := e.(type) {
	case *ast.AssignExpr:
		f.assign(e, -1)
	case *ast.UpdateExpr:
		f.update(e, -1)
	case *ast.CallExpr:
		f.call(e, -1)
	case *ast.NewExpr:
		f.newExpr(e, -1)
	case *ast.SequenceExpr:
		for _, x := range e.Exprs {
			f.c.step()
			f.effect(x)
		}
	case *ast.Identifier:
		if f.localReg(e.Name) < 0 {
			f.expr(e, f.newReg())
		}
	case *ast.NumberLit, *ast.StringLit, *ast.BoolLit, *ast.NullLit, *ast.Function:
	default:
		f.expr(e, f.newReg())
	}
	f.free(mark)
}

// expr compiles e and leaves its value in the register dst.
func (f *fn) expr(e ast.Expr, dst int32) {
	f.exprInto(e, dst, false)
}

// exprInto is like expr. With fresh, nothing else reads dst before e is done.
func (f *fn) exprInto(e ast.Expr, dst int32, fresh bool) {
	f.c.step()
	switch e := e.(type) {
	case *ast.NumberLit:
		f.number(e.Value, dst)
	case *ast.StringLit:
		f.emit(bytecode.OpLoadK, dst, f.constStr(e.Value), 0)
	case *ast.BigIntLit:
		f.emit(bytecode.OpLoadK, dst, f.constant(bytecode.BigIntConst(e.Value)), 0)
	case *ast.BoolLit:
		if e.Value {
			f.emit(bytecode.OpLoadTrue, dst, 0, 0)
		} else {
			f.emit(bytecode.OpLoadFalse, dst, 0, 0)
		}
	case *ast.NullLit:
		f.emit(bytecode.OpLoadNull, dst, 0, 0)
	case *ast.Identifier:
		r := f.resolve(e.Name)
		if e.Name == "undefined" && r.kind == refGlobal && f.dynDepth(e.Name) == 0 {
			// The global undefined cannot be changed.
			f.emit(bytecode.OpLoadUndef, dst, 0, 0)
			return
		}
		f.setRefPos(e, e.Name, r)
		f.loadVarRef(e.Name, r, dst, false)
	case *ast.ThisExpr:
		f.loadVar("this", dst, false)
	case *ast.NewTargetExpr:
		f.loadVar("new.target", dst, false)
	case *ast.RegExpLit:
		f.emit(bytecode.OpRegExp, dst, f.regExpSite(e), 0)
	case *ast.TemplateLit:
		f.template(e, dst)
	case *ast.TaggedTemplate:
		f.taggedTemplate(e, dst)
	case *ast.ArrayLit:
		f.arrayLit(e, dst, fresh)
	case *ast.ObjectLit:
		if fresh {
			f.objectLitIn(e, dst)
		} else {
			f.objectLit(e, dst)
		}
	case *ast.Function:
		name := ""
		if e.Name != nil {
			name = e.Name.Name
			if e != f.c.dynamic {
				if f.c.isExpression == nil {
					f.c.isExpression = map[*ast.Function]bool{}
				}
				f.c.isExpression[e] = true
			}
		}
		f.closure(e, dst, wtf8.String(name))
	case *ast.Class:
		f.class(e, dst, "", false, -1)
	case *ast.UnaryExpr:
		f.unary(e, dst)
	case *ast.UpdateExpr:
		f.update(e, dst)
	case *ast.BinaryExpr:
		if !f.stringChain(e, dst) {
			f.binary(e, dst)
		}
	case *ast.LogicalExpr:
		f.logical(e, dst)
	case *ast.PrivateInExpr:
		mark := f.top
		name := f.newReg()
		f.loadVar("#"+e.Name.Name, name, false)
		obj := f.immediateOperand(e.Right)
		f.emit(bytecode.OpHasPrivate, dst, obj, name)
		f.free(mark)
	case *ast.AssignExpr:
		f.assign(e, dst)
	case *ast.CondExpr:
		if fresh && f.condNew(e, dst) {
			return
		}
		no := f.jumpIfFalse(e.Test)
		f.expr(e.Consequent, dst)
		end := f.jump()
		f.patchJumps(no)
		f.expr(e.Alternate, dst)
		f.patch(end)
	case *ast.CallExpr:
		f.call(e, dst)
	case *ast.NewExpr:
		f.newExpr(e, dst)
	case *ast.MemberExpr:
		f.member(e, dst)
	case *ast.OptionalChain:
		f.optionalChain(e, dst)
	case *ast.SequenceExpr:
		for i, x := range e.Exprs {
			f.c.step()
			if i < len(e.Exprs)-1 {
				f.effect(x)
			} else {
				f.expr(x, dst)
			}
		}
	case *ast.YieldExpr:
		f.yield(e, dst)
	case *ast.AwaitExpr:
		mark := f.top
		v := f.immediateOperand(e.Arg)
		f.emit(bytecode.OpAwait, dst, v, 0)
		f.free(mark)
	case *ast.SuperExpr:
		f.c.fail(e, "'super' keyword unexpected here")
	case *ast.SpreadElement:
		f.c.fail(e, "unexpected spread element")
	case *ast.ImportCall:
		f.importCall(e, dst)
	case *ast.ImportMetaExpr:
		f.emit(bytecode.OpImportMeta, dst, 0, 0)
	default:
		f.c.fail(e, "unsupported expression %T", e)
	}
}

func (f *fn) number(n float64, dst int32) {
	if i := int32(n); float64(i) == n && (i != 0 || !math.Signbit(n)) {
		f.emit(bytecode.OpLoadInt, dst, i, 0)
		return
	}
	f.emit(bytecode.OpLoadK, dst, f.constNum(n), 0)
}

// binary compiles n after stringChain has ruled out concatenating it in one instruction.
func (f *fn) binary(n *ast.BinaryExpr, dst int32) {
	if _, ok := n.Left.(*ast.BinaryExpr); ok {
		f.binaryChain(n, dst)
		return
	}
	mark := f.top
	l := f.operandBefore(n.Left, n.Right)
	if k, ok := numberLit(n.Right); ok {
		if op := constOps[n.Op]; op != 0 {
			if (op == bytecode.OpBitAndK || op == bytecode.OpShrK) && len(f.f.Code) > 0 {
				if p := &f.f.Code[len(f.f.Code)-1]; p.Op == bytecode.OpGetIndex && p.A >= mark && p.A == l {
					p.Flags |= bytecode.FlagDiscard
				}
			}
			f.emit(op, dst, l, f.constArg(op, k))
			f.free(mark)
			return
		}
	}
	r := f.immediateOperand(n.Right)
	if n.Op == ast.OpIn {
		// OpIn takes the object before the key.
		l, r = r, l
	}
	if n.Op == ast.OpAdd {
		f.markMulAdd(mark, l, r)
	} else if n.Op == ast.OpSub {
		f.markMulSub(mark, l, r)
	}
	f.emit(binaryOps[n.Op], dst, l, r)
	if n.Op == ast.OpInstanceof {
		f.emit(bytecode.OpExtra, f.site("prototype"), 0, 0)
	}
	f.free(mark)
}

// binaryChain compiles a left-nested chain of binary expressions (((e0 op e1) op e2) ... op ek)
// iteratively using a single accumulator register so deep chains neither recurse on the Go stack
// nor allocate a register per link.
func (f *fn) binaryChain(n *ast.BinaryExpr, dst int32) {
	var links []*ast.BinaryExpr
	cur := ast.Expr(n)
	for {
		b, ok := cur.(*ast.BinaryExpr)
		if !ok {
			break
		}
		f.c.step()
		links = append(links, b)
		cur = b.Left
	}
	// cur is e0; links holds [outermost, ..., innermost].
	mark := f.top
	acc := f.newReg()
	first := links[len(links)-1]
	var l int32
	if _, isIdent := cur.(*ast.Identifier); isIdent {
		l = f.operandBefore(cur, first.Right)
	} else {
		f.expr(cur, acc)
		l = acc
	}
	for i, b := range slices.Backward(links) {
		f.c.step()
		out := acc
		if i == 0 {
			out = dst
		}
		rhsMark := f.top
		if k, ok := numberLit(b.Right); ok {
			if op := constOps[b.Op]; op != 0 {
				if (op == bytecode.OpBitAndK || op == bytecode.OpShrK) && len(f.f.Code) > 0 {
					if p := &f.f.Code[len(f.f.Code)-1]; p.Op == bytecode.OpGetIndex && p.A >= mark && p.A == l {
						p.Flags |= bytecode.FlagDiscard
					}
				}
				f.emit(op, out, l, f.constArg(op, k))
				f.free(rhsMark)
				l = acc
				continue
			}
		}
		r := f.immediateOperand(b.Right)
		lhs, rhs := l, r
		if b.Op == ast.OpIn {
			// OpIn takes the object before the key.
			lhs, rhs = rhs, lhs
		}
		if b.Op == ast.OpAdd {
			f.markMulAdd(mark, lhs, rhs)
		} else if b.Op == ast.OpSub {
			f.markMulSub(mark, lhs, rhs)
		}
		f.emit(binaryOps[b.Op], out, lhs, rhs)
		if b.Op == ast.OpInstanceof {
			f.emit(bytecode.OpExtra, f.site("prototype"), 0, 0)
		}
		f.free(rhsMark)
		l = acc
	}
	f.free(mark)
}

func (f *fn) markMulAdd(mark, left, right int32) {
	if f.c.disableOpts || left == right || len(f.f.Code) == 0 {
		return
	}
	// Only an operand allocated by this expression can be dead after the add.
	if p := &f.f.Code[len(f.f.Code)-1]; p.A >= mark && (p.A == left || p.A == right) {
		switch p.Op {
		case bytecode.OpMul:
			rewriteInstr(p, bytecode.OpMulAdd, p.A, p.B, p.C, 0)
		case bytecode.OpGetIndex, bytecode.OpShrK, bytecode.OpShlK:
			p.Flags |= bytecode.FlagDiscard
		}
	}
}

func (f *fn) markMulSub(mark, left, right int32) {
	if f.c.disableOpts || left == right || len(f.f.Code) == 0 {
		return
	}
	// Only a right operand allocated by this expression can be dead after the sub.
	if p := &f.f.Code[len(f.f.Code)-1]; p.Op == bytecode.OpMul && p.A >= mark && p.A == right {
		rewriteInstr(p, bytecode.OpMulSub, p.A, p.B, p.C, 0)
	}
}

// inertStringPart reports whether evaluating e and converting its result to a string
// cannot run user code or throw.
func (f *fn) inertStringPart(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.StringLit, *ast.NumberLit, *ast.BoolLit, *ast.NullLit, *ast.BigIntLit:
		return true
	case *ast.Identifier:
		return e.Name == "undefined" && f.resolve(e.Name).kind == refGlobal && f.dynDepth(e.Name) == 0
	case *ast.UnaryExpr:
		switch e.Op {
		case ast.OpNot, ast.OpVoid, ast.OpTypeof:
			return f.inert(e.Arg)
		}
		_, ok := numberLit(e)
		return ok
	}
	return false
}

// maxConcatParts caps the consecutive registers held live for one OpConcat in a string chain
// or template literal.
const maxConcatParts = 64

// concatPart evaluates and converts one non-literal part of a string chain or template
// into the next consecutive register above first. op is OpToAddString or OpToString.
func (f *fn) concatPart(first int32, e ast.Expr, op bytecode.Opcode) {
	r := int32(-1)
	switch e := e.(type) {
	case *ast.Identifier:
		r = f.localReg(e.Name)
	case *ast.ThisExpr:
		r = f.localReg("this")
	}
	if r >= 0 {
		// Reading a local register cannot run user code or throw, so only a non-string
		// value needs the prefix checked before conversion.
		check := int32(0)
		if n := f.top - first; n >= 2 {
			check = n
		}
		f.emit(op, f.newReg(), r, check)
		return
	}
	if !f.inertStringPart(e) && f.top-first >= 2 {
		f.emit(bytecode.OpCheckConcat, 0, first, f.top-first)
	}
	t := f.newReg()
	f.expr(e, t)
	f.emit(op, t, t, 0)
}

// stringChain compiles a chain of at least two additions whose leftmost operand is a string
// literal, such as "a" + x + "b", as one or more concatenations, and reports whether n is such a
// chain.
func (f *fn) stringChain(n *ast.BinaryExpr, dst int32) bool {
	adds := 0
	e := ast.Expr(n)
	for {
		b, ok := e.(*ast.BinaryExpr)
		if !ok || b.Op != ast.OpAdd {
			break
		}
		f.c.step()
		adds++
		e = b.Left
	}
	if _, ok := e.(*ast.StringLit); !ok || adds < 2 {
		return false
	}
	parts := make([]ast.Expr, adds+1)
	cur := ast.Expr(n)
	for i := adds; i > 0; i-- {
		f.c.step()
		b := cur.(*ast.BinaryExpr)
		parts[i] = b.Right
		cur = b.Left
	}
	parts[0] = cur

	mark := f.top
	defer f.free(mark)
	// Every intermediate sum is a string, so each other operand is converted as an addition to
	// a string converts it, right after it is evaluated. The parts go into consecutive
	// registers and are concatenated in bounded chunks, checking the combined length before
	// any operand whose evaluation or string conversion can have side effects or throw so an
	// earlier string-length RangeError is raised in left-to-right order without allocating
	// intermediate strings.
	first := f.top
	flush := func() {
		if f.top-first >= maxConcatParts {
			f.emit(bytecode.OpConcat, first, first, f.top-first)
			f.free(first + 1)
		}
	}
	for _, p := range parts {
		f.c.step()
		if s, ok := p.(*ast.StringLit); ok {
			if s.Value != "" {
				flush()
				f.emit(bytecode.OpLoadK, f.newReg(), f.constStr(s.Value), 0)
			}
			continue
		}
		flush()
		f.concatPart(first, p, bytecode.OpToAddString)
	}
	switch f.top - first {
	case 0:
		f.emit(bytecode.OpLoadK, dst, f.constStr(""), 0)
	case 1:
		f.emit(bytecode.OpMove, dst, first, 0)
	default:
		f.emit(bytecode.OpConcat, dst, first, f.top-first)
	}
	return true
}

func (f *fn) logical(n *ast.LogicalExpr, dst int32) {
	if _, ok := n.Left.(*ast.LogicalExpr); !ok {
		f.expr(n.Left, dst)
		var skip int
		switch n.Op {
		case ast.OpAnd:
			skip = f.emit(bytecode.OpJumpIfNot, 0, dst, 0)
		case ast.OpOr:
			skip = f.emit(bytecode.OpJumpIf, 0, dst, 0)
		default:
			skip = f.emit(bytecode.OpJumpIfNotNullish, 0, dst, 0)
		}
		f.expr(n.Right, dst)
		f.patch(skip)
		return
	}
	var links []*ast.LogicalExpr
	cur := ast.Expr(n)
	for {
		l, ok := cur.(*ast.LogicalExpr)
		if !ok {
			break
		}
		f.c.step()
		links = append(links, l)
		cur = l.Left
	}
	f.expr(cur, dst)
	for _, l := range slices.Backward(links) {

		var skip int
		switch l.Op {
		case ast.OpAnd:
			skip = f.emit(bytecode.OpJumpIfNot, 0, dst, 0)
		case ast.OpOr:
			skip = f.emit(bytecode.OpJumpIf, 0, dst, 0)
		default:
			skip = f.emit(bytecode.OpJumpIfNotNullish, 0, dst, 0)
		}
		f.expr(l.Right, dst)
		f.patch(skip)
	}
}

var compareJumps = [ast.OpDec + 1]bytecode.Opcode{
	ast.OpLt:       bytecode.OpJumpNotLt,
	ast.OpLe:       bytecode.OpJumpNotLe,
	ast.OpGt:       bytecode.OpJumpNotGt,
	ast.OpGe:       bytecode.OpJumpNotGe,
	ast.OpEq:       bytecode.OpJumpNotEq,
	ast.OpNe:       bytecode.OpJumpNotNe,
	ast.OpStrictEq: bytecode.OpJumpNotSEq,
	ast.OpStrictNe: bytecode.OpJumpNotSNe,
}

var compareConstJumps = [ast.OpDec + 1]bytecode.Opcode{
	ast.OpLt:       bytecode.OpJumpNotLtK,
	ast.OpLe:       bytecode.OpJumpNotLeK,
	ast.OpGt:       bytecode.OpJumpNotGtK,
	ast.OpGe:       bytecode.OpJumpNotGeK,
	ast.OpStrictEq: bytecode.OpJumpNotSEqK,
	ast.OpStrictNe: bytecode.OpJumpNotSNeK,
}

// loopJumps and loopConstJumps are the jumps back to the start of a loop for the relational
// comparisons.
var loopJumps = [ast.OpDec + 1]bytecode.Opcode{
	ast.OpLt: bytecode.OpLoopLt,
	ast.OpLe: bytecode.OpLoopLe,
	ast.OpGt: bytecode.OpLoopGt,
	ast.OpGe: bytecode.OpLoopGe,
}

var loopConstJumps = [ast.OpDec + 1]bytecode.Opcode{
	ast.OpLt: bytecode.OpLoopLtK,
	ast.OpLe: bytecode.OpLoopLeK,
	ast.OpGt: bytecode.OpLoopGtK,
	ast.OpGe: bytecode.OpLoopGeK,
}

// primLiteral returns the operand c of OpJumpNotSEqP for e when e is undefined, null or a boolean
// literal, and -1 otherwise.
func (f *fn) primLiteral(e ast.Expr) int32 {
	switch e := e.(type) {
	case *ast.NullLit:
		return bytecode.PrimNull
	case *ast.BoolLit:
		if e.Value {
			return bytecode.PrimTrue
		}
		return bytecode.PrimFalse
	case *ast.Identifier:
		// The global undefined cannot be changed.
		if e.Name == "undefined" && f.resolve(e.Name).kind == refGlobal && f.dynDepth(e.Name) == 0 {
			return bytecode.PrimUndefined
		}
	case *ast.UnaryExpr:
		if _, ok := e.Arg.(*ast.NumberLit); ok && e.Op == ast.OpVoid {
			return bytecode.PrimUndefined
		}
	}
	return -1
}

// primComparison returns, for the comparison n of a value with undefined, null or a boolean,
// the other operand x and the operand p of the literal as primLiteral returns it. p is -1 when n
// is not such a comparison, or when a loose one has a boolean.
func (f *fn) primComparison(n *ast.BinaryExpr) (x ast.Expr, p int32) {
	switch n.Op {
	case ast.OpStrictEq, ast.OpStrictNe, ast.OpEq, ast.OpNe:
	default:
		return nil, -1
	}
	x, p = n.Left, f.primLiteral(n.Right)
	if p < 0 {
		x, p = n.Right, f.primLiteral(n.Left)
	}
	if (n.Op == ast.OpEq || n.Op == ast.OpNe) && p != bytecode.PrimUndefined && p != bytecode.PrimNull {
		return nil, -1
	}
	return x, p
}

// literalJump compiles the comparison n of a value with undefined, null or a boolean as a jump
// that is taken when the result of n is want, and reports whether n is such a comparison.
func (f *fn) literalJump(n *ast.BinaryExpr, want bool) (int, bool) {
	x, p := f.primComparison(n)
	if p < 0 {
		return 0, false
	}
	switch n.Op {
	case ast.OpStrictEq, ast.OpStrictNe:
		op := bytecode.OpJumpNotSNeP
		if (n.Op == ast.OpStrictEq) != want {
			op = bytecode.OpJumpNotSEqP
		}
		return f.emit(op, 0, f.immediateOperand(x), p), true
	default:
		op := bytecode.OpJumpIfNotNullish
		if (n.Op == ast.OpEq) == want {
			op = bytecode.OpJumpIfNullish
		}
		// An object with [[IsHTMLDDA]] is loosely equal to null.
		return f.emit(op, 0, f.immediateOperand(x), 1), true
	}
}

// literalLoop compiles the comparison n of a value with undefined, null or a boolean as a jump
// back to top that is taken when the result of n is want, and reports whether n is such a
// comparison.
func (f *fn) literalLoop(n *ast.BinaryExpr, want bool, top int32) bool {
	x, p := f.primComparison(n)
	if p < 0 {
		return false
	}
	switch n.Op {
	case ast.OpStrictEq, ast.OpStrictNe:
		op := bytecode.OpLoopSEqP
		if (n.Op == ast.OpStrictEq) != want {
			op = bytecode.OpLoopSNeP
		}
		f.emit(op, top, f.immediateOperand(x), p)
	default:
		op := bytecode.OpLoopNullish
		if (n.Op == ast.OpEq) != want {
			op = bytecode.OpLoopNotNullish
		}
		f.emit(op, top, f.immediateOperand(x), 1)
	}
	return true
}

// jumpIfFalse compiles the condition e and returns the jumps that are taken when it is false.
func (f *fn) jumpIfFalse(e ast.Expr) jumps {
	mark := f.top
	defer f.free(mark)
	switch n := e.(type) {
	case *ast.BinaryExpr:
		if j, ok := f.literalJump(n, false); ok {
			return jumpAt(j)
		}
		if op := compareJumps[n.Op]; op != 0 {
			l := f.operandBefore(n.Left, n.Right)
			if k, isNum := numberLit(n.Right); isNum {
				if kop := compareConstJumps[n.Op]; kop != 0 {
					return jumpAt(f.emit(kop, 0, l, f.constNum(k)))
				}
			}
			r := f.immediateOperand(n.Right)
			return jumpAt(f.emit(op, 0, l, r))
		}
	case *ast.LogicalExpr:
		switch n.Op {
		case ast.OpAnd:
			var rights []ast.Expr
			cur := ast.Expr(n)
			for {
				l, ok := cur.(*ast.LogicalExpr)
				if !ok || l.Op != ast.OpAnd {
					break
				}
				f.c.step()
				rights = append(rights, l.Right)
				cur = l.Left
			}
			no := f.jumpIfFalse(cur)
			for _, right := range slices.Backward(rights) {
				no = no.join(f.jumpIfFalse(right))
			}
			return no
		case ast.OpOr:
			var rights []ast.Expr
			cur := ast.Expr(n)
			for {
				l, ok := cur.(*ast.LogicalExpr)
				if !ok || l.Op != ast.OpOr {
					break
				}
				f.c.step()
				rights = append(rights, l.Right)
				cur = l.Left
			}
			yes := f.jumpIfTrue(cur)
			for i := len(rights) - 1; i >= 1; i-- {
				yes = yes.join(f.jumpIfTrue(rights[i]))
			}
			no := f.jumpIfFalse(rights[0])
			f.patchJumps(yes)
			return no
		}
	case *ast.UnaryExpr:
		if n.Op == ast.OpNot {
			return f.jumpIfTrue(n.Arg)
		}
	case *ast.BoolLit:
		if n.Value {
			return jumps{}
		}
		return jumpAt(f.jump())
	}
	r := f.immediateOperand(e)
	return jumpAt(f.emit(bytecode.OpJumpIfNot, 0, r, 0))
}

// loopBack compiles the condition e of a loop at its end, with a jump back to top when it is
// true.
func (f *fn) loopBack(e ast.Expr, top int32) {
	mark := f.top
	defer f.free(mark)
	switch n := e.(type) {
	case *ast.BinaryExpr:
		if f.literalLoop(n, true, top) {
			return
		}
		if op := loopJumps[n.Op]; op != 0 {
			l := f.operandBefore(n.Left, n.Right)
			if k, isNum := numberLit(n.Right); isNum {
				f.emit(loopConstJumps[n.Op], top, l, f.constNum(k))
				return
			}
			r := f.immediateOperand(n.Right)
			f.emit(op, top, l, r)
			return
		}
		if compareJumps[n.Op] != 0 {
			// The fused jumps of the other comparisons leave the loop when they fail.
			f.loopBackOver(e, top)
			return
		}
	case *ast.LogicalExpr:
		switch n.Op {
		case ast.OpAnd:
			var rights []ast.Expr
			cur := ast.Expr(n)
			for {
				l, ok := cur.(*ast.LogicalExpr)
				if !ok || l.Op != ast.OpAnd {
					break
				}
				f.c.step()
				rights = append(rights, l.Right)
				cur = l.Left
			}
			no := f.jumpIfFalse(cur)
			for i := len(rights) - 1; i >= 1; i-- {
				no = no.join(f.jumpIfFalse(rights[i]))
			}
			f.loopBack(rights[0], top)
			f.patchJumps(no)
			return
		case ast.OpOr:
			var rights []ast.Expr
			cur := ast.Expr(n)
			for {
				l, ok := cur.(*ast.LogicalExpr)
				if !ok || l.Op != ast.OpOr {
					break
				}
				f.c.step()
				rights = append(rights, l.Right)
				cur = l.Left
			}
			f.loopBack(cur, top)
			for _, right := range slices.Backward(rights) {
				f.loopBack(right, top)
			}
			return
		}
	case *ast.UnaryExpr:
		if n.Op == ast.OpNot {
			if b, ok := n.Arg.(*ast.BinaryExpr); ok && f.literalLoop(b, false, top) {
				return
			}
			f.loopBackOver(e, top)
			return
		}
	case *ast.BoolLit:
		if n.Value {
			f.jumpTo(top)
		}
		return
	}
	r := f.immediateOperand(e)
	f.emit(bytecode.OpLoopIf, top, r, 0)
}

// loopBackOver is loopBack with a jump over the backward jump when e is false.
func (f *fn) loopBackOver(e ast.Expr, top int32) {
	no := f.jumpIfFalse(e)
	f.jumpTo(top)
	f.patchJumps(no)
}

// jumpIfTrue compiles the condition e and returns the jumps that are taken when it is true.
func (f *fn) jumpIfTrue(e ast.Expr) jumps {
	mark := f.top
	defer f.free(mark)
	switch n := e.(type) {
	case *ast.LogicalExpr:
		switch n.Op {
		case ast.OpOr:
			var rights []ast.Expr
			cur := ast.Expr(n)
			for {
				l, ok := cur.(*ast.LogicalExpr)
				if !ok || l.Op != ast.OpOr {
					break
				}
				f.c.step()
				rights = append(rights, l.Right)
				cur = l.Left
			}
			yes := f.jumpIfTrue(cur)
			for _, right := range slices.Backward(rights) {
				yes = yes.join(f.jumpIfTrue(right))
			}
			return yes
		case ast.OpAnd:
			var rights []ast.Expr
			cur := ast.Expr(n)
			for {
				l, ok := cur.(*ast.LogicalExpr)
				if !ok || l.Op != ast.OpAnd {
					break
				}
				f.c.step()
				rights = append(rights, l.Right)
				cur = l.Left
			}
			no := f.jumpIfFalse(cur)
			for i := len(rights) - 1; i >= 1; i-- {
				no = no.join(f.jumpIfFalse(rights[i]))
			}
			yes := f.jumpIfTrue(rights[0])
			f.patchJumps(no)
			return yes
		}
	case *ast.UnaryExpr:
		if n.Op == ast.OpNot {
			return f.jumpIfFalse(n.Arg)
		}
	case *ast.BinaryExpr:
		if j, ok := f.literalJump(n, true); ok {
			return jumpAt(j)
		}
		if compareJumps[n.Op] != 0 {
			// Jump over a jump: the fused instructions only exist for the false case.
			no := f.jumpIfFalse(e)
			yes := f.jump()
			f.patchJumps(no)
			return jumpAt(yes)
		}
	}
	r := f.immediateOperand(e)
	return jumpAt(f.emit(bytecode.OpJumpIf, 0, r, 0))
}

func (f *fn) unary(n *ast.UnaryExpr, dst int32) {
	mark := f.top
	defer f.free(mark)
	switch n.Op {
	case ast.OpTypeof:
		if id, ok := n.Arg.(*ast.Identifier); ok && f.localReg(id.Name) < 0 {
			if r := f.resolve(id.Name); r.kind == refGlobal {
				f.loadVar(id.Name, dst, true)
				f.emit(bytecode.OpTypeof, dst, dst, 0)
				return
			}
		}
		v := f.immediateOperand(n.Arg)
		f.emit(bytecode.OpTypeof, dst, v, 0)
	case ast.OpVoid:
		f.effect(n.Arg)
		f.emit(bytecode.OpLoadUndef, dst, 0, 0)
	case ast.OpDelete:
		f.delete(n, dst)
	case ast.OpNeg:
		if k, ok := numberLit(n); ok {
			f.number(k, dst)
			return
		}
		v := f.immediateOperand(n.Arg)
		f.emit(bytecode.OpNeg, dst, v, 0)
	case ast.OpPos:
		v := f.immediateOperand(n.Arg)
		f.emit(bytecode.OpPlus, dst, v, 0)
	case ast.OpNot:
		v := f.immediateOperand(n.Arg)
		f.emit(bytecode.OpNot, dst, v, 0)
	case ast.OpBitNot:
		v := f.immediateOperand(n.Arg)
		f.emit(bytecode.OpBitNot, dst, v, 0)
	default:
		f.c.fail(n, "unsupported unary operator %s", n.Op)
	}
}

// strict reports whether the code being compiled is strict mode code. A class is strict even
// inside sloppy code.
func (f *fn) strict() bool {
	return f.f.Strict || f.classDepth > 0
}

func (f *fn) delete(n *ast.UnaryExpr, dst int32) {
	switch arg := n.Arg.(type) {
	case *ast.MemberExpr:
		if _, ok := arg.Object.(*ast.SuperExpr); ok {
			// Deleting a super property is a ReferenceError after this and the key are evaluated.
			f.loadVar("this", f.newReg(), false)
			if arg.Computed {
				f.effect(arg.Property)
			}
			f.emit(bytecode.OpThrowError, bytecode.ThrowReferenceError, f.constStr("unsupported reference to 'super'"), 0)
			return
		}
		var keyExpr ast.Expr
		if arg.Computed {
			keyExpr = arg.Property
		}
		obj := f.operandBefore(arg.Object, keyExpr)
		f.chainCheck(arg.Optional, obj)
		key := f.newReg()
		if arg.Computed {
			f.expr(arg.Property, key)
		} else {
			f.emit(bytecode.OpLoadK, key, f.constStr(wtf8.String(arg.Property.(*ast.Identifier).Name)), 0)
		}
		f.setPos(arg.Property.Start())
		f.emitStrict(bytecode.OpDeleteProp, dst, obj, key)
	case *ast.OptionalChain:
		// delete a?.b: the result is true when the chain short-circuits.
		f.chains = append(f.chains, nil)
		if m, ok := arg.Expr.(*ast.MemberExpr); ok {
			f.delete(&ast.UnaryExpr{
				Span: n.Span,
				Op:   ast.OpDelete,
				Arg:  m,
			}, dst)
		} else {
			f.effect(arg.Expr)
			f.emit(bytecode.OpLoadTrue, dst, 0, 0)
		}
		end := f.jump()
		f.patchAll(f.chains[len(f.chains)-1])
		f.chains = f.chains[:len(f.chains)-1]
		f.emit(bytecode.OpLoadTrue, dst, 0, 0)
		f.patch(end)
	case *ast.Identifier:
		end := -1
		if scope := f.resolveName(arg.Name); scope >= 0 {
			skip := f.emit(bytecode.OpJumpIfUndef, 0, scope, 0)
			f.emit(bytecode.OpDeleteScoped, dst, scope, f.key(wtf8.String(arg.Name)))
			end = f.jump()
			f.patch(skip)
		}
		if r := f.resolve(arg.Name); r.kind != refGlobal {
			f.emit(bytecode.OpLoadFalse, dst, 0, 0)
		} else {
			f.emit(bytecode.OpDeleteName, dst, f.key(wtf8.String(arg.Name)), 0)
		}
		if end >= 0 {
			f.patch(end)
		}
	default:
		f.effect(n.Arg)
		f.emit(bytecode.OpLoadTrue, dst, 0, 0)
	}
}

// update compiles ++ and --. dst is -1 when the value is not needed.
func (f *fn) update(n *ast.UpdateExpr, dst int32) {
	mark := f.top
	defer f.free(mark)
	op, postOp := bytecode.OpInc, bytecode.OpPostInc
	if n.Op == ast.OpDec {
		op, postOp = bytecode.OpDec, bytecode.OpPostDec
	}
	switch arg := n.Arg.(type) {
	case *ast.Identifier:
		if lb := f.assignableLocal(arg.Name); lb != nil {
			lb.nonStringWrite = true
			r := lb.reg
			switch {
			case dst < 0 || dst == r:
				f.emit(op, r, r, 0)
			case n.Prefix:
				f.emit(op, r, r, 0)
				f.emit(bytecode.OpMove, dst, r, 0)
			default:
				f.emit(postOp, dst, r, 0)
			}
			return
		}
		if dst < 0 && !f.c.conservativeAssignments && f.withsAround() == 0 && !f.c.evalCode {
			if r := f.resolve(arg.Name); r.kind == refUpval && (r.b.kind == bindVar || r.b.kind == bindLet) {
				upvalOp := bytecode.OpIncUpval
				if op == bytecode.OpDec {
					upvalOp = bytecode.OpDecUpval
				}
				f.setRefPos(n, arg.Name, r)
				f.emit(upvalOp, r.index, f.key(wtf8.String(arg.Name)), 0)
				return
			}
		}
		old := f.newReg()
		scope := f.readAssignment(n, arg.Name, old)
		res := f.newReg()
		if n.Prefix || dst < 0 {
			f.emit(op, res, old, 0)
			f.storeVarTo(n, arg.Name, res, false, scope)
			if dst >= 0 {
				f.emit(bytecode.OpMove, dst, res, 0)
			}
			return
		}
		f.emit(bytecode.OpToNumeric, old, old, 0)
		f.emit(op, res, old, 0)
		f.storeVarTo(n, arg.Name, res, false, scope)
		f.emit(bytecode.OpMove, dst, old, 0)
	case *ast.MemberExpr:
		// The getter and ToNumeric can run code.
		t := f.assignTargetBefore(arg, nil, false, true, true)
		old := f.newReg()
		f.loadTarget(t, old)
		res := f.newReg()
		if n.Prefix || dst < 0 {
			f.emit(op, res, old, 0)
			f.storeTarget(t, res)
			if dst >= 0 {
				f.emit(bytecode.OpMove, dst, res, 0)
			}
			return
		}
		f.emit(bytecode.OpToNumeric, old, old, 0)
		f.emit(op, res, old, 0)
		f.storeTarget(t, res)
		f.emit(bytecode.OpMove, dst, old, 0)
	case *ast.CallExpr:
		f.callTarget(arg)
	default:
		f.c.fail(n, "invalid update target")
	}
}

// callTarget evaluates the call n used as an assignment target and throws the ReferenceError
// for assigning to it.
func (f *fn) callTarget(n *ast.CallExpr) {
	f.effect(n)
	f.emit(bytecode.OpThrowError, bytecode.ThrowReferenceError, f.constStr("invalid assignment target"), 0)
}

// memberTarget is a property reference whose object and key are evaluated.
type memberTarget struct {
	node *ast.MemberExpr
	obj  int32

	// key is the register of a computed key or of a private name, and -1 for a named property.
	key int32

	// keySrc is the register that loadTarget converts into key, or -1 when key holds the key.
	keySrc int32

	// postIncKeyPC is the PC of an OpPostInc that produced a temporary key dead after the store,
	// or -1 otherwise.
	postIncKeyPC int

	// literal is set for a computed key that is a literal array index, which needs no register:
	// index is that index.
	literal bool
	index   int32

	// For a super property: the registers of this and of the home object,
	// or of the super base when superBase is set.
	super     bool
	superBase bool
	this      int32
	home      int32
}

// target evaluates the object and the key of the property reference n for a read.
// The key of a super property is converted by the read.
func (f *fn) target(n *ast.MemberExpr) memberTarget {
	return f.targetBefore(n, nil, false, false, false)
}

// targetBefore keeps the reference through next and, when opaque is set, through callbacks.
// storeOnly defers key conversion to the store. With readNext, loadTarget converts the key
// immediately after its evaluation.
func (f *fn) targetBefore(n *ast.MemberExpr, next ast.Expr, storeOnly, opaque, readNext bool) memberTarget {
	t := memberTarget{
		node:         n,
		key:          -1,
		keySrc:       -1,
		postIncKeyPC: -1,
	}
	if _, ok := n.Object.(*ast.SuperExpr); ok {
		t.super = true
		t.this = f.newReg()
		f.loadVar("this", t.this, false)
		t.key = f.newReg()
		if n.Computed {
			f.expr(n.Property, t.key)
		} else {
			f.emit(bytecode.OpLoadK, t.key, f.constStr(wtf8.String(n.Property.(*ast.Identifier).Name)), 0)
		}
		t.home = f.newReg()
		f.loadVar("%home", t.home, false)
		return t
	}
	t.obj = f.heldOperand(n.Object, func(name string) bool {
		return opaque && f.otherCodeAssigns(name) ||
			n.Computed && f.clobbers(name, n.Property) ||
			f.clobbers(name, next)
	})
	if p, ok := n.Property.(*ast.PrivateName); ok && !n.Computed {
		t.key = f.newReg()
		f.loadVar("#"+p.Name, t.key, false)
		return t
	}
	if n.Computed {
		if i, ok := literalIndex(n.Property); ok {
			t.literal, t.index = true, i
			return t
		}
		if storeOnly {
			// The store reads the key right after next.
			keyMark := f.top
			t.key = f.operandBefore(n.Property, next)
			if t.key >= keyMark && len(f.f.Code) > 0 {
				if p := &f.f.Code[len(f.f.Code)-1]; p.Op == bytecode.OpPostInc && p.A == t.key && p.B != t.key {
					t.postIncKeyPC = len(f.f.Code) - 1
				}
			}
			return t
		}
		t.key = f.newReg()
		if readNext {
			t.keySrc, _ = f.bindingOperand(n.Property)
			if t.keySrc >= 0 {
				return t
			}
		}
		f.expr(n.Property, t.key)
		return t
	}
	return t
}

// sourceOperand evaluates e and keeps its value through destructuring to p.
func (f *fn) sourceOperand(e ast.Expr, p ast.Pattern) int32 {
	return f.heldOperand(e, func(name string) bool {
		return f.otherCodeAssigns(name) || f.c.patternAssigns(p, name)
	})
}

// assignTarget evaluates the property reference n for a store, which may follow a read.
func (f *fn) assignTarget(n *ast.MemberExpr) memberTarget {
	return f.assignTargetBefore(n, nil, false, false, false)
}

// assignTargetBefore is like assignTarget, with next, storeOnly, opaque and readNext as for
// targetBefore.
func (f *fn) assignTargetBefore(n *ast.MemberExpr, next ast.Expr, storeOnly, opaque, readNext bool) memberTarget {
	t := f.targetBefore(n, next, storeOnly, opaque, readNext)
	if t.super {
		// The reference holds the super base from its evaluation on.
		f.emit(bytecode.OpSuperBase, t.home, t.home, 0)
		t.superBase = true
	}
	return t
}

// loadTarget reads the property t into dst.
func (f *fn) loadTarget(t memberTarget, dst int32) {
	n := t.node
	f.setPos(n.Property.Start())
	switch {
	case t.super:
		var superBase int32
		if t.superBase {
			superBase = 1
		}
		f.emit(bytecode.OpGetSuper, dst, t.this, t.key)
		f.emit(bytecode.OpExtra, t.home, superBase, 0)
	case t.literal:
		f.emit(bytecode.OpGetIndexInt, dst, t.obj, t.index)
	case t.key < 0:
		name := n.Property.(*ast.Identifier).Name
		f.emitGetProp(dst, t.obj, f.site(wtf8.String(name)))
	case !n.Computed:
		f.emit(bytecode.OpGetPrivate, dst, t.obj, t.key)
	default:
		// A compound assignment converts the key once, before the read and after the base is checked.
		src := t.key
		if t.keySrc >= 0 {
			src = t.keySrc
		}
		f.emit(bytecode.OpToPropertyKey, t.key, src, t.obj)
		f.emit(bytecode.OpGetIndex, dst, t.obj, t.key)
	}
}

// storeTarget stores the register src to the property t.
func (f *fn) storeTarget(t memberTarget, src int32) {
	n := t.node
	f.setPos(n.Property.Start())
	switch {
	case t.super:
		if !t.superBase {
			panic("compiler: store to a super property without its super base")
		}
		f.emitStrict(bytecode.OpSetSuper, t.this, t.key, src)
		f.emit(bytecode.OpExtra, t.home, 0, 0)
	case t.literal:
		f.emitStrict(bytecode.OpSetIndexInt, t.obj, t.index, src)
	case t.key < 0:
		name := n.Property.(*ast.Identifier).Name
		f.emitStrict(bytecode.OpSetProp, t.obj, f.site(wtf8.String(name)), src)
	case !n.Computed:
		f.emit(bytecode.OpSetPrivate, t.obj, t.key, src)
	default:
		setPC := f.emitStrict(bytecode.OpSetIndex, t.obj, t.key, src)
		if t.postIncKeyPC >= 0 && t.postIncKeyPC+2 == setPC {
			if second := f.f.Code[t.postIncKeyPC+1]; second.Op == bytecode.OpBitAndK &&
				second.A != t.key && second.B != t.key &&
				src == second.A && t.obj != t.key && t.obj != second.A {
				f.f.Code[t.postIncKeyPC].Flags |= bytecode.FlagDiscard
			}
		}
	}
}

func isPostfixChainNode(e ast.Expr) bool {
	switch e.(type) {
	case *ast.MemberExpr, *ast.CallExpr, *ast.TaggedTemplate:
		return true
	}
	return false
}

func isPostfixChainCallee(e ast.Expr) bool {
	if m, ok := e.(*ast.MemberExpr); ok {
		return isPostfixChainNode(m.Object)
	}
	return isPostfixChainNode(e)
}

// member compiles the property read n.
func (f *fn) member(n *ast.MemberExpr, dst int32) {
	if isPostfixChainNode(n.Object) {
		f.postfixChain(n, dst)
		return
	}
	f.memberSingle(n, dst)
}

// postfixChain compiles a left-nested chain of member reads, calls, and tagged templates
// iteratively using a single accumulator register so deep chains neither recurse on the Go stack
// nor allocate live registers per link.
func (f *fn) postfixChain(n ast.Expr, dst int32) {
	var links []ast.Expr
	var hasCall bool
	cur := n
	for {
		switch e := cur.(type) {
		case *ast.MemberExpr:
			f.c.step()
			links = append(links, e)
			if isPostfixChainNode(e.Object) {
				cur = e.Object
				continue
			}
		case *ast.CallExpr:
			f.c.step()
			hasCall = true
			links = append(links, e)
			if m, ok := e.Callee.(*ast.MemberExpr); ok {
				if isPostfixChainNode(m.Object) {
					cur = m.Object
					continue
				}
			} else if isPostfixChainNode(e.Callee) {
				cur = e.Callee
				continue
			}
		case *ast.TaggedTemplate:
			f.c.step()
			hasCall = true
			links = append(links, e)
			if m, ok := e.Tag.(*ast.MemberExpr); ok {
				if isPostfixChainNode(m.Object) {
					cur = m.Object
					continue
				}
			} else if isPostfixChainNode(e.Tag) {
				cur = e.Tag
				continue
			}
		}
		break
	}
	mark := f.top
	defer f.free(mark)
	// When the chain includes a call or tagged template, reserve [base, base+1] so the
	// accumulator sits in base+1 and member calls read their method directly into base
	// without an intermediate move.
	var base, acc int32
	if hasCall {
		base = f.newRegs(2)
		acc = base + 1
	} else {
		acc = f.newReg()
	}
	switch root := links[len(links)-1].(type) {
	case *ast.MemberExpr:
		f.memberSingle(root, acc)
	case *ast.CallExpr:
		f.callSingle(root, acc)
	case *ast.TaggedTemplate:
		f.taggedTemplateSingle(root, acc)
	}
	for i := len(links) - 2; i >= 0; i-- {
		f.c.step()
		out := acc
		if i == 0 {
			out = dst
		}
		switch link := links[i].(type) {
		case *ast.MemberExpr:
			f.memberStep(link, acc, out)
		case *ast.CallExpr:
			f.callStep(link, base, out)
		case *ast.TaggedTemplate:
			f.taggedTemplateStep(link, base, out)
		}
	}
}

func (f *fn) memberStep(m *ast.MemberExpr, acc, out int32) {
	stepMark := f.top
	defer f.free(stepMark)
	f.chainCheck(m.Optional, acc)
	if p, ok := m.Property.(*ast.PrivateName); ok && !m.Computed {
		name := f.newReg()
		f.loadVar("#"+p.Name, name, false)
		f.setPos(m.Property.Start())
		f.emit(bytecode.OpGetPrivate, out, acc, name)
		return
	}
	if !m.Computed {
		name := m.Property.(*ast.Identifier).Name
		f.setPos(m.Property.Start())
		if name == "length" {
			f.emit(bytecode.OpGetLength, out, acc, f.site(wtf8.String(name)))
		} else {
			f.emitGetProp(out, acc, f.site(wtf8.String(name)))
		}
		return
	}
	if idx, ok := literalIndex(m.Property); ok {
		f.setPos(m.Property.Start())
		f.emit(bytecode.OpGetIndexInt, out, acc, idx)
		return
	}
	if s, ok := m.Property.(*ast.StringLit); ok && !isIndexString(s.Value) {
		f.setPos(m.Property.Start())
		f.emitGetProp(out, acc, f.site(s.Value))
		return
	}
	keyMark := f.top
	key := f.immediateOperand(m.Property)
	f.setPos(m.Property.Start())
	f.emitGetIndex(out, acc, key, key >= keyMark)
}

func (f *fn) memberSingle(n *ast.MemberExpr, dst int32) {
	mark := f.top
	defer f.free(mark)
	if _, ok := n.Object.(*ast.SuperExpr); ok {
		t := f.target(n)
		f.loadTarget(t, dst)
		return
	}
	if p, ok := n.Property.(*ast.PrivateName); ok && !n.Computed {
		obj := f.immediateOperand(n.Object)
		f.chainCheck(n.Optional, obj)
		name := f.newReg()
		f.loadVar("#"+p.Name, name, false)
		f.setPos(n.Property.Start())
		f.emit(bytecode.OpGetPrivate, dst, obj, name)
		return
	}
	if id, ok := n.Object.(*ast.Identifier); ok && !n.Optional {
		// forwardsArguments allows only reads of length and computed keys.
		if args := f.forwardedArgs; args != nil && f.holdsForwardedArgs(id.Name) {
			if s, isString := n.Property.(*ast.StringLit); !n.Computed || isString && s.Value == "length" {
				f.setPos(n.Property.Start())
				f.emit(bytecode.OpGetArgsLength, dst, args.reg, f.site("length"))
				return
			}
			if i, ok := literalIndex(n.Property); ok {
				f.setPos(n.Property.Start())
				f.emit(bytecode.OpGetArgsIndexInt, dst, args.reg, i)
				return
			}
			key := f.immediateOperand(n.Property)
			f.setPos(n.Property.Start())
			f.emit(bytecode.OpGetArgsIndex, dst, args.reg, key)
			return
		}
	}
	if !n.Computed {
		name := n.Property.(*ast.Identifier).Name
		obj := f.immediateOperand(n.Object)
		f.chainCheck(n.Optional, obj)
		f.setPos(n.Property.Start())
		if name == "length" {
			f.emit(bytecode.OpGetLength, dst, obj, f.site(wtf8.String(name)))
			return
		}
		f.emitGetProp(dst, obj, f.site(wtf8.String(name)))
		return
	}
	obj := f.operandBefore(n.Object, n.Property)
	f.chainCheck(n.Optional, obj)
	if i, ok := literalIndex(n.Property); ok {
		f.setPos(n.Property.Start())
		f.emit(bytecode.OpGetIndexInt, dst, obj, i)
		return
	}
	if s, ok := n.Property.(*ast.StringLit); ok && !isIndexString(s.Value) {
		f.setPos(n.Property.Start())
		f.emitGetProp(dst, obj, f.site(s.Value))
		return
	}
	keyMark := f.top
	key := f.immediateOperand(n.Property)
	f.setPos(n.Property.Start())
	f.emitGetIndex(dst, obj, key, key >= keyMark)
}

// holdsForwardedArgs reports whether the variable name, where the code being compiled refers
// to it, holds the arguments that f forwards. f must forward its arguments.
func (f *fn) holdsForwardedArgs(name string) bool {
	if name == "arguments" {
		return f.localReg(name) == f.forwardedArgs.reg
	}
	return f.isArgsAlias(name)
}

// isArgsAlias reports whether the innermost local binding of name in the code being compiled is
// f.argsAlias.
func (f *fn) isArgsAlias(name string) bool {
	a := f.argsAlias
	if a == nil || name != a.name {
		return false
	}
	b, _ := f.lookupLocal(name)
	return b == a
}

// literalIndex reports the array index that the number or string literal e denotes, when the
// index fits an int32.
func literalIndex(e ast.Expr) (int32, bool) {
	switch e := e.(type) {
	case *ast.NumberLit:
		if i := int32(e.Value); float64(i) == e.Value && i >= 0 {
			return i, true
		}
	case *ast.StringLit:
		return int32Index(e.Value)
	}
	return 0, false
}

// int32Index returns the array index whose canonical string form is s, if it fits in an int32.
func int32Index(s wtf8.String) (int32, bool) {
	i, err := strconv.ParseInt(string(s), 10, 32)
	if err != nil || i < 0 || strconv.FormatInt(i, 10) != string(s) {
		return 0, false
	}
	return int32(i), true
}

// isIndexString reports whether s may be the canonical form of an array index.
func isIndexString(s wtf8.String) bool {
	return len(s) > 0 && s[0] >= '0' && s[0] <= '9'
}

// chainCheck emits the short circuit of an optional chain for the value in reg.
func (f *fn) chainCheck(optional bool, reg int32) {
	if !optional {
		return
	}
	if len(f.chains) == 0 {
		panic("compiler: optional access outside of an optional chain")
	}
	j := f.emit(bytecode.OpJumpIfNullish, 0, reg, 0)
	f.chains[len(f.chains)-1] = append(f.chains[len(f.chains)-1], j)
}

func (f *fn) optionalChain(n *ast.OptionalChain, dst int32) {
	f.chains = append(f.chains, nil)
	f.expr(n.Expr, dst)
	end := f.jump()
	f.patchAll(f.chains[len(f.chains)-1])
	f.chains = f.chains[:len(f.chains)-1]
	f.emit(bytecode.OpLoadUndef, dst, 0, 0)
	f.patch(end)
}

// hasSpread reports whether one of the arguments is a spread element.
func hasSpread(c *compiler, args []ast.Expr) bool {
	for _, a := range args {
		if c != nil {
			c.step()
		}
		if _, ok := a.(*ast.SpreadElement); ok {
			return true
		}
	}
	return false
}

// spreadArgs puts an array of the values of the arguments args in the register dst.
func (f *fn) spreadArgs(args []ast.Expr, dst int32) {
	if len(args) == 1 {
		if s, ok := args[0].(*ast.SpreadElement); ok {
			mark := f.top
			v := f.immediateOperand(s.Arg)
			f.emit(bytecode.OpSpreadArgs, dst, v, 0)
			f.free(mark)
			return
		}
	}
	f.emit(bytecode.OpNewArray, dst, 0, int32(len(args)))
	for _, a := range args {
		f.c.step()
		mark := f.top
		if s, ok := a.(*ast.SpreadElement); ok {
			v := f.immediateOperand(s.Arg)
			f.emit(bytecode.OpArraySpread, dst, v, 1)
		} else {
			v := f.immediateOperand(a)
			f.emit(bytecode.OpArrayPush, dst, v, 0)
		}
		f.free(mark)
	}
}

// forwardedArgument returns the arguments identifier of a forwarding call, or nil.
func forwardedArgument(n *ast.CallExpr) *ast.Identifier {
	if isSuperCallee(n.Callee) {
		return nil
	}
	var arg ast.Expr
	switch len(n.Args) {
	case 1:
		if s, ok := n.Args[0].(*ast.SpreadElement); ok {
			arg = s.Arg
		}
	case 2:
		if m, ok := n.Callee.(*ast.MemberExpr); ok && !m.Computed && !hasSpread(nil, n.Args) {
			if p, ok := m.Property.(*ast.Identifier); ok && p.Name == "apply" {
				arg = n.Args[1]
			}
		}
	}
	if id, ok := arg.(*ast.Identifier); ok && id.Name == "arguments" {
		return id
	}
	return nil
}

// callMember returns the member that supplies the receiver, and whether its optional chain
// ends before the call.
func callMember(callee ast.Expr) (*ast.MemberExpr, bool) {
	if chain, ok := callee.(*ast.OptionalChain); ok {
		m, ok := chain.Expr.(*ast.MemberExpr)
		return m, ok
	}
	m, _ := callee.(*ast.MemberExpr)
	return m, false
}

// localReceiver returns the local register holding the object of a named method, or -1.
func (f *fn) localReceiver(object ast.Expr) int32 {
	switch o := object.(type) {
	case *ast.Identifier:
		return f.localReg(o.Name)
	case *ast.ThisExpr:
		return f.localReg("this")
	}
	return -1
}

// callReference evaluates the callee into base. It reports whether it put a receiver in base+1.
func (f *fn) callReference(callee ast.Expr, base int32) bool {
	if c, chained := callMember(callee); c != nil {
		if chained {
			f.chains = append(f.chains, nil)
		}
		f.methodReference(c, base)
		if chained {
			end := f.jump()
			f.patchAll(f.chains[len(f.chains)-1])
			f.chains = f.chains[:len(f.chains)-1]
			// A short circuit can skip the write of the receiver.
			f.emit(bytecode.OpLoadUndef, base, 0, 0)
			f.emit(bytecode.OpLoadUndef, base+1, 0, 0)
			f.patch(end)
		}
		return true
	}
	if id, ok := callee.(*ast.Identifier); ok {
		mark := f.top
		if scope := f.resolveName(id.Name); scope >= 0 {
			skip := f.emit(bytecode.OpJumpIfUndef, 0, scope, 0)
			f.emitStrict(bytecode.OpGetScoped, base, scope, f.key(wtf8.String(id.Name)))
			if f.evalScopesAround() {
				f.emit(bytecode.OpScopeThis, base+1, scope, 0)
			} else {
				f.emit(bytecode.OpMove, base+1, scope, 0)
			}
			end := f.jump()
			f.patch(skip)
			f.loadStatic(id.Name, f.resolve(id.Name), base, false)
			f.emit(bytecode.OpLoadUndef, base+1, 0, 0)
			f.patch(end)
			f.free(mark)
			return true
		}
	}
	f.expr(callee, base)
	return false
}

// methodReference puts the method and its receiver in base and base+1.
func (f *fn) methodReference(c *ast.MemberExpr, base int32) {
	mark := f.top
	defer f.free(mark)
	if _, ok := c.Object.(*ast.SuperExpr); ok {
		t := f.target(c)
		f.loadTarget(t, base)
		f.emit(bytecode.OpMove, base+1, t.this, 0)
		return
	}
	if p, ok := c.Property.(*ast.Identifier); ok && !c.Computed {
		if obj := f.localReceiver(c.Object); obj >= 0 {
			f.chainCheck(c.Optional, obj)
			f.setPos(p.Start())
			f.emit(bytecode.OpGetMethod, base, obj, f.site(wtf8.String(p.Name)))
			return
		}
	}
	f.expr(c.Object, base+1)
	f.methodProperty(c, base)
}

// methodProperty reads the property of c from base+1 into base.
func (f *fn) methodProperty(c *ast.MemberExpr, base int32) {
	mark := f.top
	defer f.free(mark)
	f.chainCheck(c.Optional, base+1)
	switch p := c.Property.(type) {
	case *ast.PrivateName:
		name := f.newReg()
		f.loadVar("#"+p.Name, name, false)
		f.setPos(p.Start())
		f.emit(bytecode.OpGetPrivate, base, base+1, name)
		return
	case *ast.Identifier:
		if !c.Computed {
			f.setPos(p.Start())
			f.emitGetProp(base, base+1, f.site(wtf8.String(p.Name)))
			return
		}
	}
	keyMark := f.top
	key := f.immediateOperand(c.Property)
	f.setPos(c.Property.Start())
	f.emitGetIndex(base, base+1, key, key >= keyMark)
}

// call compiles the call n and leaves its result in dst, or drops it when dst is -1.
func (f *fn) call(n *ast.CallExpr, dst int32) {
	if isPostfixChainCallee(n.Callee) {
		f.postfixChain(n, dst)
		return
	}
	f.callSingle(n, dst)
}

func (f *fn) callSingle(n *ast.CallExpr, dst int32) {
	mark := f.top
	defer f.free(mark)
	f.setPos(n.Start())

	if _, ok := n.Callee.(*ast.SuperExpr); ok {
		f.superCall(n, dst)
		return
	}

	// The callee goes to base, the this value to base+1 and the arguments follow.
	base := f.newRegs(2)
	op := bytecode.OpCall
	var argsFirst bool
	var regExpArg *ast.RegExpLit
	// receiver is the site of a regular expression literal that is the this value, or -1.
	receiver := int32(-1)
	pos := n.Callee.End()
	var eval bool
	if c, chained := callMember(n.Callee); c != nil {
		pos = c.Property.Start()
		if _, super := c.Object.(*ast.SuperExpr); super {
			pos = n.Start()
		} else if p, ok := c.Property.(*ast.Identifier); ok && !c.Computed {
			if lit, ok := c.Object.(*ast.RegExpLit); ok && !hasSpread(f.c, n.Args) && (p.Name == "exec" || p.Name == "test") {
				// The call decides whether the literal's object needs to be made.
				receiver = f.regExpSite(lit)
				f.setPos(pos)
				f.emit(bytecode.OpRegExpMethod, base, receiver, f.site(wtf8.String(p.Name)))
			}
			if !c.Optional && !n.Optional && !chained && p.Name != "call" && p.Name != "apply" && f.localReceiver(c.Object) >= 0 && f.earlyArgs(n) {
				// The call can follow the method read right away.
				for _, a := range n.Args {
					f.expr(a, f.newReg())
				}
				argsFirst = true
			}
			switch p.Name {
			case "call":
				if !hasSpread(f.c, n.Args) {
					op = bytecode.OpCallCall
				}
			case "match", "replace", "replaceAll", "search", "split":
				// The call decides whether its first argument's RegExp object can escape.
				if len(n.Args) > 0 && !hasSpread(f.c, n.Args) {
					regExpArg, _ = n.Args[0].(*ast.RegExpLit)
				}
			}
		}
	} else if id, ok := n.Callee.(*ast.Identifier); ok {
		pos = n.Start()
		eval = id.Name == "eval" && !n.Optional
	}
	if receiver < 0 && !f.callReference(n.Callee, base) {
		if eval {
			f.emit(bytecode.OpLoadUndef, base+1, 0, 0)
		} else {
			op = f.undefinedThis(n.Args, base)
		}
	}
	if eval {
		op = bytecode.OpCallEval
	}
	f.chainCheck(n.Optional, base)
	f.finishCall(n, dst, base, op, pos, argsFirst, regExpArg, receiver)
}

func (f *fn) callStep(n *ast.CallExpr, base, dst int32) {
	mark := f.top
	defer f.free(mark)
	f.setPos(n.Start())
	op := bytecode.OpCall
	var regExpArg *ast.RegExpLit
	pos := n.Callee.End()
	if c, ok := n.Callee.(*ast.MemberExpr); ok {
		pos = c.Property.Start()
		if p, ok := c.Property.(*ast.Identifier); ok && !c.Computed {
			switch p.Name {
			case "call":
				if !hasSpread(f.c, n.Args) {
					op = bytecode.OpCallCall
				}
			case "match", "replace", "replaceAll", "search", "split":
				if len(n.Args) > 0 && !hasSpread(f.c, n.Args) {
					regExpArg, _ = n.Args[0].(*ast.RegExpLit)
				}
			}
		}
		f.methodProperty(c, base)
	} else {
		f.emit(bytecode.OpMove, base, base+1, 0)
		op = f.undefinedThis(n.Args, base)
	}
	f.chainCheck(n.Optional, base)
	f.finishCall(n, dst, base, op, pos, false, regExpArg, -1)
}

func (f *fn) finishCall(n *ast.CallExpr, dst, base int32, op bytecode.Opcode, pos int32, argsFirst bool, regExpArg *ast.RegExpLit, receiver int32) {

	if args := f.forwardedArgs; args != nil && forwardedArgument(n) != nil && f.localReg("arguments") == args.reg {
		if len(n.Args) == 1 {
			f.setPos(pos)
			op := bytecode.OpCallFwd
			if f.isTail(n) {
				op = bytecode.OpTailCallFwd
			}
			f.emit(op, callDst(dst, base), base, args.reg)
			return
		}
		this := f.immediateOperand(n.Args[0])
		// An ordinary apply call takes its two arguments in base+2 and base+3.
		for f.top < base+4 {
			f.newReg()
		}
		f.setPos(pos)
		op := bytecode.OpApplyFwd
		if f.isTail(n) {
			op = bytecode.OpTailApplyFwd
		}
		f.emit(op, callDst(dst, base), base, this)
		f.emit(bytecode.OpExtra, args.reg, 0, 0)
		return
	}
	if hasSpread(f.c, n.Args) {
		f.spreadArgs(n.Args, f.newReg())
		f.setPos(pos)
		evalOp, spreadOp := bytecode.OpCallEvalSpread, bytecode.OpCallSpread
		if f.isTail(n) {
			evalOp, spreadOp = bytecode.OpTailCallEvalSpread, bytecode.OpTailCallSpread
		}
		if op == bytecode.OpCallEval {
			site := f.evalSite()
			f.emit(evalOp, callDst(dst, base), base, 0)
			f.emit(bytecode.OpExtra, site, 0, 0)
			return
		}
		f.emit(spreadOp, callDst(dst, base), base, 0)
		return
	}
	for i, a := range n.Args {
		if argsFirst {
			break
		}
		if i == 0 && regExpArg != nil {
			f.newReg()
			continue
		}
		f.exprNew(a)
	}
	site := int32(-1)
	if op == bytecode.OpCallEval {
		site = f.evalSite()
	}
	if f.isTail(n) {
		switch op {
		case bytecode.OpCall, bytecode.OpCallCall:
			op = bytecode.OpTailCall
		case bytecode.OpCallUndef:
			op = bytecode.OpTailCallUndef
		case bytecode.OpCallEval:
			op = bytecode.OpTailCallEval
		}
	}
	f.setPos(pos)
	if regExpArg != nil {
		f.emit(bytecode.OpRegExpArg, base+2, f.regExpSite(regExpArg), base)
	}
	if receiver >= 0 {
		f.emit(bytecode.OpRegExpArg, base+1, receiver, base)
	}
	callPC := f.emit(op, callDst(dst, base), base, int32(len(n.Args)))
	if dst < 0 && (op == bytecode.OpCall || op == bytecode.OpCallUndef || op == bytecode.OpCallCall) {
		f.f.Code[callPC].Flags |= bytecode.FlagDiscard
	}
	if site >= 0 {
		f.emit(bytecode.OpExtra, site, 0, 0)
	}
}

// earlyArgs reports whether the arguments of the call n can be evaluated before its callee is read,
// as they are literals, the this value or local variables that no getter can assign, and n is not
// a tail call.
func (f *fn) earlyArgs(n *ast.CallExpr) bool {
	if len(n.Args) == 0 || f.isTail(n) {
		return false
	}
	for _, a := range n.Args {
		f.c.step()
		switch a := a.(type) {
		case *ast.NumberLit, *ast.StringLit, *ast.BoolLit, *ast.NullLit:
		case *ast.ThisExpr:
			if f.localReg("this") < 0 {
				return false
			}
		case *ast.Identifier:
			if f.localReg(a.Name) < 0 || f.otherCodeAssigns(a.Name) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// undefinedThis returns the opcode of a call with the arguments args and its window at base, whose
// this value is undefined. It loads undefined into base+1 unless the opcode does so itself.
func (f *fn) undefinedThis(args []ast.Expr, base int32) bytecode.Opcode {
	if hasSpread(f.c, args) {
		f.emit(bytecode.OpLoadUndef, base+1, 0, 0)
		return bytecode.OpCall
	}
	return bytecode.OpCallUndef
}

// regExpSite adds the regular expression literal e to the function and returns its index.
func (f *fn) regExpSite(e *ast.RegExpLit) int32 {
	f.f.RegExps = append(f.f.RegExps, bytecode.RegExp{
		Pattern: e.Pattern,
		Flags:   e.Flags,
	})
	return int32(len(f.f.RegExps) - 1)
}

// callDst returns the destination operand of a call with its window at base whose result goes to
// dst, or is dropped when dst is -1.
func callDst(dst, base int32) int32 {
	if dst < 0 {
		// A dropped result replaces the callee, whose register is free after the call.
		return base
	}
	return dst
}

// result moves the value of the register src to dst, unless dst is -1 or src itself.
func (f *fn) result(dst, src int32) {
	if dst >= 0 && dst != src {
		f.emit(bytecode.OpMove, dst, src, 0)
	}
}

func (f *fn) superCall(n *ast.CallExpr, dst int32) {
	base := f.newRegs(2)
	f.loadVar("%callee", base, false)
	// GetSuperConstructor comes before the arguments.
	f.emit(bytecode.OpSuperBase, base, base, 0)
	f.loadVar("new.target", base+1, false)
	if hasSpread(f.c, n.Args) {
		f.spreadArgs(n.Args, f.newReg())
		f.setPos(n.Start())
		f.emit(bytecode.OpSuperSpread, base, base, 0)
	} else {
		for _, a := range n.Args {
			f.exprNew(a)
		}
		f.setPos(n.Start())
		f.emit(bytecode.OpSuperCall, base, base, int32(len(n.Args)))
	}
	// The result becomes this, which must not be initialized yet, so it reaches dst only
	// after the check.
	r := f.resolve("this")
	t := f.newReg()
	switch r.kind {
	case refLocal:
		f.emit(bytecode.OpMove, t, r.b.reg, 0)
	case refUpval:
		f.emit(bytecode.OpGetUpval, t, r.index, 0)
	}
	f.emit(bytecode.OpCheckThisUninit, t, 0, 0)
	switch r.kind {
	case refLocal:
		f.emit(bytecode.OpMove, r.b.reg, base, 0)
	case refUpval:
		f.emit(bytecode.OpSetUpval, base, r.index, 0)
	}
	callee := f.newReg()
	f.loadVar("%callee", callee, false)
	f.emit(bytecode.OpInitFields, callee, base, 0)
	f.result(dst, base)
}

// newExpr compiles the new expression n, with dst as for call.
func (f *fn) newExpr(n *ast.NewExpr, dst int32) {
	mark := f.top
	defer f.free(mark)
	f.setPos(n.Start())
	base := f.newRegs(2)
	f.expr(n.Callee, base)
	if hasSpread(f.c, n.Args) {
		f.spreadArgs(n.Args, f.newReg())
		f.setPos(n.Start())
		f.emit(bytecode.OpNewSpread, callDst(dst, base), base, 0)
		return
	}
	for _, a := range n.Args {
		f.exprNew(a)
	}
	f.setPos(n.Start())
	f.emit(bytecode.OpNew, callDst(dst, base), base, int32(len(n.Args)))
	f.emit(bytecode.OpExtra, f.site("prototype"), 0, 0)
}

func (f *fn) template(n *ast.TemplateLit, dst int32) {
	if len(n.Exprs) == 0 {
		f.emit(bytecode.OpLoadK, dst, f.constStr(n.Quasis[0].Cooked), 0)
		return
	}
	mark := f.top
	defer f.free(mark)
	// The parts go into consecutive registers and are concatenated in bounded chunks,
	// checking the combined length before any substitution whose evaluation or string
	// conversion can have side effects or throw so an earlier string-length RangeError
	// is raised in order without allocating intermediate strings.
	flush := func() {
		if f.top-mark >= maxConcatParts {
			f.emit(bytecode.OpConcat, mark, mark, f.top-mark)
			f.free(mark + 1)
		}
	}
	if s := n.Quasis[0].Cooked; s != "" {
		f.emit(bytecode.OpLoadK, f.newReg(), f.constStr(s), 0)
	}
	for i, e := range n.Exprs {
		f.c.step()
		if s, ok := e.(*ast.StringLit); ok {
			if s.Value != "" {
				flush()
				f.emit(bytecode.OpLoadK, f.newReg(), f.constStr(s.Value), 0)
			}
		} else {
			flush()
			f.concatPart(mark, e, bytecode.OpToString)
		}
		if s := n.Quasis[i+1].Cooked; s != "" {
			flush()
			f.emit(bytecode.OpLoadK, f.newReg(), f.constStr(s), 0)
		}
	}
	switch f.top - mark {
	case 0:
		f.emit(bytecode.OpLoadK, dst, f.constStr(""), 0)
	case 1:
		f.emit(bytecode.OpMove, dst, mark, 0)
	default:
		f.emit(bytecode.OpConcat, dst, mark, f.top-mark)
	}
}

func (f *fn) taggedTemplate(n *ast.TaggedTemplate, dst int32) {
	if isPostfixChainCallee(n.Tag) {
		f.postfixChain(n, dst)
		return
	}
	f.taggedTemplateSingle(n, dst)
}

func (f *fn) taggedTemplateSingle(n *ast.TaggedTemplate, dst int32) {
	mark := f.top
	defer f.free(mark)
	base := f.newRegs(2)
	op, tailOp := bytecode.OpCall, bytecode.OpTailCall
	if !f.callReference(n.Tag, base) {
		op, tailOp = bytecode.OpCallUndef, bytecode.OpTailCallUndef
	}
	f.finishTaggedTemplate(n, dst, base, op, tailOp)
}

func (f *fn) taggedTemplateStep(n *ast.TaggedTemplate, base, dst int32) {
	mark := f.top
	defer f.free(mark)
	f.setPos(n.Start())
	op, tailOp := bytecode.OpCall, bytecode.OpTailCall
	if c, ok := n.Tag.(*ast.MemberExpr); ok {
		f.methodProperty(c, base)
	} else {
		f.emit(bytecode.OpMove, base, base+1, 0)
		op, tailOp = bytecode.OpCallUndef, bytecode.OpTailCallUndef
	}
	f.finishTaggedTemplate(n, dst, base, op, tailOp)
}

func (f *fn) finishTaggedTemplate(n *ast.TaggedTemplate, dst, base int32, op, tailOp bytecode.Opcode) {
	var site bytecode.Template
	for _, q := range n.Quasi.Quasis {
		f.c.step()
		site.Cooked = append(site.Cooked, q.Cooked)
		site.HasCooked = append(site.HasCooked, q.HasCooked)
		site.Raw = append(site.Raw, q.Raw)
	}
	f.f.Templates = append(f.f.Templates, site)
	f.emit(bytecode.OpTemplate, f.newReg(), int32(len(f.f.Templates)-1), 0)
	for _, e := range n.Quasi.Exprs {
		f.c.step()
		f.expr(e, f.newReg())
	}
	if f.isTail(n) {
		op = tailOp
	}
	f.emit(op, callDst(dst, base), base, int32(len(n.Quasi.Exprs)+1))
}

func (f *fn) arrayLit(n *ast.ArrayLit, dst int32, fresh bool) {
	// Constants read no register, so dst can receive the array right away.
	if f.constArray(n, dst) {
		return
	}
	mark := f.top
	defer f.free(mark)
	arr := dst
	if !fresh {
		// An element can read the previous value of dst.
		arr = f.newReg()
	}
	room := int32(len(n.Elements))
	if room == 0 {
		// An empty literal usually gets elements pushed onto it.
		room = 4
	}
	f.emit(bytecode.OpNewArray, arr, 0, room)
	for _, e := range n.Elements {
		f.c.step()
		m := f.top
		switch e := e.(type) {
		case nil:
			f.emit(bytecode.OpArrayHole, arr, 0, 0)
		case *ast.SpreadElement:
			v := f.immediateOperand(e.Arg)
			f.emit(bytecode.OpArraySpread, arr, v, 0)
		default:
			v := f.immediateOperand(e)
			f.emit(bytecode.OpArrayPush, arr, v, 0)
		}
		f.free(m)
	}
	f.result(dst, arr)
}

// constArray builds the array of n in the register dst from a run of constants, and reports
// whether it did, which it does when there is at least one element and [fn.literalConst] knows
// the value of each. Otherwise it leaves the constants unchanged.
func (f *fn) constArray(n *ast.ArrayLit, dst int32) bool {
	if len(n.Elements) == 0 {
		return false
	}
	start := len(f.f.Consts)
	for _, e := range n.Elements {
		f.c.step()
		c, ok := f.literalConst(e)
		if !ok {
			poll.Clear(f.c.poll, f.f.Consts[start:])
			f.f.Consts = f.f.Consts[:start]
			return false
		}
		f.f.Consts = append(f.f.Consts, c)
	}
	f.emit(bytecode.OpNewArrayK, dst, int32(start), int32(len(n.Elements)))
	return true
}

// literalConst returns the value of e when it is a primitive value that the compiler knows.
func (f *fn) literalConst(e ast.Expr) (bytecode.Const, bool) {
	if n, ok := numberLit(e); ok {
		return bytecode.Const{
			Kind: bytecode.ConstNumber,
			Num:  n,
		}, true
	}
	switch e := e.(type) {
	case *ast.StringLit:
		return bytecode.Const{
			Kind: bytecode.ConstString,
			Str:  e.Value,
		}, true
	case *ast.BigIntLit:
		return bytecode.BigIntConst(e.Value), true
	}
	if p := f.primLiteral(e); p >= 0 {
		return bytecode.Const{
			Kind: primConsts[p],
		}, true
	}
	return bytecode.Const{}, false
}

// primConsts maps the results of [fn.primLiteral] to the kinds of their constants.
var primConsts = [...]bytecode.ConstKind{
	bytecode.PrimUndefined: bytecode.ConstUndefined,
	bytecode.PrimNull:      bytecode.ConstNull,
	bytecode.PrimFalse:     bytecode.ConstFalse,
	bytecode.PrimTrue:      bytecode.ConstTrue,
}

// keyName returns the name of a property key that is known at compile time.
func keyName(key ast.Expr, computed bool) (wtf8.String, bool) {
	if computed {
		return "", false
	}
	switch k := key.(type) {
	case *ast.Identifier:
		return wtf8.String(k.Name), true
	case *ast.StringLit:
		return k.Value, true
	}
	return "", false
}

// isAnonymousFunction reports whether e is a function or class expression without a name.
func isAnonymousFunction(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Function:
		return e.Name == nil
	case *ast.Class:
		return e.Name == nil
	}
	return false
}

// assignLocal publishes the value of e to local after evaluation succeeds.
func (f *fn) assignLocal(e ast.Expr, local int32, name wtf8.String, hasName bool) {
	if f.singleWrite(e) {
		f.maybeNamed(e, local, name, hasName)
		return
	}
	t := f.newReg()
	f.maybeNamed(e, t, name, hasName)
	f.emit(bytecode.OpMove, local, t, 0)
	f.free(t)
}

// maybeNamed compiles e into dst, applying NamedEvaluation with name when hasName is true.
func (f *fn) maybeNamed(e ast.Expr, dst int32, name wtf8.String, hasName bool) {
	if hasName {
		f.named(e, dst, name)
		return
	}
	f.expr(e, dst)
}

// named compiles e into dst. When e is an anonymous function or class, it gets the name name.
func (f *fn) named(e ast.Expr, dst int32, name wtf8.String) {
	switch e := e.(type) {
	case *ast.Function:
		if e.Name == nil {
			f.closure(e, dst, name)
			return
		}
	case *ast.Class:
		if e.Name == nil {
			f.class(e, dst, name, true, -1)
			return
		}
	}
	f.expr(e, dst)
}

// namedByKey compiles e into dst. When e is an anonymous function or class, it gets the name
// of the property key in the register key.
func (f *fn) namedByKey(e ast.Expr, dst, key int32) {
	switch e := e.(type) {
	case *ast.Function:
		if e.Name == nil {
			f.closure(e, dst, "")
			f.emit(bytecode.OpSetFuncName, dst, key, bytecode.NamePrefixNone)
			return
		}
	case *ast.Class:
		if e.Name == nil {
			f.class(e, dst, "", false, key)
			return
		}
	}
	f.expr(e, dst)
}

// propertyKey compiles the key of a property definition into a fresh register.
func (f *fn) propertyKey(key ast.Expr, computed bool) int32 {
	k := f.newReg()
	if computed {
		f.expr(key, k)
		f.emit(bytecode.OpToPropertyKey, k, k, -1)
		return k
	}
	switch key := key.(type) {
	case *ast.Identifier:
		f.emit(bytecode.OpLoadK, k, f.constStr(wtf8.String(key.Name)), 0)
	case *ast.PrivateName:
		f.loadVar("#"+key.Name, k, false)
	default:
		f.expr(key, k)
		f.emit(bytecode.OpToPropertyKey, k, k, -1)
	}
	return k
}

func (f *fn) objectLit(n *ast.ObjectLit, dst int32) {
	if f.objectLitFused(n, dst) {
		return
	}
	mark := f.top
	defer f.free(mark)
	obj := f.newReg()
	f.objectLitIn(n, obj)
	f.emit(bytecode.OpMove, dst, obj, 0)
}

// objectLitIn builds the object of n in the register obj.
func (f *fn) objectLitIn(n *ast.ObjectLit, obj int32) {
	if f.objectLitFused(n, obj) {
		return
	}
	mark := f.top
	defer f.free(mark)
	slots := int32(namedProperties(f.c, n))
	pc := f.emit(bytecode.OpNewObject, obj, 0, slots)
	if slots == 0 && f.firstEmptyObject == 0 {
		f.firstEmptyObject = int32(pc) + 1
	}
	for i := range n.Properties {
		f.c.step()
		p := &n.Properties[i]
		m := f.top
		switch p.Kind {
		case ast.PropertySpread:
			v := f.immediateOperand(p.Value)
			f.emit(bytecode.OpCopyProps, obj, v, 0)
		case ast.PropertyInit:
			name, static := keyName(p.Key, p.Computed)
			switch {
			case static && name == "__proto__" && !p.Shorthand:
				v := f.immediateOperand(p.Value)
				f.emit(bytecode.OpSetProto, obj, v, 0)
			case static && !isIndexString(name):
				var v int32
				if isAnonymousFunction(p.Value) {
					v = f.newReg()
					f.named(p.Value, v, name)
				} else {
					v = f.immediateOperand(p.Value)
				}
				f.emit(bytecode.OpDefineFieldK, obj, f.site(name), v)
			default:
				k := f.propertyKey(p.Key, p.Computed)
				v := f.newReg()
				f.namedByKey(p.Value, v, k)
				f.emit(bytecode.OpDefineField, obj, k, v)
			}
		case ast.PropertyMethod, ast.PropertyGet, ast.PropertySet:
			f.method(obj, p.Key, p.Computed, p.Value.(*ast.Function), p.Kind, true)
		}
		f.free(m)
	}
}

// namedProperties returns the number of properties of n that have a name known at compile time.
func namedProperties(c *compiler, n *ast.ObjectLit) int {
	var count int
	for i := range n.Properties {
		c.step()
		p := &n.Properties[i]
		if p.Kind == ast.PropertySpread {
			continue
		}
		if name, static := keyName(p.Key, p.Computed); static && name != "__proto__" && !isIndexString(name) {
			count++
		}
	}
	return count
}

// objectLitFused compiles n into a single OpNewObjectLit when n has 1-4 distinct static data
// properties (no computed keys, getters/setters, __proto__, keys that start with a digit, or
// duplicate keys).
func (f *fn) objectLitFused(n *ast.ObjectLit, dst int32) bool {
	if len(n.Properties) == 0 || len(n.Properties) > 4 {
		return false
	}
	var names [4]wtf8.String
	var keyIndices [4]int32
	for i := range n.Properties {
		p := &n.Properties[i]
		if p.Kind != ast.PropertyInit {
			return false
		}
		name, static := keyName(p.Key, p.Computed)
		if !static || name == "__proto__" || isIndexString(name) {
			return false
		}
		for j := range i {
			if names[j] == name {
				return false
			}
		}
		names[i] = name
		keyIndices[i] = f.key(name)
	}
	mark := f.top
	defer f.free(mark)
	base := f.top
	for i := range n.Properties {
		p := &n.Properties[i]
		r := f.newReg()
		m := f.top
		if isAnonymousFunction(p.Value) {
			f.named(p.Value, r, names[i])
		} else {
			f.exprInto(p.Value, r, true)
		}
		f.free(m)
	}
	litIdx := int32(len(f.f.ObjectLits))
	keys := make([]int32, len(n.Properties))
	copy(keys, keyIndices[:len(n.Properties)])
	f.f.ObjectLits = append(f.f.ObjectLits, keys)
	f.emit(bytecode.OpNewObjectLit, dst, litIdx, base)
	f.emit(bytecode.OpExtra, int32(len(n.Properties)), 0, 0)
	return true
}

// presizeNewObjects gives empty object literals room for the named stores that follow them.
func (f *fn) presizeNewObjects() {
	code := f.f.Code
	for pc := int(f.firstEmptyObject) - 1; pc < len(code); pc++ {
		f.c.step()
		in := &code[pc]
		if in.Op != bytecode.OpNewObject || in.C != 0 {
			continue
		}
		reg, next := in.A, pc+1
		if next < len(code) && code[next].Op == bytecode.OpMove && code[next].B == reg {
			reg = code[next].A
			next++
		}

		// The operand is only a capacity hint. Each store has its own cache site, so compare
		// the names at those sites to count repeated stores to the same property once.
		var seen [bytecode.MaxInlineObjectValues]int32
		var count int
	scan:
		for ; next < len(code) && count < len(seen); next++ {
			f.c.step()
			store := code[next]
			switch store.Op {
			case bytecode.OpSetProp:
				if store.A != reg {
					break scan
				}
				name := f.f.Keys[store.B]
				for _, site := range seen[:count] {
					if f.f.Keys[site] == name {
						continue scan
					}
				}
				seen[count] = store.B
				count++
			case bytecode.OpLoadK, bytecode.OpLoadInt, bytecode.OpLoadTrue, bytecode.OpLoadFalse,
				bytecode.OpLoadNull, bytecode.OpLoadUndef, bytecode.OpMove, bytecode.OpGetUpval:
				if store.A == reg {
					break scan
				}
			case bytecode.OpSeal:
				// A seal before a store of a string with appends writes no register.
			default:
				break scan
			}
		}
		in.C = int32(count)
		// Look ahead up to 12 instructions for indexed writes on reg so OpNewObject allocates
		// an inline objectTail upfront.
		limit := min(next+12, len(code))
		for k := next; k < limit; k++ {
			st := code[k]
			switch st.Op {
			case bytecode.OpSetIndex, bytecode.OpSetIndexInt:
				if st.A == reg {
					in.B = 1
					k = limit
				}
			case bytecode.OpReturn, bytecode.OpReturnUndef, bytecode.OpReturnDerived, bytecode.OpThrow:
				k = limit
			default:
				if bytecode.MayWrite(code, k, int(reg)) {
					k = limit
				}
			}
		}
	}
}

// method defines the method, getter or setter fnNode on the object in the register obj.
func (f *fn) method(obj int32, key ast.Expr, computed bool, fnNode *ast.Function, kind ast.PropertyKind, enumerable bool) {
	k := f.propertyKey(key, computed)
	v := f.newReg()
	name, static := keyName(key, computed)
	if p, ok := key.(*ast.PrivateName); ok && !computed {
		name, static = wtf8.String("#"+p.Name), true
	}
	prefix := int32(bytecode.NamePrefixNone)
	switch kind {
	case ast.PropertyGet:
		prefix = bytecode.NamePrefixGet
		name = "get " + name
	case ast.PropertySet:
		prefix = bytecode.NamePrefixSet
		name = "set " + name
	}
	f.closure(fnNode, v, name)
	if !static {
		f.emit(bytecode.OpSetFuncName, v, k, prefix)
	}
	flag := int32(0)
	if enumerable {
		flag = 1
	}
	switch kind {
	case ast.PropertyGet:
		f.emit(bytecode.OpDefineAccessor, obj, k, v)
		f.emit(bytecode.OpExtra, flag, 0, 0)
	case ast.PropertySet:
		f.emit(bytecode.OpDefineAccessor, obj, k, v)
		f.emit(bytecode.OpExtra, flag, 1, 0)
	default:
		if enumerable {
			f.emit(bytecode.OpSetHome, v, obj, 0)
			f.emit(bytecode.OpDefineField, obj, k, v)
		} else {
			f.emit(bytecode.OpDefineMethod, obj, k, v)
		}
	}
}

// compoundOp returns the instruction of a compound assignment operator.
func compoundOp(op ast.Op) bytecode.Opcode {
	return binaryOps[op]
}

// assign compiles the assignment n. dst is -1 when the value is not needed.
func (f *fn) assign(n *ast.AssignExpr, dst int32) {
	mark := f.top
	defer f.free(mark)
	logical := n.Op == ast.OpAnd || n.Op == ast.OpOr || n.Op == ast.OpCoalesce

	shortCircuit := func(reg int32) int {
		switch n.Op {
		case ast.OpAnd:
			return f.emit(bytecode.OpJumpIfNot, 0, reg, 0)
		case ast.OpOr:
			return f.emit(bytecode.OpJumpIf, 0, reg, 0)
		}
		return f.emit(bytecode.OpJumpIfNotNullish, 0, reg, 0)
	}

	switch target := n.Target.(type) {
	case *ast.Identifier:
		name := target.Name
		hasName := !target.Parenthesized
		lb := f.assignableLocal(name)
		local := int32(-1)
		if lb != nil {
			local = lb.reg
		}
		switch {
		case n.Op == ast.OpNone:
			if local >= 0 {
				if v, ok := n.Value.(*ast.BinaryExpr); ok && v.Op == ast.OpAdd {
					if id, ok := v.Left.(*ast.Identifier); ok && id.Name == name && !f.clobbers(name, v.Right) {
						if f.appends(lb, v.Right) {
							f.emitStringGrowth(local, v.Right, dst, bytecode.OpAppend)
							return
						}
						if s, ok := v.Right.(*ast.StringLit); ok {
							f.emitConcatK(local, s, dst)
							return
						}
					}
					if id, ok := v.Right.(*ast.Identifier); ok && id.Name == name &&
						!f.clobbers(name, v.Left) && f.appends(lb, v.Left) {
						f.emitStringGrowth(local, v.Left, dst, bytecode.OpPrepend)
						return
					}
				}
				if f.chainedStore(n.Value, lb) {
					if f.c.stringValued(n.Value) {
						lb.stringInit = true
					} else if f.c.nonStringValued(n.Value) {
						lb.nonStringWrite = true
					}
					if dst >= 0 && dst != local {
						f.emit(bytecode.OpMove, dst, local, 0)
					}
					return
				}
				f.assignLocal(n.Value, local, wtf8.String(name), hasName)
				if f.c.stringValued(n.Value) {
					lb.stringInit = true
				} else if f.c.nonStringValued(n.Value) {
					lb.nonStringWrite = true
				}
				f.result(dst, local)
				return
			}
			scope := f.assignmentScope(target, name, f.inert(n.Value))
			if id, ok := n.Value.(*ast.Identifier); ok && scope == storeResolves && dst < 0 {
				// An inert local variable keeps its value until the store, which can read
				// its register.
				if r := f.localReg(id.Name); r >= 0 {
					f.storeVarTo(n, name, r, false, scope)
					return
				}
			}
			t := dst
			if t < 0 {
				t = f.newReg()
			}
			f.maybeNamed(n.Value, t, wtf8.String(name), hasName)
			f.storeVarTo(n, name, t, false, scope)
		case logical:
			if lb != nil && f.c.nonStringValued(n.Value) {
				lb.nonStringWrite = true
			}
			t := dst
			if t < 0 {
				t = f.newReg()
			}
			scope := f.readAssignment(n, name, t)
			skip := shortCircuit(t)
			f.maybeNamed(n.Value, t, wtf8.String(name), hasName)
			f.storeVarTo(n, name, t, false, scope)
			f.patch(skip)
		default:
			if lb != nil && n.Op != ast.OpAdd {
				lb.nonStringWrite = true
			}
			if local >= 0 && !f.clobbers(name, n.Value) {
				if n.Op == ast.OpAdd && f.appends(lb, n.Value) {
					f.emitStringGrowth(local, n.Value, dst, bytecode.OpAppend)
					return
				}
				if s, ok := n.Value.(*ast.StringLit); ok && n.Op == ast.OpAdd {
					f.emitConcatK(local, s, dst)
					return
				}
				if k, ok := numberLit(n.Value); ok {
					if op := constOps[n.Op]; op != 0 {
						f.emit(op, local, local, f.constArg(op, k))
						if dst >= 0 && dst != local {
							f.emit(bytecode.OpMove, dst, local, 0)
						}
						return
					}
				}
				r := f.immediateOperand(n.Value)
				if n.Op == ast.OpAdd {
					f.markMulAdd(mark, local, r)
				} else if n.Op == ast.OpSub {
					f.markMulSub(mark, local, r)
				}
				pc := f.emit(compoundOp(n.Op), local, local, r)
				if n.Op == ast.OpAdd && !f.c.stringValued(n.Value) && f.canAccumulate(local) {
					f.f.Code[pc].Flags |= bytecode.FlagAccumulate
				}
				if dst >= 0 && dst != local {
					f.emit(bytecode.OpMove, dst, local, 0)
				}
				return
			}
			old := f.newReg()
			scope := f.readAssignment(n, name, old)
			r := f.immediateOperand(n.Value)
			t := dst
			if t < 0 {
				t = f.newReg()
			}
			f.emit(compoundOp(n.Op), t, old, r)
			f.storeVarTo(n, name, t, false, scope)
		}
	case *ast.MemberExpr:
		// A compound or logical assignment runs the getter after the reference.
		t := f.assignTargetBefore(target, n.Value, n.Op == ast.OpNone, n.Op != ast.OpNone, n.Op != ast.OpNone)
		switch {
		case n.Op == ast.OpNone:
			// The result is the value read before the store, which can run code.
			v := f.heldOperand(n.Value, func(name string) bool {
				return dst >= 0 && f.otherCodeAssigns(name)
			})
			f.storeTarget(t, v)
			if dst >= 0 {
				f.result(dst, v)
			}
		case logical:
			v := f.newReg()
			f.loadTarget(t, v)
			skip := shortCircuit(v)
			f.expr(n.Value, v)
			f.storeTarget(t, v)
			f.patch(skip)
			if dst >= 0 {
				f.emit(bytecode.OpMove, dst, v, 0)
			}
		default:
			old := f.newReg()
			f.loadTarget(t, old)
			if op := constOps[n.Op]; op != 0 {
				if k, ok := numberLit(n.Value); ok {
					f.emit(op, old, old, f.constArg(op, k))
					f.storeTarget(t, old)
					if dst >= 0 {
						f.emit(bytecode.OpMove, dst, old, 0)
					}
					break
				}
			}
			r := f.immediateOperand(n.Value)
			f.emit(compoundOp(n.Op), old, old, r)
			f.storeTarget(t, old)
			if dst >= 0 {
				f.emit(bytecode.OpMove, dst, old, 0)
			}
		}
	case *ast.CallExpr:
		f.callTarget(target)
	default:
		v := f.sourceOperand(n.Value, n.Target)
		f.destructure(n.Target, v, patAssign)
		if dst >= 0 {
			f.result(dst, v)
		}
	}
}

// chainedStore compiles e, the value assigned to the local variable lb,
// when e is a property assignment whose value can be computed straight into lb.reg, and reports
// whether it did.
func (f *fn) chainedStore(e ast.Expr, lb *binding) bool {
	inner, ok := e.(*ast.AssignExpr)
	if !ok || inner.Op != ast.OpNone {
		return false
	}
	m, ok := inner.Target.(*ast.MemberExpr)
	if !ok || m.Optional {
		return false
	}
	if _, ok := m.Object.(*ast.SuperExpr); ok {
		return false
	}
	if _, ok := m.Property.(*ast.PrivateName); ok {
		return false
	}
	name, local := lb.name, lb.reg
	// The variable gets the value before the store, which can throw, so only code that cannot
	// see the variable may run between them, and the reference must not read the variable.
	if !f.unobserved(name) || f.c.mentions(m, name) || !f.singleWrite(inner.Value) {
		return false
	}
	mark := f.top
	defer f.free(mark)
	t := f.assignTargetBefore(m, inner.Value, true, false, false)
	f.expr(inner.Value, local)
	f.storeTarget(t, local)
	return true
}

// unobserved reports whether the local variable name can be read only by the code of f outside
// exception handlers.
func (f *fn) unobserved(name string) bool {
	// Other code reads a register only through the closures of the function, which read the
	// registers of the variables they capture, a direct eval, and the arguments object or
	// Function.prototype.arguments for a parameter. Code run after a throw reads it only in
	// a catch or finally block of the function.
	if f.node == nil || f.node.Nested != 0 || f.anyMutated || f.catchDepth > 0 {
		return false
	}
	if name == "arguments" || f.isParam(name) {
		return false
	}
	for _, c := range f.control {
		if c.kind == ctlFinally {
			return false
		}
	}
	return true
}

// isParam reports whether name is a parameter of f.
func (f *fn) isParam(name string) bool {
	found := false
	for _, p := range f.node.Params {
		f.c.patternNames(p, func(id *ast.Identifier) {
			if id.Name == name {
				found = true
			}
		})
	}
	return found
}

// mentions reports whether the identifier name occurs in n.
func (c *compiler) mentions(n ast.Node, name string) bool {
	found := false
	c.walk(n, func(m ast.Node) bool {
		if id, ok := m.(*ast.Identifier); ok && id.Name == name {
			found = true
		}
		return !found
	})
	return found
}

func (f *fn) yield(n *ast.YieldExpr, dst int32) {
	mark := f.top
	defer f.free(mark)
	if n.Delegate {
		f.yieldDelegate(n, dst)
		return
	}
	v := f.newReg()
	if n.Arg != nil {
		f.expr(n.Arg, v)
	} else {
		f.emit(bytecode.OpLoadUndef, v, 0, 0)
	}
	if f.f.IsAsync {
		f.emit(bytecode.OpAwait, v, v, 0)
	}
	f.emit(bytecode.OpYield, dst, v, 0)
}

// yieldDelegate compiles yield*.
func (f *fn) yieldDelegate(n *ast.YieldExpr, dst int32) {
	// it and it+1 hold the iterator and its next method.
	it := f.newRegs(2)
	src := f.immediateOperand(n.Arg)
	kind := int32(bytecode.IterSyncNext)
	if f.f.IsAsync {
		kind = bytecode.IterAsync
	}
	f.emit(bytecode.OpGetIterator, it, src, kind)

	// recv holds the value that was sent in, and recv+1 whether the called method exists.
	recv := f.newRegs(2)
	res := f.newReg()
	f.emit(bytecode.OpLoadUndef, recv, 0, 0)

	// The first next call receives undefined. Later calls receive the value sent to yield.
	onNext := f.pc()
	callBase := f.newRegs(3)
	f.emit(bytecode.OpMove, callBase, it+1, 0)
	f.emit(bytecode.OpMove, callBase+1, it, 0)
	f.emit(bytecode.OpMove, callBase+2, recv, 0)
	if f.f.IsAsync {
		f.emit(bytecode.OpCall, callBase, callBase, 1)
		f.emit(bytecode.OpAwait, res, callBase, 0)
	} else {
		f.emit(bytecode.OpCall, res, callBase, 1)
	}
	f.free(callBase)
	afterNext := f.jump()

	resume := f.pc()
	mode := f.newReg()
	f.emit(bytecode.OpGenResumeMode, mode, 0, 0)
	f.emit(bytecode.OpJumpIfInt, onNext, mode, bytecode.ResumeNext)
	onReturn := f.emit(bytecode.OpJumpIfInt, 0, mode, bytecode.ResumeReturn)
	f.free(mode)

	// A missing throw method closes the iterator before raising a TypeError.
	f.emit(bytecode.OpIterCall, recv, it, f.key("throw"))
	hasThrow := f.emit(bytecode.OpJumpIf, 0, recv+1, 0)
	if f.f.IsAsync {
		f.asyncIterClose(it)
	} else {
		f.emit(bytecode.OpIterClose, it, -1, 0)
	}
	f.emit(bytecode.OpThrowError, bytecode.ThrowTypeError, f.constStr("the iterator does not provide a 'throw' method"), 0)
	f.patch(hasThrow)
	resultOp := bytecode.OpMove
	if f.f.IsAsync {
		resultOp = bytecode.OpAwait
	}
	f.emit(resultOp, res, recv, 0)
	afterThrow := f.jump()

	// Save the received value for the return if the iterator has no return method.
	f.patch(onReturn)
	ret := f.newReg()
	f.emit(bytecode.OpMove, ret, recv, 0)
	f.emit(bytecode.OpIterCall, recv, it, f.key("return"))
	hasReturn := f.emit(bytecode.OpJumpIf, 0, recv+1, 0)
	if f.f.IsAsync {
		f.emit(bytecode.OpAwait, ret, ret, 0)
	}
	f.exit(exitReturn, nil, ret)
	f.patch(hasReturn)
	f.emit(resultOp, res, recv, 0)
	// A finished inner iterator makes the generator return its value.
	returnNotDone := f.emit(bytecode.OpYieldDelegateResult, ret, res, 0)
	f.exit(exitReturn, nil, ret)
	f.free(ret)

	f.patch(afterNext)
	f.patch(afterThrow)
	notDone := f.emit(bytecode.OpYieldDelegateResult, dst, res, 0)
	end := f.jump()
	f.patchC(notDone)
	f.patchC(returnNotDone)
	yielded := res
	if f.f.IsAsync {
		f.emitGetProp(recv, res, f.site("value"))
		yielded = recv
	}
	f.emit(bytecode.OpYield, recv, yielded, 1)
	f.jumpTo(resume)
	f.patch(end)
}
