// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"slices"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// This file implements the decorators proposal (https://github.com/tc39/proposal-decorators):
// auto-accessors, and the evaluation of classes that have decorators. It also implements the
// decorator metadata proposal (https://github.com/tc39/proposal-decorator-metadata).

// elemInitializer is the kind of a [heap.ClassElement] that is an initializer that a decorator of a
// method added. It runs on every instance before the fields are defined.
const elemInitializer = 16

// decoratorDef is a DecoratorDefinition Record.
type decoratorDef struct {
	decorator heap.Value
	receiver  heap.Value
}

// elementDef is a ClassElementDefinition Record, or a static block.
type elementDef struct {
	// kind is a bytecode Elem kind without [bytecode.ElemStatic].
	kind   int
	static bool
	key    heap.Value

	// value is the function of a method, a getter or a setter, the initializer of a field or
	// an auto-accessor, or nil, or the function of a static block.
	value *heap.Object

	// getter, setter and storage are the getter, the setter and the backing private name of an auto-accessor.
	getter, setter, storage *heap.Object

	decorators []decoratorDef
	dec        *heap.FieldDecoration
}

func (e *elementDef) ensureDec() *heap.FieldDecoration {
	if e.dec == nil {
		e.dec = &heap.FieldDecoration{}
	}
	return e.dec
}

// classDecoratorName holds the raw class name passed to OpDecorateBegin (undefined when unnamed,
// a string, or a property key) and normalizes non-strings for ClassDecoratorContext.name.
type classDecoratorName struct {
	raw heap.Value
}

func (n classDecoratorName) contextValue(cx *ExecutionContext) heap.Value {
	if n.raw.IsUndefined() {
		return heap.Undefined
	}
	if n.raw.IsString() {
		return n.raw
	}
	return cx.NewString(cx.funcNameOfKey(n.raw))
}

// classDecoration is the state of the evaluation of a class that has decorators.
type classDecoration struct {
	name classDecoratorName

	// pending are the decorators of the element that is evaluated next, in source order.
	pending []decoratorDef

	classDecorators []decoratorDef
	elements        []*elementDef

	// metadata is the object that the context objects of the decorators share.
	metadata *heap.Object

	staticMethodInitializers []*heap.Object
	classInitializers        []*heap.Object
}

// decorationState is the Record that tells whether the call of a decorator has finished.
type decorationState struct {
	finished     bool
	initializers *[]*heap.Object
}

// newClassDecoration returns a new state for the evaluation of the class with the name name.
func (ag *agent) newClassDecoration(name heap.Value) heap.Value {
	return heap.RawObjectValue(heap.NewObjectWithState(nil, heap.ClassObject, &classDecoration{
		name: classDecoratorName{raw: name},
	}))
}

// autoAccessorOp performs the instruction i, an [bytecode.OpAutoAccessor], on the registers regs.
func (cx *ExecutionContext) autoAccessorOp(regs []heap.Value, i *bytecode.Instr) {
	privateName, getter, setter := cx.makeAutoAccessor(regs[i.B])
	regs[i.A] = heap.RawObjectValue(privateName)
	regs[i.A+1] = heap.RawObjectValue(getter)
	regs[i.A+2] = heap.RawObjectValue(setter)
}

// decorateOp performs the instruction i, one of [bytecode.OpDecorateBegin] through
// [bytecode.OpDecorateFinish], on the registers regs; x is the [bytecode.OpExtra] after an
// [bytecode.OpDecorateElement]. It returns the value for the register a of a step that has one.
// The registers may move when it returns.
func (cx *ExecutionContext) decorateOp(regs []heap.Value, i, x *bytecode.Instr) (heap.Value, bool) {
	switch i.Op {
	case bytecode.OpDecorateBegin:
		return cx.newClassDecoration(regs[i.B]), true
	case bytecode.OpDecorateApply:
		return cx.applyClassDecorators(heap.ObjectExtState(heap.ValueRawObject(regs[i.B])).(*classDecoration), heap.ValueRawObject(regs[i.C])), true
	}
	st := heap.ObjectExtState(heap.ValueRawObject(regs[i.A])).(*classDecoration)
	switch i.Op {
	case bytecode.OpDecorateAdd:
		st.pending = append(st.pending, decoratorDef{
			decorator: regs[i.B],
			receiver:  regs[i.C],
		})
	case bytecode.OpDecorateClass:
		st.classDecorators = st.pending
		st.pending = nil
	case bytecode.OpDecorateElement:
		var k, v heap.Value
		if i.B >= 0 {
			k = regs[i.B]
		}
		if i.C >= 0 {
			v = regs[i.C]
		}
		cx.addDecoratedElement(st, int(x.A), k, heap.ValueRawObject(v))
	case bytecode.OpDecorateFinish:
		cx.finishClass(st, regs[i.B])
	}
	return heap.Undefined, false
}

