// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestBigIntBitwiseSizeLimit(t *testing.T) {
	const bits = 128
	cx := engine.NewExecutionContextWithBigIntResultLimit(bits)
	builtin.Install(cx)
	setup := fmt.Sprintf(`
		const x = BigInt.asUintN(%d, -1n);
		function throwsRangeError(f) {
			try { f(); } catch (e) { return e instanceof RangeError; }
			return false;
		}
	`, bits)
	if _, err := runScript(cx, "setup", setup); err != nil {
		t.Fatal(err)
	}
	for _, expr := range []string{
		`throwsRangeError(() => ~x)`,
		`throwsRangeError(() => x ^ -1n)`,
		`throwsRangeError(() => -x & -2n)`,
		`(-x | x) === -1n`,
	} {
		got, err := runScript(cx, "bitwise", expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
		} else if !heap.ToBoolean(got) {
			t.Errorf("%s is false", expr)
		}
	}
}

func TestBigIntArithmeticSizeLimit(t *testing.T) {
	cx := engine.NewExecutionContextWithBigIntResultLimit(128)
	builtin.Install(cx)
	if _, err := runScript(cx, "setup", `
		const max = BigInt.asUintN(128, -1n);
		const half = BigInt.asUintN(64, -1n);
		function throwsRangeError(f) {
			try { f(); } catch (e) { return e instanceof RangeError; }
			return false;
		}
	`); err != nil {
		t.Fatal(err)
	}
	for _, expr := range []string{
		`throwsRangeError(() => max + 1n)`,
		`throwsRangeError(() => -max - 1n)`,
		`throwsRangeError(() => max * 2n)`,
		`(half + 1n) * half === max - half`,
	} {
		got, err := runScript(cx, "arithmetic", expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
		} else if !heap.ToBoolean(got) {
			t.Errorf("%s is false", expr)
		}
	}
}

