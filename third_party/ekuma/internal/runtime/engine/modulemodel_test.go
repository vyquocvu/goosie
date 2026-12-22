// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

type modelEdgePhase uint8

const (
	edgeEager modelEdgePhase = iota
	edgeDeferNoRead
	edgeDeferReadBefore
	edgeDeferReadAfter
	edgeDynImport
	edgeDynDefer
	edgePhaseCount
)

type modelModBehavior uint8

const (
	modSync modelModBehavior = iota
	modTLAMicrotask
	modTLAGate
	modSyncThrow
	modTLAGateThrow
	modBehaviorCount
)

type modelEdge struct {
	to    int
	phase modelEdgePhase
}

type modelNode struct {
	behavior modelModBehavior
	edges    []modelEdge
}

type modelGraph struct {
	nodes     []modelNode
	entry     int
	gateOrder []int
}

func (g *modelGraph) moduleSource(i int) string {
	n := g.nodes[i]
	var b strings.Builder
	for ei, e := range n.edges {
		switch e.phase {
		case edgeEager:
			fmt.Fprintf(&b, "import * as _e%d from %q;\n", ei, modName(e.to))
		case edgeDeferNoRead, edgeDeferReadBefore, edgeDeferReadAfter:
			fmt.Fprintf(&b, "import defer * as _d%d from %q;\n", ei, modName(e.to))
		}
	}
	fmt.Fprintf(&b, "__log(\"enter:%d\");\n", i)
	fmt.Fprintf(&b, "void import.meta;\n")

	for ei, e := range n.edges {
		switch e.phase {
		case edgeDeferReadBefore:
			fmt.Fprintf(&b, "try { void _d%d.val; __log(\"dreadB:%d->%d\"); } catch (err) { __log(\"derrB:%d->%d:\" + err.name); }\n", ei, i, e.to, i, e.to)
		case edgeDynImport:
			fmt.Fprintf(&b, "__track(import(%q));\n", modName(e.to))
		case edgeDynDefer:
			fmt.Fprintf(&b, "__track(import.defer(%q).then(ns => { try { void ns.val; } catch (err) {} }));\n", modName(e.to))
		}
	}

	switch n.behavior {
	case modSync:
		// Pure synchronous module.
	case modTLAMicrotask:
		b.WriteString("await Promise.resolve();\n")
	case modTLAGate:
		fmt.Fprintf(&b, "await __gate(%d);\n", i)
	case modSyncThrow:
		fmt.Fprintf(&b, "throw new Error(\"sync:%d\");\n", i)
	case modTLAGateThrow:
		fmt.Fprintf(&b, "await __gate(%d);\nthrow new Error(\"async:%d\");\n", i, i)
	}

	for ei, e := range n.edges {
		if e.phase == edgeDeferReadAfter {
			fmt.Fprintf(&b, "try { void _d%d.val; __log(\"dreadA:%d->%d\"); } catch (err) { __log(\"derrA:%d->%d:\" + err.name); }\n", ei, i, e.to, i, e.to)
		}
	}

	fmt.Fprintf(&b, "export const val = %d;\n", i)
	fmt.Fprintf(&b, "__log(\"exit:%d\");\n", i)
	return b.String()
}

func modName(i int) string {
	return "m" + strconv.Itoa(i) + ".mjs"
}

func decodeModelGraph(data []byte) modelGraph {
	pos := 0
	nextByte := func() byte {
		if pos >= len(data) {
			return 0
		}
		v := data[pos]
		pos++
		return v
	}
	numMods := 3 + int(nextByte()%3) // 3..5 modules
	nodes := make([]modelNode, numMods)
	for i := range numMods {
		beh := modelModBehavior(int(nextByte()) % int(modBehaviorCount))
		numEdges := int(nextByte() % 3) // 0..2 outgoing edges per module
		var edges []modelEdge
		for range numEdges {
			to := int(nextByte()) % numMods
			phase := modelEdgePhase(int(nextByte()) % int(edgePhaseCount))
			edges = append(edges, modelEdge{
				to:    to,
				phase: phase,
			})
		}
		nodes[i] = modelNode{
			behavior: beh,
			edges:    edges,
		}
	}
	entry := int(nextByte()) % numMods
	gateOrder := make([]int, numMods)
	for i := range numMods {
		gateOrder[i] = i
	}
	for i := numMods - 1; i > 0; i-- {
		j := int(nextByte()) % (i + 1)
		gateOrder[i], gateOrder[j] = gateOrder[j], gateOrder[i]
	}
	return modelGraph{
		nodes:     nodes,
		entry:     entry,
		gateOrder: gateOrder,
	}
}

func randomModelGraph(rng *rand.Rand) modelGraph {
	buf := make([]byte, 48)
	for i := range buf {
		buf[i] = byte(rng.Uint32())
	}
	return decodeModelGraph(buf)
}

