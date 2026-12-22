// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hajimehoshi/ekuma"
)

const deepFunctionProtoScript = `
	let p = Object.prototype;
	for (let i = 0; i < 66000; i++) {
		p = Object.create(p);
	}
	Object.setPrototypeOf(Function.prototype, p);
`

func TestContextFreeLazyBinaryInitDeepFunctionProto(t *testing.T) {
	// Produce a SharedDataBlock from a separate VM so target VMs keep FamilyBinary uninitialized.
	var srcVM ekuma.VM
	sabVal, err := runScript(t.Context(), &srcVM, "sab", `new SharedArrayBuffer(16)`)
	if err != nil {
		t.Fatalf("create SharedArrayBuffer: %v", err)
	}
	sharedBlock := sabVal.SharedDataBlock()

	cases := []struct {
		name string
		call func(vm *ekuma.VM, r *ekuma.Realm) ekuma.Value
	}{
		{
			name: "VM.NewArrayBuffer",
			call: func(vm *ekuma.VM, _ *ekuma.Realm) ekuma.Value {
				return vm.NewArrayBuffer(make([]byte, 16))
			},
		},
		{
			name: "Realm.NewArrayBuffer",
			call: func(_ *ekuma.VM, r *ekuma.Realm) ekuma.Value {
				return r.NewArrayBuffer(make([]byte, 16))
			},
		},
		{
			name: "VM.ValueOf_SharedDataBlock",
			call: func(vm *ekuma.VM, _ *ekuma.Realm) ekuma.Value {
				return vm.ValueOf(sharedBlock)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/MeasureVMPoll_and_InterruptVM", func(t *testing.T) {
			var vm ekuma.VM
			r := vm.NewRealm()
			// Install deep prototype chain on Function.prototype before FamilyBinary initializes.
			for _, target := range []*ekuma.Realm{vm.InitialRealm(), r} {
				sc, err := target.ParseScript(t.Context(), "deep-proto.js", deepFunctionProtoScript)
				if err != nil {
					t.Fatalf("ParseScript: %v", err)
				}
				if _, err := sc.Evaluate(t.Context()); err != nil {
					t.Fatalf("Evaluate deep proto: %v", err)
				}
			}

			cause := errors.New("pending interrupt")
			ekuma.InterruptVM(&vm, cause)
			var got ekuma.Value
			polls, _ := ekuma.MeasureVMPoll(&vm, 1, func() {
				got = tc.call(&vm, r)
			})
			if polls != 0 {
				t.Errorf("%s pollCount = %d, want 0", tc.name, polls)
			}
			if got.Type() != ekuma.TypeObject {
				t.Errorf("%s type = %v, want TypeObject", tc.name, got.Type())
			}
		})

		t.Run(tc.name+"/canceled_callback", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				r := vm.NewRealm()
				for _, target := range []*ekuma.Realm{vm.InitialRealm(), r} {
					sc, err := target.ParseScript(t.Context(), "deep-proto.js", deepFunctionProtoScript)
					if err != nil {
						t.Fatalf("ParseScript: %v", err)
					}
					if _, err := sc.Evaluate(t.Context()); err != nil {
						t.Fatalf("Evaluate deep proto: %v", err)
					}
				}

				cause := errors.New("canceled inside callback")
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)

				var gotType ekuma.Type
				var polls uint64
				cb := vm.FuncOf("trigger", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					cancel(cause)
					synctest.Wait()
					var v ekuma.Value
					polls, _ = ekuma.MeasureVMPoll(&vm, 0, func() {
						v = tc.call(&vm, r)
					})
					gotType = v.Type()
					return nil, nil
				})
				if err := vm.Global().Set(t.Context(), "trigger", cb); err != nil {
					t.Fatalf("Set trigger: %v", err)
				}

				_, err := runScript(ctx, &vm, "call-trigger.js", `try { trigger(); } catch (e) { "caught"; }`)
				if !errors.Is(err, cause) {
					t.Errorf("Evaluate err = %v, want %v", err, cause)
				}
				if polls != 0 {
					t.Errorf("%s inside canceled callback pollCount = %d, want 0", tc.name, polls)
				}
				if gotType != ekuma.TypeObject {
					t.Errorf("%s inside canceled callback type = %v, want TypeObject", tc.name, gotType)
				}
			})
		})
	}
}

