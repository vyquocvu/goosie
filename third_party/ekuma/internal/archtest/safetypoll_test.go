// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package archtest_test

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
)

// nilPollAllowlist lists non-test terminal callers that intentionally pass nil to a poll func()
// parameter on provably bounded inputs, context-free public Go APIs, or test/conformance harnesses.
// Generic "unpolled convenience wrapper" entries are forbidden.
// nilPollAllowlist is loaded from testdata/nilpoll.tsv.

// packageLocalPollStepNames lists package-local polling helpers recognized by static
// polling checks. Every listed symbol must exist in the checked program.
var packageLocalPollStepNames = map[string]bool{
	"poll.Ranges":             true,
	"wtf8.Chunks":             true,
	"parser.parser.step":      true,
	"parser.parser.enter":     true,
	"compiler.compiler.step":  true,
	"intl/number.callPoll":    true,
	"numconv.callPoll":        true,
	"regexp.compiler.step":    true,
	"regexp.parser.step":      true,
	"regexp.Matcher.poll":     true,
	"datetime.scanner.step":   true,
	"ekuma.valueOfState.step": true,
}

// TestNoNilPoll checks that non-test code does not pass literal nil or poll.Func(nil) to a
// poll.Poller parameter unless explicitly allowlisted, preventing uninterruptible loops on large inputs.
func TestNoNilPoll(t *testing.T) {
	t.Parallel()
	nilPollAllowlist := loadAllowlistTSV(t, "nilpoll.tsv")
	for name, reason := range nilPollAllowlist {
		lower := strings.ToLower(reason)
		if strings.Contains(lower, "wrapper") || strings.Contains(lower, "convenience") {
			t.Errorf("nilPollAllowlist[%q] uses forbidden wrapper justification %q", name, reason)
		}
	}
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		var pollerObj, pollFuncObj types.Object
		for _, p := range prog.pkgs {
			if p.path == modulePath+"/internal/poll" {
				pollerObj = p.pkg.Scope().Lookup("Poller")
				pollFuncObj = p.pkg.Scope().Lookup("Func")
				break
			}
		}
		if pollerObj == nil || pollFuncObj == nil {
			t.Fatal("poll.Poller or poll.Func not found")
		}
		isNilPollerExpr := func(p *checkedPackage, expr ast.Expr) bool {
			expr = ast.Unparen(expr)
			if p.info.Types[expr].IsNil() {
				return true
			}
			// Detect poll.Func(nil) typed-nil conversion.
			conv, ok := expr.(*ast.CallExpr)
			if !ok || len(conv.Args) != 1 || !p.info.Types[conv.Fun].IsType() {
				return false
			}
			named, ok := types.Unalias(p.info.TypeOf(conv.Fun)).(*types.Named)
			if !ok || named.Obj() != pollFuncObj {
				return false
			}
			return p.info.Types[ast.Unparen(conv.Args[0])].IsNil()
		}
		usedAllow := map[string]bool{}
		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			for _, file := range p.files {
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					owner := shortOwner(&p, fn)
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						call, ok := n.(*ast.CallExpr)
						if !ok {
							return true
						}
						sig, ok := p.info.TypeOf(call.Fun).Underlying().(*types.Signature)
						if !ok || p.info.Types[call.Fun].IsType() {
							return true
						}
						for i := range min(sig.Params().Len(), len(call.Args)) {
							param := sig.Params().At(i)
							named, ok := types.Unalias(param.Type()).(*types.Named)
							if !ok || named.Obj() != pollerObj {
								continue
							}
							if isNilPollerExpr(&p, call.Args[i]) {
								if nilPollAllowlist[owner] != "" {
									usedAllow[owner] = true
								} else {
									t.Errorf("%v: %s passes nil to poll.Poller parameter", p.fset.Position(call.Args[i].Pos()), owner)
								}
							}
						}
						return true
					})
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(nilPollAllowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no nilPollAllowlist entry", name)
			}
		}
	})
}

// unpolledChainWalkAllowlist lists non-test functions whose loops access BoundFunc.Target,
// ProxyState.Target, Shape.Proto, or ExecutionContext.ProtoOf without directly invoking a
// polling method inside the loop body.
var unpolledChainWalkAllowlist = map[string]string{
	"runtime/engine.diagnosticFunctionName":              "bounded to limit = 1000 bytes of prefix",
	"runtime/engine.defaultHasInstanceCall.enterThrough": "replays already-polled bound targets and is bounded by maxNatives",
	"runtime/engine.agent.execFast":                      "bytecode fast path yields to exec on backedge interrupts and bounds inline OpInstanceof walk to poll.Interval",
	"runtime/internal/heap.DiagnosticDataProperty":       "diagnostic lookup cannot panic with InterruptSignal; bounded to maxDiagnosticProtoDepth",
}

// TestChainWalkPolling checks that loops traversing BoundFunc.Target, ProxyState.Target,
// Shape.Proto, or ExecutionContext.ProtoOf invoke a cancellation polling method unless
// explicitly allowlisted with a documented bound.
func TestChainWalkPolling(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		chainTargets := map[types.Object]string{
			prog.field(t, "Shape", "proto"): "Shape.proto",
		}
		for _, name := range []string{
			"BoundFunc.Target",
			"ProxyState.Target",
			"Shape.Proto",
			"ExecutionContext.ProtoOf",
		} {
			for _, obj := range prog.function(t, name) {
				chainTargets[used(obj)] = name
			}
		}

		pollFuncs := map[types.Object]bool{}
		for _, name := range []string{
			"agent.Poll",
			"Poller.Poll",
			"agent.PollAt",
			"agent.PollStep",
			"PollerPollAtIndex",
			"ExecutionContext.proxyEnter",
		} {
			for _, obj := range prog.function(t, name) {
				pollFuncs[used(obj)] = true
			}
		}
		for _, fn := range pollPacerMethods(t, prog) {
			pollFuncs[used(fn)] = true
		}

		usedAllow := map[string]bool{}
		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			for _, file := range p.files {
				if p.isValidationFile(file) {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					owner := shortOwner(&p, fn)
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						var header []ast.Node
						var body *ast.BlockStmt
						switch loop := n.(type) {
						case *ast.ForStmt:
							header = []ast.Node{loop.Init, loop.Cond, loop.Post}
							body = loop.Body
						case *ast.RangeStmt:
							header = []ast.Node{loop.X}
							body = loop.Body
						default:
							return true
						}
						var walked string
						checkTarget := func(root ast.Node) {
							if root == nil || walked != "" {
								return
							}
							ast.Inspect(root, func(sub ast.Node) bool {
								if sub != root {
									switch sub.(type) {
									case *ast.ForStmt, *ast.RangeStmt, *ast.FuncLit:
										return false
									}
								}
								if id, ok := sub.(*ast.Ident); ok {
									if what := chainTargets[used(p.info.Uses[id])]; what != "" {
										walked = what
										return false
									}
								}
								return true
							})
						}
						for _, h := range header {
							checkTarget(h)
						}
						checkTarget(body)
						if walked == "" {
							return true
						}

						polled := false
						ast.Inspect(body, func(sub ast.Node) bool {
							if sub != body {
								switch sub.(type) {
								case *ast.ForStmt, *ast.RangeStmt, *ast.FuncLit:
									return false
								}
							}
							call, ok := sub.(*ast.CallExpr)
							if !ok {
								return true
							}
							var id *ast.Ident
							switch fun := ast.Unparen(call.Fun).(type) {
							case *ast.Ident:
								id = fun
							case *ast.SelectorExpr:
								id = fun.Sel
							}
							if id != nil && pollFuncs[used(p.info.Uses[id])] {
								polled = true
								return false
							}
							return true
						})
						if !polled {
							if unpolledChainWalkAllowlist[owner] != "" {
								usedAllow[owner] = true
							} else {
								t.Errorf("%v: %s loop accesses %s without polling", p.fset.Position(n.Pos()), owner, walked)
							}
						}
						return true
					})
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(unpolledChainWalkAllowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no unpolledChainWalkAllowlist entry", name)
			}
		}
	})
}

// recursivePollAllowlist lists non-test functions participating in recursive call cycles whose
// recursion depth is provably bounded without calling a cancellation poller.
var recursivePollAllowlist = map[string]string{
	"ekuma.VM.valueOfUnpolledRec":                    "context-free ValueOf bounded by maxValueDepth and maxValueElements",
	"ekuma.VM.objectOfUnpolled":                      "context-free ValueOf bounded by maxValueDepth and maxValueElements",
	"numconv.NumberToRadixString":                    "recurses at most once for negative numbers (depth <= 2)",
	"bytecode.disassemble":                           "debug bytecode disassembler",
	"bytecode.validate":                              "internal bytecode validator bounded by function nesting depth",
	"runtime/internal/heap.FuncProto.ClearShortcuts": "bounded by compiled function nesting depth",
	"runtime/internal/heap.newLargeClosureObject":    "recurses at most once when ncopied > 8 (depth <= 2)",
	"runtime/engine.ExecutionContext.invokeNative":   "bounded by maxNatives call stack limit",
	"unorm.appendDecomposed":                         "bounded by Unicode canonical/compatibility decomposition depth (<= 4)",
	"intl/collate.tailoringOf":                       "bounded by CLDR locale parent inheritance chain depth (<= 5)",
	"intl/date.Formatter.name":                       "recurses at most once falling back from standalone to format (depth <= 2)",
}

