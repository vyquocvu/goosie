// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package archtest_test

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// shortOwner returns a compact package-qualified name for a function declaration.
func shortOwner(p *checkedPackage, fn *ast.FuncDecl) string {
	f, ok := p.info.Defs[fn.Name].(*types.Func)
	if !ok {
		return fn.Name.Name
	}
	pkg := "ekuma"
	if p.path != modulePath {
		pkg = strings.TrimPrefix(p.path, modulePath+"/")
		pkg = strings.TrimPrefix(pkg, "internal/")
	}
	if r := f.Signature().Recv(); r != nil {
		return pkg + "." + namedType(r.Type()).Obj().Name() + "." + f.Name()
	}
	return pkg + "." + f.Name()
}

func isRuntimeModulePkg(path string) bool {
	if path == modulePath {
		return true
	}
	rel, ok := strings.CutPrefix(path, modulePath+"/")
	if !ok {
		return false
	}
	if rel == "cmd" || strings.HasPrefix(rel, "cmd/") || rel == "internal/jstest" || rel == "internal/icutest" {
		return false
	}
	return true
}

func pollPacerMethods(t *testing.T, prog *program) []*types.Func {
	t.Helper()
	for _, p := range prog.pkgs {
		if p.path != modulePath+"/internal/poll" {
			continue
		}
		tn, ok := p.pkg.Scope().Lookup("Pacer").(*types.TypeName)
		if !ok {
			t.Fatal("poll.Pacer not found")
		}
		named, ok := tn.Type().(*types.Named)
		if !ok {
			t.Fatal("poll.Pacer is not a named type")
		}
		var methods []*types.Func
		for m := range named.Methods() {
			if m.Name() == "Step" || m.Name() == "Steps" {
				methods = append(methods, m)
			}
		}
		if len(methods) != 2 {
			t.Fatalf("expected 2 poll.Pacer methods (Step, Steps), found %d", len(methods))
		}
		return methods
	}
	t.Fatal("internal/poll package not found")
	return nil
}

func isLoopPollingTargetPkg(path string) bool {
	if path == modulePath || path == modulePath+"/intl" {
		return true
	}
	rel, ok := strings.CutPrefix(path, modulePath+"/internal/")
	if !ok {
		return false
	}
	switch rel {
	case "runtime/internal/heap", "runtime/value", "runtime/collection", "runtime/quiet", "runtime/engine", "builtin", "builtin/intl",
		"bytecode", "wtf8", "xstrings", "waiterlist",
		"json", "regexp", "unorm", "numconv", "modulegraph",
		"parser", "compiler", "srcpos", "localetag", "temporal", "datetime":
		return true
	}
	return strings.HasPrefix(rel, "intl/")
}

// TestFrameInvariantBoundary checks that dynamic scopes and generator attachments go through
// the frame methods that clear plainReturn, so fast returns never leave stale state on reused
// frame slots.
func TestFrameInvariantBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		scopesField := prog.field(t, "frame", "scopes")
		genField := prog.field(t, "frame", "gen")

		checkWrites := func(field *types.Var, what string, owners []string) {
			for _, p := range prog.pkgs {
				if !p.isEngine() {
					continue
				}
				for _, file := range p.files {
					for _, decl := range file.Decls {
						fn, ok := decl.(*ast.FuncDecl)
						if !ok || fn.Body == nil {
							continue
						}
						owner := prog.owner(&p, decl, owners)
						allowed := slices.Contains(owners, owner)
						ast.Inspect(fn.Body, func(n ast.Node) bool {
							as, ok := n.(*ast.AssignStmt)
							if !ok {
								return true
							}
							for _, lhs := range as.Lhs {
								sel, ok := ast.Unparen(lhs).(*ast.SelectorExpr)
								if !ok {
									continue
								}
								if p.info.Uses[sel.Sel] == field && !allowed {
									t.Errorf("%v: %s writes %s directly (must use frame helper)", p.fset.Position(sel.Pos()), owner, what)
								}
							}
							return true
						})
					}
				}
			}
		}

		checkWrites(scopesField, "frame.scopes", []string{
			"frame.pushScope",
			"frame.leaveScopes",
			"frame.attachGenerator",
			"agent.pushFrame",
		})
		checkWrites(genField, "frame.gen", []string{
			"frame.attachGenerator",
			"agent.pushFrame",
		})
	})
}

// TestHostContextBoundary checks that hostContext mutations, SetContinuationData calls, and
// hasDetachedGlobal checks inside internal/runtime/engine stay confined to the unified jobEnvelope
// entry points and explicitly allowlisted boundaries.
func TestHostContextBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		hostFields := map[types.Object]string{
			prog.field(t, "hostContext", "continuationData"): "hostContext.continuationData",
			prog.field(t, "hostContext", "enteredRealm"):     "hostContext.enteredRealm",
			prog.field(t, "agent", "hostContext"):            "agent.hostContext",
		}
		setContFuncs := prog.function(t, "agent.SetContinuationData")
		detachedFuncs := prog.function(t, "agent.hasDetachedGlobal")

		writeOwners := []string{
			"agent.SetContinuationData",
			"jobEnvelope.enter",
			"ExecutionContext.enterWithJobs",
			"Script.CallScript",
		}
		setContOwners := []string{
			"jobEnvelope.enter",
		}
		detachedOwners := []string{
			"jobEnvelope.hasDetachedGlobal",
			"ExecutionContext.QueueMicrotask",
			"ExecutionContext.importCall",
		}

		usedWrite := map[string]bool{}
		usedSetCont := map[string]bool{}
		usedDetached := map[string]bool{}

		for _, p := range prog.pkgs {
			if !p.isEngine() {
				continue
			}
			for _, file := range p.files {
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					writeOwner := prog.owner(&p, decl, writeOwners)
					writeAllowed := slices.Contains(writeOwners, writeOwner)
					setContOwner := prog.owner(&p, decl, setContOwners)
					setContAllowed := slices.Contains(setContOwners, setContOwner)
					detachedOwner := prog.owner(&p, decl, detachedOwners)
					detachedAllowed := slices.Contains(detachedOwners, detachedOwner)

					ast.Inspect(fn.Body, func(n ast.Node) bool {
						switch n := n.(type) {
						case *ast.AssignStmt:
							for _, lhs := range n.Lhs {
								sel, ok := ast.Unparen(lhs).(*ast.SelectorExpr)
								if !ok {
									continue
								}
								if what := hostFields[used(p.info.Uses[sel.Sel])]; what != "" {
									if writeAllowed {
										usedWrite[writeOwner] = true
									} else {
										t.Errorf("%v: %s writes %s directly (must use jobEnvelope)", p.fset.Position(sel.Pos()), writeOwner, what)
									}
								}
							}
						case *ast.Ident:
							obj := used(p.info.Uses[n])
							if obj == nil {
								return true
							}
							if slices.Contains(setContFuncs, obj) {
								if setContAllowed {
									usedSetCont[setContOwner] = true
								} else {
									t.Errorf("%v: %s calls agent.SetContinuationData directly (must use jobEnvelope.enter)", p.fset.Position(n.Pos()), setContOwner)
								}
							}
							if slices.Contains(detachedFuncs, obj) {
								if detachedAllowed {
									usedDetached[detachedOwner] = true
								} else {
									t.Errorf("%v: %s calls agent.hasDetachedGlobal directly (must use jobEnvelope.hasDetachedGlobal)", p.fset.Position(n.Pos()), detachedOwner)
								}
							}
						}
						return true
					})
				}
			}
		}

		for _, name := range writeOwners {
			if !usedWrite[name] {
				t.Errorf("%s needs no hostContext write allowlist entry", name)
			}
		}
		for _, name := range setContOwners {
			if !usedSetCont[name] {
				t.Errorf("%s needs no agent.SetContinuationData allowlist entry", name)
			}
		}
		for _, name := range detachedOwners {
			if !usedDetached[name] {
				t.Errorf("%s needs no agent.hasDetachedGlobal allowlist entry", name)
			}
		}
	})
}

