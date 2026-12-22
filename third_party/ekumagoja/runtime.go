package goja

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/hajimehoshi/ekuma"
)

func bgCtx() context.Context {
	return context.Background()
}

type jsHelpers struct {
	newObject       ekuma.Value
	newArray        ekuma.Value
	defProp         ekuma.Value
	getProto        ekuma.Value
	setProto        ekuma.Value
	hasProp         ekuma.Value
	keys            ekuma.Value
	ownPropNames    ekuma.Value
	ownPropSyms     ekuma.Value
	instanceOf      ekuma.Value
	isArray         ekuma.Value
	isAB            ekuma.Value
	isSAB           ekuma.Value
	u8View          ekuma.Value
	newAB           ekuma.Value
	newSAB          ekuma.Value
	abViewInfo      ekuma.Value
	newProxy        ekuma.Value
	reflectCall     ekuma.Value
	call            ekuma.Value
	construct       ekuma.Value
	wrapCtor        ekuma.Value
	forOf           ekuma.Value
	toStr           ekuma.Value
	toNum           ekuma.Value
	toInt           ekuma.Value
	toObj           ekuma.Value
	eq              ekuma.Value
	className       ekuma.Value
	newTypeError    ekuma.Value
	newError        ekuma.Value
	utf16ToStr      ekuma.Value
	strToUTF16      ekuma.Value
	wellKnownSymbol ekuma.Value
	symDesc         ekuma.Value
	captureStack    ekuma.Value
	isCtor          ekuma.Value
}

const helpersBootstrapJS = `
(function() {
	const toString = Object.prototype.toString;
	const origStackDesc = Object.getOwnPropertyDescriptor(Error.prototype, 'stack');
	const origStackGet = origStackDesc && origStackDesc.get;
	try { delete Error.prototype.stack; } catch (e) {}
	const origFnToString = Function.prototype.toString;
	Function.prototype.toString = function() {
		const s = origFnToString.call(this);
		if (s === "function () { [native code] }" && typeof this === "function" && this.name) {
			return "function " + this.name + "() { [native code] }";
		}
		return s;
	};
	return {
		newObject: () => ({}),
		newArray: (...args) => args,
		defProp: (obj, key, desc) => { Object.defineProperty(obj, key, desc); },
		getProto: (obj) => Object.getPrototypeOf(obj),
		setProto: (obj, proto) => { Object.setPrototypeOf(obj, proto); },
		hasProp: (obj, key) => key in obj,
		keys: (obj) => Object.keys(obj),
		ownPropNames: (obj) => Object.getOwnPropertyNames(obj),
		ownPropSyms: (obj) => Object.getOwnPropertySymbols(obj),
		instanceOf: (a, b) => a instanceof b,
		isArray: (v) => Array.isArray(v),
		isAB: (v) => v instanceof ArrayBuffer,
		isSAB: (v) => typeof SharedArrayBuffer !== 'undefined' && v instanceof SharedArrayBuffer,
		u8View: (ab) => new Uint8Array(ab),
		newAB: (n, max) => max >= 0 ? new ArrayBuffer(n, { maxByteLength: max }) : new ArrayBuffer(n),
		newSAB: (n, max) => max >= 0 ? new SharedArrayBuffer(n, { maxByteLength: max }) : new SharedArrayBuffer(n),
		abViewInfo: (v) => {
			if (!ArrayBuffer.isView(v)) return null;
			const isDV = v instanceof DataView;
			let byteOffset = 0, byteLength = 0, oob = false;
			try {
				byteOffset = v.byteOffset;
				byteLength = v.byteLength;
			} catch (e) {
				oob = true;
			}
			const name = isDV ? "DataView" : (v.constructor && v.constructor.name) || "TypedArray";
			const elemSize = isDV ? 1 : (v.BYTES_PER_ELEMENT || 1);
			return {
				buffer: v.buffer,
				name,
				byteOffset,
				byteLength,
				elementSize: elemSize,
				isDataView: isDV,
				outOfBounds: oob
			};
		},
		newProxy: (target, handler) => Proxy.revocable(target, handler),
		reflectCall: (name, ...args) => Reflect[name](...args),
		call: (fn, thisArg, args) => fn.apply(thisArg, args),
		construct: (fn, args, newTarget) => newTarget ? Reflect.construct(fn, args, newTarget) : Reflect.construct(fn, args),
		wrapCtor: (fn) => function(...args) {
			return fn(this, new.target, args);
		},
		forOf: (iterable, cb) => {
			for (const item of iterable) {
				if (!cb(item)) break;
			}
		},
		toStr: (v) => String(v),
		toNum: (v) => Number(v),
		toInt: (v) => {
			const n = Number(v);
			if (Number.isNaN(n) || n === 0) return 0;
			if (!Number.isFinite(n)) return n > 0 ? 9007199254740991 : -9007199254740991;
			return Math.trunc(n);
		},
		toObj: (v) => Object(v),
		eq: (a, b) => a == b,
		className: (v) => {
			const s = toString.call(v);
			return s.slice(8, -1);
		},
		newTypeError: (msg) => new TypeError(msg),
		newError: (msg) => new Error(msg),
		utf16ToStr: (arr) => {
			let out = "";
			const chunk = 4096;
			for (let i = 0; i < arr.length; i += chunk) {
				out += String.fromCharCode.apply(null, arr.slice(i, i + chunk));
			}
			return out;
		},
		strToUTF16: (s) => {
			const out = new Array(s.length);
			for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
			return out;
		},
		wellKnownSymbol: (name) => Symbol[name],
		symDesc: (s) => s.description || "",
		captureStack: () => { try { const e = new Error(); return (origStackGet ? origStackGet.call(e) : e.stack) || ""; } catch (ex) { return ""; } },
		isCtor: (fn) => { if (typeof fn !== "function") return false; try { Reflect.construct(String, [], fn); return true; } catch (e) { return false; } }
	};
})();
`

