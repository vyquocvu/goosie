// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestPrimitiveElements(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	o := heap.ValueMaterializeString(cx.NewString("abc"))
	if _, ok := heap.Element(o, 0); ok {
		t.Error("Element reported a stored element for a primitive")
	}
	if o.SetElement(0, heap.True) {
		t.Error("SetElement reported a stored element for a primitive")
	}
}

func TestCachedReadThroughLazyPrototype(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	key := cx.Intern("value")
	var receiver *heap.Object
	proto := cx.NewLazyObject(nil, func(cx *engine.ExecutionContext, proto *heap.Object) {
		cx.Define(receiver, key, heap.Number(2), heap.FlagsData)
		cx.Define(proto, key, heap.Number(1), heap.FlagsData)
	})
	receiver = cx.NewObject(proto)

	var cache engine.PropertyCache
	for _, want := range []float64{1, 2} {
		got := cx.GetVCached(heap.ObjectValue(receiver), heap.NamedKey(key), &cache)
		if !got.IsNumber() || got.Number() != want {
			t.Errorf("read returned %v, want %v", got, want)
		}
	}
}

// Each operation gets a fresh object so an earlier lookup cannot initialize it.
func TestLazyPropertyOperations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		script string
	}{
		{
			name:   "indexed getter",
			script: `const child = Object.create(subject); child[1] === child;`,
		},
		{
			name:   "own descriptor",
			script: `Object.getOwnPropertyDescriptor(subject, "0")?.value;`,
		},
		{
			name:   "inherited query key",
			script: `["installed", "ByInit"].join("") in subject;`,
		},
		{
			name:   "inherited read-only index",
			script: `Reflect.set(Object.create(subject), 0, false);`,
		},
		{
			name:   "redefine index",
			script: `Reflect.defineProperty(subject, 1, {value: 2});`,
		},
		{
			name:   "delete index",
			script: `delete subject[0]; Reflect.ownKeys(subject).includes("0");`,
		},
		{
			name: "array species constructor",
			script: `
				const proto = Object.getPrototypeOf(subject);
				proto.constructor = Array;
				delete Array.prototype.constructor;
				Object.setPrototypeOf(Array.prototype, subject);
				[].slice();
				Object.hasOwn(proto, "installedByInit");
			`,
		},
		{
			name: "array iterator",
			script: `
				const proto = Object.getPrototypeOf(subject);
				proto[Symbol.iterator] = Array.prototype.values;
				delete Array.prototype[Symbol.iterator];
				Object.setPrototypeOf(Array.prototype, subject);
				for (const value of []) {}
				Object.hasOwn(proto, "installedByInit");
			`,
		},
		{
			name:   "enumerate",
			script: `Reflect.ownKeys(subject).join();`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runLazyPropertyOperation(t, tc.script, true)
			want := runLazyPropertyOperation(t, tc.script, false)
			if got != want {
				t.Errorf("lazy object returned %q, eagerly initialized object returned %q", got, want)
			}
		})
	}
}

func runLazyPropertyOperation(t *testing.T, script string, lazy bool) string {
	t.Helper()
	cx := newTestContext(t)
	proto := cx.NewObject(nil)
	init := func(cx *engine.ExecutionContext, o *heap.Object) {
		var data heap.PropDesc
		data.SetValue(heap.True)
		data.SetConfigurable(true)
		cx.DefinePropertyOrThrow(o, heap.IndexKey(0), data)
		var accessor heap.PropDesc
		accessor.SetGetter(cx.NewFunction("get 1", func(_ *engine.ExecutionContext, this heap.Value, _ []heap.Value) heap.Value {
			return this
		}).Object())
		cx.DefinePropertyOrThrow(o, heap.IndexKey(1), accessor)
		cx.Define(proto, cx.Intern("installedByInit"), heap.True, heap.FlagsData)
	}
	var subject *heap.Object
	if lazy {
		subject = cx.NewLazyObject(proto, init)
	} else {
		subject = cx.NewObject(proto)
		init(cx, subject)
	}
	cx.Define(cx.GlobalObject().Object(), cx.Intern("subject"), heap.ObjectValue(subject), heap.FlagsData)
	v, err := runScript(cx, "lookup", script)
	if err != nil {
		t.Fatalf("lazy=%t: %v", lazy, err)
	}
	return string(cx.ToString(v))
}

