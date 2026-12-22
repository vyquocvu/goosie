// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package json_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/json"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func assertParserClean(t *testing.T, p *json.Parser) {
	t.Helper()
	json.AssertParserClean(t, p)
}

func assertStringifierClean(t *testing.T, s *json.Stringifier) {
	t.Helper()
	json.AssertStringifierClean(t, s)
}

func mustThrow(t *testing.T, name string, fn func()) {
	t.Helper()
	panicked := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
			}
		}()
		fn()
	}()
	if !panicked {
		t.Fatalf("%s: expected throw/panic, got normal return", name)
	}
}

func TestParserScratchCleared(t *testing.T) {
	cx, host := engine.NewExecutionContext(nil)
	var p json.Parser

	sample := wtf8.String(`{"a":1,"b":[2,{"c":"hello","d":[3,4,{"e":"world"}]}],"f":true,"g":null}`)

	// Normal Parse.
	_ = p.Parse(cx, sample)
	valsCap, keysCap, _ := p.AllScratchCaps()
	if valsCap == 0 || keysCap == 0 {
		t.Fatalf("expected Parser scratch slices to grow: cap(vals)=%d cap(keys)=%d", valsCap, keysCap)
	}
	assertParserClean(t, &p)

	// Normal ParseWithRecord + Revive.
	v, rec := p.ParseWithRecord(cx, sample)
	_, _, recsCap := p.AllScratchCaps()
	if recsCap == 0 {
		t.Fatalf("expected Parser.recs to grow")
	}
	assertParserClean(t, &p)
	reviver := cx.NewFunction("reviver", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		if len(args) >= 2 && args[0].IsString() && args[0].String() == "e" {
			return value.Undefined
		}
		return args[1]
	}).Object()
	_ = json.Revive(cx, value.Value{}, v, rec, reviver)
	assertParserClean(t, &p)

	// Throwing reviver after ParseWithRecord.
	v, rec = p.ParseWithRecord(cx, sample)
	assertParserClean(t, &p)
	throwingReviver := cx.NewFunction("throwReviver", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		cx.ThrowTypeError("reviver boom")
		return value.Undefined
	}).Object()
	mustThrow(t, "throwing reviver", func() {
		_ = json.Revive(cx, value.Value{}, v, rec, throwingReviver)
	})
	assertParserClean(t, &p)

	// Syntax error unwinds in Parse and ParseWithRecord.
	badInputs := []struct {
		name string
		text wtf8.String
	}{
		{"mid_object_after_key", `{"a":1,"b":2,"c":`},
		{"mid_object_missing_colon", `{"a":1,"b" 2}`},
		{"mid_nested_after_close", `{"a":{"x":1,"y":2},"b":[1,2,{"z":3},`},
		{"mid_array", `[1,"two",{"k":"v"},`},
		{"trailing_garbage", `{"a":1,"b":2} trailing`},
	}
	for _, tc := range badInputs {
		mustThrow(t, "Parse/"+tc.name, func() {
			_ = p.Parse(cx, tc.text)
		})
		assertParserClean(t, &p)

		mustThrow(t, "ParseWithRecord/"+tc.name, func() {
			_, _ = p.ParseWithRecord(cx, tc.text)
		})
		assertParserClean(t, &p)
	}

	// Interrupt unwind mid-parse.
	sentinel := errors.New("stop")
	deep := wtf8.String(strings.Repeat(`{"k":`, 2048) + `1` + strings.Repeat(`}`, 2048))
	host.Interrupt(sentinel)
	mustThrow(t, "Parse/interrupt", func() {
		_ = p.Parse(cx, deep)
	})
	assertParserClean(t, &p)

	// Tiny parse after large retained capacity keeps capacity and leaves it zeroed.
	cx2, _ := engine.NewExecutionContext(nil)
	_ = p.Parse(cx2, "1")
	valsCap, keysCap, recsCap = p.AllScratchCaps()
	if valsCap == 0 || keysCap == 0 || recsCap == 0 {
		t.Fatalf("expected retained scratch capacity after tiny parse")
	}
	assertParserClean(t, &p)

	// Oversized input (> MaxRetainedValues) drops the backing arrays.
	var sb strings.Builder
	sb.WriteByte('[')
	for i := range json.MaxRetainedValues + 10 {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteByte('1')
	}
	sb.WriteByte(']')
	_ = p.Parse(cx2, wtf8.String(sb.String()))
	valsCap, _, _ = p.AllScratchCaps()
	if valsCap != 0 {
		t.Errorf("expected Parser.vals to be dropped above MaxRetainedValues, got cap=%d", valsCap)
	}
	assertParserClean(t, &p)
}