// Runtime is a Goja-compatible wrapper over ekuma.VM.
type Runtime struct {
	vm      ekuma.VM
	helpers jsHelpers

	mu           sync.Mutex
	execCtx      context.Context
	execCancel   context.CancelFunc
	execDepth    int
	interrupted  bool
	interruptVal any
	unusable     bool

	wellSymbols    map[string]ekuma.Value
	foreignBridges map[*Object]*Object
}

// New creates a new Ekuma-backed Goja-compatible Runtime.
func New() *Runtime {
	r := &Runtime{
		wellSymbols:    make(map[string]ekuma.Value, 16),
		foreignBridges: make(map[*Object]*Object),
	}
	r.vm.SetRecoverableInterrupt(true)
	ctx := bgCtx()
	s, err := r.vm.ParseScript(ctx, "<ekumagoja-bootstrap>", helpersBootstrapJS)
	if err != nil {
		panic("ekumagoja bootstrap parse: " + err.Error())
	}
	h, err := s.Evaluate(ctx)
	if err != nil {
		panic("ekumagoja bootstrap eval: " + err.Error())
	}
	mustGet := func(name string) ekuma.Value {
		v, err := h.Get(ctx, name)
		if err != nil {
			panic("ekumagoja helper " + name + ": " + err.Error())
		}
		return v
	}
	r.helpers = jsHelpers{
		newObject:       mustGet("newObject"),
		newArray:        mustGet("newArray"),
		defProp:         mustGet("defProp"),
		getProto:        mustGet("getProto"),
		setProto:        mustGet("setProto"),
		hasProp:         mustGet("hasProp"),
		keys:            mustGet("keys"),
		ownPropNames:    mustGet("ownPropNames"),
		ownPropSyms:     mustGet("ownPropSyms"),
		instanceOf:      mustGet("instanceOf"),
		isArray:         mustGet("isArray"),
		isAB:            mustGet("isAB"),
		isSAB:           mustGet("isSAB"),
		u8View:          mustGet("u8View"),
		newAB:           mustGet("newAB"),
		newSAB:          mustGet("newSAB"),
		abViewInfo:      mustGet("abViewInfo"),
		newProxy:        mustGet("newProxy"),
		reflectCall:     mustGet("reflectCall"),
		call:            mustGet("call"),
		construct:       mustGet("construct"),
		wrapCtor:        mustGet("wrapCtor"),
		forOf:           mustGet("forOf"),
		toStr:           mustGet("toStr"),
		toNum:           mustGet("toNum"),
		toInt:           mustGet("toInt"),
		toObj:           mustGet("toObj"),
		eq:              mustGet("eq"),
		className:       mustGet("className"),
		newTypeError:    mustGet("newTypeError"),
		newError:        mustGet("newError"),
		utf16ToStr:      mustGet("utf16ToStr"),
		strToUTF16:      mustGet("strToUTF16"),
		wellKnownSymbol: mustGet("wellKnownSymbol"),
		symDesc:         mustGet("symDesc"),
		captureStack:    mustGet("captureStack"),
		isCtor:          mustGet("isCtor"),
	}
	return r
}

func (r *Runtime) activeCtx() context.Context {
	r.mu.Lock()
	ctx := r.execCtx
	r.mu.Unlock()
	if ctx != nil {
		return ctx
	}
	return bgCtx()
}

func (r *Runtime) enterExec() (context.Context, func()) {
	r.mu.Lock()
	if r.execDepth == 0 {
		ctx, cancel := context.WithCancel(bgCtx())
		if r.interrupted {
			cancel()
		}
		r.execCtx = ctx
		r.execCancel = cancel
	}
	r.execDepth++
	ctx := r.execCtx
	r.mu.Unlock()
	return ctx, func() {
		r.mu.Lock()
		r.execDepth--
		if r.execDepth == 0 {
			if r.execCancel != nil {
				r.execCancel()
			}
			r.execCtx = nil
			r.execCancel = nil
			r.interrupted = false
			r.interruptVal = nil
		}
		r.mu.Unlock()
	}
}

// Interrupt stops script execution on this runtime.
func (r *Runtime) Interrupt(v interface{}) {
	r.mu.Lock()
	r.interrupted = true
	r.interruptVal = v
	cancel := r.execCancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ClearInterrupt clears a pending interrupt flag.
func (r *Runtime) ClearInterrupt() {
	r.mu.Lock()
	r.interrupted = false
	r.interruptVal = nil
	r.mu.Unlock()
}

// CaptureCallStack returns a best-effort Goja-compatible call stack slice.
func (r *Runtime) CaptureCallStack(depth int, stack []StackFrame) []StackFrame {
	stack = stack[:0]
	if r == nil || r.isUnusable() {
		return stack
	}
	ev, err := r.helpers.captureStack.Invoke(r.activeCtx())
	if err != nil {
		return stack
	}
	raw := ev.String()
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "at ") {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(line, "at "))
		if strings.Contains(body, "<ekumagoja-bootstrap>") || strings.Contains(body, "<anonymous>") {
			continue
		}
		funcName := ""
		loc := body
		if open := strings.LastIndex(body, " ("); open >= 0 && strings.HasSuffix(body, ")") {
			funcName = strings.TrimSpace(body[:open])
			loc = body[open+2 : len(body)-1]
		}
		// Parse filename:line:col from right
		lastColon := strings.LastIndex(loc, ":")
		if lastColon < 0 {
			continue
		}
		col, err1 := strconv.Atoi(loc[lastColon+1:])
		if err1 != nil {
			continue
		}
		rest := loc[:lastColon]
		prevColon := strings.LastIndex(rest, ":")
		if prevColon < 0 {
			continue
		}
		lineNum, err2 := strconv.Atoi(rest[prevColon+1:])
		if err2 != nil {
			continue
		}
		filename := rest[:prevColon]
		stack = append(stack, StackFrame{
			srcName:  filename,
			funcName: funcName,
			pos: Position{
				Filename: filename,
				Line:     lineNum,
				Column:   col,
			},
		})
		if depth > 0 && len(stack) >= depth {
			break
		}
	}
	return stack
}

