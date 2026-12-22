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
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// rawWTF8BuilderAllowlist lists non-test functions and struct fields in internal/builtin/...
// and internal/json that intentionally instantiate a raw wtf8.Buffer or wtf8.Builder.
var rawWTF8BuilderAllowlist = map[string]string{
	"json.Parser.buf": "reusable JSON string buffer bounded by input length and released via Buffer.Release",
}

func rawWTF8BuilderType(t types.Type, rawBuf, rawBld types.Object) (string, bool) {
	if t == nil {
		return "", false
	}
	for {
		switch u := types.Unalias(t).(type) {
		case *types.Array:
			t = u.Elem()
		case *types.Slice:
			t = u.Elem()
		case *types.Named:
			if u.Obj() == rawBuf {
				return "wtf8.Buffer", true
			}
			if u.Obj() == rawBld {
				return "wtf8.Builder", true
			}
			return "", false
		default:
			return "", false
		}
	}
}

// TestLimitedWTF8Builders checks that functions and types in internal/builtin/... and
// internal/json do not instantiate raw wtf8.Buffer or wtf8.Builder outside an explicit
// allowlist, ensuring bounded JS string construction uses LimitedBuffer or LimitedBuilder.
func TestLimitedWTF8Builders(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		var rawBuf, rawBld types.Object
		for _, p := range prog.pkgs {
			if p.path == modulePath+"/internal/wtf8" {
				rawBuf = p.pkg.Scope().Lookup("Buffer")
				rawBld = p.pkg.Scope().Lookup("Builder")
				break
			}
		}
		if rawBuf == nil || rawBld == nil {
			t.Fatal("wtf8.Buffer or wtf8.Builder not found")
		}

		usedAllow := map[string]bool{}
		report := func(p *checkedPackage, pos ast.Node, owner, kind string) {
			if rawWTF8BuilderAllowlist[owner] != "" {
				usedAllow[owner] = true
				return
			}
			t.Errorf("%v: %s instantiates raw %s; use wtf8.LimitedBuffer or wtf8.LimitedBuilder", p.fset.Position(pos.Pos()), owner, kind)
		}

		for _, p := range prog.pkgs {
			pkgRel := strings.TrimPrefix(p.path, modulePath+"/internal/")
			if pkgRel != "json" && pkgRel != "builtin" && !strings.HasPrefix(pkgRel, "builtin/") {
				continue
			}
			for _, file := range p.files {
				for _, decl := range file.Decls {
					switch d := decl.(type) {
					case *ast.GenDecl:
						for _, spec := range d.Specs {
							switch s := spec.(type) {
							case *ast.TypeSpec:
								if st, ok := s.Type.(*ast.StructType); ok && st.Fields != nil {
									for _, f := range st.Fields.List {
										kind, bad := rawWTF8BuilderType(p.info.TypeOf(f.Type), rawBuf, rawBld)
										if !bad {
											continue
										}
										if len(f.Names) == 0 {
											owner := pkgRel + "." + s.Name.Name + "." + kind
											report(&p, f.Type, owner, kind)
											continue
										}
										for _, name := range f.Names {
											owner := pkgRel + "." + s.Name.Name + "." + name.Name
											report(&p, name, owner, kind)
										}
									}
								} else if kind, bad := rawWTF8BuilderType(p.info.TypeOf(s.Type), rawBuf, rawBld); bad {
									owner := pkgRel + "." + s.Name.Name
									report(&p, s, owner, kind)
								}
							case *ast.ValueSpec:
								for _, name := range s.Names {
									if obj := p.info.Defs[name]; obj != nil {
										if kind, bad := rawWTF8BuilderType(obj.Type(), rawBuf, rawBld); bad {
											owner := pkgRel + "." + name.Name
											report(&p, name, owner, kind)
										}
									}
								}
							}
						}
					case *ast.FuncDecl:
						if d.Body == nil {
							continue
						}
						owner := shortOwner(&p, d)
						ast.Inspect(d.Body, func(n ast.Node) bool {
							switch n := n.(type) {
							case *ast.ValueSpec:
								for _, name := range n.Names {
									if obj := p.info.Defs[name]; obj != nil {
										if kind, bad := rawWTF8BuilderType(obj.Type(), rawBuf, rawBld); bad {
											report(&p, name, owner, kind)
										}
									}
								}
							case *ast.CompositeLit:
								if kind, bad := rawWTF8BuilderType(p.info.TypeOf(n), rawBuf, rawBld); bad {
									report(&p, n, owner, kind)
								}
							case *ast.CallExpr:
								if len(n.Args) == 0 {
									return true
								}
								id, ok := ast.Unparen(n.Fun).(*ast.Ident)
								if !ok {
									return true
								}
								bi, ok := p.info.Uses[id].(*types.Builtin)
								if !ok || (bi.Name() != "new" && bi.Name() != "make") {
									return true
								}
								if kind, bad := rawWTF8BuilderType(p.info.TypeOf(n.Args[0]), rawBuf, rawBld); bad {
									report(&p, n, owner, kind)
								}
							case *ast.StructType:
								if n.Fields != nil {
									for _, f := range n.Fields.List {
										if kind, bad := rawWTF8BuilderType(p.info.TypeOf(f.Type), rawBuf, rawBld); bad {
											report(&p, f.Type, owner, kind)
										}
									}
								}
							}
							return true
						})
					}
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(rawWTF8BuilderAllowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no rawWTF8BuilderAllowlist entry", name)
			}
		}
	})
}