// pinnedGlobalSlotsUsers lists the functions that handle pending built-in globals.
var pinnedGlobalSlotsUsers = map[string]string{
	"runtime/engine.ExecutionContext.QueryOwnProperty":  "resolves pending built-in globals",
	"runtime/engine.ExecutionContext.getOwnProperty":    "resolves pending built-in globals",
	"runtime/engine.ExecutionContext.HasOwnProperty":    "checks pending built-in globals",
	"runtime/engine.ExecutionContext.getProp":           "resolves pending built-in globals on lookup",
	"runtime/engine.ExecutionContext.DeleteProp":        "clears pending built-in globals on delete",
	"runtime/engine.ExecutionContext.OwnKeys":           "includes pending built-in globals in own keys",
	"runtime/engine.ExecutionContext.PreventExtensions": "accounts for pending built-in globals",
}

// TestObjectExoticGuardBoundary restricts HasGlobalSlots to pending-global resolution.
func TestObjectExoticGuardBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		globalSlots := prog.function(t, "ObjectHasGlobalSlots")
		usedAllow := map[string]bool{}
		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) || p.path == storagePath {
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
						id, ok := n.(*ast.Ident)
						if !ok || !slices.Contains(globalSlots, used(p.info.Uses[id])) {
							return true
						}
						if pinnedGlobalSlotsUsers[owner] != "" {
							usedAllow[owner] = true
						} else {
							t.Errorf("%v: %s inspects global slots outside pending-global resolution", p.fset.Position(id.Pos()), owner)
						}
						return true
					})
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(pinnedGlobalSlotsUsers)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no pinnedGlobalSlotsUsers entry", name)
			}
		}
	})
}

// TestCompleteCacheMutations checks that individual fields of heap.CacheEntry and
// heap.GlobalCache are never mutated piecemeal outside CacheEntry.setInstanceShape
// (which only updates holder and next on CacheOwn) and FuncProto.CorruptCaches, and that
// every *CacheEntry / *GlobalCache dereference write assigns a complete composite literal.
func TestCompleteCacheMutations(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		cacheEntryType := prog.typ(t, "CacheEntry")
		globalCacheType := prog.typ(t, "GlobalCache")

		cacheFields := map[types.Object]string{}
		addStructFields := func(named *types.Named, typeName string) {
			st, ok := named.Underlying().(*types.Struct)
			if !ok {
				t.Fatalf("%s is not a struct", typeName)
			}
			for f := range st.Fields() {
				cacheFields[f] = typeName + "." + f.Name()
			}
		}
		addStructFields(cacheEntryType, "CacheEntry")
		addStructFields(globalCacheType, "GlobalCache")

		usedAllow := map[string]bool{}
		for _, p := range prog.pkgs {
			for _, file := range p.files {
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					owner := shortOwner(&p, fn)
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						switch n := n.(type) {
						case *ast.IncDecStmt:
							if sel, ok := ast.Unparen(n.X).(*ast.SelectorExpr); ok {
								if what := cacheFields[used(p.info.Uses[sel.Sel])]; what != "" {
									t.Errorf("%v: %s mutates %s via %s (must assign a complete struct literal)", p.fset.Position(sel.Pos()), owner, what, n.Tok)
								}
							}
						case *ast.AssignStmt:
							for i, lhs := range n.Lhs {
								switch lhs := ast.Unparen(lhs).(type) {
								case *ast.SelectorExpr:
									what := cacheFields[used(p.info.Uses[lhs.Sel])]
									if what == "" {
										continue
									}
									switch owner {
									case "runtime/internal/heap.CacheEntry.setInstanceShape":
										if what == "CacheEntry.holder" || what == "CacheEntry.next" {
											usedAllow[owner] = true
											continue
										}
									case "runtime/internal/heap.FuncProto.CorruptCaches":
										usedAllow[owner] = true
										continue
									}
									t.Errorf("%v: %s mutates %s directly (must assign a complete struct literal)", p.fset.Position(lhs.Pos()), owner, what)
								case *ast.StarExpr:
									typ := p.info.TypeOf(lhs)
									if typ == nil || (!types.Identical(typ, cacheEntryType) && !types.Identical(typ, globalCacheType)) {
										continue
									}
									if n.Tok != token.ASSIGN || i >= len(n.Rhs) {
										t.Errorf("%v: %s writes *%s without a complete struct literal", p.fset.Position(lhs.Pos()), owner, typ)
										continue
									}
									lit, ok := ast.Unparen(n.Rhs[i]).(*ast.CompositeLit)
									if !ok || !types.Identical(p.info.TypeOf(lit), typ) {
										t.Errorf("%v: %s writes *%s with %T instead of a complete struct literal", p.fset.Position(lhs.Pos()), owner, typ, n.Rhs[i])
									}
								}
							}
						}
						return true
					})
				}
			}
		}

		for _, name := range []string{"runtime/internal/heap.CacheEntry.setInstanceShape", "runtime/internal/heap.FuncProto.CorruptCaches"} {
			if !usedAllow[name] {
				t.Errorf("%s needs no cache-mutation allowlist entry", name)
			}
		}
	})
}