func TestContextFreeAPIsNoPollUnderPendingInterrupt(t *testing.T) {
	var srcVM ekuma.VM
	sabVal, err := runScript(t.Context(), &srcVM, "sab", `new SharedArrayBuffer(8)`)
	if err != nil {
		t.Fatalf("create SharedArrayBuffer: %v", err)
	}
	sharedBlock := sabVal.SharedDataBlock()

	unboundScript, err := ekuma.ParseUnboundScript(t.Context(), "u.js", `1 + 2`)
	if err != nil {
		t.Fatalf("ParseUnboundScript: %v", err)
	}
	unboundModule, err := ekuma.ParseUnboundModule(t.Context(), "u.mjs", `export const x = 42;`)
	if err != nil {
		t.Fatalf("ParseUnboundModule: %v", err)
	}

	var vm ekuma.VM
	uint8Arr, err := runScript(t.Context(), &vm, "u8.js", `new Uint8Array(16)`)
	if err != nil {
		t.Fatalf("create Uint8Array: %v", err)
	}

	// Capture an unformatted thrown Error so ScriptError.Error exercises lazy stack formatting.
	_, thrownErr := runScript(t.Context(), &vm, "throw.js", `function boom() { throw new Error("kaboom"); } boom();`)
	scriptErr, ok := errors.AsType[*ekuma.ScriptError](thrownErr)
	if !ok || scriptErr == nil {
		t.Fatalf("expected *ScriptError, got %T (%v)", thrownErr, thrownErr)
	}

	// Build a nested slice and a map exercising array indices, named keys, __proto__, and colliding invalid UTF-8 keys.
	nestedSlice := make([]any, 256)
	for i := range nestedSlice {
		nestedSlice[i] = []any{i, "item-" + strconv.Itoa(i)}
	}
	testMap := map[string]any{
		"0":            "zero",
		"1":            1,
		"2":            2,
		"100000":       "sparse",
		"named":        "val",
		"__proto__":    "own-proto",
		"\x80":         "first",
		"\x81":         "second",
		"nested":       nestedSlice,
		"big":          new(big.Int).Lsh(big.NewInt(1), 200),
		"long":         strings.Repeat("a\xff", 40<<10),
		"sharedBuffer": sharedBlock,
	}

	var (
		mapVal       ekuma.Value
		realmVal     ekuma.Value
		vmPromise    ekuma.Value
		realmPromise ekuma.Value
		vmBuf        ekuma.Value
		realmBuf     ekuma.Value
		boundScript  *ekuma.Script
		boundModule  *ekuma.Module
		synthMod     *ekuma.Module
		defaultMod   *ekuma.Module
		strOut       string
		equalOut     bool
		copiedToJS   int
		copiedToGo   int
		errText      string
		promiseState ekuma.PromiseState
		valType      ekuma.Type
		setLocaleErr error
		r            *ekuma.Realm
	)

	cause := errors.New("pending interrupt")
	ekuma.InterruptVM(&vm, cause)
	polls, _ := ekuma.MeasureVMPoll(&vm, 1, func() {
		mapVal = vm.ValueOf(testMap)
		r = vm.NewRealm()
		realmVal = r.ValueOf(map[string]any{
			"a": 1,
			"0": 2,
		})
		vmPromise, _ = vm.NewPromise()
		realmPromise, _ = r.NewPromise()
		vmBuf = vm.NewArrayBuffer(make([]byte, 16))
		realmBuf = r.NewArrayBuffer(make([]byte, 16))
		copiedToJS = ekuma.CopyBytesToJS(uint8Arr, []byte{1, 2, 3, 4})
		dst := make([]byte, 4)
		copiedToGo = ekuma.CopyBytesToGo(dst, uint8Arr)
		vm.DetachArrayBuffer(vmBuf)
		boundScript = vm.BindScript(unboundScript)
		_ = r.BindScript(unboundScript)
		boundModule = vm.BindModule(unboundModule)
		_ = r.BindModule(unboundModule)
		synthMod = vm.NewSyntheticModule("synth", map[string]ekuma.Value{
			"a": vm.ValueOf(1),
		})
		defaultMod = r.NewDefaultExportSyntheticModule("def", r.ValueOf(2))
		setLocaleErr = vm.SetLocale("en-US")
		vm.SetTimeZone(time.UTC)
		strOut = mapVal.String()
		equalOut = mapVal.Equal(mapVal)
		valType = mapVal.Type()
		promiseState, _ = vmPromise.PromiseState()
		_ = promiseState.String()
		_ = valType.String()
		_ = realmPromise.Type()
		_ = realmBuf.Type()
		_ = realmVal.Type()
		errText = scriptErr.Error()
	})

	if polls != 0 {
		t.Errorf("context-free APIs recorded %d polls, want 0", polls)
	}
	if setLocaleErr != nil {
		t.Errorf("SetLocale: %v", setLocaleErr)
	}
	if copiedToJS != 4 || copiedToGo != 4 {
		t.Errorf("CopyBytesToJS=%d CopyBytesToGo=%d, want 4 and 4", copiedToJS, copiedToGo)
	}
	if !equalOut || strOut == "" || errText == "" {
		t.Errorf("Equal=%v String=%q ScriptError.Error=%q", equalOut, strOut, errText)
	}
	if promiseState != ekuma.PromisePending {
		t.Errorf("PromiseState = %v, want PromisePending", promiseState)
	}
	if boundScript == nil || boundModule == nil || synthMod == nil || defaultMod == nil {
		t.Errorf("expected non-nil bound/synthetic script and modules")
	}

	// Verify map conversion semantics on the resulting JS object.
	if err := vm.Global().Set(t.Context(), "m", mapVal); err != nil {
		t.Fatalf("Set m: %v", err)
	}
	check, err := runScript(t.Context(), &vm, "check-map.js", `
		(() => {
			if (Object.getPrototypeOf(m) !== Object.prototype) return "proto";
			if (!Object.hasOwn(m, "__proto__")) return "hasOwn(__proto__)";
			if (m["__proto__"] !== "own-proto") return "__proto__=" + m["__proto__"];
			if (m[0] !== "zero") return "m[0]=" + m[0];
			if (m[1] !== 1) return "m[1]=" + m[1];
			if (m[2] !== 2) return "m[2]=" + m[2];
			if (m[100000] !== "sparse") return "m[100000]=" + m[100000];
			if (m.named !== "val") return "m.named=" + m.named;
			if (m["\uFFFD"] !== "second") return "m[FFFD]=" + m["\uFFFD"];
			if (m.nested.length !== 256) return "nested.length=" + m.nested.length;
			if (m.nested[255][1] !== "item-255") return "nested[255]=" + m.nested[255][1];
			if (!(m.sharedBuffer instanceof SharedArrayBuffer)) return "sharedBuffer";
			return "ok";
		})()
	`)
	if err != nil {
		t.Fatalf("check-map.js: %v", err)
	}
	if got := check.String(); got != "ok" {
		t.Errorf("map conversion semantics check = %q, want ok", got)
	}
}

