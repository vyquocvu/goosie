// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma

import (
	"context"
	"errors"
	"math/rand/v2"
	"reflect"
	"runtime/metrics"
	"time"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xerrors"
)

// SetUnobservedClock installs now directly on the engine without VM context-cancellation checks,
// for testing cancellation paths that return without polling.
func SetUnobservedClock(vm *VM, now func() time.Time) {
	vm.initIfNeeded()
	vm.e.SetClock(now)
}

// SetUnobservedRandomSource installs src directly on the engine without VM context-cancellation
// checks, for testing cancellation paths that return without polling.
func SetUnobservedRandomSource(vm *VM, src rand.Source) {
	vm.initIfNeeded()
	vm.e.SetRandomSource(src)
}

func RunBeforeEntry(ctx context.Context, vm *VM, f func()) {
	vm.initIfNeeded()
	vm.run(ctx, vm.hostContext(), func() (value.Value, error) {
		f()
		return value.Undefined, nil
	})
}

// InvokeInRealm calls f with r as the entered realm.
func InvokeInRealm(ctx context.Context, r *Realm, f Value) error {
	cx := r.context()
	r.vm.acceptValue(f)
	if f.Type() != TypeFunction {
		return &ValueError{
			Method: "Value.Invoke",
			Type:   f.Type(),
		}
	}
	_, err := r.vm.run(ctx, cx, func() (value.Value, error) {
		return cx.HostCall(f.value, value.Undefined, nil)
	})
	return err
}

// SetExceptionReporter installs the shell's uncaught exception handler in r.
func SetExceptionReporter(r *Realm, report Value) {
	cx := r.cx
	r.in(func() {
		key := value.NamedKey(cx.Key(value.KeyToString))
		objectToString := cx.Get(r.cx.Intrinsic(value.IntrinsicObjectPrototype), key)
		errorToString := cx.Get(r.cx.Intrinsic(value.IntrinsicErrorPrototype), key)
		cx.SetExceptionReporter(func(thrown value.Value, loc engine.ExceptionLocation) {
			var source value.Value
			if loc.File != "" {
				source = cx.StringFromGo(loc.File)
			}
			description := cx.ExceptionDescription(thrown, objectToString, errorToString)
			cx.Call(report.value.Object(), value.Undefined, thrown, source,
				value.Number(float64(loc.Line)), value.Number(float64(max(loc.Column, 1))), description, cx.NewString(loc.SourceLine))
		})
	})
}

// CallScript evaluates s from a running shell function.
func CallScript(s *Script) Value {
	return s.vm.fromEngine(s.realm.cx, s.s.CallScript())
}

// EvaluateScriptTask reports whether s completed normally before its job checkpoint.
func EvaluateScriptTask(ctx context.Context, s *Script) (bool, error) {
	_, completed, err := s.evaluate(ctx)
	return completed, err
}

// RequestInterrupt schedules an interruption and returns the function that withdraws it.
func RequestInterrupt(r *Realm, cause error) func() {
	var req interruptRequest
	r.vm.interrupts.request(r.vm.e, &req, cause)
	return func() { r.vm.interrupts.release(r.vm.e, &req) }
}

// InterruptNow interrupts the running JavaScript call with cause.
func InterruptNow(r *Realm, cause error) {
	withdraw := RequestInterrupt(r, cause)
	defer withdraw()
	r.cx.Poll()
}

// SetRealmExtension sets a per-VM callback invoked after standard built-ins are installed in
// each realm of vm, and runs it immediately on vm's initial realm.
func SetRealmExtension(vm *VM, install func(*engine.ExecutionContext)) {
	vm.initIfNeeded()
	vm.e.SetRealmExtension(install)
	if install != nil {
		cx := vm.initialRealm.cx
		cx.RunBuiltinInstall(func() {
			install(cx)
		})
	}
}

// DeferUnhandledRejections postpones rejection reports until TakeUnhandledRejection.
func DeferUnhandledRejections(vm *VM) {
	vm.initIfNeeded()
	vm.e.DeferUnhandledRejections()
}

// TakeUnhandledRejection returns the first deferred rejection still unhandled, if any.
func TakeUnhandledRejection(vm *VM) error {
	reason, ok := vm.e.TakeUnhandledRejection()
	if !ok {
		return nil
	}
	return &ScriptError{
		Value: vm.fromEngine(nil, reason),
	}
}

