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
	"strconv"
	"strings"
	"testing"
)

// directRegionReads lists functions in internal/intl/* and internal/builtin/intl that are
// audited to inspect LanguageID.Region directly rather than through Tag.EffectiveRegion.
var directRegionReads = map[string]string{
	"intl/locale.applyAlias":                "canonicalizes language alias region field",
	"intl/locale.replaceCompoundAlias":      "matches language-region compound alias",
	"intl/locale.replaceAliases":            "looks up territory aliases on region subtag",
	"intl/locale.replacementRegion":         "selects likely region replacement for territory alias",
	"intl/locale.regionOfSubdivision":       "returns canonicalized region from subdivision subtag",
	"intl/locale.Tag.regionPreference":      "implements RegionPreference",
	"intl/locale.TimeZonesOf":               "ECMA-402 TimeZonesOfLocale checks explicit region subtag",
	"intl/locale.AddLikelySubtags":          "expands likely subtags",
	"intl/locale.lookupLikelySubtags":       "fills missing region subtag from likely subtags",
	"intl/locale.RemoveLikelySubtags":       "minimizes likely subtags",
	"intl/locale.scriptRegion.distance":     "computes CLDR region distance for best-fit matching",
	"intl/locale.newRegionalLocale":         "indexes locale region for best-fit matching",
	"intl/locale.likelyIndex.add":           "indexes maximized region for best-fit matching",
	"intl/locale.languageLocales.exactForm": "checks exact region match in best-fit matching",
	"intl/locale.likelyIndex.matchLanguage": "checks maximized prefix region in best-fit matching",
	"intl/locale.parent":                    "truncates region subtag when walking parent locale chain",
	"intl/date.allowedHours":                "checks if region is missing to infer likely language",
	"intl/displaynames.Names.Language":      "formats explicit region qualifier in display names",
	"builtin/intl.newLocale":                "constructs Intl.Locale region subtag",
	"builtin/intl.localeRegion":             "Intl.Locale.prototype.region getter",
}

// TestIntlBoundary enforces structural invariants across internal/intl/* and
// internal/builtin/intl:
//   - locale.Parse / localetag.Parse results never discard their boolean ok value.
//   - cldr.absent is never referenced outside internal/unicode/cldr (use three-state Field / RecordFields).
//   - No raw "-u-" tag string surgery or ad-hoc "Zzzz"/"ZZ" placeholder checks in Intl packages.
//   - LDML date-pattern quote scanning/escaping is confined to internal/intl/date/pattern.go.
//   - Direct LanguageID.Region reads are explicitly audited so regional preferences go through EffectiveRegion.
func TestIntlBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		var (
			localeParse    types.Object
			localetagParse types.Object
			cldrAbsent     types.Object
			regionField    *types.Var
		)
		for _, p := range prog.pkgs {
			switch p.path {
			case modulePath + "/internal/intl/locale":
				localeParse = p.pkg.Scope().Lookup("Parse")
			case modulePath + "/internal/localetag":
				localetagParse = p.pkg.Scope().Lookup("Parse")
				if tn, ok := p.pkg.Scope().Lookup("LanguageID").(*types.TypeName); ok {
					if st, ok := tn.Type().Underlying().(*types.Struct); ok {
						for f := range st.Fields() {
							if f.Name() == "Region" {
								regionField = f
							}
						}
					}
				}
			case modulePath + "/internal/unicode/cldr":
				cldrAbsent = p.pkg.Scope().Lookup("absent")
			}
		}
		if localeParse == nil || localetagParse == nil || cldrAbsent == nil || regionField == nil {
			t.Fatalf("missing Intl symbols: localeParse=%v localetagParse=%v cldrAbsent=%v regionField=%v",
				localeParse, localetagParse, cldrAbsent, regionField)
		}

		usedRegionAllow := map[string]bool{}
		foundIntlPkg := false

		for _, p := range prog.pkgs {
			if !strings.HasPrefix(p.path, modulePath) {
				continue
			}
			if p.path == modulePath+"/intl" {
				foundIntlPkg = true
				for _, imp := range p.pkg.Imports() {
					if imp.Path() == modulePath+"/internal/runtime/engine" {
						t.Errorf("package %s must not directly import %s", p.path, imp.Path())
					}
				}
			}
			isIntl := strings.HasPrefix(p.path, modulePath+"/internal/intl/") || p.path == modulePath+"/internal/builtin/intl"
			isDate := p.path == modulePath+"/internal/intl/date"
			isCLDR := p.path == modulePath+"/internal/unicode/cldr"

			for _, file := range p.files {
				base := filepath.Base(p.fset.File(file.Pos()).Name())
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					owner := shortOwner(&p, fn)
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						switch node := n.(type) {
						case *ast.AssignStmt:
							if len(node.Rhs) == 1 && len(node.Lhs) == 2 {
								if call, ok := ast.Unparen(node.Rhs[0]).(*ast.CallExpr); ok {
									var fnObj types.Object
									switch fun := ast.Unparen(call.Fun).(type) {
									case *ast.Ident:
										fnObj = used(p.info.Uses[fun])
									case *ast.SelectorExpr:
										fnObj = used(p.info.Uses[fun.Sel])
									}
									if fnObj == localeParse || fnObj == localetagParse {
										if id, ok := ast.Unparen(node.Lhs[1]).(*ast.Ident); ok && id.Name == "_" {
											t.Errorf("%v: %s discards Parse ok result", p.fset.Position(call.Pos()), owner)
										}
									}
								}
							}
						case *ast.Ident:
							if !isCLDR && used(p.info.Uses[node]) == cldrAbsent {
								t.Errorf("%v: %s references cldr.absent directly; use cldr.Field / cldr.RecordFields", p.fset.Position(node.Pos()), owner)
							}
						case *ast.SelectorExpr:
							if isIntl && p.info.Uses[node.Sel] == regionField {
								if directRegionReads[owner] != "" {
									usedRegionAllow[owner] = true
								} else {
									t.Errorf("%v: %s reads LanguageID.Region directly; use Tag.EffectiveRegion or audit in directRegionReads", p.fset.Position(node.Pos()), owner)
								}
							}
						case *ast.BasicLit:
							if isIntl && node.Kind == token.STRING {
								if s, err := strconv.Unquote(node.Value); err == nil {
									switch s {
									case "-u-":
										t.Errorf("%v: %s uses raw \"-u-\" string surgery; use locale.Tag.WithKeyword/WithoutKeyword", p.fset.Position(node.Pos()), owner)
									case "Zzzz", "ZZ":
										t.Errorf("%v: %s compares placeholder %q directly; use LanguageID.HasExplicitScript/HasExplicitRegion", p.fset.Position(node.Pos()), owner, s)
									}
								}
							}
							if isDate && base != "pattern.go" && node.Kind == token.CHAR && node.Value == `'\''` {
								t.Errorf("%v: %s scans LDML quote character outside pattern.go; operate on parsed pattern AST", p.fset.Position(node.Pos()), owner)
							}
						}
						return true
					})
				}
			}
		}

		if !foundIntlPkg {
			t.Errorf("package %s/intl not found in analyzed program", modulePath)
		}
		for _, name := range slices.Sorted(maps.Keys(directRegionReads)) {
			if !usedRegionAllow[name] {
				t.Errorf("%s needs no directRegionReads entry", name)
			}
		}
	})
}