// GlobalObject returns the JS global object.
func (r *Runtime) isUnusable() bool {
	r.mu.Lock()
	u := r.unusable
	r.mu.Unlock()
	return u
}

func (r *Runtime) GlobalObject() *Object {
	if r == nil || r.isUnusable() {
		return &Object{runtime: r}
	}
	return r.wrapObject(r.vm.Global())
}

func (r *Runtime) newRawObject() ekuma.Value {
	if r == nil || r.isUnusable() {
		return ekuma.Undefined()
	}
	return r.vm.NewObject()
}

// NewObject creates a new empty JS object.
func (r *Runtime) NewObject() *Object {
	if r == nil || r.isUnusable() {
		return &Object{runtime: r}
	}
	return r.wrapObject(r.newRawObject())
}

// NewArray creates a new JS Array with the given elements.
func (r *Runtime) NewArray(values ...interface{}) *Object {
	if r == nil || r.isUnusable() {
		return &Object{runtime: r}
	}
	ctx := r.activeCtx()
	args := make([]any, len(values))
	for i, v := range values {
		args[i] = r.toEkumaAny(v)
	}
	ev, err := r.helpers.newArray.Invoke(ctx, args...)
	if err != nil {
		panic(r.convertEkumaError(err))
	}
	return r.wrapObject(ev)
}

// Get reads a property from the global object.
func (r *Runtime) Get(name string) Value {
	if r == nil || r.isUnusable() {
		return _undefined
	}
	return r.GlobalObject().Get(name)
}

// Set sets a property on the global object.
func (r *Runtime) Set(name string, value interface{}) error {
	return r.GlobalObject().Set(name, value)
}

// RunString parses and evaluates a JS snippet.
func (r *Runtime) RunString(str string) (Value, error) {
	return r.RunScript("", str)
}

// RunScript parses and evaluates a named JS script.
func (r *Runtime) RunScript(name, src string) (Value, error) {
	if r == nil || r.isUnusable() {
		return nil, &InterruptedError{val: r.interruptVal}
	}
	ctx, leave := r.enterExec()
	defer leave()
	s, err := r.vm.ParseScript(ctx, name, src)
	if err != nil {
		return nil, r.convertEkumaError(err)
	}
	ev, err := s.Evaluate(ctx)
	if err != nil {
		return nil, r.convertEkumaError(err)
	}
	return r.fromEkuma(ev), nil
}

// RunProgram executes a compiled Program.
func (r *Runtime) RunProgram(p *Program) (Value, error) {
	if p == nil {
		return _undefined, nil
	}
	return r.RunScript(p.name, p.src)
}

// New invokes a JS constructor function with arguments.
func (r *Runtime) New(constructor Value, args ...Value) (*Object, error) {
	obj, ok := constructor.(*Object)
	if !ok || obj == nil {
		return nil, &Exception{val: r.NewTypeError("Value is not a constructor")}
	}
	return r.constructObject(obj, nil, args)
}

// InstanceOf checks `v instanceof obj`.
func (r *Runtime) InstanceOf(v Value, obj *Object) bool {
	if v == nil || obj == nil || r == nil || r.isUnusable() {
		return false
	}
	ok, err := r.toEkuma(v).InstanceOf(r.activeCtx(), r.toEkuma(obj))
	return err == nil && ok
}

// ForOf iterates a JS iterable, invoking fn for each element until fn returns false.
func (r *Runtime) ForOf(v Value, fn func(Value) bool) error {
	if v == nil || r == nil || r.isUnusable() {
		return nil
	}
	ctx, leave := r.enterExec()
	defer leave()
	var userPanic any
	var panicked bool
	cb := r.vm.FuncOf("forOfCb", func(ctx context.Context, this ekuma.Value, args []ekuma.Value) (res any, err error) {
		defer func() {
			if rec := recover(); rec != nil {
				userPanic = rec
				panicked = true
				res = false
				err = nil
			}
		}()
		var item Value = _undefined
		if len(args) > 0 {
			item = r.fromEkuma(args[0])
		}
		return fn(item), nil
	})
	_, err := r.helpers.forOf.Invoke(ctx, r.toEkuma(v), cb)
	if panicked {
		panic(userPanic)
	}
	return r.convertEkumaError(err)
}

func formatGojaErrorArgs(args []interface{}) string {
	if len(args) == 0 {
		return ""
	}
	if len(args) == 1 {
		return fmt.Sprint(args[0])
	}
	if format, ok := args[0].(string); ok {
		return fmt.Sprintf(format, args[1:]...)
	}
	return fmt.Sprint(args...)
}

// NewTypeError creates a JS TypeError object.
func (r *Runtime) NewTypeError(args ...interface{}) *Object {
	if r == nil || r.isUnusable() {
		return &Object{runtime: r}
	}
	msg := formatGojaErrorArgs(args)
	ev, err := r.helpers.newTypeError.Invoke(r.activeCtx(), msg)
	if err != nil {
		return r.NewObject()
	}
	return r.wrapObject(ev)
}

