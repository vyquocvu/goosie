// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package json_test

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/json"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// wtf8Of returns the WTF-8 string with the code units u.
func wtf8Of(u ...uint16) wtf8.String {
	return wtf8.FromUTF16(u)
}

func TestScanString(t *testing.T) {
	pair := wtf8Of(0xD83D, 0xDE00)
	tests := []struct {
		name string
		text wtf8.String
		want wtf8.String
	}{
		{
			name: "escaped pair",
			text: `"😀"`,
			want: pair,
		},
		{
			name: "escaped high and raw low",
			text: `"\uD83D` + wtf8Of(0xDE00) + `"`,
			want: pair,
		},
		{
			name: "raw high and escaped low",
			text: `"` + wtf8Of(0xD83D) + `\uDE00"`,
			want: pair,
		},
		{
			name: "lone surrogates",
			text: `"` + wtf8Of(0xDE00) + `x\uD83D"`,
			want: wtf8Of(0xDE00, 'x', 0xD83D),
		},
	}
	var b wtf8.Buffer
	for _, tt := range tests {
		got, end, _, ok := json.ScanString(nil, tt.text, 0, &b)
		if !ok || end != len(tt.text) || got != tt.want {
			t.Errorf("%s: got %q, %d, %v, want %q, %d, true", tt.name, got, end, ok, tt.want, len(tt.text))
		}
	}
}

func TestAppendQuote(t *testing.T) {
	s := wtf8Of(0xDE00, 0xD83D, 0xDE00, 0x1F, '"', 0xD83D)
	if got, want := wtf8.String(json.AppendQuote(nil, s)), `"\ude00`+wtf8Of(0xD83D, 0xDE00)+`\u001f\"\ud83d"`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestValid(t *testing.T) {
	tests := []struct {
		text wtf8.String
		pos  int
		ok   bool
	}{
		{
			text: `true`,
			pos:  4,
			ok:   true,
		},
		{
			text: `false`,
			pos:  5,
			ok:   true,
		},
		{
			text: `null`,
			pos:  4,
			ok:   true,
		},
		{
			text: `"x\n\u0041"`,
			pos:  11,
			ok:   true,
		},
		{
			text: `{}`,
			pos:  0,
		},
		{
			text: `[]`,
			pos:  0,
		},
		{
			text: ` 1`,
			pos:  0,
		},
		{
			text: `1 2`,
			pos:  1,
		},
		{
			text: `truefalse`,
			pos:  4,
		},
		{
			text: `""`,
			pos:  2,
			ok:   true,
		},
		{
			text: `"unterminated`,
			pos:  13,
		},
		{
			text: ``,
			pos:  0,
		},
	}
	for _, tt := range tests {
		if pos, ok := json.Valid(nil, tt.text); pos != tt.pos || ok != tt.ok {
			t.Errorf("Valid(%q): got %d, %v, want %d, %v", tt.text, pos, ok, tt.pos, tt.ok)
		}
	}
}

func TestScanNumberPolls(t *testing.T) {
	for _, s := range []string{
		strings.Repeat("1", 1<<20),
		"0." + strings.Repeat("1", 1<<20),
		"1e" + strings.Repeat("0", 1<<20) + "1",
	} {
		polls := 0
		f, end, ok := json.ScanNumber(poll.Func(func() { polls++ }), wtf8.String(s), 0)
		if !ok || end != len(s) || f == 0 {
			t.Errorf("ScanNumber(%.8q...) = %v, %d, %v", s, f, end, ok)
		}
		if polls == 0 {
			t.Errorf("ScanNumber(%.8q...): no polls", s)
		}
	}
}

func TestValidNumbers(t *testing.T) {
	tests := []struct {
		text wtf8.String
		pos  int
		ok   bool
	}{
		{text: `0`, pos: 1, ok: true},
		{text: `-0`, pos: 2, ok: true},
		{text: `12345678901234567890`, pos: 20, ok: true},
		{text: `-3.14159265358979323846e-10`, pos: 27, ok: true},
		{text: `-`, pos: 1, ok: false},
		{text: `01`, pos: 1, ok: false},
		{text: `1.`, pos: 2, ok: false},
		{text: `1e`, pos: 2, ok: false},
		{text: `1e+`, pos: 3, ok: false},
		{text: `1.2.3`, pos: 3, ok: false},
	}
	for _, tt := range tests {
		if pos, ok := json.Valid(nil, tt.text); pos != tt.pos || ok != tt.ok {
			t.Errorf("Valid(%q): got %d, %v, want %d, %v", tt.text, pos, ok, tt.pos, tt.ok)
		}
	}
}

func TestScanNumberHighPrecision(t *testing.T) {
	for _, tc := range []struct {
		s    wtf8.String
		want float64
	}{
		{"3.14159265358979323846", 3.141592653589793},
		{"-1.7976931348623157e+308", -1.7976931348623157e+308},
		{"5e-324", 5e-324},
		{"0.0000000000000000000000001234567890123456789", 1.2345678901234568e-25},
	} {
		got, end, ok := json.ScanNumber(nil, tc.s, 0)
		if !ok || end != len(tc.s) || got != tc.want {
			t.Errorf("ScanNumber(%q) = (%v, %d, %v), want (%v, %d, true)", tc.s, got, end, ok, tc.want, len(tc.s))
		}
	}
}

func TestValidPolls(t *testing.T) {
	cases := []struct {
		name string
		text wtf8.String
	}{
		{name: "string", text: wtf8.String(`"` + strings.Repeat("a", 1<<17) + `"`)},
		{name: "escaped_string", text: wtf8.String(`"` + strings.Repeat(`\u0041`, 1<<15) + `"`)},
		{name: "number", text: wtf8.String(strings.Repeat("9", 1<<17))},
	}
	for _, tc := range cases {
		polls := 0
		if _, ok := json.Valid(poll.Func(func() { polls++ }), tc.text); !ok {
			t.Errorf("%s: Valid returned false", tc.name)
		}
		if polls == 0 {
			t.Errorf("%s: Valid did not call poll", tc.name)
		}
	}
}

func TestParsePolls(t *testing.T) {
	cases := []struct {
		name string
		text wtf8.String
	}{
		{"whitespace", wtf8.String(strings.Repeat(" ", 1<<17) + "0")},
		{"plain_string", wtf8.String(`"` + strings.Repeat("a", 1<<17) + `"`)},
		{"escaped_string", wtf8.String(`"` + strings.Repeat(`\u0041`, 1<<15) + `"`)},
		{"nesting", wtf8.String(strings.Repeat("[", 2048) + "0" + strings.Repeat("]", 2048))},
	}
	sentinel := errors.New("interrupted")
	for _, tc := range cases {
		cx, host := engine.NewExecutionContext(nil)
		host.Interrupt(sentinel)
		var p json.Parser
		interrupted := false
		func() {
			defer func() {
				if r := recover(); r != nil {
					if sig, ok := r.(*value.InterruptSignal); ok && sig.Cause == sentinel {
						interrupted = true
						return
					}
					panic(r)
				}
			}()
			p.Parse(cx, tc.text)
		}()
		if !interrupted {
			t.Errorf("%s: Parser.Parse did not poll", tc.name)
		}
	}
}

func BenchmarkValidNumbers(b *testing.B) {
	text := wtf8.String("[" + strings.Repeat("3.14159265358979323846,-1.234567890123456789e+100,0.00000000000000000000000001,", 200) + "0]")
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := json.Valid(nil, text); !ok {
			b.Fatal("expected valid JSON")
		}
	}
}

