// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package archtest_test

import (
	"go/ast"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"
)

// floatToInt64Allowlist lists non-numconv functions whose raw int64(float64) conversions have
// been verified against explicit range bounds (preventing arm64 2**63 saturation bugs).
var floatToInt64Allowlist = map[string]string{
	"xmath.isOdd": "bounded by 1<<53",
	"runtime/internal/heap.CompareInt64Number":            "bounded to [-2**63, 2**63)",
	"runtime/internal/heap.RealmNumberToString":           "bounded to [-9_999_999, 99_999_999]",
	"runtime/quiet.ArrayAtKernel":                         "clamped to [0, len)",
	"datetime.modulo":                                     "bounded by maxExactInt",
	"datetime.clockFields":                                "bounded by maxExactInt",
	"datetime.daysInYear":                                 "bounded by maxExactInt",
	"datetime.WeekDay":                                    "bounded by maxExactInt",
	"datetime.yearMonth":                                  "bounded by 1<<62",
	"datetime.HourFromTime":                               "bounded by maxTime",
	"datetime.MinFromTime":                                "bounded by maxTime",
	"datetime.SecFromTime":                                "bounded by maxTime",
	"datetime.locationZone.Offset":                        "bounded by maxTime",
	"runtime/engine.agent.execFast":                       "guarded by numconv.InInt64Range",
	"runtime/engine.agent.exec":                           "guarded by numconv.InInt64Range",
	"temporal.int128FromFloat":                            "bounded by 1<<53 / ldexp(frac, 53)",
	"temporal.ToInternalDurationRecord":                   "validated duration integer fields",
	"temporal.ToInternalDurationRecordWith24HourDays":     "validated duration integer fields",
	"temporal.formatDecimal":                              "bounded by 1<<53",
	"temporal.SystemOffsetTimeZone":                       "bounded host timestamp",
	"builtin.arraySplice":                                 "clamped to [0, len]",
	"builtin.arraySearchNative":                           "clamped to [0, len]",
	"builtin.arrayAt":                                     "clamped to [0, len)",
	"builtin.arrayToSpliced":                              "clamped to [0, len]",
	"builtin.arrayWith":                                   "checked against [0, len)",
	"builtin.toIndex":                                     "checked against [0, MaxSafeInteger]",
	"builtin.dateStringOffset":                            "bounded date time value",
	"builtin.numericLastIndex":                            "clamped to [0, MaxSafeInteger]",
	"builtin.getRoundingIncrementOption":                  "bounded by maxIncrement",
	"builtin.dateToTemporalInstant":                       "bounded by maxTime",
	"builtin.instantFromEpochMilliseconds":                "bounded by maxEpochMs",
	"builtin.typedArrayAt":                                "clamped to [0, len)",
	"builtin/intl.dateTimeFormatData.handleDateTimeValue": "bounded by maxTime",
}

// TestFloatToInt64Conversions checks that raw int64(<float64>) conversions outside
// internal/numconv are explicitly audited, preventing arm64 2**63 saturation bugs.
func TestFloatToInt64Conversions(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		usedAllow := map[string]bool{}
		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) || p.path == modulePath+"/internal/numconv" {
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
						if !ok || len(call.Args) != 1 || !p.info.Types[call.Fun].IsType() {
							return true
						}
						dst, ok := p.info.TypeOf(call.Fun).Underlying().(*types.Basic)
						if !ok || dst.Kind() != types.Int64 {
							return true
						}
						src, ok := p.info.TypeOf(call.Args[0]).Underlying().(*types.Basic)
						if !ok || (src.Kind() != types.Float64 && src.Kind() != types.Float32) {
							return true
						}
						if floatToInt64Allowlist[owner] != "" {
							usedAllow[owner] = true
						} else {
							t.Errorf("%v: %s converts %s directly to int64; use numconv.TruncInt64 or numconv.ExactInt64", p.fset.Position(call.Pos()), owner, src.Name())
						}
						return true
					})
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(floatToInt64Allowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no floatToInt64Allowlist entry", name)
			}
		}
	})
}

// narrowingIntAllowlist lists non-test functions across runtime packages whose explicit
// int(int64|uint64|uint32) or uint(int64|uint64) conversions have been verified against explicit
// bounds that fit within 32 bits on GOARCH=386 and GOARCH=wasm.
// narrowingIntAllowlist is loaded from testdata/narrowingint.tsv.

