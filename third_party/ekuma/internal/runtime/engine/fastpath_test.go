// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"cmp"
	"debug/dwarf"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	_ "embed"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
)

//go:embed execfast.go
var execFastSource string

//go:embed quietexec.go
var execQuietSource string

// fastPathCalls are the calls that the fast paths of the interpreter loop may make: builtins and
// conversions that compile to plain instructions, and helpers that the compiler inlines there.
var fastPathCalls = map[string]bool{
	"len":                                   true,
	"cap":                                   true,
	"min":                                   true,
	"max":                                   true,
	"byte":                                  true,
	"float32":                               true,
	"float64":                               true,
	"int":                                   true,
	"int8":                                  true,
	"int16":                                 true,
	"int32":                                 true,
	"int64":                                 true,
	"uint":                                  true,
	"uint16":                                true,
	"uint32":                                true,
	"uint64":                                true,
	"heap.SamePayload":                      true,
	"heap.Bool":                             true,
	"heap.SetNumber":                        true,
	"heap.SetBigInt64":                      true,
	"heap.Add64":                            true,
	"heap.Sub64":                            true,
	"heap.HasElem4":                         true,
	"heap.HasElem8":                         true,
	"heap.PollerInterrupted":                true,
	"heap.ObjectAllowsDirectElementChanges": true,
	"heap.ObjectClass":                      true,
	"heap.ObjectFn":                         true,
	"heap.ObjectHasProperties":              true,
	"heap.ObjectIsDeque":                    true,
	"heap.ObjectIsExclusive":                true,
	"heap.ObjectIsExclusiveASCII":           true,
	"heap.ObjectIsInterned":                 true,
	"heap.ObjectIsKnownASCII":               true,
	"heap.ObjectIsNumber":                   true,
	"heap.ObjectIsPlainFieldTarget":         true,
	"heap.ObjectIsProto":                    true,
	"heap.ObjectIsSparse":                   true,
	"heap.ObjectKind":                       true,
	"heap.ObjectLength":                     true,
	"heap.ObjectRaw":                        true,
	"heap.ObjectRawString":                  true,
	"heap.ObjectShape":                      true,
	"heap.ObjectShare":                      true,
	"heap.RealmArrayIterEpoch":              true,
	"heap.RealmArrayIterFastNoReturn":       true,
	"heap.RealmArrayIterNext":               true,
	"heap.RealmArrayIterValues":             true,
	"heap.RealmArrayShape":                  true,
	"heap.RealmIntrinsic":                   true,
	"heap.RealmPackedShortString":           true,
	"heap.SpaceMaxBigIntResultBits":         true,
	"heap.SpaceProtoElemsDirty":             true,
	"heap.SpaceProtoEpoch":                  true,
	"heap.TypedArrayFixedLength":            true,
	"heap.TypedArrayIsNumberStore":          true,
	"heap.ValueBigInt64Value":               true,
	"heap.ValueIsBigInt64":                  true,
	"heap.ValueIsHTMLDDA":                   true,
	"heap.ValueRawObject":                   true,
	"heap.ValueShortStringBits":             true,
	"heap.ValueUpdateNumber":                true,
	"bits.Mul64":                            true,
	"numconv.InInt64Range":                  true,
	"shortstrings.IsASCII":                  true,
	"math.Float32frombits":                  true,
	"math.Float32bits":                      true,
	"math.Float64frombits":                  true,
	"math.Float64bits":                      true,
	"pushSample":                            true,

	// Packed numeric array truncation.
	"ag.Key":                     true,
	"heap.ElemsStorageOversized": true,

	// The interned strings that all agents share.
	"heap.Character":   true,
	"heap.EmptyString": true,
}