func TestStringifierScratchCleared(t *testing.T) {
	cx, host := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	var p json.Parser
	var s json.Stringifier

	// Normal stringify of nested objects and arrays.
	nested := p.Parse(cx, `{"a":1,"b":[2,{"c":"hello","d":{"e":3,"f":4}}],"g":"world"}`)
	_ = s.Stringify(cx, nested, value.Undefined, value.Undefined)
	stackCap, keysCap, getCap, toJSONCap := s.AllScratchCaps()
	if stackCap == 0 || keysCap == 0 || getCap == 0 || toJSONCap == 0 {
		t.Fatalf("expected Stringifier scratch slices to grow: stack=%d keys=%d get=%d toJSON=%d",
			stackCap, keysCap, getCap, toJSONCap)
	}
	assertStringifierClean(t, &s)

	// Shared-shape object with non-enumerable properties and symbol keys (exercises EnumerableOwnKeys compaction).
	mixed := cx.NewOrdinaryObject()
	cx.Define(mixed, cx.Intern("hidden1"), value.Number(1), value.FlagConfigurable)
	cx.Define(mixed, cx.NewSymbol("sym", true), value.Number(2), value.FlagsData)
	cx.Define(mixed, cx.Intern("vis1"), value.Number(3), value.FlagsData)
	cx.Define(mixed, cx.Intern("hidden2"), value.Number(4), 0)
	cx.Define(mixed, cx.Intern("vis2"), value.Number(5), value.FlagsData)
	gotMixed := s.Stringify(cx, value.ObjectValue(mixed), value.Undefined, value.Undefined).String()
	if gotMixed != `{"vis1":3,"vis2":5}` {
		t.Fatalf("mixed stringify = %q, want %q", gotMixed, `{"vis1":3,"vis2":5}`)
	}
	assertStringifierClean(t, &s)

	// Deep nesting (> StackSetThreshold) exercises stackSet clearing.
	deepObj := cx.NewOrdinaryObject()
	cur := deepObj
	for range json.StackSetThreshold + 20 {
		next := cx.NewOrdinaryObject()
		cx.Define(cur, cx.Intern("next"), value.ObjectValue(next), value.FlagsData)
		cur = next
	}
	_ = s.Stringify(cx, value.ObjectValue(deepObj), value.Undefined, value.Undefined)
	assertStringifierClean(t, &s)

	// Re-entrant Stringify from toJSON.
	reentrant := cx.NewOrdinaryObject()
	cx.Define(reentrant, cx.Intern("toJSON"), cx.NewFunction("toJSON", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		inner := s.Stringify(cx, nested, value.Undefined, value.Undefined)
		return inner
	}), value.FlagsData)
	_ = s.Stringify(cx, value.ObjectValue(reentrant), value.Undefined, value.Undefined)
	assertStringifierClean(t, &s)

	// Throwing getter inside a nested object.
	withGetter := cx.NewOrdinaryObject()
	cx.Define(withGetter, cx.Intern("ok1"), value.Number(1), value.FlagsData)
	cx.Define(withGetter, cx.Intern("ok2"), value.Number(2), value.FlagsData)
	var gd value.PropDesc
	gd.SetGetter(cx.NewFunction("boom", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		cx.ThrowTypeError("getter boom")
		return value.Undefined
	}).Object())
	gd.SetEnumerable(true)
	gd.SetConfigurable(true)
	cx.DefinePropertyOrThrow(withGetter, value.NamedKey(cx.Intern("bad")), gd)
	cx.Define(withGetter, cx.Intern("after"), value.Number(3), value.FlagsData)
	outerGetter := cx.NewOrdinaryObject()
	cx.Define(outerGetter, cx.Intern("child"), value.ObjectValue(withGetter), value.FlagsData)
	mustThrow(t, "throwing getter", func() {
		_ = s.Stringify(cx, value.ObjectValue(outerGetter), value.Undefined, value.Undefined)
	})
	assertStringifierClean(t, &s)

	// Throwing toJSON method.
	withToJSON := cx.NewOrdinaryObject()
	cx.Define(withToJSON, cx.Intern("a"), value.Number(1), value.FlagsData)
	cx.Define(withToJSON, cx.Intern("toJSON"), cx.NewFunction("toJSON", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		cx.ThrowTypeError("toJSON boom")
		return value.Undefined
	}), value.FlagsData)
	outerToJSON := cx.NewOrdinaryObject()
	cx.Define(outerToJSON, cx.Intern("x"), value.ObjectValue(withToJSON), value.FlagsData)
	mustThrow(t, "throwing toJSON", func() {
		_ = s.Stringify(cx, value.ObjectValue(outerToJSON), value.Undefined, value.Undefined)
	})
	assertStringifierClean(t, &s)

	// Throwing toJSON getter.
	withToJSONGetter := cx.NewOrdinaryObject()
	var tgd value.PropDesc
	tgd.SetGetter(cx.NewFunction("getToJSON", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		cx.ThrowTypeError("toJSON getter boom")
		return value.Undefined
	}).Object())
	tgd.SetEnumerable(true)
	tgd.SetConfigurable(true)
	cx.DefinePropertyOrThrow(withToJSONGetter, value.NamedKey(cx.Intern("toJSON")), tgd)
	mustThrow(t, "throwing toJSON getter", func() {
		_ = s.Stringify(cx, value.ObjectValue(withToJSONGetter), value.Undefined, value.Undefined)
	})
	assertStringifierClean(t, &s)

	// Shallow circular reference.
	cyc := cx.NewOrdinaryObject()
	cx.Define(cyc, cx.Intern("a"), value.Number(1), value.FlagsData)
	cx.Define(cyc, cx.Intern("self"), value.ObjectValue(cyc), value.FlagsData)
	mustThrow(t, "shallow circular", func() {
		_ = s.Stringify(cx, value.ObjectValue(cyc), value.Undefined, value.Undefined)
	})
	assertStringifierClean(t, &s)

	// Deep circular reference (> stackSetThreshold).
	cx.Define(cur, cx.Intern("back"), value.ObjectValue(deepObj), value.FlagsData)
	mustThrow(t, "deep circular", func() {
		_ = s.Stringify(cx, value.ObjectValue(deepObj), value.Undefined, value.Undefined)
	})
	assertStringifierClean(t, &s)

	// BigInt serialization error nested inside an object.
	withBigInt := cx.NewOrdinaryObject()
	cx.Define(withBigInt, cx.Intern("a"), value.Number(1), value.FlagsData)
	cx.Define(withBigInt, cx.Intern("big"), cx.NewBigIntInt64(42), value.FlagsData)
	stringifyBigInt := cx.NewFunction("stringifyBigInt", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
		return s.Stringify(cx, value.ObjectValue(withBigInt), value.Undefined, value.Undefined)
	})
	_, err := cx.HostCall(stringifyBigInt, value.Undefined, nil)
	if e, ok := errors.AsType[*value.Error](err); !ok || !e.Value.IsObject() || cx.ProtoOf(e.Value.Object()) != cx.Intrinsic(value.IntrinsicTypeErrorPrototype) {
		t.Errorf("bigint error: got %v, want TypeError", err)
	}
	assertStringifierClean(t, &s)

	// Throwing Proxy getOwnPropertyDescriptor mid-EnumerableOwnKeys after earlier keys were appended
	// directly into s.keys's retained backing array.
	if keysCap, _ := s.ScratchCaps(); keysCap < 3 {
		t.Fatalf("expected retained cap(s.keys) >= 3 before proxy test, got %d", keysCap)
	}
	target := cx.NewOrdinaryObject()
	cx.Define(target, cx.Intern("k1"), value.Number(1), value.FlagsData)
	cx.Define(target, cx.Intern("k2"), value.Number(2), value.FlagsData)
	cx.Define(target, cx.Intern("k3"), value.Number(3), value.FlagsData)
	handler := cx.NewOrdinaryObject()
	calls := 0
	cx.Define(handler, cx.Intern("getOwnPropertyDescriptor"), cx.NewFunction("gopd", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		calls++
		if calls >= 2 {
			cx.ThrowTypeError("proxy trap boom")
		}
		desc := cx.NewOrdinaryObject()
		cx.Define(desc, cx.Intern("enumerable"), value.True, value.FlagsData)
		cx.Define(desc, cx.Intern("configurable"), value.True, value.FlagsData)
		cx.Define(desc, cx.Intern("value"), value.Number(1), value.FlagsData)
		return value.ObjectValue(desc)
	}), value.FlagsData)
	proxy := cx.ProxyCreate(value.ObjectValue(target), value.ObjectValue(handler))
	mustThrow(t, "throwing proxy EnumerableOwnKeys", func() {
		_ = s.Stringify(cx, value.ObjectValue(proxy), value.Undefined, value.Undefined)
	})
	if keysCap, _ := s.ScratchCaps(); keysCap == 0 {
		t.Fatalf("expected s.keys capacity to remain retained after proxy throw")
	}
	assertStringifierClean(t, &s)

	// Tiny stringify after retained capacity keeps capacity and leaves it zeroed.
	got := s.Stringify(cx, value.Number(1), value.Undefined, value.Undefined).String()
	if got != "1" {
		t.Fatalf("tiny stringify = %q, want %q", got, "1")
	}
	if keysCap, getCap := s.ScratchCaps(); keysCap == 0 || getCap == 0 {
		t.Fatalf("expected retained capacity after tiny stringify")
	}
	assertStringifierClean(t, &s)

	// Interrupt during private-shape EnumerableOwnKeys and oversized release (> maxRetainedScratch).
	priv := cx.NewOrdinaryObject()
	for i := range poll.Interval + 32 {
		cx.Define(priv, cx.Intern(wtf8.String(fmt.Sprintf("p%d", i))), value.Number(float64(i)), value.FlagsData)
	}
	// Delete a property to force a private shape.
	cx.DeleteProp(priv, value.NamedKey(cx.Intern("p0")))
	_ = s.Stringify(cx, value.ObjectValue(priv), value.Undefined, value.Undefined)
	if keysCap, getCap := s.ScratchCaps(); keysCap != 0 || getCap > json.MaxRetainedCaches {
		t.Errorf("expected keys dropped and getCaches bounded: keys=%d getCaches=%d", keysCap, getCap)
	}
	assertStringifierClean(t, &s)

	// Re-grow retained capacity below maxRetainedScratch, then interrupt mid-private EnumerableOwnKeys.
	_ = s.Stringify(cx, nested, value.Undefined, value.Undefined)
	if keysCap, _ := s.ScratchCaps(); keysCap == 0 {
		t.Fatalf("expected retained s.keys before interrupt test")
	}
	host.Interrupt(errors.New("stop stringify"))
	mustThrow(t, "interrupt during Stringify", func() {
		_ = s.Stringify(cx, value.ObjectValue(priv), value.Undefined, value.Undefined)
	})
	assertStringifierClean(t, &s)
}

