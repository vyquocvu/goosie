package goja

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/hajimehoshi/ekuma"
)

// Flag represents a tri-state property descriptor attribute.
type Flag int

const (
	FLAG_NOT_SET Flag = iota
	FLAG_FALSE
	FLAG_TRUE
)

func (f Flag) Bool() bool {
	return f == FLAG_TRUE
}

func ToFlag(b bool) Flag {
	if b {
		return FLAG_TRUE
	}
	return FLAG_FALSE
}

// Value represents any JavaScript value.
type Value interface {
	ToInteger() int64
	ToString() Value
	String() string
	ToFloat() float64
	ToNumber() Value
	ToBoolean() bool
	ToObject(*Runtime) *Object
	SameAs(Value) bool
	Equals(Value) bool
	StrictEquals(Value) bool
	Export() interface{}
	ExportType() reflect.Type
}

// String represents a JavaScript string value with UTF-16 code unit access.
type String interface {
	Value
	Length() int
	CharAt(idx int) uint16
}

// PropertyDescriptor describes a JS property.
type PropertyDescriptor struct {
	Value Value

	Writable, Configurable, Enumerable Flag

	Getter, Setter Value
}

func (p *PropertyDescriptor) Empty() bool {
	var empty PropertyDescriptor
	return *p == empty
}

func (p *PropertyDescriptor) IsAccessor() bool {
	return p.Setter != nil || p.Getter != nil
}

// FunctionCall holds the receiver and arguments passed to a Go function from JS.
type FunctionCall struct {
	This      Value
	Arguments []Value
}

func (f FunctionCall) Argument(idx int) Value {
	if idx < len(f.Arguments) {
		return f.Arguments[idx]
	}
	return _undefined
}

// ConstructorCall holds the receiver, arguments, and new.target for a JS constructor call.
type ConstructorCall struct {
	This      *Object
	Arguments []Value
	NewTarget *Object
}

func (f ConstructorCall) Argument(idx int) Value {
	if idx < len(f.Arguments) {
		return f.Arguments[idx]
	}
	return _undefined
}

// Callable is a callable JS function.
type Callable func(this Value, args ...Value) (Value, error)

// Constructor is a constructable JS function.
type Constructor func(newTarget *Object, args ...Value) (*Object, error)

// AssertFunction checks whether v is a JS function and returns a Callable.
func AssertFunction(v Value) (Callable, bool) {
	obj, ok := v.(*Object)
	if !ok || obj == nil || obj.runtime == nil {
		return nil, false
	}
	if obj.ev.Type() != ekuma.TypeFunction {
		return nil, false
	}
	return func(this Value, args ...Value) (Value, error) {
		return obj.runtime.callObject(obj, this, args)
	}, true
}

// AssertConstructor checks whether v is constructable and returns a Constructor.
func AssertConstructor(v Value) (Constructor, bool) {
	obj, ok := v.(*Object)
	if !ok || obj == nil || obj.runtime == nil {
		return nil, false
	}
	if !obj.runtime.isConstructor(obj.ev) {
		return nil, false
	}
	return func(newTarget *Object, args ...Value) (*Object, error) {
		return obj.runtime.constructObject(obj, newTarget, args)
	}, true
}

// Singletons
type valueUndefined struct{}
type valueNull struct{}

var (
	_undefined   = valueUndefined{}
	_null        = valueNull{}
	_nan         = valueFloat(math.NaN())
	_positiveInf = valueFloat(math.Inf(1))
	_negativeInf = valueFloat(math.Inf(-1))
)

func Undefined() Value   { return _undefined }
func Null() Value        { return _null }
func NaN() Value         { return _nan }
func PositiveInf() Value { return _positiveInf }
func NegativeInf() Value { return _negativeInf }

func IsUndefined(v Value) bool {
	if v == nil {
		return true
	}
	_, ok := v.(valueUndefined)
	return ok
}

func IsNull(v Value) bool {
	if v == nil {
		return false
	}
	_, ok := v.(valueNull)
	return ok
}