// TestRecursiveFunctionPolling builds the static direct call graph across all non-test functions
// in the module, finds all recursive strongly connected components (Tarjan's SCC), and verifies
// that each recursive SCC either polls for cancellation or is allowlisted with a documented bound.
func TestRecursiveFunctionPolling(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {

		pollFuncs := map[types.Object]bool{}
		for _, name := range []string{
			"agent.Poll",
			"Poller.Poll",
			"agent.PollAt",
			"agent.PollStep",
			"PollerPollAtIndex",
			"ExecutionContext.proxyEnter",
		} {
			for _, obj := range prog.function(t, name) {
				pollFuncs[used(obj)] = true
			}
		}
		for _, fn := range pollPacerMethods(t, prog) {
			pollFuncs[used(fn)] = true
		}
		// Also recognize interface poll.Poller.Poll calls as polling.
		for _, p := range prog.pkgs {
			if p.path == modulePath+"/internal/poll" {
				if tn, ok := p.pkg.Scope().Lookup("Poller").(*types.TypeName); ok {
					if iface, ok := tn.Type().Underlying().(*types.Interface); ok {
						for m := range iface.Methods() {
							if m.Name() == "Poll" {
								pollFuncs[used(m)] = true
							}
						}
					}
				}
				break
			}
		}
		seenPollNames := map[string]bool{}

		type funcNode struct {
			obj   *types.Func
			owner string
			pos   string
			polls bool
			calls []*types.Func
		}
		nodes := map[*types.Func]*funcNode{}
		var order []*types.Func

		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			for _, file := range p.files {
				if p.isValidationFile(file) {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					fobj, ok := p.info.Defs[fn.Name].(*types.Func)
					if !ok {
						continue
					}
					owner := shortOwner(&p, fn)
					if packageLocalPollStepNames[owner] {
						pollFuncs[fobj] = true
						seenPollNames[owner] = true
					}
					nodes[fobj] = &funcNode{
						obj:   fobj,
						owner: owner,
						pos:   p.fset.Position(fn.Pos()).String(),
					}
					order = append(order, fobj)
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(packageLocalPollStepNames)) {
			if !seenPollNames[name] {
				t.Errorf("packageLocalPollStepNames[%q] does not match any symbol", name)
			}
		}

		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			for _, file := range p.files {
				if p.isValidationFile(file) {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					fobj, ok := p.info.Defs[fn.Name].(*types.Func)
					if !ok {
						continue
					}
					nd := nodes[fobj]
					seenCall := map[*types.Func]bool{}
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						call, ok := n.(*ast.CallExpr)
						if !ok {
							return true
						}
						var id *ast.Ident
						switch fun := ast.Unparen(call.Fun).(type) {
						case *ast.Ident:
							id = fun
						case *ast.SelectorExpr:
							id = fun.Sel
						case *ast.IndexExpr:
							if sel, ok := ast.Unparen(fun.X).(*ast.SelectorExpr); ok {
								id = sel.Sel
							} else if ident, ok := ast.Unparen(fun.X).(*ast.Ident); ok {
								id = ident
							}
						case *ast.IndexListExpr:
							if sel, ok := ast.Unparen(fun.X).(*ast.SelectorExpr); ok {
								id = sel.Sel
							} else if ident, ok := ast.Unparen(fun.X).(*ast.Ident); ok {
								id = ident
							}
						}
						if id == nil {
							return true
						}
						obj := used(p.info.Uses[id])
						if pollFuncs[obj] {
							nd.polls = true
						}
						// Calling a func() parameter or field named poll counts as polling.
						if v, ok := obj.(*types.Var); ok && v.Name() == "poll" {
							if sig, ok := v.Type().Underlying().(*types.Signature); ok && sig.Params().Len() == 0 && sig.Results().Len() == 0 {
								nd.polls = true
							}
						}
						if callee, ok := obj.(*types.Func); ok && nodes[callee] != nil {
							if !seenCall[callee] {
								seenCall[callee] = true
								nd.calls = append(nd.calls, callee)
							}
						}
						return true
					})
				}
			}
		}

		// Tarjan's strongly connected components algorithm.
		var (
			index   = 1
			indices = map[*types.Func]int{}
			lowlink = map[*types.Func]int{}
			onStack = map[*types.Func]bool{}
			stack   []*types.Func
			sccs    [][]*types.Func
		)
		var strongConnect func(v *types.Func)
		strongConnect = func(v *types.Func) {
			indices[v] = index
			lowlink[v] = index
			index++
			stack = append(stack, v)
			onStack[v] = true
			for _, w := range nodes[v].calls {
				if indices[w] == 0 {
					strongConnect(w)
					if lowlink[w] < lowlink[v] {
						lowlink[v] = lowlink[w]
					}
				} else if onStack[w] {
					if indices[w] < lowlink[v] {
						lowlink[v] = indices[w]
					}
				}
			}
			if lowlink[v] == indices[v] {
				var scc []*types.Func
				for {
					w := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					onStack[w] = false
					scc = append(scc, w)
					if w == v {
						break
					}
				}
				sccs = append(sccs, scc)
			}
		}
		for _, f := range order {
			if indices[f] == 0 {
				strongConnect(f)
			}
		}

		usedAllow := map[string]bool{}
		for _, scc := range sccs {
			isRecursive := len(scc) > 1
			if len(scc) == 1 {
				if slices.Contains(nodes[scc[0]].calls, scc[0]) {
					isRecursive = true
				}
			}
			if !isRecursive {
				continue
			}
			// Check if any function in the SCC polls directly or calls a non-SCC helper that polls?
			// Keep it strict: at least one function in the SCC invokes a polling mechanism directly
			// (or calls a direct 1-hop helper that polls).
			polled := false
			for _, f := range scc {
				if nodes[f].polls {
					polled = true
					break
				}
			}
			if polled {
				continue
			}
			allAllowed := true
			for _, f := range scc {
				owner := nodes[f].owner
				if recursivePollAllowlist[owner] != "" {
					usedAllow[owner] = true
				} else {
					allAllowed = false
				}
			}
			if !allAllowed {
				var names []string
				for _, f := range scc {
					names = append(names, nodes[f].owner)
				}
				slices.Sort(names)
				t.Errorf("%s: unpolled recursive SCC: %s", nodes[scc[0]].pos, strings.Join(names, ", "))
			}
		}
		for _, name := range slices.Sorted(maps.Keys(recursivePollAllowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no recursivePollAllowlist entry", name)
			}
		}
	})
}

// verifiedBoundedRecursion lists non-test functions participating in synchronous recursive call
// cycles (not cut by a recursion-depth guard) whose Go call-stack depth has a verified bound
// (constant <= k, O(log N) halving, or AST/function depth bounded by maxDepth, never maxLinks).
// verifiedBoundedRecursion is loaded from testdata/boundedrecursion.tsv.