// boundedBulkStdlibAllowlist lists non-test functions in JS-input-facing runtime packages whose
// direct calls to bulk stdlib functions or Grow have been verified to operate on bounded inputs
// or capped chunks.
// boundedBulkStdlibAllowlist is loaded from testdata/boundedbulkstdlib.tsv.

var boundedBulkStdlibAllowlistNotJS = map[string]string{
	"datetime.zoneNameFromPath": "scans host TZ env var or time.Local zoneinfo path",
}

var boundedBulkStdlibAllowlistJS = map[string]string{
	"datetime.addPlatformZoneIDs": "runs once via sync.Once over host Intl.supportedValuesOf(\"timeZone\")",
}

func isBulkStdlibTargetPkg(path string) bool {
	if path == modulePath || path == modulePath+"/intl" {
		return true
	}
	rel, ok := strings.CutPrefix(path, modulePath+"/internal/")
	if !ok {
		return false
	}
	switch rel {
	case "runtime/engine", "runtime/quiet", "runtime/internal/heap", "runtime/value", "runtime/collection", "builtin", "builtin/intl",
		"bytecode", "wtf8", "xstrings", "waiterlist", "srcpos",
		"parser", "compiler", "regexp", "numconv",
		"json", "temporal", "datetime", "modulegraph":
		return true
	}
	return strings.HasPrefix(rel, "intl/")
}

// TestBoundedBulkStdlibCalls checks that JS-input-facing runtime packages do not call unbounded
// O(N) stdlib functions or pre-allocating Grow methods directly without an audited bound.
func TestBoundedBulkStdlibCalls(t *testing.T) {
	t.Parallel()
	boundedBulkStdlibAllowlist := loadAllowlistTSV(t, "boundedbulkstdlib.tsv")
	checkAllPrograms(t, func(t *testing.T, prog *program) {

		flaggedFuncs := map[string]map[string]bool{
			"strings": {
				"IndexByte": true, "Index": true, "IndexAny": true, "LastIndex": true, "LastIndexByte": true,
				"Contains": true, "ContainsAny": true, "ContainsRune": true, "Count": true,
				"ToLower": true, "ToUpper": true, "ToValidUTF8": true,
				"Repeat": true, "ReplaceAll": true, "Split": true, "Join": true, "Clone": true, "Map": true,
				"Trim": true, "TrimSpace": true, "TrimLeft": true, "TrimRight": true,
			},
			"bytes": {
				"IndexByte": true, "Index": true, "Count": true, "Repeat": true,
				"ToLower": true, "ToUpper": true, "Equal": true, "Compare": true, "Clone": true,
			},
			"unicode/utf8": {
				"RuneCount": true, "RuneCountInString": true, "Valid": true, "ValidString": true,
			},
			"slices": {
				"Clone": true, "Grow": true, "Reverse": true, "Sort": true, "SortFunc": true, "SortStableFunc": true,
				"Equal": true, "Compare": true, "Contains": true,
			},
			"maps": {
				"Copy": true, "Clone": true,
			},
			"hash/maphash": {
				"String": true, "Bytes": true,
			},
		}
		flaggedMethods := map[string]map[string]bool{
			"strings.Builder": {"Grow": true},
			"bytes.Buffer":    {"Grow": true},
			"math/big.Int": {
				"Lsh": true, "Rsh": true, "Mul": true, "Quo": true, "Rem": true, "QuoRem": true,
				"Div": true, "Mod": true, "Exp": true, "And": true, "Or": true, "Xor": true, "AndNot": true,
				"Text": true, "SetString": true,
			},
		}

		allowlist := maps.Clone(boundedBulkStdlibAllowlist)
		if prog.goos == "js" {
			maps.Copy(allowlist, boundedBulkStdlibAllowlistJS)
		} else {
			maps.Copy(allowlist, boundedBulkStdlibAllowlistNotJS)
		}

		usedAllow := map[string]bool{}
		for _, p := range prog.pkgs {
			if !isBulkStdlibTargetPkg(p.path) {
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
							}
						case *ast.IndexListExpr:
							if sel, ok := ast.Unparen(fun.X).(*ast.SelectorExpr); ok {
								id = sel.Sel
							}
						}
						if id == nil {
							return true
						}
						fobj, ok := used(p.info.Uses[id]).(*types.Func)
						if !ok || fobj.Pkg() == nil {
							return true
						}
						pkgPath := fobj.Pkg().Path()
						var matched string
						if recv := fobj.Signature().Recv(); recv != nil {
							if nt := namedType(recv.Type()); nt != nil {
								typeKey := pkgPath + "." + nt.Obj().Name()
								if flaggedMethods[typeKey][fobj.Name()] {
									matched = "(*" + typeKey + ")." + fobj.Name()
								}
							}
						} else if flaggedFuncs[pkgPath][fobj.Name()] {
							matched = pkgPath + "." + fobj.Name()
						}
						if matched == "" {
							return true
						}
						// A bounded arithmetic leaf only justifies that particular operation.
						key := owner
						if p.path == modulePath+"/internal/numconv" && pkgPath == "math/big" {
							key += "." + fobj.Name()
						}
						if allowlist[key] != "" {
							usedAllow[key] = true
						} else {
							t.Errorf("%v: %s calls bulk stdlib %s without allowlist", p.fset.Position(call.Pos()), owner, matched)
						}
						return true
					})
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(allowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no boundedBulkStdlibAllowlist entry", name)
			}
		}
	})
}

