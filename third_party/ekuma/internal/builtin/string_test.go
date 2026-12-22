// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/unorm"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestReplacementCapacity(t *testing.T) {
	if got := builtin.ReplacementCapacity(5, 3, 0, 2); got != 0 {
		t.Errorf("capacity for a negative estimate = %d, want 0", got)
	}
	if got := builtin.ReplacementCapacity(limits.MaxStringLength-2, 1, 2, 2); got != limits.MaxStringLength {
		t.Errorf("capacity at the limit = %d, want %d", got, limits.MaxStringLength)
	}
	if got := builtin.ReplacementCapacity(limits.MaxStringLength-1, 1, 2, 2); got != 0 {
		t.Errorf("capacity above the limit = %d, want 0", got)
	}
}

func TestAppendStringPartSurrogateBoundary(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	const hi = "\xed\xa0\x80" // U+D800 (3 WTF-8 bytes)
	const lo = "\xed\xb8\x80" // U+DE00 (3 WTF-8 bytes)

	// Joining a high surrogate and low surrogate saves 2 WTF-8 bytes (3 + 3 -> 4),
	// so length MaxStringLength-1 + "" + lo must succeed at exactly MaxStringLength.
	callAppend := cx.NewFunction("callAppend", func(cx *engine.ExecutionContext, _ value.Value, args []value.Value) value.Value {
		p := []value.Value{cx.NewString(hi)}
		l := limits.MaxStringLength - 1
		p, l = builtin.AppendStringPart(cx, p, l, cx.NewString(""))
		_, l = builtin.AppendStringPart(cx, p, l, args[0])
		return value.Number(float64(l))
	})

	v, err := cx.HostCall(callAppend, value.Undefined, []value.Value{cx.NewString(lo)})
	if err != nil {
		t.Fatalf("AppendStringPart joining surrogate at MaxStringLength threw: %v", err)
	}
	if !v.IsNumber() || int(v.Number()) != limits.MaxStringLength {
		t.Errorf("joined length = %v, want %d", v, limits.MaxStringLength)
	}

	// One extra byte past MaxStringLength after joining must still throw RangeError.
	if _, err := cx.HostCall(callAppend, value.Undefined, []value.Value{cx.NewString(lo + "a")}); err == nil {
		t.Errorf("AppendStringPart(lo + \"a\") at MaxStringLength-1 did not throw RangeError")
	}

	// Non-joining 3-byte string at MaxStringLength-1 must throw RangeError.
	if _, err := cx.HostCall(callAppend, value.Undefined, []value.Value{cx.NewString(hi)}); err == nil {
		t.Errorf("AppendStringPart(hi) at MaxStringLength-1 did not throw RangeError")
	}

	// Verify multi-arg String.prototype.concat and String.raw merge surrogates across empty parts.
	res := evalTestScript(t, cx, "surrogate_concat_raw.js", `
		const c = "\uD800".concat("", "\uDE00");
		const r = String.raw({ raw: ["\uD800", "\uDE00"] }, "");
		(c === "\u{10200}") + "," + (r === "\u{10200}") + "," + c.isWellFormed() + "," + r.isWellFormed();
	`)
	if got, want := string(res.String()), "true,true,true,true"; got != want {
		t.Errorf("concat/raw surrogate merge = %q, want %q", got, want)
	}
}

func TestStringHTMLEscaping(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	s, err := cx.ParseScript(nil, "html.js", wtf8.String(`"hi".anchor('a"b"c')`))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), wtf8.String(`<a name="a&quot;b&quot;c">hi</a>`); got != want {
		t.Errorf("anchor = %q, want %q", got, want)
	}
}

func TestApplyUntrustedLengthThrowsWithoutLargeAllocation(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	s, err := cx.ParseScript(nil, "apply.js", wtf8.String(`
		let caught;
		try {
			(function() {}).apply(null, {
				length: 1 << 24,
				get 0() { throw "boom"; },
			});
		} catch (e) {
			caught = e;
		}
		caught;
	`))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "boom" {
		t.Errorf("caught = %q, want \"boom\"", got)
	}
}