// NewGoError creates a JS Error object wrapping a Go error.
func (r *Runtime) NewGoError(err error) *Object {
	if r == nil || r.isUnusable() {
		return &Object{runtime: r}
	}
	if err == nil {
		return r.NewObject()
	}
	ev, e := r.helpers.newError.Invoke(r.activeCtx(), err.Error())
	if e != nil {
		return r.NewObject()
	}
	obj := r.wrapObject(ev)
	obj.goVal = err
	return obj
}

// ExportTo converts a JS Value into a Go target pointer.
func (r *Runtime) ExportTo(v Value, target interface{}) error {
	if target == nil {
		return fmt.Errorf("target is nil")
	}
	tv := reflect.ValueOf(target)
	if tv.Kind() != reflect.Ptr || tv.IsNil() {
		return fmt.Errorf("target must be a non-nil pointer")
	}
	elem := tv.Elem()
	if v == nil || IsUndefined(v) || IsNull(v) {
		elem.Set(reflect.Zero(elem.Type()))
		return nil
	}
	if obj, ok := v.(*Object); ok && obj != nil && obj.runtime != nil {
		if elem.Kind() == reflect.Slice && elem.Type().Elem().Kind() == reflect.Uint8 {
			if info, ok := obj.runtime.ArrayBufferViewInfo(obj); ok && info.Buffer != nil {
				if ab, ok := obj.runtime.asArrayBuffer(info.Buffer); ok {
					all := ab.Bytes()
					start := info.ByteOffset
					end := start + info.ByteLength
					if start >= 0 && end <= len(all) && start <= end {
						out := make([]byte, end-start)
						copy(out, all[start:end])
						elem.SetBytes(out)
						return nil
					}
				}
			}
			if ab, ok := obj.runtime.asArrayBuffer(obj); ok {
				elem.SetBytes(ab.Bytes())
				return nil
			}
		}
	}
	exported := v.Export()
	if exported == nil {
		elem.Set(reflect.Zero(elem.Type()))
		return nil
	}
	ev := reflect.ValueOf(exported)
	if ev.Type().AssignableTo(elem.Type()) {
		elem.Set(ev)
		return nil
	}
	if ev.Type().ConvertibleTo(elem.Type()) {
		elem.Set(ev.Convert(elem.Type()))
		return nil
	}
	switch elem.Kind() {
	case reflect.String:
		elem.SetString(v.String())
		return nil
	case reflect.Bool:
		elem.SetBool(v.ToBoolean())
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		elem.SetInt(v.ToInteger())
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		elem.SetUint(uint64(v.ToInteger()))
		return nil
	case reflect.Float32, reflect.Float64:
		elem.SetFloat(v.ToFloat())
		return nil
	}
	return fmt.Errorf("cannot export %T to %T", exported, target)
}

// --- Value & Object conversion ---

func (r *Runtime) wrapObject(ev ekuma.Value) *Object {
	if ev.IsUndefined() || ev.IsNull() {
		return nil
	}
	if hd := ev.HostData(); hd != nil {
		if obj, ok := hd.(*Object); ok {
			return obj
		}
	}
	obj := &Object{runtime: r, ev: ev}
	ev.SetHostData(obj)
	return obj
}

func (r *Runtime) wrapSymbol(ev ekuma.Value) *Symbol {
	descEv, _ := r.helpers.symDesc.Invoke(r.activeCtx(), ev)
	desc := descEv.String()
	// Match well-known symbols if equal
	for _, ws := range []*Symbol{
		SymIterator, SymAsyncIterator, SymToStringTag, SymHasInstance,
		SymToPrimitive, SymSpecies, SymIsConcatSpreadable, SymUnscopables,
		SymMatch, SymMatchAll, SymReplace, SymSearch, SymSplit,
	} {
		if r.symbolToEkuma(ws).Equal(ev) {
			return ws
		}
	}
	return &Symbol{desc: desc, runtime: r, ev: ev}
}

func (r *Runtime) symbolToEkuma(s *Symbol) ekuma.Value {
	if s == nil {
		return ekuma.Undefined()
	}
	if s.runtime == r && s.ev.Type() == ekuma.TypeSymbol {
		return s.ev
	}
	if s.wellName != "" {
		if cached, ok := r.wellSymbols[s.wellName]; ok {
			return cached
		}
		ev, err := r.helpers.wellKnownSymbol.Invoke(r.activeCtx(), s.wellName)
		if err == nil {
			r.wellSymbols[s.wellName] = ev
			return ev
		}
	}
	if s.ev.Type() == ekuma.TypeSymbol {
		return s.ev
	}
	return ekuma.Undefined()
}

func (r *Runtime) fromEkuma(ev ekuma.Value) Value {
	switch ev.Type() {
	case ekuma.TypeUndefined:
		return _undefined
	case ekuma.TypeNull:
		return _null
	case ekuma.TypeBoolean:
		return valueBool(ev.Bool())
	case ekuma.TypeNumber:
		f := ev.Float()
		if !math.IsNaN(f) && !math.IsInf(f, 0) && f == math.Trunc(f) && f >= -9007199254740991 && f <= 9007199254740991 {
			if f == 0 && math.Signbit(f) {
				return valueFloat(f)
			}
			return valueInt(int64(f))
		}
		return valueFloat(f)
	case ekuma.TypeString:
		str := ev.String()
		for i := 0; i < len(str); i++ {
			if str[i] == 0xef && i+2 < len(str) && str[i+1] == 0xbf && str[i+2] == 0xbd {
				if arr, err := r.helpers.strToUTF16.Invoke(r.activeCtx(), ev); err == nil {
					ctx := r.activeCtx()
					if lv, err := arr.Get(ctx, "length"); err == nil {
						n := lv.Int()
						units := make([]uint16, n)
						for j := 0; j < n; j++ {
							if u, err := arr.Index(ctx, j); err == nil {
								units[j] = uint16(u.Int())
							}
						}
						return valueUTF16String{units: units}
					}
				}
				break
			}
		}
		return valueString(str)
	case ekuma.TypeSymbol:
		return r.wrapSymbol(ev)
	case ekuma.TypeObject, ekuma.TypeFunction:
		return r.wrapObject(ev)
	default:
		return valueEkumaRaw{runtime: r, ev: ev}
	}
}