func makeLargeJSONObject(n int) wtf8.String {
	var sb strings.Builder
	sb.Grow(n * 12)
	sb.WriteByte('{')
	for i := range n {
		if i > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb, `"k%d":%d`, i, i)
	}
	sb.WriteByte('}')
	return wtf8.String(sb.String())
}

func BenchmarkParseTinyAfterLarge(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	const largeSize = json.MaxRetainedValues / 2

	b.Run("Fresh", func(b *testing.B) {
		var p json.Parser
		b.ReportAllocs()
		for b.Loop() {
			_ = p.Parse(cx, "1")
		}
	})

	b.Run("AfterLarge", func(b *testing.B) {
		var p json.Parser
		_, _ = p.ParseWithRecord(cx, makeLargeJSONObject(largeSize))
		valsCap, keysCap, recsCap := p.AllScratchCaps()
		if valsCap < largeSize || valsCap > json.MaxRetainedValues {
			b.Fatalf("unexpected cap(p.vals) = %d", valsCap)
		}
		if keysCap < largeSize || keysCap > json.MaxRetainedKeys {
			b.Fatalf("unexpected cap(p.keys) = %d", keysCap)
		}
		if recsCap < largeSize || recsCap > json.MaxRetainedPtrs {
			b.Fatalf("unexpected cap(p.recs) = %d", recsCap)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			_ = p.Parse(cx, "1")
		}
	})
}

