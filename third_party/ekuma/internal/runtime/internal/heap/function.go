// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Function is the state of a callable object.
type Function struct {
	// code is the compiled code of a function written in JavaScript.
	code *FuncProto

	// upvals are the variables of enclosing functions that code refers to.
	upvals []*Upvalue

	// info describes a native function. It is nil for any other function.
	info *nativeInfo

	bound *boundFunc

	// home is the object that super property accesses in a method start from.
	home *Object

	// fields are the elements that a class constructor adds to every instance, or nil when
	// there are none.
	fields *[]ClassElement

	// shared marks the initial state shared by closures of the same function.
	shared bool

	// materialized is set once the initial properties, such as length and name, exist as slots.
	materialized bool

	// constructor says whether the function can be called with new.
	constructor bool

	// derived marks the constructor of a class with an extends clause.
	derived bool

	// classConstructor marks a function that throws when called without new.
	classConstructor bool

	// scopes points to the dynamic scopes that were open where the function was created,
	// innermost last, or is nil when none were.
	scopes *[]*Object
}

func (f *Function) Code() *FuncProto         { return f.code }
func (f *Function) Upvals() []*Upvalue       { return f.upvals }
func (f *Function) Info() *nativeInfo        { return f.info }
func (f *Function) Bound() *boundFunc        { return f.bound }
func (f *Function) Home() *Object            { return f.home }
func (f *Function) HasFields() bool          { return f.fields != nil }
func (f *Function) IsMaterialized() bool     { return f.materialized }
func (f *Function) IsConstructor() bool      { return f.constructor }
func (f *Function) IsDerived() bool          { return f.derived }
func (f *Function) IsClassConstructor() bool { return f.classConstructor }

// Fields returns the class elements added to every instance of f, or nil.
func (f *Function) Fields() []ClassElement {
	if f.fields == nil {
		return nil
	}
	return *f.fields
}

func (f *Function) SetHome(home *Object)             { f.home = home }
func (f *Function) SetConstructor(v bool)            { f.constructor = v }
func (f *Function) SetScopes(scopes *[]*Object)      { f.scopes = scopes }
func (f *Function) SetFields(fields *[]ClassElement) { f.fields = fields }

// AddField appends e to the class elements of f.
func (f *Function) AddField(e ClassElement) {
	if f.fields == nil {
		f.fields = &[]ClassElement{e}
		return
	}
	*f.fields = append(*f.fields, e)
}

// NewProxyFunction returns the function state of a callable proxy.
func NewProxyFunction(constructor bool) *Function {
	return &Function{
		info:         &proxyInfo,
		materialized: true,
		constructor:  constructor,
	}
}

// changeableInfo returns the description of the native function f, which must not be a proxy, for
// changing it.
func (f *Function) changeableInfo() *nativeInfo {
	if f.info == &proxyInfo {
		panic("storage: change of the description of a proxy")
	}
	return f.info
}

// NativeName returns the initial value of the property name of the native function f.
func (f *Function) NativeName() wtf8.String {
	if f.info == nil {
		return ""
	}
	return f.info.name
}

// Frameless reports whether f, which may be nil, is a native function whose calls show no frame.
func (f *Function) Frameless() bool {
	return f != nil && f.info != nil && f.info.frameless
}

// CapturedScopes returns the dynamic scopes that were open where f was created, innermost last.
func (f *Function) CapturedScopes() []*Object {
	if f.scopes == nil {
		return nil
	}
	return *f.scopes
}

type boundFunc struct {
	target *Object
	this   Value
	args   []Value
}

func (b *boundFunc) Target() *Object { return b.target }
func (b *boundFunc) This() Value     { return b.this }
func (b *boundFunc) Args() []Value   { return b.args }

// Upvalue is a variable of an enclosing function. p points to the variable: into the registers
// of that function while it is running, and to val afterwards.
type Upvalue struct {
	p *Value

	// index is the stack index or, for a generator, the register that p points to while the upvalue is open.
	index int
	val   Value
}

// NewOpenUpvalue returns an open upvalue pointing at p at the given stack or register index.
func NewOpenUpvalue(p *Value, index int) *Upvalue {
	return &Upvalue{
		p:     p,
		index: index,
	}
}

// NewClosedUpvalue returns a closed upvalue initialized with v.
func NewClosedUpvalue(v Value) *Upvalue {
	u := &Upvalue{val: v}
	u.p = &u.val
	return u
}

func (u *Upvalue) Ref() *Value       { return u.p }
func (u *Upvalue) Get() Value        { return *u.p }
func (u *Upvalue) Set(v Value)       { *u.p = v }
func (u *Upvalue) Index() int        { return u.index }
func (u *Upvalue) Relocate(p *Value) { u.p = p }

// Close copies the referenced value into u and repoints u at its own storage.
func (u *Upvalue) Close() {
	u.val = *u.p
	u.p = &u.val
}

// InitClosed initializes u in place as a closed upvalue holding v.
func (u *Upvalue) InitClosed(v Value) {
	u.val = v
	u.p = &u.val
}