func BenchmarkScanNumberHighPrecFloat(b *testing.B) {
	s := wtf8.String("3.14159265358979323846e-100")
	b.ReportAllocs()
	for b.Loop() {
		if _, _, ok := json.ScanNumber(nil, s, 0); !ok {
			b.Fatal("expected valid number")
		}
	}
}

func BenchmarkStringifyIndent(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	var p json.Parser
	nested := p.Parse(cx, wtf8.String(`{"a":[1,2,3,{"b":{"c":[4,5,6],"d":{"e":7,"f":"hello"}}},{"g":[8,9,10]}],"h":{"i":[1,2,3,4,5],"j":{"k":{"l":true}}}}`))
	for _, tc := range []struct {
		name  string
		space value.Value
	}{
		{name: "Spaces", space: value.Number(2)},
		{name: "SurrogateJoin", space: cx.NewString(wtf8Of(0xDC00, 0xD800))},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var s json.Stringifier
			b.ReportAllocs()
			for b.Loop() {
				_ = s.Stringify(cx, nested, value.Undefined, tc.space)
			}
		})
	}
}

func BenchmarkStringifyRawJSON(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	elems := make([]value.Value, 200)
	for i := range elems {
		elems[i] = json.RawJSON(cx, cx.NewString("12345"))
	}
	v := value.ObjectValue(cx.NewArray(elems))
	var s json.Stringifier
	b.ReportAllocs()
	for b.Loop() {
		_ = s.Stringify(cx, v, value.Undefined, value.Undefined)
	}
}

func BenchmarkStringifySparseArray(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	arr := cx.NewArray(nil)
	cx.Set(arr, value.NamedKey(cx.Intern("length")), value.Number(200))
	for i := 0; i < 200; i += 10 {
		cx.CreateDataPropertyOrThrow(arr, value.IndexKey(uint32(i)), value.Number(float64(i)))
	}
	v := value.ObjectValue(arr)
	var s json.Stringifier
	b.ReportAllocs()
	for b.Loop() {
		_ = s.Stringify(cx, v, value.Undefined, value.Undefined)
	}
}

func TestStringifySurrogateJoinIndent(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	var p json.Parser
	nested := p.Parse(cx, wtf8.String(`{"a":{"b":[1,2]},"c":3}`))
	for _, gap := range []wtf8.String{
		wtf8Of(0xDC00, 0xD800),
		wtf8Of(0xDC00, 'x', 0xD800),
	} {
		var s json.Stringifier
		got := s.Stringify(cx, nested, value.Undefined, cx.NewString(gap)).String()
		var want wtf8.Buffer
		indent := func(n int) {
			want.WriteByte('\n')
			for range n {
				want.WriteString(gap)
			}
		}
		want.WriteByte('{')
		indent(1)
		want.WriteString(`"a": {`)
		indent(2)
		want.WriteString(`"b": [`)
		indent(3)
		want.WriteString(`1,`)
		indent(3)
		want.WriteString(`2`)
		indent(2)
		want.WriteByte(']')
		indent(1)
		want.WriteString(`},`)
		indent(1)
		want.WriteString(`"c": 3`)
		indent(0)
		want.WriteByte('}')
		if got != want.String() {
			t.Errorf("gap=%x:\ngot  %x\nwant %x", string(gap), string(got), string(want.String()))
		}
	}
}

