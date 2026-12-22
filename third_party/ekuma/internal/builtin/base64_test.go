// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestUint8ArrayBase64Options(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	s, err := cx.ParseScript(nil, "base64_options.js", wtf8.String(`
		const results = [];

		// Default / undefined / {} results match.
		const u8 = new Uint8Array([72, 101, 108, 108, 111, 251, 255]);
		const b64 = u8.toBase64();
		if (u8.toBase64(undefined) !== b64 || u8.toBase64({}) !== b64) {
			throw new Error("toBase64 mismatch");
		}
		const decoded = Uint8Array.fromBase64(b64);
		const decodedUndef = Uint8Array.fromBase64(b64, undefined);
		const decodedEmpty = Uint8Array.fromBase64(b64, {});
		if (decoded.toBase64() !== b64 || decodedUndef.toBase64() !== b64 || decodedEmpty.toBase64() !== b64) {
			throw new Error("fromBase64 mismatch");
		}
		const target = new Uint8Array(u8.length);
		const r1 = target.setFromBase64(b64);
		const r2 = target.setFromBase64(b64, undefined);
		const r3 = target.setFromBase64(b64, {});
		if (r1.read !== r2.read || r1.written !== r2.written || r1.read !== r3.read || r1.written !== r3.written) {
			throw new Error("setFromBase64 mismatch");
		}

		// Object.prototype accessors must not fire when options is omitted or undefined,
		// but must fire when options is {}.
		let protoHits = 0;
		const desc = {
			configurable: true,
			get() { protoHits++; return undefined; },
		};
		Object.defineProperty(Object.prototype, "alphabet", desc);
		Object.defineProperty(Object.prototype, "omitPadding", desc);
		Object.defineProperty(Object.prototype, "lastChunkHandling", desc);
		try {
			u8.toBase64();
			u8.toBase64(undefined);
			Uint8Array.fromBase64(b64);
			Uint8Array.fromBase64(b64, undefined);
			target.setFromBase64(b64);
			target.setFromBase64(b64, undefined);
			results.push("undefHits=" + protoHits);

			u8.toBase64({});
			Uint8Array.fromBase64(b64, {});
			target.setFromBase64(b64, {});
			results.push("emptyHits=" + protoHits);
		} finally {
			delete Object.prototype.alphabet;
			delete Object.prototype.omitPadding;
			delete Object.prototype.lastChunkHandling;
		}

		// Property access order on non-nil options objects.
		function recordOrder(fn) {
			const seen = [];
			const opts = new Proxy({}, {
				get(target, prop, receiver) {
					seen.push(String(prop));
					return Reflect.get(target, prop, receiver);
				},
			});
			fn(opts);
			return seen.join(",");
		}
		results.push("to=" + recordOrder(o => u8.toBase64(o)));
		results.push("from=" + recordOrder(o => Uint8Array.fromBase64(b64, o)));
		results.push("set=" + recordOrder(o => target.setFromBase64(b64, o)));

		// Invalid non-object options throw TypeError.
		for (const bad of [null, true, 123, "base64", Symbol()]) {
			for (const fn of [
				() => u8.toBase64(bad),
				() => Uint8Array.fromBase64(b64, bad),
				() => target.setFromBase64(b64, bad),
			]) {
				let ok = false;
				try {
					fn();
				} catch (e) {
					ok = e instanceof TypeError;
				}
				if (!ok) {
					throw new Error("expected TypeError for non-object options");
				}
			}
		}

		// Invalid option values throw TypeError.
		for (const fn of [
			() => u8.toBase64({alphabet: "invalid"}),
			() => Uint8Array.fromBase64(b64, {alphabet: "invalid"}),
			() => Uint8Array.fromBase64(b64, {lastChunkHandling: "invalid"}),
			() => target.setFromBase64(b64, {lastChunkHandling: "invalid"}),
		]) {
			let ok = false;
			try {
				fn();
			} catch (e) {
				ok = e instanceof TypeError;
			}
			if (!ok) {
				throw new Error("expected TypeError for invalid option value");
			}
		}

		results.join("|");
	`))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	want := "undefHits=0|emptyHits=6|to=alphabet,omitPadding|from=alphabet,lastChunkHandling|set=alphabet,lastChunkHandling"
	if got := string(v.String()); got != want {
		t.Errorf("base64 options:\ngot  %q\nwant %q", got, want)
	}
}

func TestUint8ArrayBase64HexRoundTrip(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	s, err := cx.ParseScript(nil, "base64_hex_roundtrip.js", wtf8.String(`
		// Empty inputs produce non-detached zero-length ArrayBuffers.
		for (const u of [Uint8Array.fromBase64(""), Uint8Array.fromHex("")]) {
			if (u.length !== 0 || u.buffer.byteLength !== 0 || u.buffer.detached) {
				throw new Error("unexpected empty decoded Uint8Array");
			}
			const transferred = u.buffer.transfer();
			if (transferred.byteLength !== 0 || !u.buffer.detached) {
				throw new Error("empty buffer transfer failed");
			}
		}

		// Boundary sizes spanning the 256-byte stack buffer (0, short, 128/129 for hex, 192/193 for base64, larger).
		for (const n of [0, 1, 2, 3, 7, 16, 128, 129, 191, 192, 193, 300]) {
			const src = new Uint8Array(n);
			for (let i = 0; i < n; i++) {
				src[i] = (i * 37 + 251) & 0xff;
			}
			for (const opts of [
				{},
				{alphabet: "base64", omitPadding: true},
				{alphabet: "base64url", omitPadding: false},
				{alphabet: "base64url", omitPadding: true},
			]) {
				const encoded = src.toBase64(opts);
				if (opts.omitPadding && encoded.includes("=")) {
					throw new Error("unexpected padding for n=" + n);
				}
				const decoded = Uint8Array.fromBase64(encoded, {alphabet: opts.alphabet});
				if (decoded.length !== n) {
					throw new Error("base64 length mismatch for n=" + n);
				}
				for (let i = 0; i < n; i++) {
					if (decoded[i] !== src[i]) {
						throw new Error("base64 byte mismatch at " + i + " for n=" + n);
					}
				}
			}

			const hexStr = src.toHex();
			if (hexStr.length !== n * 2) {
				throw new Error("hex length mismatch for n=" + n);
			}
			const fromHex = Uint8Array.fromHex(hexStr);
			if (fromHex.length !== n) {
				throw new Error("fromHex length mismatch for n=" + n);
			}
			for (let i = 0; i < n; i++) {
				if (fromHex[i] !== src[i]) {
					throw new Error("hex byte mismatch at " + i + " for n=" + n);
				}
			}
		}
		true;
	`))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	if !v.IsBool() || !value.ToBoolean(v) {
		t.Fatalf("unexpected result: %v", v)
	}
}

func TestNewOwnedArrayBufferObject(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	proto := cx.Intrinsic(value.IntrinsicArrayBufferPrototype)

	nilObj := cx.NewOwnedArrayBufferObject(proto, nil)
	nilAB := value.ArrayBufferData(value.ObjectValue(nilObj))
	if nilAB == nil || nilAB.IsDetached() || nilAB.ByteLength() != 0 || nilAB.Bytes() == nil {
		t.Fatalf("nil data: got detached=%v len=%d bytesNil=%v", nilAB.IsDetached(), nilAB.ByteLength(), nilAB.Bytes() == nil)
	}

	raw := []byte{1, 2, 3, 4}
	ownedObj := cx.NewOwnedArrayBufferObject(proto, raw)
	ownedAB := value.ArrayBufferData(value.ObjectValue(ownedObj))
	if ownedAB == nil || ownedAB.IsDetached() || ownedAB.ByteLength() != len(raw) {
		t.Fatalf("owned data: got detached=%v len=%d", ownedAB.IsDetached(), ownedAB.ByteLength())
	}
	if &ownedAB.Bytes()[0] != &raw[0] {
		t.Errorf("NewOwnedArrayBufferObject copied backing slice instead of adopting it")
	}
}

func BenchmarkUint8ArrayBase64(b *testing.B) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "ToBase64/OmittedOptions",
			src:  `u8.toBase64()`,
		},
		{
			name: "ToBase64/EmptyOptions",
			src:  `u8.toBase64(emptyOpts)`,
		},
		{
			name: "FromBase64/OmittedOptions",
			src:  `Uint8Array.fromBase64(encoded)`,
		},
		{
			name: "FromBase64/EmptyOptions",
			src:  `Uint8Array.fromBase64(encoded, emptyOpts)`,
		},
		{
			name: "SetFromBase64/OmittedOptions",
			src:  `dst.setFromBase64(encoded)`,
		},
		{
			name: "SetFromBase64/EmptyOptions",
			src:  `dst.setFromBase64(encoded, emptyOpts)`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			setup, err := cx.ParseScript(nil, "setup.js", wtf8.String(`
				var u8 = new Uint8Array([72, 101, 108, 108, 111, 44, 32, 87, 111, 114, 108, 100, 33, 0, 1, 2]);
				var encoded = u8.toBase64();
				var dst = new Uint8Array(u8.length);
				var emptyOpts = {};
			`))
			if err != nil {
				b.Fatal(err)
			}
			if _, _, err := setup.ScriptEvaluation(); err != nil {
				b.Fatal(err)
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

func BenchmarkUint8ArrayHex(b *testing.B) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "ToHex",
			src:  `u8.toHex()`,
		},
		{
			name: "FromHex",
			src:  `Uint8Array.fromHex(encoded)`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			setup, err := cx.ParseScript(nil, "setup.js", wtf8.String(`
				var u8 = new Uint8Array([72, 101, 108, 108, 111, 44, 32, 87, 111, 114, 108, 100, 33, 0, 1, 2]);
				var encoded = u8.toHex();
			`))
			if err != nil {
				b.Fatal(err)
			}
			if _, _, err := setup.ScriptEvaluation(); err != nil {
				b.Fatal(err)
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

func TestBase64HexInterrupt(t *testing.T) {
	cause := errors.New("decode-stop")
	for _, tc := range []struct {
		name string
		src  string
		in   wtf8.String
	}{
		{
			name: "fromBase64_whitespace",
			src:  `(function(s) { return Uint8Array.fromBase64(s); })`,
			in:   wtf8.String(strings.Repeat(" ", 1<<20)),
		},
		{
			name: "fromBase64_trailing_whitespace",
			src:  `(function(s) { return Uint8Array.fromBase64(s); })`,
			in:   wtf8.String("AA==" + strings.Repeat(" ", 1<<20)),
		},
		{
			name: "fromHex_non_ascii",
			src:  `(function(s) { return Uint8Array.fromHex(s); })`,
			in:   wtf8.String(strings.Repeat("あ", 1<<18)),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			s, err := cx.ParseScript(nil, "test.js", wtf8.String(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			fn, _, err := s.ScriptEvaluation()
			if err != nil {
				t.Fatal(err)
			}
			arg := cx.NewString(tc.in)
			cx.Interrupt(cause)
			_, err = cx.HostCall(fn, value.Undefined, []value.Value{arg})
			if !errors.Is(err, cause) {
				t.Errorf("%s: err = %v, want %v", tc.name, err, cause)
			}
		})
	}
}

func TestBase64HexEarlyFailureBoundedCap(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	bigInvalidB64 := wtf8.String("!" + strings.Repeat("a", 1<<20))
	if got := builtin.FromBase64CapForTest(cx, bigInvalidB64); got > builtin.MaxInitialDecodeCap {
		t.Errorf("fromBase64 invalid cap = %d, want <= %d", got, builtin.MaxInitialDecodeCap)
	}
	bigWhitespaceB64 := wtf8.String(strings.Repeat(" ", 1<<20))
	if got := builtin.FromBase64CapForTest(cx, bigWhitespaceB64); got > builtin.MaxInitialDecodeCap {
		t.Errorf("fromBase64 whitespace cap = %d, want <= %d", got, builtin.MaxInitialDecodeCap)
	}
	bigInvalidHex := cx.NewString(wtf8.String("zz" + strings.Repeat("a", 1<<20)))
	if got := builtin.FromHexCapForTest(cx, bigInvalidHex); got > builtin.MaxInitialDecodeCap {
		t.Errorf("fromHex invalid cap = %d, want <= %d", got, builtin.MaxInitialDecodeCap)
	}
}