// fastPathMethods are the methods that the fast paths may call on a value of any name.
var fastPathMethods = map[string]bool{
	"Entry":           true,
	"HasWritableNums": true,
	"Overflow":        true,
	"IsNullish":       true,
	"FirstCleared":    true,
	"top":             true,

	// Value accessors and updaters.
	"Number":      true,
	"IsNumber":    true,
	"IsUndefined": true,
	"IsObject":    true,
	"IsHole":      true,

	// FuncProto accessors.
	"Consts":           true,
	"Globals":          true,
	"Caches":           true,
	"Keys":             true,
	"HeapRegs":         true,
	"InlineFrames":     true,
	"Realm":            true,
	"Leaf":             true,
	"Op":               true,
	"Index2":           true,
	"Cache":            true,
	"Cache2":           true,
	"Cache3":           true,
	"Cache4":           true,
	"Global":           true,
	"Global2":          true,
	"Value":            true,
	"Step":             true,
	"SimpleNewWrapper": true,
	"ReturnedProperty": true,
	"Nparams":          true,
	"NeedsExtra":       true,
	"Nregs":            true,
	"Nclear":           true,
	"PlainReturn":      true,
	"ThisReg":          true,
	"ThisSloppy":       true,

	// Inline cache accessors.
	"First":  true,
	"Second": true,

	"Holder": true,
	"Epoch":  true,
	"Next":   true,

	// The property storage of an object.
	"Kind": true,
	"Ext":  true,

	// Function, nativeInfo, and Upvalue accessors.
	"Code":     true,
	"Upvals":   true,
	"Info":     true,
	"Bound":    true,
	"Extremum": true,
	"Ref":      true,
	"Get":      true,
	"Set":      true,
	"Index":    true,

	// TypedArray and ArrayBuffer accessors.
	"IsLengthTracking": true,
	"ByteOffset":       true,
	"ElementType":      true,
	"ArrayBuffer":      true,
	"Bytes":            true,
	"Size":             true,
	"Shape":            true,
	"Proto":            true,

	"ExtendElems":    true,
	"ExtendSlots":    true,
	"SetShape":       true,
	"SetLength":      true,
	"BoxedElemCount": true,
	"BoxedElemRoom":  true,
	"Elem":           true,
	"ElemRef":        true,
	"ElemsShared":    true,
	"SetElem":        true,
	"SlotCount":      true,
	"SlotRoom":       true,
	"Slot":           true,
	"SlotRef":        true,
	"SetSlot":        true,

	// Packed numeric array storage.
	"IsPacked":     true,
	"IsPackedNums": true,
	"IsPackedInts": true,
	"NumCount":     true,
	"NumRoom":      true,
	"Nums":         true,
	"Num":          true,
	"SetNum":       true,
	"ExtendNums":   true,
	"Ints":         true,
	"Int":          true,
	"SetInt":       true,
	"ExtendInts":   true,

	// The text of a string, in the words of its slots.
	"TailBuf":      true,
	"DequeBuf":     true,
	"SetBufText":   true,
	"SetDequeText": true,
	"Start":        true,
	"End":          true,
	"Cap":          true,
	"Buf":          true,
	"SetStart":     true,
	"SetEnd":       true,
	"Len":          true,
	"Room":         true,
	"Extend":       true,

	// Instr flag accessors.
	"FuseNext":     true,
	"FuseCompound": true,
}

// TestExecFastPathsCallNothing tests that the fast interpreter calls no function and allocates nothing.
func TestExecFastPathsCallNothing(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "execfast.go", execFastSource, 0)
	if err != nil {
		t.Fatal(err)
	}
	fast := fastPath(f)
	if fast == nil {
		t.Fatal("no body of (*agent).execFast")
	}
	t.Run("source", func(t *testing.T) {
		usedCalls := map[string]bool{}
		usedMethods := map[string]bool{}
		for _, s := range fast {
			testFastPathSource(t, fset, s, usedCalls, usedMethods)
		}
		for _, name := range slices.Sorted(maps.Keys(fastPathCalls)) {
			if !usedCalls[name] {
				t.Errorf("fastPathCalls[%q] is unused; remove it", name)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(fastPathMethods)) {
			if !usedMethods[name] {
				t.Errorf("fastPathMethods[%q] is unused; remove it", name)
			}
		}
	})
	t.Run("compiled", func(t *testing.T) {
		testFastPathCode(t)
	})
}

