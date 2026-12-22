// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package archtest_test

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"
)

const (
	modulePath = "github.com/hajimehoshi/ekuma"
	enginePath = modulePath + "/internal/runtime/engine"

	storagePath = modulePath + "/internal/runtime/internal/heap"
	quietPath   = modulePath + "/internal/runtime/quiet"
)

// enginePackages are the packages that the engine consists of. The rules about the inside of the
// engine name its types, fields and functions without a package. The first package that declares
// a type decides what its name means, so a package that forwards a type precedes the one that it
// forwards to.
var enginePackages = []string{enginePath, quietPath, storagePath}

// testOnlyPackages are test-only harness packages excluded from cross-target AST checks.
var testOnlyPackages = []string{
	modulePath + "/internal/icutest",
	modulePath + "/internal/jstest",
}

func isTestOnlyPackage(importPath string) bool {
	for _, prefix := range testOnlyPackages {
		if importPath == prefix || strings.HasPrefix(importPath, prefix+"/") {
			return true
		}
	}
	return false
}

// checkedPackage is a type-checked package.
type checkedPackage struct {
	path  string
	pkg   *types.Package
	fset  *token.FileSet
	files []*ast.File
	info  types.Info
}

// isEngine reports whether the engine consists of p among others.
func (p *checkedPackage) isEngine() bool {
	return slices.Contains(enginePackages, p.path)
}

// isValidationFile reports whether file is a file of the engine that checks the others in the
// ekumavalidate build.
func (p *checkedPackage) isValidationFile(file *ast.File) bool {
	return p.isEngine() && strings.HasSuffix(p.fset.Position(file.Pos()).Filename, "_validate.go")
}

// program is the packages that a test inspects. A declaration is the same types.Object in all of
// them.
type program struct {
	goos   string
	goarch string
	pkgs   []checkedPackage
	// deps holds the transitive imports used by TestStdlibDepsBoundary.
	deps map[string][]string
	// engine holds the engine packages in the order of enginePackages.
	engine []checkedPackage
	// funcs holds the functions of the engine packages by their folded names.
	funcs map[string][]*engineFunc
}

func (prog *program) target() string {
	return prog.goos + "/" + prog.goarch
}

type buildTarget struct {
	goos   string
	goarch string
}

func (bt buildTarget) String() string {
	return bt.goos + "/" + bt.goarch
}

var representativeTargets = []buildTarget{
	{
		goos:   "darwin",
		goarch: "arm64",
	},
	{
		goos:   "linux",
		goarch: "amd64",
	},
	{
		goos:   "linux",
		goarch: "386",
	},
	{
		goos:   "windows",
		goarch: "amd64",
	},
	{
		goos:   "windows",
		goarch: "386",
	},
	{
		goos:   "wasip1",
		goarch: "wasm",
	},
	{
		goos:   "js",
		goarch: "wasm",
	},
}

func activeTarget() buildTarget {
	return buildTarget{
		goos:   cmp.Or(os.Getenv("GOOS"), runtime.GOOS),
		goarch: cmp.Or(os.Getenv("GOARCH"), runtime.GOARCH),
	}
}

func targetEnv(bt buildTarget) []string {
	env := append(os.Environ(), "GOOS="+bt.goos, "GOARCH="+bt.goarch)
	if bt.goos != runtime.GOOS || bt.goarch != runtime.GOARCH {
		env = append(env, "CGO_ENABLED=0")
	}
	return env
}

type programCacheKey struct {
	goos     string
	goarch   string
	patterns string
}

type programCacheEntry struct {
	once sync.Once
	prog *program
	err  error
}

var (
	programCacheMu sync.Mutex
	programCache   = map[programCacheKey]*programCacheEntry{}
)

func getProgramCacheEntry(key programCacheKey) *programCacheEntry {
	programCacheMu.Lock()
	defer programCacheMu.Unlock()
	entry := programCache[key]
	if entry == nil {
		entry = &programCacheEntry{}
		programCache[key] = entry
	}
	return entry
}

// sourceImporter imports the packages checked from source, and the others from export data.
type sourceImporter struct {
	checked map[string]*types.Package
	exports types.Importer
}

func (i *sourceImporter) Import(path string) (*types.Package, error) {
	if p := i.checked[path]; p != nil {
		return p, nil
	}
	return i.exports.Import(path)
}

