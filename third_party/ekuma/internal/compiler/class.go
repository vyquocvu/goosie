// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler

import (
	"strconv"

	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// defaultConstructor returns the code of the constructor of a class that does not write one.
func (c *compiler) defaultConstructor(name wtf8.String, derived bool) *bytecode.Func {
	b := &bytecode.Func{
		Name:               wtf8.Clone(c.poll, name),
		File:               c.file,
		Strict:             true,
		IsConstructor:      true,
		IsClassConstructor: true,
		IsDerived:          derived,
	}
	emit := func(op bytecode.Opcode, a, b2, c2 int32) {
		b.Code = append(b.Code, bytecode.Instr{
			Op: op,
			A:  a,
			B:  b2,
			C:  c2,
		})
	}
	if !derived {
		b.NumRegs = 2
		emit(bytecode.OpLoadCallee, 0, 0, 0)
		emit(bytecode.OpLoadThis, 1, 0, 0)
		emit(bytecode.OpInitFields, 0, 1, 0)
		emit(bytecode.OpReturnUndef, 0, 0, 0)
		return b
	}
	// constructor(...args) { super(...args); }
	b.NeedsExtra = true
	b.NumRegs = 3
	emit(bytecode.OpLoadCallee, 0, 0, 0)
	emit(bytecode.OpSuperBase, 0, 0, 0)
	emit(bytecode.OpLoadNewTarget, 1, 0, 0)
	emit(bytecode.OpSuperSpread, 0, 0, 1)
	emit(bytecode.OpLoadCallee, 1, 0, 0)
	emit(bytecode.OpInitFields, 1, 0, 0)
	emit(bytecode.OpReturn, 0, 0, 0)
	return b
}

// class compiles the class n into dst. When hasName is true, name is the value of the name
// property. When the register nameKey is not -1 and n has no name, the name is that of the
// property key in it.
func (f *fn) class(n *ast.Class, dst int32, name wtf8.String, hasName bool, nameKey int32) {
	mark := f.top
	defer f.free(mark)
	f.classDepth++
	defer func() {
		f.classDepth--
	}()
	if n.Name != nil {
		name = wtf8.String(n.Name.Name)
		hasName = true
		nameKey = -1
	}

	// state holds the state of the evaluation of a class with decorators. The decorators of
	// the class are outside the class body, though still strict mode code.
	state := int32(-1)
	if n.Decorators != nil || n.MemberDecorators {
		state = f.newReg()
		if nameKey >= 0 {
			f.emit(bytecode.OpDecorateBegin, state, nameKey, 0)
		} else {
			r := f.newReg()
			if hasName {
				f.emit(bytecode.OpLoadK, r, f.constStr(name), 0)
			} else {
				f.emit(bytecode.OpLoadUndef, r, 0, 0)
			}
			f.emit(bytecode.OpDecorateBegin, state, r, 0)
			f.free(r)
		}
		for _, d := range n.Decorators {
			f.c.step()
			dm := f.top
			f.decorator(state, d)
			f.assertTop(dm, "after class decorator")
		}
		f.emit(bytecode.OpDecorateClass, state, 0, 0)
	}

	sc := f.pushScope()
	f.control = append(f.control, &ctl{
		kind: ctlScope,
		reg:  sc.firstReg,
	})
	var inner *binding
	if n.Name != nil {
		inner = f.declare(n.Name.Name, bindConst)
		inner.id = f.c.resolved.bindingOf(n.Scope, n.Name.Name, false)
		inner.tdz = true
		f.emit(bytecode.OpLoadTDZ, inner.reg, 0, 0)
	}
	// The heritage uses the class name binding and the surrounding private environment.
	parent := int32(-1)
	if n.Super != nil {
		parent = f.newReg()
		f.expr(n.Super, parent)
	}

	// Private names are variables of the class scope, so that closures find them.
	for i := range n.Members {
		f.c.step()
		m := &n.Members[i]
		p, ok := m.Key.(*ast.PrivateName)
		if !ok || m.Computed {
			continue
		}
		if f.scope.lookup("#"+p.Name) != nil {
			continue
		}
		b := f.declare("#"+p.Name, bindPseudo)
		isMethod := int32(0)
		if m.Kind == ast.MemberMethod {
			isMethod = 1
		}
		f.emit(bytecode.OpPrivateName, b.reg, f.key(wtf8.String(p.Name)), isMethod)
	}
	// The key of a field whose name is known only at run time is a variable of the class
	// scope, so that its initializer can name an anonymous function after it.
	for i := range n.Members {
		f.c.step()
		m := &n.Members[i]
		if m.Kind != ast.MemberField && m.Kind != ast.MemberAccessor || m.Value == nil || !isAnonymousFunction(m.Value.ExprBody) {
			continue
		}
		if _, ok := keyName(m.Key, m.Computed); ok {
			continue
		}
		if _, private := m.Key.(*ast.PrivateName); private {
			continue
		}
		v := "%fieldkey" + strconv.Itoa(i)
		f.declare(v, bindPseudo)
		if f.c.fieldKeys == nil {
			f.c.fieldKeys = map[*ast.Function]string{}
		}
		f.c.fieldKeys[m.Value] = v
	}

	// ctor holds the constructor and ctor+1 the prototype object.
	ctor := f.newRegs(2)
	var code *bytecode.Func
	if n.Constructor != nil {
		// The source text of a class constructor is the whole class.
		code = f.c.compileFunction(f, n.Constructor, name, n)
	} else {
		code = f.c.defaultConstructor(name, n.Super != nil)
		// The source text of a class constructor is the whole class.
		if f.c.attachSource(code, f, n) {
			f.c.detachFuncStrings(code)
		}
	}
	f.f.Protos = append(f.f.Protos, code)
	f.emit(bytecode.OpClosure, ctor, int32(len(f.f.Protos)-1), 0)
	f.captureScopes(ctor)
	f.emit(bytecode.OpClass, ctor+1, ctor, parent)
	if nameKey >= 0 {
		f.emit(bytecode.OpSetFuncName, ctor, nameKey, bytecode.NamePrefixNone)
	}
	proto := ctor + 1

	if state >= 0 {
		f.decoratedMembers(n, state, ctor)
		f.emit(bytecode.OpDecorateApply, ctor, state, ctor)
		if inner != nil {
			f.emit(bytecode.OpMove, inner.reg, ctor, 0)
			inner.tdz = false
			inner.initialized = true
		}
		f.emit(bytecode.OpDecorateFinish, state, ctor, 0)
		f.emit(bytecode.OpMove, dst, ctor, 0)
		f.control = f.control[:len(f.control)-1]
		f.popScope()
		return
	}

	// Static private methods and accessors are installed after all members are evaluated,
	// combining getter/setter pairs at the first position.
	type staticPrivate struct {
		key            int32
		getter, setter int32
		elem           int32
	}
	var staticPrivates []staticPrivate
	var staticPrivateAccessors map[string]int

	// The static fields and blocks run after everything else is defined.
	type static struct {
		key, value int32
		elem       int32
		block      bool
	}
	var statics []static

	for i := range n.Members {
		f.c.step()
		m := &n.Members[i]
		elemMark := f.top
		obj := proto
		if m.Static {
			obj = ctor
		}
		_, private := m.Key.(*ast.PrivateName)
		private = private && !m.Computed
		switch m.Kind {
		case ast.MemberConstructor:
		case ast.MemberMethod, ast.MemberGetter, ast.MemberSetter:
			kind := ast.PropertyMethod
			elem := int32(bytecode.ElemMethod)
			switch m.Kind {
			case ast.MemberGetter:
				kind = ast.PropertyGet
				elem = bytecode.ElemGetter
			case ast.MemberSetter:
				kind = ast.PropertySet
				elem = bytecode.ElemSetter
			}
			if !private {
				f.method(obj, m.Key, m.Computed, m.Value, kind, false)
				f.assertTop(elemMark+2, "before freeing class method")
				f.free(elemMark)
				break
			}
			pname := m.Key.(*ast.PrivateName).Name
			fname := wtf8.String("#" + pname)
			switch m.Kind {
			case ast.MemberGetter:
				fname = "get " + fname
			case ast.MemberSetter:
				fname = "set " + fname
			}
			if m.Static {
				if m.Kind == ast.MemberGetter || m.Kind == ast.MemberSetter {
					if idx, ok := staticPrivateAccessors[pname]; ok {
						v := f.newReg()
						f.closure(m.Value, v, fname)
						f.emit(bytecode.OpSetHome, v, obj, 0)
						if m.Kind == ast.MemberGetter {
							staticPrivates[idx].getter = v
						} else {
							staticPrivates[idx].setter = v
						}
						f.assertTop(elemMark+1, "after static private accessor half")
						break
					}
					k := f.propertyKey(m.Key, false)
					v := f.newReg()
					f.closure(m.Value, v, fname)
					f.emit(bytecode.OpSetHome, v, obj, 0)
					g, s := int32(-1), int32(-1)
					if m.Kind == ast.MemberGetter {
						g = v
					} else {
						s = v
					}
					if staticPrivateAccessors == nil {
						staticPrivateAccessors = map[string]int{}
					}
					staticPrivateAccessors[pname] = len(staticPrivates)
					staticPrivates = append(staticPrivates, staticPrivate{
						key:    k,
						getter: g,
						setter: s,
						elem:   bytecode.ElemAccessor,
					})
					f.assertTop(elemMark+2, "after static private accessor")
					break
				}
				k := f.propertyKey(m.Key, false)
				v := f.newReg()
				f.closure(m.Value, v, fname)
				f.emit(bytecode.OpSetHome, v, obj, 0)
				staticPrivates = append(staticPrivates, staticPrivate{
					key:    k,
					getter: v,
					setter: -1,
					elem:   bytecode.ElemMethod,
				})
				f.assertTop(elemMark+2, "after static private method")
				break
			}
			k := f.propertyKey(m.Key, false)
			v := f.newReg()
			f.closure(m.Value, v, fname)
			f.emit(bytecode.OpSetHome, v, obj, 0)
			f.emit(bytecode.OpAddField, ctor, k, v)
			f.emit(bytecode.OpExtra, elem, -1, 0)
			f.assertTop(elemMark+2, "before freeing private class method")
			f.free(elemMark)
		case ast.MemberField:
			k := f.propertyKey(m.Key, m.Computed)
			elem := int32(bytecode.ElemField)
			v, ok := f.fieldValue(m)
			if ok {
				elem |= bytecode.ElemValue
			} else {
				v = f.fieldInit(m, obj, k, private)
			}
			f.assertTop(elemMark+2, "after class field")
			if m.Static {
				// The key and the initializer stay in registers until the static fields run.
				statics = append(statics, static{
					key:   k,
					value: v,
					elem:  elem,
				})
				break
			}
			f.emit(bytecode.OpAddField, ctor, k, v)
			f.emit(bytecode.OpExtra, elem, -1, 0)
			f.free(elemMark)
		case ast.MemberAccessor:
			k := f.propertyKey(m.Key, m.Computed)
			acc := f.newRegs(3)
			f.emit(bytecode.OpAutoAccessor, acc, k, 0)
			fieldElem := int32(bytecode.ElemField)
			v := f.fieldInit(m, obj, k, private)
			if v < 0 {
				v = f.newReg()
				f.emit(bytecode.OpLoadUndef, v, 0, 0)
				fieldElem |= bytecode.ElemValue
			}
			if private {
				if m.Static {
					staticPrivates = append(staticPrivates, staticPrivate{
						key:    k,
						getter: acc + 1,
						setter: acc + 2,
						elem:   bytecode.ElemAccessor,
					})
				} else {
					f.emit(bytecode.OpAddField, ctor, k, acc+1)
					f.emit(bytecode.OpExtra, bytecode.ElemAccessor, acc+2, 0)
				}
			} else {
				f.emit(bytecode.OpDefineAccessor, obj, k, acc+1)
				f.emit(bytecode.OpExtra, 0, 0, 0)
				f.emit(bytecode.OpDefineAccessor, obj, k, acc+2)
				f.emit(bytecode.OpExtra, 0, 1, 0)
			}
			f.assertTop(elemMark+5, "after class accessor")
			if m.Static {
				// The backing storage and the initializer stay in registers until the static fields run.
				statics = append(statics, static{
					key:   acc,
					value: v,
					elem:  fieldElem,
				})
				break
			}
			f.emit(bytecode.OpAddField, ctor, acc, v)
			f.emit(bytecode.OpExtra, fieldElem, -1, 0)
			f.free(elemMark)
		case ast.MemberStaticBlock:
			v := f.newReg()
			f.closure(m.Value, v, "")
			f.emit(bytecode.OpSetHome, v, ctor, 0)
			statics = append(statics, static{
				value: v,
				block: true,
			})
			f.assertTop(elemMark+1, "after class static block")
		}
		if !m.Static || (!private && m.Kind != ast.MemberField && m.Kind != ast.MemberAccessor && m.Kind != ast.MemberStaticBlock) {
			f.assertTop(elemMark, "after class element")
		}
	}

	for _, sp := range staticPrivates {
		f.c.step()
		sm := f.top
		f.emit(bytecode.OpAddField, ctor, sp.key, sp.getter)
		f.emit(bytecode.OpExtra, sp.elem|bytecode.ElemStatic, sp.setter, 0)
		f.assertTop(sm, "after class static private method init")
	}

	if inner != nil {
		f.emit(bytecode.OpMove, inner.reg, ctor, 0)
		inner.tdz = false
		inner.initialized = true
	}
	for _, s := range statics {
		f.c.step()
		sm := f.top
		if s.block {
			base := f.newRegs(2)
			f.emit(bytecode.OpMove, base, s.value, 0)
			f.emit(bytecode.OpMove, base+1, ctor, 0)
			f.emit(bytecode.OpCall, base, base, 0)
			f.free(base)
			f.assertTop(sm, "after class static block call")
			continue
		}
		f.emit(bytecode.OpAddField, ctor, s.key, s.value)
		f.emit(bytecode.OpExtra, s.elem|bytecode.ElemStatic, -1, 0)
		f.assertTop(sm, "after class static field init")
	}

	f.emit(bytecode.OpMove, dst, ctor, 0)
	f.control = f.control[:len(f.control)-1]
	f.popScope()
}

// fieldValue loads the initial value of the field m into a fresh register and returns the
// register when m has no initializer or one that is a literal, which evaluates to the same
// value every time without running any code. It reports false otherwise.
func (f *fn) fieldValue(m *ast.ClassMember) (int32, bool) {
	if m.Value == nil {
		v := f.newReg()
		f.emit(bytecode.OpLoadUndef, v, 0, 0)
		return v, true
	}
	switch e := m.Value.ExprBody.(type) {
	case *ast.NumberLit, *ast.StringLit, *ast.BoolLit, *ast.NullLit:
	case *ast.Identifier:
		// The global undefined cannot be changed.
		if e.Name != "undefined" || f.resolve(e.Name).kind != refGlobal || f.dynDepth(e.Name) != 0 {
			return -1, false
		}
	default:
		return -1, false
	}
	v := f.newReg()
	f.expr(m.Value.ExprBody, v)
	return v, true
}

// fieldInit compiles the initializer of the field or auto-accessor m with the home object obj
// and the property key in the register k into a fresh register, and returns the register,
// or -1 when m has no initializer.
func (f *fn) fieldInit(m *ast.ClassMember, obj, k int32, private bool) int32 {
	if m.Value == nil {
		return -1
	}
	v := f.newReg()
	if fname, ok := keyName(m.Key, m.Computed); ok {
		f.c.nameField(m.Value, fname)
	} else if private {
		f.c.nameField(m.Value, wtf8.String("#"+m.Key.(*ast.PrivateName).Name))
	} else if name, ok := f.c.fieldKeys[m.Value]; ok {
		b, _ := f.lookupLocal(name)
		f.emit(bytecode.OpMove, b.reg, k, 0)
	}
	f.closure(m.Value, v, "")
	f.emit(bytecode.OpSetHome, v, obj, 0)
	return v
}

// decorator evaluates the decorator e and adds it to the decorators of the next element of
// the class whose evaluation state is in the register state.
func (f *fn) decorator(state int32, e ast.Expr) {
	mark := f.top
	defer f.free(mark)
	f.setPos(e.Start())
	// The decorator goes to base and its receiver to base+1.
	base := f.newRegs(2)
	if !f.callReference(e, base) {
		f.emit(bytecode.OpLoadUndef, base+1, 0, 0)
	}
	f.emit(bytecode.OpDecorateAdd, state, base, base+1)
}

// decoratedMembers compiles the members of the class n, which has decorators, into steps of
// the evaluation whose state is in the register state. ctor holds the constructor and ctor+1
// the prototype.
func (f *fn) decoratedMembers(n *ast.Class, state, ctor int32) {
	proto := ctor + 1
	for i := range n.Members {
		f.c.step()
		m := &n.Members[i]
		mark := f.top
		for _, d := range m.Decorators {
			f.c.step()
			dm := f.top
			f.decorator(state, d)
			f.assertTop(dm, "after member decorator")
		}
		obj := proto
		elem := int32(0)
		if m.Static {
			obj = ctor
			elem = bytecode.ElemStatic
		}
		_, private := m.Key.(*ast.PrivateName)
		private = private && !m.Computed
		k, v := int32(-1), int32(-1)
		want := mark
		switch m.Kind {
		case ast.MemberConstructor:
			f.assertTop(mark, "after decorated class constructor")
			continue
		case ast.MemberMethod, ast.MemberGetter, ast.MemberSetter:
			k = f.propertyKey(m.Key, m.Computed)
			v = f.newReg()
			name, static := keyName(m.Key, m.Computed)
			if private {
				name, static = wtf8.String("#"+m.Key.(*ast.PrivateName).Name), true
			}
			prefix := int32(bytecode.NamePrefixNone)
			kind := int32(bytecode.ElemMethod)
			switch m.Kind {
			case ast.MemberGetter:
				prefix = bytecode.NamePrefixGet
				name = "get " + name
				kind = bytecode.ElemGetter
			case ast.MemberSetter:
				prefix = bytecode.NamePrefixSet
				name = "set " + name
				kind = bytecode.ElemSetter
			}
			elem |= kind
			f.closure(m.Value, v, name)
			if !static {
				f.emit(bytecode.OpSetFuncName, v, k, prefix)
			}
			f.emit(bytecode.OpSetHome, v, obj, 0)
			want = mark + 2
		case ast.MemberField:
			k = f.propertyKey(m.Key, m.Computed)
			v = f.fieldInit(m, obj, k, private)
			elem |= bytecode.ElemField
			want = mark + 1
			if v >= 0 {
				want++
			}
		case ast.MemberAccessor:
			k = f.propertyKey(m.Key, m.Computed)
			v = f.fieldInit(m, obj, k, private)
			elem |= bytecode.ElemAccessor
			want = mark + 1
			if v >= 0 {
				want++
			}
		case ast.MemberStaticBlock:
			v = f.newReg()
			f.closure(m.Value, v, "")
			f.emit(bytecode.OpSetHome, v, ctor, 0)
			elem |= bytecode.ElemStaticBlock
			want = mark + 1
		}
		f.assertTop(want, "before freeing decorated class member")
		f.emit(bytecode.OpDecorateElement, state, k, v)
		f.emit(bytecode.OpExtra, elem, 0, 0)
		f.free(mark)
	}
}