func TestUnusableVMInspection(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	r := vm.NewRealm()
	s, err := r.ParseScript(ctx, "s", "42")
	if err != nil {
		t.Fatal(err)
	}
	m := r.NewSyntheticModule("m", nil)
	p, res := r.NewPromise()
	obj := r.Global()
	str := vm.ValueOf("abc")
	n := vm.ValueOf(42)
	b := vm.ValueOf(true)
	bigint := vm.ValueOf(big.NewInt(123))
	sab, err := runScript(ctx, &vm, "sab", "new SharedArrayBuffer(4)")
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := runScript(ctx, &vm, "bytes", "new Uint8Array(1)")
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("host failure")
	f := vm.FuncOf("fail", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		return nil, cause
	})
	_, err = f.Invoke(ctx)
	ex, ok := errors.AsType[*ekuma.ScriptError](err)
	if !ok {
		t.Fatalf("Invoke: got %v, want ScriptError", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Evaluate(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Evaluate: got %v, want context.Canceled", err)
	}

	checkUnusable(t, func() { vm.NewRealm() })
	checkUnusable(t, func() { r.NewArrayBuffer(nil) })
	checkUnusable(t, func() { r.BindModule(nil) })
	checkUnusable(t, func() { r.BindScript(nil) })
	checkUnusable(t, func() { r.NewDefaultExportSyntheticModule("m", obj) })
	checkUnusable(t, func() { s.Evaluate(ctx) })
	checkUnusable(t, func() { m.Link(ctx) })
	checkUnusable(t, func() { res.Reject(ctx, nil) })
	checkUnusable(t, func() { obj.Invoke(canceled) })
	checkUnusable(t, func() { obj.InstanceOf(ctx, ekuma.Undefined()) })
	checkUnusable(t, func() { str.Get(ctx, "length") })

	if m.Name() != "m" || obj.Type() != ekuma.TypeObject || !obj.Equal(obj) || !obj.Truthy() || obj.IsUndefined() || obj.IsNull() {
		t.Error("module or object inspection failed")
	}
	if str.String() != "abc" || n.IsNaN() || n.Int() != 42 || n.Float() != 42 || !b.Bool() || bigint.BigInt().Int64() != 123 {
		t.Error("primitive inspection failed")
	}
	obj.SetHostData(42)
	if obj.HostData() != 42 || sab.SharedDataBlock() == nil {
		t.Error("host data or shared block unavailable")
	}
	if state, _ := p.PromiseState(); !p.IsPromise() || state != ekuma.PromisePending {
		t.Errorf("promise state = %v, want pending", state)
	}
	var dst [1]byte
	if ekuma.CopyBytesToJS(bytes, []byte{7}) != 1 || ekuma.CopyBytesToGo(dst[:], bytes) != 1 || dst[0] != 7 {
		t.Error("byte copy failed")
	}
	_ = ex.Error()
	if !errors.Is(ex.Unwrap(), cause) {
		t.Errorf("script error lost its cause: %v", ex)
	}
}

func TestConcurrentValueStringAndScriptError(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()

	// Prepend repeatedly to exercise DequeBuf.
	revVal, err := runScript(ctx, &vm, "rev.js", `
		let s = "tail";
		for (let i = 0; i < 40; i++) {
			s = "p" + s;
		}
		s;
	`)
	if err != nil {
		t.Fatal(err)
	}
	wantRev := strings.Repeat("p", 40) + "tail"

	// Build an Error whose lazy stack has not been materialized yet.
	errVal, err := runScript(ctx, &vm, "err.js", `
		function makeErr() { return new Error("boom"); }
		makeErr();
	`)
	if err != nil {
		t.Fatal(err)
	}

	// Use a string built by repeated prepends as the error message.
	revMsgObj, err := runScript(ctx, &vm, "revmsg.js", `
		(() => {
			let s = "end";
			for (let i = 0; i < 40; i++) {
				s = "m" + s;
			}
			return { message: s };
		})();
	`)
	if err != nil {
		t.Fatal(err)
	}
	wantRevMsg := strings.Repeat("m", 40) + "end"

	// Engine-returned ScriptError from throwing an Error.
	_, thrownErr := runScript(ctx, &vm, "throw.js", `
		function boom() { throw new TypeError("kaboom"); }
		boom();
	`)
	thrownSE, ok := errors.AsType[*ekuma.ScriptError](thrownErr)
	if !ok {
		t.Fatalf("got %T (%v), want *ekuma.ScriptError", thrownErr, thrownErr)
	}

	userSE := &ekuma.ScriptError{
		Value: errVal,
	}
	revMsgSE := &ekuma.ScriptError{
		Value: revMsgObj,
	}

	const goroutines = 8
	var userMsgs [goroutines]string
	var thrownMsgs [goroutines]string
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := range goroutines {
		go func(idx int) {
			defer wg.Done()
			if got := revVal.String(); got != wantRev {
				t.Errorf("revVal.String() = %q, want %q", got, wantRev)
			}
			userMsgs[idx] = userSE.Error()
			if got := revMsgSE.Error(); got != wantRevMsg {
				t.Errorf("revMsgSE.Error() = %q, want %q", got, wantRevMsg)
			}
			thrownMsgs[idx] = thrownSE.Error()
		}(i)
	}
	wg.Wait()
	if userMsgs[0] == "" {
		t.Error("userSE.Error() returned empty string")
	}
	if thrownMsgs[0] == "" {
		t.Error("thrownSE.Error() returned empty string")
	}
	for i := 1; i < goroutines; i++ {
		if userMsgs[i] != userMsgs[0] {
			t.Errorf("userSE.Error() goroutine %d = %q, want %q", i, userMsgs[i], userMsgs[0])
		}
		if thrownMsgs[i] != thrownMsgs[0] {
			t.Errorf("thrownSE.Error() goroutine %d = %q, want %q", i, thrownMsgs[i], thrownMsgs[0])
		}
	}
}

func TestScriptErrorConcurrentVMReuseAndCache(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()

	_, err := runScript(ctx, &vm, "throw.js", `
		globalThis.thrownErr = new Error("original");
		throw globalThis.thrownErr;
	`)
	se, ok := errors.AsType[*ekuma.ScriptError](err)
	if !ok {
		t.Fatalf("got %T (%v), want *ekuma.ScriptError", err, err)
	}

	_, objErr := runScript(ctx, &vm, "throwobj.js", `
		globalThis.thrownObj = { message: "plain-original" };
		throw globalThis.thrownObj;
	`)
	objSE, ok := errors.AsType[*ekuma.ScriptError](objErr)
	if !ok {
		t.Fatalf("got %T (%v), want *ekuma.ScriptError", objErr, objErr)
	}

	sentinel := errors.New("sentinel host error")
	failFn := vm.FuncOf("fail", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		return nil, sentinel
	})
	if err := vm.Global().Set(ctx, "fail", failFn); err != nil {
		t.Fatalf("Set fail: %v", err)
	}

	_, goErr := runScript(ctx, &vm, "throwgoerr.js", `
		try {
			fail();
		} catch (e) {
			globalThis.goErr = e;
			throw e;
		}
	`)
	goSE, ok := errors.AsType[*ekuma.ScriptError](goErr)
	if !ok {
		t.Fatalf("got %T (%v), want *ekuma.ScriptError", goErr, goErr)
	}

	_, customStackErr := runScript(ctx, &vm, "throwcustomstack.js", `
		try {
			fail();
		} catch (e) {
			e.stack = "custom-stack";
			globalThis.customStackGoErr = e;
			throw e;
		}
	`)
	customStackSE, ok := errors.AsType[*ekuma.ScriptError](customStackErr)
	if !ok {
		t.Fatalf("got %T (%v), want *ekuma.ScriptError", customStackErr, customStackErr)
	}

	const goroutines = 8
	var errMsgs [goroutines]string
	var objMsgs [goroutines]string
	var goErrMsgs [goroutines]string
	var customStackMsgs [goroutines]string
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := range goroutines {
		go func(idx int) {
			defer wg.Done()
			<-start
			for range 20 {
				errMsgs[idx] = se.Error()
				objMsgs[idx] = objSE.Error()
				goErrMsgs[idx] = goSE.Error()
				customStackMsgs[idx] = customStackSE.Error()
				if se.Unwrap() != nil {
					t.Errorf("se.Unwrap() = %v, want nil", se.Unwrap())
				}
				if !errors.Is(goSE, sentinel) || goSE.Unwrap() != sentinel {
					t.Errorf("goSE.Unwrap() = %v, want %v", goSE.Unwrap(), sentinel)
				}
				if !errors.Is(customStackSE, sentinel) || customStackSE.Unwrap() != sentinel {
					t.Errorf("customStackSE.Unwrap() = %v, want %v", customStackSE.Unwrap(), sentinel)
				}
			}
		}(i)
	}

	close(start)
	// Promote o.ext to *objectMeta and mutate the thrown objects on the VM goroutine while
	// background goroutines call Error() and Unwrap().
	customStackSE.Value.SetHostData("host-data")
	if _, err := runScript(ctx, &vm, "mutate.js", `
		const wm = new WeakMap();
		wm.set(globalThis.thrownErr, 1);
		wm.set(globalThis.goErr, 1);
		wm.set(globalThis.customStackGoErr, 1);
		Object.create(globalThis.thrownErr);
		Object.create(globalThis.goErr);
		Object.create(globalThis.customStackGoErr);
		for (let i = 0; i < 64; i++) {
			globalThis.thrownErr.stack = "overwritten-" + i;
			globalThis.thrownErr.message = "mutated-" + i;
			globalThis.thrownErr["extra" + i] = i;
			globalThis.thrownObj.stack = "obj-stack-" + i;
			globalThis.thrownObj.message = "obj-mutated-" + i;
			globalThis.thrownObj["extra" + i] = i;
			globalThis.goErr.stack = "goerr-stack-" + i;
			globalThis.goErr.message = "goerr-mutated-" + i;
			globalThis.goErr["extra" + i] = i;
			globalThis.customStackGoErr.stack = "custom-overwritten-" + i;
			globalThis.customStackGoErr["extra" + i] = i;
		}
	`); err != nil {
		t.Fatalf("mutate: %v", err)
	}
	goSE.Value.SetHostData("host-data")
	wg.Wait()

	if errMsgs[0] == "" {
		t.Error("se.Error() returned empty string")
	}
	if objMsgs[0] != "plain-original" {
		t.Errorf("objSE.Error() = %q, want %q", objMsgs[0], "plain-original")
	}
	if goErrMsgs[0] == "" {
		t.Error("goSE.Error() returned empty string")
	}
	if customStackMsgs[0] == "" {
		t.Error("customStackSE.Error() returned empty string")
	}
	for i := 1; i < goroutines; i++ {
		if errMsgs[i] != errMsgs[0] {
			t.Errorf("se.Error() goroutine %d = %q, want %q", i, errMsgs[i], errMsgs[0])
		}
		if objMsgs[i] != objMsgs[0] {
			t.Errorf("objSE.Error() goroutine %d = %q, want %q", i, objMsgs[i], objMsgs[0])
		}
		if goErrMsgs[i] != goErrMsgs[0] {
			t.Errorf("goSE.Error() goroutine %d = %q, want %q", i, goErrMsgs[i], goErrMsgs[0])
		}
		if customStackMsgs[i] != customStackMsgs[0] {
			t.Errorf("customStackSE.Error() goroutine %d = %q, want %q", i, customStackMsgs[i], customStackMsgs[0])
		}
	}

	// User-constructed ScriptError literals continue to unwrap Go errors.
	userGoSE := &ekuma.ScriptError{
		Value: goSE.Value,
	}
	if !errors.Is(userGoSE, sentinel) {
		t.Errorf("user-constructed ScriptError.Unwrap() = %v, want %v", userGoSE.Unwrap(), sentinel)
	}

	// Copying a ScriptError value shares the cached error safely.
	seCopy := *se
	if got := seCopy.Error(); got != errMsgs[0] {
		t.Errorf("seCopy.Error() = %q, want %q", got, errMsgs[0])
	}

	// Repeated Error() calls return the cached string without allocating.
	if allocs := testing.AllocsPerRun(100, func() {
		_ = se.Error()
	}); allocs != 0 {
		t.Errorf("cached ScriptError.Error() allocs = %v, want 0", allocs)
	}
}