// wtf8StringConversionAllowlist lists non-test functions outside internal/wtf8 whose dynamic
// wtf8.String(...) conversions have been audited to produce canonical WTF-8.
// wtf8StringConversionAllowlist is loaded from testdata/wtf8stringconv.tsv.

// TestWTF8StringConversions checks that dynamic wtf8.String(...) conversions outside
// internal/wtf8 either use safe wtf8 constructors or are explicitly allowlisted with an
// invariant justification. Compile-time constant strings that are valid UTF-8 are always allowed.
func TestWTF8StringConversions(t *testing.T) {
	t.Parallel()
	wtf8StringConversionAllowlist := loadAllowlistTSV(t, "wtf8stringconv.tsv")
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		var wtf8StringObj types.Object
		for _, p := range prog.pkgs {
			if p.path == modulePath+"/internal/wtf8" {
				wtf8StringObj = p.pkg.Scope().Lookup("String")
				break
			}
		}
		if wtf8StringObj == nil {
			t.Fatal("wtf8.String not found")
		}

		usedAllow := map[string]bool{}
		inspect := func(p *checkedPackage, node ast.Node, owner string) {
			ast.Inspect(node, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 1 || !p.info.Types[call.Fun].IsType() {
					return true
				}
				dst, ok := types.Unalias(p.info.TypeOf(call.Fun)).(*types.Named)
				if !ok || dst.Obj() != wtf8StringObj {
					return true
				}
				arg := call.Args[0]
				if tv, ok := p.info.Types[arg]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
					if utf8.ValidString(constant.StringVal(tv.Value)) {
						return true
					}
				}
				if src, ok := types.Unalias(p.info.TypeOf(arg)).(*types.Named); ok && src.Obj() == wtf8StringObj {
					return true
				}
				if wtf8StringConversionAllowlist[owner] != "" {
					usedAllow[owner] = true
				} else {
					t.Errorf("%v: %s converts %s directly to wtf8.String; use wtf8.FromValidUTF8/Buffer/Builder or audit and allowlist",
						p.fset.Position(call.Pos()), owner, p.info.TypeOf(arg))
				}
				return true
			})
		}

		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) || p.path == modulePath+"/internal/wtf8" {
				continue
			}
			pkgOwner := "ekuma.init"
			if p.path != modulePath {
				pkgOwner = strings.TrimPrefix(strings.TrimPrefix(p.path, modulePath+"/"), "internal/") + ".init"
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
								inspect(&p, val, pkgOwner)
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
		for _, name := range slices.Sorted(maps.Keys(wtf8StringConversionAllowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no wtf8StringConversionAllowlist entry", name)
			}
		}
	})
}