func loadProgram(goTool string, bt buildTarget, patterns []string) (*program, error) {
	// Resolve patterns first so test-only harness packages are excluded before go list -export
	// compiles and type-checks across every target.
	listArgs := []string{"list"}
	if validateExec {
		listArgs = append(listArgs, "-tags=ekumavalidate")
	}
	listCmd := exec.Command(goTool, append(listArgs, patterns...)...)
	listCmd.Env = targetEnv(bt)
	var listStderr bytes.Buffer
	listCmd.Stderr = &listStderr
	listOut, err := listCmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(listStderr.String()); msg != "" {
			return nil, fmt.Errorf("go list (%s): %w: %s", bt, err, msg)
		}
		return nil, fmt.Errorf("go list (%s): %w", bt, err)
	}
	var targetPkgs []string
	for pkg := range strings.SplitSeq(strings.TrimSpace(string(listOut)), "\n") {
		if pkg == "" || isTestOnlyPackage(pkg) {
			continue
		}
		targetPkgs = append(targetPkgs, pkg)
	}

	// Use the same build constraints and export data as the packages under test.
	args := []string{"list", "-deps", "-export", "-json=Dir,ImportPath,GoFiles,Export,DepOnly,Deps"}
	if validateExec {
		args = append(args, "-tags=ekumavalidate")
	}
	cmd := exec.Command(goTool, append(args, targetPkgs...)...)
	cmd.Env = targetEnv(bt)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("go list (%s): %w: %s", bt, err, msg)
		}
		return nil, fmt.Errorf("go list (%s): %w", bt, err)
	}
	type sourcePackage struct {
		Dir, ImportPath, Export string
		GoFiles, Deps           []string
		DepOnly                 bool
	}
	exports := map[string]string{}
	fset := token.NewFileSet()
	imp := &sourceImporter{
		checked: map[string]*types.Package{},
		exports: importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
			return os.Open(exports[path])
		}),
	}
	config := types.Config{
		Importer: imp,
		Sizes:    types.SizesFor("gc", bt.goarch),
	}
	prog := program{
		deps:   make(map[string][]string),
		goos:   bt.goos,
		goarch: bt.goarch,
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var sp sourcePackage
		if err := dec.Decode(&sp); err != nil {
			return nil, err
		}
		if isTestOnlyPackage(sp.ImportPath) {
			continue
		}
		if !sp.DepOnly {
			for _, dep := range sp.Deps {
				if isTestOnlyPackage(dep) {
					return nil, fmt.Errorf("non-test package %s imports test-only package %s", sp.ImportPath, dep)
				}
			}
		}
		switch sp.ImportPath {
		case modulePath, modulePath + "/intl", "crypto/subtle", "crypto/sha256":
			prog.deps[sp.ImportPath] = sp.Deps
		}
		exports[sp.ImportPath] = sp.Export
		// The export data of a package would bring its own copy of a checked package.
		if sp.DepOnly && !slices.ContainsFunc(sp.Deps, func(path string) bool {
			return imp.checked[path] != nil
		}) {
			continue
		}
		p := checkedPackage{
			path: sp.ImportPath,
			fset: fset,
			info: types.Info{
				Types: map[ast.Expr]types.TypeAndValue{},
				Defs:  map[*ast.Ident]types.Object{},
				Uses:  map[*ast.Ident]types.Object{},
			},
		}
		for _, name := range sp.GoFiles {
			file, err := parser.ParseFile(fset, filepath.Join(sp.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}
			p.files = append(p.files, file)
		}
		// The list has dependencies first.
		p.pkg, err = config.Check(p.path, fset, p.files, &p.info)
		if err != nil {
			return nil, err
		}
		imp.checked[p.path] = p.pkg
		if !sp.DepOnly {
			prog.pkgs = append(prog.pkgs, p)
		}
	}
	for _, path := range enginePackages {
		i := slices.IndexFunc(prog.pkgs, func(p checkedPackage) bool {
			return p.path == path
		})
		if i < 0 {
			return nil, fmt.Errorf("no package %s", path)
		}
		prog.engine = append(prog.engine, prog.pkgs[i])
	}
	prog.indexFuncs()
	return &prog, nil
}