// TestBytecodeInstrRewriteBoundary checks that non-test code in internal/compiler and
// internal/bytecode never mutates bytecode.Instr.Op directly, requiring whole-struct
// replacement so Flags, FuseNext, and FuseCompound cannot be left stale.
func TestBytecodeInstrRewriteBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		var instrOpField *types.Var
		for _, p := range prog.pkgs {
			if p.path != modulePath+"/internal/bytecode" {
				continue
			}
			obj := p.pkg.Scope().Lookup("Instr")
			if obj == nil {
				t.Fatal("bytecode.Instr not found")
			}
			st, ok := obj.Type().Underlying().(*types.Struct)
			if !ok {
				t.Fatal("bytecode.Instr is not a struct")
			}
			for f := range st.Fields() {
				if f.Name() == "Op" {
					instrOpField = f
					break
				}
			}
		}
		if instrOpField == nil {
			t.Fatal("bytecode.Instr.Op not found")
		}

		for _, p := range prog.pkgs {
			if p.path != modulePath+"/internal/compiler" && p.path != modulePath+"/internal/bytecode" {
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
						as, ok := n.(*ast.AssignStmt)
						if !ok {
							return true
						}
						for _, lhs := range as.Lhs {
							sel, ok := ast.Unparen(lhs).(*ast.SelectorExpr)
							if !ok {
								continue
							}
							if used(p.info.Uses[sel.Sel]) == instrOpField {
								t.Errorf("%v: %s mutates bytecode.Instr.Op directly (must replace whole bytecode.Instr via rewriteInstr)", p.fset.Position(sel.Pos()), owner)
							}
						}
						return true
					})
				}
			}
		}
	})
}

// TestObjectFlagShapeBoundary checks that mutations to heap.Object's flags and pinned
// fields stay confined to an explicit allowlist of internal/runtime/internal/heap constructors and
// transition helpers, with tight per-flag allowlists for objIsProto, objNotExtensible,
// and pinnedGlobalSlots.
func TestObjectFlagShapeBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		flagsField := prog.field(t, "Object", "flags")
		pinnedField := prog.field(t, "Object", "pinned")

		var storagePkg *types.Package
		for _, p := range prog.pkgs {
			if p.path == storagePath {
				storagePkg = p.pkg
				break
			}
		}
		if storagePkg == nil {
			t.Fatal("internal/runtime/internal/heap package not found")
		}
		lookupConst := func(name string) types.Object {
			obj := storagePkg.Scope().Lookup(name)
			if obj == nil {
				t.Fatalf("runtime/internal/heap.%s not found", name)
			}
			return obj
		}
		capabilityConsts := map[types.Object]string{
			lookupConst("objIsProto"):        "objIsProto",
			lookupConst("objNotExtensible"):  "objNotExtensible",
			lookupConst("pinnedGlobalSlots"): "pinnedGlobalSlots",
		}
		capabilityAllow := map[string]map[string]bool{
			"objIsProto": {
				"runtime/internal/heap.Space.markPrototype": true,
			},
			"objNotExtensible": {
				"runtime/internal/heap.ObjectMakeNonExtensible": true,
				"runtime/internal/heap.ObjectSealOrFreezePlain": true,
				"runtime/internal/heap.RealmNewTemplateArray":   true,
			},
			"pinnedGlobalSlots": {
				"runtime/internal/heap.NewGlobalObject": true,
			},
		}

		allow := map[string]bool{
			"runtime/internal/heap.NewClosure":                                true,
			"runtime/internal/heap.NewGlobalObject":                           true,
			"runtime/internal/heap.NewInstance":                               true,
			"runtime/internal/heap.NewObjectLit":                              true,
			"runtime/internal/heap.newObjectWithStorage":                      true,
			"runtime/internal/heap.NewSimpleInstance":                         true,
			"runtime/internal/heap.newTailObjectWithStorage":                  true,
			"runtime/internal/heap.ObjectExtendExclusive":                     true,
			"runtime/internal/heap.ObjectExtendExclusiveJoined":               true,
			"runtime/internal/heap.ObjectExtendDequeExclusive":                true,
			"runtime/internal/heap.ObjectExtendDequeExclusiveASCII":           true,
			"runtime/internal/heap.ObjectExtendDequeExclusiveJoined":          true,
			"runtime/internal/heap.ObjectFreezeLength":                        true,
			"runtime/internal/heap.ObjectMakeNonExtensible":                   true,
			"runtime/internal/heap.ObjectMarkExclusive":                       true,
			"runtime/internal/heap.ObjectMoveElemsTo":                         true,
			"runtime/internal/heap.ObjectSealOrFreezePlain":                   true,
			"runtime/internal/heap.ObjectShare":                               true,
			"runtime/internal/heap.ObjectStartMaterialized":                   true,
			"runtime/internal/heap.Object.appendNum":                          true,
			"runtime/internal/heap.ObjectCacheASCII":                          true,
			"runtime/internal/heap.Object.cacheStringLength":                  true,
			"runtime/internal/heap.RealmNewConcatenatedBuilderString":         true,
			"runtime/internal/heap.RealmPart.newConcatenatedString":           true,
			"runtime/internal/heap.Object.cacheASCIILazy":                     true,
			"runtime/internal/heap.Object.copySharedElems":                    true,
			"runtime/internal/heap.Object.extendExclusive":                    true,
			"runtime/internal/heap.Object.initCombinedElemsAndSlots":          true,
			"runtime/internal/heap.Object.leaveElems":                         true,
			"runtime/internal/heap.Object.leaveSlots":                         true,
			"runtime/internal/heap.Object.newTail":                            true,
			"runtime/internal/heap.Object.packInts":                           true,
			"runtime/internal/heap.Object.packNums":                           true,
			"runtime/internal/heap.Object.setBoxedElems":                      true,
			"runtime/internal/heap.Object.setSharedNums":                      true,
			"runtime/internal/heap.Object.widenIntsToNums":                    true,
			"runtime/internal/heap.PropertyObject.initExotic":                 true,
			"runtime/internal/heap.PropertyObject.initFunction":               true,
			"runtime/internal/heap.PropertyObject.initMaterializedFunction":   true,
			"runtime/internal/heap.RealmAddIndex":                             true,
			"runtime/internal/heap.RealmAddMappedElement":                     true,
			"runtime/internal/heap.RealmCloneOrdinaryObject":                  true,
			"runtime/internal/heap.RealmExtendTailASCII":                      true,
			"runtime/internal/heap.RealmMaterialize":                          true,
			"runtime/internal/heap.RealmNewArgumentsObject":                   true,
			"runtime/internal/heap.RealmPart.NewArrayWithRoom":                true,
			"runtime/internal/heap.RealmPart.NewBuilderString":                true,
			"runtime/internal/heap.RealmNewMatchResultStorage":                true,
			"runtime/internal/heap.RealmPart.NewObjectFromPropertiesUnpolled": true,
			"runtime/internal/heap.RealmNewOrdinaryObjectWithTailRoom":        true,
			"runtime/internal/heap.RealmPart.newOwnedASCIIString":             true,
			"runtime/internal/heap.RealmPart.NewOwnedString":                  true,
			"runtime/internal/heap.RealmPart.NewStringBuilder":                true,
			"runtime/internal/heap.RealmNewTemplateArray":                     true,
			"runtime/internal/heap.RealmReplaceOwn":                           true,
			"runtime/internal/heap.RealmShiftSparseElements":                  true,
			"runtime/internal/heap.RealmPart.SliceString":                     true,
			"runtime/internal/heap.RealmPart.Substring":                       true,
			"runtime/internal/heap.RealmPart.densify":                         true,
			"runtime/internal/heap.RealmPart.sparsifyElems":                   true,
			"runtime/internal/heap.RealmPart.substringASCII":                  true,
			"runtime/internal/heap.Shape.checkExtraSlots":                     true,
			"runtime/internal/heap.SpaceEndLazy":                              true,
			"runtime/internal/heap.SpaceEndLazyPrototype":                     true,
			"runtime/internal/heap.SpaceInitMissHolder":                       true,
			"runtime/internal/heap.SpaceMarkLazyPrototype":                    true,
			"runtime/internal/heap.Space.markPrototype":                       true,
			"runtime/internal/heap.ValueAccumulateBigInt":                     true,
			"runtime/internal/heap.promoteReverseFill":                        true,
			"runtime/internal/heap.stringTable.keepLargeHash":                 true,
			"runtime/internal/heap.stringTable.keep":                          true,
		}
		usedAllow := map[string]bool{}
		usedCap := map[string]map[string]bool{}

		for _, p := range prog.pkgs {
			for _, file := range p.files {
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					owner := shortOwner(&p, fn)
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						as, ok := n.(*ast.AssignStmt)
						if !ok {
							return true
						}
						for i, lhs := range as.Lhs {
							sel, ok := ast.Unparen(lhs).(*ast.SelectorExpr)
							if !ok {
								continue
							}
							obj := used(p.info.Uses[sel.Sel])
							if obj != flagsField && obj != pinnedField {
								continue
							}
							if allow[owner] {
								usedAllow[owner] = true
							} else {
								t.Errorf("%v: %s mutates Object.%s outside the storage flag/pinned boundary allowlist", p.fset.Position(sel.Pos()), owner, sel.Sel.Name)
							}
							if i < len(as.Rhs) {
								ast.Inspect(as.Rhs[i], func(rn ast.Node) bool {
									id, ok := rn.(*ast.Ident)
									if !ok {
										return true
									}
									if capName := capabilityConsts[used(p.info.Uses[id])]; capName != "" {
										if capabilityAllow[capName][owner] {
											if usedCap[capName] == nil {
												usedCap[capName] = map[string]bool{}
											}
											usedCap[capName][owner] = true
										} else {
											t.Errorf("%v: %s mutates Object.%s with %s outside its allowlist", p.fset.Position(id.Pos()), owner, sel.Sel.Name, capName)
										}
									}
									return true
								})
							}
						}
						return true
					})
				}
			}
		}

		for _, name := range slices.Sorted(maps.Keys(allow)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no Object.flags/pinned allowlist entry", name)
			}
		}
		for _, capName := range slices.Sorted(maps.Keys(capabilityAllow)) {
			for _, owner := range slices.Sorted(maps.Keys(capabilityAllow[capName])) {
				if !usedCap[capName][owner] {
					t.Errorf("%s needs no %s allowlist entry", owner, capName)
				}
			}
		}
	})
}

func TestHostCallbackTrampolineBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {

		var ekumaPkg *checkedPackage
		var enginePkg *checkedPackage
		for i := range prog.pkgs {
			switch prog.pkgs[i].path {
			case modulePath:
				ekumaPkg = &prog.pkgs[i]
			case modulePath + "/internal/runtime/engine":
				enginePkg = &prog.pkgs[i]
			}
		}
		if ekumaPkg == nil || enginePkg == nil {
			t.Fatalf("missing packages: ekuma=%v engine=%v", ekumaPkg != nil, enginePkg != nil)
		}

		exprObj := func(expr ast.Expr) types.Object {
			switch e := ast.Unparen(expr).(type) {
			case *ast.Ident:
				return ekumaPkg.info.Uses[e]
			case *ast.SelectorExpr:
				return ekumaPkg.info.Uses[e.Sel]
			}
			return nil
		}

		vmTypeObj, ok := ekumaPkg.pkg.Scope().Lookup("VM").(*types.TypeName)
		if !ok {
			t.Fatal("ekuma.VM not found")
		}
		vmNamed, ok := vmTypeObj.Type().(*types.Named)
		if !ok {
			t.Fatal("ekuma.VM is not a named type")
		}
		var callHostFn *types.Func
		for m := range vmNamed.Methods() {
			if m.Name() == "callHost" {
				callHostFn = m.Origin()
				break
			}
		}
		if callHostFn == nil {
			t.Fatal("(*ekuma.VM).callHost not found")
		}

		registerNativeFn, ok := enginePkg.pkg.Scope().Lookup("RegisterNative").(*types.Func)
		if !ok {
			t.Fatal("runtime/engine.RegisterNative not found")
		}
		registerNativeFn = registerNativeFn.Origin()

		funcDecls := map[*types.Func]*ast.FuncDecl{}
		for _, file := range ekumaPkg.files {
			if strings.HasSuffix(ekumaPkg.fset.Position(file.Pos()).Filename, "_test.go") {
				continue
			}
			for _, decl := range file.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				if fn, ok := ekumaPkg.info.Defs[fd.Name].(*types.Func); ok {
					funcDecls[fn.Origin()] = fd
				}
			}
		}

		bodyCallsCallHost := func(body *ast.BlockStmt) bool {
			found := false
			ast.Inspect(body, func(n ast.Node) bool {
				if found {
					return false
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if fn, ok := used(exprObj(call.Fun)).(*types.Func); ok && fn == callHostFn {
					found = true
					return false
				}
				return true
			})
			return found
		}

		nonCallbackSetters := map[string]bool{
			"SetAgentCanSuspend":  true,
			"SetContinuationData": true,
			"SetDefaultLocale":    true,
			"SetDefaultTimeZone":  true,
		}
		usedNonCallback := map[string]bool{}
		var checkedSites int

		for _, file := range ekumaPkg.files {
			if strings.HasSuffix(ekumaPkg.fset.Position(file.Pos()).Filename, "_test.go") {
				continue
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				fn, ok := used(exprObj(call.Fun)).(*types.Func)
				if !ok || fn.Pkg() == nil || fn.Pkg().Path() != modulePath+"/internal/runtime/engine" {
					return true
				}

				if fn == registerNativeFn {
					if len(call.Args) != 1 {
						return true
					}
					checkedSites++
					argObj, ok := used(exprObj(call.Args[0])).(*types.Func)
					if !ok {
						t.Errorf("%v: engine.RegisterNative argument must reference a named function routing through (*VM).callHost", ekumaPkg.fset.Position(call.Pos()))
						return true
					}
					fd := funcDecls[argObj]
					if fd == nil || !bodyCallsCallHost(fd.Body) {
						t.Errorf("%v: native callback %s must invoke (*VM).callHost", ekumaPkg.fset.Position(call.Pos()), argObj.Name())
					}
					return true
				}

				recv := fn.Signature().Recv()
				if recv == nil || !strings.HasPrefix(fn.Name(), "Set") {
					return true
				}
				recvNamed := namedType(recv.Type())
				if recvNamed == nil || (recvNamed.Obj().Name() != "agent" && recvNamed.Obj().Name() != "Host") {
					return true
				}
				if nonCallbackSetters[fn.Name()] {
					usedNonCallback[fn.Name()] = true
					return true
				}
				if len(call.Args) == 0 {
					return true
				}
				arg := ast.Unparen(call.Args[0])
				if id, ok := arg.(*ast.Ident); ok && id.Name == "nil" {
					return true
				}

				checkedSites++
				switch a := arg.(type) {
				case *ast.FuncLit:
					if !bodyCallsCallHost(a.Body) {
						t.Errorf("%v: %s callback literal must invoke (*VM).callHost", ekumaPkg.fset.Position(call.Pos()), fn.Name())
					}
				default:
					if argFn, ok := used(exprObj(a)).(*types.Func); ok {
						fd := funcDecls[argFn]
						if fd == nil || !bodyCallsCallHost(fd.Body) {
							t.Errorf("%v: %s callback %s must invoke (*VM).callHost", ekumaPkg.fset.Position(call.Pos()), fn.Name(), argFn.Name())
						}
						return true
					}
					paramIface, ok := fn.Signature().Params().At(0).Type().Underlying().(*types.Interface)
					if !ok || paramIface.NumMethods() == 0 {
						t.Errorf("%v: %s callback registration must route through (*VM).callHost", ekumaPkg.fset.Position(call.Pos()), fn.Name())
						return true
					}
					argType := ekumaPkg.info.TypeOf(a)
					argNamed := namedType(argType)
					if argNamed == nil {
						t.Errorf("%v: %s interface callback must be a named wrapper type routing through (*VM).callHost", ekumaPkg.fset.Position(call.Pos()), fn.Name())
						return true
					}
					for im := range paramIface.Methods() {
						sel, _, _ := types.LookupFieldOrMethod(argType, true, ekumaPkg.pkg, im.Name())
						implFn, ok := sel.(*types.Func)
						if !ok {
							t.Errorf("%v: %s wrapper %s missing method %s", ekumaPkg.fset.Position(call.Pos()), fn.Name(), argNamed.Obj().Name(), im.Name())
							continue
						}
						fd := funcDecls[implFn.Origin()]
						if fd == nil || !bodyCallsCallHost(fd.Body) {
							t.Errorf("%v: %s wrapper method %s.%s must invoke (*VM).callHost", ekumaPkg.fset.Position(call.Pos()), fn.Name(), argNamed.Obj().Name(), im.Name())
						}
					}
				}
				return true
			})
		}

		if checkedSites < 6 {
			t.Errorf("checked %d host callback registration sites, want at least 6", checkedSites)
		}
		for _, name := range slices.Sorted(maps.Keys(nonCallbackSetters)) {
			if !usedNonCallback[name] {
				t.Errorf("%s needs no non-callback setter allowlist entry", name)
			}
		}
	})
}