// SharedDataBlockWaiterListLen returns the number of byte indices currently holding
// waiter lists on b.
func SharedDataBlockWaiterListLen(b *SharedDataBlock) int {
	b.b.Lock()
	defer b.b.Unlock()
	if l, ok := b.b.WaiterLists().(interface{ Len() int }); ok {
		return l.Len()
	}
	return 0
}

// IsEnteredRealm reports whether r is the VM's entered realm.
// Promise jobs record an entered realm only in VMs with multiple realms or global proxies.
func IsEnteredRealm(r *Realm) bool {
	return r.cx.IsEnteredRealm()
}

// ObjectCreationRealm returns the host realm of the object or string v, or nil if it has none.
func ObjectCreationRealm(v Value) *Realm {
	if v.value.IsString() {
		return v.realm
	}
	cx := engine.ValueCreationContext(v.value)
	if cx == nil {
		return nil
	}
	host, _ := cx.RealmHostDefined().(*Realm)
	return host
}

// ParseScriptValue parses the JavaScript string src as a script of r.
func ParseScriptValue(ctx context.Context, r *Realm, name string, src Value) (*Script, error) {
	return r.parseScript(ctx, name, src.value.String())
}

// ParseConservativeScript is [Realm.ParseScript] without the compiler's assignment shortcuts.
func ParseConservativeScript(ctx context.Context, r *Realm, name, src string) (*Script, error) {
	// The ordinary path makes the errors of an invalid script.
	if _, err := r.ParseScript(ctx, name, src); err != nil {
		return nil, err
	}
	prog, err := parser.ParseScript(wtf8.FromValidUTF8(nil, src), parser.Options{})
	if err != nil {
		return nil, err
	}
	code, err := compiler.CompileConservativeScript(nil, prog, name)
	if err != nil {
		return nil, err
	}
	return &Script{
		vm:    r.vm,
		realm: r,
		s:     r.context().NewScript(code),
	}, nil
}

// InstallGlobalProxy installs a d8 global proxy in r, reusing the proxy of previous if supplied.
func InstallGlobalProxy(r *Realm, foreignView Value, previous *Realm, shareAccess bool) Value {
	var prev *engine.ExecutionContext
	if previous != nil {
		prev = previous.cx
	}
	var proxy value.Value
	r.in(func() {
		cx := r.cx
		proxy = cx.InstallGlobalProxy(foreignView.value.Object(), prev, shareAccess)
		cx.SetPrototypeOf(cx.GlobalObject().Object(), newV8GlobalPrototype(cx))
	})
	return r.vm.fromEngine(r.cx, proxy)
}

var nativeV8GlobalConstructor = engine.RegisterNative(v8GlobalConstructor)

func v8GlobalConstructor(cx *engine.ExecutionContext, this value.Value, _ []value.Value) value.Value {
	if target := cx.GetNewTarget(); target != nil {
		return value.ObjectValue(cx.NewObject(cx.GetPrototypeFromConstructor(target, value.IntrinsicObjectPrototype)))
	}
	if this.IsNullish() {
		return cx.GetV(cx.GlobalObject(), cx.Intern("globalThis"))
	}
	return value.ObjectValue(cx.ToObject(this))
}

func newV8GlobalPrototype(cx *engine.ExecutionContext) *value.Object {
	proto := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	ctor := cx.NewNativeConstructor("", 0, nativeV8GlobalConstructor)
	cx.Define(ctor, cx.Key(value.KeyPrototype), value.ObjectValue(proto), value.FlagWritable)
	cx.Define(proto, cx.Key(value.KeyConstructor), value.ObjectValue(ctor), value.FlagsHidden)
	return proto
}