func runModelGraph(t testing.TB, g modelGraph) (logs []string, entryOutcome string) {
	t.Helper()
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	mods := make([]*engine.Module, len(g.nodes))
	byName := make(map[string]*engine.Module, len(g.nodes))
	for i := range g.nodes {
		src := g.moduleSource(i)
		m, err := cx.ParseModule(nil, modName(i), src, nil)
		if err != nil {
			t.Fatalf("ParseModule(%s) failed: %v\nsource:\n%s", modName(i), err, src)
		}
		mods[i] = m
		byName[modName(i)] = m
	}

	var tracked []heap.Value
	gates := make(map[int]*engine.PromiseCapability)
	engine.SetModuleLoaderForTest(cx, func(lcx *engine.ExecutionContext, referrer *engine.Module, file string, referrerContext *engine.ExecutionContext, req engine.ModuleRequest) (*engine.Module, error) {
		name := string(req.Specifier)
		m, ok := byName[name]
		if !ok {
			return nil, errors.New("unknown module: " + name)
		}
		return m, nil
	})

	installGlobalFunc := func(name string, fn engine.NativeFunc) {
		cx.Run(func() {
			f := cx.NewFunction(name, fn)
			cx.Set(heap.ValueRawObject(cx.GlobalObject()), heap.NamedKey(cx.Intern(wtf8.String(name))), f)
		})
	}

	installGlobalFunc("__log", func(cx *engine.ExecutionContext, _ heap.Value, args []heap.Value) heap.Value {
		if len(args) > 0 {
			logs = append(logs, string(cx.ToString(args[0])))
		}
		return heap.Undefined
	})
	installGlobalFunc("__track", func(_ *engine.ExecutionContext, _ heap.Value, args []heap.Value) heap.Value {
		if len(args) > 0 && args[0].IsObject() {
			tracked = append(tracked, args[0])
		}
		return heap.Undefined
	})
	installGlobalFunc("__gate", func(cx *engine.ExecutionContext, _ heap.Value, args []heap.Value) heap.Value {
		idx := 0
		if len(args) > 0 && args[0].IsNumber() {
			idx = int(args[0].Number())
		}
		if cap, ok := gates[idx]; ok {
			return cap.Promise()
		}
		cap := cx.NewPromiseCapability(heap.RawObjectValue(cx.Intrinsic(heap.IntrinsicPromise)))
		gates[idx] = cap
		return cap.Promise()
	})
	entryPromise, err := mods[g.entry].Evaluate()
	if err != nil {
		t.Fatalf("entry evaluation: %v", err)
	}
	tracked = append(tracked, entryPromise)

	drain := func() {
		for {
			ran, err := cx.RunJobs()
			if err != nil {
				t.Fatalf("RunJobs failed: %v", err)
			}
			if !ran {
				break
			}
		}
	}

	settle := func() {
		drain()
		for len(gates) > 0 {
			for _, idx := range g.gateOrder {
				if cap, ok := gates[idx]; ok {
					delete(gates, idx)
					cx.Run(func() { cx.ResolveCapability(cap, heap.Undefined) })
					drain()
				}
			}
		}
	}
	settle()

	// Evaluate the remaining modules sequentially, including any graphs
	// previously reachable only through unread deferred namespaces.
	for i, m := range mods {
		p, err := m.Evaluate()
		if err != nil {
			t.Fatalf("Evaluate(%s): %v", modName(i), err)
		}
		tracked = append(tracked, p)
		settle()
	}

	// Invariant 1: No hung pending evaluation promises.
	for i, p := range tracked {
		state, _ := engine.PromiseStateOf(p)
		if state == engine.PromisePending {
			t.Errorf("tracked promise #%d remained pending after all gates settled and jobs drained", i)
		}
	}

	// Invariant 2: Structural invariants on every module.
	for i, m := range mods {
		if diag := engine.CheckModuleEvaluatedInvariants(m); diag != "" {
			t.Errorf("module %s violated invariant: %s", modName(i), diag)
		}
	}

	// Invariant 3: Repeated Evaluate() and dynamic import() on any evaluated module
	// return consistent settlement state and error across the cycle.
	cycleOutcome := map[*engine.Module]string{}
	for i, m := range mods {
		if !engine.IsModuleEvaluated(m) {
			continue
		}
		p1, err := m.Evaluate()
		if err != nil {
			t.Errorf("repeated Evaluate(%s) returned error: %v", modName(i), err)
			continue
		}
		drain()
		out1 := describePromiseOutcome(cx, p1)
		if out1 == "PENDING" {
			t.Errorf("repeated Evaluate(%s) returned pending promise", modName(i))
		}

		// Verify consistency across members of the same SCC.
		if root := engine.ModuleCycleRoot(m); root != nil {
			if prev, ok := cycleOutcome[root]; ok && prev != out1 {
				t.Errorf("inconsistent settlement in SCC of %s: got %s, prev %s", modName(i), out1, prev)
			} else {
				cycleOutcome[root] = out1
			}
		}

		// Verify dynamic import() agrees with Evaluate().
		u, err := engine.ParseUnboundScript(nil, "recheck.js", fmt.Sprintf("import(%q)", modName(i)))
		if err != nil {
			t.Fatalf("ParseUnboundScript failed: %v", err)
		}
		pDyn, _, evalErr := cx.BindScript(u).ScriptEvaluation()
		if evalErr != nil {
			t.Fatalf("dynamic import(%s) script failed: %v", modName(i), evalErr)
		}
		drain()
		outDyn := describePromiseOutcome(cx, pDyn)
		if outDyn == "PENDING" {
			t.Errorf("dynamic import(%s) remained pending", modName(i))
		}
		if out1 != outDyn {
			t.Errorf("module %s Evaluate()=%s disagrees with import()=%s", modName(i), out1, outDyn)
		}
	}

	if t.Failed() {
		var b strings.Builder
		fmt.Fprintf(&b, "entry=%d gateOrder=%v\n", g.entry, g.gateOrder)
		for i := range g.nodes {
			fmt.Fprintf(&b, "--- %s ---\n%s", modName(i), g.moduleSource(i))
		}
		fmt.Fprintf(&b, "logs=%v\n", logs)
		t.Log(b.String())
	}
	return logs, describePromiseOutcome(cx, entryPromise)
}

func describePromiseOutcome(cx *engine.ExecutionContext, p heap.Value) string {
	state, val := engine.PromiseStateOf(p)
	switch state {
	case engine.PromisePending:
		return "PENDING"
	case engine.PromiseFulfilled:
		return "FULFILLED"
	case engine.PromiseRejected:
		var out string
		cx.Run(func() {
			out = "REJECTED:" + snapshotError(cx, val)
		})
		return out
	default:
		return "UNKNOWN"
	}
}