func (r *Runtime) toEkuma(v Value) ekuma.Value {
	if v == nil {
		return ekuma.Undefined()
	}
	switch x := v.(type) {
	case valueUndefined:
		return ekuma.Undefined()
	case valueNull:
		return ekuma.Null()
	case valueBool:
		return r.vm.ValueOf(bool(x))
	case valueInt:
		return r.vm.ValueOf(int64(x))
	case valueFloat:
		return r.vm.ValueOf(float64(x))
	case valueString:
		return r.vm.ValueOf(string(x))
	case valueUTF16String:
		arr := make([]any, len(x.units))
		for i, u := range x.units {
			arr[i] = int(u)
		}
		ev, err := r.helpers.utf16ToStr.Invoke(r.activeCtx(), r.vm.ValueOf(arr))
		if err == nil {
			return ev
		}
		return r.vm.ValueOf(x.String())
	case *Object:
		if x == nil {
			return ekuma.Null()
		}
		if x.runtime != nil && x.runtime != r {
			return r.bridgeForeignObject(x).ev
		}
		return x.ev
	case *Symbol:
		return r.symbolToEkuma(x)
	case valueEkumaRaw:
		return x.ev
	default:
		return r.vm.ValueOf(v.Export())
	}
}

func (r *Runtime) toEkumaAny(v interface{}) ekuma.Value {
	if v == nil {
		return ekuma.Undefined()
	}
	switch x := v.(type) {
	case ekuma.Value:
		return x
	case Value:
		return r.toEkuma(x)
	case ArrayBuffer:
		if x.obj != nil {
			return x.obj.ev
		}
		return ekuma.Undefined()
	case Proxy:
		if x.obj != nil {
			return x.obj.ev
		}
		return ekuma.Undefined()
	case bool:
		return r.vm.ValueOf(x)
	case string:
		return r.vm.ValueOf(x)
	case int:
		return r.vm.ValueOf(x)
	case int8:
		return r.vm.ValueOf(int(x))
	case int16:
		return r.vm.ValueOf(int(x))
	case int32:
		return r.vm.ValueOf(int(x))
	case int64:
		return r.vm.ValueOf(x)
	case uint:
		return r.vm.ValueOf(float64(x))
	case uint8:
		return r.vm.ValueOf(int(x))
	case uint16:
		return r.vm.ValueOf(int(x))
	case uint32:
		return r.vm.ValueOf(int64(x))
	case uint64:
		return r.vm.ValueOf(float64(x))
	case float32:
		return r.vm.ValueOf(float64(x))
	case float64:
		return r.vm.ValueOf(x)
	case *big.Int:
		if x == nil {
			return ekuma.Null()
		}
		return r.vm.ValueOf(x)
	case func(FunctionCall) Value:
		return r.wrapGojaFunc(x)
	case func(FunctionCall, *Runtime) Value:
		return r.wrapGojaFunc(func(call FunctionCall) Value { return x(call, r) })
	case func(ConstructorCall) *Object:
		return r.wrapGojaCtor(x)
	case func(ConstructorCall, *Runtime) *Object:
		return r.wrapGojaCtor(func(call ConstructorCall) *Object { return x(call, r) })
	}

	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Func:
		return r.wrapReflectFunc(rv)
	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.IsNil() {
			return ekuma.Null()
		}
		n := rv.Len()
		items := make([]any, n)
		for i := 0; i < n; i++ {
			items[i] = r.toEkumaAny(rv.Index(i).Interface())
		}
		ev, err := r.helpers.newArray.Invoke(r.activeCtx(), items...)
		if err == nil {
			r.wrapObject(ev).goVal = v
			return ev
		}
	case reflect.Map:
		if rv.IsNil() {
			return ekuma.Null()
		}
		obj := r.NewObject()
		iter := rv.MapRange()
		for iter.Next() {
			k := fmt.Sprint(iter.Key().Interface())
			_ = obj.Set(k, iter.Value().Interface())
		}
		obj.goVal = v
		return obj.ev
	case reflect.Ptr:
		if rv.IsNil() {
			return ekuma.Null()
		}
		obj := r.NewObject()
		obj.goVal = v
		return obj.ev
	case reflect.Struct:
		obj := r.NewObject()
		obj.goVal = v
		return obj.ev
	}
	obj := r.NewObject()
	obj.goVal = v
	return obj.ev
}

// ToValue converts any Go value into a Goja Value.
func (r *Runtime) ToValue(i interface{}) Value {
	if i == nil || r == nil || r.isUnusable() {
		return _undefined
	}
	if v, ok := i.(Value); ok {
		return v
	}
	return r.fromEkuma(r.toEkumaAny(i))
}

// --- Panic-safe Host Function Wrappers ---