func TestStringPadAndCaseShortStrings(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	s, err := cx.ParseScript(nil, "pad_case.js", wtf8.String(`
		[
			"42".padStart(16, "0"),
			"42".padStart(16, "01"),
			"42".padStart(16, "012"),
			"42".padEnd(16, "012"),
			"42".padStart(16, "é"),
			"é".toUpperCase(),
			"É".toLowerCase(),
			"ß".toUpperCase(),
		].join("|");
	`))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	want := "0000000000000042|0101010101010142|0120120120120142|4201201201201201|éééééééééééééé42|É|é|SS"
	if got := string(v.String()); got != want {
		t.Errorf("pad/case:\ngot  %q\nwant %q", got, want)
	}
}

func TestStringRepeatAcrossChunks(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	v := evalTestScript(t, cx, "repeat.js", `("あ".repeat(1 << 19) + "!").repeat(2)`)
	want := strings.Repeat(strings.Repeat("あ", 1<<19)+"!", 2)
	if string(v.String()) != want {
		t.Error("repeat lost the position within a multibyte string across chunks")
	}
}

func TestReplaceSurrogateMergeAtMaxStringLength(t *testing.T) {
	if testing.Short() || runtime.GOARCH == "wasm" {
		t.Skip("allocates strings at MaxStringLength")
	}
	t.Cleanup(runtime.GC)

	const hi = "\xed\xa0\x80" // U+D800 (3 WTF-8 bytes)
	const lo = "\xed\xb0\x80" // U+DC00 (3 WTF-8 bytes)
	maxLen := limits.MaxStringLength

	runCase := func(t *testing.T, makeInput func() wtf8.String, expr string) {
		t.Helper()
		defer runtime.GC()
		cx, _ := engine.NewExecutionContext(nil)
		builtin.Install(cx)
		cx.Run(func() {
			cx.Set(cx.Global(), cx.KeyOfString("s"), cx.NewString(makeInput()))
		})
		script, err := cx.ParseScript(nil, "replace.js", wtf8.String(expr))
		if err != nil {
			t.Fatal(err)
		}
		v, _, err := script.ScriptEvaluation()
		if err != nil {
			t.Fatalf("%s threw: %v", expr, err)
		}
		if got := v.StringByteLength(); got != maxLen {
			t.Errorf("%s: byte length = %d, want %d", expr, got, maxLen)
		}
	}

	makeTrailingHigh := func() wtf8.String {
		var b strings.Builder
		b.Grow(maxLen - 1)
		chunk := strings.Repeat("a", 1<<20)
		for rem := maxLen - 5; rem > 0; {
			n := min(len(chunk), rem)
			b.WriteString(chunk[:n])
			rem -= n
		}
		b.WriteString(hi)
		b.WriteByte('X')
		return wtf8.String(b.String())
	}

	makeLeadingLowTail := func() wtf8.String {
		var b strings.Builder
		b.Grow(maxLen - 1)
		b.WriteByte('X')
		b.WriteString(lo)
		chunk := strings.Repeat("a", 1<<20)
		for rem := maxLen - 5; rem > 0; {
			n := min(len(chunk), rem)
			b.WriteString(chunk[:n])
			rem -= n
		}
		return wtf8.String(b.String())
	}

	t.Run("StringReplaceSegmentToReplacement", func(t *testing.T) {
		runCase(t, makeTrailingHigh, `s.replace("X", "\uDC00b")`)
	})
	t.Run("RegExpReplaceSegmentToReplacement", func(t *testing.T) {
		runCase(t, makeTrailingHigh, `s.replace(/X/, "\uDC00b")`)
	})
	t.Run("RegExpReplaceReplacementToTail", func(t *testing.T) {
		runCase(t, makeLeadingLowTail, `s.replace(/X/, "b\uD800")`)
	})
	t.Run("RegExpReplaceFunctionalToTail", func(t *testing.T) {
		runCase(t, makeLeadingLowTail, `s.replace(/X/g, () => "b\uD800")`)
	})
}