func TestBigIntSub64BitResultLimit(t *testing.T) {
	for _, tc := range []struct {
		bits  int64
		exprs []string
	}{
		{
			bits: 8,
			exprs: []string{
				// Addition (+)
				`add(200n, 55n) === 255n`,
				`add(-200n, -55n) === -255n`,
				`throwsRangeError(() => add(200n, 56n))`,
				`throwsRangeError(() => add(-200n, -56n))`,
				`addAssign(200n, 55n) === 255n`,
				`throwsRangeError(() => addAssign(200n, 56n))`,
				// Subtraction (-)
				`sub(200n, -55n) === 255n`,
				`sub(-200n, 55n) === -255n`,
				`sub(255n, 255n) === 0n`,
				`throwsRangeError(() => sub(200n, -56n))`,
				`throwsRangeError(() => sub(-200n, 56n))`,
				// Multiplication (*)
				`mul(15n, 17n) === 255n`,
				`mul(-15n, 17n) === -255n`,
				`mul(255n, 0n) === 0n`,
				`throwsRangeError(() => mul(16n, 16n))`,
				`throwsRangeError(() => mul(-16n, 16n))`,
				// Fused multiply-add (a * b + c)
				`mulAdd(15n, 16n, 15n) === 255n`,
				`mulAdd(-15n, 16n, -15n) === -255n`,
				`throwsRangeError(() => mulAdd(15n, 16n, 16n))`,
				`throwsRangeError(() => mulAdd(16n, 16n, -100n))`,
				// Unary negation and bitwise NOT
				`neg(255n) === -255n`,
				`neg(-255n) === 255n`,
				`bitNot(254n) === -255n`,
				`bitNot(-255n) === 254n`,
				`throwsRangeError(() => bitNot(255n))`,
				// Increment and decrement (local and upvalue)
				`inc(254n) === 255n`,
				`dec(-254n) === -255n`,
				`postInc(254n) === 255n`,
				`postDec(-254n) === -255n`,
				`incUpval(254n) === 255n`,
				`decUpval(-254n) === -255n`,
				`throwsRangeError(() => inc(255n))`,
				`throwsRangeError(() => dec(-255n))`,
				`throwsRangeError(() => postInc(255n))`,
				`throwsRangeError(() => postDec(-255n))`,
				`throwsRangeError(() => incUpval(255n))`,
				`throwsRangeError(() => decUpval(-255n))`,
				// Exponentiation, shifts, and bitwise binary operators
				`pow(2n, 7n) === 128n`,
				`throwsRangeError(() => pow(2n, 8n))`,
				`shl(1n, 7n) === 128n`,
				`throwsRangeError(() => shl(1n, 8n))`,
				`shr(1n, -7n) === 128n`,
				`shr(255n, 1n) === 127n`,
				`throwsRangeError(() => shr(1n, -8n))`,
				`bitXor(254n, -1n) === -255n`,
				`throwsRangeError(() => bitXor(255n, -1n))`,
				`throwsRangeError(() => bitAnd(-255n, -2n))`,
				`bitOr(-255n, 255n) === -1n`,
			},
		},
		{
			bits: 16,
			exprs: []string{
				`add(65534n, 1n) === 65535n`,
				`throwsRangeError(() => add(65535n, 1n))`,
				`sub(65535n, 0n) === 65535n`,
				`throwsRangeError(() => sub(-65535n, 1n))`,
				`mul(255n, 257n) === 65535n`,
				`throwsRangeError(() => mul(256n, 256n))`,
				`mulAdd(255n, 256n, 255n) === 65535n`,
				`throwsRangeError(() => mulAdd(255n, 256n, 256n))`,
				`throwsRangeError(() => mulAdd(256n, 256n, -1n))`,
				`throwsRangeError(() => bitNot(65535n))`,
				`throwsRangeError(() => inc(65535n))`,
				`throwsRangeError(() => dec(-65535n))`,
				`throwsRangeError(() => shl(1n, 16n))`,
				`throwsRangeError(() => pow(2n, 16n))`,
			},
		},
	} {
		t.Run(fmt.Sprintf("%d-bit", tc.bits), func(t *testing.T) {
			cx := engine.NewExecutionContextWithBigIntResultLimit(tc.bits)
			builtin.Install(cx)
			mulAddFn, err := runScript(cx, "setup", `
				function add(a, b) { return a + b; }
				function addAssign(a, b) { a += b; return a; }
				function sub(a, b) { return a - b; }
				function mul(a, b) { return a * b; }
				function mulAdd(a, b, c) { return a * b + c; }
				function neg(a) { return -a; }
				function bitNot(a) { return ~a; }
				function inc(a) { return ++a; }
				function dec(a) { return --a; }
				function postInc(a) { a++; return a; }
				function postDec(a) { a--; return a; }
				function incUpval(a) { return (() => ++a)(); }
				function decUpval(a) { return (() => --a)(); }
				function pow(a, b) { return a ** b; }
				function shl(a, b) { return a << b; }
				function shr(a, b) { return a >> b; }
				function bitXor(a, b) { return a ^ b; }
				function bitAnd(a, b) { return a & b; }
				function bitOr(a, b) { return a | b; }
				function throwsRangeError(f) {
					try { f(); } catch (e) { return e instanceof RangeError; }
					return false;
				}
				mulAdd;
			`)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(heap.ObjectFn(heap.ValueRawObject(mulAddFn)).Code().Code(), func(i bytecode.Instr) bool { return i.Op == bytecode.OpMulAdd }) {
				t.Fatal("expected mulAdd to compile with OpMulAdd")
			}
			for _, expr := range tc.exprs {
				got, err := runScript(cx, "sub64", expr)
				if err != nil {
					t.Errorf("%s: %v", expr, err)
				} else if !heap.ToBoolean(got) {
					t.Errorf("%s is false", expr)
				}
			}
		})
	}
}