func IsNaN(v Value) bool {
	if v == nil {
		return false
	}
	return math.IsNaN(v.ToFloat())
}

func IsInfinity(v Value) bool {
	if v == nil {
		return false
	}
	return math.IsInf(v.ToFloat(), 0)
}

// --- valueUndefined ---
func (valueUndefined) ToInteger() int64 { return 0 }
func (valueUndefined) ToString() Value  { return valueString("undefined") }
func (valueUndefined) String() string   { return "undefined" }
func (valueUndefined) ToFloat() float64 { return math.NaN() }
func (valueUndefined) ToNumber() Value  { return _nan }
func (valueUndefined) ToBoolean() bool  { return false }
func (valueUndefined) ToObject(r *Runtime) *Object {
	panic(r.NewTypeError("Cannot convert undefined to object"))
}
func (valueUndefined) SameAs(o Value) bool       { return IsUndefined(o) }
func (valueUndefined) Equals(o Value) bool       { return IsUndefined(o) || IsNull(o) }
func (valueUndefined) StrictEquals(o Value) bool { return IsUndefined(o) }
func (valueUndefined) Export() interface{}       { return nil }
func (valueUndefined) ExportType() reflect.Type  { return nil }

// --- valueNull ---
func (valueNull) ToInteger() int64            { return 0 }
func (valueNull) ToString() Value             { return valueString("null") }
func (valueNull) String() string              { return "null" }
func (valueNull) ToFloat() float64            { return 0 }
func (valueNull) ToNumber() Value             { return valueInt(0) }
func (valueNull) ToBoolean() bool             { return false }
func (valueNull) ToObject(r *Runtime) *Object { panic(r.NewTypeError("Cannot convert null to object")) }
func (valueNull) SameAs(o Value) bool         { return IsNull(o) }
func (valueNull) Equals(o Value) bool         { return IsNull(o) || IsUndefined(o) }
func (valueNull) StrictEquals(o Value) bool   { return IsNull(o) }
func (valueNull) Export() interface{}         { return nil }
func (valueNull) ExportType() reflect.Type    { return nil }

// --- valueBool ---
type valueBool bool

var boolType = reflect.TypeOf(false)

func (b valueBool) ToInteger() int64 {
	if b {
		return 1
	}
	return 0
}
func (b valueBool) ToString() Value {
	if b {
		return valueString("true")
	}
	return valueString("false")
}
func (b valueBool) String() string {
	if b {
		return "true"
	}
	return "false"
}
func (b valueBool) ToFloat() float64 {
	if b {
		return 1
	}
	return 0
}
func (b valueBool) ToNumber() Value {
	if b {
		return valueInt(1)
	}
	return valueInt(0)
}
func (b valueBool) ToBoolean() bool { return bool(b) }
func (b valueBool) ToObject(r *Runtime) *Object {
	return r.toObjectFromEkuma(r.vm.ValueOf(bool(b)))
}
func (b valueBool) SameAs(o Value) bool {
	if ob, ok := o.(valueBool); ok {
		return b == ob
	}
	return false
}
func (b valueBool) Equals(o Value) bool {
	if ob, ok := o.(valueBool); ok {
		return b == ob
	}
	if IsNull(o) || IsUndefined(o) {
		return false
	}
	return b.ToFloat() == o.ToFloat()
}
func (b valueBool) StrictEquals(o Value) bool { return b.SameAs(o) }
func (b valueBool) Export() interface{}       { return bool(b) }
func (b valueBool) ExportType() reflect.Type  { return boolType }

// --- valueInt ---
type valueInt int64

var int64Type = reflect.TypeOf(int64(0))

