// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Native identifies a registered native function. The zero value identifies none.
type Native struct {
	index uint16

	// fastIndex is the index of what callers use instead of calling the function, or 0.
	fastIndex uint8
}

// NewNative returns a Native with the given table index and fast-path index.
func NewNative(index uint16, fastIndex uint8) Native {
	return Native{
		index:     index,
		fastIndex: fastIndex,
	}
}

// Index returns the native function table index.
func (n Native) Index() uint16 {
	return n.index
}

// FastIndex returns the fast-path table index, or 0.
func (n Native) FastIndex() uint8 {
	return n.fastIndex
}

// HasFast reports whether there is something that callers use instead of calling the function.
func (n Native) HasFast() bool {
	// Widening the index as nativeFastOf does lets the compiler share its register.
	return uint(n.fastIndex) != 0
}

// nativeInfo is the description of a native function.
type nativeInfo struct {
	native Native

	// name and length are the initial values of the properties name and length.
	name   wtf8.String
	length int32

	// extremum says that the function is Math.min or Math.max, which the interpreter computes
	// for two numbers.
	extremum Extremum

	// frameless says that calls of the function show no frame, as agent.SetFrameless describes.
	frameless bool

	// prototype is the intrinsic of realm that the property prototype of the function holds,
	// when fixedPrototype is set. The property can then be neither changed nor deleted.
	prototype      Intrinsic
	fixedPrototype bool

	// realm is the [[Realm]] of the function, or nil for a proxy.
	realm *RealmPart
}

func (i *nativeInfo) Native() Native          { return i.native }
func (i *nativeInfo) Extremum() Extremum      { return i.extremum }
func (i *nativeInfo) Prototype() Intrinsic    { return i.prototype }
func (i *nativeInfo) HasFixedPrototype() bool { return i.fixedPrototype }
func (i *nativeInfo) Realm() *RealmPart       { return i.realm }

// SetProxyNative registers the native function for callable proxies.
func SetProxyNative(n Native) {
	proxyInfo.native = n
}

// SetNative changes the implementation of a non-proxy native function.
func (f *Function) SetNative(n Native) {
	f.changeableInfo().native = n
}

// SetExtremum marks f as Math.min or Math.max.
func (f *Function) SetExtremum(e Extremum) {
	f.changeableInfo().extremum = e
}

// SetFrameless marks f as a native function that omits its call frame.
func (f *Function) SetFrameless() {
	f.changeableInfo().frameless = true
}

// SetFixedPrototype identifies the immutable prototype property of f.
func (f *Function) SetFixedPrototype(id Intrinsic) {
	i := f.changeableInfo()
	i.prototype = id
	i.fixedPrototype = true
}

// nativeObject keeps a native function and its metadata in one allocation.
type nativeObject struct {
	PropertyObject
	state Function
	info  nativeInfo
}

// RealmNewNativeWithState returns a native function of r with the given internal state.
func RealmNewNativeWithState(r *RealmPart, name wtf8.String, length int, f Native, state any) *Object {
	return r.newNativeWithShape(r.shapes.function, name, length, f, state)
}

// RealmNewNativeWithProtoAndState returns a native function of r with the given prototype and internal state.
func RealmNewNativeWithProtoAndState(r *RealmPart, proto *Object, name wtf8.String, length int, f Native, state any) *Object {
	return r.newNativeWithShape(RealmFunctionShapeFor(r, proto), name, length, f, state)
}

func (r *RealmPart) newNativeWithShape(shape *Shape, name wtf8.String, length int, f Native, state any) *Object {
	n := &nativeObject{
		info: nativeInfo{
			native: f,
			name:   name,
			length: int32(length),
			realm:  r,
		},
	}
	n.state.info = &n.info
	return n.initFunction(shape, &n.state, state)
}

// newNativeFunctionWithShape returns a native function object of r with shape s.
func (r *RealmPart) newNativeFunctionWithShape(s *Shape, f Native) *Object {
	return newFunctionObject(s, &Function{
		info: &nativeInfo{
			native: f,
			realm:  r,
		},
	})
}

// proxyInfo describes every callable proxy.
var proxyInfo nativeInfo

// Extremum identifies Math.min or Math.max for agent.SetExtremum.
type Extremum uint8