// TestRecursiveFunctionDepthBound checks that every synchronous recursive strongly connected
// component across non-test runtime packages either passes through an explicit recursion-depth
// guard or is listed in verifiedBoundedRecursion with a documented Go-stack depth bound.
func TestRecursiveFunctionDepthBound(t *testing.T) {
	t.Parallel()
	verifiedBoundedRecursion := loadAllowlistTSV(t, "boundedrecursion.tsv")
	checkAllPrograms(t, func(t *testing.T, prog *program) {

		// Functions that directly enforce an explicit recursion-depth counter on entry.
		depthGuardBoundary := map[string]bool{
			"runtime/engine.ExecutionContext.runFrame":     true,
			"runtime/engine.ExecutionContext.invokeNative": true,
			"json.reviver.internalize":                     true,
		}
		// Leaf depth-guard helpers whose direct callers enforce the counter before recursing.
		depthGuardHelpers := map[string]bool{
			"parser.parser.enter":                        true,
			"regexp.parser.enter":                        true,
			"runtime/engine.agent.pushFrame":             true,
			"runtime/engine.ExecutionContext.pushNative": true,
			"runtime/engine.ExecutionContext.proxyEnter": true,
			"runtime/engine.generator.resume":            true,
			"json.writer.enter":                          true,
			"ekuma.VM.enterContainer":                    true,
			"ekuma.VM.enterContainerUnpolled":            true,
		}
		// Async job-queuing sinks whose callback arguments run in a later job, not on the current Go stack.
		asyncCallbackSinks := map[string]bool{
			"runtime/engine.ExecutionContext.Await":          true,
			"runtime/engine.ExecutionContext.QueueMicrotask": true,
		}

		type funcNode struct {
			obj     *types.Func
			owner   string
			pos     string
			guarded bool
			calls   []*types.Func
		}
		nodes := map[*types.Func]*funcNode{}
		helperObjs := map[*types.Func]bool{}
		asyncSinkObjs := map[*types.Func]bool{}
		seenBoundary := map[string]bool{}
		seenHelpers := map[string]bool{}
		seenAsyncSinks := map[string]bool{}
		var order []*types.Func

		for _, p := range prog.pkgs {
			if !isRuntimeModulePkg(p.path) {
				continue
			}
			for _, file := range p.files {
				if p.isValidationFile(file) {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					fobj, ok := p.info.Defs[fn.Name].(*types.Func)
					if !ok {
						continue
					}
					owner := shortOwner(&p, fn)
					if depthGuardBoundary[owner] {
						seenBoundary[owner] = true
					}
					if depthGuardHelpers[owner] {
						helperObjs[fobj] = true
						seenHelpers[owner] = true
					}
					if asyncCallbackSinks[owner] {
						asyncSinkObjs[fobj] = true
						seenAsyncSinks[owner] = true
					}
					nodes[fobj] = &funcNode{
						obj:     fobj,
						owner:   owner,
						pos:     p.fset.Position(fn.Pos()).String(),
						guarded: depthGuardBoundary[owner],
					}
					order = append(order, fobj)
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(depthGuardBoundary)) {
			if !seenBoundary[name] {
				t.Errorf("depthGuardBoundary entry %s not found", name)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(depthGuardHelpers)) {
			if !seenHelpers[name] {
				t.Errorf("depthGuardHelpers entry %s not found", name)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(asyncCallbackSinks)) {
			if !seenAsyncSinks[name] {
				t.Errorf("asyncCallbackSinks entry %s not found", name)
			}
		}

		for _, p := range prog.pkgs {
			if !isRuntimeModulePkg(p.path) {
				continue
			}
			for _, file := range p.files {
				if p.isValidationFile(file) {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					fobj, ok := p.info.Defs[fn.Name].(*types.Func)
					if !ok {
						continue
					}
					nd := nodes[fobj]
					seenCall := map[*types.Func]bool{}
					var inspectNode func(root ast.Node)
					inspectNode = func(root ast.Node) {
						ast.Inspect(root, func(n ast.Node) bool {
							call, ok := n.(*ast.CallExpr)
							if !ok {
								return true
							}
							var id *ast.Ident
							switch fun := ast.Unparen(call.Fun).(type) {
							case *ast.Ident:
								id = fun
							case *ast.SelectorExpr:
								id = fun.Sel
							case *ast.IndexExpr:
								if sel, ok := ast.Unparen(fun.X).(*ast.SelectorExpr); ok {
									id = sel.Sel
								} else if ident, ok := ast.Unparen(fun.X).(*ast.Ident); ok {
									id = ident
								}
							case *ast.IndexListExpr:
								if sel, ok := ast.Unparen(fun.X).(*ast.SelectorExpr); ok {
									id = sel.Sel
								} else if ident, ok := ast.Unparen(fun.X).(*ast.Ident); ok {
									id = ident
								}
							}
							if id == nil {
								return true
							}
							callee, ok := used(p.info.Uses[id]).(*types.Func)
							if !ok {
								return true
							}
							if helperObjs[callee] {
								nd.guarded = true
							}
							if nodes[callee] != nil && !seenCall[callee] {
								seenCall[callee] = true
								nd.calls = append(nd.calls, callee)
							}
							if asyncSinkObjs[callee] {
								inspectNode(call.Fun)
								for _, arg := range call.Args {
									if _, isLit := ast.Unparen(arg).(*ast.FuncLit); !isLit {
										inspectNode(arg)
									}
								}
								return false
							}
							return true
						})
					}
					inspectNode(fn.Body)
				}
			}
		}

		// Tarjan's SCC on the subgraph excluding depth-guarded boundary functions.
		var (
			index   = 1
			indices = map[*types.Func]int{}
			lowlink = map[*types.Func]int{}
			onStack = map[*types.Func]bool{}
			stack   []*types.Func
			sccs    [][]*types.Func
		)
		var strongConnect func(v *types.Func)
		strongConnect = func(v *types.Func) {
			indices[v] = index
			lowlink[v] = index
			index++
			stack = append(stack, v)
			onStack[v] = true
			for _, w := range nodes[v].calls {
				if nodes[w].guarded {
					continue
				}
				if indices[w] == 0 {
					strongConnect(w)
					if lowlink[w] < lowlink[v] {
						lowlink[v] = lowlink[w]
					}
				} else if onStack[w] {
					if indices[w] < lowlink[v] {
						lowlink[v] = indices[w]
					}
				}
			}
			if lowlink[v] == indices[v] {
				var scc []*types.Func
				for {
					w := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					onStack[w] = false
					scc = append(scc, w)
					if w == v {
						break
					}
				}
				sccs = append(sccs, scc)
			}
		}
		for _, f := range order {
			if nodes[f].guarded {
				continue
			}
			if indices[f] == 0 {
				strongConnect(f)
			}
		}

		usedAllow := map[string]bool{}
		for _, scc := range sccs {
			isRecursive := len(scc) > 1
			if len(scc) == 1 && slices.Contains(nodes[scc[0]].calls, scc[0]) {
				isRecursive = true
			}
			if !isRecursive {
				continue
			}
			var unallowed []string
			for _, f := range scc {
				owner := nodes[f].owner
				if verifiedBoundedRecursion[owner] != "" {
					usedAllow[owner] = true
				} else {
					unallowed = append(unallowed, owner)
				}
			}
			if len(unallowed) > 0 {
				slices.Sort(unallowed)
				t.Errorf("%s: unverified recursive SCC (not cut by a depth guard): %s", nodes[scc[0]].pos, strings.Join(unallowed, ", "))
			}
		}
		for _, name := range slices.Sorted(maps.Keys(verifiedBoundedRecursion)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no verifiedBoundedRecursion entry", name)
			}
		}
	})
}

// TestContextFreeAPINoPoll proves via static call-graph reachability that exported ekuma
// functions and methods without a context.Context parameter cannot synchronously poll for
// cancellation, throw a JavaScript exception, or enter JavaScript execution.
func TestContextFreeAPINoPoll(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {

		pkgByPath := map[string]*checkedPackage{}
		for i := range prog.pkgs {
			pkgByPath[prog.pkgs[i].path] = &prog.pkgs[i]
		}

		lookupPkgFunc := func(relPkg, name string) *types.Func {
			p := pkgByPath[modulePath+"/"+relPkg]
			if p == nil {
				t.Fatalf("package %s not found", relPkg)
			}
			fn, ok := p.pkg.Scope().Lookup(name).(*types.Func)
			if !ok {
				t.Fatalf("%s.%s not found", relPkg, name)
			}
			return fn.Origin()
		}

		var pollerIfaceObj types.Object
		var pollerPollMethod *types.Func
		if pp := pkgByPath[modulePath+"/internal/poll"]; pp != nil {
			if tn, ok := pp.pkg.Scope().Lookup("Poller").(*types.TypeName); ok {
				pollerIfaceObj = tn
				if iface, ok := tn.Type().Underlying().(*types.Interface); ok {
					for m := range iface.Methods() {
						if m.Name() == "Poll" {
							pollerPollMethod = m.Origin()
						}
					}
				}
			}
		}

		// ResumeInterruption propagates an already raised signal without observing pending requests.
		forbiddenNames := []string{
			"Poller.Poll",
			"PollerPollAtIndex",
			"PollerRaise",
			"agent.Poll",
			"agent.PollAt",
			"agent.PollStep",
			"agent.Throw",
			"ExecutionContext.runFrame",
			"ExecutionContext.callNative",
			"ExecutionContext.invokeNative",
			"agent.exec",
			"agent.execFast",
			"agent.InitLazyObject",
		}
		forbidden := map[*types.Func]string{}
		for _, name := range forbiddenNames {
			for _, obj := range prog.function(t, name) {
				if fn, ok := used(obj).(*types.Func); ok {
					forbidden[fn] = name
				}
			}
		}

		storedCallbackSinkNames := []string{
			"agent.SetClock",
			"agent.SetHostUnhandledRejection",
			"agent.SetHostLoadImportedModule",
			"agent.SetHostGetImportMetaProperties",
			"ExecutionContext.SetJSONParser",
		}
		storedCallbackSinks := map[*types.Func]string{}
		for _, name := range storedCallbackSinkNames {
			for _, obj := range prog.function(t, name) {
				if fn, ok := used(obj).(*types.Func); ok {
					storedCallbackSinks[fn] = name
				}
			}
		}

		isContextParam := func(typ types.Type) bool {
			named, ok := types.Unalias(typ).(*types.Named)
			return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "context" && named.Obj().Name() == "Context"
		}

		type funcNode struct {
			obj   *types.Func
			owner string
			calls []*types.Func
			seen  map[*types.Func]bool
		}
		nodes := map[*types.Func]*funcNode{}
		addEdge := func(from *funcNode, to *types.Func) {
			if to == nil || from.seen[to] {
				return
			}
			from.seen[to] = true
			from.calls = append(from.calls, to)
		}

		var concreteTypes []types.Type
		var roots []*types.Func

		for i := range prog.pkgs {
			p := &prog.pkgs[i]
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			for _, file := range p.files {
				filename := p.fset.Position(file.Pos()).Filename
				if p.isValidationFile(file) || strings.HasSuffix(filename, "_test.go") {
					continue
				}
				for _, decl := range file.Decls {
					switch d := decl.(type) {
					case *ast.GenDecl:
						for _, spec := range d.Specs {
							ts, ok := spec.(*ast.TypeSpec)
							if !ok {
								continue
							}
							tn, ok := p.info.Defs[ts.Name].(*types.TypeName)
							if !ok {
								continue
							}
							if _, isIface := tn.Type().Underlying().(*types.Interface); !isIface {
								concreteTypes = append(concreteTypes, tn.Type())
							}
						}
					case *ast.FuncDecl:
						if d.Body == nil {
							continue
						}
						fobj, ok := p.info.Defs[d.Name].(*types.Func)
						if !ok {
							continue
						}
						fobj = fobj.Origin()
						owner := shortOwner(p, d)
						nodes[fobj] = &funcNode{
							obj:   fobj,
							owner: owner,
							seen:  map[*types.Func]bool{},
						}
						if p.path == modulePath && ast.IsExported(d.Name.Name) {
							sig := fobj.Signature()
							exportedRoot := true
							if recv := sig.Recv(); recv != nil {
								if nt := namedType(recv.Type()); nt == nil || !ast.IsExported(nt.Obj().Name()) {
									exportedRoot = false
								}
							}
							if exportedRoot {
								hasCtx := false
								for v := range sig.Params().Variables() {
									if isContextParam(v.Type()) {
										hasCtx = true
										break
									}
								}
								if !hasCtx {
									roots = append(roots, fobj)
								}
							}
						}
					}
				}
			}
		}

		if len(roots) < 50 {
			t.Fatalf("discovered only %d context-free ekuma roots, want >= 50", len(roots))
		}

		ifaceImplCache := map[*types.Func][]*types.Func{}
		ifaceImpls := func(m *types.Func) []*types.Func {
			if impls, ok := ifaceImplCache[m]; ok {
				return impls
			}
			recv := m.Signature().Recv()
			if recv == nil {
				ifaceImplCache[m] = nil
				return nil
			}
			iface, ok := recv.Type().Underlying().(*types.Interface)
			if !ok {
				ifaceImplCache[m] = nil
				return nil
			}
			var impls []*types.Func
			seenImpl := map[*types.Func]bool{}
			addCandidate := func(t types.Type) {
				if !types.Implements(t, iface) {
					return
				}
				obj, _, _ := types.LookupFieldOrMethod(t, false, m.Pkg(), m.Name())
				fn, ok := used(obj).(*types.Func)
				if !ok || nodes[fn] == nil || seenImpl[fn] {
					return
				}
				seenImpl[fn] = true
				impls = append(impls, fn)
			}
			for _, ct := range concreteTypes {
				addCandidate(ct)
				addCandidate(types.NewPointer(ct))
			}
			ifaceImplCache[m] = impls
			return impls
		}

		calleeIdent := func(expr ast.Expr) *ast.Ident {
			switch fun := ast.Unparen(expr).(type) {
			case *ast.Ident:
				return fun
			case *ast.SelectorExpr:
				return fun.Sel
			case *ast.IndexExpr:
				switch x := ast.Unparen(fun.X).(type) {
				case *ast.Ident:
					return x
				case *ast.SelectorExpr:
					return x.Sel
				}
			case *ast.IndexListExpr:
				switch x := ast.Unparen(fun.X).(type) {
				case *ast.Ident:
					return x
				case *ast.SelectorExpr:
					return x.Sel
				}
			}
			return nil
		}

		usedStoredSinks := map[string]bool{}

		isPollerIface := func(t types.Type) bool {
			if pollerIfaceObj == nil || t == nil {
				return false
			}
			named, ok := types.Unalias(t).(*types.Named)
			return ok && named.Obj() == pollerIfaceObj
		}

		for i := range prog.pkgs {
			p := &prog.pkgs[i]
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			for _, file := range p.files {
				filename := p.fset.Position(file.Pos()).Filename
				if p.isValidationFile(file) || strings.HasSuffix(filename, "_test.go") {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					fobj, ok := p.info.Defs[fn.Name].(*types.Func)
					if !ok {
						continue
					}
					nd := nodes[fobj.Origin()]
					if nd == nil {
						continue
					}
					addPollerType := func(t types.Type) {
						if t == nil || isPollerIface(t) {
							return
						}
						if obj, _, _ := types.LookupFieldOrMethod(t, true, p.pkg, "Poll"); obj != nil {
							if fn, ok := used(obj).(*types.Func); ok && fn != pollerPollMethod {
								addEdge(nd, fn)
							}
						}
					}
					addPollerExpr := func(expr ast.Expr) {
						if expr == nil {
							return
						}
						tv := p.info.Types[expr]
						if tv.IsNil() || tv.Type == nil {
							return
						}
						addPollerType(tv.Type)
					}
					var walk func(node ast.Node, curSig *types.Signature)
					walk = func(node ast.Node, curSig *types.Signature) {
						ast.Inspect(node, func(n ast.Node) bool {
							switch n := n.(type) {
							case *ast.FuncLit:
								sig, _ := p.info.TypeOf(n).Underlying().(*types.Signature)
								walk(n.Body, sig)
								return false
							case *ast.CallExpr:
								if id := calleeIdent(n.Fun); id != nil {
									if callee, ok := used(p.info.Uses[id]).(*types.Func); ok {
										if sinkName := storedCallbackSinks[callee]; sinkName != "" {
											usedStoredSinks[sinkName] = true
											addEdge(nd, callee)
											// Inspect the receiver/callee expression but skip stored callback arguments.
											walk(n.Fun, curSig)
											return false
										}
									}
								}
								// Widening a concrete non-nil value to poll.Poller (via conversion or call argument)
								// can invoke its Poll method.
								if pollerIfaceObj != nil {
									if p.info.Types[n.Fun].IsType() {
										if isPollerIface(p.info.TypeOf(n.Fun)) && len(n.Args) == 1 {
											addPollerExpr(n.Args[0])
										}
									} else if sig, ok := p.info.TypeOf(n.Fun).Underlying().(*types.Signature); ok {
										params := sig.Params()
										if len(n.Args) == 1 && params.Len() > 1 {
											if tup, ok := p.info.TypeOf(n.Args[0]).(*types.Tuple); ok {
												for idx := range min(params.Len(), tup.Len()) {
													if isPollerIface(params.At(idx).Type()) {
														addPollerType(tup.At(idx).Type())
													}
												}
											}
										} else {
											for idx, arg := range n.Args {
												var pt types.Type
												if sig.Variadic() && idx >= params.Len()-1 {
													if sl, ok := params.At(params.Len() - 1).Type().(*types.Slice); ok {
														pt = sl.Elem()
													}
												} else if idx < params.Len() {
													pt = params.At(idx).Type()
												}
												if isPollerIface(pt) {
													addPollerExpr(arg)
												}
											}
										}
									}
								}
							case *ast.AssignStmt:
								if pollerIfaceObj != nil {
									if len(n.Lhs) == len(n.Rhs) {
										for idx := range n.Lhs {
											if isPollerIface(p.info.TypeOf(n.Lhs[idx])) {
												addPollerExpr(n.Rhs[idx])
											}
										}
									} else if len(n.Rhs) == 1 {
										if tup, ok := p.info.TypeOf(n.Rhs[0]).(*types.Tuple); ok {
											for idx := range min(len(n.Lhs), tup.Len()) {
												if isPollerIface(p.info.TypeOf(n.Lhs[idx])) {
													addPollerType(tup.At(idx).Type())
												}
											}
										}
									}
								}
							case *ast.ValueSpec:
								if pollerIfaceObj != nil && n.Type != nil && isPollerIface(p.info.TypeOf(n.Type)) {
									if len(n.Names) == len(n.Values) {
										for _, val := range n.Values {
											addPollerExpr(val)
										}
									} else if len(n.Values) == 1 {
										if tup, ok := p.info.TypeOf(n.Values[0]).(*types.Tuple); ok {
											for idx := range min(len(n.Names), tup.Len()) {
												addPollerType(tup.At(idx).Type())
											}
										}
									}
								}
							case *ast.ReturnStmt:
								if pollerIfaceObj != nil && curSig != nil {
									res := curSig.Results()
									if len(n.Results) == res.Len() {
										for idx, expr := range n.Results {
											if isPollerIface(res.At(idx).Type()) {
												addPollerExpr(expr)
											}
										}
									} else if len(n.Results) == 1 && res.Len() > 1 {
										if tup, ok := p.info.TypeOf(n.Results[0]).(*types.Tuple); ok {
											for idx := range min(res.Len(), tup.Len()) {
												if isPollerIface(res.At(idx).Type()) {
													addPollerType(tup.At(idx).Type())
												}
											}
										}
									}
								}
							case *ast.CompositeLit:
								if pollerIfaceObj != nil {
									if typ := p.info.TypeOf(n); typ != nil {
										switch ut := typ.Underlying().(type) {
										case *types.Struct:
											for idx, elt := range n.Elts {
												if kv, ok := elt.(*ast.KeyValueExpr); ok {
													if isPollerIface(p.info.TypeOf(kv.Key)) {
														addPollerExpr(kv.Value)
													}
												} else if idx < ut.NumFields() && isPollerIface(ut.Field(idx).Type()) {
													addPollerExpr(elt)
												}
											}
										case *types.Slice:
											if isPollerIface(ut.Elem()) {
												for _, elt := range n.Elts {
													if kv, ok := elt.(*ast.KeyValueExpr); ok {
														addPollerExpr(kv.Value)
													} else {
														addPollerExpr(elt)
													}
												}
											}
										case *types.Array:
											if isPollerIface(ut.Elem()) {
												for _, elt := range n.Elts {
													if kv, ok := elt.(*ast.KeyValueExpr); ok {
														addPollerExpr(kv.Value)
													} else {
														addPollerExpr(elt)
													}
												}
											}
										case *types.Map:
											keyPoller := isPollerIface(ut.Key())
											valPoller := isPollerIface(ut.Elem())
											if keyPoller || valPoller {
												for _, elt := range n.Elts {
													if kv, ok := elt.(*ast.KeyValueExpr); ok {
														if keyPoller {
															addPollerExpr(kv.Key)
														}
														if valPoller {
															addPollerExpr(kv.Value)
														}
													}
												}
											}
										}
									}
								}
							case *ast.SendStmt:
								if pollerIfaceObj != nil {
									if ch, ok := p.info.TypeOf(n.Chan).Underlying().(*types.Chan); ok && isPollerIface(ch.Elem()) {
										addPollerExpr(n.Value)
									}
								}
							case *ast.Ident:
								if target, ok := used(p.info.Uses[n]).(*types.Func); ok {
									if nodes[target] != nil || forbidden[target] != "" {
										addEdge(nd, target)
									}
									if target != pollerPollMethod {
										if recv := target.Signature().Recv(); recv != nil {
											if _, isIface := recv.Type().Underlying().(*types.Interface); isIface {
												for _, impl := range ifaceImpls(target) {
													addEdge(nd, impl)
												}
											}
										}
									}
								}
							}
							return true
						})
					}
					walk(fn.Body, fobj.Signature())
				}
			}
		}

		for _, name := range storedCallbackSinkNames {
			if !usedStoredSinks[name] {
				t.Errorf("%s needs no storedCallbackSinks entry", name)
			}
		}

		// Wire lazy built-in initialization hooks explicitly from ExecutionContext.initBuiltinFamily.
		lazyInitTargets := []*types.Func{
			lookupPkgFunc("internal/builtin", "Install"),
			lookupPkgFunc("internal/builtin", "initFamily"),
			lookupPkgFunc("internal/builtin/intl", "InstallNamespace"),
			lookupPkgFunc("internal/builtin/intl", "InitStringLocale"),
			lookupPkgFunc("internal/builtin/intl", "InitTemporalToLocaleString"),
		}
		for _, obj := range prog.function(t, "ExecutionContext.initBuiltinFamily") {
			if fn, ok := used(obj).(*types.Func); ok {
				nd := nodes[fn]
				if nd == nil {
					t.Fatalf("node missing for ExecutionContext.initBuiltinFamily")
				}
				for _, target := range lazyInitTargets {
					addEdge(nd, target)
				}
			}
		}

		nameOf := func(f *types.Func) string {
			if nd := nodes[f]; nd != nil {
				return nd.owner
			}
			if name := forbidden[f]; name != "" {
				return name
			}
			return f.FullName()
		}

		slices.SortFunc(roots, func(a, b *types.Func) int {
			return strings.Compare(nameOf(a), nameOf(b))
		})

		for _, root := range roots {
			parent := map[*types.Func]*types.Func{root: nil}
			queue := []*types.Func{root}
			var hit *types.Func
			for len(queue) > 0 && hit == nil {
				cur := queue[0]
				queue = queue[1:]
				if forbidden[cur] != "" {
					hit = cur
					break
				}
				nd := nodes[cur]
				if nd == nil {
					continue
				}
				for _, next := range nd.calls {
					if _, seen := parent[next]; seen {
						continue
					}
					parent[next] = cur
					if forbidden[next] != "" {
						hit = next
						break
					}
					queue = append(queue, next)
				}
			}
			if hit != nil {
				var chain []string
				for cur := hit; cur != nil; cur = parent[cur] {
					chain = append(chain, nameOf(cur))
				}
				slices.Reverse(chain)
				t.Errorf("context-free API %s reaches forbidden %s: %s", nameOf(root), forbidden[hit], strings.Join(chain, " > "))
			}
		}
	})
}

// unpolledLoopAllowlist lists non-test functions across JS-input-facing runtime packages whose
// loops have been verified to be bounded by a constant or structural invariant without calling
// a cancellation poller directly.
// unpolledLoopAllowlist is loaded from testdata/unpolledloops.tsv.

// unpolledLoopAllowlistDarwin lists darwin-only functions whose loops have been verified to be
// bounded by a constant or structural invariant without calling a cancellation poller directly.
var unpolledLoopAllowlistDarwin = map[string]string{
	"intl/locale.systemLocale": "scans NUL-terminated macOS CoreFoundation current locale identifier",
}

var unpolledLoopAllowlistNotJS = map[string]string{
	"datetime.parseZipIndex":    "scans host ZONEINFO zip EOCD and Central Directory once per archive",
	"datetime.findZoneInDir":    "walks path components of an allowlisted IANA zone ID in host zoneinfo dirs",
	"datetime.asciiEqualFold":   "compares short host zoneinfo directory entry names",
	"datetime.zoneNameFromPath": "scans host TZ or zoneinfo file path for zoneinfo/ boundary",
}

var unpolledLoopAllowlistJS = map[string]string{
	"datetime.addPlatformZoneIDs": "runs once via sync.Once over host Intl.supportedValuesOf(\"timeZone\")",
}

// TestRuntimeLoopPolling enforces default-deny loop polling across JS-input-facing runtime
// packages. Every ForStmt and RangeStmt must either call a recognized polling function/method
// (or 1-hop polling helper), have a provably bounded iteration count in AST/types, or belong
// to a function in unpolledLoopAllowlist with an explicit constant/structural bound.
func TestRuntimeLoopPolling(t *testing.T) {
	t.Parallel()
	unpolledLoopAllowlist := loadAllowlistTSV(t, "unpolledloops.tsv")
	checkJustification := func(listName string, list map[string]string) {
		for name, reason := range list {
			lower := strings.ToLower(reason)
			if strings.Contains(lower, "fast path") || strings.Contains(lower, "convenience") {
				t.Errorf("%s[%q] uses forbidden justification %q", listName, name, reason)
			}
		}
	}
	checkJustification("unpolledLoopAllowlist", unpolledLoopAllowlist)
	checkJustification("unpolledLoopAllowlistDarwin", unpolledLoopAllowlistDarwin)
	checkJustification("unpolledLoopAllowlistNotJS", unpolledLoopAllowlistNotJS)
	checkJustification("unpolledLoopAllowlistJS", unpolledLoopAllowlistJS)

	checkAllPrograms(t, func(t *testing.T, prog *program) {
		allowlist := maps.Clone(unpolledLoopAllowlist)
		if prog.goos == "darwin" || prog.goos == "ios" {
			maps.Copy(allowlist, unpolledLoopAllowlistDarwin)
		}
		if prog.goos == "js" {
			maps.Copy(allowlist, unpolledLoopAllowlistJS)
		} else {
			maps.Copy(allowlist, unpolledLoopAllowlistNotJS)
		}

		// Core polling functions and methods.
		corePollFuncs := map[types.Object]bool{}
		for _, name := range []string{
			"agent.Poll",
			"agent.PollAt",
			"agent.PollStep",
			"Poller.Poll",
			"PollerPollAtIndex",
			"ExecutionContext.proxyEnter",
			"ExecutionContext.pushNative",
			"agent.pushFrame",
		} {
			for _, obj := range prog.function(t, name) {
				corePollFuncs[used(obj)] = true
			}
		}
		for _, fn := range pollPacerMethods(t, prog) {
			corePollFuncs[used(fn)] = true
		}
		for _, p := range prog.pkgs {
			if p.path != modulePath+"/internal/poll" {
				continue
			}
			if tn, ok := p.pkg.Scope().Lookup("Poller").(*types.TypeName); ok {
				if iface, ok := tn.Type().Underlying().(*types.Interface); ok {
					for m := range iface.Methods() {
						if m.Name() == "Poll" {
							corePollFuncs[used(m)] = true
						}
					}
				}
			}
			if tn, ok := p.pkg.Scope().Lookup("Func").(*types.TypeName); ok {
				if named, ok := tn.Type().(*types.Named); ok {
					for m := range named.Methods() {
						if m.Name() == "Poll" {
							corePollFuncs[used(m)] = true
						}
					}
				}
			}
			break
		}

		calleeIdent := func(expr ast.Expr) *ast.Ident {
			switch fun := ast.Unparen(expr).(type) {
			case *ast.Ident:
				return fun
			case *ast.SelectorExpr:
				return fun.Sel
			case *ast.IndexExpr:
				switch x := ast.Unparen(fun.X).(type) {
				case *ast.Ident:
					return x
				case *ast.SelectorExpr:
					return x.Sel
				}
			case *ast.IndexListExpr:
				switch x := ast.Unparen(fun.X).(type) {
				case *ast.Ident:
					return x
				case *ast.SelectorExpr:
					return x.Sel
				}
			}
			return nil
		}

		isDirectPollCall := func(p *checkedPackage, call *ast.CallExpr, pollSet map[types.Object]bool) bool {
			id := calleeIdent(call.Fun)
			if id == nil {
				return false
			}
			obj := used(p.info.Uses[id])
			if pollSet[obj] {
				return true
			}
			// Calling a func() parameter, variable, or field named poll counts as polling.
			if v, ok := obj.(*types.Var); ok && v.Name() == "poll" {
				if sig, ok := v.Type().Underlying().(*types.Signature); ok && sig.Params().Len() == 0 && sig.Results().Len() == 0 {
					return true
				}
			}
			return false
		}

		// Register package-local step/enter pollers into corePollFuncs.
		for i := range prog.pkgs {
			p := &prog.pkgs[i]
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			for _, file := range p.files {
				if p.isValidationFile(file) {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					fobj, ok := p.info.Defs[fn.Name].(*types.Func)
					if !ok {
						continue
					}
					if packageLocalPollStepNames[shortOwner(p, fn)] {
						corePollFuncs[used(fobj)] = true
					}
				}
			}
		}

		// Build 1-hop polling helper set: functions whose body directly calls a core poller.
		pollFuncs := maps.Clone(corePollFuncs)
		for i := range prog.pkgs {
			p := &prog.pkgs[i]
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			for _, file := range p.files {
				if p.isValidationFile(file) {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					fobj, ok := p.info.Defs[fn.Name].(*types.Func)
					if !ok {
						continue
					}
					hasCorePoll := false
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						if hasCorePoll {
							return false
						}
						if _, isLit := n.(*ast.FuncLit); isLit {
							return false
						}
						if call, ok := n.(*ast.CallExpr); ok && isDirectPollCall(p, call, corePollFuncs) {
							hasCorePoll = true
							return false
						}
						return true
					})
					if hasCorePoll {
						pollFuncs[used(fobj)] = true
					}
				}
			}
		}

		constIntVal := func(p *checkedPackage, expr ast.Expr) (int64, bool) {
			if expr == nil {
				return 0, false
			}
			tv, ok := p.info.Types[expr]
			if !ok || tv.Value == nil || tv.Value.Kind() != constant.Int {
				return 0, false
			}
			return constant.Int64Val(tv.Value)
		}

		fixedArrayBound := func(p *checkedPackage, expr ast.Expr) (int64, bool) {
			if expr == nil {
				return 0, false
			}
			t := p.info.TypeOf(expr)
			if t == nil {
				return 0, false
			}
			t = types.Unalias(t)
			if ptr, ok := t.(*types.Pointer); ok {
				t = types.Unalias(ptr.Elem())
			}
			if arr, ok := t.(*types.Array); ok {
				return arr.Len(), true
			}
			// Constant string literal (e.g. for _, c := range "abc")
			if tv, ok := p.info.Types[expr]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
				return int64(len(constant.StringVal(tv.Value))), true
			}
			return 0, false
		}

		isSmallConstExpr := func(p *checkedPackage, expr ast.Expr, limit int64) bool {
			if v, ok := constIntVal(p, expr); ok && v >= 0 && v <= limit {
				return true
			}
			// len(fixedArray)
			if call, ok := ast.Unparen(expr).(*ast.CallExpr); ok && len(call.Args) == 1 {
				if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
					if bi, ok := p.info.Uses[id].(*types.Builtin); ok && bi.Name() == "len" {
						if n, ok := fixedArrayBound(p, call.Args[0]); ok && n <= limit {
							return true
						}
					}
				}
			}
			return false
		}

		// Checks whether expr is bounded by <= limit (either constant, len(fixedArray), or min(..., <= limit)).
		var isBoundedBy func(p *checkedPackage, expr ast.Expr, limit int64, blockVars map[*types.Var]ast.Expr, depth int) bool
		isBoundedBy = func(p *checkedPackage, expr ast.Expr, limit int64, blockVars map[*types.Var]ast.Expr, depth int) bool {
			if expr == nil || depth > 4 {
				return false
			}
			expr = ast.Unparen(expr)
			if isSmallConstExpr(p, expr, limit) {
				return true
			}
			if id, ok := expr.(*ast.Ident); ok {
				if v, ok := p.info.Uses[id].(*types.Var); ok && blockVars[v] != nil {
					return isBoundedBy(p, blockVars[v], limit, blockVars, depth+1)
				}
				return false
			}
			if call, ok := expr.(*ast.CallExpr); ok {
				if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
					if bi, ok := p.info.Uses[id].(*types.Builtin); ok {
						switch bi.Name() {
						case "min":
							for _, arg := range call.Args {
								if isBoundedBy(p, arg, limit, blockVars, depth+1) {
									return true
								}
							}
						case "len":
							if len(call.Args) == 1 {
								if n, ok := fixedArrayBound(p, call.Args[0]); ok && n <= limit {
									return true
								}
							}
						}
					}
				}
			}
			return false
		}

		// Checks whether expr is base + K (or min(base + K, ...)) where K <= limit.
		isOffsetBounded := func(p *checkedPackage, base ast.Expr, bound ast.Expr, limit int64, blockVars map[*types.Var]ast.Expr) bool {
			baseID, baseIsID := ast.Unparen(base).(*ast.Ident)
			var baseVar *types.Var
			if baseIsID {
				baseVar, _ = p.info.Uses[baseID].(*types.Var)
			}
			var check func(e ast.Expr, depth int) bool
			check = func(e ast.Expr, depth int) bool {
				if e == nil || depth > 4 {
					return false
				}
				e = ast.Unparen(e)
				if id, ok := e.(*ast.Ident); ok {
					if v, ok := p.info.Uses[id].(*types.Var); ok && blockVars[v] != nil {
						return check(blockVars[v], depth+1)
					}
					return false
				}
				if call, ok := e.(*ast.CallExpr); ok {
					if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
						if bi, ok := p.info.Uses[id].(*types.Builtin); ok && bi.Name() == "min" {
							for _, arg := range call.Args {
								if check(arg, depth+1) {
									return true
								}
							}
						}
					}
					return false
				}
				if bin, ok := e.(*ast.BinaryExpr); ok && bin.Op == token.ADD {
					// base + delta or delta + base
					matchesBase := func(side ast.Expr) bool {
						if baseVar == nil {
							return false
						}
						if sid, ok := ast.Unparen(side).(*ast.Ident); ok {
							return p.info.Uses[sid] == baseVar
						}
						return false
					}
					if matchesBase(bin.X) && isBoundedBy(p, bin.Y, limit, blockVars, 0) {
						return true
					}
					if matchesBase(bin.Y) && isBoundedBy(p, bin.X, limit, blockVars, 0) {
						return true
					}
				}
				return false
			}
			return check(bound, 0)
		}

		// Checks whether expr is a slice expression s[lo:hi] bounded to <= maxChunk in the same block.
		isChunkReslice := func(p *checkedPackage, sliceExpr *ast.SliceExpr, blockVars map[*types.Var]ast.Expr) bool {
			const maxChunk = int64(value.PollChunk)
			if sliceExpr.High == nil {
				return false
			}
			if sliceExpr.Low == nil {
				if isBoundedBy(p, sliceExpr.High, maxChunk, blockVars, 0) {
					return true
				}
			} else if isOffsetBounded(p, sliceExpr.Low, sliceExpr.High, maxChunk, blockVars) {
				return true
			}
			if hi, ok := constIntVal(p, sliceExpr.High); ok && hi <= maxChunk {
				return true
			}
			return false
		}

		isChunkSliceExpr := func(p *checkedPackage, expr ast.Expr, blockVars map[*types.Var]ast.Expr) bool {
			expr = ast.Unparen(expr)
			if se, ok := expr.(*ast.SliceExpr); ok && isChunkReslice(p, se, blockVars) {
				return true
			}
			if id, ok := expr.(*ast.Ident); ok {
				if v, ok := p.info.Uses[id].(*types.Var); ok && blockVars[v] != nil {
					if se, ok := ast.Unparen(blockVars[v]).(*ast.SliceExpr); ok && isChunkReslice(p, se, blockVars) {
						return true
					}
				}
			}
			return false
		}

		// Flatten top-level && conjuncts in a condition expression.
		var conjuncts func(e ast.Expr) []ast.Expr
		conjuncts = func(e ast.Expr) []ast.Expr {
			e = ast.Unparen(e)
			if bin, ok := e.(*ast.BinaryExpr); ok && bin.Op == token.LAND {
				return append(conjuncts(bin.X), conjuncts(bin.Y)...)
			}
			return []ast.Expr{e}
		}

		// mutatedVars collects variables mutated or having their address taken within root.
		mutatedVars := func(p *checkedPackage, root ast.Node) map[*types.Var]bool {
			if root == nil {
				return nil
			}
			var mutated map[*types.Var]bool
			mark := func(v *types.Var) {
				if v == nil {
					return
				}
				if mutated == nil {
					mutated = map[*types.Var]bool{}
				}
				mutated[v] = true
			}
			markIdent := func(expr ast.Expr) {
				if id, ok := ast.Unparen(expr).(*ast.Ident); ok {
					if v, ok := p.info.Uses[id].(*types.Var); ok {
						mark(v)
					}
				}
			}
			ast.Inspect(root, func(n ast.Node) bool {
				switch s := n.(type) {
				case *ast.AssignStmt:
					for _, lhs := range s.Lhs {
						markIdent(lhs)
					}
				case *ast.IncDecStmt:
					markIdent(s.X)
				case *ast.RangeStmt:
					if s.Tok == token.ASSIGN {
						markIdent(s.Key)
						markIdent(s.Value)
					}
				case *ast.UnaryExpr:
					if s.Op == token.AND {
						markIdent(s.X)
					}
				}
				return true
			})
			return mutated
		}

		exprMentionsAnyVar := func(p *checkedPackage, expr ast.Expr, vars map[*types.Var]bool) bool {
			if expr == nil || len(vars) == 0 {
				return false
			}
			found := false
			ast.Inspect(expr, func(n ast.Node) bool {
				if found {
					return false
				}
				if id, ok := n.(*ast.Ident); ok {
					if v, ok := p.info.Uses[id].(*types.Var); ok && vars[v] {
						found = true
						return false
					}
				}
				return true
			})
			return found
		}

		isProvablyBoundedLoop := func(p *checkedPackage, loop ast.Node, blockVars map[*types.Var]ast.Expr) bool {
			const maxIter = int64(poll.Interval)
			switch l := loop.(type) {
			case *ast.RangeStmt:
				if n, ok := fixedArrayBound(p, l.X); ok && n <= maxIter {
					return true
				}
				if isBoundedBy(p, l.X, maxIter, blockVars, 0) {
					return true
				}
				if isChunkSliceExpr(p, l.X, blockVars) {
					return true
				}
				return false
			case *ast.ForStmt:
				if l.Init == nil || l.Cond == nil || l.Post == nil {
					return false
				}
				initAssign, ok := l.Init.(*ast.AssignStmt)
				if !ok || (initAssign.Tok != token.DEFINE && initAssign.Tok != token.ASSIGN) || len(initAssign.Lhs) != 1 || len(initAssign.Rhs) != 1 {
					return false
				}
				initID, ok := ast.Unparen(initAssign.Lhs[0]).(*ast.Ident)
				if !ok {
					return false
				}
				var loopVar *types.Var
				if def, ok := p.info.Defs[initID].(*types.Var); ok {
					loopVar = def
				} else if use, ok := p.info.Uses[initID].(*types.Var); ok {
					loopVar = use
				}
				if loopVar == nil {
					return false
				}
				bodyMutated := mutatedVars(p, l.Body)
				if bodyMutated[loopVar] {
					return false
				}
				postMutated := mutatedVars(p, l.Post)
				delete(postMutated, loopVar)

				initVal, initIsConst := constIntVal(p, initAssign.Rhs[0])

				incOK := false
				decOK := false
				switch post := l.Post.(type) {
				case *ast.IncDecStmt:
					if pid, ok := ast.Unparen(post.X).(*ast.Ident); ok && p.info.Uses[pid] == loopVar {
						incOK = post.Tok == token.INC
						decOK = post.Tok == token.DEC
					}
				case *ast.AssignStmt:
					if len(post.Lhs) == 1 && len(post.Rhs) == 1 {
						if pid, ok := ast.Unparen(post.Lhs[0]).(*ast.Ident); ok && p.info.Uses[pid] == loopVar {
							if step, ok := constIntVal(p, post.Rhs[0]); ok && step > 0 {
								incOK = post.Tok == token.ADD_ASSIGN
								decOK = post.Tok == token.SUB_ASSIGN
							}
						}
					}
				}

				for _, conj := range conjuncts(l.Cond) {
					condBin, ok := ast.Unparen(conj).(*ast.BinaryExpr)
					if !ok {
						continue
					}
					lhsID, ok := ast.Unparen(condBin.X).(*ast.Ident)
					if !ok || p.info.Uses[lhsID] != loopVar {
						continue
					}
					if exprMentionsAnyVar(p, condBin.Y, bodyMutated) || exprMentionsAnyVar(p, condBin.Y, postMutated) {
						continue
					}
					switch condBin.Op {
					case token.LSS, token.LEQ:
						if !incOK {
							continue
						}
						if initIsConst {
							if bound, ok := constIntVal(p, condBin.Y); ok {
								span := bound - initVal
								if condBin.Op == token.LEQ {
									span++
								}
								if span >= 0 && span <= maxIter {
									return true
								}
							}
							if initVal >= 0 && isBoundedBy(p, condBin.Y, maxIter, blockVars, 0) {
								return true
							}
							if initVal >= 0 {
								if call, ok := ast.Unparen(condBin.Y).(*ast.CallExpr); ok && len(call.Args) == 1 {
									if cid, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
										if bi, ok := p.info.Uses[cid].(*types.Builtin); ok && bi.Name() == "len" && isChunkSliceExpr(p, call.Args[0], blockVars) {
											return true
										}
									}
								}
							}
						}
						// for i := base; i < end; i++ where end = min(base+K, ...)
						if isOffsetBounded(p, initAssign.Rhs[0], condBin.Y, maxIter, blockVars) {
							return true
						}
					case token.GTR, token.GEQ:
						if !decOK {
							continue
						}
						if initIsConst {
							if bound, ok := constIntVal(p, condBin.Y); ok {
								span := initVal - bound
								if condBin.Op == token.GEQ {
									span++
								}
								if span >= 0 && span <= maxIter {
									return true
								}
							}
						}
					}
				}
			}
			return false
		}

		loopPolls := func(p *checkedPackage, loop ast.Node) bool {
			var roots []ast.Node
			switch l := loop.(type) {
			case *ast.ForStmt:
				roots = []ast.Node{l.Cond, l.Post, l.Body}
			case *ast.RangeStmt:
				roots = []ast.Node{l.X, l.Body}
			}
			polled := false
			for _, root := range roots {
				if root == nil || polled {
					continue
				}
				ast.Inspect(root, func(n ast.Node) bool {
					if polled {
						return false
					}
					if n != root {
						switch n.(type) {
						case *ast.FuncLit, *ast.ForStmt, *ast.RangeStmt:
							return false
						}
					}
					if call, ok := n.(*ast.CallExpr); ok && isDirectPollCall(p, call, pollFuncs) {
						polled = true
						return false
					}
					return true
				})
			}
			return polled
		}

		usedAllow := map[string]bool{}
		var unpolledCount int

		for i := range prog.pkgs {
			p := &prog.pkgs[i]
			if !isLoopPollingTargetPkg(p.path) {
				continue
			}
			for _, file := range p.files {
				if p.isValidationFile(file) || strings.HasSuffix(p.fset.Position(file.Pos()).Filename, "_validate.go") {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					owner := shortOwner(p, fn)

					var walkBlock func(stmts []ast.Stmt, parentVars map[*types.Var]ast.Expr)
					walkFuncLits := func(root ast.Node) {
						if root == nil {
							return
						}
						ast.Inspect(root, func(n ast.Node) bool {
							if lit, ok := n.(*ast.FuncLit); ok && lit.Body != nil {
								walkBlock(lit.Body.List, nil)
								return false
							}
							return true
						})
					}
					invalidate := func(blockVars map[*types.Var]ast.Expr, root ast.Node) {
						for v := range mutatedVars(p, root) {
							delete(blockVars, v)
						}
					}
					walkBlock = func(stmts []ast.Stmt, parentVars map[*types.Var]ast.Expr) {
						blockVars := maps.Clone(parentVars)
						if blockVars == nil {
							blockVars = map[*types.Var]ast.Expr{}
						}
						for _, stmt := range stmts {
							if as, ok := stmt.(*ast.AssignStmt); ok {
								for _, rhs := range as.Rhs {
									walkFuncLits(rhs)
									invalidate(blockVars, rhs)
								}
								if (as.Tok == token.DEFINE || as.Tok == token.ASSIGN) && len(as.Lhs) == len(as.Rhs) {
									for j, lhs := range as.Lhs {
										if id, ok := ast.Unparen(lhs).(*ast.Ident); ok {
											var v *types.Var
											if def, ok := p.info.Defs[id].(*types.Var); ok {
												v = def
											} else if use, ok := p.info.Uses[id].(*types.Var); ok {
												v = use
											}
											if v != nil {
												if exprMentionsAnyVar(p, as.Rhs[j], map[*types.Var]bool{v: true}) {
													delete(blockVars, v)
												} else {
													blockVars[v] = as.Rhs[j]
												}
											}
										}
									}
								} else {
									invalidate(blockVars, as)
								}
								continue
							}
							switch s := stmt.(type) {
							case *ast.ForStmt:
								walkFuncLits(s.Init)
								walkFuncLits(s.Cond)
								walkFuncLits(s.Post)
								if !loopPolls(p, s) && !isProvablyBoundedLoop(p, s, blockVars) {
									if allowlist[owner] != "" {
										usedAllow[owner] = true
									} else {
										unpolledCount++
										t.Errorf("%v: %s has unpolled for loop", p.fset.Position(s.Pos()), owner)
									}
								}
								walkBlock(s.Body.List, blockVars)
								invalidate(blockVars, s)
							case *ast.RangeStmt:
								walkFuncLits(s.X)
								if !loopPolls(p, s) && !isProvablyBoundedLoop(p, s, blockVars) {
									if allowlist[owner] != "" {
										usedAllow[owner] = true
									} else {
										unpolledCount++
										t.Errorf("%v: %s has unpolled range loop", p.fset.Position(s.Pos()), owner)
									}
								}
								walkBlock(s.Body.List, blockVars)
								invalidate(blockVars, s)
							case *ast.BlockStmt:
								walkBlock(s.List, blockVars)
								invalidate(blockVars, s)
							case *ast.IfStmt:
								walkFuncLits(s.Init)
								walkFuncLits(s.Cond)
								ifVars := maps.Clone(blockVars)
								if s.Init != nil {
									invalidate(ifVars, s.Init)
								}
								walkBlock(s.Body.List, ifVars)
								if s.Else != nil {
									walkBlock([]ast.Stmt{s.Else}, ifVars)
								}
								invalidate(blockVars, s)
							case *ast.SwitchStmt:
								walkFuncLits(s.Init)
								walkFuncLits(s.Tag)
								walkBlock(s.Body.List, blockVars)
								invalidate(blockVars, s)
							case *ast.TypeSwitchStmt:
								walkFuncLits(s.Init)
								walkFuncLits(s.Assign)
								walkBlock(s.Body.List, blockVars)
								invalidate(blockVars, s)
							case *ast.CaseClause:
								for _, expr := range s.List {
									walkFuncLits(expr)
								}
								walkBlock(s.Body, blockVars)
								invalidate(blockVars, s)
							case *ast.SelectStmt:
								walkBlock(s.Body.List, blockVars)
								invalidate(blockVars, s)
							case *ast.CommClause:
								walkFuncLits(s.Comm)
								walkBlock(s.Body, blockVars)
								invalidate(blockVars, s)
							case *ast.LabeledStmt:
								walkBlock([]ast.Stmt{s.Stmt}, blockVars)
								invalidate(blockVars, s)
							default:
								walkFuncLits(stmt)
								invalidate(blockVars, stmt)
							}
						}
					}
					walkBlock(fn.Body.List, nil)
				}
			}
		}
		if unpolledCount > 0 {
			t.Logf("total unpolled loops flagged: %d", unpolledCount)
		}
		for _, name := range slices.Sorted(maps.Keys(allowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no unpolledLoopAllowlist entry", name)
			}
		}
	})
}