// addDecoratedElement adds the class element of the Elem kind elem with the key k and the value
// or initializer v, which may be nil, to the state st, with the decorators added so far.
func (cx *ExecutionContext) addDecoratedElement(st *classDecoration, elem int, k heap.Value, v *heap.Object) {
	e := &elementDef{
		kind:       elem &^ bytecode.ElemStatic,
		static:     elem&bytecode.ElemStatic != 0,
		key:        k,
		value:      v,
		decorators: st.pending,
	}
	st.pending = nil
	if e.kind == bytecode.ElemAccessor {
		e.storage, e.getter, e.setter = cx.makeAutoAccessor(k)
	}
	st.elements = append(st.elements, e)
}

// makeAutoAccessor returns the backing private name, the getter and the setter of an
// auto-accessor with the key k, which is a property key or a private name.
func (cx *ExecutionContext) makeAutoAccessor(k heap.Value) (backing, getter, setter *heap.Object) {
	name := cx.funcNameOfKey(k)
	storageName := name
	if heap.ObjectClass(heap.ValueRawObject(k)) == heap.ClassPrivateName {
		storageName = heap.ObjectRawString(heap.ValueRawObject(k))
	}
	backing = heap.NewPrivateName(heap.Clip(storageName, 1024, "") + " accessor storage")
	getter = cx.NewNativeWithState(cx.AffixString("get ", name, ""), 0, nativeAutoAccessorGetter, backing)
	setter = cx.NewNativeWithState(cx.AffixString("set ", name, ""), 1, nativeAutoAccessorSetter, backing)
	return backing, getter, setter
}

// autoAccessorGetter is the code of the getters of auto-accessors. Their state is the backing
// private name, a *heap.Object.
func autoAccessorGetter(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	return cx.privateGet(this, cx.ActiveNativeState().(*heap.Object))
}

// autoAccessorSetter is the code of the setters of auto-accessors. Their state is the backing
// private name, a *heap.Object.
func autoAccessorSetter(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	cx.privateSet(this, cx.ActiveNativeState().(*heap.Object), argAt(args, 0))
	return heap.Undefined
}

// privateGet implements PrivateGet.
func (cx *ExecutionContext) privateGet(o heap.Value, name *heap.Object) heap.Value {
	v, getter := cx.getPrivate(o, name)
	if getter != nil {
		return cx.Call(getter, o)
	}
	return v
}

// privateSet implements PrivateSet.
func (cx *ExecutionContext) privateSet(o heap.Value, name *heap.Object, v heap.Value) {
	if setter := cx.setPrivate(o, name, v); setter != nil {
		cx.Call(setter, o, v)
	}
}