func TestModuleModelDeterministic(t *testing.T) {
	// Curated tricky graphs exercising cycles, TLA, import defer, and PR #97.
	curated := []struct {
		name string
		g    modelGraph
	}{
		{
			name: "SyncAsyncCycleWithDefer",
			g: modelGraph{
				nodes: []modelNode{
					{
						behavior: modSync,
						edges: []modelEdge{
							{to: 1, phase: edgeEager},
							{to: 2, phase: edgeDeferReadAfter},
						},
					},
					{
						behavior: modTLAGate,
						edges: []modelEdge{
							{to: 0, phase: edgeEager},
						},
					},
					{
						behavior: modSync,
						edges: []modelEdge{
							{to: 1, phase: edgeEager},
						},
					},
				},
				entry:     0,
				gateOrder: []int{1, 0, 2},
			},
		},
		{
			name: "TLARejectionInCycleWithDeferredImporter",
			g: modelGraph{
				nodes: []modelNode{
					{
						behavior: modSync,
						edges: []modelEdge{
							{to: 1, phase: edgeDeferReadBefore},
							{to: 2, phase: edgeDynDefer},
						},
					},
					{
						behavior: modTLAGateThrow,
						edges: []modelEdge{
							{to: 2, phase: edgeEager},
						},
					},
					{
						behavior: modSync,
						edges: []modelEdge{
							{to: 1, phase: edgeEager},
						},
					},
				},
				entry:     0,
				gateOrder: []int{1, 2, 0},
			},
		},
	}

	for _, tc := range curated {
		t.Run(tc.name, func(t *testing.T) {
			runModelGraph(t, tc.g)
		})
	}

	// Deterministic pseudo-random sweep of 150 3..5-module graphs.
	rng := rand.New(rand.NewPCG(0x5eed1234, 0x98765432))
	for i := range 150 {
		g := randomModelGraph(rng)
		runModelGraph(t, g)
		if t.Failed() {
			t.Fatalf("failed on generated graph #%d", i)
		}
	}
}

func TestModuleModelRealmAndShadowRealmGC(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	// Build a small 2-module cycle in the primary realm.
	mA, err := cx.ParseModule(nil, "a.mjs", `
		import * as b from "b.mjs";
		void import.meta;
		export const a = 1;
	`, nil)
	if err != nil {
		t.Fatal(err)
	}
	mB, err := cx.ParseModule(nil, "b.mjs", `
		import * as a from "a.mjs";
		await Promise.resolve();
		export const b = 2;
	`, nil)
	if err != nil {
		t.Fatal(err)
	}
	var tempRealm weak.Pointer[engine.ExecutionContext]
	var shadowMods map[string]*engine.Module
	engine.SetModuleLoaderForTest(cx, func(_ *engine.ExecutionContext, _ *engine.Module, _ string, refCx *engine.ExecutionContext, req engine.ModuleRequest) (*engine.Module, error) {
		if refCx == cx || refCx == tempRealm.Value() {
			switch string(req.Specifier) {
			case "a.mjs":
				return mA, nil
			case "b.mjs":
				return mB, nil
			default:
				return nil, errors.New("not found")
			}
		}
		spec := string(req.Specifier)
		if m := shadowMods[spec]; m != nil {
			return m, nil
		}
		var m *engine.Module
		var err error
		switch spec {
		case "a.mjs":
			m, err = refCx.ParseModule(nil, "a.mjs", `
				import * as b from "b.mjs";
				void import.meta;
				export const a = 1;
			`, nil)
		case "b.mjs":
			m, err = refCx.ParseModule(nil, "b.mjs", `
				import * as a from "a.mjs";
				await Promise.resolve();
				export const b = 2;
			`, nil)
		default:
			return nil, errors.New("not found")
		}
		if err != nil {
			return nil, err
		}
		shadowMods[spec] = m
		return m, nil
	})

	// 1. Temporary importer Realm importing and defer-importing modules owned by the primary realm.
	tempRealmPtr := func() weak.Pointer[engine.ExecutionContext] {
		r := cx.CreateRealm(builtin.Install)
		tempRealm = weak.Make(r)
		for _, src := range []string{`import.defer("a.mjs")`, `import("a.mjs")`, `import("b.mjs")`} {
			u, err := engine.ParseUnboundScript(nil, "imp.js", src)
			if err != nil {
				t.Fatal(err)
			}
			p, _, err := r.BindScript(u).ScriptEvaluation()
			if err != nil {
				t.Fatal(err)
			}
			for {
				ran, err := cx.RunJobs()
				if err != nil {
					t.Fatal(err)
				}
				if !ran {
					break
				}
			}
			state, _ := engine.PromiseStateOf(p)
			if state != engine.PromiseFulfilled {
				t.Fatalf("%s did not fulfill: state=%v", src, state)
			}
		}
		return weak.Make(r)
	}()

	// 2. Temporary ShadowRealm importing a cyclic module graph in its own realm.
	shadowPtr := func() weak.Pointer[heap.Object] {
		shadowMods = map[string]*engine.Module{}
		defer func() { shadowMods = nil }()
		u, err := engine.ParseUnboundScript(nil, "sr.js", `
			(function() {
				const sr = new ShadowRealm();
				const p = sr.importValue("a.mjs", "a");
				return [sr, p];
			})();
		`)
		if err != nil {
			t.Fatal(err)
		}
		res, _, err := cx.BindScript(u).ScriptEvaluation()
		if err != nil {
			t.Fatal(err)
		}
		for {
			ran, err := cx.RunJobs()
			if err != nil {
				t.Fatal(err)
			}
			if !ran {
				break
			}
		}
		var srObj *heap.Object
		var pVal heap.Value
		cx.Run(func() {
			srObj = heap.ValueRawObject(cx.Get(heap.ValueRawObject(res), heap.IndexKey(0)))
			pVal = cx.Get(heap.ValueRawObject(res), heap.IndexKey(1))
		})
		state, v := engine.PromiseStateOf(pVal)
		if state != engine.PromiseFulfilled || !v.IsNumber() || v.Number() != 1 {
			t.Fatalf("ShadowRealm.importValue: state=%v val=%v", state, v)
		}
		return weak.Make(srObj)
	}()

	for range 3 {
		runtime.GC()
	}
	if tempRealmPtr.Value() != nil {
		t.Error("temporary importer realm was retained by cached module objects or capabilities")
	}
	if shadowPtr.Value() != nil {
		t.Error("temporary ShadowRealm was retained by cached module objects or capabilities")
	}
	runtime.KeepAlive(mA)
	runtime.KeepAlive(mB)
	runtime.KeepAlive(cx)
}