// checkProgramForTarget type-checks the packages that patterns match for bt, using the package-level cache.
func checkProgramForTarget(t *testing.T, bt buildTarget, patterns ...string) *program {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("Go toolchain unavailable")
	}
	key := programCacheKey{
		goos:     bt.goos,
		goarch:   bt.goarch,
		patterns: strings.Join(patterns, "\x00"),
	}
	entry := getProgramCacheEntry(key)
	entry.once.Do(func() {
		entry.prog, entry.err = loadProgram(goTool, bt, patterns)
	})
	if entry.err != nil {
		t.Fatal(entry.err)
	}
	return entry.prog
}

// checkPrograms runs fn on the type-checked packages matching patterns for the active target, and
// across all representative OS and architecture targets when not in short mode on 64-bit platforms.
func checkPrograms(t *testing.T, patterns []string, fn func(t *testing.T, prog *program)) {
	t.Helper()
	active := activeTarget()
	if testing.Short() || strconv.IntSize == 32 {
		// Caching every representative target's AST and type information exceeds a 32-bit
		// process's address space once later tests allocate.
		fn(t, checkProgramForTarget(t, active, patterns...))
		return
	}
	targets := []buildTarget{active}
	for _, bt := range representativeTargets {
		if bt != active {
			targets = append(targets, bt)
		}
	}
	for _, bt := range targets {
		t.Run(bt.String(), func(t *testing.T) {
			fn(t, checkProgramForTarget(t, bt, patterns...))
		})
	}
}

// checkAllPrograms runs fn across all repository packages for the active and representative targets.
func checkAllPrograms(t *testing.T, fn func(t *testing.T, prog *program)) {
	t.Helper()
	checkPrograms(t, []string{"../../..."}, fn)
}

// fold returns a name with a lower-case first letter. The rules do not tell names that differ only
// in that apart, as exporting a declaration of the engine to another engine package changes it.
func fold(name string) string {
	r, n := utf8.DecodeRuneInString(name)
	return string(unicode.ToLower(r)) + name[n:]
}

// foldMethod is fold for both parts of a name of the form T.m.
func foldMethod(name string) string {
	if t, m, ok := strings.Cut(name, "."); ok {
		return fold(t) + "." + fold(m)
	}
	return fold(name)
}

// namedType returns the type that typ or its element, if it is a pointer, names, or nil.
func namedType(typ types.Type) *types.Named {
	typ = types.Unalias(typ)
	if ptr, ok := typ.(*types.Pointer); ok {
		typ = types.Unalias(ptr.Elem())
	}
	if n, ok := typ.(*types.Named); ok {
		return n.Origin()
	}
	return nil
}

// isType reports whether typ is want, a type declared from want or the type that want is declared
// from, or a pointer to one of these.
func isType(typ types.Type, want *types.Named) bool {
	if typ == nil {
		return false
	}
	n := namedType(typ)
	if n == nil || n == want {
		return n == want
	}
	switch u := n.Underlying().(type) {
	case *types.Struct, *types.Signature:
		// A declaration of one type from another shares this.
		return u == want.Underlying()
	}
	return false
}

// typ returns the engine type called name. If several engine packages declare it, the later ones
// must declare what the first one forwards to.
func (prog *program) typ(t *testing.T, name string) *types.Named {
	t.Helper()
	var found *types.Named
	for _, p := range prog.engine {
		scope := p.pkg.Scope()
		for _, n := range scope.Names() {
			obj, ok := scope.Lookup(n).(*types.TypeName)
			if !ok || fold(n) != fold(name) || n != name && scope.Lookup(name) != nil {
				continue
			}
			named := namedType(obj.Type())
			switch {
			case named == nil:
				t.Fatalf("%v: %s is no defined type", p.fset.Position(obj.Pos()), name)
			case found == nil:
				found = named
			case !isType(named, found):
				t.Fatalf("%v: another type %s", p.fset.Position(obj.Pos()), name)
			}
		}
	}
	if found == nil {
		t.Fatalf("missing type %s", name)
	}
	return found
}

// forms returns the types of the engine packages that isType tells to be typ.
func (prog *program) forms(typ *types.Named) []*types.Named {
	var forms []*types.Named
	for _, p := range prog.engine {
		for _, n := range p.pkg.Scope().Names() {
			obj, ok := p.pkg.Scope().Lookup(n).(*types.TypeName)
			if !ok {
				continue
			}
			if named := namedType(obj.Type()); named != nil && isType(named, typ) && !slices.Contains(forms, named) {
				forms = append(forms, named)
			}
		}
	}
	return forms
}