// TestOffsetBoundary enforces that UTC offset truncation to whole minutes goes through
// the canonical datetime.ExactOffsetSec and datetime.MinuteOffset constructors in
// internal/datetime/offset.go rather than ad-hoc division/multiplication arithmetic.
func TestOffsetBoundary(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		isMinuteDivisor := func(e ast.Expr) bool {
			switch x := ast.Unparen(e).(type) {
			case *ast.BasicLit:
				return x.Kind == token.INT && (x.Value == "60" || x.Value == "60000")
			case *ast.Ident:
				return x.Name == "msPerMinute"
			}
			return false
		}

		var mathTrunc types.Object
		for _, p := range prog.pkgs {
			for _, imp := range p.pkg.Imports() {
				if imp.Path() == "math" {
					if obj := imp.Scope().Lookup("Trunc"); obj != nil {
						mathTrunc = obj
					}
				}
			}
		}

		for _, p := range prog.pkgs {
			switch p.path {
			case modulePath + "/internal/datetime",
				modulePath + "/internal/temporal",
				modulePath + "/internal/intl/date",
				modulePath + "/internal/builtin",
				modulePath + "/internal/builtin/intl",
				modulePath + "/internal/runtime/quiet":
			default:
				continue
			}

			for _, file := range p.files {
				base := filepath.Base(p.fset.File(file.Pos()).Name())
				if p.path == modulePath+"/internal/datetime" && base == "offset.go" {
					continue
				}
				isZoneFile := (p.path == modulePath+"/internal/intl/date" && base == "zone.go") ||
					(p.path == modulePath+"/internal/temporal" && base == "timezone.go")

				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					owner := shortOwner(&p, fn)
					var stack []ast.Node
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						if n == nil {
							stack = stack[:len(stack)-1]
							return false
						}
						var parent ast.Node
						if len(stack) > 0 {
							parent = stack[len(stack)-1]
						}
						stack = append(stack, n)

						switch node := n.(type) {
						case *ast.BinaryExpr:
							if node.Op == token.MUL && isMinuteDivisor(node.Y) {
								if div, ok := ast.Unparen(node.X).(*ast.BinaryExpr); ok && div.Op == token.QUO && isMinuteDivisor(div.Y) {
									t.Errorf("%v: %s uses ad-hoc /60*60 offset truncation; use datetime.MinuteOffset constructors",
										p.fset.Position(node.Pos()), owner)
								}
							}
							if isZoneFile && node.Op == token.QUO && isMinuteDivisor(node.Y) {
								if mod, ok := parent.(*ast.BinaryExpr); !ok || mod.Op != token.REM {
									t.Errorf("%v: %s divides offset by minute unit directly; use datetime.MinuteOffset constructors",
										p.fset.Position(node.Pos()), owner)
								}
							}
						case *ast.CallExpr:
							if mathTrunc != nil && len(node.Args) == 1 {
								if sel, ok := ast.Unparen(node.Fun).(*ast.SelectorExpr); ok && p.info.Uses[sel.Sel] == mathTrunc {
									if div, ok := ast.Unparen(node.Args[0]).(*ast.BinaryExpr); ok && div.Op == token.QUO && isMinuteDivisor(div.Y) {
										t.Errorf("%v: %s truncates offset with math.Trunc; use datetime.MinuteOffsetFromMilliseconds",
											p.fset.Position(node.Pos()), owner)
									}
								}
							}
						}
						return true
					})
				}
			}
		}
	})
}