func TestGlobalReadThroughLazyPrototype(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	declare, err := cx.ParseScript(nil, "declare", "let fromLazy = 2;")
	if err != nil {
		t.Fatal(err)
	}
	global := cx.GlobalObject().Object()
	proto := cx.NewLazyObject(cx.ProtoOf(global), func(cx *engine.ExecutionContext, o *heap.Object) {
		cx.Define(o, cx.Intern("fromLazy"), heap.Number(1), heap.FlagsData)
		declare.CallScript()
	})
	cx.SetPrototypeOf(global, proto)
	v, err := runScript(cx, "read", "fromLazy")
	if err != nil {
		t.Fatal(err)
	}
	if !v.IsNumber() || v.Number() != 2 {
		t.Errorf("global read returned %v, want 2", v)
	}
}

func TestPlainOwnPropertyQueryDefersLazyInitialization(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	o := cx.NewLazyObject(nil, func(*engine.ExecutionContext, *heap.Object) {
		t.Error("side-effect-free query ran the initializer")
	})
	if _, ok := cx.Quiet().HasOwnPropertyPlain(o, heap.Number(0)); ok {
		t.Error("side-effect-free query accepted an uninitialized object")
	}
}

func TestCachedStringReadAcrossRealms(t *testing.T) {
	a, _ := engine.NewExecutionContext(nil)
	key := a.Intern("value")
	a.Define(a.Intrinsic(heap.IntrinsicStringPrototype), key, heap.Number(1), heap.FlagsData)
	b := a.CreateRealm(func(cx *engine.ExecutionContext) {
		cx.Define(cx.Intrinsic(heap.IntrinsicStringPrototype), key, heap.Number(2), heap.FlagsData)
	})

	str := a.NewString("text")
	var cache engine.PropertyCache
	if got := a.GetVCached(str, heap.NamedKey(key), &cache); !got.IsNumber() || got.Number() != 1 {
		t.Errorf("read in first realm returned %v, want 1", got)
	}
	if got := b.GetVCached(str, heap.NamedKey(key), &cache); !got.IsNumber() || got.Number() != 2 {
		t.Errorf("read in second realm returned %v, want 2", got)
	}
}

func TestGetPrototypeFromConstructorMissingIntrinsic(t *testing.T) {
	cx := newTestContext(t)
	var target heap.Value
	cx.CreateRealm(func(cx *engine.ExecutionContext) {
		var err error
		target, err = runScript(cx, "target", `function Target() {} Target.prototype = null; Target;`)
		if err != nil {
			t.Fatal(err)
		}
	})

	// Only the initial realm has the Date built-in.
	defer func() {
		if recover() == nil {
			t.Error("expected a panic for the missing Date prototype in the target's realm")
		}
	}()
	cx.GetPrototypeFromConstructor(target.Object(), heap.IntrinsicDatePrototype)
}

func TestReadNamedSlotDoesNotDisplaceCacheOnUncachedPaths(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	key := cx.Intern("x")

	proto := cx.NewObject(nil)
	var acc heap.PropDesc
	acc.SetSetter(cx.NewFunction("set x", func(_ *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
		return heap.Undefined
	}).Object())
	cx.DefinePropertyOrThrow(proto, heap.NamedKey(key), acc)

	// Seed c with two distinct own-property shapes.
	a := cx.NewObject(nil)
	cx.Define(a, key, heap.Number(1), heap.FlagsData)
	b := cx.NewObject(proto)
	cx.Define(b, cx.Intern("other"), heap.Number(0), heap.FlagsData)
	cx.Define(b, key, heap.Number(2), heap.FlagsData)

	// Inherited setter-only accessor object (uncached by ReadNamedSlot).
	cObj := cx.NewObject(proto)
	cx.Define(cObj, cx.Intern("third"), heap.Number(0), heap.FlagsData)

	var c heap.PropCache
	pa, _ := heap.ObjectShape(a).Lookup(key)
	pb, _ := heap.ObjectShape(b).Lookup(key)
	pc, _ := heap.ObjectShape(proto).Lookup(key)

	heap.SpaceReadNamedSlot(engine.SpaceOf(cx), a, a, pa, &c)
	heap.SpaceReadNamedSlot(engine.SpaceOf(cx), b, b, pb, &c)
	if c.Shape() != heap.ObjectShape(b) || c.Second().Shape() != heap.ObjectShape(a) || c.Overflow() != nil {
		t.Fatalf("unexpected initial cache state: shape=%p second=%p overflow=%p", c.Shape(), c.Second().Shape(), c.Overflow())
	}

	val, getter, displaced := heap.SpaceReadNamedSlot(engine.SpaceOf(cx), cObj, proto, pc, &c)
	if !val.IsUndefined() || getter != nil || displaced {
		t.Errorf("ReadNamedSlot on inherited setter-only accessor = (%v, %v, %v), want (undefined, nil, false)", val, getter, displaced)
	}
	if c.Shape() != heap.ObjectShape(b) || c.Second().Shape() != heap.ObjectShape(a) || c.Overflow() != nil {
		t.Errorf("uncached ReadNamedSlot corrupted cache: shape=%p second=%p overflow=%p", c.Shape(), c.Second().Shape(), c.Overflow())
	}
}