// unboundedFormatterAllowlist lists non-test functions in internal/builtin/... that
// intentionally call an unbounded formatter or normalizer twin on provably bounded inputs.
var unboundedFormatterAllowlist = map[string]string{
	"builtin/intl.greekUpper":                       "normalizes a single UTF-8 rune (<= 4 bytes)",
	"builtin/intl.relativeTimeFormatData.partition": "formats a finite float64 with default 3 fraction digits",
}

// TestLimitedFormattersAndNormalizers checks that non-test code in internal/builtin/...
// calls *Limited formatter/normalizer variants rather than their unbounded twins unless
// explicitly allowlisted with a documented input bound.
func TestLimitedFormattersAndNormalizers(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		pkgByPath := map[string]*checkedPackage{}
		for i := range prog.pkgs {
			pkgByPath[prog.pkgs[i].path] = &prog.pkgs[i]
		}

		lookupFunc := func(relPkg, name string) types.Object {
			p := pkgByPath[modulePath+"/"+relPkg]
			if p == nil {
				t.Fatalf("package %s not found", relPkg)
			}
			obj := p.pkg.Scope().Lookup(name)
			if obj == nil {
				t.Fatalf("%s.%s not found", relPkg, name)
			}
			return used(obj)
		}
		lookupMethod := func(relPkg, typeName, methodName string) types.Object {
			p := pkgByPath[modulePath+"/"+relPkg]
			if p == nil {
				t.Fatalf("package %s not found", relPkg)
			}
			tn, ok := p.pkg.Scope().Lookup(typeName).(*types.TypeName)
			if !ok {
				t.Fatalf("%s.%s type not found", relPkg, typeName)
			}
			obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(tn.Type()), true, p.pkg, methodName)
			if obj == nil {
				t.Fatalf("(*%s.%s).%s not found", relPkg, typeName, methodName)
			}
			return used(obj)
		}

		unboundedTargets := map[types.Object]string{
			lookupFunc("internal/unorm", "String"):                                 "unorm.String",
			lookupFunc("internal/wtf8", "MapWellFormed"):                           "wtf8.MapWellFormed",
			lookupMethod("internal/intl/number", "Formatter", "Format"):            "(*number.Formatter).Format",
			lookupMethod("internal/intl/number", "Formatter", "FormatWithOptions"): "(*number.Formatter).FormatWithOptions",
			lookupMethod("internal/intl/list", "Formatter", "Format"):              "(*list.Formatter).Format",
		}

		usedAllow := map[string]bool{}
		inspect := func(p *checkedPackage, node ast.Node, owner string) {
			ast.Inspect(node, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				var obj types.Object
				switch fun := ast.Unparen(call.Fun).(type) {
				case *ast.Ident:
					obj = p.info.Uses[fun]
				case *ast.SelectorExpr:
					obj = p.info.Uses[fun.Sel]
				}
				what := unboundedTargets[used(obj)]
				if what == "" {
					return true
				}
				if unboundedFormatterAllowlist[owner] != "" {
					usedAllow[owner] = true
				} else {
					t.Errorf("%v: %s calls unbounded %s; use the *Limited variant or allowlist with a documented input bound",
						p.fset.Position(call.Pos()), owner, what)
				}
				return true
			})
		}

		for _, p := range prog.pkgs {
			if p.path != modulePath+"/internal/builtin" && !strings.HasPrefix(p.path, modulePath+"/internal/builtin/") {
				continue
			}
			pkgOwner := strings.TrimPrefix(p.path, modulePath+"/internal/") + ".init"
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
								inspect(&p, val, pkgOwner)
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
		for _, name := range slices.Sorted(maps.Keys(unboundedFormatterAllowlist)) {
			if !usedAllow[name] {
				t.Errorf("%s needs no unboundedFormatterAllowlist entry", name)
			}
		}
	})
}

// ownedStringAllowlist lists non-test functions that intentionally call
// RealmPart.NewOwnedString or RealmPart.newOwnedASCIIString directly on an exact-sized
// backing allocation.
var ownedStringAllowlist = map[string]string{
	"runtime/internal/heap.RealmNewBufferString":          "wtf8.Buffer.String allocates an exact-sized copy",
	"runtime/internal/heap.RealmPart.NewBuilderString":    "wtf8.Clone allocates an exact-sized detached copy",
	"runtime/internal/heap.RealmPart.NewASCIIStringBytes": "string([]byte) allocates an exact-sized copy",
	"runtime/internal/heap.RealmPart.NewStringBytes":      "string([]byte) allocates an exact-sized copy",
	"runtime/internal/heap.RealmPart.SliceString":         "wtf8.Clone allocates an exact-sized detached copy",
	"runtime/internal/heap.RealmPart.substringASCII":      "wtf8.Clone allocates an exact-sized detached copy",
	"runtime/internal/heap.RealmPart.builtString":         "shortstrings.Builder.String allocates an exact-sized copy",
	"runtime/quiet.Context.LastMatchCapture":              "wtf8.Slice returns cloned=true only when it allocated a fresh exact-sized buffer",
	"json.Parser.parseText":                               "wtf8.Buffer.String from ScanString allocates an exact-sized copy",
	"builtin.stringRepeat":                                "repeatString allocates an exact-sized repeated string",
}