// TestModuleRealmOwnershipBoundary checks that long-lived cached objects and capabilities on
// Module (namespace, deferredNamespace, meta, topLevelCapability)
// are only written by their owning helpers and are always constructed in the owning module's own
// realm (ref.realm.context), never an arbitrary caller ExecutionContext.
func TestModuleRealmOwnershipBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		executionContext := prog.typ(t, "ExecutionContext")
		realmContextField := prog.field(t, "realm", "context")
		refRealmField := prog.field(t, "scriptOrModule", "realm")
		moduleRefField := prog.field(t, "Module", "ref")

		type fieldRule struct {
			field  *types.Var
			what   string
			owners []string
		}
		rules := []fieldRule{
			{
				field:  prog.field(t, "Module", "namespace"),
				what:   "Module.namespace",
				owners: []string{"runtime/engine.Module.getNamespace"},
			},
			{
				field:  prog.field(t, "Module", "deferredNamespace"),
				what:   "Module.deferredNamespace",
				owners: []string{"runtime/engine.Module.getDeferredNamespace"},
			},
			{
				field:  prog.field(t, "Module", "meta"),
				what:   "Module.meta",
				owners: []string{"runtime/engine.ExecutionContext.importMeta"},
			},
			{
				field:  prog.field(t, "Module", "topLevelCapability"),
				what:   "Module.topLevelCapability",
				owners: []string{"runtime/engine.Module.evaluationPromise"},
			},
		}

		// isModuleRealmContext reports whether expr directly selects <mod>.ref.realm.context
		// (or &<mod>.ref.realm.context).
		isModuleRealmContext := func(p *checkedPackage, expr ast.Expr) bool {
			expr = ast.Unparen(expr)
			if u, ok := expr.(*ast.UnaryExpr); ok && u.Op == token.AND {
				expr = ast.Unparen(u.X)
			}
			selCtx, ok := expr.(*ast.SelectorExpr)
			if !ok || p.info.Uses[selCtx.Sel] != realmContextField {
				return false
			}
			selRealm, ok := ast.Unparen(selCtx.X).(*ast.SelectorExpr)
			if !ok || p.info.Uses[selRealm.Sel] != refRealmField {
				return false
			}
			selRef, ok := ast.Unparen(selRealm.X).(*ast.SelectorExpr)
			if !ok || p.info.Uses[selRef.Sel] != moduleRefField {
				return false
			}
			return true
		}

		// Helpers that construct cached namespaces and capabilities must take no *ExecutionContext
		// parameter so they cannot accidentally allocate in a caller's realm.
		contextFreeConstructors := map[string]bool{
			"runtime/engine.Module.getNamespace":         false,
			"runtime/engine.Module.getDeferredNamespace": false,
			"runtime/engine.Module.newNamespace":         false,
			"runtime/engine.Module.evaluationPromise":    false,
		}
		mustReferenceRealmContext := map[string]bool{
			"runtime/engine.Module.newNamespace":      false,
			"runtime/engine.Module.evaluationPromise": false,
		}

		used := make([]map[string]bool, len(rules))
		for i := range rules {
			used[i] = map[string]bool{}
		}
		var metaAssignChecked bool

		for _, p := range prog.pkgs {
			if !p.isEngine() {
				continue
			}
			for _, file := range p.files {
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					owner := shortOwner(&p, fn)
					if _, tracked := contextFreeConstructors[owner]; tracked {
						contextFreeConstructors[owner] = true
						fObj, _ := p.info.Defs[fn.Name].(*types.Func)
						if fObj != nil {
							sig := fObj.Signature()
							if r := sig.Recv(); r != nil && isType(r.Type(), executionContext) {
								t.Errorf("%v: %s must not take an ExecutionContext receiver", p.fset.Position(fn.Pos()), owner)
							}
							for v := range sig.Params().Variables() {
								if isType(v.Type(), executionContext) {
									t.Errorf("%v: %s must not take an ExecutionContext parameter %s", p.fset.Position(fn.Pos()), owner, v.Name())
								}
							}
						}
					}

					// Track local variables initialized directly from <mod>.ref.realm.context.
					realmCtxVars := map[types.Object]bool{}
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						switch n := n.(type) {
						case *ast.SelectorExpr:
							if _, tracked := mustReferenceRealmContext[owner]; tracked && isModuleRealmContext(&p, n) {
								mustReferenceRealmContext[owner] = true
							}
						case *ast.AssignStmt:
							if n.Tok == token.DEFINE && len(n.Lhs) == len(n.Rhs) {
								for i, lhs := range n.Lhs {
									if id, ok := ast.Unparen(lhs).(*ast.Ident); ok && isModuleRealmContext(&p, n.Rhs[i]) {
										if def := p.info.Defs[id]; def != nil {
											realmCtxVars[def] = true
										}
									}
								}
							}
							for i, lhs := range n.Lhs {
								sel, ok := ast.Unparen(lhs).(*ast.SelectorExpr)
								if !ok {
									continue
								}
								fieldObj := p.info.Uses[sel.Sel]
								for ri, r := range rules {
									if fieldObj != r.field {
										continue
									}
									if slices.Contains(r.owners, owner) {
										used[ri][owner] = true
									} else {
										t.Errorf("%v: %s writes %s directly (must use module realm owner)", p.fset.Position(sel.Pos()), owner, r.what)
									}
									// For Module.meta, verify the RHS constructs the object via the module's own realm context.
									if r.what == "Module.meta" && i < len(n.Rhs) {
										metaAssignChecked = true
										call, ok := ast.Unparen(n.Rhs[i]).(*ast.CallExpr)
										if !ok {
											t.Errorf("%v: %s assigns Module.meta from non-call expression", p.fset.Position(n.Rhs[i].Pos()), owner)
											continue
										}
										callSel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
										if !ok {
											t.Errorf("%v: %s assigns Module.meta from non-method call", p.fset.Position(call.Pos()), owner)
											continue
										}
										recv := ast.Unparen(callSel.X)
										recvOK := isModuleRealmContext(&p, recv)
										if !recvOK {
											if id, ok := recv.(*ast.Ident); ok {
												recvOK = realmCtxVars[p.info.Uses[id]]
											}
										}
										if !recvOK {
											t.Errorf("%v: %s must construct Module.meta using m.ref.realm.context, not caller context", p.fset.Position(call.Pos()), owner)
										}
									}
								}
							}
						}
						return true
					})
				}
			}
		}

		for ri, r := range rules {
			for _, owner := range r.owners {
				if !used[ri][owner] {
					t.Errorf("%s needs no %s write allowlist entry", owner, r.what)
				}
			}
		}
		for name, seen := range contextFreeConstructors {
			if !seen {
				t.Errorf("expected context-free constructor %s was not found", name)
			}
		}
		for name, seen := range mustReferenceRealmContext {
			if !seen {
				t.Errorf("expected %s to reference module ref.realm.context", name)
			}
		}
		if !metaAssignChecked {
			t.Error("expected Module.meta assignment was not found")
		}
	})
}