func TestStringConcatObjectOverflowNoBufferDoubling(t *testing.T) {
	if testing.Short() || runtime.GOARCH == "wasm" {
		t.Skip("allocates strings at MaxStringLength")
	}
	t.Cleanup(runtime.GC)

	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	cx.Run(func() {
		cx.Set(cx.Global(), cx.KeyOfString("maxStr"), cx.NewString(wtf8.String(strings.Repeat("a", limits.MaxStringLength))))
	})

	for _, receiver := range []string{`"0123456789abcdef"`, `"a"`} {
		script, err := cx.ParseScript(nil, "concat.js", wtf8.String(`
			(() => {
				try {
					`+receiver+`.concat({ toString() { return maxStr; } });
				} catch (e) {
					return e instanceof RangeError;
				}
				return false;
			})();
		`))
		if err != nil {
			t.Fatal(err)
		}
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		v, _, err := script.ScriptEvaluation()
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatalf("receiver %s: %v", receiver, err)
		}
		if !value.ToBoolean(v) {
			t.Fatalf("receiver %s: expected RangeError", receiver)
		}
		if delta := after.TotalAlloc - before.TotalAlloc; delta > 16<<20 {
			t.Errorf("receiver %s: TotalAlloc delta = %d bytes, want <= %d", receiver, delta, 16<<20)
		}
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

func TestStringProducerOwnedBacking(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	tests := []struct {
		name      string
		expr      string
		wantShare bool
	}{
		{
			name:      "padStart ASCII",
			expr:      `'x'.padStart(2000, 'a')`,
			wantShare: true,
		},
		{
			name:      "padEnd ASCII",
			expr:      `'x'.padEnd(2000, 'a')`,
			wantShare: true,
		},
		{
			name:      "padEnd non-ASCII",
			expr:      `'é'.padEnd(1000, 'é')`,
			wantShare: true,
		},
		{
			name:      "toLowerCase ASCII",
			expr:      `('A'.repeat(2000)).toLowerCase()`,
			wantShare: true,
		},
		{
			name:      "toUpperCase ASCII",
			expr:      `('a'.repeat(2000)).toUpperCase()`,
			wantShare: true,
		},
		{
			name:      "join packed int32",
			expr:      `new Array(500).fill(0).join('')`,
			wantShare: true,
		},
		{
			name:      "join packed float64",
			expr:      `new Array(500).fill(1.5).join('')`,
			wantShare: true,
		},
		{
			name:      "join short strings",
			expr:      `new Array(500).fill('a').join(',')`,
			wantShare: true,
		},
		{
			name:      "join non-short ASCII strings",
			expr:      `['a'.repeat(500), 'b'.repeat(500)].join(',')`,
			wantShare: true,
		},
		{
			name:      "concat three strings",
			expr:      `'c' + 'a'.repeat(1000) + 'b'.repeat(999)`,
			wantShare: true,
		},
		{
			name:      "String.prototype.concat",
			expr:      `('a'.repeat(1000)).concat('b'.repeat(999), 'c')`,
			wantShare: true,
		},
		{
			name:      "string plus number",
			expr:      `'a'.repeat(1990) + 1234567890`,
			wantShare: true,
		},
		{
			name:      "number plus string",
			expr:      `1234567890 + 'a'.repeat(1990)`,
			wantShare: true,
		},
		{
			name:      "replace small string",
			expr:      `('a'.repeat(500) + 'fox' + 'b'.repeat(500)).replace('fox', 'cat')`,
			wantShare: true,
		},
		{
			name:      "replaceAll small string",
			expr:      `('a'.repeat(500) + 'fox' + 'b'.repeat(500)).replaceAll('fox', 'cat')`,
			wantShare: true,
		},
		{
			name:      "replace small regexp",
			expr:      `('é' + 'a'.repeat(500) + 'fox' + 'b'.repeat(500)).replace(/fox/g, 'cat')`,
			wantShare: true,
		},
		{
			name:      "decodeURIComponent",
			expr:      `decodeURIComponent('%41' + 'a'.repeat(1000))`,
			wantShare: true,
		},
		{
			name:      "encodeURIComponent",
			expr:      `encodeURIComponent(' ' + 'a'.repeat(1000))`,
			wantShare: true,
		},
		{
			name:      "escape",
			expr:      `escape(' ' + 'a'.repeat(1000))`,
			wantShare: true,
		},
		{
			name:      "unescape",
			expr:      `unescape('%41' + 'a'.repeat(1000))`,
			wantShare: true,
		},
		{
			name:      "replaceAll large builder detached",
			expr:      `('a'.repeat(3800) + 'Z'.repeat(9600)).replaceAll('Z'.repeat(9600), '')`,
			wantShare: false,
		},
		{
			name:      "replaceAll single-char large builder detached",
			expr:      `('a'.repeat(3800) + 'Z'.repeat(9600)).replaceAll('Z', '')`,
			wantShare: false,
		},
		{
			name:      "replaceAll callback large builder detached",
			expr:      `('a'.repeat(3800) + 'Z'.repeat(9600)).replaceAll('Z'.repeat(9600), () => '')`,
			wantShare: false,
		},
		{
			name:      "replace regexp non-ASCII large builder detached",
			expr:      `('é' + 'a'.repeat(3800) + 'Z'.repeat(9600)).replace(/Z+/g, '')`,
			wantShare: false,
		},
		{
			name:      "replace regexp callback large builder detached",
			expr:      `('é' + 'a'.repeat(3800) + 'Z'.repeat(9600)).replace(/Z+/g, () => '')`,
			wantShare: false,
		},
		{
			name:      "replace regexp callback trailing large builder detached",
			expr:      `('é' + 'a'.repeat(3800) + 'Z'.repeat(9600) + 'tail').replace(/Z+/g, () => '')`,
			wantShare: false,
		},
		{
			name:      "replace regexp ASCII kernel large builder detached",
			expr:      `('a'.repeat(3800) + 'Z'.repeat(9600)).replace(/Z+/g, '')`,
			wantShare: false,
		},
		{
			name:      "replace regexp ASCII kernel shrunk under 4K cloned as owned",
			expr:      `('a'.repeat(200) + 'Z'.repeat(3200)).replace(/Z/g, '')`,
			wantShare: true,
		},
		{
			name:      "replace regexp non-ASCII shrunk under 4K cloned as owned",
			expr:      `('é' + 'a'.repeat(200) + 'Z'.repeat(3200)).replace(/Z/g, '')`,
			wantShare: true,
		},
		{
			name:      "replaceAll non-ASCII shrunk under 4K cloned as owned",
			expr:      `('é' + 'a'.repeat(200) + 'Z'.repeat(3200)).replaceAll('Z', '')`,
			wantShare: true,
		},
		{
			name:      "encodeURI large builder detached",
			expr:      `encodeURI('a'.repeat(3200) + ' '.repeat(200))`,
			wantShare: false,
		},
		{
			name:      "encodeURIComponent large builder detached",
			expr:      `encodeURIComponent('a'.repeat(3200) + ' '.repeat(200))`,
			wantShare: false,
		},
		{
			name:      "escape large builder detached",
			expr:      `escape('a'.repeat(3200) + ' '.repeat(200))`,
			wantShare: false,
		},
		{
			name:      "padStart ASCII large builder detached",
			expr:      `'x'.padStart(3800, 'a')`,
			wantShare: false,
		},
		{
			name:      "padEnd ASCII large builder detached",
			expr:      `'x'.padEnd(3800, 'a')`,
			wantShare: false,
		},
		{
			name:      "toLowerCase ASCII large builder detached",
			expr:      `('A'.repeat(3800)).toLowerCase()`,
			wantShare: false,
		},
		{
			name:      "toUpperCase ASCII large builder detached",
			expr:      `('a'.repeat(3800)).toUpperCase()`,
			wantShare: false,
		},
		{
			name:      "join packed int32 shrunk under 4K cloned as owned",
			expr:      `new Array(4000).fill(0).join('')`,
			wantShare: true,
		},
		{
			name:      "join packed int32 threshold shrunk under 4K cloned as owned",
			expr:      `new Array(1024).fill(0).join('')`,
			wantShare: true,
		},
		{
			name:      "join packed int32 large builder detached",
			expr:      `new Array(1900).fill(10).join('')`,
			wantShare: false,
		},
		{
			name:      "join packed int32 threshold builder detached",
			expr:      `new Array(1024).fill(10).join('')`,
			wantShare: false,
		},
		{
			name:      "Int32Array join sub-4K owned",
			expr:      `new Int32Array(200).fill(0).join(',')`,
			wantShare: true,
		},
		{
			name:      "Int32Array join shrunk under 4K cloned as owned",
			expr:      `new Int32Array(1024).fill(0).join('')`,
			wantShare: true,
		},
		{
			name:      "Int32Array join large builder detached",
			expr:      `new Int32Array(1024).fill(10).join('')`,
			wantShare: false,
		},
		{
			name:      "String.prototype.bold sub-4K owned",
			expr:      `('a'.repeat(1000)).bold()`,
			wantShare: true,
		},
		{
			name:      "join packed float64 large builder detached",
			expr:      `new Array(1024).fill(1.5).join('')`,
			wantShare: false,
		},
		{
			name:      "join short strings large builder detached",
			expr:      `new Array(1900).fill('a').join(',')`,
			wantShare: false,
		},
		{
			name:      "join non-short ASCII strings large builder detached",
			expr:      `['a'.repeat(1899), 'b'.repeat(1900)].join(',')`,
			wantShare: false,
		},
		{
			name:      "concat three strings large builder detached",
			expr:      `'c' + 'a'.repeat(1900) + 'b'.repeat(1899)`,
			wantShare: false,
		},
		{
			name:      "String.prototype.concat large builder detached",
			expr:      `('a'.repeat(1900)).concat('b'.repeat(1899), 'c')`,
			wantShare: false,
		},
		{
			name:      "string plus number large builder detached",
			expr:      `'a'.repeat(3790) + 1234567890`,
			wantShare: false,
		},
		{
			name:      "number plus string large builder detached",
			expr:      `1234567890 + 'a'.repeat(3790)`,
			wantShare: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := `(() => { const s = ` + tt.expr + `; return [s, s.slice(10, 160)]; })()`
			script, err := cx.ParseScript(nil, tt.name+".js", wtf8.String(src))
			if err != nil {
				t.Fatalf("ParseScript: %v", err)
			}
			v, _, err := script.ScriptEvaluation()
			if err != nil {
				t.Fatalf("ScriptEvaluation: %v", err)
			}
			var parent, child value.Value
			cx.Run(func() {
				arr := v.Object()
				parent = cx.Get(arr, value.IndexKey(0))
				child = cx.Get(arr, value.IndexKey(1))
			})
			if got := sharesBacking(parent.String(), child.String()); got != tt.wantShare {
				t.Errorf("sharesBacking = %v, want %v (parent len=%d, child len=%d)", got, tt.wantShare, len(parent.String()), len(child.String()))
			}
		})
	}
}