// builderStringToNewStringAllowlist lists non-test functions that intentionally pass a
// builder's .String() result to NewString / NewASCIIString after enforcing slack
// shrink-cloning and ownership marking.
var builderStringToNewStringAllowlist = map[string]string{
	"runtime/internal/heap.RealmPart.NewStringBuilder": "centralized strings.Builder finalizer with slack shrink-cloning and ownership marking",
}

func unwrapWTF8Conversion(p *checkedPackage, expr ast.Expr, wtf8StringObj types.Object) ast.Expr {
	for {
		expr = ast.Unparen(expr)
		call, ok := expr.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 || !p.info.Types[call.Fun].IsType() {
			return expr
		}
		dst, ok := types.Unalias(p.info.TypeOf(call.Fun)).(*types.Named)
		if !ok || dst.Obj() != wtf8StringObj {
			return expr
		}
		expr = call.Args[0]
	}
}

func builderStringCallKind(p *checkedPackage, expr ast.Expr, wtf8StringObj types.Object) (string, bool) {
	expr = unwrapWTF8Conversion(p, expr, wtf8StringObj)
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	var obj types.Object
	switch fun := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		obj = p.info.Uses[fun]
	case *ast.SelectorExpr:
		obj = p.info.Uses[fun.Sel]
	}
	fn, ok := used(obj).(*types.Func)
	if !ok || fn.Name() != "String" {
		return "", false
	}
	recv := fn.Signature().Recv()
	if recv == nil {
		return "", false
	}
	rt := recv.Type()
	if ptr, ok := types.Unalias(rt).(*types.Pointer); ok {
		rt = ptr.Elem()
	}
	named, ok := types.Unalias(rt).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return "", false
	}
	pkgPath := named.Obj().Pkg().Path()
	typeName := named.Obj().Name()
	if pkgPath == "strings" && typeName == "Builder" {
		return "(*strings.Builder).String", true
	}
	if pkgPath == modulePath+"/internal/wtf8" && (typeName == "Builder" || typeName == "LimitedBuilder") {
		return "(*wtf8." + typeName + ").String", true
	}
	return "", false
}

