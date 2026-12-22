// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestQueryOfMissingKeyNotInterned(t *testing.T) {
	for _, tc := range []struct {
		name  string
		query string
	}{
		{
			name:  "get",
			query: `o[k]`,
		},
		{
			name:  "in",
			query: `k in o`,
		},
		{
			name:  "Object.hasOwn",
			query: `Object.hasOwn(o, k)`,
		},
		{
			name:  "hasOwnProperty",
			query: `o.hasOwnProperty(k)`,
		},
		{
			name:  "Reflect.has",
			query: `Reflect.has(o, k)`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx := newTestContext(t)
			if _, err := runScript(cx, "warm", `o = {}; var k = "warm"; `+tc.query); err != nil {
				t.Fatalf("runScript: %v", err)
			}
			before := engine.InternedCount(cx)
			if _, err := runScript(cx, "query", `
				o = {};
				for (let i = 0; i < 10000; i++) {
					const k = "k" + i;
					`+tc.query+`;
				}
			`); err != nil {
				t.Fatalf("runScript: %v", err)
			}
			if got := engine.InternedCount(cx); got != before {
				t.Errorf("got %d interned strings, want %d", got, before)
			}
		})
	}
}

func TestShortQueryKeyAndHasOwnPropertyPlainAllocs(t *testing.T) {
	cx := newTestContext(t)
	plainObj := cx.NewPlainObject().Object()
	miss := cx.NewString("z9x8q7")
	if !heap.ValueIsShortString(miss) {
		t.Fatal("expected short string")
	}

	if has, ok := heap.RealmHasOwnPropertyPlain(engine.RealmPartOf(cx), plainObj, miss); has || !ok {
		t.Fatalf("HasOwnPropertyPlain(plainObj, miss) = (%t, %t), want (false, true)", has, ok)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		has, ok := heap.RealmHasOwnPropertyPlain(engine.RealmPartOf(cx), plainObj, miss)
		if has || !ok {
			t.Fatal("unexpected result")
		}
	}); allocs != 0 {
		t.Errorf("HasOwnPropertyPlain(plainObj, short miss) allocs = %v, want 0", allocs)
	}

	// Pending builtin global on the global object is still found without allocating.
	pending := cx.NewString("Math")
	if has, ok := heap.RealmHasOwnPropertyPlain(engine.RealmPartOf(cx), heap.RealmGlobal(engine.RealmPartOf(cx)), pending); !has || !ok {
		t.Fatalf("HasOwnPropertyPlain(Global, Math) = (%t, %t), want (true, true)", has, ok)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		has, ok := heap.RealmHasOwnPropertyPlain(engine.RealmPartOf(cx), heap.RealmGlobal(engine.RealmPartOf(cx)), pending)
		if !has || !ok {
			t.Fatal("unexpected result")
		}
	}); allocs != 0 {
		t.Errorf("HasOwnPropertyPlain(Global, pending Math) allocs = %v, want 0", allocs)
	}

	if allocs := testing.AllocsPerRun(100, func() {
		has, ok := heap.RealmHasOwnPropertyPlain(engine.RealmPartOf(cx), heap.RealmGlobal(engine.RealmPartOf(cx)), miss)
		if has || !ok {
			t.Fatal("unexpected result")
		}
	}); allocs != 0 {
		t.Errorf("HasOwnPropertyPlain(Global, short miss) allocs = %v, want 0", allocs)
	}

	// ShortQueryKey hits (index and interned) allocate nothing.
	idxKey := cx.NewString("12345")
	if allocs := testing.AllocsPerRun(100, func() {
		k := heap.SpaceShortQueryKey(engine.SpaceOf(cx), idxKey)
		if k.Key() != nil || k.Idx() != 12345 {
			t.Fatalf("ShortQueryKey(12345) = %+v", k)
		}
	}); allocs != 0 {
		t.Errorf("ShortQueryKey(index) allocs = %v, want 0", allocs)
	}

	internedShort := heap.RealmShortString(engine.RealmPartOf(cx), "length")
	if allocs := testing.AllocsPerRun(100, func() {
		k := heap.SpaceShortQueryKey(engine.SpaceOf(cx), internedShort)
		if k.Missing() || k.Key() != cx.Key(heap.KeyLength) {
			t.Fatalf("ShortQueryKey(length) = %+v", k)
		}
	}); allocs != 0 {
		t.Errorf("ShortQueryKey(interned) allocs = %v, want 0", allocs)
	}

	// ShortQueryKey miss allocates only a single combined shortText object (no duplicate ShortText).
	if allocs := testing.AllocsPerRun(100, func() {
		k := heap.SpaceShortQueryKey(engine.SpaceOf(cx), miss)
		if !k.Missing() || k.Key().String() != "z9x8q7" {
			t.Fatalf("ShortQueryKey(miss) = %+v", k)
		}
	}); allocs > 1 {
		t.Errorf("ShortQueryKey(miss) allocs = %v, want <= 1", allocs)
	}
}