func TestStringifyArray(t *testing.T) {
	t.Run("DensePrimitives", func(t *testing.T) {
		cx, _ := engine.NewExecutionContext(nil)
		var s json.Stringifier
		negZero := math.Copysign(0, -1)
		elems := []value.Value{
			value.Number(0),
			value.Number(negZero),
			value.Number(42),
			value.Number(-123.5),
			value.Number(math.NaN()),
			value.Number(math.Inf(1)),
			value.Number(math.Inf(-1)),
			cx.NewString(""),
			cx.NewString("short"),
			cx.NewString("a\"b\\c\n\t"),
			cx.NewString("a longer string without escapes"),
			cx.NewString("longer\x00\x1f\b\f\r\"\\escape"),
			cx.NewString(wtf8Of(0xD83D, 0xDE00, 0xD800)),
			value.True,
			value.False,
			value.Null,
			value.Undefined,
			value.ObjectValue(cx.NewSymbol("sym", true)),
		}
		arr := value.ObjectValue(cx.NewArray(elems))
		got := s.Stringify(cx, arr, value.Undefined, value.Undefined).String()
		want := `[0,0,42,-123.5,null,null,null,"","short","a\"b\\c\n\t","a longer string without escapes","longer\u0000\u001f\b\f\r\"\\escape","` + wtf8Of(0xD83D, 0xDE00) + `\ud800",true,false,null,null,null]`
		if got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	})

	t.Run("PackedNumbers", func(t *testing.T) {
		cx, _ := engine.NewExecutionContext(nil)
		var s json.Stringifier
		// Large enough to trigger packed ints and packed floats.
		intElems := make([]value.Value, 64)
		var wantInts strings.Builder
		wantInts.WriteByte('[')
		for i := range intElems {
			if i > 0 {
				wantInts.WriteByte(',')
			}
			v := i - 32
			intElems[i] = value.Number(float64(v))
			if v < 0 {
				wantInts.WriteByte('-')
				v = -v
			}
			if v >= 10 {
				wantInts.WriteByte(byte('0' + v/10))
			}
			wantInts.WriteByte(byte('0' + v%10))
		}
		wantInts.WriteByte(']')
		gotInts := s.Stringify(cx, value.ObjectValue(cx.NewArray(intElems)), value.Undefined, value.Undefined).String()
		if gotInts != wtf8.String(wantInts.String()) {
			t.Errorf("packed ints:\ngot  %s\nwant %s", gotInts, wantInts.String())
		}

		floatElems := make([]value.Value, 40)
		for i := range floatElems {
			floatElems[i] = value.Number(float64(i) + 0.5)
		}
		floatElems[0] = value.Number(math.Copysign(0, -1))
		floatElems[1] = value.Number(math.NaN())
		floatElems[2] = value.Number(math.Inf(1))
		floatElems[3] = value.Number(math.Inf(-1))
		gotFloats := s.Stringify(cx, value.ObjectValue(cx.NewArray(floatElems)), value.Undefined, value.Undefined).String()
		if !strings.HasPrefix(string(gotFloats), "[0,null,null,null,4.5,5.5,") {
			t.Errorf("packed floats: unexpected prefix: %s", gotFloats)
		}
	})

	t.Run("ObjectsAndToJSON", func(t *testing.T) {
		cx, _ := engine.NewExecutionContext(nil)
		var s json.Stringifier
		var keys []wtf8.String
		makeObj := func(ret value.Value) value.Value {
			o := cx.NewOrdinaryObject()
			cx.Set(o, value.NamedKey(cx.Intern("toJSON")), cx.NewFunction("toJSON", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
				if len(args) > 0 && args[0].IsString() {
					keys = append(keys, args[0].String())
				}
				return ret
			}))
			return value.ObjectValue(o)
		}
		boxedNumObj := cx.NewNumberObject(7, cx.Intrinsic(value.IntrinsicNumberPrototype))
		cx.Set(boxedNumObj, value.NamedKey(cx.Intern("valueOf")), cx.NewFunction("valueOf", func(*engine.ExecutionContext, value.Value, []value.Value) value.Value {
			return value.Number(7)
		}))
		boxedNum := value.ObjectValue(boxedNumObj)
		boxedBool := value.ObjectValue(cx.NewBooleanObject(true, cx.Intrinsic(value.IntrinsicBooleanPrototype)))
		fn := cx.NewFunction("f", func(*engine.ExecutionContext, value.Value, []value.Value) value.Value {
			return value.Undefined
		})
		arr := value.ObjectValue(cx.NewArray([]value.Value{
			value.Number(1),
			makeObj(cx.NewString("ok")),
			makeObj(value.Undefined),
			boxedNum,
			boxedBool,
			fn,
			json.RawJSON(cx, cx.NewString("99")),
		}))
		got := s.Stringify(cx, arr, value.Undefined, value.Undefined).String()
		want := wtf8.String(`[1,"ok",null,7,true,null,99]`)
		if got != want {
			t.Errorf("got %s, want %s", got, want)
		}
		if len(keys) != 2 || keys[0] != "1" || keys[1] != "2" {
			t.Errorf("toJSON keys = %v, want [1 2]", keys)
		}
	})

	t.Run("BigInt", func(t *testing.T) {
		cx, _ := engine.NewExecutionContext(nil)
		builtin.Install(cx)
		var s json.Stringifier
		stringify := cx.NewFunction("stringify", func(cx *engine.ExecutionContext, _ value.Value, args []value.Value) value.Value {
			return s.Stringify(cx, args[0], value.Undefined, value.Undefined)
		})
		largeBig, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
		for _, tc := range []struct {
			name string
			val  value.Value
		}{
			{
				name: "small",
				val:  cx.NewBigIntInt64(42),
			},
			{
				name: "large",
				val:  cx.NewBigInt(largeBig),
			},
		} {
			arr := value.ObjectValue(cx.NewArray([]value.Value{value.Number(1), tc.val}))
			_, err := cx.HostCall(stringify, value.Undefined, []value.Value{arr})
			if e, ok := errors.AsType[*value.Error](err); !ok || !e.Value.IsObject() || cx.ProtoOf(e.Value.Object()) != cx.Intrinsic(value.IntrinsicTypeErrorPrototype) {
				t.Errorf("%s BigInt: got %v, want TypeError", tc.name, err)
			}
		}

		// With BigInt.prototype.toJSON defined, BigInt elements must fall back to serialize with index keys.
		var keys []wtf8.String
		bigProto := cx.Intrinsic(value.IntrinsicBigIntPrototype)
		cx.Set(bigProto, value.NamedKey(cx.Intern("toJSON")), cx.NewFunction("toJSON", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
			if len(args) > 0 && args[0].IsString() {
				keys = append(keys, args[0].String())
			}
			return cx.ToStringValue(this)
		}))
		arr := value.ObjectValue(cx.NewArray([]value.Value{
			value.Number(1),
			cx.NewBigIntInt64(42),
			cx.NewBigInt(largeBig),
		}))
		got := s.Stringify(cx, arr, value.Undefined, value.Undefined).String()
		want := wtf8.String(`[1,"42","123456789012345678901234567890"]`)
		if got != want {
			t.Errorf("BigInt with toJSON: got %s, want %s", got, want)
		}
		if len(keys) != 2 || keys[0] != "1" || keys[1] != "2" {
			t.Errorf("BigInt toJSON keys = %v, want [1 2]", keys)
		}
	})

	t.Run("SparseAndPrototype", func(t *testing.T) {
		cx, _ := engine.NewExecutionContext(nil)
		var s json.Stringifier
		arr := cx.NewArray(nil)
		cx.Set(arr, value.NamedKey(cx.Intern("length")), value.Number(4))
		cx.CreateDataPropertyOrThrow(arr, value.IndexKey(0), value.Number(10))
		cx.CreateDataPropertyOrThrow(arr, value.IndexKey(3), cx.NewString("end"))
		got := s.Stringify(cx, value.ObjectValue(arr), value.Undefined, value.Undefined).String()
		if want := wtf8.String(`[10,null,null,"end"]`); got != want {
			t.Errorf("sparse: got %s, want %s", got, want)
		}

		// Inherited index property should be read for holes.
		arrProto := cx.Intrinsic(value.IntrinsicArrayPrototype)
		cx.CreateDataPropertyOrThrow(arrProto, value.IndexKey(1), cx.NewString("proto"))
		got = s.Stringify(cx, value.ObjectValue(arr), value.Undefined, value.Undefined).String()
		if want := wtf8.String(`[10,"proto",null,"end"]`); got != want {
			t.Errorf("sparse with proto: got %s, want %s", got, want)
		}
	})

	t.Run("ReplacerAndIndent", func(t *testing.T) {
		cx, _ := engine.NewExecutionContext(nil)
		var s json.Stringifier
		arr := value.ObjectValue(cx.NewArray([]value.Value{
			value.Number(1),
			cx.NewString("two"),
			value.True,
			value.Null,
			value.Undefined,
		}))

		// Replacer function must run for dense primitive elements too.
		var seen []wtf8.String
		replacer := cx.NewFunction("replacer", func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
			k := args[0].String()
			v := args[1]
			if k != "" {
				seen = append(seen, k)
			}
			if v.IsNumber() {
				return value.Number(v.Number() * 10)
			}
			if v.IsBool() {
				return value.Undefined
			}
			return v
		})
		got := s.Stringify(cx, arr, replacer, value.Undefined).String()
		if want := wtf8.String(`[10,"two",null,null,null]`); got != want {
			t.Errorf("replacer: got %s, want %s", got, want)
		}
		if len(seen) != 5 || seen[0] != "0" || seen[4] != "4" {
			t.Errorf("replacer keys = %v, want [0 1 2 3 4]", seen)
		}

		// Replacer array does not filter array elements.
		propList := value.ObjectValue(cx.NewArray([]value.Value{cx.NewString("0")}))
		got = s.Stringify(cx, arr, propList, value.Number(2)).String()
		want := wtf8.String("[\n  1,\n  \"two\",\n  true,\n  null,\n  null\n]")
		if got != want {
			t.Errorf("replacer array + indent:\ngot  %q\nwant %q", got, want)
		}
	})

	t.Run("PollsOnLongDenseArray", func(t *testing.T) {
		cx, host := engine.NewExecutionContext(nil)
		elems := make([]value.Value, 2048)
		for i := range elems {
			elems[i] = value.Number(float64(i))
		}
		arr := value.ObjectValue(cx.NewArray(elems))
		sentinel := errors.New("interrupted")
		host.Interrupt(sentinel)
		var s json.Stringifier
		interrupted := false
		func() {
			defer func() {
				if r := recover(); r != nil {
					if sig, ok := r.(*value.InterruptSignal); ok && sig.Cause == sentinel {
						interrupted = true
						return
					}
					panic(r)
				}
			}()
			_ = s.Stringify(cx, arr, value.Undefined, value.Undefined)
		}()
		if !interrupted {
			t.Errorf("Stringify did not poll on long dense array")
		}
	})

	t.Run("LongStringInDenseArrayPolls", func(t *testing.T) {
		cx, host := engine.NewExecutionContext(nil)
		longStr := cx.NewString(wtf8.String(strings.Repeat("a", (1<<20)+16)))
		arr := value.ObjectValue(cx.NewArray([]value.Value{longStr}))
		sentinel := errors.New("interrupted")
		host.Interrupt(sentinel)
		var s json.Stringifier
		interrupted := false
		func() {
			defer func() {
				if r := recover(); r != nil {
					if sig, ok := r.(*value.InterruptSignal); ok && sig.Cause == sentinel {
						interrupted = true
						return
					}
					panic(r)
				}
			}()
			_ = s.Stringify(cx, arr, value.Undefined, value.Undefined)
		}()
		if !interrupted {
			t.Errorf("Stringify did not poll when escaping long string in dense array")
		}
	})
}