// testFastPathSource tests that the fast path s calls only the functions that fastPathCalls and
// fastPathMethods list, apart from the checks of builds with the build tag ekumavalidate.
func testFastPathSource(t *testing.T, fset *token.FileSet, s ast.Stmt, usedCalls, usedMethods map[string]bool) {
	// An assertion to a pointer type that reports its success compiles to a comparison of the
	// type word.
	commaOK := map[*ast.TypeAssertExpr]bool{}
	ast.Inspect(s, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == 2 && len(n.Rhs) == 1 {
				if a, ok := n.Rhs[0].(*ast.TypeAssertExpr); ok {
					if _, ok := a.Type.(*ast.StarExpr); ok {
						commaOK[a] = true
					}
				}
			}
		case *ast.TypeAssertExpr:
			if !commaOK[n] {
				t.Errorf("%v: %T", fset.Position(n.Pos()), n)
			}
		case *ast.IfStmt:
			// validateExec is false in the build that the compiled code is tested in.
			if id, ok := n.Cond.(*ast.Ident); ok && id.Name == "validateExec" && n.Else == nil {
				return false
			}
		case *ast.CallExpr:
			name := types.ExprString(n.Fun)
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && fastPathMethods[sel.Sel.Name] {
				usedMethods[sel.Sel.Name] = true
				return true
			}
			if fastPathCalls[name] {
				usedCalls[name] = true
			} else {
				t.Errorf("%v: call of %s", fset.Position(n.Pos()), name)
			}
		case *ast.FuncLit, *ast.GoStmt, *ast.DeferStmt, *ast.SendStmt, *ast.SelectStmt:
			t.Errorf("%v: %T", fset.Position(n.Pos()), n)
		case *ast.CompositeLit:
			if _, ok := n.Type.(*ast.Ident); !ok && types.ExprString(n.Type) != "heap.Value" {
				t.Errorf("%v: literal of %s", fset.Position(n.Pos()), types.ExprString(n.Type))
			}
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				t.Errorf("%v: channel receive", fset.Position(n.Pos()))
			}
			if _, ok := n.X.(*ast.CompositeLit); ok && n.Op == token.AND {
				t.Errorf("%v: allocation", fset.Position(n.Pos()))
			}
		case *ast.BinaryExpr:
			for _, x := range []ast.Expr{n.X, n.Y} {
				if l, ok := x.(*ast.BasicLit); ok && l.Kind == token.STRING {
					t.Errorf("%v: string concatenation", fset.Position(n.Pos()))
				}
			}
		}
		return true
	})
}

// testFastPathCode checks the fast interpreter in test binaries built with default settings.
// On amd64 and arm64 hosts it checks both linux/amd64 and linux/arm64 for unexpected
// calls and dispatch spills. In short mode it checks only the host target.
func testFastPathCode(t *testing.T) {
	// On 386, the fast paths call runtime functions that convert between floats and integers, and
	// on 386 and wasm their interrupt check is a call.
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skipf("the fast paths are not call-free on %s", runtime.GOARCH)
	}
	gocmd, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("no go command: %v", err)
	}
	type target struct {
		goos   string
		goarch string
	}
	targets := []target{{
		goos:   runtime.GOOS,
		goarch: runtime.GOARCH,
	}}
	if !testing.Short() {
		targets = []target{
			{
				goos:   "linux",
				goarch: "amd64",
			},
			{
				goos:   "linux",
				goarch: "arm64",
			},
		}
	}
	for _, tgt := range targets {
		t.Run(tgt.goos+"/"+tgt.goarch, func(t *testing.T) {
			checkFastPathTarget(t, gocmd, tgt.goos, tgt.goarch)
		})
	}
}

func checkFastPathTarget(t *testing.T, gocmd, goos, goarch string) {
	t.Helper()
	// The binary of a running test has no symbol table, so build one that has.
	bin := filepath.Join(t.TempDir(), "engine_"+goos+"_"+goarch+".test")
	build := exec.Command(gocmd, "test", "-c", "-o", bin, ".")
	build.Env = append(os.Environ(), "GOFLAGS=", "GOOS="+goos, "GOARCH="+goarch)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go test -c (%s/%s): %v\n%s", goos, goarch, err, out)
	}

	agent := reflect.TypeFor[engine.ExecutionContext]().PkgPath() + ".(*agent)."
	checkQuietLookups(t, disassemble(t, gocmd, bin, agent+"execQuiet"))
	execName := agent + "execFast"
	code := disassemble(t, gocmd, bin, execName)

	d, err := openDWARF(goos, bin)
	if err != nil {
		t.Fatal(err)
	}
	inlined, entry, err := inlinedCalls(d, execName)
	if err != nil {
		t.Fatal(err)
	}
	if entry != code[0].addr {
		t.Fatalf("%s starts at %#x in the debugging information and at %#x in go tool objdump", execName, entry, code[0].addr)
	}
	if len(inlined) == 0 {
		t.Fatalf("the debugging information has no function inlined into %s", execName)
	}

	reported := map[string]bool{}
	for _, in := range code {
		if in.op != "CALL" || keepsRegisters(in.args) {
			continue
		}
		line := execLine(inlined, in)
		msg := fmt.Sprintf("execfast.go:%d: call of %s", line, in.args)
		if in.pos != "execfast.go:"+strconv.Itoa(line) {
			msg += " at " + in.pos
		}
		if !reported[msg] {
			reported[msg] = true
			t.Error(msg)
		}
	}

	checkDispatchLoopHeadSpills(t, goarch, code)
}