// pollingAPINamingAllowlist lists non-test polling lifecycle helpers whose names legitimately
// end in Poll or Polled. Operations must use their default name for the polled version and
// reserve the Unpolled suffix for statically poll-free context-free API paths.
var pollingAPINamingAllowlist = map[string]string{
	"runtime/engine.ExecutionContext.canPoll":     "polling lifecycle predicate",
	"runtime/engine.ExecutionContext.parsePoll":   "polling lifecycle helper",
	"runtime/engine.ExecutionContext.runningPoll": "polling lifecycle helper",
	"runtime/engine.Host.EnterPoll":               "polling lifecycle entry",
	"runtime/engine.Host.LeavePoll":               "polling lifecycle exit",
	"intl/number.callPoll":                        "nil-safe poller invocation helper",
	"numconv.callPoll":                            "nil-safe poller invocation helper",
	"runtime/internal/heap.Poller.recordPoll":     "polling instrumentation helper",
}

// TestPollingAPINaming enforces that non-test functions and methods do not add *Poll or *Polled
// variants of operations. Polled behavior belongs on the default name, while statically poll-free
// variants for context-free host APIs use the Unpolled suffix.
func TestPollingAPINaming(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		usedAllow := map[string]bool{}
		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			for _, file := range p.files {
				filename := p.fset.Position(file.Pos()).Filename
				if p.isValidationFile(file) || strings.HasSuffix(filename, "_test.go") {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok {
						continue
					}
					name := fn.Name.Name
					if name == "Poll" {
						continue
					}
					if !strings.HasSuffix(name, "Poll") && !strings.HasSuffix(name, "Polled") {
						continue
					}
					owner := shortOwner(&p, fn)
					if pollingAPINamingAllowlist[owner] != "" {
						usedAllow[owner] = true
					} else {
						t.Errorf("%v: %s uses forbidden *Poll/*Polled suffix; make the default name polled and use *Unpolled only for context-free APIs", p.fset.Position(fn.Pos()), owner)
					}
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(pollingAPINamingAllowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no pollingAPINamingAllowlist entry", name)
			}
		}
	})
}