// NewRealmShared provides operations to install and update Realm.shared in vm.
func NewRealmShared(vm *VM) Value {
	vm.initIfNeeded()
	key := vm.hostContext().Intern("shared")
	propKey := vm.hostContext().KeyOfString("shared")
	var shared value.Value
	targets := map[*value.Object]uint8{}
	install := func(_ context.Context, _ Value, args []Value) (any, error) {
		target := args[0].value.Object()
		vm.hostContext().Define(target, key, shared, value.FlagsData)
		targets[target] = value.FlagsData
		return Undefined(), nil
	}
	changed := func(_ context.Context, _ Value, args []Value) (any, error) {
		target := args[0].value.Object()
		if _, linked := targets[target]; !linked {
			return Undefined(), nil
		}
		d, ok := vm.hostContext().GetOwnProperty(target, propKey)
		if !ok || d.IsAccessor() {
			delete(targets, target)
			return Undefined(), nil
		}
		var flags uint8
		if d.Writable() {
			flags |= value.FlagWritable
		}
		if d.Enumerable() {
			flags |= value.FlagEnumerable
		}
		if d.Configurable() {
			flags |= value.FlagConfigurable
		}
		targets[target] = flags
		if !value.SameValue(vm.hostContext(), shared, d.Value()) {
			shared = d.Value()
			// A frozen Realm still observes writes made through another realm.
			for other, flags := range targets {
				vm.hostContext().Define(other, key, shared, flags)
			}
		}
		return Undefined(), nil
	}
	return vm.ValueOf(map[string]any{
		"install": install,
		"changed": changed,
	})
}

// DetachGlobalProxy disconnects the global proxy installed in r.
func DetachGlobalProxy(r *Realm) {
	r.in(r.cx.DetachGlobalProxy)
}

// CanAccessReceiver reports whether r may use receiver in a checked host call.
func CanAccessReceiver(r *Realm, receiver Value) bool {
	var allowed bool
	r.in(func() {
		allowed = r.cx.CanAccessReceiver(receiver.value)
	})
	return allowed
}

// NewHTMLDDA returns an object of r with the [[IsHTMLDDA]] internal slot, which returns null when called.
func NewHTMLDDA(r *Realm) Value {
	var v value.Value
	r.in(func() {
		v = r.cx.NewHTMLDDA(func(*engine.ExecutionContext, value.Value, []value.Value) value.Value {
			return value.Null
		})
	})
	return r.vm.fromEngine(r.cx, v)
}

// AbstractModuleSource returns %AbstractModuleSource% of r.
func AbstractModuleSource(r *Realm) Value {
	return r.vm.fromEngine(r.cx, value.ObjectValue(r.cx.Intrinsic(value.IntrinsicAbstractModuleSource)))
}

// NewSourceModule returns a module of r whose only export is a default of undefined and
// whose module source is an instance of %AbstractModuleSource% named className.
func NewSourceModule(r *Realm, name, className string) *Module {
	m := r.NewDefaultExportSyntheticModule(name, Undefined())
	r.in(func() {
		cx := r.cx
		proto := cx.NewObject(r.cx.Intrinsic(value.IntrinsicAbstractModuleSourcePrototype))
		m.m.SetModuleSource(cx.NewModuleSourceObject(proto, className))
	})
	return m
}

func ArgumentStorage(vm *VM) (argsLen, callArgsLen int, cleared bool) {
	for _, v := range vm.args[len(vm.args):cap(vm.args)] {
		if !v.IsUndefined() {
			return len(vm.args), len(vm.callArgs), false
		}
	}
	for _, v := range vm.callArgs[len(vm.callArgs):cap(vm.callArgs)] {
		if !v.IsUndefined() {
			return len(vm.args), len(vm.callArgs), false
		}
	}
	return len(vm.args), len(vm.callArgs), true
}

// InternalFailureFunc returns a native function that fails with cause.
func InternalFailureFunc(vm *VM, cause error) Value {
	vm.initIfNeeded()
	return vm.fromEngine(vm.hostContext(), vm.hostContext().NewFunction("fail", func(*engine.ExecutionContext, value.Value, []value.Value) value.Value {
		panic(&xerrors.InternalError{
			Op:  "test operation",
			Err: cause,
		})
	}))
}

// InterruptVM arms a pending engine interruption with cause on vm.
func InterruptVM(vm *VM, cause error) {
	vm.initIfNeeded()
	vm.e.Interrupt(cause)
}

// ErrPollBudgetExceeded is the interruption cause used when a test poll watchdog limit is reached.
var ErrPollBudgetExceeded = errors.New("ekuma: poll budget exceeded")

type metricsAllocCounter struct{}

