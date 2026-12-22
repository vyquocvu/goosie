// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma"
)

func TestWave3AInterpreterAndBuiltins(t *testing.T) {
	vm := &ekuma.VM{}
	ctx := context.Background()

	// LeafThisPropIndex on packed int32 and float64 arrays, plus fallthrough on miss.
	res, err := evalScript(ctx, vm, `
		class Box {
			constructor(a) { this.a = a; }
			at(i) { return this.a[i]; }
		}
		const ints = [];
		for (let i = 0; i < 200; i++) ints.push(i * 2);
		const nums = [];
		for (let i = 0; i < 40; i++) nums.push(i + 0.5);
		const b1 = new Box(ints);
		const b2 = new Box(nums);
		let sum = 0;
		for (let i = 0; i < 50; i++) {
			sum += b1.at(i) + b2.at(i % 40);
		}
		// Trigger a shape miss on LeafThisPropIndex (non-array).
		const b3 = new Box({ 0: 7 });
		sum + b3.at(0);
	`)
	if err != nil {
		t.Fatalf("leaf test failed: %v", err)
	}
	if res.Float() != 3307 {
		t.Errorf("leaf sum = %v, want 3307", res.Float())
	}

	// OpSetIndex and OpSetIndexInt with Float64/Float32 NaN, +-Infinity, and large floats.
	res, err = evalScript(ctx, vm, `
		const f64 = new Float64Array(4);
		const f32 = new Float32Array(4);
		f64[0] = NaN;
		f64[1] = Infinity;
		f64[2] = -Infinity;
		f64[3] = 1e100;
		for (let i = 0; i < 4; i++) {
			f32[i] = f64[i];
		}
		Number.isNaN(f64[0]) && f64[1] === Infinity && f64[2] === -Infinity && f64[3] === 1e100 &&
		Number.isNaN(f32[0]) && f32[1] === Infinity && f32[2] === -Infinity && f32[3] === Infinity;
	`)
	if err != nil {
		t.Fatalf("typed array float test failed: %v", err)
	}
	if !res.Bool() {
		t.Error("typed array float fast path produced wrong result")
	}

	// OpBitNot and KindString truthiness in OpNot, OpJumpIf, OpLoopIf.
	res, err = evalScript(ctx, vm, `
		let acc = 0;
		for (let i = 0; i < 20; i++) {
			acc += ~i;
		}
		let s = "abc";
		let steps = 0;
		do {
			steps++;
			s = s.slice(1);
		} while (s);
		acc === -210 && (!"") === true && (!"x") === false && steps === 3;
	`)
	if err != nil {
		t.Fatalf("ops test failed: %v", err)
	}
	if !res.Bool() {
		t.Error("OpBitNot or string truthiness check failed")
	}

	// CreateDynamicFunction cache hit.
	res, err = evalScript(ctx, vm, `
		const f1 = new Function("a", "b", "return a + b;");
		const f2 = new Function("a", "b", "return a + b;");
		f1 !== f2 && f1(2, 3) === 5 && f2(10, 20) === 30;
	`)
	if err != nil {
		t.Fatalf("dynamic function test failed: %v", err)
	}
	if !res.Bool() {
		t.Error("CreateDynamicFunction cache hit failed")
	}

	// Iterator.prototype.windows ring buffer wrap-around and allow-partial.
	res, err = evalScript(ctx, vm, `
		const w = [1, 2, 3, 4, 5].values().windows(3).toArray();
		const p = [1, 2].values().windows(4, "allow-partial").toArray();
		JSON.stringify(w) + "|" + JSON.stringify(p);
	`)
	if err != nil {
		t.Fatalf("windows test failed: %v", err)
	}
	if got, want := res.String(), "[[1,2,3],[2,3,4],[3,4,5]]|[[1,2]]"; got != want {
		t.Errorf("windows = %q, want %q", got, want)
	}
}

func TestReentrantRunAfterFuncDeduplicationAndCancellation(t *testing.T) {
	vm := &ekuma.VM{}
	cancelCause := errors.New("cancelled")
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	if err := vm.Global().Set(ctx, "reenter", vm.FuncOf("reenter", func(c context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		n := int(args[0].Float())
		if n == 0 {
			cancel(cancelCause)
			_, err := evalScript(c, vm, `for (let i = 0; i < 1e7; i++) {}`)
			return nil, err
		}
		_, err := evalScript(c, vm, `reenter(`+strings.Repeat("1+", n-1)+`0)`)
		return nil, err
	})); err != nil {
		t.Fatal(err)
	}

	_, err := evalScript(ctx, vm, `reenter(4)`)
	if !errors.Is(err, cancelCause) {
		t.Errorf("reentrant cancellation err = %v, want %v", err, cancelCause)
	}
}

func TestDeepValueOfCycleDetection(t *testing.T) {
	vm := &ekuma.VM{}

	// Deep non-cyclic chain (> 32 depth) of maps and slices.
	var node any = 42
	for i := range 60 {
		if i%2 == 0 {
			node = []any{node}
		} else {
			node = map[string]any{"next": node}
		}
	}
	v := vm.ValueOf(node)
	if v.Type() != ekuma.TypeObject {
		t.Fatal("expected deep ValueOf to return an object")
	}

	// Deep cyclic map (> 32 depth).
	rootMap := map[string]any{}
	curMap := rootMap
	for range 40 {
		next := map[string]any{}
		curMap["next"] = next
		curMap = next
	}
	curMap["cycle"] = rootMap
	panicked := false
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		_ = vm.ValueOf(rootMap)
	}()
	if !panicked {
		t.Error("expected deep cyclic map to panic")
	}

	// Deep cyclic slice (> 32 depth).
	rootSlice := make([]any, 1)
	curSlice := rootSlice
	for range 40 {
		next := make([]any, 1)
		curSlice[0] = next
		curSlice = next
	}
	curSlice[0] = rootSlice
	panicked = false
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		_ = vm.ValueOf(rootSlice)
	}()
	if !panicked {
		t.Error("expected deep cyclic slice to panic")
	}
}