func FuzzModuleModel(f *testing.F) {
	f.Add([]byte{0, 0, 1, 1, 0, 2, 1, 0, 1, 0, 0, 0})
	f.Add([]byte{1, 5, 1, 1, 2, 0, 2, 0, 1, 0, 0, 0, 0, 0, 1, 1, 0, 0})
	f.Add([]byte{2, 2, 0, 2, 1, 2, 2, 3, 4, 1, 1, 0, 0, 0, 1, 2, 5, 0})
	f.Add([]byte("1A02002010000200000020000100001"))
	f.Add([]byte("22028090C000020000A01"))
	f.Add([]byte("200290800020110Y000020010Y01"))
	f.Add([]byte("200290100022000Y8101001800020101"))
	f.Fuzz(func(t *testing.T, data []byte) {
		g := decodeModelGraph(data)
		runModelGraph(t, g)
	})
}

type failedSCCFixture struct {
	t     *testing.T
	cx    *engine.ExecutionContext
	mods  map[string]*engine.Module
	gates map[string]*engine.PromiseCapability
	logs  []string
}

func newFailedSCCFixture(t *testing.T, sources map[string]string) *failedSCCFixture {
	t.Helper()
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	f := &failedSCCFixture{
		t:     t,
		cx:    cx,
		mods:  make(map[string]*engine.Module, len(sources)),
		gates: make(map[string]*engine.PromiseCapability),
	}
	for name, src := range sources {
		m, err := cx.ParseModule(nil, name, src, nil)
		if err != nil {
			t.Fatalf("ParseModule(%s) failed: %v", name, err)
		}
		f.mods[name] = m
	}
	engine.SetModuleLoaderForTest(cx, func(_ *engine.ExecutionContext, _ *engine.Module, _ string, _ *engine.ExecutionContext, req engine.ModuleRequest) (*engine.Module, error) {
		name := strings.TrimPrefix(string(req.Specifier), "./")
		if m, ok := f.mods[name]; ok {
			return m, nil
		}
		return nil, errors.New("unknown module: " + string(req.Specifier))
	})
	install := func(name string, fn engine.NativeFunc) {
		cx.Run(func() {
			fnVal := cx.NewFunction(name, fn)
			cx.Set(heap.ValueRawObject(cx.GlobalObject()), heap.NamedKey(cx.Intern(wtf8.String(name))), fnVal)
		})
	}
	install("__log", func(cx *engine.ExecutionContext, _ heap.Value, args []heap.Value) heap.Value {
		if len(args) > 0 {
			f.logs = append(f.logs, string(cx.ToString(args[0])))
		}
		return heap.Undefined
	})
	install("__gate", func(cx *engine.ExecutionContext, _ heap.Value, args []heap.Value) heap.Value {
		key := string(cx.ToString(args[0]))
		if cap, ok := f.gates[key]; ok {
			return cap.Promise()
		}
		cap := cx.NewPromiseCapability(heap.RawObjectValue(cx.Intrinsic(heap.IntrinsicPromise)))
		f.gates[key] = cap
		return cap.Promise()
	})
	return f
}

func (f *failedSCCFixture) drain() {
	f.t.Helper()
	for {
		ran, err := f.cx.RunJobs()
		if err != nil {
			f.t.Fatalf("RunJobs failed: %v", err)
		}
		if !ran {
			return
		}
	}
}

func (f *failedSCCFixture) resolveGate(name string) {
	f.t.Helper()
	cap, ok := f.gates[name]
	if !ok {
		f.t.Fatalf("gate %q was not created", name)
	}
	delete(f.gates, name)
	f.cx.Run(func() {
		f.cx.ResolveCapability(cap, heap.Undefined)
	})
	f.drain()
}

func (f *failedSCCFixture) evalScript(src string) heap.Value {
	f.t.Helper()
	u, err := engine.ParseUnboundScript(nil, "test.js", src)
	if err != nil {
		f.t.Fatalf("ParseUnboundScript failed: %v", err)
	}
	v, _, err := f.cx.BindScript(u).ScriptEvaluation()
	if err != nil {
		f.t.Fatalf("ScriptEvaluation(%s) failed: %v", src, err)
	}
	f.drain()
	return v
}

func (f *failedSCCFixture) evalModule(name, src string) heap.Value {
	f.t.Helper()
	m, err := f.cx.ParseModule(nil, name, src, nil)
	if err != nil {
		f.t.Fatalf("ParseModule(%s) failed: %v", name, err)
	}
	f.mods[name] = m
	p, err := m.Evaluate()
	if err != nil {
		f.t.Fatalf("Evaluate(%s) failed: %v", name, err)
	}
	f.drain()
	return p
}

func (f *failedSCCFixture) checkAllEvaluated(names ...string) {
	f.t.Helper()
	for _, name := range names {
		m := f.mods[name]
		if !engine.IsModuleEvaluated(m) {
			f.t.Errorf("module %s is not evaluated", name)
		}
		if diag := engine.CheckModuleEvaluatedInvariants(m); diag != "" {
			f.t.Errorf("module %s violated invariant: %s", name, diag)
		}
	}
}