// unpolledCallerAllowlist lists non-test functions outside root ekuma and builtin initialization
// that may call *Unpolled helpers (context-free API paths, fixed-constant keys, or error formatting).
var unpolledCallerAllowlist = map[string]string{
	"runtime/internal/heap.RealmPart.SharedString":         "builtin initialization and context-free host function names",
	"runtime/engine.ExecutionContext.HostStringValue":      "context-free host API string conversion",
	"runtime/internal/heap.Error.Error":                    "context-free Go error string formatting",
	"runtime/internal/heap.RealmFlushPendingGlobals":       "materializes fixed built-in global names",
	"runtime/internal/heap.RealmAppendCanonicalGlobalKeys": "materializes fixed built-in global names",
	"runtime/internal/heap.RealmIndexName":                 "clones canonical array-index decimal string (<= 10 bytes)",
	"runtime/engine.ExecutionContext.FillBuiltinGlobal":    "builtin initialization with fixed name",
	"runtime/engine.ExecutionContext.FillBinaryGlobal":     "builtin initialization with fixed name",
	"runtime/engine.ExecutionContext.HostPropKeyValue":     "context-free host API string key conversion",
	"runtime/engine.ExecutionContext.NewFunction":          "context-free host API function creation",
	"builtin.method":                "builtin initialization helper with constant name",
	"builtin.methodWithState":       "builtin initialization helper with constant name",
	"builtin.constant":              "builtin initialization helper with constant name",
	"builtin.constructor":           "builtin initialization helper with constant name",
	"builtin.temporalConstructor":   "builtin initialization helper with constant name",
	"builtin/intl.InitStringLocale": "builtin initialization with constant name",
	"builtin/intl.constructor":      "builtin initialization helper with constant name",
	"builtin/intl.method":           "builtin initialization helper with constant name",
}