func disassemble(t *testing.T, gocmd, bin, name string) []objdumpInstruction {
	t.Helper()
	objdump := exec.Command(gocmd, "tool", "objdump", "-s", "^"+regexp.QuoteMeta(name)+"$", bin)
	// The tool is for the host, whatever the target of the test is.
	objdump.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return k == "GOOS" || k == "GOARCH" || k == "GOFLAGS"
	})
	var stderr strings.Builder
	objdump.Stderr = &stderr
	out, err := objdump.Output()
	if err != nil {
		t.Fatalf("go tool objdump: %v\n%s", err, stderr.String())
	}
	code := parseObjdump(string(out))
	if len(code) == 0 {
		t.Fatalf("go tool objdump listed no code of %s", name)
	}
	return code
}

// A large execQuiet can exceed the compiler's threshold for inlining these
// lookups, adding a call to every iteration of method and array loops.
func checkQuietLookups(t *testing.T, code []objdumpInstruction) {
	t.Helper()
	for _, in := range code {
		if in.op == "CALL" && (strings.HasSuffix(in.args, ".EntryPoly(SB)") || strings.HasSuffix(in.args, ".HasElementAt(SB)")) {
			t.Errorf("%s: unexpected call to %s in execQuiet", in.pos, in.args)
		}
	}
}

// checkDispatchLoopHeadSpills verifies that the main opcode-dispatch jump-table block at the top
// of (*agent).execFast does not regress in register spills to the stack frame.
func checkDispatchLoopHeadSpills(t *testing.T, goarch string, code []objdumpInstruction) {
	t.Helper()
	jumpIdx := -1
	for idx, in := range code {
		if in.op != "JMP" {
			continue
		}
		if goarch == "arm64" {
			if strings.HasPrefix(in.args, "(") {
				jumpIdx = idx
				break
			}
		} else if strings.Contains(in.args, "(") && !strings.HasSuffix(in.args, "(PC)") {
			jumpIdx = idx
			break
		}
	}
	if jumpIdx < 0 {
		t.Fatal("(*agent).execFast: main opcode-dispatch indirect jump not found in objdump output")
	}
	spills := 0
	for idx := jumpIdx - 1; idx >= 0; idx-- {
		in := code[idx]
		if goarch == "arm64" {
			if in.op == "JMP" || strings.HasPrefix(in.op, "B") || strings.HasPrefix(in.op, "CB") || strings.HasPrefix(in.op, "TB") {
				break
			}
			if last := strings.LastIndex(in.args, ", "); last >= 0 {
				dst := in.args[last+2:]
				if strings.HasSuffix(dst, "(RSP)") && (strings.HasPrefix(in.op, "MOV") || strings.HasPrefix(in.op, "FMOV") || strings.HasPrefix(in.op, "ST")) {
					spills++
				}
			}
		} else {
			if strings.HasPrefix(in.op, "J") {
				break
			}
			if last := strings.LastIndex(in.args, ", "); last >= 0 {
				dst := in.args[last+2:]
				if strings.HasSuffix(dst, "(SP)") && strings.HasPrefix(in.op, "MOV") {
					spills++
				}
			}
		}
	}
	maxSpills := 0
	if goarch == "amd64" {
		maxSpills = 2
	}
	if spills > maxSpills {
		t.Errorf("(*agent).execFast (%s) dispatch loop head has %d stack spills before %s %s, want <= %d",
			goarch, spills, code[jumpIdx].op, code[jumpIdx].args, maxSpills)
	}
}