// TestCompilerImportBoundary enforces that internal/compiler does not depend (directly or
// transitively) on internal/runtime/internal/heap or internal/runtime/engine.
func TestCompilerImportBoundary(t *testing.T) {
	t.Parallel()
	const compilerPath = modulePath + "/internal/compiler"
	forbidden := map[string]bool{
		storagePath: true,
		enginePath:  true,
	}
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		var compilerPkg *types.Package
		for i := range prog.pkgs {
			if prog.pkgs[i].path == compilerPath {
				compilerPkg = prog.pkgs[i].pkg
				break
			}
		}
		if compilerPkg == nil {
			t.Fatalf("package %s not found", compilerPath)
		}
		visited := map[*types.Package]bool{}
		var walk func(pkg *types.Package)
		walk = func(pkg *types.Package) {
			for _, imp := range pkg.Imports() {
				if visited[imp] {
					continue
				}
				visited[imp] = true
				if forbidden[imp.Path()] {
					t.Errorf("%s imports forbidden package %s (via %s)", compilerPath, imp.Path(), pkg.Path())
				}
				walk(imp)
			}
		}
		walk(compilerPkg)
	})
}

// TestHostEntryPoisonBoundary checks that only VM lifecycle helpers discard agents, that every
// exported entry point that can receive foreign VM values routes through a boundary.go entry
// gate, and that every host callback returning values that can carry a foreign VM routes
// through a callback-return gate.
func TestHostEntryPoisonBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		var ekumaPkg *checkedPackage
		for i := range prog.pkgs {
			if prog.pkgs[i].path == modulePath {
				ekumaPkg = &prog.pkgs[i]
				break
			}
		}
		if ekumaPkg == nil {
			t.Fatal("package ekuma not found")
		}

		exprObj := func(expr ast.Expr) types.Object {
			switch e := ast.Unparen(expr).(type) {
			case *ast.Ident:
				return ekumaPkg.info.Uses[e]
			case *ast.SelectorExpr:
				return ekumaPkg.info.Uses[e.Sel]
			}
			return nil
		}

		fileBase := func(pos token.Pos) string {
			return filepath.Base(ekumaPkg.fset.Position(pos).Filename)
		}

		lookupNamed := func(name string) *types.Named {
			tn, ok := ekumaPkg.pkg.Scope().Lookup(name).(*types.TypeName)
			if !ok {
				t.Fatalf("ekuma.%s not found", name)
			}
			named, ok := tn.Type().(*types.Named)
			if !ok {
				t.Fatalf("ekuma.%s is not a named type", name)
			}
			return named
		}
		lookupFunc := func(name string) *types.Func {
			fn, ok := ekumaPkg.pkg.Scope().Lookup(name).(*types.Func)
			if !ok {
				t.Fatalf("ekuma.%s not found", name)
			}
			return fn.Origin()
		}
		lookupMethod := func(named *types.Named, name string) *types.Func {
			for m := range named.Methods() {
				if m.Name() == name {
					return m.Origin()
				}
			}
			t.Fatalf("ekuma.%s.%s not found", named.Obj().Name(), name)
			return nil
		}

		vmNamed := lookupNamed("VM")
		valueNamed := lookupNamed("Value")
		moduleNamed := lookupNamed("Module")
		errorType := types.Universe.Lookup("error").Type()

		callHostFn := lookupMethod(vmNamed, "callHost")
		discardFuncs := prog.function(t, "agent.Discard")

		entryGates := map[*types.Func]bool{
			lookupFunc("enterValueOf"):        true,
			lookupFunc("enterSyncValue"):      true,
			lookupFunc("enterSyncValueMap"):   true,
			lookupFunc("enterPromiseSettle"):  true,
			lookupMethod(valueNamed, "runOp"): true,
		}
		returnGates := map[*types.Func]bool{
			lookupMethod(vmNamed, "acceptHostResult"):   true,
			lookupMethod(vmNamed, "acceptLoadedModule"): true,
			lookupMethod(vmNamed, "acceptImportMeta"):   true,
		}

		// Collect non-test declarations and build package-local call graph.
		funcDecls := map[*types.Func]*ast.FuncDecl{}
		funcFiles := map[*types.Func]string{}
		callGraph := map[*types.Func][]*types.Func{}

		for _, file := range ekumaPkg.files {
			if strings.HasSuffix(ekumaPkg.fset.Position(file.Pos()).Filename, "_test.go") {
				continue
			}
			base := fileBase(file.Pos())
			for _, decl := range file.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				fObj, ok := ekumaPkg.info.Defs[fd.Name].(*types.Func)
				if !ok {
					continue
				}
				orig := fObj.Origin()
				funcDecls[orig] = fd
				funcFiles[orig] = base
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					if callee, ok := used(exprObj(call.Fun)).(*types.Func); ok && callee.Pkg() == ekumaPkg.pkg {
						callGraph[orig] = append(callGraph[orig], callee.Origin())
					}
					return true
				})
			}
		}

		for gate := range entryGates {
			if funcFiles[gate] != "boundary.go" {
				t.Errorf("entry gate %s must be declared in boundary.go, found in %q", gate.FullName(), funcFiles[gate])
			}
		}
		for gate := range returnGates {
			if funcFiles[gate] != "boundary.go" {
				t.Errorf("return gate %s must be declared in boundary.go, found in %q", gate.FullName(), funcFiles[gate])
			}
		}

		// 1. Poisoning & Discard confinement in package ekuma.
		discardAllow := map[string]bool{
			"ekuma.VM.checkReentry":   true,
			"ekuma.VM.initIfNeeded":   true,
			"ekuma.VM.run":            true,
			"ekuma.VM.cancel":         true,
			"ekuma.VM.operationError": true,
			"ekuma.pollContext":       true,
		}
		usedDiscard := map[string]bool{}

		for _, fd := range funcDecls {
			owner := shortOwner(ekumaPkg, fd)
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				callee, ok := used(exprObj(call.Fun)).(*types.Func)
				if !ok {
					return true
				}
				if slices.Contains(discardFuncs, types.Object(callee)) {
					if discardAllow[owner] {
						usedDiscard[owner] = true
					} else {
						t.Errorf("%v: %s calls Host.Discard outside the allowlist", ekumaPkg.fset.Position(call.Pos()), owner)
					}
				}
				return true
			})
		}

		for _, name := range slices.Sorted(maps.Keys(discardAllow)) {
			if !usedDiscard[name] {
				t.Errorf("%s needs no Host.Discard allowlist entry", name)
			}
		}

		// Type predicate for values that can carry a foreign VM handle.
		var canCarryForeignVM func(t types.Type, seen map[types.Type]bool) bool
		canCarryForeignVM = func(t types.Type, seen map[types.Type]bool) bool {
			if t == nil {
				return false
			}
			if types.Identical(t, errorType) {
				return true
			}
			if named := namedType(t); named != nil {
				if named == valueNamed || named == moduleNamed {
					return true
				}
			}
			switch u := t.Underlying().(type) {
			case *types.Interface:
				return u.NumMethods() == 0
			case *types.Pointer:
				return canCarryForeignVM(u.Elem(), seen)
			case *types.Slice:
				return canCarryForeignVM(u.Elem(), seen)
			case *types.Array:
				return canCarryForeignVM(u.Elem(), seen)
			case *types.Map:
				return canCarryForeignVM(u.Key(), seen) || canCarryForeignVM(u.Elem(), seen)
			case *types.Struct:
				if named, ok := t.(*types.Named); ok && named.Obj().Pkg() != ekumaPkg.pkg {
					return false
				}
				if seen[t] {
					return false
				}
				seen[t] = true
				for f := range u.Fields() {
					if canCarryForeignVM(f.Type(), seen) {
						return true
					}
				}
				return false
			case *types.Signature:
				return false
			}
			return false
		}

		isContextType := func(t types.Type) bool {
			named := namedType(t)
			return named != nil && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "context" && named.Obj().Name() == "Context"
		}

		reachesAnyGate := func(start *types.Func, gates map[*types.Func]bool) bool {
			visited := map[*types.Func]bool{start: true}
			queue := []*types.Func{start}
			for len(queue) > 0 {
				cur := queue[0]
				queue = queue[1:]
				if gates[cur] {
					return true
				}
				for _, next := range callGraph[cur] {
					if !visited[next] {
						visited[next] = true
						queue = append(queue, next)
					}
				}
			}
			return false
		}

		// 2. Exported host entry-point gate coverage.
		entryAllow := map[string]bool{
			"ekuma.Value.Equal":             true,
			"ekuma.Value.SetHostData":       true,
			"ekuma.CopyBytesToGo":           true,
			"ekuma.CopyBytesToJS":           true,
			"ekuma.VM.WithContinuationData": true,
		}
		usedEntryAllow := map[string]bool{}
		var verifiedEntries int

		for orig, fd := range funcDecls {
			if !orig.Exported() {
				continue
			}
			sig := orig.Signature()
			var recvIsValue bool
			if recv := sig.Recv(); recv != nil {
				rn := namedType(recv.Type())
				if rn == nil || !rn.Obj().Exported() {
					continue
				}
				recvIsValue = rn == valueNamed
			}

			needsGate := false
			for p := range sig.Params().Variables() {
				if canCarryForeignVM(p.Type(), map[types.Type]bool{}) {
					needsGate = true
					break
				}
				if recvIsValue && isContextType(p.Type()) {
					needsGate = true
					break
				}
			}
			if !needsGate {
				continue
			}

			owner := shortOwner(ekumaPkg, fd)
			if entryAllow[owner] {
				usedEntryAllow[owner] = true
				continue
			}
			if !reachesAnyGate(orig, entryGates) {
				t.Errorf("%v: exported entry point %s does not reach a boundary.go entry gate", ekumaPkg.fset.Position(fd.Pos()), owner)
				continue
			}
			verifiedEntries++
		}

		for _, name := range slices.Sorted(maps.Keys(entryAllow)) {
			if !usedEntryAllow[name] {
				t.Errorf("%s needs no entry-gate allowlist entry", name)
			}
		}
		if verifiedEntries < 20 {
			t.Errorf("verified %d gated exported entry points, want at least 20", verifiedEntries)
		}

		// 3. Host callback return gate coverage.
		bodyCallsReturnGate := func(body *ast.BlockStmt) bool {
			found := false
			ast.Inspect(body, func(n ast.Node) bool {
				if found {
					return false
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if fn, ok := used(exprObj(call.Fun)).(*types.Func); ok && returnGates[fn.Origin()] {
					found = true
					return false
				}
				return true
			})
			return found
		}

		var checkedCallHostSites int
		var gatedCallHostSites int

		for _, fd := range funcDecls {
			owner := shortOwner(ekumaPkg, fd)
			var inspectBlock func(body *ast.BlockStmt)
			inspectBlock = func(body *ast.BlockStmt) {
				ast.Inspect(body, func(n ast.Node) bool {
					if lit, ok := n.(*ast.FuncLit); ok {
						inspectBlock(lit.Body)
						return false
					}
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					fn, ok := used(exprObj(call.Fun)).(*types.Func)
					if !ok || fn.Origin() != callHostFn {
						return true
					}
					checkedCallHostSites++
					if len(call.Args) != 1 {
						return true
					}
					hostLit, ok := ast.Unparen(call.Args[0]).(*ast.FuncLit)
					if !ok {
						t.Errorf("%v: %s callHost argument must be a function literal", ekumaPkg.fset.Position(call.Pos()), owner)
						return false
					}
					var returnsForeignCapable bool
					ast.Inspect(hostLit.Body, func(hn ast.Node) bool {
						innerCall, ok := hn.(*ast.CallExpr)
						if !ok {
							return true
						}
						// Ignore package-internal helper calls (such as fromEngineIn / engine.CreationContext).
						if innerFn, ok := used(exprObj(innerCall.Fun)).(*types.Func); ok && innerFn.Pkg() != nil {
							if innerFn.Pkg() == ekumaPkg.pkg || strings.HasPrefix(innerFn.Pkg().Path(), modulePath+"/internal/") {
								return true
							}
						}
						if funType := ekumaPkg.info.TypeOf(innerCall.Fun); funType != nil {
							if innerSig, ok := funType.Underlying().(*types.Signature); ok {
								for r := range innerSig.Results().Variables() {
									if canCarryForeignVM(r.Type(), map[types.Type]bool{}) {
										returnsForeignCapable = true
									}
								}
							}
						}
						return true
					})
					if returnsForeignCapable {
						gatedCallHostSites++
						if !bodyCallsReturnGate(body) {
							t.Errorf("%v: %s calls a host callback returning foreign-capable values without routing through a callback-return gate", ekumaPkg.fset.Position(call.Pos()), owner)
						}
					}
					return false
				})
			}
			inspectBlock(fd.Body)
		}

		if checkedCallHostSites < 6 {
			t.Errorf("checked %d callHost sites, want at least 6", checkedCallHostSites)
		}
		if gatedCallHostSites < 3 {
			t.Errorf("verified %d gated callHost return sites, want at least 3", gatedCallHostSites)
		}
	})
}