func sameObject(a, b heap.Value) bool {
	return a.IsObject() && b.IsObject() && heap.ValueRawObject(a) == heap.ValueRawObject(b)
}

func TestModuleFailedSCCRetiresUnstartedMember(t *testing.T) {
	f := newFailedSCCFixture(t, map[string]string{
		"m0.mjs": `import "./m1.mjs"; import "./m2.mjs"; await Promise.resolve(); __log("m0");`,
		"m1.mjs": `await __gate("m1"); throw globalThis.__err1;`,
		"m2.mjs": `import "./m3.mjs"; __log("m2"); export const val = 2;`,
		"m3.mjs": `import "./m0.mjs"; await __gate("m3"); __log("m3");`,
	})
	err1 := f.evalScript(`globalThis.__err1 = new Error("async:1"); globalThis.__err1;`)

	p0, err := f.mods["m0.mjs"].Evaluate()
	if err != nil {
		t.Fatalf("Evaluate(m0) failed: %v", err)
	}
	f.drain()

	f.resolveGate("m1")
	f.resolveGate("m3")

	if state, reason := engine.PromiseStateOf(p0); state != engine.PromiseRejected || !sameObject(reason, err1) {
		t.Errorf("m0 promise = (%v, %v), want rejected with err1", state, reason)
	}
	for _, entry := range f.logs {
		if entry == "m2" {
			t.Error("unstarted module m2 executed after its SCC failed")
		}
	}
	f.checkAllEvaluated("m0.mjs", "m1.mjs", "m2.mjs", "m3.mjs")

	p2, err := f.mods["m2.mjs"].Evaluate()
	if err != nil {
		t.Fatalf("repeated Evaluate(m2) failed: %v", err)
	}
	f.drain()
	if state, reason := engine.PromiseStateOf(p2); state != engine.PromiseRejected || !sameObject(reason, err1) {
		t.Errorf("m2.Evaluate() = (%v, %v), want rejected with err1", state, reason)
	}

	pDyn := f.evalScript(`import("./m2.mjs")`)
	if state, reason := engine.PromiseStateOf(pDyn); state != engine.PromiseRejected || !sameObject(reason, err1) {
		t.Errorf("import(m2) = (%v, %v), want rejected with err1", state, reason)
	}

	pDefer := f.evalScript(`import.defer("./m2.mjs")`)
	state, ns := engine.PromiseStateOf(pDefer)
	if state != engine.PromiseFulfilled {
		t.Errorf("import.defer(m2) state = %v, want fulfilled", state)
	} else {
		f.cx.Run(func() {
			f.cx.Set(heap.ValueRawObject(f.cx.GlobalObject()), heap.NamedKey(f.cx.Intern("__ns")), ns)
		})
		caught := f.evalScript(`(() => { try { void globalThis.__ns.val; return null; } catch (e) { return e; } })()`)
		if !sameObject(caught, err1) {
			t.Errorf("reading deferred m2.val threw %v, want err1", caught)
		}
	}
}

func TestModuleFailedSCCRetiresMultiHopUnstartedChain(t *testing.T) {
	f := newFailedSCCFixture(t, map[string]string{
		"m0.mjs":  `import "./m1.mjs"; import "./m2a.mjs"; await Promise.resolve(); __log("m0");`,
		"m1.mjs":  `await __gate("m1"); throw globalThis.__err1;`,
		"m2a.mjs": `import "./m2b.mjs"; __log("m2a"); export const val = 21;`,
		"m2b.mjs": `import "./m3.mjs"; await Promise.resolve(); __log("m2b"); export const val = 22;`,
		"m3.mjs":  `import "./m0.mjs"; await __gate("m3"); __log("m3");`,
	})
	err1 := f.evalScript(`globalThis.__err1 = new Error("async:1"); globalThis.__err1;`)

	p0, err := f.mods["m0.mjs"].Evaluate()
	if err != nil {
		t.Fatalf("Evaluate(m0) failed: %v", err)
	}
	f.drain()

	f.resolveGate("m1")
	f.resolveGate("m3")

	if state, reason := engine.PromiseStateOf(p0); state != engine.PromiseRejected || !sameObject(reason, err1) {
		t.Errorf("m0 promise = (%v, %v), want rejected with err1", state, reason)
	}
	for _, entry := range f.logs {
		if entry == "m2a" || entry == "m2b" {
			t.Errorf("unstarted module %s executed after its SCC failed", entry)
		}
	}
	f.checkAllEvaluated("m0.mjs", "m1.mjs", "m2a.mjs", "m2b.mjs", "m3.mjs")
}