func (r *Runtime) recoverToError(rec any) error {
	switch x := rec.(type) {
	case nil:
		return nil
	case *Object:
		if x != nil {
			return &ekuma.ScriptError{Value: r.toEkuma(x)}
		}
		return &ekuma.ScriptError{Value: ekuma.Undefined()}
	case Value:
		return &ekuma.ScriptError{Value: r.toEkuma(x)}
	case *Exception:
		if x != nil && x.val != nil {
			return &ekuma.ScriptError{Value: r.toEkuma(x.val)}
		}
		return &ekuma.ScriptError{Value: r.NewTypeError(x.Error()).ev}
	case *ekuma.ScriptError:
		return x
	case error:
		return x
	default:
		return &ekuma.ScriptError{Value: r.vm.ValueOf(fmt.Sprint(x))}
	}
}

func (r *Runtime) wrapRawCallback(name string, fn func(args []ekuma.Value) (any, error)) ekuma.Value {
	return r.vm.FuncOf(name, func(ctx context.Context, this ekuma.Value, args []ekuma.Value) (res any, err error) {
		defer func() {
			if rec := recover(); rec != nil {
				res = nil
				err = r.recoverToError(rec)
			}
		}()
		return fn(args)
	})
}

func (r *Runtime) wrapGojaFunc(fn func(FunctionCall) Value) ekuma.Value {
	return r.vm.FuncOf("", func(ctx context.Context, this ekuma.Value, args []ekuma.Value) (res any, err error) {
		defer func() {
			if rec := recover(); rec != nil {
				res = nil
				err = r.recoverToError(rec)
			}
		}()
		gArgs := make([]Value, len(args))
		for i, a := range args {
			gArgs[i] = r.fromEkuma(a)
		}
		out := fn(FunctionCall{
			This:      r.fromEkuma(this),
			Arguments: gArgs,
		})
		return r.toEkuma(out), nil
	})
}

func (r *Runtime) wrapGojaCtor(fn func(ConstructorCall) *Object) ekuma.Value {
	inner := r.vm.FuncOf("", func(ctx context.Context, _ ekuma.Value, args []ekuma.Value) (res any, err error) {
		defer func() {
			if rec := recover(); rec != nil {
				res = nil
				err = r.recoverToError(rec)
			}
		}()
		var thisObj, newTargetObj *Object
		if len(args) > 0 && !args[0].IsUndefined() && !args[0].IsNull() {
			thisObj = r.wrapObject(args[0])
		}
		if len(args) > 1 && !args[1].IsUndefined() && !args[1].IsNull() {
			newTargetObj = r.wrapObject(args[1])
		}
		var gArgs []Value
		if len(args) > 2 {
			gArgs = r.ekumaArrayToValues(args[2])
		}
		out := fn(ConstructorCall{
			This:      thisObj,
			Arguments: gArgs,
			NewTarget: newTargetObj,
		})
		if out == nil {
			if thisObj != nil {
				return thisObj.ev, nil
			}
			return ekuma.Undefined(), nil
		}
		return out.ev, nil
	})
	wrapped, err := r.helpers.wrapCtor.Invoke(r.activeCtx(), inner)
	if err != nil {
		return inner
	}
	return wrapped
}

func (r *Runtime) wrapReflectFunc(rv reflect.Value) ekuma.Value {
	ft := rv.Type()
	return r.vm.FuncOf("", func(ctx context.Context, this ekuma.Value, args []ekuma.Value) (res any, err error) {
		defer func() {
			if rec := recover(); rec != nil {
				res = nil
				err = r.recoverToError(rec)
			}
		}()
		valType := reflect.TypeOf((*Value)(nil)).Elem()
		convArg := func(pt reflect.Type, argVal Value) reflect.Value {
			if pt == valType {
				return reflect.ValueOf(argVal)
			}
			ptr := reflect.New(pt)
			_ = r.ExportTo(argVal, ptr.Interface())
			return ptr.Elem()
		}
		var out []reflect.Value
		if ft.IsVariadic() {
			fixed := ft.NumIn() - 1
			in := make([]reflect.Value, ft.NumIn())
			for i := 0; i < fixed; i++ {
				var argVal Value = _undefined
				if i < len(args) {
					argVal = r.fromEkuma(args[i])
				}
				in[i] = convArg(ft.In(i), argVal)
			}
			sliceType := ft.In(fixed)
			elemType := sliceType.Elem()
			varCount := 0
			if len(args) > fixed {
				varCount = len(args) - fixed
			}
			sliceVal := reflect.MakeSlice(sliceType, varCount, varCount)
			for i := 0; i < varCount; i++ {
				sliceVal.Index(i).Set(convArg(elemType, r.fromEkuma(args[fixed+i])))
			}
			in[fixed] = sliceVal
			out = rv.CallSlice(in)
		} else {
			numIn := ft.NumIn()
			in := make([]reflect.Value, numIn)
			for i := 0; i < numIn; i++ {
				var argVal Value = _undefined
				if i < len(args) {
					argVal = r.fromEkuma(args[i])
				}
				in[i] = convArg(ft.In(i), argVal)
			}
			out = rv.Call(in)
		}
		if len(out) == 0 {
			return ekuma.Undefined(), nil
		}
		if len(out) == 2 && out[1].Type().Implements(reflect.TypeOf((*error)(nil)).Elem()) {
			if !out[1].IsNil() {
				return nil, out[1].Interface().(error)
			}
		}
		return r.toEkumaAny(out[0].Interface()), nil
	})
}

// --- Internal JS Helper Bridges ---

func (r *Runtime) callObject(fn *Object, this Value, args []Value) (Value, error) {
	if r == nil || r.isUnusable() {
		return nil, &InterruptedError{val: r.interruptVal}
	}
	ctx, leave := r.enterExec()
	defer leave()
	arrArgs := make([]any, len(args))
	for i, a := range args {
		arrArgs[i] = r.toEkuma(a)
	}
	res, err := r.toEkuma(fn).InvokeWithThis(ctx, r.toEkuma(this), arrArgs...)
	if err != nil {
		return nil, r.convertEkumaError(err)
	}
	return r.fromEkuma(res), nil
}