// keepsRegisters allows write barriers, panics and entry stubs for growing the Go stack.
func keepsRegisters(target string) bool {
	return strings.HasPrefix(target, "runtime.gcWriteBarrier") ||
		strings.HasPrefix(target, "runtime.panic") ||
		strings.HasPrefix(target, "runtime.morestack")
}

// objdumpInstruction is an instruction that go tool objdump lists.
type objdumpInstruction struct {
	addr uint64
	// pos is the file and line of the instruction in the innermost inlined function.
	pos  string
	op   string
	args string
}

// parseObjdump returns the instructions in out, an output of go tool objdump.
func parseObjdump(out string) []objdumpInstruction {
	var code []objdumpInstruction
	for line := range strings.Lines(out) {
		// The position, the address, the encoding, the operation and its arguments.
		fs := strings.Fields(line)
		if len(fs) < 4 || fs[0] == "TEXT" {
			continue
		}
		addr, err := strconv.ParseUint(strings.TrimPrefix(fs[1], "0x"), 16, 64)
		if err != nil {
			continue
		}
		code = append(code, objdumpInstruction{
			addr: addr,
			pos:  fs[0],
			op:   fs[3],
			args: strings.Join(fs[4:], " "),
		})
	}
	return code
}

// openDWARF returns the debugging information of the executable file at path.
func openDWARF(goos, path string) (*dwarf.Data, error) {
	switch goos {
	case "darwin", "ios":
		f, err := macho.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return f.DWARF()
	case "windows":
		f, err := pe.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return f.DWARF()
	default:
		f, err := elf.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return f.DWARF()
	}
}

// inlinedCall is a range of addresses that the code of an inlined function takes up.
type inlinedCall struct {
	lo, hi uint64
	// line is the line of the call in the function that the code is inlined into.
	line int
}

// inlinedCalls returns the address ranges of the outermost functions inlined into the function
// fn, sorted by address, and the entry address of fn.
func inlinedCalls(d *dwarf.Data, fn string) ([]inlinedCall, uint64, error) {
	r := d.Reader()
	for {
		e, err := r.Next()
		if err != nil {
			return nil, 0, err
		}
		if e == nil {
			return nil, 0, fmt.Errorf("no debugging information for %s", fn)
		}
		if e.Tag == dwarf.TagCompileUnit {
			continue
		}
		if e.Tag != dwarf.TagSubprogram || e.Val(dwarf.AttrName) != fn || !e.Children {
			r.SkipChildren()
			continue
		}
		entry, _ := e.Val(dwarf.AttrLowpc).(uint64)
		var calls []inlinedCall
		for depth := 1; depth > 0; {
			e, err := r.Next()
			if err != nil {
				return nil, 0, err
			}
			if e == nil {
				break
			}
			switch {
			case e.Tag == 0:
				depth--
			case e.Tag == dwarf.TagInlinedSubroutine:
				line, _ := e.Val(dwarf.AttrCallLine).(int64)
				ranges, err := d.Ranges(e)
				if err != nil {
					return nil, 0, err
				}
				for _, rg := range ranges {
					calls = append(calls, inlinedCall{
						lo:   rg[0],
						hi:   rg[1],
						line: int(line),
					})
				}
				// Functions inlined into this one are at the same line of fn.
				r.SkipChildren()
			case e.Children:
				depth++
			}
		}
		slices.SortFunc(calls, func(a, b inlinedCall) int {
			return cmp.Compare(a.lo, b.lo)
		})
		return calls, entry, nil
	}
}

// execLine returns the line of execfast.go that the instruction in belongs to, outside every
// function inlined into its function, or 0. inlined is the result of inlinedCalls for its
// function.
func execLine(inlined []inlinedCall, in objdumpInstruction) int {
	i, _ := slices.BinarySearchFunc(inlined, in.addr, func(c inlinedCall, addr uint64) int {
		return cmp.Compare(c.lo, addr+1)
	})
	if i > 0 && in.addr < inlined[i-1].hi {
		return inlined[i-1].line
	}
	file, line, ok := strings.Cut(in.pos, ":")
	if !ok || file != "execfast.go" {
		return 0
	}
	n, _ := strconv.Atoi(line)
	return n
}