// TestOwnedStringBoundary enforces two invariants across all non-test packages:
// 1. Direct calls to RealmPart.NewOwnedString and RealmPart.newOwnedASCIIString are confined
// to ownedStringAllowlist.
// 2. Builder .String() results are never passed directly (or via a local variable) to
// NewString / NewASCIIString / NewOwnedString / newOwnedASCIIString; callers must use
// NewBuilderString, NewStringBuilder, NewASCIIBuilderString, or NewConcatenatedBuilderString.
func TestOwnedStringBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		pkgByPath := map[string]*checkedPackage{}
		for i := range prog.pkgs {
			pkgByPath[prog.pkgs[i].path] = &prog.pkgs[i]
		}

		lookupFunc := func(relPkg, funcName string) types.Object {
			p := pkgByPath[modulePath+"/"+relPkg]
			if p == nil {
				t.Fatalf("package %s not found", relPkg)
			}
			obj := p.pkg.Scope().Lookup(funcName)
			if obj == nil {
				t.Fatalf("%s.%s not found", relPkg, funcName)
			}
			return used(obj)
		}

		lookupMethod := func(relPkg, typeName, methodName string, ptrRecv bool) types.Object {
			p := pkgByPath[modulePath+"/"+relPkg]
			if p == nil {
				t.Fatalf("package %s not found", relPkg)
			}
			tn, ok := p.pkg.Scope().Lookup(typeName).(*types.TypeName)
			if !ok {
				t.Fatalf("%s.%s type not found", relPkg, typeName)
			}
			tRecv := tn.Type()
			if ptrRecv {
				tRecv = types.NewPointer(tRecv)
			}
			obj, _, _ := types.LookupFieldOrMethod(tRecv, true, p.pkg, methodName)
			if obj == nil {
				t.Fatalf("(%s.%s).%s not found", relPkg, typeName, methodName)
			}
			return used(obj)
		}

		wtf8Pkg := pkgByPath[modulePath+"/internal/wtf8"]
		if wtf8Pkg == nil {
			t.Fatal("internal/wtf8 package not found")
		}
		wtf8StringObj := wtf8Pkg.pkg.Scope().Lookup("String")
		if wtf8StringObj == nil {
			t.Fatal("wtf8.String not found")
		}

		ownedTargets := map[types.Object]string{
			lookupMethod("internal/runtime/internal/heap", "RealmPart", "NewOwnedString", true):      "RealmPart.NewOwnedString",
			lookupMethod("internal/runtime/internal/heap", "RealmPart", "newOwnedASCIIString", true): "RealmPart.newOwnedASCIIString",
		}

		newStringTargets := map[types.Object]string{
			lookupMethod("internal/runtime/internal/heap", "RealmPart", "NewString", true):           "RealmPart.NewString",
			lookupFunc("internal/runtime/internal/heap", "RealmNewASCIIString"):                      "RealmNewASCIIString",
			lookupMethod("internal/runtime/internal/heap", "RealmPart", "NewOwnedString", true):      "RealmPart.NewOwnedString",
			lookupMethod("internal/runtime/internal/heap", "RealmPart", "newOwnedASCIIString", true): "RealmPart.newOwnedASCIIString",
			lookupMethod("internal/runtime/quiet", "Context", "newString", false):                    "runtime/quiet.Context.newString",
		}

		usedOwned := map[string]bool{}
		usedBuilderToNew := map[string]bool{}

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

					// Collect local variables assigned from a builder .String() call (transitively).
					builderVars := map[*types.Var]string{}
					exprBuilderKind := func(expr ast.Expr) (string, bool) {
						if kind, ok := builderStringCallKind(&p, expr, wtf8StringObj); ok {
							return kind, true
						}
						if id, ok := unwrapWTF8Conversion(&p, expr, wtf8StringObj).(*ast.Ident); ok {
							if v, ok := p.info.Uses[id].(*types.Var); ok {
								if kind := builderVars[v]; kind != "" {
									return kind, true
								}
							}
						}
						return "", false
					}
					for {
						changed := false
						ast.Inspect(fn.Body, func(n ast.Node) bool {
							switch n := n.(type) {
							case *ast.AssignStmt:
								if len(n.Lhs) != len(n.Rhs) {
									return true
								}
								for i, rhs := range n.Rhs {
									kind, ok := exprBuilderKind(rhs)
									if !ok {
										continue
									}
									id, ok := ast.Unparen(n.Lhs[i]).(*ast.Ident)
									if !ok {
										continue
									}
									var v *types.Var
									if def, ok := p.info.Defs[id].(*types.Var); ok {
										v = def
									} else if use, ok := p.info.Uses[id].(*types.Var); ok {
										v = use
									}
									if v != nil && builderVars[v] == "" {
										builderVars[v] = kind
										changed = true
									}
								}
							case *ast.ValueSpec:
								if len(n.Names) != len(n.Values) {
									return true
								}
								for i, val := range n.Values {
									kind, ok := exprBuilderKind(val)
									if !ok {
										continue
									}
									if v, ok := p.info.Defs[n.Names[i]].(*types.Var); ok && builderVars[v] == "" {
										builderVars[v] = kind
										changed = true
									}
								}
							}
							return true
						})
						if !changed {
							break
						}
					}

					ast.Inspect(fn.Body, func(n ast.Node) bool {
						call, ok := n.(*ast.CallExpr)
						if !ok {
							return true
						}
						var obj types.Object
						switch fun := ast.Unparen(call.Fun).(type) {
						case *ast.Ident:
							obj = p.info.Uses[fun]
						case *ast.SelectorExpr:
							obj = p.info.Uses[fun.Sel]
						}
						callee := used(obj)
						if what := ownedTargets[callee]; what != "" {
							if ownedStringAllowlist[owner] != "" {
								usedOwned[owner] = true
							} else {
								t.Errorf("%v: %s calls %s directly; use NewBufferString, NewBuilderString, NewStringBuilder, NewASCIIBuilderString, or allowlist",
									p.fset.Position(call.Pos()), owner, what)
							}
						}
						if target := newStringTargets[callee]; target != "" && len(call.Args) == 1 {
							if kind, ok := exprBuilderKind(call.Args[0]); ok {
								if builderStringToNewStringAllowlist[owner] != "" {
									usedBuilderToNew[owner] = true
								} else {
									t.Errorf("%v: %s passes %s to %s; use NewBuilderString, NewStringBuilder, NewASCIIBuilderString, or NewConcatenatedBuilderString",
										p.fset.Position(call.Pos()), owner, kind, target)
								}
							}
						}
						return true
					})
				}
			}
		}

		for _, name := range slices.Sorted(maps.Keys(ownedStringAllowlist)) {
			if !usedOwned[name] {
				t.Errorf("%s needs no ownedStringAllowlist entry", name)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(builderStringToNewStringAllowlist)) {
			if !usedBuilderToNew[name] {
				t.Errorf("%s needs no builderStringToNewStringAllowlist entry", name)
			}
		}
	})
}