// field returns the field called name of the engine type called typ.
func (prog *program) field(t *testing.T, typ, name string) *types.Var {
	t.Helper()
	named := prog.typ(t, typ)
	upper := strings.ToUpper(name[:1]) + name[1:]
	for _, name := range []string{name, upper} {
		for _, p := range prog.engine {
			obj, _, _ := types.LookupFieldOrMethod(named, true, p.pkg, name)
			if f, ok := obj.(*types.Var); ok {
				return f.Origin()
			}
		}
	}
	t.Fatalf("missing field %s.%s", typ, name)
	return nil
}

// used returns the declaration that an identifier with the object obj refers to, and nil for nil.
func used(obj types.Object) types.Object {
	switch obj := obj.(type) {
	case *types.Var:
		return obj.Origin()
	case *types.Func:
		return obj.Origin()
	}
	return obj
}

// engineFunc is a declared function or method of an engine package.
type engineFunc struct {
	obj *types.Func
	// name is the name in the rules, not folded.
	name string
	// forwards is set if all that the function does is to call the one of its name in another
	// engine package.
	forwards bool
}

// indexFuncs fills prog.funcs.
func (prog *program) indexFuncs() {
	prog.funcs = map[string][]*engineFunc{}

	// typeName returns the name of an engine type in the first engine package that declares it.
	typeName := func(named *types.Named) string {
		for _, p := range prog.engine {
			scope := p.pkg.Scope()
			for _, n := range scope.Names() {
				obj, ok := scope.Lookup(n).(*types.TypeName)
				if !ok {
					continue
				}
				// Within its own package, only the declaration of a type itself names it.
				if p.pkg == named.Obj().Pkg() {
					if obj == named.Obj() {
						return n
					}
					continue
				}
				if o := namedType(obj.Type()); o != nil && isType(named, o) {
					return n
				}
			}
		}
		return named.Obj().Name()
	}
	names := map[*types.Named]string{}
	cachedName := func(named *types.Named) string {
		if _, ok := names[named]; !ok {
			names[named] = typeName(named)
		}
		return names[named]
	}

	bodies := map[*types.Func]*ast.BlockStmt{}
	for _, p := range prog.engine {
		for _, file := range p.files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				f := p.info.Defs[fn.Name].(*types.Func)
				bodies[f] = fn.Body
				sig := f.Type().(*types.Signature)
				var ns []string
				if r := sig.Recv(); r != nil {
					ns = append(ns, cachedName(namedType(r.Type()))+"."+f.Name())
				} else {
					ns = append(ns, f.Name())
					// A package cannot declare methods of the types of another one.
					if sig.Params().Len() > 0 {
						if named := namedType(sig.Params().At(0).Type()); named != nil && named.Obj().Pkg() != f.Pkg() {
							typ := cachedName(named)
							ns = append(ns, typ+"."+strings.TrimPrefix(f.Name(), typ+"_"))
						}
					}
				}
				for _, name := range ns {
					n := foldMethod(name)
					prog.funcs[n] = append(prog.funcs[n], &engineFunc{
						obj:  f,
						name: name,
					})
				}
			}
		}
	}
	for _, fs := range prog.funcs {
		for _, f := range fs {
			callee := prog.soleCall(f.obj, bodies[f.obj])
			f.forwards = callee != nil && slices.ContainsFunc(fs, func(g *engineFunc) bool {
				return g.obj == callee && callee.Pkg() != f.obj.Pkg()
			})
		}
	}
}

// soleCall returns the function whose call is all that body, the body of f, consists of, or nil.
func (prog *program) soleCall(f *types.Func, body *ast.BlockStmt) *types.Func {
	if body == nil || len(body.List) != 1 {
		return nil
	}
	var e ast.Expr
	switch s := body.List[0].(type) {
	case *ast.ExprStmt:
		e = s.X
	case *ast.ReturnStmt:
		if len(s.Results) == 1 {
			e = s.Results[0]
		}
	}
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return nil
	}
	var id *ast.Ident
	switch fun := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		id = fun
	case *ast.SelectorExpr:
		id = fun.Sel
	}
	for _, p := range prog.engine {
		if p.pkg == f.Pkg() {
			callee, _ := used(p.info.Uses[id]).(*types.Func)
			return callee
		}
	}
	return nil
}