func BenchmarkShortQueryKeyMiss(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	miss := cx.NewString("z9x8q7")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = heap.SpaceShortQueryKey(engine.SpaceOf(cx), miss)
	}
}

func BenchmarkHasOwnPropertyPlainShortMiss(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	plainObj := cx.NewPlainObject().Object()
	miss := cx.NewString("z9x8q7")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, _ = heap.RealmHasOwnPropertyPlain(engine.RealmPartOf(cx), plainObj, miss)
	}
}

func TestReversedQuery(t *testing.T) {
	const typedArray = `const view = new Uint8Array();
		Object.setPrototypeOf(view, new Proxy({}, {has: () => true, get: () => 42}));`
	for _, tc := range []struct {
		key   string
		setup string
		test  string
	}{
		{
			key:  "hasOwnProperty",
			test: `typeof ({}[key]) === "function"`,
		},
		{
			key:  "SharedArrayBuffer",
			test: `Object.hasOwn(globalThis,key) && typeof globalThis[key] === "function"`,
		},
		{
			key:   "5432109876.1-",
			setup: typedArray,
			test:  `key in view && view[key] === 42`,
		},
		{
			key:   "-1.6789012345",
			setup: typedArray,
			test:  `!Reflect.has(view,key) && view[key] === undefined`,
		},
		{
			key:  "missing文字列のとても長いプロパティ名",
			test: `(() => { try { null[key]; } catch(e) { return e.message.includes(key); } })()`,
		},
	} {
		t.Run(tc.key, func(t *testing.T) {
			cx := newTestContext(t)
			fn, err := runScript(cx, "query", `(key => {`+tc.setup+`return `+tc.test+`; })`)
			if err != nil {
				t.Fatal(err)
			}
			key := cx.NewString(wtf8.FromValidUTF8(nil, tc.key[4:]))
			for i := 3; i >= 0; i-- {
				key = cx.Prepend(key, heap.Character(tc.key[i]))
			}
			if heap.DequeBuilder(heap.ValueRawObject(key)) == nil {
				t.Fatal("expected a deque builder")
			}
			got, err := cx.HostCall(fn, heap.Undefined, []heap.Value{key})
			if err != nil || !heap.ToBoolean(got) {
				t.Errorf("query: got %v, %v", got, err)
			}
		})
	}
}

func TestMissingQueryKeyText(t *testing.T) {
	cx := newTestContext(t)
	key := cx.NewString("ntProperty")
	for _, c := range []byte("esba") {
		key = cx.Prepend(key, heap.Character(c))
	}
	if heap.DequeBuilder(heap.ValueRawObject(key)) == nil {
		t.Fatal("expected deque key")
	}
	if got := heap.ObjectRawString(heap.MissingQueryKey(heap.ValueRawObject(key)).Key()); got != "absentProperty" {
		t.Errorf("missing key text = %q", got)
	}
}