// TestNarrowingIntConversions checks that explicit int(int64|uint64|uint32) and
// uint(int64|uint64) conversions across all non-test runtime packages in the module are audited
// against 32-bit truncation and sign-wrap bugs.
func TestNarrowingIntConversions(t *testing.T) {
	t.Parallel()
	narrowingIntAllowlist := loadAllowlistTSV(t, "narrowingint.tsv")
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		usedAllow := map[string]bool{}
		for _, p := range prog.pkgs {
			if !isRuntimeModulePkg(p.path) {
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
						if !ok || len(call.Args) != 1 || !p.info.Types[call.Fun].IsType() {
							return true
						}
						dst, ok := p.info.TypeOf(call.Fun).Underlying().(*types.Basic)
						if !ok || (dst.Kind() != types.Int && dst.Kind() != types.Uint) {
							return true
						}
						src, ok := p.info.TypeOf(call.Args[0]).Underlying().(*types.Basic)
						if !ok {
							return true
						}
						narrowing := false
						switch dst.Kind() {
						case types.Int:
							narrowing = src.Kind() == types.Int64 || src.Kind() == types.Uint64 || src.Kind() == types.Uint32
						case types.Uint:
							narrowing = src.Kind() == types.Int64 || src.Kind() == types.Uint64
						}
						if !narrowing {
							return true
						}
						if narrowingIntAllowlist[owner] != "" {
							usedAllow[owner] = true
						} else {
							t.Errorf("%v: %s narrows %s to %s; keep wider type or check/bound for 32-bit targets", p.fset.Position(call.Pos()), owner, src.Name(), dst.Name())
						}
						return true
					})
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(narrowingIntAllowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no narrowingIntAllowlist entry", name)
			}
		}
	})
}

// TestTemporalSlotConstructors checks that Temporal internal slot structs in internal/builtin
// are constructed only through their limit-validating make*Slots constructors, preventing new
// conversion paths from bypassing range checks.
func TestTemporalSlotConstructors(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		var builtinPkg *checkedPackage
		for i := range prog.pkgs {
			if prog.pkgs[i].path == modulePath+"/internal/builtin" {
				builtinPkg = &prog.pkgs[i]
				break
			}
		}
		if builtinPkg == nil {
			t.Fatal("internal/builtin package not found")
		}

		slotConstructors := map[string]string{
			"plainDateSlots":      "builtin.makePlainDateSlots",
			"plainDateTimeSlots":  "builtin.makePlainDateTimeSlots",
			"plainYearMonthSlots": "builtin.makePlainYearMonthSlots",
			"plainMonthDaySlots":  "builtin.makePlainMonthDaySlots",
			"plainTimeSlots":      "builtin.makePlainTimeSlots",
			"instantSlots":        "builtin.makeInstantSlots",
			"zonedDateTimeSlots":  "builtin.makeZonedDateTimeSlots",
			"durationSlots":       "builtin.makeDurationSlots",
		}
		slotTypes := map[types.Object]string{}
		for name := range slotConstructors {
			obj := builtinPkg.pkg.Scope().Lookup(name)
			if obj == nil {
				t.Fatalf("internal/builtin.%s not found", name)
			}
			slotTypes[obj] = name
		}

		used := map[string]bool{}
		checkType := func(pos ast.Node, typ types.Type, owner string) {
			nt, ok := types.Unalias(typ).(*types.Named)
			if !ok {
				return
			}
			slotName, ok := slotTypes[nt.Obj()]
			if !ok {
				return
			}
			want := slotConstructors[slotName]
			if owner == want {
				used[slotName] = true
				return
			}
			t.Errorf("%v: %s constructs %s directly; use %s", builtinPkg.fset.Position(pos.Pos()), owner, slotName, want)
		}

		for _, file := range builtinPkg.files {
			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.GenDecl:
					for _, spec := range d.Specs {
						vs, ok := spec.(*ast.ValueSpec)
						if !ok {
							continue
						}
						for _, val := range vs.Values {
							ast.Inspect(val, func(n ast.Node) bool {
								if lit, ok := n.(*ast.CompositeLit); ok {
									checkType(lit, builtinPkg.info.TypeOf(lit), "package-level init")
								}
								return true
							})
						}
					}
				case *ast.FuncDecl:
					if d.Body == nil {
						continue
					}
					owner := shortOwner(builtinPkg, d)
					ast.Inspect(d.Body, func(n ast.Node) bool {
						switch n := n.(type) {
						case *ast.CompositeLit:
							checkType(n, builtinPkg.info.TypeOf(n), owner)
						case *ast.CallExpr:
							if len(n.Args) == 0 {
								return true
							}
							id, ok := ast.Unparen(n.Fun).(*ast.Ident)
							if !ok {
								return true
							}
							bi, ok := builtinPkg.info.Uses[id].(*types.Builtin)
							if !ok || bi.Name() != "new" {
								return true
							}
							checkType(n, builtinPkg.info.TypeOf(n.Args[0]), owner)
						}
						return true
					})
				}
			}
		}

		for _, name := range slices.Sorted(maps.Keys(slotConstructors)) {
			if !used[name] {
				t.Errorf("%s is never constructed in %s", name, slotConstructors[name])
			}
		}
	})
}