// TestUnpolledCallerBoundary verifies that *Unpolled helpers are called only from other *Unpolled
// functions, context-free API paths, builtin initialization, or explicitly allowlisted helpers.
func TestUnpolledCallerBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		usedAllow := map[string]bool{}
		isBuiltinInitPkg := func(path string) bool {
			return path == modulePath+"/internal/builtin" || path == modulePath+"/internal/builtin/intl"
		}
		for i := range prog.pkgs {
			p := &prog.pkgs[i]
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			for _, file := range p.files {
				if p.isValidationFile(file) {
					continue
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					if strings.HasSuffix(fn.Name.Name, "Unpolled") {
						continue
					}
					owner := shortOwner(p, fn)
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						call, ok := n.(*ast.CallExpr)
						if !ok {
							return true
						}
						var id *ast.Ident
						switch fun := ast.Unparen(call.Fun).(type) {
						case *ast.Ident:
							id = fun
						case *ast.SelectorExpr:
							id = fun.Sel
						}
						if id == nil {
							return true
						}
						callee, ok := used(p.info.Uses[id]).(*types.Func)
						if !ok || callee.Pkg() == nil || !strings.HasPrefix(callee.Pkg().Path(), modulePath) {
							return true
						}
						if !strings.HasSuffix(callee.Name(), "Unpolled") {
							return true
						}
						if p.path == modulePath {
							return true
						}
						// Builtin initialization may intern constant literal names via InternUnpolled.
						if isBuiltinInitPkg(p.path) && callee.Name() == "InternUnpolled" && len(call.Args) == 1 {
							if tv, ok := p.info.Types[call.Args[0]]; ok && tv.Value != nil {
								return true
							}
							// Also allow small helper wrappers in builtin/builtin.go and builtin/intl/intl.go
							// that only receive constant literal names from init* functions.
							if strings.HasPrefix(fn.Name.Name, "init") || fn.Name.Name == "addMethod" || fn.Name.Name == "addMethodN" || fn.Name.Name == "addConst" || fn.Name.Name == "defineCtor" || fn.Name.Name == "defineAccessor" || fn.Name.Name == "defineMethod" || fn.Name.Name == "getter" {
								return true
							}
						}
						if unpolledCallerAllowlist[owner] != "" {
							usedAllow[owner] = true
						} else {
							t.Errorf("%v: %s calls %s outside context-free API or builtin initialization", p.fset.Position(call.Pos()), owner, callee.Name())
						}
						return true
					})
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(unpolledCallerAllowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no unpolledCallerAllowlist entry", name)
			}
		}
	})
}