// named returns the functions called name. A name that differs in the case of a first letter counts
// in a package without the name itself.
func (prog *program) named(name string) []*engineFunc {
	fs := prog.funcs[foldMethod(name)]
	return slices.DeleteFunc(slices.Clone(fs), func(f *engineFunc) bool {
		return f.name != name && slices.ContainsFunc(fs, func(g *engineFunc) bool {
			return g.name == name && g.obj.Pkg() == f.obj.Pkg()
		})
	})
}

// function returns the functions called name, which has the form f or T.m: the one that does the
// work, and those that forward to it. T.m is a method of the type T or, for a type T of another
// package, a function m or T_m whose first parameter is of that type.
func (prog *program) function(t *testing.T, name string) []types.Object {
	t.Helper()
	fs := prog.named(name)
	if len(fs) == 0 {
		t.Errorf("no function %s", name)
	}
	prog.checkUnique(t, name)
	var objs []types.Object
	for _, f := range fs {
		objs = append(objs, f.obj)
	}
	return objs
}

// implementation returns the function called name that does the work.
func (prog *program) implementation(t *testing.T, name string) *types.Func {
	t.Helper()
	prog.function(t, name)
	for _, f := range prog.named(name) {
		if !f.forwards {
			return f.obj
		}
	}
	t.Fatalf("no implementation of %s", name)
	return nil
}

// checkUnique tests that no two functions are called name, apart from those that forward.
func (prog *program) checkUnique(t *testing.T, name string) {
	t.Helper()
	var found *types.Func
	for _, f := range prog.named(name) {
		if f.forwards {
			continue
		}
		if found != nil {
			t.Errorf("two functions %s: %s and %s", name, found.FullName(), f.obj.FullName())
		}
		found = f.obj
	}
}

// owner returns the name among names of the function that decl in p declares. For another function
// and one that forwards it returns the full name, and for other declarations the empty string.
func (prog *program) owner(p *checkedPackage, decl ast.Decl, names []string) string {
	fn, ok := decl.(*ast.FuncDecl)
	if !ok {
		return ""
	}
	obj := p.info.Defs[fn.Name].(*types.Func)
	for _, name := range names {
		for _, f := range prog.named(name) {
			if f.obj == obj && !f.forwards {
				return name
			}
		}
	}
	return obj.FullName()
}

// useRule confines the uses of declarations to some functions of the engine packages.
type useRule struct {
	// what describes a use.
	what string
	// objs are a field, or a function and those that forward to it.
	objs []types.Object
	// owners are the functions that may use objs.
	owners []string
	// skipValidate allows the files that check the others in the ekumavalidate build.
	skipValidate bool
}

// checkUses tests that all the packages keep to rules.
func (prog *program) checkUses(t *testing.T, rules ...useRule) {
	t.Helper()
	ruleOf := map[types.Object]useRule{}
	for _, rule := range rules {
		for _, name := range rule.owners {
			prog.checkUnique(t, name)
		}
		for _, obj := range rule.objs {
			ruleOf[obj] = rule
		}
	}
	for _, p := range prog.pkgs {
		for _, file := range p.files {
			validates := p.isValidationFile(file)
			for _, decl := range file.Decls {
				var self types.Object
				if fn, ok := decl.(*ast.FuncDecl); ok {
					self = p.info.Defs[fn.Name]
				}
				ast.Inspect(decl, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok {
						return true
					}
					obj := used(p.info.Uses[id])
					rule, ok := ruleOf[obj]
					if !ok || validates && rule.skipValidate || self != obj && slices.Contains(rule.objs, self) {
						return true
					}
					if owner := prog.owner(&p, decl, rule.owners); !slices.Contains(rule.owners, owner) {
						t.Errorf("%v: %s in %s", p.fset.Position(id.Pos()), rule.what, owner)
					}
					return true
				})
			}
		}
	}
}

// useCounts says how often functions use declarations, by the reason why they may.
type useCounts map[string]map[string]int