func BenchmarkStringifyTinyAfterLarge(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	const largeSize = json.MaxRetainedCaches / 2

	b.Run("Fresh", func(b *testing.B) {
		var s json.Stringifier
		b.ReportAllocs()
		for b.Loop() {
			_ = s.Stringify(cx, value.Number(1), value.Undefined, value.Undefined)
		}
	})

	b.Run("AfterLarge", func(b *testing.B) {
		var p json.Parser
		deep := p.Parse(cx, wtf8.String(strings.Repeat(`{"a":`, 512)+`1`+strings.Repeat(`}`, 512)))
		largeObj := p.Parse(cx, makeLargeJSONObject(largeSize))
		var s json.Stringifier
		_ = s.Stringify(cx, deep, value.Undefined, value.Undefined)
		_ = s.Stringify(cx, largeObj, value.Undefined, value.Undefined)
		stackCap, keysCap, getCap, toJSONCap := s.AllScratchCaps()
		if stackCap < 512 || stackCap > json.MaxRetainedPtrs {
			b.Fatalf("unexpected cap(s.stack) = %d", stackCap)
		}
		if toJSONCap < 512 || toJSONCap > json.MaxRetainedCaches {
			b.Fatalf("unexpected cap(s.toJSONCaches) = %d", toJSONCap)
		}
		if keysCap < largeSize || keysCap > json.MaxRetainedKeys {
			b.Fatalf("unexpected cap(s.keys) = %d", keysCap)
		}
		if getCap < largeSize || getCap > json.MaxRetainedCaches {
			b.Fatalf("unexpected cap(s.getCaches) = %d", getCap)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			_ = s.Stringify(cx, value.Number(1), value.Undefined, value.Undefined)
		}
	})
}

func TestStringifierReleasesLargeStackSetOnNormalCompletion(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	var p json.Parser
	const depth = 300
	deep := p.Parse(cx, wtf8.String(strings.Repeat(`[`, depth)+`1`+strings.Repeat(`]`, depth)))
	var s json.Stringifier
	_ = s.Stringify(cx, deep, value.Undefined, value.Undefined)
	assertStringifierClean(t, &s)
	if s.HasStackSet() {
		t.Errorf("Stringifier retained bloated stackSet after normal %d-deep stringify", depth)
	}
}