func unsafeReflectUse(obj types.Object) string {
	fn, ok := obj.(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Pkg().Path() != "reflect" {
		return ""
	}
	if recv := fn.Signature().Recv(); recv != nil {
		if n := namedType(recv.Type()); n != nil && n.Obj().Name() == "Value" {
			switch fn.Name() {
			case "UnsafePointer", "UnsafeAddr", "Pointer":
				return "Value." + fn.Name()
			}
		}
	} else if fn.Name() == "NewAt" || fn.Name() == "SliceAt" {
		return fn.Name()
	}
	return ""
}

// TestUnsafeBoundary restricts unsafe imports and reflect access to raw memory.
func TestUnsafeBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		allowedFiles := map[string]string{
			"vm.go":                            "tracks host Value slice element addresses for cycle detection",
			"internal/runtime/engine/frame.go": "compile-time frame struct size assertion",
		}
		if prog.goos == "windows" {
			allowedFiles["internal/intl/locale/system_windows.go"] = "Windows GetUserDefaultLocaleName UTF-16 buffer pointer"
		}
		repoRoot, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		reflectUses := map[string]int{
			"vm.go:mapContainerID:Value.Pointer": 1,
		}
		usedAllow := map[string]bool{}
		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			if p.path == storagePath || p.path == modulePath+"/internal/poll" {
				continue
			}
			for _, file := range p.files {
				hasUnsafe := false
				for _, imp := range file.Imports {
					if imp.Path != nil && imp.Path.Value == `"unsafe"` {
						hasUnsafe = true
						break
					}
				}
				filename := p.fset.Position(file.Pos()).Filename
				rel, err := filepath.Rel(repoRoot, filename)
				if err != nil {
					t.Fatal(err)
				}
				rel = filepath.ToSlash(rel)
				if hasUnsafe {
					if allowedFiles[rel] == "" {
						t.Errorf("%s imports unsafe outside the audited files", rel)
					}
					usedAllow[rel] = true
				}
				if !isRuntimeModulePkg(p.path) {
					continue
				}
				for _, decl := range file.Decls {
					var owner string
					if fn, ok := decl.(*ast.FuncDecl); ok {
						owner = fn.Name.Name
					}
					ast.Inspect(decl, func(n ast.Node) bool {
						id, ok := n.(*ast.Ident)
						if !ok {
							return true
						}
						if use := unsafeReflectUse(p.info.Uses[id]); use != "" {
							key := rel + ":" + owner + ":" + use
							if reflectUses[key] == 0 {
								t.Errorf("%v: unexpected reflect.%s in %s", p.fset.Position(id.Pos()), use, owner)
							} else {
								reflectUses[key]--
							}
						}
						return true
					})
				}
			}
		}
		for _, key := range slices.Sorted(maps.Keys(reflectUses)) {
			if reflectUses[key] != 0 {
				t.Errorf("remove %d unused reflect exceptions for %s", reflectUses[key], key)
			}
		}
		for _, rel := range slices.Sorted(maps.Keys(allowedFiles)) {
			if !usedAllow[rel] {
				t.Errorf("%s no longer imports \"unsafe\"; remove it from TestUnsafeBoundary allowlist", rel)
			}
		}
	})
}