func TestBigIntAsUintNSizeLimit(t *testing.T) {
	cx := engine.NewExecutionContextWithBigIntResultLimit(128)
	builtin.Install(cx)
	if _, err := runScript(cx, "setup", `
		function throwsRangeError(f) {
			try { f(); } catch (e) { return e instanceof RangeError; }
			return false;
		}
	`); err != nil {
		t.Fatal(err)
	}
	for _, expr := range []string{
		`BigInt.asUintN(128, -1n) === ((1n << 127n) - 1n) * 2n + 1n`,
		`throwsRangeError(() => BigInt.asUintN(129, -1n))`,
		`throwsRangeError(() => BigInt.asUintN(200, -5n))`,
		`BigInt.asUintN(129, 0n) === 0n`,
		`BigInt.asUintN(129, 1n) === 1n`,
		`BigInt.asIntN(128, -1n) === -1n`,
	} {
		got, err := runScript(cx, "asUintN-128", expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
		} else if !heap.ToBoolean(got) {
			t.Errorf("%s is false", expr)
		}
	}

	// Also verify sub-64-bit limits on both int64 and multi-word negative inputs.
	if _, err := runScript(cx, "setup-big-neg", `const bigNeg = -(1n << 100n) - 1n;`); err != nil {
		t.Fatal(err)
	}
	heap.SpaceSetMaxBigIntResultBits(engine.SpaceOf(cx), 32)
	for _, expr := range []string{
		`BigInt.asUintN(32, -1n) === 0xffffffffn`,
		`throwsRangeError(() => BigInt.asUintN(33, -1n))`,
		`throwsRangeError(() => BigInt.asUintN(64, -1n))`,
		`throwsRangeError(() => BigInt.asUintN(65, -1n))`,
		`BigInt.asUintN(32, bigNeg) === 0xffffffffn`,
		`throwsRangeError(() => BigInt.asUintN(33, bigNeg))`,
		`BigInt.asUintN(64, 1n) === 1n`,
	} {
		got, err := runScript(cx, "asUintN-32", expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
		} else if !heap.ToBoolean(got) {
			t.Errorf("%s is false", expr)
		}
	}
}

func TestBigIntNumberConversionSizeLimit(t *testing.T) {
	cx := engine.NewExecutionContextWithBigIntResultLimit(128)
	builtin.Install(cx)
	if _, err := runScript(cx, "setup", `
		function throwsRangeError(f) {
			try { f(); } catch (e) { return e instanceof RangeError; }
			return false;
		}
	`); err != nil {
		t.Fatal(err)
	}
	for _, expr := range []string{
		`throwsRangeError(() => BigInt(1e100))`,
		`throwsRangeError(() => BigInt(-1e100))`,
		`throwsRangeError(() => BigInt(2 ** 128))`,
		`BigInt(2 ** 127) === (1n << 127n)`,
		`BigInt(-(2 ** 127)) === -(1n << 127n)`,
		`BigInt.asIntN(200, -(1n << 100n)) === -(1n << 100n)`,
		`BigInt.asIntN(128, -(1n << 127n)) === -(1n << 127n)`,
	} {
		got, err := runScript(cx, "number-to-bigint", expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
		} else if !heap.ToBoolean(got) {
			t.Errorf("%s is false", expr)
		}
	}

	if _, err := runScript(cx, "setup-big", `const big = 1n << 100n;`); err != nil {
		t.Fatal(err)
	}
	heap.SpaceSetMaxBigIntResultBits(engine.SpaceOf(cx), 32)
	for _, expr := range []string{
		`BigInt(0xffffffff) === 0xffffffffn`,
		`throwsRangeError(() => BigInt(0x100000000))`,
		`throwsRangeError(() => BigInt(-0x100000000))`,
		`throwsRangeError(() => BigInt(1e100))`,
		`throwsRangeError(() => BigInt.asIntN(80, big))`,
		`BigInt.asIntN(200, big) === big`,
	} {
		got, err := runScript(cx, "number-to-bigint-32", expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
		} else if !heap.ToBoolean(got) {
			t.Errorf("%s is false", expr)
		}
	}
}

func TestBigIntResultStorageSize(t *testing.T) {
	cx := newTestContext(t)
	if _, err := runScript(cx, "setup", `var x = 1n << 65536n;`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		expr string
		want *big.Int
	}{
		{
			expr: `(x + (1n << 64n) + 5n) - x`,
			want: new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 64), big.NewInt(5)),
		},
		{
			expr: `x - (x + (1n << 1280n))`,
			want: new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 1280)),
		},
	} {
		got, err := runScript(cx, "difference", tc.expr)
		if err != nil {
			t.Errorf("%s: %v", tc.expr, err)
			continue
		}
		i := got.BigInt()
		if i.Cmp(tc.want) != 0 {
			t.Errorf("%s = %v, want %v", tc.expr, i, tc.want)
		}
		// The difference must not keep storage sized for its operands.
		if words := i.Bits(); cap(words) > 4*len(words) {
			t.Errorf("%s: a magnitude of %d words has a capacity of %d words", tc.expr, len(words), cap(words))
		}
	}
}