// applyClassDecorators performs the steps of ClassDefinitionEvaluation from the application of
// the decorators of the elements to the application of the decorators of the class F, and
// returns the class that the decorators of the class returned.
func (cx *ExecutionContext) applyClassDecorators(st *classDecoration, f *heap.Object) heap.Value {
	proto := heap.ObjectFn(f).Home()

	// Nothing has had access to F yet, so its [[Prototype]] is still constructorParent. Without
	// a ClassHeritage it is %Function.prototype%, whose non-configurable, non-writable
	// @@metadata is null, as the spec gives for that case.
	parent := cx.Get(heap.ObjectShape(f).Proto(), heap.NamedKey(cx.WellKnownSymbol(heap.SymbolMetadata)))
	var metadataProto *heap.Object
	if parent.IsObject() {
		metadataProto = heap.ValueRawObject(parent)
	} else if !parent.IsNullish() {
		cx.ThrowTypeError("parent metadata must be an object, null, or undefined")
	}
	st.metadata = cx.NewObject(metadataProto)
	var instanceMethodInitializers []*heap.Object

	home := func(e *elementDef) *heap.Object {
		if e.static {
			return f
		}
		return proto
	}
	isMethod := func(e *elementDef) bool {
		return e.kind != bytecode.ElemField && e.kind != bytecode.ElemStaticBlock
	}
	for _, static := range [2]bool{true, false} {
		for i, e := range st.elements {
			cx.PollAt(int64(i))
			if e.static != static || !isMethod(e) {
				continue
			}
			extra := &instanceMethodInitializers
			var accessorExtra []*heap.Object
			switch {
			case e.kind == bytecode.ElemAccessor:
				extra = &accessorExtra
			case static:
				extra = &st.staticMethodInitializers
			}
			cx.applyDecoratorsToElementDefinition(e, extra, st.metadata)
			if len(accessorExtra) > 0 {
				e.ensureDec().Extra = accessorExtra
			}
			cx.defineMethodProperty(home(e), e)
		}
	}
	for _, static := range [2]bool{true, false} {
		for i, e := range st.elements {
			cx.PollAt(int64(i))
			if e.static == static && e.kind == bytecode.ElemField {
				var fieldExtra []*heap.Object
				cx.applyDecoratorsToElementDefinition(e, &fieldExtra, st.metadata)
				if len(fieldExtra) > 0 {
					e.ensureDec().Extra = fieldExtra
				}
			}
		}
	}

	// The instance elements run in the order of InitializeInstanceElements: the private
	// methods, the initializers of the methods and then the fields.
	var fields []heap.ClassElement
	for i, init := range instanceMethodInitializers {
		cx.PollAt(int64(i))
		fields = append(fields, heap.ClassElement{
			Kind: elemInitializer,
			Val:  init,
		})
	}
	for i, e := range st.elements {
		cx.PollAt(int64(i))
		if !e.static {
			fields = e.appendElements(cx, fields)
		}
	}
	if fields != nil {
		heap.ObjectOwnFunction(f).SetFields(&fields)
	}

	// Step 33: InitializePrivateMethods(F, staticPrivateMethods) runs on the original
	// constructor F before class decorators can inspect or replace it.
	var staticPrivate []heap.ClassElement
	for i, e := range st.elements {
		cx.PollAt(int64(i))
		if e.static {
			staticPrivate = e.appendPrivateElements(cx, staticPrivate)
		}
	}
	fVal := heap.RawObjectValue(f)
	for i := range staticPrivate {
		cx.PollAt(int64(i))
		cx.defineClassElement(fVal, &staticPrivate[i])
	}

	newF := cx.applyDecoratorsToClassDefinition(st, fVal)
	cx.DefinePropertyOrThrow(heap.ValueRawObject(newF), heap.NamedKey(cx.WellKnownSymbol(heap.SymbolMetadata)), heap.DataDesc(heap.RawObjectValue(st.metadata), heap.FlagsHidden))
	return newF
}

// appendPrivateElements appends the private methods and accessors that the element e adds to
// elems, combining private getter/setter halves at the first position.
func (e *elementDef) appendPrivateElements(cx *ExecutionContext, elems []heap.ClassElement) []heap.ClassElement {
	if e.key.IsUndefined() || heap.ObjectClass(heap.ValueRawObject(e.key)) != heap.ClassPrivateName {
		return elems
	}
	switch e.kind {
	case bytecode.ElemMethod:
		elems = append(elems, heap.ClassElement{
			Kind: bytecode.ElemMethod,
			Key:  e.key,
			Val:  e.value,
		})
	case bytecode.ElemGetter:
		elems = cx.appendPrivateAccessor(elems, e.key, e.value, nil)
	case bytecode.ElemSetter:
		elems = cx.appendPrivateAccessor(elems, e.key, nil, e.value)
	case bytecode.ElemAccessor:
		elems = cx.appendPrivateAccessor(elems, e.key, e.getter, e.setter)
	}
	return elems
}