// bigIntConstructorUsers lists non-test functions outside internal/runtime/internal/heap that intentionally
// call unchecked heap BigInt constructors (NewBigInt, NewBigIntFromWords, BigIntFromInt64,
// SetBigInt64, ArithBigInt64, ValueAccumulateBigInt) instead of ExecutionContext.NewBigInt*.
// Every new BigInt fast path or construction site must verify MaxBigIntResultBits (including
// sub-64-bit limits) before being added here.
var bigIntConstructorUsers = map[string]string{
	"runtime/engine.ExecutionContext.NewBigInt":       "checked wrapper: calls CheckBigIntBits",
	"runtime/engine.ExecutionContext.NewBigIntInt64":  "checked wrapper: calls CheckBigIntBits when below MaxBigInt64Bits",
	"runtime/engine.ExecutionContext.NewBigIntUint64": "checked wrapper: calls CheckBigIntBits",
	"runtime/engine.ExecutionContext.HostBigInt":      "checked wrapper: calls CheckBigIntBits before BigIntFromInt64 or NewBigInt",
	"runtime/engine.HostBigIntValue":                  "checked wrapper: panics above MaxBigIntBits",
	"runtime/engine.ExecutionContext.makeBigIntInto":  "calls CheckBigIntBits before NewBigIntFromWords or AccumulateBigInt",
	"runtime/engine.ExecutionContext.addSubBigInts":   "calls CheckBigIntBits before NewBigInt",
	"runtime/engine.ExecutionContext.mulBigInts":      "returns 0n or calls CheckBigIntBits before NewBigInt",
	"runtime/engine.ExecutionContext.addValues":       "guarded by MaxBigIntResultBits >= storage.MaxBigInt64Bits",
	"runtime/engine.ExecutionContext.arith":           "fast path guarded by MaxBigIntResultBits >= storage.MaxBigInt64Bits; slow path checks CheckBigIntBits (div/mod do not grow magnitude)",
	"runtime/engine.ExecutionContext.negate":          "negation preserves magnitude bit length",
	"runtime/engine.ExecutionContext.bitNot":          "fast path guarded by MaxBigIntResultBits >= storage.MaxBigInt64Bits; slow path calls CheckBigIntBits",
	"runtime/engine.ExecutionContext.step":            "fast path guarded by MaxBigIntResultBits >= storage.MaxBigInt64Bits; slow path passes +/-1n to addBigInts",
	"runtime/engine.ExecutionContext.linkFunc":        "links BigInt constant literals bounded during parsing by MaxBigIntBits",
	"runtime/engine.agent.exec":                       "guarded by ag.MaxBigIntResultBits >= storage.MaxBigInt64Bits",
	"runtime/engine.agent.execFast":                   "guarded by ag.MaxBigIntResultBits >= storage.MaxBigInt64Bits",
	"runtime/engine.agent.execQuiet":                  "guarded by ag.MaxBigIntResultBits >= storage.MaxBigInt64Bits",
	"runtime/engine.agent.quietBigInt64":              "guarded by ag.MaxBigIntResultBits >= storage.MaxBigInt64Bits",
	"runtime/quiet.BigIntConstructorKernel":           "guarded by q.Realm.MaxBigIntResultBits >= storage.MaxBigInt64Bits",
}

// TestBigIntConstructorBoundary checks that direct references to unchecked heap BigInt
// constructors outside internal/runtime/internal/heap are confined to an explicit allowlist, so new BigInt
// fast paths or built-ins cannot silently bypass MaxBigIntResultBits (including sub-64-bit limits).
func TestBigIntConstructorBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		var storagePkg *types.Package
		for _, p := range prog.engine {
			if p.path == storagePath {
				storagePkg = p.pkg
				break
			}
		}
		if storagePkg == nil {
			t.Fatal("internal/runtime/internal/heap package not found")
		}

		guarded := map[types.Object]string{}
		for _, name := range []string{
			"NewBigInt",
			"NewBigIntFromWords",
			"BigIntFromInt64",
			"SetBigInt64",
			"ArithBigInt64",
			"ValueAccumulateBigInt",
		} {
			obj := storagePkg.Scope().Lookup(name)
			if obj == nil {
				t.Fatalf("runtime/internal/heap.%s not found", name)
			}
			guarded[obj] = "runtime/internal/heap." + name
		}

		usedAllow := map[string]bool{}
		inspect := func(p *checkedPackage, node ast.Node, owner string) {
			ast.Inspect(node, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				ctor, ok := guarded[used(p.info.Uses[id])]
				if !ok {
					return true
				}
				if bigIntConstructorUsers[owner] != "" {
					usedAllow[owner] = true
				} else {
					t.Errorf("%v: %s uses unchecked %s; use ExecutionContext.NewBigInt* or guard MaxBigIntResultBits >= storage.MaxBigInt64Bits and allowlist",
						p.fset.Position(id.Pos()), owner, ctor)
				}
				return true
			})
		}

		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) || p.path == storagePath {
				continue
			}
			for _, file := range p.files {
				for _, decl := range file.Decls {
					switch d := decl.(type) {
					case *ast.GenDecl:
						for _, spec := range d.Specs {
							vs, ok := spec.(*ast.ValueSpec)
							if !ok {
								continue
							}
							for _, val := range vs.Values {
								inspect(&p, val, p.pkg.Name()+".init")
							}
						}
					case *ast.FuncDecl:
						if d.Body == nil {
							continue
						}
						inspect(&p, d.Body, shortOwner(&p, d))
					}
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(bigIntConstructorUsers)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no bigIntConstructorUsers entry", name)
			}
		}
	})
}