func TestModuleFailedSCCMultiAsyncDepsDefer(t *testing.T) {
	t.Run("SecondDepRejects", func(t *testing.T) {
		f := newFailedSCCFixture(t, map[string]string{
			"m0.mjs":  `import "./m1.mjs"; import "./m2.mjs"; await Promise.resolve();`,
			"m1.mjs":  `await __gate("m1"); throw globalThis.__err1;`,
			"m2.mjs":  `import "./m3a.mjs"; import "./m3b.mjs"; await Promise.resolve(); __log("m2"); export const val = 2;`,
			"m3a.mjs": `import "./m0.mjs"; await __gate("m3a");`,
			"m3b.mjs": `import "./m0.mjs"; await __gate("m3b"); throw globalThis.__err3b;`,
		})
		err1 := f.evalScript(`globalThis.__err1 = new Error("err1"); globalThis.__err1;`)
		err3b := f.evalScript(`globalThis.__err3b = new Error("err3b"); globalThis.__err3b;`)

		p0, err := f.mods["m0.mjs"].Evaluate()
		if err != nil {
			t.Fatalf("Evaluate(m0) failed: %v", err)
		}
		f.drain()

		f.resolveGate("m1")
		f.resolveGate("m3a")
		f.resolveGate("m3b")

		if state, reason := engine.PromiseStateOf(p0); state != engine.PromiseRejected || !sameObject(reason, err1) {
			t.Errorf("m0 promise = (%v, %v), want rejected with err1", state, reason)
		}
		for _, entry := range f.logs {
			if entry == "m2" {
				t.Error("unstarted module m2 executed after its SCC failed")
			}
		}
		f.checkAllEvaluated("m0.mjs", "m1.mjs", "m2.mjs", "m3a.mjs", "m3b.mjs")

		// Static import defer observes m2's own evaluation error (err3b) per PR #97.
		pStaticDefer := f.evalModule("staticdefer.mjs", `import defer * as ns from "./m2.mjs"; export { ns };`)
		if state, reason := engine.PromiseStateOf(pStaticDefer); state != engine.PromiseRejected || !sameObject(reason, err3b) {
			t.Errorf("static import defer m2 = (%v, %v), want rejected with err3b", state, reason)
		}

		// Dynamic import.defer evaluates m2 (because m2.HasTLA && m2.hasError),
		// which redirects to m2's cycle root m0 and rejects with err1.
		pDynDefer := f.evalScript(`import.defer("./m2.mjs")`)
		if state, reason := engine.PromiseStateOf(pDynDefer); state != engine.PromiseRejected || !sameObject(reason, err1) {
			t.Errorf("import.defer(m2) = (%v, %v), want rejected with err1", state, reason)
		}
	})

	t.Run("BothDepsFulfill", func(t *testing.T) {
		f := newFailedSCCFixture(t, map[string]string{
			"m0.mjs":  `import "./m1.mjs"; import "./m2.mjs"; await Promise.resolve();`,
			"m1.mjs":  `await __gate("m1"); throw globalThis.__err1;`,
			"m2.mjs":  `import "./m3a.mjs"; import "./m3b.mjs"; await Promise.resolve(); __log("m2"); export const val = 2;`,
			"m3a.mjs": `import "./m0.mjs"; await __gate("m3a");`,
			"m3b.mjs": `import "./m0.mjs"; await __gate("m3b");`,
		})
		err1 := f.evalScript(`globalThis.__err1 = new Error("err1"); globalThis.__err1;`)

		p0, err := f.mods["m0.mjs"].Evaluate()
		if err != nil {
			t.Fatalf("Evaluate(m0) failed: %v", err)
		}
		f.drain()

		f.resolveGate("m1")
		f.resolveGate("m3a")
		f.resolveGate("m3b")

		if state, reason := engine.PromiseStateOf(p0); state != engine.PromiseRejected || !sameObject(reason, err1) {
			t.Errorf("m0 promise = (%v, %v), want rejected with err1", state, reason)
		}
		for _, entry := range f.logs {
			if entry == "m2" {
				t.Error("unstarted module m2 executed after its SCC failed")
			}
		}
		f.checkAllEvaluated("m0.mjs", "m1.mjs", "m2.mjs", "m3a.mjs", "m3b.mjs")

		pStaticDefer := f.evalModule("staticdefer.mjs", `import defer * as ns from "./m2.mjs"; globalThis.__staticNS = ns;`)
		if state, _ := engine.PromiseStateOf(pStaticDefer); state != engine.PromiseFulfilled {
			t.Errorf("static import defer m2 state = %v, want fulfilled", state)
		} else {
			caught := f.evalScript(`(() => { try { void globalThis.__staticNS.val; return null; } catch (e) { return e; } })()`)
			if !sameObject(caught, err1) {
				t.Errorf("reading static deferred m2.val threw %v, want err1", caught)
			}
		}

		pDynDefer := f.evalScript(`import.defer("./m2.mjs")`)
		state, ns := engine.PromiseStateOf(pDynDefer)
		if state != engine.PromiseFulfilled {
			t.Errorf("import.defer(m2) state = %v, want fulfilled", state)
		} else {
			f.cx.Run(func() {
				f.cx.Set(heap.ValueRawObject(f.cx.GlobalObject()), heap.NamedKey(f.cx.Intern("__dynNS")), ns)
			})
			caught := f.evalScript(`(() => { try { void globalThis.__dynNS.val; return null; } catch (e) { return e; } })()`)
			if !sameObject(caught, err1) {
				t.Errorf("reading dynamic deferred m2.val threw %v, want err1", caught)
			}
		}
	})
}