func BenchmarkStringPadAndCase(b *testing.B) {
	for _, tc := range []struct {
		name  string
		setup string
		src   string
	}{
		{
			name: "PadStartZeroLiteral",
			src:  `"42".padStart(16, "0")`,
		},
		{
			name:  "PadStartShortFill",
			setup: `var s = String.fromCharCode(52, 50); var fill = String.fromCharCode(48, 49);`,
			src:   `s.padStart(16, fill)`,
		},
		{
			name:  "PadStartShortFillRemainder",
			setup: `var s = String.fromCharCode(52, 50); var fill = String.fromCharCode(48, 49, 50);`,
			src:   `s.padStart(16, fill)`,
		},
		{
			name: "ToUpperCaseNonASCIILiteral",
			src:  `"é".toUpperCase()`,
		},
		{
			name:  "ToUpperCaseNonASCIIShort",
			setup: `var s = String.fromCharCode(0xe9);`,
			src:   `s.toUpperCase()`,
		},
		{
			name:  "ToLowerCaseNonASCIIShort",
			setup: `var s = String.fromCharCode(0xc9);`,
			src:   `s.toLowerCase()`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			if tc.setup != "" {
				setup, err := cx.ParseScript(nil, "setup.js", wtf8.String(tc.setup))
				if err != nil {
					b.Fatal(err)
				}
				if _, _, err := setup.ScriptEvaluation(); err != nil {
					b.Fatal(err)
				}
			}
			fnScript, err := cx.ParseScript(nil, "bench.js", wtf8.String(`(function() { return `+tc.src+`; })`))
			if err != nil {
				b.Fatal(err)
			}
			fnVal, _, err := fnScript.ScriptEvaluation()
			if err != nil {
				b.Fatal(err)
			}
			fnObj := fnVal.Object()
			b.ReportAllocs()
			for b.Loop() {
				_ = cx.Call(fnObj, value.Undefined)
			}
		})
	}
}