func (metricsAllocCounter) AllocsBytes() uint64 {
	samples := [1]metrics.Sample{{Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(samples[:])
	if samples[0].Value.Kind() == metrics.KindUint64 {
		return samples[0].Value.Uint64()
	}
	return 0
}

// MeasureVMPoll runs fn while recording vm's poll count and maximum between-poll allocation gap.
// If limit > 0, vm is deterministically interrupted with ErrPollBudgetExceeded on the limit-th poll.
func MeasureVMPoll(vm *VM, limit uint64, fn func()) (pollCount, maxAllocGap uint64) {
	vm.initIfNeeded()
	return vm.e.RunWithPollWatchdog(limit, ErrPollBudgetExceeded, metricsAllocCounter{}, fn)
}

// in runs f with r as the current realm of its VM.
func (r *Realm) in(f func()) {
	r.context().Run(f)
}

func (r *Realm) parseScript(ctx context.Context, name string, src wtf8.String) (*Script, error) {
	r.checkInit()
	es, err := pollContext(ctx, r.vm, func(poller poll.Poller) (*engine.Script, error) {
		return r.cx.ParseScript(poller, name, src)
	})
	if err != nil {
		return nil, err
	}
	return &Script{
		vm:    r.vm,
		realm: r,
		s:     es,
	}, nil
}

// CopyVMForTest returns a shallow value copy of vm for testing copy detection without triggering
// go vet -copylocks.
func CopyVMForTest(vm *VM) *VM {
	dst := new(VM)
	reflect.ValueOf(dst).Elem().Set(reflect.ValueOf(vm).Elem())
	return dst
}

// SetParsePollHook installs a hook for each parse poll and returns a function that restores it.
func SetParsePollHook(hook func()) func() {
	var next *func()
	if hook != nil {
		next = &hook
	}
	prev := parsePollHook.Swap(next)
	return func() { parsePollHook.Store(prev) }
}

// MeasureParsePoll runs fn while recording parse/compile pollContext polls and maximum between-poll
// allocation gap. If limit > 0, ctx is cancelled with ErrPollBudgetExceeded on the limit-th poll.
func MeasureParsePoll(limit uint64, fn func(ctx context.Context)) (pollCount, maxAllocGap uint64) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	p := engine.NewWatchdogPoller(limit, metricsAllocCounter{})
	restore := SetParsePollHook(func() {
		p.Poll()
		if limit > 0 && p.Interrupted() {
			cancel(ErrPollBudgetExceeded)
		}
	})
	defer func() {
		restore()
		pollCount, maxAllocGap = p.Stop()
	}()
	fn(ctx)
	return
}

// SetMaxValueSliceLenForTest overrides the maximum dense []value.Value length and returns the
// previous value.
func SetMaxValueSliceLenForTest(n int64) int64 {
	return value.SetMaxValueSliceLen(n)
}

// ArgsCap returns the capacity of vm.args.
func ArgsCap(vm *VM) int {
	return cap(vm.args)
}

// CallArgsCap returns the capacity of vm.callArgs.
func CallArgsCap(vm *VM) int {
	return cap(vm.callArgs)
}

// ArrayBufferBytes returns the backing byte slice of the ArrayBuffer v.
func ArrayBufferBytes(v Value) []byte {
	return value.ArrayBufferData(v.value).Bytes()
}

// RawStringData returns the backing byte pointer of the internal string storage of v,
// or nil if v is empty or a packed short string.
func RawStringData(v Value) *byte {
	if value.IsShortString(v.value) {
		return nil
	}
	s := string(v.value.String())
	if len(s) == 0 {
		return nil
	}
	return unsafe.StringData(s)
}

// StringsAlias reports whether sub's underlying string bytes fall within big's backing byte array.
func StringsAlias(big, sub Value) bool {
	if value.IsShortString(big.value) || value.IsShortString(sub.value) {
		return false
	}
	p := string(big.value.String())
	c := string(sub.value.String())
	if len(p) == 0 || len(c) == 0 {
		return false
	}
	pBase := uintptr(unsafe.Pointer(unsafe.StringData(p)))
	cBase := uintptr(unsafe.Pointer(unsafe.StringData(c)))
	return cBase >= pBase && cBase+uintptr(len(c)) <= pBase+uintptr(len(p))
}

// CheckStringInvariants checks internal string storage invariants on v under -tags=ekumavalidate.
func CheckStringInvariants(v Value) {
	value.CheckStringInvariants(v.value)
}