// checkedSlice reports whether a slice requires an audited allocation or variadic append.
func checkedSlice(path string, typ types.Type, valueObj types.Object) bool {
	sl, ok := typ.Underlying().(*types.Slice)
	if !ok {
		return false
	}
	elem := types.Unalias(sl.Elem())
	if named, ok := elem.(*types.Named); ok && named.Obj() == valueObj {
		return true
	}
	if path != storagePath && path != modulePath+"/internal/json" {
		return false
	}
	// A generic allocation can instantiate any of the audited element types.
	if _, ok := elem.(*types.TypeParam); ok {
		return true
	}
	basic, ok := elem.Underlying().(*types.Basic)
	return ok && (basic.Kind() == types.Int32 || basic.Kind() == types.Float64 || basic.Kind() == types.Uint8)
}

// TestDynamicValueSliceAndBulkBuiltinBoundary checks allocations, variadic appends,
// copies and clears that need a polled helper or an audited bound.
func TestDynamicValueSliceAndBulkBuiltinBoundary(t *testing.T) {
	t.Parallel()
	bulkBuiltinAllowlist := loadAllowlistTSV(t, "bulkbuiltin.tsv")
	dynamicValueSliceAllowlist := loadAllowlistTSV(t, "dynamicvalueslice.tsv")
	checkAllPrograms(t, func(t *testing.T, prog *program) {

		var storageValueObj types.Object
		for _, p := range prog.pkgs {
			if p.path == storagePath {
				storageValueObj = p.pkg.Scope().Lookup("Value")
				break
			}
		}
		if storageValueObj == nil {
			t.Fatal("runtime/internal/heap.Value not found")
		}

		constInt := func(p *checkedPackage, expr ast.Expr) (int64, bool) {
			if expr == nil {
				return 0, false
			}
			tv, ok := p.info.Types[expr]
			if !ok || tv.Value == nil || tv.Value.Kind() != constant.Int {
				return 0, false
			}
			return constant.Int64Val(tv.Value)
		}

		isFixedSmallArg := func(p *checkedPackage, expr ast.Expr) bool {
			const maxSmall = int64(poll.Interval)
			expr = ast.Unparen(expr)
			// Fixed-size array or slice of fixed-size array (e.g. buf[:], a.buf[:n]).
			checkArr := func(e ast.Expr) bool {
				t := p.info.TypeOf(e)
				if t == nil {
					return false
				}
				t = types.Unalias(t)
				if ptr, ok := t.(*types.Pointer); ok {
					t = types.Unalias(ptr.Elem())
				}
				if arr, ok := t.(*types.Array); ok && arr.Len() <= maxSmall {
					return true
				}
				if tv, ok := p.info.Types[e]; ok && tv.Value != nil && tv.Value.Kind() == constant.String && int64(len(constant.StringVal(tv.Value))) <= maxSmall {
					return true
				}
				return false
			}
			if checkArr(expr) {
				return true
			}
			if se, ok := expr.(*ast.SliceExpr); ok {
				if checkArr(se.X) {
					return true
				}
				if se.High != nil {
					if hi, ok := constInt(p, se.High); ok && hi <= maxSmall {
						return true
					}
					// Check min(lo+K, ...) where lo matches se.Low and 0 <= K <= maxSmall,
					// or min(K, ...) when se.Low == nil (or 0) and 0 <= K <= maxSmall.
					var lowVar *types.Var
					if se.Low != nil {
						if lowID, ok := ast.Unparen(se.Low).(*ast.Ident); ok {
							lowVar, _ = p.info.Uses[lowID].(*types.Var)
						}
					}
					matchesLow := func(side ast.Expr) bool {
						if lowVar == nil {
							return false
						}
						if sid, ok := ast.Unparen(side).(*ast.Ident); ok {
							return p.info.Uses[sid] == lowVar
						}
						return false
					}
					if call, ok := ast.Unparen(se.High).(*ast.CallExpr); ok {
						if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
							if bi, ok := p.info.Uses[id].(*types.Builtin); ok && bi.Name() == "min" {
								for _, arg := range call.Args {
									if v, ok := constInt(p, arg); ok && v >= 0 && v <= maxSmall {
										return true
									}
									if bin, ok := ast.Unparen(arg).(*ast.BinaryExpr); ok && bin.Op == token.ADD {
										if matchesLow(bin.X) {
											if v, ok := constInt(p, bin.Y); ok && v >= 0 && v <= maxSmall {
												return true
											}
										}
										if matchesLow(bin.Y) {
											if v, ok := constInt(p, bin.X); ok && v >= 0 && v <= maxSmall {
												return true
											}
										}
									}
								}
							}
						}
					}
				}
			}
			return false
		}

		usedAlloc := map[string]bool{}
		usedBulk := map[string]bool{}
		var allocCount, bulkCount int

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
					var byteChunk token.Pos
					var wideBulk bool
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						if id, ok := n.(*ast.Ident); ok && (id.Name == "PollChunk" || id.Name == "Chunk") {
							if c, ok := p.info.Uses[id].(*types.Const); ok && c.Pkg() != nil {
								switch c.Pkg().Path() {
								case storagePath, modulePath + "/internal/runtime/value", modulePath + "/internal/poll":
									byteChunk = id.Pos()
								}
							}
						}
						call, ok := n.(*ast.CallExpr)
						if !ok || len(call.Args) == 0 {
							return true
						}
						id, ok := ast.Unparen(call.Fun).(*ast.Ident)
						if !ok {
							return true
						}
						bi, ok := p.info.Uses[id].(*types.Builtin)
						if !ok {
							return true
						}
						if bi.Name() == "append" && !call.Ellipsis.IsValid() {
							return true
						}
						// An audited operation must still use an element-aware bound.
						switch bi.Name() {
						case "make", "append", "copy", "clear":
							if sl, ok := p.info.TypeOf(call.Args[0]).Underlying().(*types.Slice); ok {
								b, ok := sl.Elem().Underlying().(*types.Basic)
								if !ok || b.Kind() != types.Uint8 && b.Kind() != types.Int8 {
									wideBulk = true
								}
							}
						}
						switch bi.Name() {
						case "make", "append":
							if !checkedSlice(p.path, p.info.TypeOf(call), storageValueObj) {
								return true
							}
							key := owner
							if bi.Name() == "append" {
								key += ".append"
							} else if !slices.ContainsFunc(call.Args[1:], func(arg ast.Expr) bool {
								v, ok := constInt(p, arg)
								return !ok || v > poll.Interval
							}) {
								return true
							}
							if dynamicValueSliceAllowlist[key] != "" {
								usedAlloc[key] = true
							} else {
								allocCount++
								t.Errorf("%v: %s calls %s on %s without checked allocation and copy helpers or allowlist", p.fset.Position(call.Pos()), owner, bi.Name(), p.info.TypeOf(call))
							}
						case "copy":
							if len(call.Args) == 2 && (isFixedSmallArg(p, call.Args[0]) || isFixedSmallArg(p, call.Args[1])) {
								return true
							}
							if bulkBuiltinAllowlist[owner] != "" {
								usedBulk[owner] = true
							} else {
								bulkCount++
								t.Errorf("%v: %s calls copy(...) without chunked helper or allowlist", p.fset.Position(call.Pos()), owner)
							}
						case "clear":
							if len(call.Args) == 1 && isFixedSmallArg(p, call.Args[0]) {
								return true
							}
							if bulkBuiltinAllowlist[owner] != "" {
								usedBulk[owner] = true
							} else {
								bulkCount++
								t.Errorf("%v: %s calls clear(...) without chunked helper or allowlist", p.fset.Position(call.Pos()), owner)
							}
						}
						return true
					})
					if wideBulk && byteChunk.IsValid() {
						t.Errorf("%v: %s uses a byte chunk with non-byte slice operations; use poll.Interval or poll.ChunkFor", p.fset.Position(byteChunk), owner)
					}
				}
			}
		}
		if allocCount > 0 || bulkCount > 0 {
			t.Logf("flagged dynamic slice allocations: %d, bulk copy/clear: %d", allocCount, bulkCount)
		}
		for _, name := range slices.Sorted(maps.Keys(dynamicValueSliceAllowlist)) {
			if !usedAlloc[name] {
				t.Errorf("%s needs no dynamicValueSliceAllowlist entry", name)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(bulkBuiltinAllowlist)) {
			if !usedBulk[name] {
				t.Errorf("%s needs no bulkBuiltinAllowlist entry", name)
			}
		}
	})
}