func TestReplaceAllEmptySurrogateMergePrecheck(t *testing.T) {
	if testing.Short() || runtime.GOARCH == "wasm" {
		t.Skip("allocates strings near MaxStringLength")
	}
	t.Cleanup(runtime.GC)

	const hi = "\xed\xa0\x80" // U+D800 (3 WTF-8 bytes)
	const lo = "\xed\xb0\x80" // U+DC00 (3 WTF-8 bytes)
	n := (limits.MaxStringLength - 3) / 4

	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	cx.Run(func() {
		cx.Set(cx.Global(), cx.KeyOfString("s"), cx.NewString(wtf8.String(strings.Repeat(hi, n))))
		cx.Set(cx.Global(), cx.KeyOfString("rep"), cx.NewString(wtf8.String(lo)))
	})
	script, err := cx.ParseScript(nil, "replaceall_surrogate.js", wtf8.String(`s.replaceAll("", rep)`))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := script.ScriptEvaluation()
	if err != nil {
		t.Fatalf("replaceAll threw: %v", err)
	}
	if got, want := v.StringByteLength(), 3+4*n; got != want {
		t.Errorf("byte length = %d, want %d", got, want)
	}
}

func TestStringReplaceAllFunctionalOrderBeforeOverflow(t *testing.T) {
	if testing.Short() || runtime.GOARCH == "wasm" {
		t.Skip("allocates strings near MaxStringLength/2")
	}
	t.Cleanup(runtime.GC)

	half := wtf8.String(strings.Repeat("a", limits.MaxStringLength/2+2))
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	cx.Run(func() {
		cx.Set(cx.Global(), cx.KeyOfString("half"), cx.NewString(half))
	})
	res := evalTestScript(t, cx, "replaceall_order.js", `
		const s = "x" + half + "x";
		let calls = 0;
		let errName = "";
		try {
			s.replaceAll("x", () => {
				calls++;
				if (calls === 1) return half;
				throw new TypeError("boom");
			});
		} catch (e) {
			errName = e.name;
		}
		calls + ":" + errName;
	`)
	if got, want := string(res.String()), "2:TypeError"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMapInChunksLimitedExactBudgetBeforeSuffix(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	// First chunk fills exact limit before a large boundary-free \u0344 suffix; the inner
	// normalizer must never be called with rem <= 0 or on the suffix.
	prefix := strings.Repeat("a", (1<<16)-1)
	suffix := "b" + strings.Repeat("\u0344", 1<<17)
	var calls int
	_, ok := builtin.MapInChunksLimitedForTest(cx, prefix+suffix, len(prefix), func(poller poll.Poller, s string, start, end, rem int) (string, bool) {
		calls++
		if rem <= 0 {
			t.Errorf("fLimited invoked with rem = %d", rem)
		}
		return unorm.StringLimited(poller, unorm.NFD, s[start:end], rem)
	})
	if ok {
		t.Errorf("mapInChunksLimited succeeded past exact limit")
	}
	if calls != 1 {
		t.Errorf("fLimited called %d times, want 1", calls)
	}

	// Exact limit with no remaining suffix (including when the last chunk reaches len(s) inside
	// the loop) must still succeed.
	exact := strings.Repeat("a", (1<<16)+100)
	got, ok := builtin.MapInChunksLimitedForTest(cx, exact, len(exact), func(poller poll.Poller, s string, start, end, rem int) (string, bool) {
		if rem <= 0 {
			t.Errorf("fLimited invoked with rem = %d", rem)
		}
		return unorm.StringLimited(poller, unorm.NFD, s[start:end], rem)
	})
	if !ok {
		t.Errorf("mapInChunksLimited failed at exact limit")
	}
	if got != exact {
		t.Errorf("mapInChunksLimited output length = %d, want %d", len(got), len(exact))
	}
}

func TestCompareNFC(t *testing.T) {
	pad := "é" + strings.Repeat("x", 4090)
	marks := strings.Repeat("\u0344\u0323", 2000)
	hi := "\xed\xa0\x80"
	nfc := func(s wtf8.String) wtf8.String {
		return wtf8.MapWellFormed(nil, s, func(p poll.Poller, part string) string {
			return unorm.String(p, unorm.NFC, part)
		})
	}
	for i, pair := range [][2]string{
		{"a\u0301", "ab"},
		{pad + "a\u0301b", pad + "áb"},
		{pad + "😀\u0308", pad + "\ue000"},
		{pad + hi + "\ue000", pad + "𐀀"},
		{pad + hi + "a\u0301", pad + hi + "á"},
		{"a" + marks + "b", "ạ" + marks[2:] + "c"},
		{"a" + marks, unorm.String(nil, unorm.NFC, "a"+marks)},
		{marks, marks + "\u0300"},
		{"\u1100\u1161\u11a8" + marks, "각" + marks},
	} {
		a, b := wtf8.String(pair[0]), wtf8.String(pair[1])
		want := wtf8.Compare(nil, nfc(a), nfc(b))
		if got := builtin.CompareNFC(nil, a, b); got != want {
			t.Errorf("pair %d: got %d, want %d", i, got, want)
		}
	}
}