func BenchmarkStringifyDenseArray(b *testing.B) {
	const n = 1000
	cx, _ := engine.NewExecutionContext(nil)

	ints := make([]value.Value, n)
	floats := make([]value.Value, n)
	shortStrs := make([]value.Value, n)
	longStrs := make([]value.Value, n)
	bools := make([]value.Value, n)
	mixed := make([]value.Value, n)
	for i := range n {
		ints[i] = value.Number(float64(i))
		floats[i] = value.Number(float64(i) + 0.25)
		shortStrs[i] = cx.NewString("item")
		longStrs[i] = cx.NewString("a somewhat longer plain string")
		bools[i] = value.Bool(i%2 == 0)
		switch i % 5 {
		case 0:
			mixed[i] = value.Number(float64(i))
		case 1:
			mixed[i] = cx.NewString("val")
		case 2:
			mixed[i] = value.Bool(i%2 == 0)
		case 3:
			mixed[i] = value.Null
		case 4:
			mixed[i] = value.Undefined
		}
	}

	cases := []struct {
		name string
		val  value.Value
	}{
		{"Ints", value.ObjectValue(cx.NewArray(ints))},
		{"Floats", value.ObjectValue(cx.NewArray(floats))},
		{"ShortStrings", value.ObjectValue(cx.NewArray(shortStrs))},
		{"LongStrings", value.ObjectValue(cx.NewArray(longStrs))},
		{"Bools", value.ObjectValue(cx.NewArray(bools))},
		{"MixedPrimitives", value.ObjectValue(cx.NewArray(mixed))},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			var s json.Stringifier
			b.ReportAllocs()
			for b.Loop() {
				_ = s.Stringify(cx, tc.val, value.Undefined, value.Undefined)
			}
		})
	}
}

