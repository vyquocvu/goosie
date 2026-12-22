// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma"
)

// BenchmarkWorkload runs testdata/workload.js, a synthetic workload shaped like a scene of a
// 2D tile-based game. One iteration is one frame of the scene.
func BenchmarkWorkload(b *testing.B) {
	src, err := os.ReadFile("testdata/workload.js")
	if err != nil {
		b.Fatal(err)
	}
	for _, plugins := range []int{12, 0} {
		b.Run(fmt.Sprintf("plugins=%d", plugins), func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "workload.js", string(src)); err != nil {
				b.Fatal(err)
			}
			if _, err := runScript(ctx, &vm, "setup", fmt.Sprintf("setup(60, %d)", plugins)); err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkParseTranslationTable parses a nested object literal containing escaped strings.
func BenchmarkParseTranslationTable(b *testing.B) {
	var src strings.Builder
	src.WriteString("var messages = {\n")
	for i := range 1024 {
		fmt.Fprintf(&src, "\"message%d\": {\n", i)
		for j := range 12 {
			fmt.Fprintf(&src, "\"language%d\": \"Line %d\\nMessage %d\",\n", j, j, i)
		}
		src.WriteString("},\n")
	}
	src.WriteString("};")
	text := src.String()
	b.SetBytes(int64(len(text)))
	b.ReportAllocs()
	for b.Loop() {
		var vm ekuma.VM
		if _, err := vm.ParseScript(b.Context(), "messages.js", text); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseAdditionChain(b *testing.B) {
	for _, terms := range []int{64, 512, 1024} {
		for _, head := range []string{"x", `"s"`} {
			b.Run(fmt.Sprintf("terms=%d/head=%s", terms, head), func(b *testing.B) {
				src := "function f(x) { return " + head + strings.Repeat(" + x", terms-1) + "; }"
				for b.Loop() {
					if _, err := ekuma.ParseUnboundScript(b.Context(), "chain.js", src); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// gameDataJSON returns JSON text shaped like the data files of a 2D role-playing game:
// an array of n records with mixed fields, nested arrays of numbers and some non-ASCII strings.
func gameDataJSON(n int) string {
	names := []string{"Slime", "Bat", "スライム", "コウモリ", "Goblin", "ゴブリン王", "Dragon", "Ωmega"}
	seed := uint32(1)
	rnd := func(m int) int {
		seed = seed*1664525 + 1013904223
		return int(seed>>8) % m
	}
	var b strings.Builder
	b.WriteString("[null")
	for i := 1; i <= n; i++ {
		name := names[rnd(len(names))]
		fmt.Fprintf(&b, `,{"id":%d,"name":"%s %d","note":"<hp:%d>\n<drop:%d>","battlerName":"%s","battlerHue":%d,`,
			i, name, i, rnd(1000), rnd(50), name, rnd(360))
		fmt.Fprintf(&b, `"exp":%d,"gold":%d,"rate":%d.%02d,"hidden":%t,"script":null,`, rnd(10000), rnd(5000), rnd(10), rnd(100), rnd(2) == 0)
		b.WriteString(`"params":[`)
		for j := range 8 {
			if j > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "%d", rnd(999)+1)
		}
		b.WriteString(`],"dropItems":[`)
		for j := range 3 {
			if j > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"kind":%d,"dataId":%d,"denominator":%d}`, rnd(4), rnd(200), rnd(10)+1)
		}
		b.WriteString(`],"traits":[`)
		for j := range rnd(4) + 1 {
			if j > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"code":%d,"dataId":%d,"value":%d.%d}`, rnd(70), rnd(10), rnd(2), rnd(10))
		}
		b.WriteString(`]}`)
	}
	b.WriteString("]")
	return b.String()
}

// BenchmarkJSON parses and stringifies generated game data.
func BenchmarkJSON(b *testing.B) {
	text := gameDataJSON(3000)
	ctx := b.Context()
	var vm ekuma.VM
	if err := vm.Global().Set(ctx, "text", text); err != nil {
		b.Fatal(err)
	}
	if _, err := runScript(ctx, &vm, "setup", `
		function parse() { return JSON.parse(text); }
		var data = parse();
		function stringify() { return JSON.stringify(data); }`); err != nil {
		b.Fatal(err)
	}
	b.Run("parse", func(b *testing.B) {
		b.SetBytes(int64(len(text)))
		b.ReportAllocs()
		for b.Loop() {
			if _, err := vm.Global().Call(ctx, "parse"); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("stringify", func(b *testing.B) {
		out, err := vm.Global().Call(ctx, "stringify")
		if err != nil {
			b.Fatal(err)
		}
		b.SetBytes(int64(len(out.String())))
		b.ReportAllocs()
		for b.Loop() {
			if _, err := vm.Global().Call(ctx, "stringify"); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// collectionBenchJS defines setup(coll, kind, n), which creates a Map or a Set of n keys of
// the given kind, and run(op, total), which performs total operations op on it.
const collectionBenchJS = `
function makeKeys(kind, n) {
	var keys = [];
	for (var i = 0; i < n; i++) {
		if (kind === "int") keys.push(i);
		else if (kind === "string") keys.push("key" + i);
		else keys.push({id: i});
	}
	return keys;
}
function fill(isMap, keys) {
	var c = isMap ? new Map() : new Set();
	for (var i = 0; i < keys.length; i++) {
		if (isMap) c.set(keys[i], i); else c.add(keys[i]);
	}
	return c;
}
var isMap, keys, c;
function setup(coll, kind, n) {
	isMap = coll === "Map";
	keys = makeKeys(kind, n);
	c = fill(isMap, keys);
}
function run(op, total) {
	var n = keys.length, sum = 0;
	for (var done = 0; done < total; done += n) {
		var m = Math.min(n, total - done), i;
		switch (op) {
		case "set":
			c = isMap ? new Map() : new Set();
			if (isMap) for (i = 0; i < m; i++) c.set(keys[i], i);
			else for (i = 0; i < m; i++) c.add(keys[i]);
			break;
		case "get":
			for (i = 0; i < m; i++) sum += c.get(keys[i]);
			break;
		case "has":
			for (i = 0; i < m; i++) if (c.has(keys[i])) sum++;
			break;
		case "delete":
			for (i = 0; i < m; i++) c.delete(keys[i]);
			if (isMap) for (i = 0; i < m; i++) c.set(keys[i], i);
			else for (i = 0; i < m; i++) c.add(keys[i]);
			break;
		case "iterate":
			i = 0;
			for (var v of c.values()) if (++i >= m) break;
			break;
		case "forEach":
			c.forEach(function(v) { sum++; });
			break;
		}
	}
	return sum;
}
`

// BenchmarkCollection measures Map and Set operations. One iteration is one operation on one
// key; delete counts deleting a key and adding it again, and iterate and forEach visiting one entry.
func BenchmarkCollection(b *testing.B) {
	for _, coll := range []string{"Map", "Set"} {
		for _, op := range []string{"set", "get", "has", "delete", "iterate", "forEach"} {
			if coll == "Set" && op == "get" {
				continue
			}
			for _, kind := range []string{"int", "string", "object"} {
				for _, n := range []int{8, 1000, 100000} {
					b.Run(fmt.Sprintf("%s/%s/%s/n=%d", coll, op, kind, n), func(b *testing.B) {
						ctx := b.Context()
						var vm ekuma.VM
						if _, err := runScript(ctx, &vm, "collection.js", collectionBenchJS); err != nil {
							b.Fatal(err)
						}
						if _, err := runScript(ctx, &vm, "setup", fmt.Sprintf("setup(%q, %q, %d)", coll, kind, n)); err != nil {
							b.Fatal(err)
						}
						b.ReportAllocs()
						b.ResetTimer()
						if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%q, %d)", op, b.N)); err != nil {
							b.Fatal(err)
						}
					})
				}
			}
		}
	}
}

const weakMapBenchJS = `
var a = new WeakMap(), b = new WeakMap(), keys = [];
for (var i = 0; i < 1024; i++) {
	keys.push({});
	a.set(keys[i], i);
}
var both = [];
for (var i = 0; i < 1024; i++) {
	both.push({});
	a.set(both[i], i);
	b.set(both[i], i);
}
function run(op, n) {
	var sum = 0, i;
	switch (op) {
	case "set":
		for (i = 0; i < n; i++) a.set({}, i);
		break;
	case "get":
		for (i = 0; i < n; i++) sum += a.get(keys[i & 1023]);
		break;
	case "has":
		for (i = 0; i < n; i++) if (a.has(keys[i & 1023])) sum++;
		break;
	case "delete":
		for (i = 0; i < n; i++) {
			a.delete(keys[i & 1023]);
			a.set(keys[i & 1023], i);
		}
		break;
	case "set2":
		for (i = 0; i < n; i++) {
			var k = {};
			a.set(k, i);
			b.set(k, i);
		}
		break;
	case "get2":
		for (i = 0; i < n; i++) sum += a.get(both[i & 1023]) + b.get(both[i & 1023]);
		break;
	}
	return sum;
}
`

// BenchmarkWeakMap measures WeakMap operations. One iteration is one operation: set adds a fresh
// key, delete deletes a key and adds it again, and set2 and get2 use a key of two WeakMaps,
// setting a fresh key in both and getting a key from both.
func BenchmarkWeakMap(b *testing.B) {
	for _, op := range []string{"set", "get", "has", "delete", "set2", "get2"} {
		b.Run(op, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "weakmap.js", weakMapBenchJS); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%q, %d)", op, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkEval measures eval. One iteration is one call: eval evaluates a short expression
// at one call site, whose compiled code is reused; marked calls a function that contains a
// direct eval it does not reach, and unmarked the same function without the eval; function
// creates a function with new Function and calls it.
func BenchmarkEval(b *testing.B) {
	const src = `
		function evalExpr(x) { return eval("x * 2 + 1"); }
		function marked(x, y) {
			if (x < 0) return eval("y");
			var s = 0;
			for (var i = 0; i < 4; i++) s += x * i + y;
			return s;
		}
		function unmarked(x, y) {
			if (x < 0) return y;
			var s = 0;
			for (var i = 0; i < 4; i++) s += x * i + y;
			return s;
		}
		var runs = {
			eval(n) { var s = 0; for (var i = 0; i < n; i++) s += evalExpr(i); return s; },
			marked(n) { var s = 0; for (var i = 0; i < n; i++) s += marked(i, 1); return s; },
			unmarked(n) { var s = 0; for (var i = 0; i < n; i++) s += unmarked(i, 1); return s; },
			function(n) { var s = 0; for (var i = 0; i < n; i++) s += new Function("x", "return x * 2 + 1")(i); return s; },
		};`
	for _, name := range []string{"eval", "marked", "unmarked", "function"} {
		b.Run(name, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "eval.js", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("runs[%q](%d)", name, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkClosureCreation times one evaluation of a function expression with no captured variables.
func BenchmarkClosureCreation(b *testing.B) {
	var vm ekuma.VM
	f, err := runScript(b.Context(), &vm, "closures", `
		(function (n) {
			var f;
			for (var i = 0; i < n; i++) f = function (child) { return child; };
			return f;
		})
	`)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	if _, err := f.Invoke(b.Context(), b.N); err != nil {
		b.Fatal(err)
	}
}

// BenchmarkOpenUpvalues measures creating a reader closure for the middle of a set of open upvalues.
func BenchmarkOpenUpvalues(b *testing.B) {
	for _, kind := range []string{"ordinary", "generator"} {
		for _, slots := range []int{4, 4096} {
			b.Run(fmt.Sprintf("%s/open=%d", kind, slots), func(b *testing.B) {
				var vm ekuma.VM
				timeCaptures := vm.FuncOf("timeCaptures", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
					if args[0].Bool() {
						b.ResetTimer()
					} else {
						b.StopTimer()
					}
					return nil, nil
				})
				if err := vm.Global().Set(b.Context(), "timeCaptures", timeCaptures); err != nil {
					b.Fatal(err)
				}

				decl, call := "function capture()", "capture()"
				if kind == "generator" {
					decl, call = "function* capture()", "capture().next()"
				}
				var src strings.Builder
				fmt.Fprintf(&src, "%s {\nconst writers = [];\n", decl)
				for i := range slots {
					fmt.Fprintf(&src, "let v%[1]d = 0; writers.push(() => ++v%[1]d);\n", i)
				}
				fmt.Fprintf(&src, `
					let read;
					timeCaptures(true);
					for (let i = 0; i < %d; i++) read = () => v%d;
					timeCaptures(false);
					writers[%d]();
					if (read() !== 1) throw new Error("reader did not see the write");
				}
				%s;`, b.N, slots/2, slots/2, call)
				b.ReportAllocs()
				if _, err := runScript(b.Context(), &vm, "upvalues.js", src.String()); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkGenerator measures generator creation, resumption and return.
func BenchmarkGenerator(b *testing.B) {
	const src = `
		function* one() { yield 1; }
		function* many(n) {
			for (let i = 0; i < n; i++) yield 1;
		}
		function create(n) {
			let sum = 0;
			for (let i = 0; i < n; i++) sum += one().next().value;
			if (sum !== n) throw new Error("incorrect result");
		}
		function resume(n) {
			let sum = 0;
			for (const x of many(n)) sum += x;
			if (sum !== n) throw new Error("incorrect result");
		}
		function close(n) {
			let sum = 0;
			for (let i = 0; i < n; i++) {
				const it = one();
				it.next();
				sum += it.return(1).value;
			}
			if (sum !== n) throw new Error("incorrect result");
		}
	`
	for _, name := range []string{"create", "resume", "close"} {
		b.Run(name, func(b *testing.B) {
			var vm ekuma.VM
			if _, err := runScript(b.Context(), &vm, "generator.js", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("%s(%d)", name, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkIteratorZip measures creating, stepping and closing zip iterators.
func BenchmarkIteratorZip(b *testing.B) {
	for _, n := range []int{2, 128} {
		b.Run(fmt.Sprintf("inputs=%d", n), func(b *testing.B) {
			var vm ekuma.VM
			ctx := b.Context()
			fn, err := runScript(ctx, &vm, "zip.js", fmt.Sprintf(`
				const inputs = Array.from({length: %d}, (_, i) => [i]);
				() => Iterator.zip(inputs).next().value;
			`, n))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := fn.Invoke(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("partial", func(b *testing.B) {
		var vm ekuma.VM
		ctx := b.Context()
		fn, err := runScript(ctx, &vm, "partial.js", `
			const inputs = [[1], Array(16).fill(2)];
			const options = {mode: "longest"};
			() => {
				const it = Iterator.zip(inputs, options);
				let sum = 0;
				for (let i = 0; i < 8; i++) sum += it.next().value[1];
				it.return();
				if (sum !== 16) throw new Error("incorrect result");
			};
		`)
		if err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for b.Loop() {
			if _, err := fn.Invoke(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkAsync measures promises and async functions. One iteration is one await of
// a resolved promise, one call of an async function that awaits once, one step of
// a for-await loop over an async generator, or one awaited promise combinator of three promises.
func BenchmarkAsync(b *testing.B) {
	const src = `
		const p = Promise.resolve(1);
		async function await_(n) {
			for (let i = 0; i < n; i++) await p;
		}
		async function awaitOnce() {
			await p;
		}
		function call(n) {
			for (let i = 0; i < n; i++) awaitOnce();
		}
		async function* gen(n) {
			for (let i = 0; i < n; i++) yield i;
		}
		async function forAwait(n) {
			for await (const x of gen(n));
		}
		async function all(n) {
			const q = Promise.resolve(2), r = Promise.resolve(3);
			for (let i = 0; i < n; i++) await Promise.all([p, q, r]);
		}
		async function allSettled(n) {
			const q = Promise.reject(2);
			for (let i = 0; i < n; i++) await Promise.allSettled([p, q, p]);
		}
		async function allSettledKeyed(n) {
			const q = Promise.reject(2);
			for (let i = 0; i < n; i++) await Promise.allSettledKeyed({a: p, b: q, c: p});
		}
	`
	for _, name := range []string{"await", "call", "forAwait", "all", "allSettled", "allSettledKeyed"} {
		b.Run(name, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "async.js", src); err != nil {
				b.Fatal(err)
			}
			f := name
			if f == "await" {
				f = "await_"
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("%s(%d)", f, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// typedArrayBenchJS defines setup(kind, n), which creates two arrays of n elements of the given
// kind ("Array" for plain arrays of numbers), and run(op, total), which performs op on total elements.
const typedArrayBenchJS = `
var a, b;
function make(kind, n, v) {
	if (kind === "Array") {
		var r = [];
		for (var i = 0; i < n; i++) r.push(v);
		return r;
	}
	return new globalThis[kind](n).fill(v);
}
function setup(kind, n) {
	a = make(kind, n, 0);
	b = make(kind, n, 1);
}
function setupInt32(buffer, n) {
	a = new Int32Array(new globalThis[buffer](4 * n));
}
function run(op, total) {
	var n = a.length, s = 0, i, m;
	for (var done = 0; done < total; done += n) {
		m = Math.min(n, total - done);
		switch (op) {
		case "read":
			for (i = 0; i < m; i++) s += a[i];
			break;
		case "write":
			for (i = 0; i < m; i++) a[i] = i;
			break;
		case "readLength":
			for (i = 0; i < a.length; i++) s += a[i];
			break;
		case "set":
			a.set(b);
			break;
		case "fill":
			a.fill(done);
			break;
		case "subarray":
			for (i = 0; i < m; i++) s += a.subarray(1, 9).length;
			break;
		case "atomicsAdd":
			for (i = 0; i < m; i++) s += Atomics.add(a, i, 1);
			break;
		}
	}
	return s;
}
`

// BenchmarkTypedArray measures typed array element access and bulk operations. One iteration
// is one element read, written, set or filled, or one subarray created. readLength reads the
// length in the condition of the loop.
func BenchmarkTypedArray(b *testing.B) {
	for _, op := range []string{"read", "readLength", "write", "set", "fill", "subarray"} {
		for _, kind := range []string{"Float64Array", "Float32Array", "Int32Array", "Uint8Array", "Array"} {
			if kind == "Array" && op != "read" && op != "readLength" && op != "write" {
				continue
			}
			b.Run(op+"/"+kind, func(b *testing.B) {
				ctx := b.Context()
				var vm ekuma.VM
				if _, err := runScript(ctx, &vm, "typedarray.js", typedArrayBenchJS); err != nil {
					b.Fatal(err)
				}
				if _, err := runScript(ctx, &vm, "setup", fmt.Sprintf("setup(%q, 1024)", kind)); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%q, %d)", op, b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkSharedTypedArray compares the element accesses of an Int32Array over a
// SharedArrayBuffer with those of one over an ArrayBuffer, in one VM. One iteration is one
// element read or written, or one Atomics.add.
func BenchmarkSharedTypedArray(b *testing.B) {
	for _, op := range []string{"read", "write", "atomicsAdd"} {
		for _, buffer := range []string{"ArrayBuffer", "SharedArrayBuffer"} {
			b.Run(op+"/"+buffer, func(b *testing.B) {
				ctx := b.Context()
				var vm ekuma.VM
				if _, err := runScript(ctx, &vm, "typedarray.js", typedArrayBenchJS); err != nil {
					b.Fatal(err)
				}
				if _, err := runScript(ctx, &vm, "setup", fmt.Sprintf("setupInt32(%q, 1024)", buffer)); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%q, %d)", op, b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkTypedArraySetOverlap copies 8 KiB between Uint8Array views one byte apart.
func BenchmarkTypedArraySetOverlap(b *testing.B) {
	for _, buffer := range []string{"ArrayBuffer", "SharedArrayBuffer"} {
		b.Run(buffer, func(b *testing.B) {
			var vm ekuma.VM
			ctx := b.Context()
			fn, err := runScript(ctx, &vm, "set.js", fmt.Sprintf(`
				const bytes = new Uint8Array(new %s(8193));
				const src = bytes.subarray(0, 8192);
				const dst = bytes.subarray(1);
				() => dst.set(src);
			`, buffer))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := fn.Invoke(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkCollectArray measures collecting the truthy entries of a holey array.
func BenchmarkCollectArray(b *testing.B) {
	const setup = `
		const source = {
			entries: [],
			collect() {
				var result = [];
				for (var i = 0; i < this.entries.length; i++) {
					var entry = this.entries[i];
					if (!!entry) result.push(entry);
				}
				return result;
			}
		};
		for (let i = 1; i < 79; i++) {
			if (i !== 57 && i !== 71) source.entries[i] = { id: i };
		}
		function run(n) {
			let count = 0;
			for (let i = 0; i < n; i++) count += source.collect().length;
			return count;
		}
	`
	var vm ekuma.VM
	ctx := b.Context()
	if _, err := runScript(ctx, &vm, "collect.js", setup); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	v, err := vm.Global().Call(ctx, "run", b.N)
	if err != nil {
		b.Fatal(err)
	}
	if got, want := v.Int(), 76*b.N; got != want {
		b.Errorf("entry count: got %d, want %d", got, want)
	}
}

// BenchmarkSparseArray measures the array methods that skip or read holes on a sparse array of
// length 100000 that has 10 elements. One iteration is one call of the method. The methods that
// change the array run on a new array in each iteration.
func BenchmarkSparseArray(b *testing.B) {
	for _, method := range []string{"every", "forEach", "reduce", "indexOf", "lastIndexOf", "join", "toLocaleString", "includes", "copyWithin", "shift", "unshift", "spliceRemove", "spliceInsert", "reverse"} {
		b.Run(method, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "sparse.js", sparseArrayBenchJS); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%q, %d)", method, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

const sparseArrayBenchJS = `
function sparse() {
	var a = [];
	for (var i = 0; i < 10; i++) {
		a[i * 10000 + 5000] = i;
	}
	a.length = 100000;
	return a;
}
var a = sparse();
function run(method, n) {
	var s = 0;
	for (var i = 0; i < n; i++) {
		switch (method) {
		case "every":
			if (a.every(function (x) { return x >= 0; })) s++;
			break;
		case "forEach":
			a.forEach(function (x) { s += x; });
			break;
		case "reduce":
			s += a.reduce(function (acc, x) { return acc + x; }, 0);
			break;
		case "indexOf":
			s += a.indexOf(-1);
			break;
		case "lastIndexOf":
			s += a.lastIndexOf(-1);
			break;
		case "join":
			s += a.join().length;
			break;
		case "toLocaleString":
			s += a.toLocaleString().length;
			break;
		case "includes":
			if (a.includes(-1)) s++;
			break;
		case "copyWithin":
			s += sparse().copyWithin(1, 0).length;
			break;
		case "shift":
			sparse().shift();
			break;
		case "unshift":
			s += sparse().unshift(-1);
			break;
		case "spliceRemove":
			s += sparse().splice(1, 1).length;
			break;
		case "spliceInsert":
			s += sparse().splice(1, 0, -1).length;
			break;
		case "reverse":
			s += sparse().reverse().length;
			break;
		}
	}
	return s;
}
`

// BenchmarkSparseArrayGrowing walks a sparse array whose callback stores a new sparse index
// at every step.
func BenchmarkSparseArrayGrowing(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "sparse.js", sparseArrayGrowingBenchJS); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%d, %d)", n, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

const sparseArrayGrowingBenchJS = `
function run(k, n) {
	var s = 0;
	for (var j = 0; j < n; j++) {
		var a = [];
		for (var i = 0; i < k; i++) {
			a[i * 1000 + 500] = i;
		}
		var len = a.length;
		a.forEach(function (x, i) {
			s += x;
			a[len + i] = x;
		});
	}
	return s;
}
`

const proxyBenchJS = `
var target = {
	x: 1,
	m() { return this.x; },
};
var objects = {
	plain: target,
	proxy: new Proxy(target, {}),
	getTrap: new Proxy(target, {
		get(t, k, r) { return Reflect.get(t, k, r); },
	}),
};
function run(kind, op, n) {
	var o = objects[kind];
	var s = 0;
	if (op === "get") {
		for (var i = 0; i < n; i++) s += o.x;
	} else {
		for (var i = 0; i < n; i++) s += o.m();
	}
	return s;
}
`

// BenchmarkProxy measures property reads and method calls on a plain object, on a proxy of it
// without traps, and on a proxy of it with a get trap. One iteration is one read or one call.
func BenchmarkProxy(b *testing.B) {
	for _, op := range []string{"get", "call"} {
		for _, kind := range []string{"plain", "proxy", "getTrap"} {
			b.Run(op+"/"+kind, func(b *testing.B) {
				ctx := b.Context()
				var vm ekuma.VM
				if _, err := runScript(ctx, &vm, "proxy.js", proxyBenchJS); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%q, %q, %d)", kind, op, b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

const instanceofBenchJS = `
function F() {}
class A {}
class B extends A {}
const values = {
	function: [new F(), {}],
	subclass: [new B(), new A()],
};
function run(kind, c, n) {
	const [hit, miss] = values[kind];
	let count = 0;
	for (let i = 0; i < n; i++) {
		if ((i & 1 ? miss : hit) instanceof c) {
			count++;
		}
	}
	return count;
}
`

// BenchmarkInstanceof evaluates instanceof with an ordinary function and with a derived class
// on the right-hand side. One iteration is one instanceof.
func BenchmarkInstanceof(b *testing.B) {
	for _, kind := range []struct {
		name string
		ctor string
	}{
		{
			name: "function",
			ctor: "F",
		},
		{
			name: "subclass",
			ctor: "B",
		},
	} {
		b.Run(kind.name, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "instanceof.js", instanceofBenchJS); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%q, %s, %d)", kind.name, kind.ctor, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkImportedCall calls, in a loop, a function that another module exports, and compares
// that with the same code in a script. One iteration is one call.
func BenchmarkImportedCall(b *testing.B) {
	const lib = `function add(a, b) { return a + b; }`
	const loop = `function run(n) { let s = 0; for (let i = 0; i < n; i++) { s = add(s, i); } return s; }`
	b.Run("script", func(b *testing.B) {
		var vm ekuma.VM
		if _, err := runScript(b.Context(), &vm, "script", lib+loop); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
			b.Fatal(err)
		}
	})
	b.Run("module", func(b *testing.B) {
		var vm ekuma.VM
		l := newMemoryModules(&vm, map[string]string{
			"lib":  "export " + lib,
			"main": `import { add } from "lib";` + loop + `globalThis.run = run;`,
		})
		m, err := l.load(b.Context(), ekuma.ModuleRequest{Specifier: "main"})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := m.Evaluate(b.Context()); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
			b.Fatal(err)
		}
	})
}

// BenchmarkNewVM measures initialisation, a trivial script, and a script that calls a Go function.
func BenchmarkNewVM(b *testing.B) {
	b.Run("init", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var vm ekuma.VM
			vm.Global()
		}
	})
	b.Run("script", func(b *testing.B) {
		b.ReportAllocs()
		ctx := b.Context()
		for b.Loop() {
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "script", "1 + 1"); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("hostCall", func(b *testing.B) {
		b.ReportAllocs()
		ctx := b.Context()
		increment := func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			return args[0].Int() + 1, nil
		}
		for b.Loop() {
			var vm ekuma.VM
			if err := vm.Global().Set(ctx, "increment", vm.FuncOf("increment", increment)); err != nil {
				b.Fatal(err)
			}
			if _, err := runScript(ctx, &vm, "script", "increment(41)"); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkNewRealm creates a realm in an already initialised VM.
func BenchmarkNewRealm(b *testing.B) {
	var vm ekuma.VM
	vm.InitialRealm()
	b.ReportAllocs()
	for b.Loop() {
		vm.NewRealm()
	}
}

// BenchmarkNewRealmFirstUse creates a realm and binds and evaluates a pre-parsed script in it.
func BenchmarkNewRealmFirstUse(b *testing.B) {
	for _, c := range []struct {
		name string
		src  string
	}{
		{
			name: "trivial",
			src:  "1 + 1",
		},
		{
			name: "Math",
			src:  "Math.abs(-1)",
		},
		{
			name: "JSON",
			src:  `JSON.parse("1")`,
		},
		{
			name: "Reflect",
			src:  `Reflect.has({}, "x")`,
		},
		{
			name: "ArrayBuffer",
			src:  "new ArrayBuffer(8)",
		},
		{
			name: "DataView",
			src:  "new DataView(new ArrayBuffer(8))",
		},
		{
			name: "Uint8Array",
			src:  "new Uint8Array(8)",
		},
	} {
		b.Run(c.name, func(b *testing.B) {
			script, err := ekuma.ParseUnboundScript(b.Context(), "script", c.src)
			if err != nil {
				b.Fatal(err)
			}
			var vm ekuma.VM
			vm.InitialRealm()
			b.ReportAllocs()
			ctx := b.Context()
			for b.Loop() {
				realm := vm.NewRealm()
				if _, err := realm.BindScript(script).Evaluate(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkTailCall compares a loop written as tail recursion in strict code with the same
// loop as a while statement and with the same recursion in sloppy code, which grows the stack.
// The other cases are tail recursion through call, through apply forwarding the arguments and
// through a spread of the arguments.
func BenchmarkTailCall(b *testing.B) {
	const n = 1000
	ctx := b.Context()
	var vm ekuma.VM
	if _, err := runScript(ctx, &vm, "setup", `
		function tail(n, acc) { "use strict"; return n === 0 ? acc : tail(n - 1, acc + n); }
		function loop(n, acc) { "use strict"; while (n !== 0) { acc += n; n--; } return acc; }
		function sloppy(n, acc) { return n === 0 ? acc : sloppy(n - 1, acc + n); }
		function call(n, acc) { "use strict"; return n === 0 ? acc : call.call(this, n - 1, acc + n); }
		function apply(n, acc) { "use strict"; return n === 0 ? acc : applyStep.apply(this, arguments); }
		function applyStep(n, acc) { "use strict"; return apply(n - 1, acc + n); }
		function applyArray(n, acc) { "use strict"; return n === 0 ? acc : applyArray.apply(this, [n - 1, acc + n]); }
		function spread(n, acc) { "use strict"; return n === 0 ? acc : spreadStep(...arguments); }
		function spreadStep(n, acc) { "use strict"; return spread(n - 1, acc + n); }`); err != nil {
		b.Fatal(err)
	}
	for _, name := range []string{"tail", "loop", "sloppy", "call", "apply", "applyArray", "spread"} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := vm.Global().Call(ctx, name, n, 0); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*n), "ns/iter")
		})
	}
}

// BenchmarkRegExpLiteral measures the common uses of a regular expression literal. One iteration
// evaluates the expression once. Each literal case has a hoisted twin that evaluates the literal
// once before the loop, so the difference between the two is the cost of the RegExp object.
func BenchmarkRegExpLiteral(b *testing.B) {
	const setup = `
		var s = "the quick brown fox jumps over the lazy dog";
		var f = function(m) { return m; };
		function countExec(re) { var c = 0; while (re.exec(s)) c++; return c; }
		function countTest(re) { var c = 0; while (re.test(s)) c++; return c; }`
	cases := []struct {
		name string
		lit  string
		expr string
	}{
		{name: "replace/str", lit: `/o/g`, expr: `s.replace(LIT, "0")`},
		{name: "replace/fn", lit: `/o/g`, expr: `s.replace(LIT, f)`},
		{name: "match", lit: `/b(r)own/`, expr: `s.match(LIT)`},
		{name: "matchAll", lit: `/o/g`, expr: `[...s.matchAll(LIT)].length`},
		{name: "split", lit: `/ /`, expr: `s.split(LIT)`},
		{name: "search", lit: `/fox/`, expr: `s.search(LIT)`},
		{name: "test", lit: `/fox/`, expr: `LIT.test(s)`},
		{name: "exec", lit: `/f(o)x/`, expr: `LIT.exec(s)`},
		{name: "stored", lit: `/o/g`, expr: `(re = LIT, s.replace(re, "0"))`},
		{name: "loop/g", lit: `/o/g`, expr: `countExec(LIT)`},
		{name: "loop/y", lit: `/\w+|\s+/y`, expr: `countTest(LIT)`},
	}
	for _, c := range cases {
		for _, kind := range []string{"literal", "hoisted"} {
			b.Run(c.name+"/"+kind, func(b *testing.B) {
				lit, expr := "null", strings.Replace(c.expr, "LIT", c.lit, 1)
				if kind == "hoisted" {
					lit, expr = c.lit, strings.Replace(c.expr, "LIT", "lit", 1)
				}
				src := fmt.Sprintf(`%s
					function run(n) { var lit = %s, re, o; for (var i = 0; i < n; i++) o = %s; return o; }`, setup, lit, expr)
				ctx := b.Context()
				var vm ekuma.VM
				if _, err := runScript(ctx, &vm, "regexp.js", src); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkRegExpNamedGroups measures exec and string-template replace with named capture groups.
func BenchmarkRegExpNamedGroups(b *testing.B) {
	const setup = `
		var dates = "2026-01-02 2026-03-04 2026-05-06 2026-07-08 2026-09-10";
		var tokens = "alpha-beta-gamma-delta one-two-three-four foo-bar-baz-qux";
		var dups = "foo bar foo bar foo bar foo bar";
		function countExec(re, s) { var c = 0; re.lastIndex = 0; while (re.exec(s)) c++; return c; }`
	cases := []struct {
		name string
		lit  string
		expr string
	}{
		{name: "replace/named", lit: `/(?<y>\d{4})-(?<m>\d{2})-(?<d>\d{2})/g`, expr: `dates.replace(lit, "$<y>/$<m>/$<d>")`},
		{name: "replace/namedUnused", lit: `/(?<a>\w+)-(?<b>\w+)-(?<c>\w+)-(?<d>\w+)/g`, expr: `tokens.replace(lit, "$<a>")`},
		{name: "replace/namedDup", lit: `/(?:(?<x>foo)|(?<x>bar))/g`, expr: `dups.replace(lit, "[$<x>]")`},
		{name: "exec/named", lit: `/(?<y>\d{4})-(?<m>\d{2})-(?<d>\d{2})/g`, expr: `countExec(lit, dates)`},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			src := fmt.Sprintf(`%s
				var lit = %s;
				function run(n) { var o; for (var i = 0; i < n; i++) o = %s; return o; }`, setup, c.lit, c.expr)
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "named.js", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkStringReplace measures string-pattern replacement. One iteration is one call.
func BenchmarkStringReplace(b *testing.B) {
	for _, expr := range []string{
		`s.replace("a", "x")`,
		`s.replace("z", "x")`,
		`s.replace("", "$&x")`,
		`s.replace("a", f)`,
		`s.replaceAll("a", "x")`,
		`s.replaceAll("", "x")`,
	} {
		b.Run(expr, func(b *testing.B) {
			var vm ekuma.VM
			if _, err := runScript(b.Context(), &vm, "setup", `var s = "😀abcabcabcabcabcabcabcabc"; var f = function(m, p) { return p; }; function run(n) { var o; for (var i = 0; i < n; i++) o = `+expr+`; return o; }`); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

func BenchmarkStringSplitEmpty(b *testing.B) {
	for _, c := range []struct {
		name  string
		text  string
		limit string
	}{
		{
			name:  "ASCII",
			text:  strings.Repeat("a", 1024),
			limit: "undefined",
		},
		{
			name:  "Limited",
			text:  strings.Repeat("a", 1024),
			limit: "8",
		},
		{
			name:  "UTF16",
			text:  strings.Repeat("😀", 32),
			limit: "undefined",
		},
	} {
		b.Run(c.name, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			src := fmt.Sprintf(`var s = %q;
				function run(n) { var out; for (var i = 0; i < n; i++) out = s.split("", %s); return out; }`, c.text, c.limit)
			if _, err := runScript(ctx, &vm, "split.js", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

func BenchmarkURIEncode(b *testing.B) {
	safe := strings.Repeat("abcXYZ09-_.!~*'()", 128)
	for _, name := range []string{"encodeURI", "encodeURIComponent"} {
		for _, c := range []struct {
			name string
			text string
		}{
			{
				name: "Unchanged",
				text: safe,
			},
			{
				name: "LateEscape",
				text: safe + " ",
			},
			{
				name: "EarlyEscape",
				text: " " + safe,
			},
			{
				name: "Reserved",
				text: strings.Repeat(";/?:@&=+$,#", 128),
			},
			{
				name: "Unicode",
				text: strings.Repeat("日本語😀", 128),
			},
		} {
			b.Run(name+"/"+c.name, func(b *testing.B) {
				var vm ekuma.VM
				global := vm.Global()
				input := vm.ValueOf(c.text)
				ctx := b.Context()
				b.ReportAllocs()
				b.ResetTimer()
				for b.Loop() {
					if _, err := global.Call(ctx, name, input); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkUint8ArrayDecodeInto(b *testing.B) {
	for _, setter := range []struct {
		method string
		input  string
	}{
		{
			method: "setFromHex",
			input:  "00",
		},
		{
			method: "setFromBase64",
			input:  "AA==",
		},
	} {
		for _, buffer := range []string{"ArrayBuffer", "SharedArrayBuffer"} {
			b.Run(setter.method+"/"+buffer, func(b *testing.B) {
				var vm ekuma.VM
				_, err := runScript(b.Context(), &vm, "setup", fmt.Sprintf(`
					const dst = new Uint8Array(new %s(65536));
					function decode() { return dst.%s(%q); }
				`, buffer, setter.method, setter.input))
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if _, err := vm.Global().Call(b.Context(), "decode"); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkDateGetters(b *testing.B) {
	for _, expression := range []string{
		"d.getUTCMilliseconds()",
		"d.getUTCHours()",
		"d.getUTCFullYear()",
		"d.getUTCMonth()",
		"d.getUTCDate()",
		"d.getMilliseconds()",
		"d.getMonth()",
		"d.getTime()%1000",
	} {
		b.Run(expression, func(b *testing.B) {
			ctx := context.Background()
			var vm ekuma.VM
			fn, err := runScript(ctx, &vm, "date-getter", `(() => {
				const d = new Date(1700000000123);
				return () => `+expression+`;
			})()`)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := fn.Invoke(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkMethodAfterDelete measures one call to an inherited method.
func BenchmarkMethodAfterDelete(b *testing.B) {
	for _, name := range []string{"intact", "deleted"} {
		b.Run(name, func(b *testing.B) {
			var vm ekuma.VM
			ctx := b.Context()
			if _, err := runScript(ctx, &vm, "setup", `
				const object = Object.create({ method() { return 1; } });
				for (let i = 0; i < 32; i++) object["field" + i] = i;
				function run(o, n) {
					let result = 0;
					for (let i = 0; i < n; i++) result += o.method();
					return result;
				}
			`); err != nil {
				b.Fatal(err)
			}
			if name == "deleted" {
				if _, err := runScript(ctx, &vm, "delete", `
					object.temporary = true;
					delete object.temporary;
				`); err != nil {
					b.Fatal(err)
				}
			}
			o, err := runScript(ctx, &vm, "receiver", "object")
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := vm.Global().Call(ctx, "run", o, b.N); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkGlobalDestructuring assigns an own property to a global binding.
func BenchmarkGlobalDestructuring(b *testing.B) {
	const src = `
		globalThis.target = 0;
		function run(n) {
			"use strict";
			const object = {item: 1};
			for (let i = 0; i < n; i++) ({item: target} = object);
			return target;
		}
	`
	var vm ekuma.VM
	ctx := b.Context()
	if _, err := runScript(ctx, &vm, "setup", src); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	v, err := vm.Global().Call(ctx, "run", b.N)
	if err != nil {
		b.Fatal(err)
	}
	if got := v.Int(); got != 1 {
		b.Errorf("target: got %d, want 1", got)
	}
}

// BenchmarkReturnProperty calls a method or getter that returns a field of its receiver.
func BenchmarkReturnProperty(b *testing.B) {
	const setup = `
		const object = { x: 1, read() { return this.x; }, get value() { return this.x; } };
		function method(o, n) {
			let sum = 0;
			for (let i = 0; i < n; i++) sum += o.read();
			return sum;
		}
		function getter(o, n) {
			let sum = 0;
			for (let i = 0; i < n; i++) sum += o.value;
			return sum;
		}
		object;
	`
	for _, name := range []string{"method", "getter"} {
		b.Run(name, func(b *testing.B) {
			var vm ekuma.VM
			ctx := b.Context()
			o, err := runScript(ctx, &vm, "setup", setup)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			v, err := vm.Global().Call(ctx, name, o, b.N)
			if err != nil {
				b.Fatal(err)
			}
			if got := v.Int(); got != b.N {
				b.Errorf("sum: got %d, want %d", got, b.N)
			}
		})
	}
}

// BenchmarkMegamorphicRead reads an own or inherited property across 20 receiver shapes.
func BenchmarkMegamorphicRead(b *testing.B) {
	const setup = `
		const base = {visible: 1};
		const nodes = [];
		for (let i = 0; i < 20; i++) {
			const proto = Object.create(base);
			const node = Object.create(proto);
			for (let j = 0; j < 12; j++) node["field" + j] = j;
			node.alpha = i;
			nodes.push(node);
		}
		function own(nodes, n) {
			let sum = 0;
			for (let i = 0; i < n; i++) sum += nodes[i % 20].alpha;
			return sum;
		}
		function inherited(nodes, n) {
			let sum = 0;
			for (let i = 0; i < n; i++) sum += nodes[i % 20].visible;
			return sum;
		}`
	var vm ekuma.VM
	ctx := b.Context()
	if _, err := runScript(ctx, &vm, "setup", setup); err != nil {
		b.Fatal(err)
	}
	nodes, err := runScript(ctx, &vm, "nodes", "nodes")
	if err != nil {
		b.Fatal(err)
	}
	for _, name := range []string{"own", "inherited"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := vm.Global().Call(ctx, name, nodes, b.N); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkPrimitiveMethod calls a prototype method with a primitive receiver.
func BenchmarkPrimitiveMethod(b *testing.B) {
	for _, tc := range []struct {
		name     string
		proto    string
		receiver string
	}{
		{
			name:     "number",
			proto:    "Number.prototype",
			receiver: "i",
		},
		{
			name:     "string",
			proto:    "String.prototype",
			receiver: "'str'",
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var vm ekuma.VM
			f, err := runScript(b.Context(), &vm, "primitive-method", tc.proto+`.value = function () {
				"use strict";
				return this;
			};
			(function (n) {
				var result;
				for (var i = 0; i < n; i++) result = (`+tc.receiver+`).value();
				return result;
			})`)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := f.Invoke(b.Context(), b.N); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkPropertyDescriptor measures retrieving or forwarding one property descriptor.
func BenchmarkPropertyDescriptor(b *testing.B) {
	for _, c := range []struct {
		name  string
		setup string
		expr  string
	}{
		{
			name:  "Data",
			setup: `const o = {x: 1};`,
			expr:  `Object.getOwnPropertyDescriptor(o, "x")`,
		},
		{
			name:  "Accessor",
			setup: `const o = {get x() { return 1; }};`,
			expr:  `Reflect.getOwnPropertyDescriptor(o, "x")`,
		},
		{
			name: "Partial",
			setup: `const d = {value: 1};
				const o = new Proxy({}, {defineProperty(target, key, desc) { last = desc; return true; }});`,
			expr: `Reflect.defineProperty(o, "x", d)`,
		},
		{
			name: "Empty",
			setup: `const d = {};
				const o = new Proxy({}, {defineProperty(target, key, desc) { last = desc; return true; }});`,
			expr: `Reflect.defineProperty(o, "x", d)`,
		},
	} {
		b.Run(c.name, func(b *testing.B) {
			var vm ekuma.VM
			src := `let last; ` + c.setup + ` function run(n) { for (let i = 0; i < n; i++) { ` + c.expr + `; } }`
			if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkBuiltinResult measures creating a fixed-size result record.
func BenchmarkBuiltinResult(b *testing.B) {
	for _, c := range []struct {
		name  string
		setup string
		expr  string
	}{
		{
			name:  "ProxyRevocable",
			setup: `const target = {}, handler = {};`,
			expr:  `Proxy.revocable(target, handler)`,
		},
		{
			name: "PromiseWithResolvers",
			expr: `Promise.withResolvers()`,
		},
		{
			name:  "AtomicsWaitAsync",
			setup: `const a = new Int32Array(new SharedArrayBuffer(4));`,
			expr:  `Atomics.waitAsync(a, 0, 1)`,
		},
	} {
		b.Run(c.name, func(b *testing.B) {
			var vm ekuma.VM
			src := c.setup + ` let last; function run(n) { for (let i = 0; i < n; i++) last = ` + c.expr + `; }`
			if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkStringBuildLength builds a string while reading its UTF-16 length.
func BenchmarkStringBuildLength(b *testing.B) {
	for _, direction := range []string{"Append", "Prepend"} {
		for _, chunk := range []string{"abcdef", "é😀"} {
			b.Run(direction+"/"+chunk, func(b *testing.B) {
				expression := "s + chunk"
				if direction == "Prepend" {
					expression = "chunk + s"
				}
				var vm ekuma.VM
				src := fmt.Sprintf(`function run(n) {
						const chunk = %q;
						let sum = 0;
						for (let j = 0; j < n; j++) {
							let s = "";
							for (let i = 0; i < 20000; i++) { s = %s; sum += s.length; }
						}
						return sum;
					}`, chunk, expression)
				if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkStringCharacterAccess measures one character-access method call.
func BenchmarkStringCharacterAccess(b *testing.B) {
	for _, s := range []string{"abcdefgh", "é日", "😀😀", "abcdefghijklmnopqrstuvwxyz", "日本語の長い文字列"} {
		for _, form := range []string{"Literal", "Created"} {
			for _, method := range []string{"charAt", "at", "charCodeAt", "codePointAt"} {
				b.Run(form+"/"+s+"/"+method, func(b *testing.B) {
					var vm ekuma.VM
					expression := fmt.Sprintf("%q", s)
					if form == "Created" {
						expression = fmt.Sprintf("%q.slice(0, -1)", s+"!")
					}
					src := fmt.Sprintf(`var s = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = s.%s(1); return result; }`, expression, method)
					if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
						b.Fatal(err)
					}
					b.ReportAllocs()
					b.ResetTimer()
					if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
						b.Fatal(err)
					}
				})
			}
		}
	}
}

// BenchmarkStringSubstring measures one substring operation.
func BenchmarkStringSubstring(b *testing.B) {
	for _, s := range []string{"abcdefgh", "é日a", "😀😀", "abcdefghijklmnopqrstuvwxyz", "日本語の長い文字列"} {
		for _, form := range []string{"Literal", "Created"} {
			for _, expr := range []string{"s.slice(1, 3)", "s.substring(1, 3)", "s.substr(1, 2)"} {
				b.Run(form+"/"+s+"/"+expr, func(b *testing.B) {
					var vm ekuma.VM
					expression := fmt.Sprintf("%q", s)
					if form == "Created" {
						expression = fmt.Sprintf("%q.slice(0, -1)", s+"!")
					}
					src := fmt.Sprintf(`var s = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = %s; return result; }`, expression, expr)
					if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
						b.Fatal(err)
					}
					b.ReportAllocs()
					b.ResetTimer()
					if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
						b.Fatal(err)
					}
				})
			}
		}
	}
}

// BenchmarkStringAffixes measures one prefix or suffix check.
func BenchmarkStringAffixes(b *testing.B) {
	for _, tc := range []struct {
		text    string
		pattern string
		start   int
		end     int
	}{
		{
			text:    "abcdefgh",
			pattern: `"bc"`,
			start:   1,
			end:     3,
		},
		{
			text:    "é日a",
			pattern: `"日"`,
			start:   1,
			end:     2,
		},
		{
			text:    "😀😀",
			pattern: `"\ud83d"`,
			start:   0,
			end:     1,
		},
		{
			text:    "abcdefghijklmnopqrstuvwxyz",
			pattern: `"bc"`,
			start:   1,
			end:     3,
		},
		{
			text:    "日本語の長い文字列",
			pattern: `"本語"`,
			start:   1,
			end:     3,
		},
	} {
		for _, form := range []string{"Literal", "CreatedReceiver", "CreatedBoth"} {
			for _, method := range []string{"startsWith", "endsWith"} {
				b.Run(form+"/"+tc.text+"/"+method, func(b *testing.B) {
					var vm ekuma.VM
					receiver := fmt.Sprintf("%q", tc.text)
					pattern := tc.pattern
					if form != "Literal" {
						receiver = fmt.Sprintf("%q.slice(0, -1)", tc.text+"!")
					}
					if form == "CreatedBoth" {
						pattern = "(" + pattern + " + '!').slice(0, -1)"
					}
					position := tc.start
					if method == "endsWith" {
						position = tc.end
					}
					src := fmt.Sprintf(`var s = %s, p = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = s.%s(p, %d); return result; }`, receiver, pattern, method, position)
					if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
						b.Fatal(err)
					}
					b.ReportAllocs()
					b.ResetTimer()
					if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
						b.Fatal(err)
					}
				})
			}
		}
	}
}

// BenchmarkStringSearch measures one string search.
func BenchmarkStringSearch(b *testing.B) {
	for _, tc := range []struct {
		text    string
		pattern string
	}{
		{
			text:    "abababab",
			pattern: `"ba"`,
		},
		{
			text:    "abcdefgh",
			pattern: `"zz"`,
		},
		{
			text:    "é日é",
			pattern: `"é"`,
		},
		{
			text:    "😀😀",
			pattern: `"\ude00"`,
		},
		{
			text:    "abababababababababab",
			pattern: `"ba"`,
		},
		{
			text:    "日本語の長い文字列",
			pattern: `"語"`,
		},
	} {
		for _, form := range []string{"Literal", "Created"} {
			for _, expr := range []string{"s.indexOf(p, 1)", "s.lastIndexOf(p)", "s.includes(p, 1)"} {
				b.Run(form+"/"+tc.text+"/"+expr, func(b *testing.B) {
					var vm ekuma.VM
					receiver := fmt.Sprintf("%q", tc.text)
					if form == "Created" {
						receiver = fmt.Sprintf("%q.slice(0, -1)", tc.text+"!")
					}
					src := fmt.Sprintf(`var s = %s, p = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = %s; return result; }`, receiver, tc.pattern, expr)
					if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
						b.Fatal(err)
					}
					b.ReportAllocs()
					b.ResetTimer()
					if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
						b.Fatal(err)
					}
				})
			}
		}
	}
}

// BenchmarkStringConcat measures one binary string concatenation.
func BenchmarkStringConcat(b *testing.B) {
	for _, tc := range []struct {
		name  string
		left  string
		right string
	}{
		{
			name:  "ASCII",
			left:  `"foo"`,
			right: `"bar"`,
		},
		{
			name:  "OneByte",
			left:  `"tag"`,
			right: `":"`,
		},
		{
			name:  "Unicode",
			left:  `"é"`,
			right: `"日"`,
		},
		{
			name:  "JoinPair",
			left:  `"\ud83d"`,
			right: `"\ude00"`,
		},
		{
			name:  "JoinFits",
			left:  `"ab\ud83d"`,
			right: `"\ude00cd"`,
		},
		{
			name:  "Overflow",
			left:  `"abcde"`,
			right: `"fghi"`,
		},
		{
			name:  "Long",
			left:  `"abcdefghijklmnop"`,
			right: `"qrstuvwxyz"`,
		},
	} {
		for _, form := range []string{"Literal", "Created", "Mixed"} {
			b.Run(form+"/"+tc.name, func(b *testing.B) {
				var vm ekuma.VM
				left, right := tc.left, tc.right
				if form != "Literal" {
					left = "(" + left + " + '!').slice(0, -1)"
				}
				if form == "Created" {
					right = "(" + right + " + '!').slice(0, -1)"
				}
				src := fmt.Sprintf(`var a = %s, b = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = a + b; return result; }`, left, right)
				if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkStringCompare measures one relational string comparison.
func BenchmarkStringCompare(b *testing.B) {
	for _, tc := range []struct {
		name  string
		left  string
		right string
	}{
		{
			name:  "ASCII",
			left:  `"abc"`,
			right: `"abd"`,
		},
		{
			name:  "CommonPrefix",
			left:  `"abcdefgx"`,
			right: `"abcdefgy"`,
		},
		{
			name:  "Equal",
			left:  `"abcdefgh"`,
			right: `"abcdefgh"`,
		},
		{
			name:  "NULPrefix",
			left:  `"abc"`,
			right: `"abc\u0000"`,
		},
		{
			name:  "Unicode",
			left:  `"é日"`,
			right: `"é月"`,
		},
		{
			name:  "SurrogateOrder",
			left:  `"\ue000"`,
			right: `"😀"`,
		},
		{
			name:  "SharedSurrogate",
			left:  `"\ud83d\ue000"`,
			right: `"😀"`,
		},
		{
			name:  "Long",
			left:  `"abcdefghijklmnopqrstuvwxya"`,
			right: `"abcdefghijklmnopqrstuvwxyb"`,
		},
		{
			name:  "ShortLong",
			left:  `"abcdefg"`,
			right: `"abcdefghijklmnopqrstuvwxyz"`,
		},
	} {
		for _, form := range []string{"Literal", "Created", "Mixed"} {
			b.Run(form+"/"+tc.name, func(b *testing.B) {
				var vm ekuma.VM
				left, right := tc.left, tc.right
				if form != "Literal" {
					left = "(" + left + " + '!').slice(0, -1)"
				}
				if form == "Created" {
					right = "(" + right + " + '!').slice(0, -1)"
				}
				src := fmt.Sprintf(`var a = %s, b = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = a < b; return result; }`, left, right)
				if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkStringWellFormed measures well-formedness checking and repair.
func BenchmarkStringWellFormed(b *testing.B) {
	for _, tc := range []struct {
		name string
		text string
	}{
		{
			name: "ASCII",
			text: `"abcdefgh"`,
		},
		{
			name: "Unicode",
			text: `"\ud7ff日"`,
		},
		{
			name: "Paired",
			text: `"😀😀"`,
		},
		{
			name: "LoneAtEnd",
			text: `"abcde\ud800"`,
		},
		{
			name: "TwoLone",
			text: `"\udfff\udbff"`,
		},
		{
			name: "LongValid",
			text: `"日本語の長い文字列"`,
		},
		{
			name: "LongInvalid",
			text: `"日本語\ud800の長い文字列"`,
		},
	} {
		for _, form := range []string{"Literal", "Created"} {
			for _, method := range []string{"isWellFormed", "toWellFormed"} {
				b.Run(form+"/"+tc.name+"/"+method, func(b *testing.B) {
					var vm ekuma.VM
					receiver := tc.text
					if form == "Created" {
						receiver = "(" + receiver + " + '!').slice(0, -1)"
					}
					src := fmt.Sprintf(`var s = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = s.%s(); return result; }`, receiver, method)
					if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
						b.Fatal(err)
					}
					b.ReportAllocs()
					b.ResetTimer()
					if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
						b.Fatal(err)
					}
				})
			}
		}
	}
}

// BenchmarkStringCodePointAt measures one code point lookup.
func BenchmarkStringCodePointAt(b *testing.B) {
	for _, tc := range []struct {
		name  string
		text  string
		index int
	}{
		{
			name:  "ASCII",
			text:  `"abcdefgh"`,
			index: 3,
		},
		{
			name:  "BMP",
			text:  `"é日"`,
			index: 1,
		},
		{
			name:  "FirstPair",
			text:  `"😀😀"`,
			index: 0,
		},
		{
			name:  "LaterPair",
			text:  `"😀😀"`,
			index: 2,
		},
		{
			name:  "LowSurrogate",
			text:  `"😀😀"`,
			index: 1,
		},
		{
			name:  "LoneSurrogate",
			text:  `"\ud800x"`,
			index: 0,
		},
		{
			name:  "LongASCII",
			text:  `"abcdefghijklmnopqrstuvwxyz"`,
			index: 10,
		},
		{
			name:  "LongPair",
			text:  `"日本語😀の長い文字列abcdefgh"`,
			index: 3,
		},
		{
			name:  "LongMixedASCII",
			text:  `"日本語😀の長い文字列abcdefgh"`,
			index: 12,
		},
	} {
		for _, form := range []string{"Literal", "Created"} {
			b.Run(form+"/"+tc.name, func(b *testing.B) {
				var vm ekuma.VM
				receiver := tc.text
				if form == "Created" {
					receiver = "(" + receiver + " + '!').slice(0, -1)"
				}
				src := fmt.Sprintf(`var s = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = s.codePointAt(%d); return result; }`, receiver, tc.index)
				if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkStringASCIICase measures ASCII case conversion and Unicode fallbacks.
func BenchmarkStringASCIICase(b *testing.B) {
	for _, tc := range []struct {
		name string
		text string
	}{
		{
			name: "Mixed",
			text: `"aBcDeFgH"`,
		},
		{
			name: "Upper",
			text: `"ABCDEFGH"`,
		},
		{
			name: "Lower",
			text: `"abcdefgh"`,
		},
		{
			name: "Symbols",
			text: `"aZ09!_"`,
		},
		{
			name: "NUL",
			text: `"a\u0000Z"`,
		},
		{
			name: "Unicode",
			text: `"Straße"`,
		},
		{
			name: "FinalSigma",
			text: `"ΟΣ"`,
		},
		{
			name: "LoneSurrogate",
			text: `"a\ud800"`,
		},
		{
			name: "LongASCII",
			text: `"abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"`,
		},
		{
			name: "LongLower",
			text: `"abcdefghijklmnopqrstuvwxyz"`,
		},
	} {
		for _, form := range []string{"Literal", "Created"} {
			for _, method := range []string{"toUpperCase", "toLowerCase"} {
				b.Run(form+"/"+tc.name+"/"+method, func(b *testing.B) {
					var vm ekuma.VM
					receiver := tc.text
					if form == "Created" {
						receiver = "(" + receiver + " + '!').slice(0, -1)"
					}
					src := fmt.Sprintf(`var s = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = s.%s(); return result; }`, receiver, method)
					if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
						b.Fatal(err)
					}
					b.ReportAllocs()
					b.ResetTimer()
					if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
						b.Fatal(err)
					}
				})
			}
		}
	}
}

// BenchmarkStringTrim measures trimming and its Unicode and long-string fallbacks.
func BenchmarkStringTrim(b *testing.B) {
	for _, tc := range []struct {
		name string
		text string
	}{
		{
			name: "Whitespace",
			text: `" \tfoo \r\n"`,
		},
		{
			name: "Unchanged",
			text: `"abcdefgh"`,
		},
		{
			name: "AllWhitespace",
			text: `"\t\n\v\f\r "`,
		},
		{
			name: "NUL",
			text: `" \u0000 "`,
		},
		{
			name: "UnicodeWhitespace",
			text: `"\u00a0日　"`,
		},
		{
			name: "UnicodeUnchanged",
			text: `"é日"`,
		},
		{
			name: "LoneSurrogate",
			text: `" \ud800 "`,
		},
		{
			name: "LongWhitespace",
			text: `"  abcdefghijklmnopqrstuvwxyz  "`,
		},
		{
			name: "LongUnchanged",
			text: `"abcdefghijklmnopqrstuvwxyz"`,
		},
	} {
		for _, form := range []string{"Literal", "Created"} {
			for _, method := range []string{"trim", "trimStart", "trimEnd"} {
				b.Run(form+"/"+tc.name+"/"+method, func(b *testing.B) {
					var vm ekuma.VM
					receiver := tc.text
					if form == "Created" {
						receiver = "(" + receiver + " + '!').slice(0, -1)"
					}
					src := fmt.Sprintf(`var s = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = s.%s(); return result; }`, receiver, method)
					if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
						b.Fatal(err)
					}
					b.ReportAllocs()
					b.ResetTimer()
					if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
						b.Fatal(err)
					}
				})
			}
		}
	}
}

// BenchmarkStringRepeat measures trivial counts, packed results and fallback repetition.
func BenchmarkStringRepeat(b *testing.B) {
	for _, tc := range []struct {
		name  string
		text  string
		count int
	}{
		{
			name:  "Zero",
			text:  `"abc"`,
			count: 0,
		},
		{
			name:  "One",
			text:  `"abc"`,
			count: 1,
		},
		{
			name:  "ASCII",
			text:  `"ab"`,
			count: 4,
		},
		{
			name:  "OneByte",
			text:  `"x"`,
			count: 8,
		},
		{
			name:  "Unicode",
			text:  `"é"`,
			count: 3,
		},
		{
			name:  "Supplementary",
			text:  `"😀"`,
			count: 2,
		},
		{
			name:  "SelfJoin",
			text:  `"\ude00\ud83d"`,
			count: 2,
		},
		{
			name:  "Overflow",
			text:  `"abc"`,
			count: 3,
		},
		{
			name:  "LongResult",
			text:  `"abc"`,
			count: 16,
		},
		{
			name:  "LongOne",
			text:  `"abcdefghijklmnopqrstuvwxyz"`,
			count: 1,
		},
		{
			name:  "LongInput",
			text:  `"abcdefghijklmnopqrstuvwxyz"`,
			count: 2,
		},
	} {
		for _, form := range []string{"Literal", "Created"} {
			b.Run(form+"/"+tc.name, func(b *testing.B) {
				var vm ekuma.VM
				receiver := tc.text
				if form == "Created" {
					receiver = "(" + receiver + " + '!').slice(0, -1)"
				}
				src := fmt.Sprintf(`var s = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = s.repeat(%d); return result; }`, receiver, tc.count)
				if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkStringPad measures short padding, mixed representations and fallback results.
func BenchmarkStringPad(b *testing.B) {
	for _, tc := range []struct {
		name   string
		text   string
		fill   string
		target int
	}{
		{
			name:   "ASCII",
			text:   `"ab"`,
			fill:   `"xy"`,
			target: 8,
		},
		{
			name:   "Unicode",
			text:   `"é"`,
			fill:   `"日"`,
			target: 3,
		},
		{
			name:   "TruncatedPair",
			text:   `"x"`,
			fill:   `"😀"`,
			target: 2,
		},
		{
			name:   "BoundaryJoin",
			text:   `"\ude00"`,
			fill:   `"\ud83d"`,
			target: 2,
		},
		{
			name:   "LongFill",
			text:   `"ab"`,
			fill:   `"abcdefghijklmnopqrstuvwxyz"`,
			target: 8,
		},
		{
			name:   "Default",
			text:   `"ab"`,
			fill:   `undefined`,
			target: 8,
		},
		{
			name:   "Empty",
			text:   `"ab"`,
			fill:   `""`,
			target: 8,
		},
		{
			name:   "NoOp",
			text:   `"abcdefgh"`,
			fill:   `"x"`,
			target: 4,
		},
		{
			name:   "LongResult",
			text:   `"ab"`,
			fill:   `"xy"`,
			target: 64,
		},
		{
			name:   "LongInput",
			text:   `"abcdefghijklmnopqrstuvwxyz"`,
			fill:   `"xy"`,
			target: 32,
		},
	} {
		for _, form := range []string{"Literal", "Created", "Mixed"} {
			for _, method := range []string{"padStart", "padEnd"} {
				b.Run(form+"/"+tc.name+"/"+method, func(b *testing.B) {
					var vm ekuma.VM
					receiver, fill := tc.text, tc.fill
					if form != "Literal" {
						receiver = "(" + receiver + " + '!').slice(0, -1)"
					}
					if form == "Created" && fill != "undefined" {
						fill = "(" + fill + " + '!').slice(0, -1)"
					}
					src := fmt.Sprintf(`var s = %s, f = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = s.%s(%d, f); return result; }`, receiver, fill, method, tc.target)
					if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
						b.Fatal(err)
					}
					b.ReportAllocs()
					b.ResetTimer()
					if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
						b.Fatal(err)
					}
				})
			}
		}
	}
}

// BenchmarkShortStringCandidates measures remaining materialization candidates and controls.
func BenchmarkShortStringCandidates(b *testing.B) {
	for _, tc := range []struct {
		name, text, fill, expression, setup string
	}{
		{
			name:       "Index",
			text:       `"abcabc"`,
			fill:       `"bc"`,
			expression: `s.indexOf(f)`,
			setup:      ``,
		},
		{
			name:       "LastIndex",
			text:       `"abcabc"`,
			fill:       `"bc"`,
			expression: `s.lastIndexOf(f)`,
			setup:      ``,
		},
		{
			name:       "Includes",
			text:       `"abcabc"`,
			fill:       `"bc"`,
			expression: `s.includes(f)`,
			setup:      ``,
		},
		{
			name:       "LongIndex",
			text:       `"abcdefghijklmnopqrstuvwxyz"`,
			fill:       `"xyz"`,
			expression: `s.indexOf(f)`,
			setup:      ``,
		},
		{
			name:       "Split",
			text:       `"a,b,c"`,
			fill:       `","`,
			expression: `s.split(f)`,
			setup:      ``,
		},
		{
			name:       "SplitUnits",
			text:       `"ab😀"`,
			fill:       `""`,
			expression: `s.split(f)`,
			setup:      ``,
		},
		{
			name:       "LongSplit",
			text:       `"ab,cd,ef,gh,ij,kl,mn,op"`,
			fill:       `","`,
			expression: `s.split(f)`,
			setup:      ``,
		},
		{
			name:       "Replace",
			text:       `"abcabc"`,
			fill:       `"bc"`,
			expression: `s.replace(f, "x")`,
			setup:      ``,
		},
		{
			name:       "ReplaceAll",
			text:       `"abcabc"`,
			fill:       `"bc"`,
			expression: `s.replaceAll(f, "x")`,
			setup:      ``,
		},
		{
			name:       "ReplaceMiss",
			text:       `"abcabc"`,
			fill:       `"z"`,
			expression: `s.replace(f, "x")`,
			setup:      ``,
		},
		{
			name:       "LongReplace",
			text:       `"abcdefghijklmnopqrstuvwxyz"`,
			fill:       `"abc"`,
			expression: `s.replace(f, "x")`,
			setup:      ``,
		},
		{
			name:       "Normalize",
			text:       `"abcdef"`,
			fill:       `"NFC"`,
			expression: `s.normalize(f)`,
			setup:      ``,
		},
		{
			name:       "NormalizeUnicode",
			text:       `"é日"`,
			fill:       `"NFD"`,
			expression: `s.normalize(f)`,
			setup:      ``,
		},
		{
			name:       "LongNormalize",
			text:       `"abcdefghijklmnopqrstuvwxyz"`,
			fill:       `"NFC"`,
			expression: `s.normalize(f)`,
			setup:      ``,
		},
		{
			name:       "LocaleUpper",
			text:       `"abc"`,
			fill:       `""`,
			expression: `s.toLocaleUpperCase()`,
			setup:      ``,
		},
		{
			name:       "LocaleLower",
			text:       `"ABC"`,
			fill:       `""`,
			expression: `s.toLocaleLowerCase()`,
			setup:      ``,
		},
		{
			name:       "LocaleCompare",
			text:       `"abc"`,
			fill:       `"abd"`,
			expression: `s.localeCompare(f)`,
			setup:      ``,
		},
		{
			name:       "Concat",
			text:       `"ab"`,
			fill:       `"cd"`,
			expression: `s.concat(f, "ef")`,
			setup:      ``,
		},
		{
			name:       "LongConcat",
			text:       `"abcdefghijklmnopqrstuvwxyz"`,
			fill:       `"xy"`,
			expression: `s.concat(f, "ef")`,
			setup:      ``,
		},
		{
			name:       "MultiConcat",
			text:       `"ab"`,
			fill:       `"cd"`,
			expression: `s + f + s`,
			setup:      ``,
		},
		{
			name:       "MultiJoin",
			text:       `"\ud83d"`,
			fill:       `"\ude00"`,
			expression: `s + f + "ab"`,
			setup:      ``,
		},
		{
			name:       "FromCharCode",
			text:       `"abc"`,
			fill:       `""`,
			expression: `String.fromCharCode(97, 98, 99)`,
			setup:      ``,
		},
		{
			name:       "FromCodePoint",
			text:       `"abc"`,
			fill:       `""`,
			expression: `String.fromCodePoint(0x1f600)`,
			setup:      ``,
		},
		{
			name:       "ArrayJoin",
			text:       `"ab"`,
			fill:       `"cd"`,
			expression: `a.join("")`,
			setup:      `var a = [s, f, s];`,
		},
		{
			name:       "ToNumber",
			text:       `"123456"`,
			fill:       `""`,
			expression: `+s`,
			setup:      ``,
		},
		{
			name:       "NumberString",
			text:       `"abc"`,
			fill:       `""`,
			expression: `String(i % 100000)`,
			setup:      ``,
		},
		{
			name:       "JSON",
			text:       `"ab"`,
			fill:       `""`,
			expression: `JSON.stringify(s)`,
			setup:      ``,
		},
		{
			name:       "MixedEquality",
			text:       `"abcdef"`,
			fill:       `"abcdef"`,
			expression: `s === "abcdef"`,
			setup:      ``,
		},
		{
			name:       "StartsWith",
			text:       `"abcdef"`,
			fill:       `"abc"`,
			expression: `s.startsWith(f)`,
			setup:      ``,
		},
		{
			name:       "Sort",
			text:       `"ab"`,
			fill:       `"cd"`,
			expression: `a.toSorted()`,
			setup:      `var a = [f, s, "a", f, s];`,
		},
		{
			name:       "Iterator",
			text:       `"ab😀"`,
			fill:       `""`,
			expression: `Array.from(s)`,
			setup:      ``,
		},
		{
			name:       "Raw",
			text:       `"ab"`,
			fill:       `"cd"`,
			expression: `String.raw(a, f)`,
			setup:      `var a = { raw: [s, s] };`,
		},
		{
			name:       "ConcatJoin",
			text:       `"\ud83d"`,
			fill:       `"\ude00"`,
			expression: `s.concat(f, s, f)`,
			setup:      ``,
		},
		{
			name:       "FromCharCodeLong",
			text:       `"abc"`,
			fill:       `""`,
			expression: `String.fromCharCode(65,66,67,68,69,70,71,72,73,74,75,76)`,
			setup:      ``,
		},
		{
			name:       "ArrayJoinLong",
			text:       `"abcdefghijklmnopqrstuvwxyz"`,
			fill:       `"cd"`,
			expression: `a.join(",")`,
			setup:      `var a = [s, f, s];`,
		},
		{
			name:       "NumberMethod",
			text:       `"abc"`,
			fill:       `""`,
			expression: `(i % 100000).toString()`,
			setup:      ``,
		},
		{
			name:       "NumberFixed",
			text:       `"abc"`,
			fill:       `""`,
			expression: `(i % 100000).toFixed(2)`,
			setup:      ``,
		},
		{
			name:       "LongNumberString",
			text:       `"abc"`,
			fill:       `""`,
			expression: `String(1234567890123456 + i)`,
			setup:      ``,
		},
		{
			name:       "PropertyRead",
			text:       `"abc"`,
			fill:       `""`,
			expression: `o[s]`,
			setup:      `var o = {abc: 1};`,
		},
		{
			name:       "MapReadSmall",
			text:       `"abc"`,
			fill:       `""`,
			expression: `m.get(s)`,
			setup:      `var m = new Map([["abc", 1], ["def", 2]]);`,
		},
		{
			name:       "MapReadIndexed",
			text:       `"abc"`,
			fill:       `""`,
			expression: `m.get(s)`,
			setup:      `var m = new Map([["abc", 1]]); for (var j = 0; j < 40; j++) m.set("k"+j, j);`,
		},
		{
			name:       "PropertyWrite",
			text:       `"abc"`,
			fill:       `""`,
			expression: `o[s] = i`,
			setup:      `var o = {abc: 1};`,
		},
		{
			name:       "Template",
			text:       `"ab"`,
			fill:       `"cd"`,
			expression: "`${s}${f}${s}`",
		},
		{
			name:       "TemplateJoin",
			text:       `"\ud83d"`,
			fill:       `"\ude00"`,
			expression: "`${s}${f}ab`",
		},
		{
			name:       "LongTemplate",
			text:       `"abcdefghijklmnopqrstuvwxyz"`,
			fill:       `"xy"`,
			expression: "`${s}${f}${s}`",
		},
		{
			name:       "HTMLBold",
			text:       `"x"`,
			fill:       `""`,
			expression: "s.bold()",
		},
		{
			name:       "HTMLLong",
			text:       `"abcdefghijklmnopqrstuvwxyz"`,
			fill:       `""`,
			expression: "s.bold()",
		},
	} {
		for _, form := range []string{"Literal", "Created"} {
			b.Run(form+"/"+tc.name, func(b *testing.B) {
				var vm ekuma.VM
				receiver, fill := tc.text, tc.fill
				if form == "Created" {
					receiver = "(" + receiver + " + '!').slice(0, -1)"
					fill = "(" + fill + " + '!').slice(0, -1)"
				}
				src := fmt.Sprintf(`var s = %s, f = %s; %s function run(n) { var result; for (var i = 0; i < n; i++) result = %s; return result; }`, receiver, fill, tc.setup, tc.expression)
				if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkStringToNumber measures decimal conversion and general-parser controls.
func BenchmarkStringToNumber(b *testing.B) {
	for _, tc := range []struct {
		name string
		text string
	}{
		{
			name: "Digits",
			text: `"123456"`,
		},
		{
			name: "EightDigits",
			text: `"99999999"`,
		},
		{
			name: "OneDigit",
			text: `"7"`,
		},
		{
			name: "LeadingZeros",
			text: `"00001234"`,
		},
		{
			name: "Signed",
			text: `"-123456"`,
		},
		{
			name: "Fraction",
			text: `"123.456"`,
		},
		{
			name: "Exponent",
			text: `"12.34e2"`,
		},
		{
			name: "Whitespace",
			text: `" 123456 "`,
		},
		{
			name: "Empty",
			text: `""`,
		},
		{
			name: "InvalidSuffix",
			text: `"1234567x"`,
		},
		{
			name: "Radix",
			text: `"0x1234"`,
		},
		{
			name: "LongDigits",
			text: `"123456789012345"`,
		},
		{
			name: "Number",
			text: `123456`,
		},
	} {
		for _, form := range []string{"Literal", "Created"} {
			if tc.name == "Number" && form == "Created" {
				continue
			}
			b.Run(form+"/"+tc.name, func(b *testing.B) {
				var vm ekuma.VM
				receiver := tc.text
				if form == "Created" {
					receiver = "(" + receiver + " + '!').slice(0, -1)"
				}
				src := fmt.Sprintf(`var s = %s; function run(n) { var result; for (var i = 0; i < n; i++) result = +s; return result; }`, receiver)
				if _, err := runScript(b.Context(), &vm, "setup", src); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

// BenchmarkObjectCopy copies the properties of an object literal in a loop with Object.assign
// or a spread, or lists its keys. One iteration is one operation.
func BenchmarkObjectCopy(b *testing.B) {
	const js = `
		function source(n) {
			const o = {};
			for (let i = 0; i < n; i++) o["k" + i] = i;
			return o;
		}
		function run(op, n, count) {
			const src = source(n);
			let r;
			switch (op) {
			case "assign":
				for (let i = 0; i < count; i++) r = Object.assign({}, src);
				break;
			case "assignOnto":
				for (let i = 0; i < count; i++) r = Object.assign({a: 1}, src);
				break;
			case "spread":
				for (let i = 0; i < count; i++) r = {...src};
				break;
			case "keys":
				for (let i = 0; i < count; i++) r = Object.keys(src);
				break;
			}
			return r;
		}`
	for _, op := range []string{"assign", "assignOnto", "spread", "keys"} {
		for _, n := range []int{8, 64} {
			b.Run(fmt.Sprintf("%s/%d", op, n), func(b *testing.B) {
				ctx := b.Context()
				var vm ekuma.VM
				if _, err := runScript(ctx, &vm, "copy.js", js); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%q, %d, %d)", op, n, b.N)); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}

const sortBenchJS = `
var src;
function setup(kind, n) {
	var seed = 1;
	src = kind === "Array" || kind === "String" ? [] : new globalThis[kind](n);
	for (var i = 0; i < n; i++) {
		seed = (seed * 1103515245 + 12345) % 2147483648;
		var v = seed % 100000;
		src[i] = kind === "String" ? "k" + v : v;
	}
}
function byNumber(a, b) {
	return a - b;
}
function run(withComparator, n) {
	for (var i = 0; i < n; i++) {
		if (withComparator) {
			src.slice().sort(byNumber);
		} else {
			src.slice().sort();
		}
	}
}
`

// BenchmarkSort sorts 1000 pseudo-random elements, with a comparison function or in the default
// order. One iteration is one copy and sort.
func BenchmarkSort(b *testing.B) {
	for _, bc := range []struct {
		name           string
		kind           string
		withComparator bool
	}{
		{
			name:           "comparator/Array",
			kind:           "Array",
			withComparator: true,
		},
		{
			name: "default/Array",
			kind: "Array",
		},
		{
			name: "default/String",
			kind: "String",
		},
		{
			name:           "comparator/Float64Array",
			kind:           "Float64Array",
			withComparator: true,
		},
		{
			name: "default/Float64Array",
			kind: "Float64Array",
		},
	} {
		b.Run(bc.name, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "sort.js", sortBenchJS); err != nil {
				b.Fatal(err)
			}
			if _, err := runScript(ctx, &vm, "setup", fmt.Sprintf("setup(%q, 1000)", bc.kind)); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%t, %d)", bc.withComparator, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkArrayFrom copies a 100-element source with Array.from. One iteration is one copy.
func BenchmarkArrayFrom(b *testing.B) {
	const js = `
		var arr = [];
		for (var i = 0; i < 100; i++) arr.push(i);
		var str = "abcdefghij".repeat(10);
		function run(src, n) {
			for (var i = 0; i < n; i++) Array.from(src);
		}`
	for _, src := range []string{"arr", "str"} {
		b.Run(src, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "from.js", js); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%s, %d)", src, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkClassFields constructs an instance of a class with four properties, set by its
// constructor or defined by fields. One iteration is one construction.
func BenchmarkClassFields(b *testing.B) {
	const js = `
		class Assigned { constructor() { this.a = 0; this.b = 0; this.c = 0; this.d = 0; } }
		class Bare { a; b; c; d; }
		class Literal { a = 0; b = ""; c = null; d = true; }
		class Computed { a = 0; b = 1 + 1; c = []; d = {}; }
		function run(C, n) {
			for (var i = 0; i < n; i++) new C();
		}`
	for _, c := range []string{"Assigned", "Bare", "Literal", "Computed"} {
		b.Run(c, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "fields.js", js); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%s, %d)", c, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkError creates an Error three calls deep, and reads its stack in the read case.
// One iteration is one creation.
func BenchmarkError(b *testing.B) {
	const js = `
		class Thing {
			make(read) {
				const e = new Error("x");
				if (read) e.stack;
				return e;
			}
		}
		const thing = new Thing();
		function inner(read) { return thing.make(read); }
		function run(read, n) {
			for (var i = 0; i < n; i++) inner(read);
		}`
	for _, read := range []bool{false, true} {
		name := "create"
		if read {
			name = "read"
		}
		b.Run(name, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "error.js", js); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(ctx, &vm, "run", fmt.Sprintf("run(%t, %d)", read, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

func BenchmarkPerfOptimizations(b *testing.B) {
	cases := []struct {
		name  string
		setup string
		run   string
	}{
		{
			name:  "AsyncGenQueue2000",
			setup: `async function* gen() { for (let i = 0; i < 2000; i++) yield i; }`,
			run:   `{ const g = gen(); for (let i = 0; i < 2000; i++) g.next(); }`,
		},
		{
			name: "JSONStringifyDeep200",
			setup: `
				let deep = { v: 0 };
				for (let i = 1; i < 200; i++) deep = { v: i, child: deep };
			`,
			run: `JSON.stringify(deep);`,
		},
		{
			name: "JSONStringifyDeep1000",
			setup: `
				let deep = { v: 0 };
				for (let i = 1; i < 1000; i++) deep = { v: i, child: deep };
			`,
			run: `JSON.stringify(deep);`,
		},
		{
			name:  "RegExpReplaceNoDollar",
			setup: `const s = "a1b2c3d4e5".repeat(200); const re = /\d/g;`,
			run:   `s.replace(re, "X");`,
		},
		{
			name:  "StringReplaceAllNoDollar",
			setup: `const s = "foo,bar,baz,".repeat(200);`,
			run:   `s.replaceAll("bar", "QUX");`,
		},
		{
			name:  "TypedArraySortUint8",
			setup: `const src = new Uint8Array(4096); for (let i = 0; i < src.length; i++) src[i] = (i * 73 + 19) & 255; const dst = new Uint8Array(4096);`,
			run:   `dst.set(src); dst.sort();`,
		},
		{
			name:  "TypedArraySortInt16",
			setup: `const src = new Int16Array(4096); for (let i = 0; i < src.length; i++) src[i] = ((i * 7919) & 0xffff) - 32768; const dst = new Int16Array(4096);`,
			run:   `dst.set(src); dst.sort();`,
		},
		{
			name:  "TypedArraySortInt32",
			setup: `const src = new Int32Array(4096); for (let i = 0; i < src.length; i++) src[i] = (i * 2654435761) | 0; const dst = new Int32Array(4096);`,
			run:   `dst.set(src); dst.sort();`,
		},
		{
			name:  "ArrayToReversed",
			setup: `const a = Array.from({ length: 4096 }, (_, i) => i);`,
			run:   `a.toReversed();`,
		},
		{
			name:  "ArrayToSpliced",
			setup: `const a = Array.from({ length: 4096 }, (_, i) => i);`,
			run:   `a.toSpliced(2048, 4, 1, 2, 3, 4);`,
		},
		{
			name:  "ArrayWith",
			setup: `const a = Array.from({ length: 4096 }, (_, i) => i);`,
			run:   `a.with(2048, 999);`,
		},
		{
			name:  "ArrayFromArrayLike",
			setup: `const like = { length: 1024 }; for (let i = 0; i < 1024; i++) like[i] = i;`,
			run:   `Array.from(like);`,
		},
		{
			name:  "ArrayFromArrayLikeMap",
			setup: `const like = { length: 1024 };`,
			run:   `Array.from(like, (_, i) => i);`,
		},
		{
			name:  "ArrayFromIterableInts",
			setup: `const a = Array.from({ length: 1024 }, (_, i) => i);`,
			run:   `Array.from(a);`,
		},
		{
			name:  "ArrayMapLarge",
			setup: `const a = Array(131072).fill(1);`,
			run:   `a.map(x => x + 1);`,
		},
		{
			name:  "ArrayMapGrowthBoundary",
			setup: `const a = Array((1 << 20) + 1).fill(1);`,
			run:   `a.map(x => x + 1);`,
		},
		{
			name:  "ArrayMapIntToFloat",
			setup: `const a = Array(131072).fill(1);`,
			run:   `a.map((x, i) => i === 4200 ? 0.5 : x);`,
		},
		{
			name:  "ArrayMapAlternatingSizes",
			setup: `const a = Array(131072).fill(1), b = Array(524288).fill(1);`,
			run:   `a.map(x => x + 1); b.map(x => x + 1);`,
		},
		{
			name:  "ArrayFilterLarge",
			setup: `const a = Array(131072).fill(1);`,
			run:   `a.filter(x => x);`,
		},
		{
			name:  "ArrayFilterPrefix",
			setup: `const a = Array(131072).fill(1);`,
			run:   `a.filter((_, i) => i < 20000);`,
		},
		{
			name:  "ArrayFilterChangingRate",
			setup: `const a = Array(131072).fill(1);`,
			run:   `a.filter((_, i) => i % 16 === 0 || i >= 65536);`,
		},
		{
			name:  "ArrayFilterInts",
			setup: `const a = Array.from({ length: 1024 }, (_, i) => i);`,
			run:   `a.filter(x => (x & 1) === 0);`,
		},
		{
			name:  "ArrayFilterFloats",
			setup: `const a = Array.from({ length: 1024 }, (_, i) => i + 0.5);`,
			run:   `a.filter(x => x > 500);`,
		},
		{
			name: "IncGetIndexPackedInts",
			setup: `
				const a = [];
				for (let k = 0; k < 1024; k++) a.push(k);
				function sum3(arr) {
					let s = 0, i0 = -1, i1 = 0, i2 = 1;
					for (let k = 0; k < 1000; k++) {
						s = s + arr[++i0] + arr[++i1] + arr[++i2];
					}
					return s;
				}
			`,
			run: `sum3(a);`,
		},
		{
			name: "StringPlusNumberShort",
			setup: `
				function run() {
					let r;
					for (let i = 0; i < 1000; i++) r = "k" + i;
					return r;
				}
			`,
			run: `run();`,
		},
		{
			name: "StringPlusNumberMedium",
			setup: `
				function run() {
					let r;
					for (let i = 0; i < 1000; i++) r = "item_prefix_" + i;
					return r;
				}
			`,
			run: `run();`,
		},
		{
			name: "StringPlusNumberAppendLoop",
			setup: `
				function run() {
					let s = "x";
					for (let i = 0; i < 200; i++) s += i;
					return s;
				}
			`,
			run: `run();`,
		},
		{
			name: "NumberPlusStringMedium",
			setup: `
				function run() {
					let r;
					for (let i = 0; i < 1000; i++) r = i + "_item_suffix";
					return r;
				}
			`,
			run: `run();`,
		},
		{
			name: "NumberPlusStringPrependLoop",
			setup: `
				function run() {
					let s = "x";
					for (let i = 0; i < 200; i++) s = i + s;
					return s;
				}
			`,
			run: `run();`,
		},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			ctx := b.Context()
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "setup.js", tc.setup); err != nil {
				b.Fatal(err)
			}
			script, err := vm.ParseScript(b.Context(), "bench.js", tc.run)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := script.Evaluate(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkQuietExecCall(b *testing.B) {
	cases := []struct {
		name  string
		setup string
		body  string
	}{
		{
			name: "IndirectNonMap",
			setup: `
				const o = { f: Math.abs };
				const k = "f";
			`,
			body: `sum += o[k](-i);`,
		},
		{
			name: "IndirectMapGet",
			setup: `
				const m = new Map([[0, 1], [1, 2], [2, 3], [3, 4]]);
				const k = "get";
			`,
			body: `sum += m[k](i & 3);`,
		},
		{
			name:  "DirectCallUndef",
			setup: `const f = Math.abs;`,
			body:  `sum += f(-i);`,
		},
		{
			name:  "DirectMapGet",
			setup: `const m = new Map([[0, 1], [1, 2], [2, 3], [3, 4]]);`,
			body:  `sum += m.get(i & 3);`,
		},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			var vm ekuma.VM
			src := tc.setup + `
				function run(n) {
					let sum = 0;
					for (let i = 0; i < n; i++) {
						` + tc.body + `
					}
					return sum;
				}
			`
			if _, err := runScript(b.Context(), &vm, "setup.js", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runScript(b.Context(), &vm, "run.js", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

func BenchmarkParseJSONModule(b *testing.B) {
	small := `{"name":"ekuma","version":1,"enabled":true,"tags":["js","es2026"]}`
	large := gameDataJSON(200)
	b.Run("FreshVM/Small", func(b *testing.B) {
		ctx := b.Context()
		b.SetBytes(int64(len(small)))
		b.ReportAllocs()
		for b.Loop() {
			var vm ekuma.VM
			if _, err := vm.ParseJSONModule(ctx, "small.json", small); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ReuseVM/Small", func(b *testing.B) {
		ctx := b.Context()
		var vm ekuma.VM
		if _, err := vm.ParseJSONModule(ctx, "warmup.json", small); err != nil {
			b.Fatal(err)
		}
		b.SetBytes(int64(len(small)))
		b.ReportAllocs()
		for b.Loop() {
			if _, err := vm.ParseJSONModule(ctx, "small.json", small); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("FreshVM/GameData", func(b *testing.B) {
		ctx := b.Context()
		b.SetBytes(int64(len(large)))
		b.ReportAllocs()
		for b.Loop() {
			var vm ekuma.VM
			if _, err := vm.ParseJSONModule(ctx, "data.json", large); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ReuseVM/GameData", func(b *testing.B) {
		ctx := b.Context()
		var vm ekuma.VM
		if _, err := vm.ParseJSONModule(ctx, "warmup.json", large); err != nil {
			b.Fatal(err)
		}
		b.SetBytes(int64(len(large)))
		b.ReportAllocs()
		for b.Loop() {
			if _, err := vm.ParseJSONModule(ctx, "data.json", large); err != nil {
				b.Fatal(err)
			}
		}
	})
}