func TestStringIteratorClearsStringOnExhaustion(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	it := quiet.NewStringIterator("a")
	if v, ok := quiet.StringIteratorStep(cx.Quiet(), nil, it); !ok || v.String() != "a" {
		t.Fatalf("first step = (%q, %v), want (\"a\", true)", v.String(), ok)
	}
	if it.Str() != "" {
		t.Errorf("exhausted StringIterator retained Str = %q", it.Str())
	}
	if _, ok := quiet.StringIteratorStep(cx.Quiet(), nil, it); ok {
		t.Errorf("second step unexpectedly succeeded")
	}
}

func TestObjectTagStringDoesNotCacheLongTags(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	long := wtf8.String(make([]byte, 128))
	v1 := cx.ObjectTagString(long)
	v2 := cx.ObjectTagString(long)
	if heap.ValueMaterializeString(v1) == heap.ValueMaterializeString(v2) {
		t.Errorf("long Symbol.toStringTag was cached permanently in ObjectTagStrings")
	}
	short := wtf8.String("CustomTag")
	s1 := cx.ObjectTagString(short)
	s2 := cx.ObjectTagString(short)
	if heap.ValueMaterializeString(s1) != heap.ValueMaterializeString(s2) {
		t.Errorf("short Symbol.toStringTag was not cached")
	}
}

func TestSealOrFreezePrivateShapeInvalidatesReadIC(t *testing.T) {
	cx := newTestContext(t)
	script, err := cx.ParseScript(nil, "seal_ic.js", wtf8.String(`
		function read(o) { return o.x; }
		// Make read(o) megamorphic so shapes are recorded in namedReads.
		for (let i = 0; i < 16; i++) {
			const m = {};
			m["p" + i] = i;
			m.x = i;
			read(m);
		}
		// Private shape via delete; Object.seal clears FlagConfigurable without changing FlagWritable.
		const a = { tmp: 1, x: 42 };
		delete a.tmp;
		const r1 = read(a);
		Object.seal(a);
		const r2 = read(a);

		// Private shape with non-writable, configurable property; Object.freeze clears only FlagConfigurable.
		const b = { tmp: 1 };
		delete b.tmp;
		Object.defineProperty(b, "x", { value: 99, writable: false, configurable: true, enumerable: true });
		const r3 = read(b);
		Object.freeze(b);
		const r4 = read(b);

		// Prototype with private shape sealed after megamorphic read.
		const proto = { tmp: 1, x: 7 };
		delete proto.tmp;
		const child = Object.create(proto);
		const r5 = read(child);
		Object.seal(proto);
		const r6 = read(child);

		[r1, r2, r3, r4, r5, r6].join(",");
	`))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := script.ScriptEvaluation()
	if err != nil {
		t.Fatalf("ScriptEvaluation: %v", err)
	}
	if got, want := string(v.String()), "42,42,99,99,7,7"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestForInLazyPrototypeMutation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		reparent bool
		want     string
	}{
		{
			name:     "DetachToNil",
			reparent: false,
			want:     "own",
		},
		{
			name:     "ReparentToOther",
			reparent: true,
			want:     "own,fromP3",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cx := newTestContext(t)
			var p1, p3 *heap.Object
			if tc.reparent {
				p3 = cx.NewObject(nil)
				cx.Define(p3, cx.Intern("fromP3"), heap.Number(3), heap.FlagsData)
			}
			p2 := cx.NewLazyObject(nil, func(cx *engine.ExecutionContext, o *heap.Object) {
				cx.SetPrototypeOf(p1, p3)
				cx.Define(o, cx.Intern("fromP2"), heap.Number(2), heap.FlagsData)
			})
			p1 = cx.NewObject(p2)
			obj := cx.NewObject(p1)
			cx.Define(obj, cx.Intern("own"), heap.Number(1), heap.FlagsData)
			cx.Define(cx.GlobalObject().Object(), cx.Intern("obj"), heap.ObjectValue(obj), heap.FlagsData)

			v, err := runScript(cx, "forin", `
				const keys = [];
				for (const k in obj) {
					keys.push(k);
				}
				keys.join(",");
			`)
			if err != nil {
				t.Fatalf("runScript: %v", err)
			}
			if got := string(v.String()); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