func sharesBacking(parent, child wtf8.String) bool {
	if len(parent) == 0 || len(child) == 0 {
		return false
	}
	pBase := uintptr(unsafe.Pointer(unsafe.StringData(string(parent))))
	cBase := uintptr(unsafe.Pointer(unsafe.StringData(string(child))))
	return cBase >= pBase && cBase+uintptr(len(child)) <= pBase+uintptr(len(parent))
}

func TestParseValueStringBacking(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	var p json.Parser

	// Small owned source: unescaped string shares backing.
	smallOwned := cx.NewOwnedString(wtf8.String(`"` + strings.Repeat("a", 100) + `"`))
	gotSmall := p.ParseValue(cx, smallOwned)
	if !sharesBacking(smallOwned.String(), gotSmall.String()) {
		t.Error("ParseValue on small owned source did not share backing for unescaped string")
	}

	// Large source: unescaped 100-byte string detaches so it does not pin the source.
	large := cx.NewOwnedString(wtf8.String(`"` + strings.Repeat("a", 100) + `"` + strings.Repeat(" ", 5000)))
	gotLarge := p.ParseValue(cx, large)
	if sharesBacking(large.String(), gotLarge.String()) {
		t.Error("ParseValue on large source unexpectedly shared backing for 100-byte string")
	}

	// Escaped string from small owned source: freshly built, does not share source backing.
	escapedSrc := cx.NewOwnedString(wtf8.String(`"\u00e9` + strings.Repeat("x", 100) + `"`))
	gotEscaped := p.ParseValue(cx, escapedSrc)
	if sharesBacking(escapedSrc.String(), gotEscaped.String()) {
		t.Error("ParseValue on escaped string unexpectedly shared source backing")
	}
	if got, want := gotEscaped.StringLength(), 101; got != want {
		t.Errorf("ParseValue on escaped non-ASCII string length = %d, want %d", got, want)
	}
}

func TestStringifyObjectValueBeforeKey(t *testing.T) {
	t.Run("formatting_and_rotation", func(t *testing.T) {
		cx, _ := engine.NewExecutionContext(nil)
		var s json.Stringifier
		longKey := strings.Repeat("k", 300)
		longVal := strings.Repeat("v", 300)
		o := cx.NewOrdinaryObject()
		cx.Define(o, cx.Intern("u"), value.Undefined, value.FlagsData)
		cx.Define(o, cx.Intern("a"), value.Number(1), value.FlagsData)
		nested := cx.NewOrdinaryObject()
		cx.Define(nested, cx.Intern("x"), cx.NewString(wtf8.String(longVal)), value.FlagsData)
		cx.Define(o, cx.Intern(wtf8.String(longKey)), value.ObjectValue(nested), value.FlagsData)
		cx.Define(o, cx.Intern("b"), value.True, value.FlagsData)

		got := s.Stringify(cx, value.ObjectValue(o), value.Undefined, cx.NewString("  "))
		want := "{\n  \"a\": 1,\n  \"" + longKey + "\": {\n    \"x\": \"" + longVal + "\"\n  },\n  \"b\": true\n}"
		if string(got.String()) != want {
			t.Errorf("Stringify = %q, want %q", got.String(), want)
		}
	})

	t.Run("oversized_key_omitted_or_value_throws_first", func(t *testing.T) {
		if testing.Short() || runtime.GOARCH == "wasm" {
			t.Skip("allocates a large key near MaxStringLength/6")
		}
		t.Cleanup(runtime.GC)

		cx, _ := engine.NewExecutionContext(nil)
		builtin.Install(cx)
		var s json.Stringifier
		keyText := wtf8.String(strings.Repeat("\x00", limits.MaxStringLength/6+1))
		key := cx.Intern(keyText)

		// Omitted values (undefined, symbol, callable) must skip quoting key.
		omittedVals := []struct {
			name string
			val  value.Value
		}{
			{
				name: "undefined",
				val:  value.Undefined,
			},
			{
				name: "symbol",
				val:  value.ObjectValue(cx.NewSymbol("s", true)),
			},
			{
				name: "function",
				val: cx.NewFunction("f", func(*engine.ExecutionContext, value.Value, []value.Value) value.Value {
					return value.Undefined
				}),
			},
		}
		for _, tc := range omittedVals {
			o := cx.NewOrdinaryObject()
			cx.Define(o, key, tc.val, value.FlagsData)
			got := s.Stringify(cx, value.ObjectValue(o), value.Undefined, value.Undefined)
			if string(got.String()) != "{}" {
				t.Errorf("%s: got %q, want \"{}\"", tc.name, got.String())
			}
		}

		stringifyErrName := func(o *value.Object) string {
			t.Helper()
			fn := cx.NewFunction("run", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
				return s.Stringify(cx, value.ObjectValue(o), value.Undefined, value.Undefined)
			})
			cx.Run(func() {
				cx.Set(cx.Global(), cx.KeyOfString("runStringify"), fn)
			})
			sc, err := cx.ParseScript(nil, "catch.js", wtf8.String(`
				(() => {
					try {
						runStringify();
						return "";
					} catch (e) {
						return e.name;
					}
				})();
			`))
			if err != nil {
				t.Fatal(err)
			}
			v, _, err := sc.ScriptEvaluation()
			if err != nil {
				t.Fatalf("ScriptEvaluation: %v", err)
			}
			return string(v.String())
		}

		// BigInt value must throw TypeError before key quoting throws RangeError.
		oBig := cx.NewOrdinaryObject()
		cx.Define(oBig, key, cx.NewBigInt(big.NewInt(1)), value.FlagsData)
		if name := stringifyErrName(oBig); name != "TypeError" {
			t.Errorf("BigInt error name = %q, want \"TypeError\"", name)
		}

		// Throwing toJSON must throw its own error before key quoting throws RangeError.
		oToJSON := cx.NewOrdinaryObject()
		inner := cx.NewOrdinaryObject()
		cx.Define(inner, cx.Intern("toJSON"), cx.NewFunction("toJSON", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
			cx.ThrowTypeError("boom")
			return value.Undefined
		}), value.FlagsData)
		cx.Define(oToJSON, key, value.ObjectValue(inner), value.FlagsData)
		if name := stringifyErrName(oToJSON); name != "TypeError" {
			t.Errorf("toJSON error name = %q, want \"TypeError\"", name)
		}

		// A serializable value with the oversized key still throws RangeError.
		oNum := cx.NewOrdinaryObject()
		cx.Define(oNum, key, value.Number(1), value.FlagsData)
		if name := stringifyErrName(oNum); name != "RangeError" {
			t.Errorf("oversized key error name = %q, want \"RangeError\"", name)
		}
	})
}