// appendElements appends the elements that the element e adds to an object to elems: the
// private methods and accessors and the fields, including the backing storage of an auto-accessor.
func (e *elementDef) appendElements(cx *ExecutionContext, elems []heap.ClassElement) []heap.ClassElement {
	elems = e.appendPrivateElements(cx, elems)
	switch e.kind {
	case bytecode.ElemAccessor:
		elems = append(elems, heap.ClassElement{
			Kind: bytecode.ElemField,
			Key:  heap.RawObjectValue(e.storage),
			Val:  e.value,
			Dec:  e.dec,
		})
	case bytecode.ElemField:
		elems = append(elems, heap.ClassElement{
			Kind: bytecode.ElemField,
			Key:  e.key,
			Val:  e.value,
			Dec:  e.dec,
		})
	}
	return elems
}

// defineMethodProperty implements DefineMethodProperty for the method, getter, setter or
// auto-accessor e of the class with the home object home.
func (cx *ExecutionContext) defineMethodProperty(home *heap.Object, e *elementDef) {
	if !e.key.IsUndefined() && heap.ObjectClass(heap.ValueRawObject(e.key)) == heap.ClassPrivateName {
		return
	}
	var d heap.PropDesc
	d.SetEnumerable(false)
	d.SetConfigurable(true)
	switch e.kind {
	case bytecode.ElemMethod:
		d = heap.DataDesc(heap.RawObjectValue(e.value), heap.FlagsHidden)
	case bytecode.ElemGetter:
		d.SetGetter(e.value)
	case bytecode.ElemSetter:
		d.SetSetter(e.value)
	case bytecode.ElemAccessor:
		d.SetGetter(e.getter)
		d.SetSetter(e.setter)
	}
	cx.DefinePropertyOrThrow(home, cx.ToPropertyKey(e.key), d)
}

// applyDecoratorsToElementDefinition implements ApplyDecoratorsToElementDefinition.
// The decorators of a field or an auto-accessor add their initializers to e.dec.
func (cx *ExecutionContext) applyDecoratorsToElementDefinition(e *elementDef, extra *[]*heap.Object, metadata *heap.Object) {
	// The decorator closest to the element applies first.
	for _, d := range slices.Backward(e.decorators) {
		state := &decorationState{
			initializers: extra,
		}
		ctx := cx.createDecoratorContextObject(e.kind, e.key, state, metadata, e.static, false)
		value := heap.Undefined
		switch e.kind {
		case bytecode.ElemMethod, bytecode.ElemGetter, bytecode.ElemSetter:
			value = heap.RawObjectValue(e.value)
		case bytecode.ElemAccessor:
			o := cx.NewOrdinaryObject()
			cx.CreateDataPropertyOrThrow(o, heap.NamedKey(cx.Key(heap.KeyGet)), heap.RawObjectValue(e.getter))
			cx.CreateDataPropertyOrThrow(o, heap.NamedKey(cx.Key(heap.KeySet)), heap.RawObjectValue(e.setter))
			value = heap.RawObjectValue(o)
		}
		nv := func() heap.Value {
			defer func() {
				state.finished = true
				state.initializers = nil
			}()
			return cx.CallValue(d.decorator, d.receiver, value, ctx)
		}()
		switch e.kind {
		case bytecode.ElemField:
			if nv.IsCallable() {
				dec := e.ensureDec()
				dec.Initializers = append(dec.Initializers, heap.ValueRawObject(nv))
			} else if !nv.IsUndefined() {
				cx.ThrowTypeError("a field decorator must return a function or undefined")
			}
		case bytecode.ElemAccessor:
			if nv.IsObject() {
				if g := cx.decoratorResultFunction(nv, cx.Key(heap.KeyGet)); g != nil {
					e.getter = g
				}
				if s := cx.decoratorResultFunction(nv, cx.Key(heap.KeySet)); s != nil {
					e.setter = s
				}
				if init := cx.decoratorResultFunction(nv, cx.Intern("init")); init != nil {
					dec := e.ensureDec()
					dec.Initializers = append(dec.Initializers, init)
				}
			} else if !nv.IsUndefined() {
				cx.ThrowTypeError("an accessor decorator must return an object or undefined")
			}
		default:
			if nv.IsCallable() {
				e.value = heap.ValueRawObject(nv)
			} else if !nv.IsUndefined() {
				cx.ThrowTypeError("a method decorator must return a function or undefined")
			}
		}
	}
	if e.dec != nil {
		slices.Reverse(e.dec.Initializers)
	}
	e.decorators = nil
}

