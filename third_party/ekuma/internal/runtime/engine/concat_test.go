// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// newTail returns a string built by appends, which is the tail of its builder, and its contents.
func newTail(t *testing.T, cx *engine.ExecutionContext) (heap.Value, wtf8.String) {
	t.Helper()
	acc := cx.NewString("")
	var want wtf8.String
	for range 64 {
		acc = cx.Concat(acc, cx.NewString("ab"))
		want += "ab"
	}
	if heap.TailBuilder(heap.ValueRawObject(acc)) == nil {
		t.Fatal("the appends made no tail of a builder")
	}
	return acc, want
}

// TestConcatShortSuffix tests appending a string short enough to be packed to the tail of a
// builder.
func TestConcatShortSuffix(t *testing.T) {
	t.Run("ASCII", func(t *testing.T) {
		cx, _ := engine.NewExecutionContext(nil)
		tail, want := newTail(t, cx)
		suffix := cx.NewString("abcdefgh")
		// Only the result allocates (amortized across the tail slab).
		if n := testing.AllocsPerRun(10, func() { tail = cx.Concat(tail, suffix) }); n > 1 {
			t.Errorf("allocations per append: got %v, want <= 1", n)
		}
		want += wtf8.String(strings.Repeat("abcdefgh", 11))
		if got := tail.String(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if got := tail.StringLength(); got != len(want) {
			t.Errorf("length: got %d, want %d", got, len(want))
		}
		if heap.TailBuilder(heap.ValueRawObject(tail)) == nil {
			t.Error("the result is not the tail of the builder")
		}
	})
	t.Run("non-ASCII", func(t *testing.T) {
		cx, _ := engine.NewExecutionContext(nil)
		tail, want := newTail(t, cx)
		// The second half of a surrogate pair joins the first half at the end of the tail.
		tail = cx.Concat(tail, cx.NewString("\xed\xa0\xbd"))
		tail = cx.Concat(tail, cx.NewString("\xed\xb8\x80"))
		want += "\U0001f600"
		if got := tail.String(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if got, want := tail.StringLength(), len(want)-4+2; got != want {
			t.Errorf("length: got %d, want %d", got, want)
		}
	})
	t.Run("empty", func(t *testing.T) {
		cx, _ := engine.NewExecutionContext(nil)
		tail, want := newTail(t, cx)
		empty := cx.NewString("")
		var got heap.Value
		if n := testing.AllocsPerRun(10, func() { got = cx.Concat(tail, empty) }); n != 0 {
			t.Errorf("allocations per append: got %v, want 0", n)
		}
		if got.String() != want {
			t.Errorf("got %q, want %q", got.String(), want)
		}
		if heap.TailBuilder(heap.ValueRawObject(tail)) == nil {
			t.Error("the string is no longer the tail of the builder")
		}
	})
}

// TestConcatShortSuffixLengthLimit tests that appending a short string to a tail fails at the
// string length limit.
func TestConcatShortSuffixLengthLimit(t *testing.T) {
	if testing.Short() || runtime.GOARCH == "wasm" {
		// The memory of wasm never shrinks, so the tests that follow would lose it.
		t.Skip("a tail at the string length limit takes 1 GiB")
	}
	// The memory of the tail goes back before the tests that follow.
	t.Cleanup(runtime.GC)
	cx := newTestContext(t)
	sb := new(heap.StringBuf)
	sb.Grow(nil, limits.MaxStringLength)
	chunk := strings.Repeat("a", 1<<20)
	for n := limits.MaxStringLength - 4; sb.Len() < n; {
		sb.WriteString(nil, chunk[:min(len(chunk), n-sb.Len())])
	}
	tail := heap.RealmNewTailString(engine.RealmPartOf(cx), sb, true)
	appendTo := cx.NewFunction("appendTo", func(cx *engine.ExecutionContext, _ heap.Value, args []heap.Value) heap.Value {
		tail = cx.Concat(tail, args[0])
		return heap.Undefined
	})
	if _, err := cx.HostCall(appendTo, heap.Undefined, []heap.Value{cx.NewString("abcd")}); err != nil {
		t.Errorf("appending up to the limit: %v", err)
	}
	if got := tail.StringByteLength(); got != limits.MaxStringLength {
		t.Errorf("length: got %d, want %d", got, limits.MaxStringLength)
	}
	_, err := cx.HostCall(appendTo, heap.Undefined, []heap.Value{cx.NewString("a")})
	if ex, ok := errors.AsType[*heap.Error](err); !ok || cx.ProtoOf(ex.Value.Object()) != cx.Intrinsic(heap.IntrinsicRangeErrorPrototype) {
		t.Errorf("appending past the limit: got %v, want a RangeError", err)
	}
	tail = heap.Undefined
}

// TestConcatChainOverflowEvalOrder checks that string chains and template literals throw
// RangeError on intermediate string-length overflow before evaluating or coercing later operands,
// including across >64 operands.
func TestConcatChainOverflowEvalOrder(t *testing.T) {
	if testing.Short() || runtime.GOARCH == "wasm" {
		// The memory of wasm never shrinks, so the tests that follow would lose it.
		t.Skip("strings near MaxStringLength take too much memory in short or wasm mode")
	}
	t.Cleanup(runtime.GC)

	cx := newTestContext(t)
	thirdLen := limits.MaxStringLength/3 + 1
	halfLen := limits.MaxStringLength/2 + 1

	var chainOver64, tmplOver64 strings.Builder
	chainOver64.WriteString(`"" + half`)
	tmplOver64.WriteString("`${\"\"}${half}")
	for range 65 {
		chainOver64.WriteString(` + "a"`)
		tmplOver64.WriteString(`${"a"}`)
	}
	chainOver64.WriteString(` + half + poisoned`)
	tmplOver64.WriteString("${half}${poisoned}`")

	var chainPrefix65, tmplPrefix65 strings.Builder
	chainPrefix65.WriteString(`""`)
	tmplPrefix65.WriteString("`${\"\"}")
	for range 65 {
		chainPrefix65.WriteString(` + "a"`)
		tmplPrefix65.WriteString(`a${""}`)
	}
	chainPrefix65.WriteString(` + half + half + poisoned`)
	tmplPrefix65.WriteString("${half}${half}${poisoned}`")

	testCases := []struct {
		name string
		expr string
		len  int
		varN string
	}{
		{
			name: "stringChain 3 parts",
			expr: `"" + third + third + third + poisoned`,
			len:  thirdLen,
			varN: "third",
		},
		{
			name: "stringChain non-empty head",
			expr: `"x" + third + third + third + poisoned`,
			len:  thirdLen,
			varN: "third",
		},
		{
			name: "template with empty head 3 parts",
			expr: "`${\"\"}${third}${third}${third}${poisoned}`",
			len:  thirdLen,
			varN: "third",
		},
		{
			name: "template without empty head 3 parts",
			expr: "`${third}${third}${third}${poisoned}`",
			len:  thirdLen,
			varN: "third",
		},
		{
			name: "stringChain call operand",
			expr: `"" + third + third + third + callPoison()`,
			len:  thirdLen,
			varN: "third",
		},
		{
			name: "template call operand",
			expr: "`${\"\"}${third}${third}${third}${callPoison()}`",
			len:  thirdLen,
			varN: "third",
		},
		{
			name: "stringChain >64 operands between large parts",
			expr: chainOver64.String(),
			len:  halfLen,
			varN: "half",
		},
		{
			name: "template >64 operands between large parts",
			expr: tmplOver64.String(),
			len:  halfLen,
			varN: "half",
		},
		{
			name: "stringChain >64 prefix parts before overflow",
			expr: chainPrefix65.String(),
			len:  halfLen,
			varN: "half",
		},
		{
			name: "template >64 prefix parts before overflow",
			expr: tmplPrefix65.String(),
			len:  halfLen,
			varN: "half",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(`(function() {
				const %s = "a".repeat(%d);
				let sideEffects = 0;
				const poisoned = {
					toString() {
						sideEffects++;
						throw new Error("POISON_CALLED");
					},
				};
				function callPoison() {
					sideEffects++;
					throw new Error("POISON_CALLED");
				}
				let errName = "none";
				try {
					%s;
				} catch (e) {
					errName = e instanceof RangeError ? "RangeError" : String(e);
				}
				return errName + "|" + sideEffects;
			})()`, tc.varN, tc.len, tc.expr)
			v, err := runScript(cx, tc.name, src)
			if err != nil {
				t.Fatalf("runScript: %v", err)
			}
			got := string(v.String())
			if got != "RangeError|0" {
				t.Errorf("got %q, want %q", got, "RangeError|0")
			}
			runtime.GC()
		})
	}
}

func TestCopyStringKeepsPrependChain(t *testing.T) {
	src, _ := engine.NewExecutionContext(nil)
	dst, _ := engine.NewExecutionContext(nil)
	name := src.NewString("fn")
	for range 10 {
		name = dst.CopyString(src.Concat(src.NewString("bound "), name))
		src, dst = dst, src
	}
	deque := heap.DequeBuilder(heap.ValueRawObject(name))
	if deque == nil {
		t.Fatal("repeated cross-realm prepends did not build a deque string")
	}
	next := dst.CopyString(src.Concat(src.NewString("bound "), name))
	if heap.DequeBuilder(heap.ValueRawObject(next)) != deque {
		t.Error("the next prepend did not reuse the builder")
	}
	if got, want := string(next.String()), strings.Repeat("bound ", 11)+"fn"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestConcatJoiningPrependPromotesToDeque checks that a non-exclusive joining prepend onto a
// deque builds a new deque without mutating the shared right operand.
func TestConcatJoiningPrependPromotesToDeque(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	nonJoin := cx.NewString("\xed\xb0\x80x") // "\udc00x"
	acc := cx.NewString("")
	var want wtf8.String
	for range 40 {
		acc = cx.Concat(nonJoin, acc)
		want = wtf8.Concat(nil, nonJoin.String(), want)
	}
	if heap.DequeBuilder(heap.ValueRawObject(acc)) == nil {
		t.Fatalf("prepends did not promote to a deque builder")
	}
	prevWant := want
	piece := cx.NewString("\xed\xb0\x80x\xed\xa0\x80") // "\udc00x\ud800"
	prev := acc
	next := cx.Concat(piece, prev)
	want = wtf8.Concat(nil, piece.String(), want)
	if got := prev.String(); got != prevWant {
		t.Errorf("shared right operand mutated: got %x, want %x", got, prevWant)
	}
	if heap.DequeBuilder(heap.ValueRawObject(next)) == nil {
		t.Errorf("joining prepend did not return a deque builder")
	}
	if got := next.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestDequeSurrogateJoinPreservesSharedIntermediates checks that joining a surrogate pair across
// a shared prepend or append boundary never overwrites bytes referenced by earlier strings.
func TestDequeSurrogateJoinPreservesSharedIntermediates(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)

	const hi = "\xed\xa0\x80" // U+D800
	const lo = "\xed\xb0\x80" // U+DC00

	// Prepend chain with shared intermediate starting with a lone low surrogate.
	a := cx.NewString(lo)
	for range 10 {
		a = cx.Concat(cx.NewString("aaaa"), a)
	}
	a = cx.Concat(cx.NewString(lo), a)
	wantA := wtf8.Clone(nil, a.String())
	b := cx.Concat(cx.NewString(hi), a)
	wantB := wtf8.Clone(nil, b.String())
	c := cx.Concat(cx.NewString("x"), b)
	wantC := wtf8.Concat(nil, "x", wantB)

	if got := a.String(); got != wantA {
		t.Errorf("shared prepend intermediate a mutated: got %x, want %x", got, wantA)
	}
	if got := b.String(); got != wantB {
		t.Errorf("shared prepend intermediate b mutated: got %x, want %x", got, wantB)
	}
	if got := c.String(); got != wantC {
		t.Errorf("prepend chain result c mismatch: got %x, want %x", got, wantC)
	}

	// Append onto a deque ending with a lone high surrogate with shared intermediate.
	d := cx.NewString(hi)
	for range 10 {
		d = cx.Concat(cx.NewString("bbbb"), d)
	}
	wantD := wtf8.Clone(nil, d.String())
	e := cx.Concat(d, cx.NewString(lo))
	wantE := wtf8.Concat(nil, wantD, lo)
	f := cx.Concat(e, cx.NewString("y"))
	wantF := wtf8.Concat(nil, wantE, "y")

	if got := d.String(); got != wantD {
		t.Errorf("shared append intermediate d mutated: got %x, want %x", got, wantD)
	}
	if got := e.String(); got != wantE {
		t.Errorf("shared append intermediate e mutated: got %x, want %x", got, wantE)
	}
	if got := f.String(); got != wantF {
		t.Errorf("append chain result f mismatch: got %x, want %x", got, wantF)
	}
}

// TestConcatStringsDequeSurrogatePair checks that ConcatStrings detects surrogate-pair joins
// across deque operands and computes the merged byte length accurately.
func TestConcatStringsDequeSurrogatePair(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)

	const hi = "\xed\xa0\x80" // U+D800
	const lo = "\xed\xb0\x80" // U+DC00

	revHigh := cx.NewString(hi)
	for range 40 {
		revHigh = cx.Concat(cx.NewString("aaaa"), revHigh)
	}
	if heap.DequeBuilder(heap.ValueRawObject(revHigh)) == nil {
		t.Fatalf("revHigh is not a deque")
	}

	revLow := cx.NewString("aaaa")
	for range 40 {
		revLow = cx.Concat(cx.NewString("aaaa"), revLow)
	}
	revLow = cx.Concat(cx.NewString(lo), revLow)
	if heap.DequeBuilder(heap.ValueRawObject(revLow)) == nil {
		t.Fatalf("revLow is not a deque")
	}

	got1 := cx.ConcatStrings([]heap.Value{revHigh, cx.NewString(""), cx.NewString(lo)})
	if want := revHigh.StringByteLength() + 1; got1.StringByteLength() != want {
		t.Errorf("revHigh + lo byte length = %d, want %d", got1.StringByteLength(), want)
	}
	if !cx.IsWellFormed(got1) {
		t.Error("revHigh + lo is not well-formed")
	}

	got2 := cx.ConcatStrings([]heap.Value{cx.NewString(hi), cx.NewString(""), revLow})
	if want := revLow.StringByteLength() + 1; got2.StringByteLength() != want {
		t.Errorf("hi + revLow byte length = %d, want %d", got2.StringByteLength(), want)
	}
	if !cx.IsWellFormed(got2) {
		t.Error("hi + revLow is not well-formed")
	}

	got3 := cx.ConcatStrings([]heap.Value{revHigh, revLow})
	if want := revHigh.StringByteLength() + revLow.StringByteLength() - 2; got3.StringByteLength() != want {
		t.Errorf("revHigh + revLow byte length = %d, want %d", got3.StringByteLength(), want)
	}
	if !cx.IsWellFormed(got3) {
		t.Error("revHigh + revLow is not well-formed")
	}
}