func TestStringifyRotateTailLarge(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	var s json.Stringifier

	const bigLen = value.PollChunk + 1024
	bigStr := strings.Repeat("a", bigLen)
	medKey := strings.Repeat("k", 512)

	makeWrappedString := func(text string) value.Value {
		inner := cx.NewOrdinaryObject()
		cx.Define(inner, cx.Intern("v"), cx.NewString(wtf8.FromValidUTF8(nil, text)), value.FlagsData)
		return value.ObjectValue(inner)
	}

	cases := []struct {
		name string
		key  string
		val  value.Value
		want string
	}{
		{
			name: "smallKeyLargeValue",
			key:  "k",
			val:  makeWrappedString(bigStr),
			want: `{"k":{"v":"` + bigStr + `"}}`,
		},
		{
			name: "largeKeySmallValue",
			key:  bigStr,
			val:  value.ObjectValue(cx.NewOrdinaryObject()),
			want: `{"` + bigStr + `":{}}`,
		},
		{
			name: "largeKeyLargeValue",
			key:  medKey,
			val:  makeWrappedString(bigStr),
			want: `{"` + medKey + `":{"v":"` + bigStr + `"}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := cx.NewOrdinaryObject()
			cx.Define(o, cx.Intern(wtf8.FromValidUTF8(nil, tc.key)), tc.val, value.FlagsData)
			got := s.Stringify(cx, value.ObjectValue(o), value.Undefined, value.Undefined)
			if string(got.String()) != tc.want {
				t.Errorf("len(got) = %d, len(want) = %d", len(got.String()), len(tc.want))
			}
		})
	}
}

func TestStringifyIndentLimit(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	var p json.Parser
	v := p.Parse(cx, `[{"a":[0]}]`)
	gap := wtf8.String(strings.Repeat("\uFFFF", 10))
	space := cx.NewString(gap)
	var s json.Stringifier
	want := s.Stringify(cx, v, value.Undefined, space).String()
	if got := json.StringifyLimit(cx, v, space, len(want)).String(); got != want {
		t.Errorf("at limit: got %q, want %q", got, want)
	}
	// The inner array's closing indentation starts after its only value.
	for _, limit := range []int{len(gap), strings.Index(string(want), "0") + 1 + len(gap)} {
		fn := cx.NewFunction("stringify", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
			return json.StringifyLimit(cx, v, space, limit)
		})
		_, err := cx.HostCall(fn, value.Undefined, nil)
		if e, ok := errors.AsType[*value.Error](err); !ok || !e.Value.IsObject() || cx.ProtoOf(e.Value.Object()) != cx.Intrinsic(value.IntrinsicRangeErrorPrototype) {
			t.Errorf("limit %d: got %v, want RangeError", limit, err)
		}
	}
}

func TestStringifyDeepObjectArrayReplacer(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	const (
		depth       = 200
		numReplacer = 2000
	)
	nextKey := cx.Intern("next")
	cur := cx.NewOrdinaryObject()
	for range depth {
		outer := cx.NewOrdinaryObject()
		cx.Define(outer, nextKey, value.ObjectValue(cur), value.FlagsData)
		cur = outer
	}

	props := make([]value.Value, numReplacer)
	props[0] = cx.NewString("next")
	for i := 1; i < numReplacer; i++ {
		props[i] = cx.NewString(wtf8.String("k" + strconv.Itoa(i)))
	}
	replacer := value.ObjectValue(cx.NewArray(props))

	var s json.Stringifier
	got := s.Stringify(cx, value.ObjectValue(cur), replacer, value.Undefined).String()
	want := wtf8.String(strings.Repeat(`{"next":`, depth) + `{}` + strings.Repeat(`}`, depth))
	if got != want {
		t.Errorf("got len=%d, want len=%d", len(got), len(want))
	}
	keysCap, getCachesCap := s.ScratchCaps()
	if keysCap != 0 {
		t.Errorf("keysCap = %d, want 0 (w.props must not be copied into w.keys)", keysCap)
	}
	if getCachesCap > 2*numReplacer {
		t.Errorf("getCachesCap = %d, want <= %d (must not scale with depth * len(replacer))", getCachesCap, 2*numReplacer)
	}
}

func TestStringifyProxyArrayReplacerLimit(t *testing.T) {
	prev := value.SetMaxValueSliceLen(128)
	defer value.SetMaxValueSliceLen(prev)

	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	script, err := cx.ParseScript(nil, "proxy_replacer_limit.js", `
		const replacer = new Proxy([], {
			get(target, prop) {
				if (prop === "length") return 1000;
				return "k" + String(prop);
			}
		});
		let threw = false;
		try {
			JSON.stringify({ k0: 1 }, replacer);
		} catch (e) {
			threw = e instanceof RangeError;
		}
		threw;
	`)
	if err != nil {
		t.Fatalf("ParseScript: %v", err)
	}
	v, _, err := script.ScriptEvaluation()
	if err != nil {
		t.Fatalf("ScriptEvaluation: %v", err)
	}
	if !v.IsBool() || !value.ToBoolean(v) {
		t.Errorf("Proxy Array replacer past limit: got %v, want RangeError", v)
	}
}

func TestParseDeepNestingWithoutReviver(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	depth := limits.MaxJSONDepth + 1
	cases := []struct {
		name string
		src  wtf8.String
	}{
		{
			name: "array",
			src:  wtf8.String(strings.Repeat("[", depth) + "0" + strings.Repeat("]", depth)),
		},
		{
			name: "object",
			src:  wtf8.String(strings.Repeat(`{"a":`, depth) + "0" + strings.Repeat("}", depth)),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var p json.Parser
			fn := cx.NewFunction("parse", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
				return p.Parse(cx, tc.src)
			})
			_, err := cx.HostCall(fn, value.Undefined, nil)
			if e, ok := errors.AsType[*value.Error](err); !ok || !e.Value.IsObject() || cx.ProtoOf(e.Value.Object()) != cx.Intrinsic(value.IntrinsicRangeErrorPrototype) {
				t.Errorf("Parse(%s, depth=%d) = %v, want RangeError", tc.name, depth, err)
			}
		})
	}
}

func TestParseReviverDuplicateKeys(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	const dupCount = 100001
	var b strings.Builder
	b.Grow(dupCount*6 + 16)
	b.WriteByte('{')
	for i := 1; i <= dupCount; i++ {
		if i > 1 {
			b.WriteByte(',')
		}
		b.WriteString(`"a":`)
		b.WriteString(strconv.Itoa(i))
	}
	b.WriteByte('}')
	srcVal := cx.NewString(wtf8.String(b.String()))

	var (
		p            json.Parser
		keysLen      int
		entriesLen   int
		indexLen     int
		gotVal       float64
		gotSource    wtf8.String
		reviverCalls int
	)
	reviver := cx.NewFunction("reviver", func(cx *engine.ExecutionContext, _ value.Value, args []value.Value) value.Value {
		if len(args) >= 3 && args[0].String() == "a" {
			reviverCalls++
			gotVal = args[1].Number()
			srcProp := cx.Get(args[2].Object(), cx.KeyOfString("source"))
			if srcProp.IsString() {
				gotSource = srcProp.String()
			}
		}
		return args[1]
	})
	fn := cx.NewFunction("run", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
		v, rec := p.ParseValueWithRecord(cx, srcVal)
		keysLen, entriesLen, indexLen = rec.ObjectRecordStats()
		return json.Revive(cx, srcVal, v, rec, reviver.Object())
	})
	if _, err := cx.HostCall(fn, value.Undefined, nil); err != nil {
		t.Fatalf("HostCall: %v", err)
	}
	if keysLen != 0 || entriesLen != 0 || indexLen != 1 {
		t.Errorf("ObjectRecordStats = (keys=%d, entries=%d, index=%d), want (0, 0, 1)", keysLen, entriesLen, indexLen)
	}
	if reviverCalls != 1 {
		t.Errorf("reviver calls for 'a' = %d, want 1", reviverCalls)
	}
	if gotVal != float64(dupCount) {
		t.Errorf("reviver value for 'a' = %v, want %d", gotVal, dupCount)
	}
	if wantSource := wtf8.String(strconv.Itoa(dupCount)); gotSource != wantSource {
		t.Errorf("reviver context.source for 'a' = %q, want %q", gotSource, wantSource)
	}
}

func TestParseReviverInterrupt(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	const count = 20000
	var b strings.Builder
	b.WriteByte('{')
	for i := range count {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`"a":1`)
	}
	b.WriteByte('}')
	srcVal := cx.NewString(wtf8.String(b.String()))

	cause := errors.New("json-parse-reviver-stop")
	cx.Interrupt(cause)
	var p json.Parser
	fn := cx.NewFunction("parse", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
		v, _ := p.ParseValueWithRecord(cx, srcVal)
		return v
	})
	_, err := cx.HostCall(fn, value.Undefined, nil)
	if !errors.Is(err, cause) {
		t.Errorf("ParseValueWithRecord error = %v, want %v", err, cause)
	}
}

func TestRawJSON(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	validInputs := []wtf8.String{
		`0`,
		`-1.5e+2`,
		`true`,
		`false`,
		`null`,
		`"hello\n\u0041"`,
	}
	for _, input := range validInputs {
		fn := cx.NewFunction("rawJSON", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
			return json.RawJSON(cx, cx.NewString(input))
		})
		v, err := cx.HostCall(fn, value.Undefined, nil)
		if err != nil {
			t.Errorf("RawJSON(%q): unexpected error: %v", input, err)
			continue
		}
		if !json.IsRawJSON(v) {
			t.Errorf("RawJSON(%q): IsRawJSON = false, want true", input)
		}
	}

	invalidInputs := []wtf8.String{
		``,
		` 1`,
		`1 `,
		`{}`,
		`[]`,
		`1 2`,
		`truefalse`,
		`01`,
		`"unterminated`,
	}
	for _, input := range invalidInputs {
		fn := cx.NewFunction("rawJSON", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
			return json.RawJSON(cx, cx.NewString(input))
		})
		if _, err := cx.HostCall(fn, value.Undefined, nil); err == nil {
			t.Errorf("RawJSON(%q): expected SyntaxError, got nil", input)
		}
	}
}

func TestParseEmptyContainerMaxDepth(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	isRangeError := func(err error) bool {
		e, ok := errors.AsType[*value.Error](err)
		return ok && e.Value.IsObject() && cx.ProtoOf(e.Value.Object()) == cx.Intrinsic(value.IntrinsicRangeErrorPrototype)
	}

	makeNested := func(depth int, array bool, inner string) wtf8.String {
		if array {
			return wtf8.String(strings.Repeat("[", depth) + inner + strings.Repeat("]", depth))
		}
		return wtf8.String(strings.Repeat(`{"a":`, depth-1) + "{" + inner + "}" + strings.Repeat("}", depth-1))
	}

	cases := []struct {
		name  string
		array bool
		inner string
	}{
		{
			name:  "empty array",
			array: true,
			inner: "",
		},
		{
			name:  "non-empty array",
			array: true,
			inner: "0",
		},
		{
			name:  "empty object",
			array: false,
			inner: "",
		},
		{
			name:  "non-empty object",
			array: false,
			inner: `"a":1`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var p json.Parser
			atLimit := makeNested(limits.MaxJSONDepth, tc.array, tc.inner)
			fnOK := cx.NewFunction("parseOK", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
				return p.Parse(cx, atLimit)
			})
			if _, err := cx.HostCall(fnOK, value.Undefined, nil); err != nil {
				t.Errorf("Parse at MaxJSONDepth (%d): unexpected error %v", limits.MaxJSONDepth, err)
			}

			overLimit := makeNested(limits.MaxJSONDepth+1, tc.array, tc.inner)
			fnFail := cx.NewFunction("parseFail", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
				return p.Parse(cx, overLimit)
			})
			if _, err := cx.HostCall(fnFail, value.Undefined, nil); !isRangeError(err) {
				t.Errorf("Parse at MaxJSONDepth+1 (%d): got %v, want RangeError", limits.MaxJSONDepth+1, err)
			}
		})
	}
}