// fastPath returns the body of (*agent).execFast.
func fastPath(f *ast.File) []ast.Stmt {
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == "execFast" && fn.Recv != nil {
			return fn.Body.List
		}
	}
	return nil
}

// TestNoUnallowlistedNegatedValidateExec enforces that interpreter fast paths never hide behind
// !validateExec (or validateExec == false) to bypass runtime validation.
func TestNoUnallowlistedNegatedValidateExec(t *testing.T) {
	t.Parallel()
	files, err := os.ReadDir(".")
	if err != nil {
		if runtime.GOOS == "js" {
			t.Skipf("engine source directory unavailable in browser: %v", err)
		}
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var checked bool
	for _, file := range files {
		name := file.Name()
		if file.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		checked = true
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.UnaryExpr:
				if isNegatedValidateExec(node) {
					t.Errorf("%v: forbidden negated validateExec", fset.Position(node.Pos()))
					return false
				}
			case *ast.BinaryExpr:
				if isValidateExecFalseComparison(node) {
					t.Errorf("%v: forbidden negated validateExec comparison", fset.Position(node.Pos()))
					return false
				}
			}
			return true
		})
	}
	if !checked {
		if runtime.GOOS == "js" {
			t.Skip("engine source files unavailable in browser")
		}
		t.Error("no engine source files found")
	}
}

func unwrapParens(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

func isValidateExecIdent(e ast.Expr) bool {
	id, ok := unwrapParens(e).(*ast.Ident)
	return ok && id.Name == "validateExec"
}

func isNegatedValidateExec(u *ast.UnaryExpr) bool {
	return u.Op == token.NOT && isValidateExecIdent(u.X)
}

func isValidateExecFalseComparison(b *ast.BinaryExpr) bool {
	if b.Op != token.EQL && b.Op != token.NEQ {
		return false
	}
	isBool := func(e ast.Expr, name string) bool {
		id, ok := unwrapParens(e).(*ast.Ident)
		return ok && id.Name == name
	}
	if b.Op == token.EQL {
		return isValidateExecIdent(b.X) && isBool(b.Y, "false") ||
			isBool(b.X, "false") && isValidateExecIdent(b.Y)
	}
	return isValidateExecIdent(b.X) && isBool(b.Y, "true") ||
		isBool(b.X, "true") && isValidateExecIdent(b.Y)
}

// fusionHeads collects the dispatch keys of the bytecode fusion predicates.
func fusionHeads(t *testing.T) map[string]bool {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../../bytecode/flow.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	heads := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		switch fn.Name.Name {
		case "fusionPair", "fusionTriple", "CanFusePair":
		default:
			continue
		}
		for _, stmt := range fn.Body.List {
			sw, ok := stmt.(*ast.SwitchStmt)
			if !ok {
				continue
			}
			for _, clause := range sw.Body.List {
				for _, key := range clause.(*ast.CaseClause).List {
					heads[key.(*ast.Ident).Name] = true
				}
			}
		}
	}
	return heads
}

func usesFusion(cc *ast.CaseClause) bool {
	lookahead := func(base, index ast.Expr) bool {
		if call, ok := base.(*ast.CallExpr); ok {
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Code" {
				return false
			}
		} else if id, ok := base.(*ast.Ident); !ok || id.Name != "code" {
			return false
		}
		if sum, ok := index.(*ast.BinaryExpr); ok && sum.Op == token.ADD {
			index = sum.X
		}
		id, ok := index.(*ast.Ident)
		return ok && id.Name == "pc"
	}
	for node := range ast.Preorder(cc) {
		switch n := node.(type) {
		case *ast.SelectorExpr:
			switch n.Sel.Name {
			case "FuseNext", "FuseCompound":
				// Return resumes a fusion headed by the caller's OpCallUndef.
				if id, ok := n.X.(*ast.Ident); !ok || id.Name != "caller" {
					return true
				}
			case "FlagUnrollIncGetIndex":
				return true
			}
		case *ast.IndexExpr:
			if lookahead(n.X, n.Index) {
				return true
			}
		case *ast.SliceExpr:
			if lookahead(n.X, n.Low) {
				return true
			}
		}
	}
	return false
}