// TestPollingThresholds checks that polling offsets fit on narrow targets.
func TestPollingThresholds(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		for i := range prog.pkgs {
			p := &prog.pkgs[i]
			for _, file := range p.files {
				ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
					switch n := n.(type) {
					case *ast.Ident:
						if n.Name == "nextPoll" {
							if _, ok := p.info.Defs[n].(*types.Var); ok {
								t.Errorf("%v: use poll.Pacer or poll.Ranges instead of nextPoll", p.fset.Position(n.Pos()))
							}
						}
					case *ast.BinaryExpr:
						if n.Op == token.ADD {
							checkPollAddition(t, p, n.X, n.Y, stack)
							checkPollAddition(t, p, n.Y, n.X, stack)
						}
					case *ast.AssignStmt:
						if n.Tok == token.ADD_ASSIGN {
							checkPollAddition(t, p, n.Lhs[0], n.Rhs[0], stack)
						}
					}
					return true
				})
			}
		}
	})
}

func pollOffset(p *checkedPackage, e ast.Expr) bool {
	v := p.info.Types[e].Value
	if v == nil || v.Kind() != constant.Int || constant.Compare(v, token.LSS, constant.MakeInt64(1<<14)) {
		return false
	}
	e = ast.Unparen(e)
	if call, ok := e.(*ast.CallExpr); ok && p.info.Types[call.Fun].IsType() {
		return pollOffset(p, call.Args[0])
	}
	if sel, ok := e.(*ast.SelectorExpr); ok {
		e = sel.Sel
	}
	id, ok := e.(*ast.Ident)
	if !ok {
		return false
	}
	c, ok := p.info.Uses[id].(*types.Const)
	if !ok || c.Pkg() == nil || c.Pkg().Path() != modulePath && !strings.HasPrefix(c.Pkg().Path(), modulePath+"/") {
		return false
	}
	name := strings.ToLower(c.Name())
	return strings.Contains(name, "poll") || strings.Contains(name, "chunk") ||
		strings.HasSuffix(name, "step") || strings.HasSuffix(name, "interval")
}