func TestReentrantJSONDepthLimit(t *testing.T) {
	half := limits.MaxJSONDepth/2 + 10
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "stringify toJSON reentrancy",
			src: fmt.Sprintf(`
				function makeChain(n, leaf) {
					let o = leaf;
					for (let i = 0; i < n; i++) o = { a: o };
					return o;
				}
				const inner = makeChain(%d, {});
				const outer = makeChain(%d, { toJSON() { return JSON.stringify(inner); } });
				let threw = false;
				try {
					JSON.stringify(outer);
				} catch (e) {
					threw = e instanceof RangeError;
				}
				threw;
			`, half, half),
		},
		{
			name: "stringify getter reentrancy",
			src: fmt.Sprintf(`
				function makeChain(n, leaf) {
					let o = leaf;
					for (let i = 0; i < n; i++) o = { a: o };
					return o;
				}
				const inner = makeChain(%d, {});
				const leaf = {};
				Object.defineProperty(leaf, "x", {
					enumerable: true,
					get() { return JSON.stringify(inner); },
				});
				const outer = makeChain(%d, leaf);
				let threw = false;
				try {
					JSON.stringify(outer);
				} catch (e) {
					threw = e instanceof RangeError;
				}
				threw;
			`, half, half),
		},
		{
			name: "parse reviver reentrancy",
			src: fmt.Sprintf(`
				const text = "[".repeat(%d) + "1" + "]".repeat(%d);
				let entered = false;
				let threw = false;
				try {
					JSON.parse(text, function(k, v) {
						if (v === 1 && !entered) {
							entered = true;
							JSON.parse(text, function(k2, v2) { return v2; });
						}
						return v;
					});
				} catch (e) {
					threw = e instanceof RangeError;
				}
				threw;
			`, half, half),
		},
		{
			name: "mutual stringify and parse reviver reentrancy",
			src: fmt.Sprintf(`
				function makeChain(n, leaf) {
					let o = leaf;
					for (let i = 0; i < n; i++) o = { a: o };
					return o;
				}
				const text = "[".repeat(%d) + "1" + "]".repeat(%d);
				const outer = makeChain(%d, {
					toJSON() {
						return JSON.parse(text, function(k, v) { return v; });
					}
				});
				let threw = false;
				try {
					JSON.stringify(outer);
				} catch (e) {
					threw = e instanceof RangeError;
				}
				threw;
			`, half, half, half),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			script, err := cx.ParseScript(nil, tc.name+".js", wtf8.String(tc.src))
			if err != nil {
				t.Fatalf("ParseScript: %v", err)
			}
			v, _, err := script.ScriptEvaluation()
			if err != nil {
				t.Fatalf("ScriptEvaluation: %v", err)
			}
			if !v.IsBool() || !value.ToBoolean(v) {
				t.Errorf("%s: got %v, want true (RangeError caught)", tc.name, v)
			}
			if got := cx.JSONDepth(); got != 0 {
				t.Errorf("%s: JSONDepth after unwind = %d, want 0", tc.name, got)
			}
		})
	}
}