// decoratorResultFunction returns the property key of the object that an accessor decorator
// returned when it is a function, or nil when it is undefined.
func (cx *ExecutionContext) decoratorResultFunction(o heap.Value, key *heap.Object) *heap.Object {
	v := cx.Get(heap.ValueRawObject(o), heap.NamedKey(key))
	if v.IsCallable() {
		return heap.ValueRawObject(v)
	}
	if !v.IsUndefined() {
		cx.ThrowTypeError("the " + wtf8.DisplayUTF8(heap.ObjectRawString(key)) + " property that an accessor decorator returned must be a function or undefined")
	}
	return nil
}

// applyDecoratorsToClassDefinition implements ApplyDecoratorsToClassDefinition.
func (cx *ExecutionContext) applyDecoratorsToClassDefinition(st *classDecoration, classDef heap.Value) heap.Value {
	if len(st.classDecorators) == 0 {
		return classDef
	}
	name := st.name.contextValue(cx)
	for _, d := range slices.Backward(st.classDecorators) {
		state := &decorationState{
			initializers: &st.classInitializers,
		}
		ctx := cx.createDecoratorContextObject(0, name, state, st.metadata, false, true)
		nd := func() heap.Value {
			defer func() {
				state.finished = true
				state.initializers = nil
			}()
			return cx.CallValue(d.decorator, d.receiver, classDef, ctx)
		}()
		if nd.IsCallable() {
			classDef = nd
		} else if !nd.IsUndefined() {
			cx.ThrowTypeError("a class decorator must return a function or undefined")
		}
	}
	st.classDecorators = nil
	return classDef
}

// finishClass performs the last steps of ClassDefinitionEvaluation for the class f: running the
// initializers of the static methods, the static fields and blocks, and the initializers of the
// class.
func (cx *ExecutionContext) finishClass(st *classDecoration, f heap.Value) {
	for i, init := range st.staticMethodInitializers {
		cx.PollAt(int64(i))
		cx.Call(init, f)
	}
	for i, e := range st.elements {
		cx.PollAt(int64(i))
		if !e.static {
			continue
		}
		switch e.kind {
		case bytecode.ElemField, bytecode.ElemAccessor:
			for j, c := range e.appendElements(cx, nil) {
				cx.PollAt(int64(j))
				if c.Kind == bytecode.ElemField {
					cx.defineClassElement(f, &c)
				}
			}
		case bytecode.ElemStaticBlock:
			cx.Call(e.value, f)
		}
	}
	for i, init := range st.classInitializers {
		cx.PollAt(int64(i))
		cx.Call(init, f)
	}
}

// createDecoratorContextObject implements CreateDecoratorContextObject. kind is a bytecode
// Elem kind, which isClass overrides.
func (cx *ExecutionContext) createDecoratorContextObject(kind int, name heap.Value, state *decorationState, metadata *heap.Object, static, isClass bool) heap.Value {
	ctx := cx.NewOrdinaryObject()
	var kindStr wtf8.String
	switch {
	case isClass:
		kindStr = "class"
	case kind == bytecode.ElemMethod:
		kindStr = "method"
	case kind == bytecode.ElemGetter:
		kindStr = "getter"
	case kind == bytecode.ElemSetter:
		kindStr = "setter"
	case kind == bytecode.ElemAccessor:
		kindStr = "accessor"
	default:
		kindStr = "field"
	}
	def := func(key wtf8.String, v heap.Value) {
		cx.CreateDataPropertyOrThrow(ctx, heap.NamedKey(cx.Intern(key)), v)
	}
	def("kind", cx.NewString(kindStr))
	if !isClass {
		private := !name.IsUndefined() && heap.ObjectClass(heap.ValueRawObject(name)) == heap.ClassPrivateName
		if private {
			def("name", cx.NewString(cx.funcNameOfKey(name)))
		} else {
			def("name", name)
		}
		def("static", heap.Bool(static))
		def("private", heap.Bool(private))
		def("access", cx.createDecoratorAccessObject(kind, name))
	} else {
		def("name", name)
	}
	def("addInitializer", heap.RawObjectValue(cx.NewNativeWithState("addInitializer", 1, nativeAddInitializerFunction, state)))
	def("metadata", heap.RawObjectValue(metadata))
	return heap.RawObjectValue(ctx)
}