func checkPollAddition(t *testing.T, p *checkedPackage, x, step ast.Expr, stack []ast.Node) {
	if !pollOffset(p, step) || p.info.Types[x].Value != nil {
		return
	}
	typ, ok := p.info.TypeOf(x).Underlying().(*types.Basic)
	if !ok {
		return
	}
	switch typ.Kind() {
	case types.Int, types.Int32, types.Uint, types.Uint32:
	default:
		return
	}
ancestors:
	for _, parent := range slices.Backward(stack) {
		var cond ast.Expr
		switch n := parent.(type) {
		case *ast.BinaryExpr:
			if n.Op == token.LAND && n.Y.Pos() <= x.Pos() {
				cond = n.X
			}
		case *ast.IfStmt:
			if n.Body.Pos() <= x.Pos() && x.End() <= n.Body.End() {
				cond = n.Cond
			}
		case *ast.ForStmt:
			if n.Body.Pos() <= x.Pos() || n.Post != nil && n.Post.Pos() <= x.Pos() {
				cond = n.Cond
			}
		case *ast.FuncLit:
			break ancestors
		}
		if cond != nil && boundsPollAddition(p, cond, x, step) {
			return
		}
	}
	t.Errorf("%v: %s addition of %s may wrap; use poll.Pacer, poll.Ranges, a subtraction bound or 64-bit arithmetic",
		p.fset.Position(x.Pos()), typ, types.ExprString(step))
}

func boundsPollAddition(p *checkedPackage, cond, x, step ast.Expr) bool {
	b, ok := ast.Unparen(cond).(*ast.BinaryExpr)
	if !ok {
		return false
	}
	if b.Op == token.LAND {
		return boundsPollAddition(p, b.X, x, step) || boundsPollAddition(p, b.Y, x, step)
	}
	if b.Op != token.GTR && b.Op != token.GEQ {
		return false
	}
	diff, ok := ast.Unparen(b.X).(*ast.BinaryExpr)
	if !ok || diff.Op != token.SUB || !samePollIndex(p, diff.Y, x) {
		return false
	}
	limit := p.info.Types[b.Y].Value
	return limit != nil && constant.Compare(limit, token.GEQ, p.info.Types[step].Value)
}

func samePollIndex(p *checkedPackage, a, b ast.Expr) bool {
	switch a := ast.Unparen(a).(type) {
	case *ast.Ident:
		id, ok := ast.Unparen(b).(*ast.Ident)
		return ok && p.info.Uses[a] == p.info.Uses[id]
	case *ast.SelectorExpr:
		sel, ok := ast.Unparen(b).(*ast.SelectorExpr)
		return ok && a.Sel.Name == sel.Sel.Name && samePollIndex(p, a.X, sel.X)
	}
	return false
}