func TestParseEscapedMultiByteAcrossChunkBoundary(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	var p json.Parser
	prefix := strings.Repeat("a", 65535)
	src := wtf8.String(`"` + prefix + "\u3042\\n" + prefix + "\U0001F600\\t\"")
	v := p.Parse(cx, src)
	want := wtf8.String(prefix + "\u3042\n" + prefix + "\U0001F600\t")
	if v.String() != want {
		t.Errorf("Parse multi-byte chunk boundary mismatch: got len %d, want len %d", len(v.String()), len(want))
	}
}

func TestParseDetachesUnescapedStringFromLargeSource(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	var p json.Parser
	small := strings.Repeat("s", 500)
	src := wtf8.String(`{"a":"` + small + `","pad":"` + strings.Repeat("p", 8192) + `"}`)
	v := p.Parse(cx, src)
	aVal := cx.GetV(v, cx.Intern("a"))
	got := string(aVal.String())
	if got != small {
		t.Fatalf("parsed a len = %d, want %d", len(got), len(small))
	}
	srcBase := uintptr(unsafe.Pointer(unsafe.StringData(string(src))))
	gotBase := uintptr(unsafe.Pointer(unsafe.StringData(got)))
	if gotBase >= srcBase && gotBase+uintptr(len(got)) <= srcBase+uintptr(len(src)) {
		t.Error("Parser.Parse unescaped string retained large JSON source backing buffer")
	}
}