func TestTierDispatchSSOT(t *testing.T) {
	byName := make(map[string]bytecode.Opcode, bytecode.NumOpcodes)
	for op := range bytecode.Opcode(bytecode.NumOpcodes) {
		byName[op.String()] = op
	}

	heads := fusionHeads(t)
	collectSwitchOps := func(filename, src, funcName string) (map[bytecode.Opcode]bool, []*ast.CaseClause) {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", filename, err)
		}
		var fn *ast.FuncDecl
		for _, decl := range f.Decls {
			if d, ok := decl.(*ast.FuncDecl); ok && d.Name.Name == funcName {
				fn = d
				break
			}
		}
		if fn == nil {
			t.Fatalf("%s: function %s not found", filename, funcName)
		}
		var mainSwitch *ast.SwitchStmt
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if mainSwitch != nil {
				return false
			}
			sw, ok := n.(*ast.SwitchStmt)
			if !ok {
				return true
			}
			sel, ok := sw.Tag.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if ok && id.Name == "i" && sel.Sel.Name == "Op" {
				mainSwitch = sw
				return false
			}
			return true
		})
		if mainSwitch == nil {
			t.Fatalf("%s: switch i.Op not found in %s", filename, funcName)
		}
		seen := make(map[bytecode.Opcode]bool)
		var clauses []*ast.CaseClause
		for _, stmt := range mainSwitch.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok || len(cc.List) == 0 {
				continue
			}
			clauses = append(clauses, cc)
			fuses := usesFusion(cc)
			var ops []bytecode.Opcode
			for _, expr := range cc.List {
				sel, ok := expr.(*ast.SelectorExpr)
				if !ok {
					t.Errorf("%s: unexpected case expr %T", filename, expr)
					continue
				}
				op, ok := byName[sel.Sel.Name]
				if !ok {
					t.Errorf("%s: unknown opcode %s", filename, sel.Sel.Name)
					continue
				}
				seen[op] = true
				ops = append(ops, op)
			}
			for _, op := range ops {
				if !fuses || heads[op.String()] || op.IsCoupledHead() {
					continue
				}
				// The shared call case reads the next instruction for GetMethod
				// and uses the addition flag only for CallUndef.
				if (op == bytecode.OpCall || op == bytecode.OpCallCall) &&
					slices.Contains(ops, bytecode.OpGetMethod) && slices.Contains(ops, bytecode.OpCallUndef) {
					continue
				}
				t.Errorf("%s: %s uses fusion without a bytecode rule", fset.Position(cc.Pos()), op)
			}
		}
		return seen, clauses
	}

	fastOps, _ := collectSwitchOps("execfast.go", execFastSource, "execFast")
	for op := range bytecode.Opcode(bytecode.NumOpcodes) {
		if fastOps[op] != op.InExecFast() {
			t.Errorf("execFast vs InExecFast mismatch for %s: switch=%v, SSOT=%v", op, fastOps[op], op.InExecFast())
		}
	}

	quietOps, quietClauses := collectSwitchOps("quietexec.go", execQuietSource, "execQuiet")
	for op := range bytecode.Opcode(bytecode.NumOpcodes) {
		if quietOps[op] != op.InExecQuiet() {
			t.Errorf("execQuiet vs InExecQuiet mismatch for %s: switch=%v, SSOT=%v", op, quietOps[op], op.InExecQuiet())
		}
	}

	for _, cc := range quietClauses {
		var nonFast []bytecode.Opcode
		for _, expr := range cc.List {
			sel, ok := expr.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			if op, ok := byName[sel.Sel.Name]; ok && !op.InExecFast() {
				nonFast = append(nonFast, op)
			}
		}
		if len(nonFast) == 0 {
			continue
		}
		setsQuietOp := false
		for _, stmt := range cc.Body {
			ast.Inspect(stmt, func(n ast.Node) bool {
				as, ok := n.(*ast.AssignStmt)
				if !ok || len(as.Lhs) != 1 {
					return true
				}
				if id, ok := as.Lhs[0].(*ast.Ident); ok && id.Name == "quietOp" {
					setsQuietOp = true
					return false
				}
				return true
			})
		}
		if !setsQuietOp {
			t.Errorf("execQuiet case for !InExecFast opcodes %v does not set quietOp", nonFast)
		}
	}
}