func TestBigIntMultiplyAddErrorPositions(t *testing.T) {
	cx := engine.NewExecutionContextWithBigIntResultLimit(128)
	builtin.Install(cx)
	const src = `(function(a, b, c) { return c + a * b; })`
	fn, err := runScript(cx, "multiply-add.js", src)
	if err != nil {
		t.Fatal(err)
	}
	code := heap.ObjectFn(heap.ValueRawObject(fn)).Code()
	pc := slices.IndexFunc(code.Code(), func(i bytecode.Instr) bool { return i.Op == bytecode.OpMulAdd })
	if pc < 0 {
		t.Fatal("expected a multiply followed by an add")
	}
	// Give each instruction a distinct source position so the reporter identifies its PC.
	mulPos, addPos := strings.IndexByte(src, '*'), strings.IndexByte(src, '+')
	code.Positions = []bytecode.Pos{
		{
			PC:     int32(pc),
			Offset: int32(mulPos),
		},
		{
			PC:     int32(pc + 1),
			Offset: int32(addPos),
		},
	}

	var loc engine.ExceptionLocation
	cx.SetExceptionReporter(func(thrown heap.Value, site engine.ExceptionLocation) {
		loc = site
		if cx.ProtoOf(heap.ValueRawObject(thrown)) != cx.Intrinsic(heap.IntrinsicRangeErrorPrototype) {
			t.Error("expected a RangeError")
		}
	})
	max, err := runScript(cx, "max.js", `BigInt.asUintN(128, -1n)`)
	if err != nil {
		t.Fatal(err)
	}
	minusMax, err := runScript(cx, "min.js", `-BigInt.asUintN(128, -1n)`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		limit  int64
		left   heap.Value
		factor int64
		addend heap.Value
		pos    int
	}{
		{
			name:   "product exceeds the limit even though the sum would fit",
			limit:  128,
			left:   max,
			factor: 2,
			addend: minusMax,
			pos:    mulPos,
		},
		{
			name:   "only the sum exceeds the limit",
			limit:  128,
			left:   max,
			factor: 1,
			addend: heap.BigIntFromInt64(1),
			pos:    addPos,
		},
		{
			name:   "int64 product exceeds a reduced limit",
			limit:  63,
			left:   heap.BigIntFromInt64(-1 << 62),
			factor: 2,
			addend: heap.BigIntFromInt64(1),
			pos:    mulPos,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc = engine.ExceptionLocation{}
			heap.SpaceSetMaxBigIntResultBits(engine.SpaceOf(cx), tc.limit)
			args := []heap.Value{tc.left, heap.BigIntFromInt64(tc.factor), tc.addend}
			if _, err := cx.HostCall(fn, heap.Undefined, args); err == nil {
				t.Error("expected a RangeError")
			}
			if loc.File != "multiply-add.js" || loc.Line != 1 || loc.Column != tc.pos+1 {
				t.Errorf("got throw site %+v, want multiply-add.js:1:%d", loc, tc.pos+1)
			}
		})
	}
}

func TestBigIntMultiplyAddInterrupt(t *testing.T) {
	cx := newTestContext(t)
	fn, err := runScript(cx, "multiply-add", `(function(interrupt, a, b, c) {
		interrupt();
		return a * b + c;
	})`)
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("stop before multiplication")
	interrupt := cx.NewFunction("interrupt", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		cx.Interrupt(cause)
		return heap.Undefined
	})
	args := []heap.Value{
		interrupt,
		heap.BigIntFromInt64(4_000_000_000),
		heap.BigIntFromInt64(5_000_000_000),
		heap.BigIntFromInt64(1),
	}
	if _, err := cx.HostCall(fn, heap.Undefined, args); !errors.Is(err, cause) {
		t.Errorf("got %v, want %v", err, cause)
	}
}