// TestStdlibDepsBoundary checks the transitive imports of the public runtime packages.
func TestStdlibDepsBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		for _, root := range []string{modulePath, modulePath + "/intl"} {
			deps := prog.deps[root]
			if len(deps) == 0 {
				t.Fatalf("missing dependencies for %s", root)
			}
			for _, dep := range deps {
				group, _, _ := strings.Cut(dep, "/")
				switch group {
				case "net", "testing", "plugin":
					t.Errorf("%s depends on %s", root, dep)
				case "archive", "database", "log", "html", "mime", "debug", "go":
					if dep != group {
						t.Errorf("%s depends on %s", root, dep)
					}
				case "crypto":
					if dep == "crypto/subtle" || slices.Contains(prog.deps["crypto/subtle"], dep) {
						continue
					}
					t.Errorf("%s depends on %s", root, dep)
				}
			}
		}
	})
}

func TestNoGoroutine(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		for _, p := range prog.pkgs {
			if !isRuntimeModulePkg(p.path) {
				continue
			}
			for _, file := range p.files {
				ast.Inspect(file, func(n ast.Node) bool {
					if stmt, ok := n.(*ast.GoStmt); ok {
						t.Errorf("%v: runtime package starts a goroutine", p.fset.Position(stmt.Pos()))
					}
					return true
				})
			}
		}
	})
}