func (i valueInt) ToInteger() int64            { return int64(i) }
func (i valueInt) ToString() Value             { return valueString(strconv.FormatInt(int64(i), 10)) }
func (i valueInt) String() string              { return strconv.FormatInt(int64(i), 10) }
func (i valueInt) ToFloat() float64            { return float64(i) }
func (i valueInt) ToNumber() Value             { return i }
func (i valueInt) ToBoolean() bool             { return i != 0 }
func (i valueInt) ToObject(r *Runtime) *Object { return r.toObjectFromEkuma(r.vm.ValueOf(int64(i))) }
func (i valueInt) SameAs(o Value) bool {
	switch ov := o.(type) {
	case valueInt:
		return i == ov
	case valueFloat:
		return float64(i) == float64(ov)
	}
	return false
}
func (i valueInt) Equals(o Value) bool {
	if IsNull(o) || IsUndefined(o) {
		return false
	}
	return float64(i) == o.ToFloat()
}
func (i valueInt) StrictEquals(o Value) bool { return i.SameAs(o) }
func (i valueInt) Export() interface{}       { return int64(i) }
func (i valueInt) ExportType() reflect.Type  { return int64Type }

// --- valueFloat ---
type valueFloat float64

var float64Type = reflect.TypeOf(float64(0))

func (f valueFloat) ToInteger() int64 {
	v := float64(f)
	if math.IsNaN(v) || v == 0 {
		return 0
	}
	if math.IsInf(v, 1) {
		return math.MaxInt64
	}
	if math.IsInf(v, -1) {
		return math.MinInt64
	}
	return int64(v)
}
func (f valueFloat) ToString() Value { return valueString(f.String()) }
func (f valueFloat) String() string {
	v := float64(f)
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 1) {
		return "Infinity"
	}
	if math.IsInf(v, -1) {
		return "-Infinity"
	}
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}
func (f valueFloat) ToFloat() float64 { return float64(f) }
func (f valueFloat) ToNumber() Value  { return f }
func (f valueFloat) ToBoolean() bool  { return f != 0 && !math.IsNaN(float64(f)) }
func (f valueFloat) ToObject(r *Runtime) *Object {
	return r.toObjectFromEkuma(r.vm.ValueOf(float64(f)))
}
func (f valueFloat) SameAs(o Value) bool {
	switch ov := o.(type) {
	case valueFloat:
		if math.IsNaN(float64(f)) && math.IsNaN(float64(ov)) {
			return true
		}
		return f == ov
	case valueInt:
		return float64(f) == float64(ov)
	}
	return false
}
func (f valueFloat) Equals(o Value) bool {
	if IsNull(o) || IsUndefined(o) {
		return false
	}
	return float64(f) == o.ToFloat()
}
func (f valueFloat) StrictEquals(o Value) bool {
	switch ov := o.(type) {
	case valueFloat:
		return float64(f) == float64(ov)
	case valueInt:
		return float64(f) == float64(ov)
	}
	return false
}
func (f valueFloat) Export() interface{}      { return float64(f) }
func (f valueFloat) ExportType() reflect.Type { return float64Type }

// --- valueString & valueUTF16String ---
type valueString string

var stringType = reflect.TypeOf("")

func (s valueString) Length() int {
	return len(utf16.Encode([]rune(string(s))))
}
func (s valueString) CharAt(idx int) uint16 {
	u := utf16.Encode([]rune(string(s)))
	if idx < 0 || idx >= len(u) {
		return 0
	}
	return u[idx]
}
func (s valueString) ToInteger() int64 { return valueFloat(s.ToFloat()).ToInteger() }
func (s valueString) ToString() Value  { return s }
func (s valueString) String() string   { return string(s) }
func (s valueString) ToFloat() float64 {
	trimmed := strings.TrimSpace(string(s))
	if trimmed == "" {
		return 0
	}
	if trimmed == "Infinity" || trimmed == "+Infinity" {
		return math.Inf(1)
	}
	if trimmed == "-Infinity" {
		return math.Inf(-1)
	}
	if strings.HasPrefix(trimmed, "0x") || strings.HasPrefix(trimmed, "0X") {
		if n, err := strconv.ParseInt(trimmed[2:], 16, 64); err == nil {
			return float64(n)
		}
	}
	f, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return math.NaN()
	}
	return f
}
func (s valueString) ToNumber() Value { return valueFloat(s.ToFloat()) }
func (s valueString) ToBoolean() bool { return len(s) > 0 }
func (s valueString) ToObject(r *Runtime) *Object {
	return r.toObjectFromEkuma(r.vm.ValueOf(string(s)))
}
func (s valueString) SameAs(o Value) bool {
	if os, ok := o.(String); ok {
		return s.String() == os.String()
	}
	return false
}
func (s valueString) Equals(o Value) bool {
	if os, ok := o.(String); ok {
		return s.String() == os.String()
	}
	if IsNull(o) || IsUndefined(o) {
		return false
	}
	return s.ToFloat() == o.ToFloat()
}
func (s valueString) StrictEquals(o Value) bool { return s.SameAs(o) }
func (s valueString) Export() interface{}       { return string(s) }
func (s valueString) ExportType() reflect.Type  { return stringType }