func TestBigIntAccumulationLimits(t *testing.T) {
	cx := engine.NewExecutionContextWithBigIntResultLimit(128)
	builtin.Install(cx)
	v, err := runScript(cx, "accumulation limits", `
		function cancel(max, half) {
			let sum = -max + 1n;
			for (let i = 0; i < 1; i++) {
				sum += -1n;
				try {
					sum += max * 2n;
					return "expected product overflow";
				} catch (e) {
					if (!(e instanceof RangeError) || sum !== -max) return "product overflow";
				}
				try {
					sum += -half * half;
					return "expected sum overflow";
				} catch (e) {
					if (!(e instanceof RangeError) || sum !== -max) return "sum overflow";
				}
				sum += max - half;
			}
			return sum;
		}
		cancel(BigInt.asUintN(128, -1n), 1n << 63n);
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := v.BigInt64(); !ok || got != -1<<63 {
		t.Errorf("got %s, want an inline -9223372036854775808n", cx.ToString(v))
	}
}

func BenchmarkCompareBigFloat(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	fn, err := runScript(cx, "cmp-bench", `(function(big, f) {
		let c = 0;
		for (let i = 0; i < 1000; i++) {
			if (big > f) c++;
		}
		return c;
	})`)
	if err != nil {
		b.Fatal(err)
	}
	huge, err := runScript(cx, "huge", `1n << 2000n`)
	if err != nil {
		b.Fatal(err)
	}
	cases := []struct {
		name string
		f    float64
	}{
		{"huge_vs_float", 1.5},
		{"huge_vs_neg", -1.5},
		{"huge_vs_frac", 0.25},
		{"huge_vs_max", 1.7976931348623157e+308},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			args := []heap.Value{huge, heap.Number(tc.f)}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := cx.HostCall(fn, heap.Undefined, args); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestBigIntConversionAndBufferLimits(t *testing.T) {
	cx := newTestContext(t)
	if _, err := runScript(cx, "init", `
		const a = new BigInt64Array([-256n, -255n]);
		const u = new BigUint64Array(new SharedArrayBuffer(8));
		u[0] = 0xffffffffffffffffn;
		function range(f) {
			try { f(); } catch(e) { return e instanceof RangeError; }
			return false;
		}
	`); err != nil {
		t.Fatal(err)
	}
	heap.SpaceSetMaxBigIntResultBits(engine.SpaceOf(cx), 8)
	for _, expr := range []string{
		`range(() => BigInt("256"))`,
		`range(() => BigInt("0x10000000000000000"))`,
		`BigInt("-255") === a[1]`,
		`255n < "999999999999999999999" && "-256" < -255n`,
		`!(255n < "999999999999999999x")`,
		`0xABCn == "0x0abc" && "-999" < -900n && 900n > "899"`,
		`range(() => a[0])`,
		`range(() => a.values().next())`,
		`range(() => new DataView(a.buffer).getBigInt64(0,true))`,
		`range(() => u[0])`,
		`range(() => Atomics.load(u,0))`,
		`range(() => Atomics.exchange(u,0,1n)) && u[0] === 1n`,
	} {
		if v, err := runScript(cx, "limit", expr); err != nil || !heap.ToBoolean(v) {
			t.Errorf("%s: got %v, %v", expr, v, err)
		}
	}
	heap.SpaceSetMaxBigIntResultBits(engine.SpaceOf(cx), 0)
	if v, err := runScript(cx, "zero", `range(() => BigInt(true)) && BigInt(false) === 0n`); err != nil || !heap.ToBoolean(v) {
		t.Errorf("zero-bit boolean conversion: %v, %v", v, err)
	}
}

func TestLargeLinearBigInt(t *testing.T) {
	cx := engine.NewExecutionContextWithBigIntResultLimit(1 << 25)
	builtin.Install(cx)
	x := new(big.Int).Lsh(big.NewInt(-1), 1<<23)
	y := new(big.Int).Sub(big.NewInt(3), x)
	for _, op := range bigIntOperators {
		b := y
		switch op.expr {
		case "x + y", "x - y", "x & y", "x | y", "x ^ y", "-x", "~x":
		case "x << y", "x >> y":
			b = big.NewInt(67)
		default:
			continue
		}
		fn, err := runScript(cx, "large", "(function(x,y){return "+op.expr+"})")
		if err != nil {
			t.Fatal(err)
		}
		var got heap.Value
		p := engine.PollerOf(cx)
		heap.PollerStartPollWatchdog(p, 0, nil)
		cx.Run(func() {
			got = cx.Call(fn.Object(), heap.Undefined, heap.NewBigInt(nil, x), heap.NewBigInt(nil, b))
		})
		count, _ := heap.PollerStopPollWatchdog(p)
		if count < 2 {
			t.Errorf("%s polled %d times, want at least 2", op.expr, count)
		}
		if got.BigInt().Cmp(op.want(x, b)) != 0 {
			t.Errorf("%s differs from math/big", op.expr)
		}
	}
}