// TestModuleModelDiffNode optionally compares standard ES module + TLA (+ import defer when
// supported by the detected Node.js version) execution logs and settlement outcomes against Node.js.
func TestModuleModelDiffNode(t *testing.T) {
	envDiff := strings.TrimSpace(os.Getenv("EKUMA_NODE_DIFF"))
	envNode := strings.TrimSpace(os.Getenv("EKUMA_NODE"))
	if (envDiff == "" || envDiff == "0") && envNode == "" {
		t.Skip("set EKUMA_NODE_DIFF=1 or EKUMA_NODE=/path/to/node to run differential module tests against Node.js")
	}
	nodePath := envNode
	if nodePath == "" {
		var err error
		nodePath, err = exec.LookPath("node")
		if err != nil {
			t.Fatalf("EKUMA_NODE_DIFF is set, but node was not found in PATH (set EKUMA_NODE to override): %v", err)
		}
	}

	// Probe whether Node supports import defer.
	probeDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(probeDir, "dep.mjs"), []byte("export const x = 1;\n"), 0o600)
	_ = os.WriteFile(filepath.Join(probeDir, "main.mjs"), []byte("import defer * as d from './dep.mjs'; void d.x;\n"), 0o600)
	deferSupported := exec.CommandContext(t.Context(), nodePath, filepath.Join(probeDir, "main.mjs")).Run() == nil

	type diffCase struct {
		name      string
		usesDefer bool
		files     map[string]string
		entry     string
	}
	cases := []diffCase{
		{
			name: "SyncCycleOrder",
			files: map[string]string{
				"a.mjs": `import "./b.mjs"; globalThis.__log.push("a"); export const a = 1;`,
				"b.mjs": `import "./c.mjs"; globalThis.__log.push("b"); export const b = 2;`,
				"c.mjs": `import "./a.mjs"; globalThis.__log.push("c"); export const c = 3;`,
			},
			entry: "a.mjs",
		},
		{
			name: "TLACycleOrder",
			files: map[string]string{
				"a.mjs": `import "./b.mjs"; globalThis.__log.push("a1"); await Promise.resolve(); globalThis.__log.push("a2");`,
				"b.mjs": `import "./c.mjs"; globalThis.__log.push("b");`,
				"c.mjs": `import "./a.mjs"; globalThis.__log.push("c1"); await Promise.resolve(); globalThis.__log.push("c2");`,
			},
			entry: "a.mjs",
		},
		{
			name: "TLAThrowInCycle",
			files: map[string]string{
				"a.mjs": `import "./b.mjs"; globalThis.__log.push("a");`,
				"b.mjs": `import "./a.mjs"; globalThis.__log.push("b1"); await Promise.resolve(); throw new Error("boom");`,
			},
			entry: "a.mjs",
		},
		{
			name:      "DeferWithTransitiveTLA",
			usesDefer: true,
			files: map[string]string{
				"a.mjs": `import defer * as b from "./b.mjs"; globalThis.__log.push("a1"); void b.val; globalThis.__log.push("a2");`,
				"b.mjs": `import "./c.mjs"; globalThis.__log.push("b"); export const val = 1;`,
				"c.mjs": `globalThis.__log.push("c1"); await Promise.resolve(); globalThis.__log.push("c2");`,
			},
			entry: "a.mjs",
		},
	}

	type runResult struct {
		OK   bool     `json:"ok"`
		Logs []string `json:"logs"`
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.usesDefer && !deferSupported {
				t.Skip("detected Node.js version does not support import defer")
			}

			// Run in Node.js.
			dir := t.TempDir()
			for name, src := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			runner := fmt.Sprintf(`
globalThis.__log = [];
let ok = true;
try {
	await import(%q);
} catch (e) {
	ok = false;
}
process.stdout.write(JSON.stringify({ok, logs: globalThis.__log}));
`, "./"+tc.entry)
			runnerPath := filepath.Join(dir, "_runner.mjs")
			if err := os.WriteFile(runnerPath, []byte(runner), 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			cmd := exec.CommandContext(t.Context(), nodePath, runnerPath)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("node failed: %v\nstderr: %s", err, stderr.String())
			}
			var want runResult
			if err := json.Unmarshal(stdout.Bytes(), &want); err != nil {
				t.Fatalf("failed to parse node output %q: %v", stdout.String(), err)
			}

			// Run in Ekuma.
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			uInit, err := engine.ParseUnboundScript(nil, "init.js", `globalThis.__log = [];`)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := cx.BindScript(uInit).ScriptEvaluation(); err != nil {
				t.Fatal(err)
			}
			mods := make(map[string]*engine.Module, len(tc.files))
			for name, src := range tc.files {
				m, err := cx.ParseModule(nil, name, src, nil)
				if err != nil {
					t.Fatalf("ParseModule(%s): %v", name, err)
				}
				mods["./"+name] = m
				mods[name] = m
			}
			engine.SetModuleLoaderForTest(cx, func(_ *engine.ExecutionContext, _ *engine.Module, _ string, _ *engine.ExecutionContext, req engine.ModuleRequest) (*engine.Module, error) {
				if m, ok := mods[string(req.Specifier)]; ok {
					return m, nil
				}
				return nil, errors.New("not found: " + string(req.Specifier))
			})
			p, err := mods[tc.entry].Evaluate()
			if err != nil {
				t.Fatal(err)
			}
			for {
				ran, err := cx.RunJobs()
				if err != nil {
					t.Fatal(err)
				}
				if !ran {
					break
				}
			}
			state, _ := engine.PromiseStateOf(p)
			gotOK := state == engine.PromiseFulfilled

			uRead, err := engine.ParseUnboundScript(nil, "read.js", `JSON.stringify(globalThis.__log)`)
			if err != nil {
				t.Fatal(err)
			}
			logsVal, _, err := cx.BindScript(uRead).ScriptEvaluation()
			if err != nil {
				t.Fatal(err)
			}
			var gotLogs []string
			if err := json.Unmarshal([]byte(logsVal.String()), &gotLogs); err != nil {
				t.Fatal(err)
			}

			if gotOK != want.OK || fmt.Sprint(gotLogs) != fmt.Sprint(want.Logs) {
				t.Errorf("Ekuma vs Node mismatch:\n  Ekuma: ok=%t logs=%v\n  Node:  ok=%t logs=%v",
					gotOK, gotLogs, want.OK, want.Logs)
			}
		})
	}
}

func TestFailedImporterReleasedWhileDependencyPending(t *testing.T) {
	for _, failure := range []string{`throw 1`, `await Promise.reject(1)`} {
		t.Run(failure, func(t *testing.T) {
			f := newFailedSCCFixture(t, map[string]string{
				"pending": `await __gate("pending")`,
				"failure": failure,
			})
			p := f.evalModule("parent", `import "pending"; import "failure"`)
			if state, _ := engine.PromiseStateOf(p); state != engine.PromiseRejected {
				t.Fatalf("parent promise state = %v, want rejected", state)
			}
			parent := weak.Make(f.mods["parent"])
			delete(f.mods, "parent")
			for range 10 {
				runtime.GC()
				if parent.Value() == nil {
					break
				}
			}
			if parent.Value() != nil {
				t.Error("pending dependency retained failed importer")
			}
			runtime.KeepAlive(f)
		})
	}
}