type valueUTF16String struct {
	units []uint16
}

// StringFromUTF16 creates a JS String value preserving raw UTF-16 code units (including lone surrogates).
func StringFromUTF16(units []uint16) String {
	cp := make([]uint16, len(units))
	copy(cp, units)
	return valueUTF16String{units: cp}
}

func (s valueUTF16String) Length() int { return len(s.units) }
func (s valueUTF16String) CharAt(idx int) uint16 {
	if idx < 0 || idx >= len(s.units) {
		return 0
	}
	return s.units[idx]
}
func (s valueUTF16String) String() string              { return string(utf16.Decode(s.units)) }
func (s valueUTF16String) ToString() Value             { return s }
func (s valueUTF16String) ToInteger() int64            { return valueString(s.String()).ToInteger() }
func (s valueUTF16String) ToFloat() float64            { return valueString(s.String()).ToFloat() }
func (s valueUTF16String) ToNumber() Value             { return valueFloat(s.ToFloat()) }
func (s valueUTF16String) ToBoolean() bool             { return len(s.units) > 0 }
func (s valueUTF16String) ToObject(r *Runtime) *Object { return r.toObjectFromEkuma(r.toEkuma(s)) }
func (s valueUTF16String) SameAs(o Value) bool {
	if ou, ok := o.(valueUTF16String); ok {
		if len(s.units) != len(ou.units) {
			return false
		}
		for i := range s.units {
			if s.units[i] != ou.units[i] {
				return false
			}
		}
		return true
	}
	if os, ok := o.(String); ok {
		return s.String() == os.String()
	}
	return false
}
func (s valueUTF16String) Equals(o Value) bool       { return valueString(s.String()).Equals(o) }
func (s valueUTF16String) StrictEquals(o Value) bool { return s.SameAs(o) }
func (s valueUTF16String) Export() interface{}       { return s.String() }
func (s valueUTF16String) ExportType() reflect.Type  { return stringType }

// --- Symbol ---
type Symbol struct {
	desc     string
	wellName string // non-empty for well-known symbols like "iterator", "toStringTag", "hasInstance"
	runtime  *Runtime
	ev       ekuma.Value
}

var (
	SymIterator           = &Symbol{desc: "Symbol.iterator", wellName: "iterator"}
	SymAsyncIterator      = &Symbol{desc: "Symbol.asyncIterator", wellName: "asyncIterator"}
	SymToStringTag        = &Symbol{desc: "Symbol.toStringTag", wellName: "toStringTag"}
	SymHasInstance        = &Symbol{desc: "Symbol.hasInstance", wellName: "hasInstance"}
	SymToPrimitive        = &Symbol{desc: "Symbol.toPrimitive", wellName: "toPrimitive"}
	SymSpecies            = &Symbol{desc: "Symbol.species", wellName: "species"}
	SymIsConcatSpreadable = &Symbol{desc: "Symbol.isConcatSpreadable", wellName: "isConcatSpreadable"}
	SymUnscopables        = &Symbol{desc: "Symbol.unscopables", wellName: "unscopables"}
	SymMatch              = &Symbol{desc: "Symbol.match", wellName: "match"}
	SymMatchAll           = &Symbol{desc: "Symbol.matchAll", wellName: "matchAll"}
	SymReplace            = &Symbol{desc: "Symbol.replace", wellName: "replace"}
	SymSearch             = &Symbol{desc: "Symbol.search", wellName: "search"}
	SymSplit              = &Symbol{desc: "Symbol.split", wellName: "split"}
)