func (r *Runtime) constructObject(fn *Object, newTarget *Object, args []Value) (*Object, error) {
	ctx, leave := r.enterExec()
	defer leave()
	arrArgs := make([]any, len(args))
	for i, a := range args {
		arrArgs[i] = r.toEkuma(a)
	}
	jsArr, err := r.helpers.newArray.Invoke(ctx, arrArgs...)
	if err != nil {
		return nil, r.convertEkumaError(err)
	}
	var nt any = ekuma.Undefined()
	if newTarget != nil {
		nt = r.toEkuma(newTarget)
	}
	res, err := r.helpers.construct.Invoke(ctx, r.toEkuma(fn), jsArr, nt)
	if err != nil {
		return nil, r.convertEkumaError(err)
	}
	return r.wrapObject(res), nil
}

func (r *Runtime) reflectCall(name string, args ...ekuma.Value) (any, error) {
	callArgs := make([]any, 0, len(args)+1)
	callArgs = append(callArgs, name)
	for _, a := range args {
		callArgs = append(callArgs, a)
	}
	return r.helpers.reflectCall.Invoke(r.activeCtx(), callArgs...)
}

func (r *Runtime) ekumaArrayToValues(arr ekuma.Value) []Value {
	ctx := r.activeCtx()
	lv, err := arr.Get(ctx, "length")
	if err != nil {
		return nil
	}
	n := lv.Int()
	out := make([]Value, n)
	for i := 0; i < n; i++ {
		iv, err := arr.Index(ctx, i)
		if err != nil {
			out[i] = _undefined
		} else {
			out[i] = r.fromEkuma(iv)
		}
	}
	return out
}

func (r *Runtime) hasProp(obj ekuma.Value, name string) bool {
	ok, err := obj.HasProperty(r.activeCtx(), name)
	return err == nil && ok
}

func (r *Runtime) hasPropVal(obj, key ekuma.Value) bool {
	v, err := r.helpers.hasProp.Invoke(r.activeCtx(), obj, key)
	return err == nil && v.Truthy()
}

func (r *Runtime) isArray(obj ekuma.Value) bool {
	v, err := r.helpers.isArray.Invoke(r.activeCtx(), obj)
	return err == nil && v.Truthy()
}

func (r *Runtime) objectKeys(obj ekuma.Value) []string {
	ctx := r.activeCtx()
	arr, err := r.helpers.keys.Invoke(ctx, obj)
	if err != nil {
		return nil
	}
	return r.ekumaStringArray(arr)
}

func (r *Runtime) objectOwnPropertyNames(obj ekuma.Value) []string {
	ctx := r.activeCtx()
	arr, err := r.helpers.ownPropNames.Invoke(ctx, obj)
	if err != nil {
		return nil
	}
	return r.ekumaStringArray(arr)
}

func (r *Runtime) objectOwnPropertySymbols(obj ekuma.Value) []*Symbol {
	ctx := r.activeCtx()
	arr, err := r.helpers.ownPropSyms.Invoke(ctx, obj)
	if err != nil {
		return nil
	}
	lv, err := arr.Get(ctx, "length")
	if err != nil {
		return nil
	}
	n := lv.Int()
	out := make([]*Symbol, n)
	for i := 0; i < n; i++ {
		iv, err := arr.Index(ctx, i)
		if err == nil {
			out[i] = r.wrapSymbol(iv)
		}
	}
	return out
}

func (r *Runtime) ekumaStringArray(arr ekuma.Value) []string {
	ctx := r.activeCtx()
	lv, err := arr.Get(ctx, "length")
	if err != nil {
		return nil
	}
	n := lv.Int()
	out := make([]string, n)
	for i := 0; i < n; i++ {
		iv, err := arr.Index(ctx, i)
		if err == nil {
			out[i] = iv.String()
		}
	}
	return out
}

func (r *Runtime) defineDataProperty(obj, key ekuma.Value, value Value, writable, configurable, enumerable Flag) error {
	valEv := ekuma.Undefined()
	if value != nil {
		valEv = r.toEkuma(value)
	}
	err := obj.DefineDataProperty(r.activeCtx(), key, valEv, int(writable), int(configurable), int(enumerable))
	return r.convertEkumaError(err)
}

func (r *Runtime) defineAccessorProperty(obj, key ekuma.Value, getter, setter Value, configurable, enumerable Flag) error {
	getEv, setEv := ekuma.Undefined(), ekuma.Undefined()
	if getter != nil {
		getEv = r.toEkuma(getter)
	}
	if setter != nil {
		setEv = r.toEkuma(setter)
	}
	err := obj.DefineAccessorProperty(r.activeCtx(), key, getEv, setEv, getter != nil, setter != nil, int(configurable), int(enumerable))
	return r.convertEkumaError(err)
}

func (r *Runtime) getPrototype(obj ekuma.Value) *Object {
	v, err := obj.GetPrototype(r.activeCtx())
	if err != nil || v.IsNull() || v.IsUndefined() {
		return nil
	}
	return r.wrapObject(v)
}

func (r *Runtime) setPrototype(obj ekuma.Value, proto *Object) error {
	p := ekuma.Null()
	if proto != nil {
		p = r.toEkuma(proto)
	}
	err := obj.SetPrototype(r.activeCtx(), p)
	return r.convertEkumaError(err)
}

func (r *Runtime) ekumaToString(v ekuma.Value) string {
	res, err := r.helpers.toStr.Invoke(r.activeCtx(), v)
	if err != nil {
		return v.String()
	}
	return res.String()
}