func TestDeferredImportReactionStorage(t *testing.T) {
	f := newFailedSCCFixture(t, map[string]string{
		"failure": `await __gate("fail"); throw 1`,
		"both":    `import "pending"; import "failure"`,
	})
	p := f.evalModule("pending", `await __gate("pending")`)
	f.cx.Run(func() {
		f.cx.Set(heap.ValueRawObject(f.cx.GlobalObject()), heap.NamedKey(f.cx.Intern("pending")), p)
	})
	f.evalScript(`
		function pair() { import.defer("both"); import.defer("both"); }
		pending.then(() => __log("first"));
		for (let i = 0; i < 32; i++) pair();
	`)
	n, _, peak := engine.PromiseReactionStorage(p)
	if n < 65 {
		t.Fatalf("only %d reactions registered before rejection", n)
	}
	f.evalScript(`pending.then(() => __log("second"))`)
	f.resolveGate("fail")
	runtime.GC()
	if peak.Value() != nil {
		t.Error("pending promise retained the peak reaction array")
	}
	for range 32 {
		f.evalScript(`pair()`)
	}
	n, capacity, _ := engine.PromiseReactionStorage(p)
	if n > 7 || capacity > 16 {
		t.Errorf("pending reactions after rejection: len=%d cap=%d, want len<=7 cap<=16", n, capacity)
	}
	f.evalScript(`pending.then(() => __log("third"))`)
	f.resolveGate("pending")
	if got := strings.Join(f.logs, ","); got != "first,second,third" {
		t.Errorf("reaction order = %q, want first,second,third", got)
	}
}

func TestAsyncParentSweep(t *testing.T) {
	cx := newTestContext(t)
	heap.PollerStartPollWatchdog(engine.PollerOf(cx), 0, nil)
	before, after := engine.AsyncParentSweep(cx, poll.Interval, 32, 28)
	polls, _ := heap.PollerStopPollWatchdog(engine.PollerOf(cx))
	if polls != 0 {
		t.Errorf("sweeping 32 weak parents crossed the polling interval %d times", polls)
	}
	if after >= before || after > 8 {
		t.Errorf("sweep threshold after removing 28 of 32 parents = %d, previously %d", after, before)
	}
}

func TestModuleFailedCycleSweepsDeadParents(t *testing.T) {
	f := newFailedSCCFixture(t, map[string]string{
		"pending": `await __gate("pending")`,
	})
	for range 8 {
		for range 8 {
			for name, src := range map[string]string{
				"failure": `await 0; throw 1`,
				"b":       `import "a"; import "pending"; await 0`,
			} {
				m, err := f.cx.ParseModule(nil, name, src, nil)
				if err != nil {
					t.Fatal(err)
				}
				f.mods[name] = m
			}
			p := f.evalModule("a", `import "failure"; import "b"`)
			if state, _ := engine.PromiseStateOf(p); state != engine.PromiseRejected {
				t.Fatalf("cycle promise state = %v, want rejected", state)
			}
			delete(f.mods, "a")
			delete(f.mods, "b")
			delete(f.mods, "failure")
		}
		runtime.GC()
	}
	if n := engine.AsyncParentCount(f.mods["pending"]); n > 16 {
		t.Errorf("pending module retained %d parents, want at most 16", n)
	}
	f.resolveGate("pending")
}

func TestRejectedModuleReleasesTemporaryRealm(t *testing.T) {
	for _, kind := range []string{"cycle", "import.defer"} {
		t.Run(kind, func(t *testing.T) {
			f := newFailedSCCFixture(t, map[string]string{
				"pending": `await __gate("pending")`,
			})
			var realm weak.Pointer[engine.ExecutionContext]
			var root, member weak.Pointer[engine.Module]
			var reason weak.Pointer[heap.Object]
			func() {
				r := f.cx.CreateRealm(builtin.Install)
				realm = weak.Make(r)
				add := func(name, src string) *engine.Module {
					m, err := r.ParseModule(nil, name, src, nil)
					if err != nil {
						t.Fatal(err)
					}
					f.mods[name] = m
					return m
				}
				add("failure", `await 0; throw new ArrayBuffer(65536)`)
				var p heap.Value
				if kind == "cycle" {
					a := add("a", `import "failure"; import "b"`)
					b := add("b", `import "a"; import "pending"; await 0`)
					root, member = weak.Make(a), weak.Make(b)
					var err error
					p, err = a.Evaluate()
					if err != nil {
						t.Fatal(err)
					}
					if engine.ModuleCycleRoot(b) != a {
						t.Fatal("expected a to be the cycle root of b")
					}
				} else {
					add("a", `import "failure"; import "pending"`)
					p = evalHelperTestScript(t, r, "import.js", `import.defer("a")`)
				}
				f.drain()
				state, v := engine.PromiseStateOf(p)
				if state != engine.PromiseRejected || !v.IsObject() || f.gates["pending"] == nil {
					t.Fatalf("expected rejection with a sibling pending, got %v, %v", state, v)
				}
				reason = weak.Make(v.Object())
				delete(f.mods, "a")
				delete(f.mods, "b")
				delete(f.mods, "failure")
			}()
			for range 3 {
				runtime.GC()
			}
			if root.Value() != nil || member.Value() != nil {
				t.Error("pending dependency retained failed cycle")
			}
			if reason.Value() != nil {
				t.Error("pending dependency retained rejection reason")
			}
			if realm.Value() != nil {
				t.Error("pending dependency retained temporary realm")
			}
			f.resolveGate("pending")
			f.checkAllEvaluated("pending")
		})
	}
}