// checkUseCounts tests that the functions that use objs are exactly those in want, by the names of
// the engine or, in other packages, by their paths and names, and that they do so as often as want
// says. ignored, which may be nil, returns the uses in a file that do not count. Uses in the files
// that check the others in the ekumavalidate build do not count either. The result holds the functions
// among them by their names.
func (prog *program) checkUseCounts(t *testing.T, what string, objs []types.Object, want useCounts, ignored func(*types.Info, *ast.File) map[*ast.Ident]bool) map[string]*types.Func {
	t.Helper()
	counts := map[string]int{}
	for _, group := range want {
		for name, n := range group {
			prog.checkUnique(t, name)
			if _, ok := counts[name]; ok {
				t.Errorf("%s: two entries for %s", what, name)
			}
			counts[name] = n
		}
	}
	names := slices.Sorted(maps.Keys(counts))
	got := map[string][]token.Position{}
	users := map[string]*types.Func{}
	for _, p := range prog.pkgs {
		for _, file := range p.files {
			if p.isValidationFile(file) {
				continue
			}
			var skip map[*ast.Ident]bool
			if ignored != nil {
				skip = ignored(&p.info, file)
			}
			for _, decl := range file.Decls {
				var name string
				ast.Inspect(decl, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok || skip[id] || !slices.Contains(objs, used(p.info.Uses[id])) {
						return true
					}
					if name == "" {
						name = strings.TrimPrefix(prog.owner(&p, decl, names), modulePath+"/internal/")
					}
					if name == "" {
						name = "the declaration of a variable"
					}
					if fn, ok := decl.(*ast.FuncDecl); ok {
						users[name] = p.info.Defs[fn.Name].(*types.Func)
					}
					got[name] = append(got[name], p.fset.Position(id.Pos()))
					return true
				})
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(got)) {
		if ps, n := got[name], counts[name]; len(ps) != n {
			t.Errorf("%v: %s: got %d in %s, want %d", ps[0], what, len(ps), name, n)
		}
	}
	for _, name := range names {
		if got[name] == nil {
			t.Errorf("%s: none in %s: remove it from the list", what, name)
		}
	}
	return users
}

// useCountCheck describes one declaration-use count check for checkUseCountsBatch.
type useCountCheck struct {
	what string
	objs []types.Object
	want useCounts
}

// checkUseCountsBatch runs multiple use-count checks in a single AST pass across prog.
// Packages for which skipPkg returns true are skipped.
func (prog *program) checkUseCountsBatch(t *testing.T, checks []useCountCheck, skipPkg func(*checkedPackage) bool) {
	t.Helper()
	type checkState struct {
		what   string
		counts map[string]int
		names  []string
		got    map[string][]token.Position
	}
	states := make([]*checkState, len(checks))
	byObj := map[types.Object][]*checkState{}
	for i, c := range checks {
		counts := map[string]int{}
		for _, group := range c.want {
			for name, n := range group {
				prog.checkUnique(t, name)
				if _, ok := counts[name]; ok {
					t.Errorf("%s: two entries for %s", c.what, name)
				}
				counts[name] = n
			}
		}
		st := &checkState{
			what:   c.what,
			counts: counts,
			names:  slices.Sorted(maps.Keys(counts)),
			got:    map[string][]token.Position{},
		}
		states[i] = st
		for _, obj := range c.objs {
			if !slices.Contains(byObj[obj], st) {
				byObj[obj] = append(byObj[obj], st)
			}
		}
	}
	for i := range prog.pkgs {
		p := &prog.pkgs[i]
		if skipPkg != nil && skipPkg(p) {
			continue
		}
		for _, file := range p.files {
			if p.isValidationFile(file) {
				continue
			}
			for _, decl := range file.Decls {
				ast.Inspect(decl, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok {
						return true
					}
					matched := byObj[used(p.info.Uses[id])]
					if len(matched) == 0 {
						return true
					}
					pos := p.fset.Position(id.Pos())
					for _, st := range matched {
						name := strings.TrimPrefix(prog.owner(p, decl, st.names), modulePath+"/internal/")
						if name == "" {
							name = "the declaration of a variable"
						}
						st.got[name] = append(st.got[name], pos)
					}
					return true
				})
			}
		}
	}
	for _, st := range states {
		for _, name := range slices.Sorted(maps.Keys(st.got)) {
			if ps, n := st.got[name], st.counts[name]; len(ps) != n {
				t.Errorf("%v: %s: got %d in %s, want %d", ps[0], st.what, len(ps), name, n)
			}
		}
		for _, name := range st.names {
			if st.got[name] == nil {
				t.Errorf("%s: none in %s: remove it from the list", st.what, name)
			}
		}
	}
}