func (r *Runtime) ekumaToFloat(v ekuma.Value) float64 {
	res, err := r.helpers.toNum.Invoke(r.activeCtx(), v)
	if err != nil {
		return math.NaN()
	}
	return res.Float()
}

func (r *Runtime) ekumaToInteger(v ekuma.Value) int64 {
	res, err := r.helpers.toInt.Invoke(r.activeCtx(), v)
	if err != nil {
		return 0
	}
	return int64(res.Float())
}

func (r *Runtime) toObjectFromEkuma(v ekuma.Value) *Object {
	res, err := r.helpers.toObj.Invoke(r.activeCtx(), v)
	if err != nil {
		panic(r.convertEkumaError(err))
	}
	return r.wrapObject(res)
}

func (r *Runtime) ekumaEquals(a, b ekuma.Value) bool {
	res, err := r.helpers.eq.Invoke(r.activeCtx(), a, b)
	return err == nil && res.Truthy()
}

func (r *Runtime) className(v ekuma.Value) string {
	res, err := r.helpers.className.Invoke(r.activeCtx(), v)
	if err != nil {
		return "Object"
	}
	return res.String()
}

func (r *Runtime) bridgeForeignObject(foreign *Object) *Object {
	if foreign == nil || foreign.runtime == nil || foreign.runtime == r {
		return foreign
	}
	if foreign.origin != nil {
		if foreign.origin.runtime == r {
			return foreign.origin
		}
		foreign = foreign.origin
	}
	if cached, ok := r.foreignBridges[foreign]; ok {
		return cached
	}
	var target *Object
	if foreign.ev.Type() == ekuma.TypeFunction {
		target = r.wrapObject(r.wrapGojaFunc(func(call FunctionCall) Value {
			fn, ok := AssertFunction(foreign)
			if !ok {
				panic(r.NewTypeError("foreign value is not callable"))
			}
			fArgs := make([]Value, len(call.Arguments))
			for i, a := range call.Arguments {
				fArgs[i] = r.translateValueTo(a, foreign.runtime)
			}
			fThis := r.translateValueTo(call.This, foreign.runtime)
			res, err := fn(fThis, fArgs...)
			if err != nil {
				panic(r.translateError(err))
			}
			return foreign.runtime.translateValueTo(res, r)
		}))
	} else {
		target = r.NewObject()
	}
	traps := &ProxyTrapConfig{
		GetPrototypeOf: func(t *Object) *Object {
			p := foreign.Prototype()
			if p == nil {
				return nil
			}
			return r.bridgeForeignObject(p)
		},
		Get: func(t *Object, prop string, receiver Value) Value {
			v := foreign.Get(prop)
			return foreign.runtime.translateValueTo(v, r)
		},
		GetSym: func(t *Object, sym *Symbol, receiver Value) Value {
			v := foreign.GetSymbol(sym)
			return foreign.runtime.translateValueTo(v, r)
		},
		Set: func(t *Object, prop string, val Value, receiver Value) bool {
			err := foreign.Set(prop, r.translateValueTo(val, foreign.runtime))
			return err == nil
		},
		Has: func(t *Object, prop string) bool {
			return foreign.runtime.hasProp(foreign.ev, prop)
		},
		DeleteProperty: func(t *Object, prop string) bool {
			return foreign.Delete(prop) == nil
		},
		OwnKeys: func(t *Object) *Object {
			names := foreign.GetOwnPropertyNames()
			arr := make([]interface{}, len(names))
			for i, k := range names {
				arr[i] = k
			}
			return r.NewArray(arr...)
		},
		Apply: func(t *Object, this Value, args []Value) Value {
			fn, ok := AssertFunction(foreign)
			if !ok {
				panic(r.NewTypeError("foreign value is not a function"))
			}
			fArgs := make([]Value, len(args))
			for i, a := range args {
				fArgs[i] = r.translateValueTo(a, foreign.runtime)
			}
			res, err := fn(r.translateValueTo(this, foreign.runtime), fArgs...)
			if err != nil {
				panic(r.translateError(err))
			}
			return foreign.runtime.translateValueTo(res, r)
		},
		Construct: func(t *Object, args []Value, newTarget *Object) *Object {
			ctor, ok := AssertConstructor(foreign)
			if !ok {
				panic(r.NewTypeError("foreign value is not a constructor"))
			}
			fArgs := make([]Value, len(args))
			for i, a := range args {
				fArgs[i] = r.translateValueTo(a, foreign.runtime)
			}
			res, err := ctor(nil, fArgs...)
			if err != nil {
				panic(r.translateError(err))
			}
			return r.bridgeForeignObject(res)
		},
	}
	p := r.NewProxy(target, traps)
	p.obj.goVal = foreign.goVal
	p.obj.origin = foreign
	r.foreignBridges[foreign] = p.obj
	return p.obj
}

func (r *Runtime) translateValueTo(v Value, dst *Runtime) Value {
	if v == nil || r == dst || dst == nil {
		return v
	}
	if obj, ok := v.(*Object); ok && obj != nil {
		if obj.runtime == dst {
			return obj
		}
		return dst.bridgeForeignObject(obj)
	}
	return v
}

func (r *Runtime) translateError(err error) Value {
	if ex, ok := err.(*Exception); ok && ex != nil && ex.val != nil {
		if obj, ok := ex.val.(*Object); ok && obj != nil && obj.runtime != r {
			return r.bridgeForeignObject(obj)
		}
		return ex.val
	}
	return r.NewGoError(err)
}

func (r *Runtime) isConstructor(ev ekuma.Value) bool {
	if r == nil || r.isUnusable() || ev.Type() != ekuma.TypeFunction {
		return false
	}
	return ev.IsConstructor()
}