var symbolType = reflect.TypeOf((*Symbol)(nil))

func (s *Symbol) DescriptiveString() string {
	return fmt.Sprintf("Symbol(%s)", s.desc)
}
func (s *Symbol) ToInteger() int64            { return 0 }
func (s *Symbol) ToString() Value             { return valueString(s.DescriptiveString()) }
func (s *Symbol) String() string              { return s.DescriptiveString() }
func (s *Symbol) ToFloat() float64            { return math.NaN() }
func (s *Symbol) ToNumber() Value             { return _nan }
func (s *Symbol) ToBoolean() bool             { return true }
func (s *Symbol) ToObject(r *Runtime) *Object { return r.toObjectFromEkuma(r.symbolToEkuma(s)) }
func (s *Symbol) SameAs(o Value) bool {
	os, ok := o.(*Symbol)
	if !ok || os == nil {
		return false
	}
	if s == os {
		return true
	}
	if s.wellName != "" && s.wellName == os.wellName {
		return true
	}
	if s.runtime != nil && os.runtime == s.runtime && s.ev.Type() == ekuma.TypeSymbol && os.ev.Type() == ekuma.TypeSymbol {
		return s.ev.Equal(os.ev)
	}
	return false
}
func (s *Symbol) Equals(o Value) bool       { return s.SameAs(o) }
func (s *Symbol) StrictEquals(o Value) bool { return s.SameAs(o) }
func (s *Symbol) Export() interface{}       { return s }
func (s *Symbol) ExportType() reflect.Type  { return symbolType }

// valueEkumaRaw wraps any exotic ekuma primitive (e.g. BigInt) not represented above.
type valueEkumaRaw struct {
	runtime *Runtime
	ev      ekuma.Value
}

func (v valueEkumaRaw) ToInteger() int64 {
	if v.ev.Type() == ekuma.TypeBigInt {
		return v.ev.BigInt().Int64()
	}
	return int64(v.ToFloat())
}
func (v valueEkumaRaw) ToString() Value { return valueString(v.String()) }
func (v valueEkumaRaw) String() string {
	if v.ev.Type() == ekuma.TypeBigInt {
		return v.ev.BigInt().String()
	}
	return v.runtime.ekumaToString(v.ev)
}
func (v valueEkumaRaw) ToFloat() float64 {
	if v.ev.Type() == ekuma.TypeBigInt {
		f, _ := v.ev.BigInt().Float64()
		return f
	}
	return v.ev.Float()
}
func (v valueEkumaRaw) ToNumber() Value             { return valueFloat(v.ToFloat()) }
func (v valueEkumaRaw) ToBoolean() bool             { return v.ev.Truthy() }
func (v valueEkumaRaw) ToObject(r *Runtime) *Object { return r.toObjectFromEkuma(v.ev) }
func (v valueEkumaRaw) SameAs(o Value) bool {
	if ov, ok := o.(valueEkumaRaw); ok {
		return v.ev.Equal(ov.ev)
	}
	return false
}
func (v valueEkumaRaw) Equals(o Value) bool       { return v.runtime.ekumaEquals(v.ev, v.runtime.toEkuma(o)) }
func (v valueEkumaRaw) StrictEquals(o Value) bool { return v.SameAs(o) }
func (v valueEkumaRaw) Export() interface{} {
	if v.ev.Type() == ekuma.TypeBigInt {
		return v.ev.BigInt()
	}
	return v.String()
}
func (v valueEkumaRaw) ExportType() reflect.Type { return reflect.TypeOf(v.Export()) }