// addInitializerFunction is the code of the addInitializer functions. Their state is a
// *decorationState.
func addInitializerFunction(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	st := cx.ActiveNativeState().(*decorationState)
	if st.finished {
		cx.ThrowTypeError("addInitializer cannot be called after the decorator returned")
	}
	init := argAt(args, 0)
	if !init.IsCallable() {
		cx.ThrowTypeError("an initializer must be a function")
	}
	if int64(len(*st.initializers)) >= heap.MaxValueSliceLen() {
		cx.ThrowRangeError("too many initializers")
	}
	*st.initializers = append(*st.initializers, heap.ValueRawObject(init))
	return heap.Undefined
}

// createDecoratorAccessObject implements CreateDecoratorAccessObject.
func (cx *ExecutionContext) createDecoratorAccessObject(kind int, name heap.Value) heap.Value {
	access := cx.NewOrdinaryObject()
	st := &decoratorAccess{
		name: name,
	}
	has := cx.NewNativeWithState("has", 1, nativeDecoratorAccessHas, st)
	cx.CreateDataPropertyOrThrow(access, heap.NamedKey(cx.Intern("has")), heap.RawObjectValue(has))
	if kind != bytecode.ElemSetter {
		getter := cx.NewNativeWithState("", 1, nativeDecoratorAccessGetter, st)
		cx.CreateDataPropertyOrThrow(access, heap.NamedKey(cx.Key(heap.KeyGet)), heap.RawObjectValue(getter))
	}
	if kind == bytecode.ElemField || kind == bytecode.ElemAccessor || kind == bytecode.ElemSetter {
		setter := cx.NewNativeWithState("", 2, nativeDecoratorAccessSetter, st)
		cx.CreateDataPropertyOrThrow(access, heap.NamedKey(cx.Key(heap.KeySet)), heap.RawObjectValue(setter))
	}
	return heap.RawObjectValue(access)
}

// decoratorAccess is the state of the functions of a decorator access object.
type decoratorAccess struct {
	// name is the property key or the private name of the decorated element.
	name heap.Value
}

// private reports whether the name is a private name.
func (a *decoratorAccess) private() bool {
	return !a.name.IsUndefined() && heap.ObjectClass(heap.ValueRawObject(a.name)) == heap.ClassPrivateName
}

// checkDecoratorAccessObject throws when o, which a decorator access function was called for, is
// not an object.
func (cx *ExecutionContext) checkDecoratorAccessObject(o heap.Value) {
	if !o.IsObject() {
		cx.ThrowTypeError("the object of a decorator access must be an object")
	}
}

// decoratorAccessGetter is the code of the get functions of decorator access objects. Their state
// is a *decoratorAccess.
func decoratorAccessGetter(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	a := cx.ActiveNativeState().(*decoratorAccess)
	o := argAt(args, 0)
	cx.checkDecoratorAccessObject(o)
	if a.private() {
		return cx.privateGet(o, heap.ValueRawObject(a.name))
	}
	return cx.Get(heap.ValueRawObject(o), cx.ToPropertyKey(a.name))
}

// decoratorAccessSetter is the code of the set functions of decorator access objects. Their state
// is a *decoratorAccess.
func decoratorAccessSetter(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	a := cx.ActiveNativeState().(*decoratorAccess)
	o := argAt(args, 0)
	cx.checkDecoratorAccessObject(o)
	if a.private() {
		cx.privateSet(o, heap.ValueRawObject(a.name), argAt(args, 1))
	} else {
		cx.Set(heap.ValueRawObject(o), cx.ToPropertyKey(a.name), argAt(args, 1))
	}
	return heap.Undefined
}

// decoratorAccessHas is the code of the has functions of decorator access objects. Their state is
// a *decoratorAccess.
func decoratorAccessHas(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	a := cx.ActiveNativeState().(*decoratorAccess)
	o := argAt(args, 0)
	cx.checkDecoratorAccessObject(o)
	if a.private() {
		_, ok := heap.ObjectShape(cx.privateStorage(heap.ValueRawObject(o))).Lookup(heap.ValueRawObject(a.name))
		return heap.Bool(ok)
	}
	return heap.Bool(cx.HasProperty(heap.ValueRawObject(o), cx.ToPropertyKey(a.name)))
}
