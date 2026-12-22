// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"math"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xstrings"
)

// getFlags returns ToString(Get(r, "flags")).
func getFlags(cx *engine.ExecutionContext, r *value.Object) value.Value {
	return cx.ToStringValue(cx.Get(r, value.NamedKey(cx.Key(value.KeyFlags))))
}

// getMatchFlags reports whether ToString(Get(r, "flags")) contains g, and whether it contains u or v.
func getMatchFlags(cx *engine.ExecutionContext, r *value.Object) (global, fullUnicode bool) {
	if m := cx.Quiet().UnmodifiedRegExpMatcher(r); m != nil {
		f := m.Flags()
		return f&regexp.FlagGlobal != 0, f&(regexp.FlagUnicode|regexp.FlagUnicodeSets) != 0
	}
	flags := getFlags(cx, r).String()
	return wtf8.IndexByte(cx, flags, 'g') >= 0, wtf8.IndexByte(cx, flags, 'u') >= 0 || wtf8.IndexByte(cx, flags, 'v') >= 0
}

// getLastIndex returns ToLength(Get(r, "lastIndex")).
func getLastIndex(cx *engine.ExecutionContext, r *value.Object) int64 {
	v, ok := cx.Quiet().RegExpLastIndex(r)
	if !ok {
		v = cx.Get(r, value.NamedKey(cx.Key(value.KeyLastIndex)))
	}
	if v.IsNumber() {
		return numericLastIndex(v.Number())
	}
	return numconv.ToLength(cx.ToNumber(v))
}

func numericLastIndex(n float64) int64 {
	if n >= 0 && n <= numconv.MaxSafeInteger {
		return int64(n)
	}
	return numconv.ToLength(n)
}

func setLastIndex(cx *engine.ExecutionContext, r *value.Object, n int64) {
	if !cx.Quiet().SetRegExpLastIndex(r, value.Number(float64(n))) {
		cx.Set(r, value.NamedKey(cx.Key(value.KeyLastIndex)), value.Number(float64(n)))
	}
}

// builtinExecRaw implements RegExpBuiltinExec from the use of lastIndex, which is the value of
// the property converted to a length, up to the creation of the match array.
// It returns the code unit indices of the captures, which are valid until the next match,
// or nil when there is no match.
func builtinExecRaw(cx *engine.ExecutionContext, r *value.Object, s value.Value, lastIndex int64) []int {
	re := r.RegExpMatcher()
	f := re.Flags()
	global, sticky := f&regexp.FlagGlobal != 0, f&regexp.FlagSticky != 0
	if !global && !sticky {
		lastIndex = 0
	}
	// No string is shorter than a lastIndex of 0, which matches that are neither global nor sticky
	// start at.
	if lastIndex > 0 && lastIndex > int64(s.StringLength()) {
		if global || sticky {
			setLastIndex(cx, r, 0)
		}
		return nil
	}
	caps, err := cx.Quiet().MatchRegExp(re, s, int(lastIndex))
	if err != nil {
		cx.ThrowRangeError("maximum call stack size exceeded")
	}
	if caps == nil {
		if global || sticky {
			setLastIndex(cx, r, 0)
		}
		return nil
	}
	if global || sticky {
		setLastIndex(cx, r, int64(caps[1]))
	}
	cx.Quiet().RecordRegExpMatch(r, s, caps)
	return caps
}

// groupsObject returns the groups object of a match of re, or undefined when re has no named groups.
func groupsObject(cx *engine.ExecutionContext, re *regexp.Regexp, vals func(i int) value.Value) value.Value {
	names := re.Names()
	if len(names) == 0 {
		return value.Undefined
	}
	g := cx.NewObject(nil)
	if !re.HasDuplicateNames() {
		for i := 1; i <= re.GroupCount(); i++ {
			cx.PollAt(int64(i))
			name := re.GroupName(i)
			if name == "" {
				continue
			}
			cx.CreateDataPropertyOrThrow(g, value.NamedKey(cx.Intern(name)), vals(i))
		}
		return value.ObjectValue(g)
	}
	matched := map[wtf8.String]bool{}
	for i := 1; i <= re.GroupCount(); i++ {
		cx.PollAt(int64(i))
		name := re.GroupName(i)
		if name == "" || matched[name] {
			continue
		}
		v := vals(i)
		if !v.IsUndefined() {
			matched[name] = true
		}
		cx.CreateDataPropertyOrThrow(g, value.NamedKey(cx.Intern(name)), v)
	}
	return value.ObjectValue(g)
}

// builtinExec implements RegExpBuiltinExec.
func builtinExec(cx *engine.ExecutionContext, r *value.Object, s value.Value) value.Value {
	// Converting lastIndex can run JavaScript that recompiles r.
	lastIndex := getLastIndex(cx, r)
	caps := builtinExecRaw(cx, r, s, lastIndex)
	if caps == nil {
		return value.Null
	}
	re := r.RegExpMatcher()
	n := re.GroupCount()
	if int64(n)+1 > value.MaxValueSliceLen() || re.Flags()&regexp.FlagHasIndices != 0 && value.MaxValueSliceLen() < 2 {
		cx.ThrowRangeError("invalid array length")
	}
	index := value.Number(float64(caps[0]))
	nprops := 3
	if re.Flags()&regexp.FlagHasIndices != 0 {
		nprops = 4
	} else if n == 0 {
		_, matched, literal := r.RegExpLiteral()
		if literal {
			matched = cx.CopyString(matched)
		} else {
			matched = cx.Quiet().LastMatchCapture(s, caps, 0)
		}
		return value.ObjectValue(cx.NewLiteralMatchResult(matched, index, s))
	}
	a := cx.NewArrayWithRoom(n+1, nprops)
	for i := 0; i <= n; i++ {
		cx.PollAt(int64(i))
		a.SetElement(int64(i), cx.Quiet().LastMatchCapture(s, caps, i))
	}
	var pairs []value.Value
	if re.Flags()&regexp.FlagHasIndices != 0 {
		pairs = engine.MakeValues(cx, int64(n+1))
		for i := range pairs {
			cx.PollAt(int64(i))
			if caps[2*i] >= 0 {
				pairs[i] = value.ObjectValue(cx.NewArrayPair(
					value.Number(float64(caps[2*i])),
					value.Number(float64(caps[2*i+1])),
				))
			}
		}
	}
	groups := groupsObject(cx, re, func(i int) value.Value {
		v, _ := value.Element(a, int64(i))
		return v
	})
	if pairs == nil {
		cx.DefineMatchResultProperties(a, index, s, groups)
		return value.ObjectValue(a)
	}
	ia := cx.NewArray(pairs)
	cx.CreateDataPropertyOrThrow(ia, value.NamedKey(cx.Key(value.KeyGroups)), groupsObject(cx, re, func(i int) value.Value { return pairs[i] }))
	cx.DefineMatchResultPropertiesWithIndices(a, index, s, groups, value.ObjectValue(ia))
	return value.ObjectValue(a)
}

// execMatch performs RegExpExec, returning capture indices or the result object, or both nil for no match.
func execMatch(cx *engine.ExecutionContext, r *value.Object, s value.Value) ([]int, *value.Object) {
	var exec, index value.Value
	if cx.Quiet().UnmodifiedRegExpMatcher(r) != nil {
		index, _ = cx.Quiet().RegExpLastIndex(r)
		exec = value.ObjectValue(cx.Intrinsic(value.IntrinsicRegExpPrototypeExec))
	} else {
		// The callers execute r once per match.
		cx.PollStep()
		exec = cx.Get(r, value.NamedKey(cx.Key(value.KeyExec)))
		if exec.IsObject() && exec.Object() == cx.Intrinsic(value.IntrinsicRegExpPrototypeExec) && r.RegExpMatcher() != nil {
			if d, _ := cx.GetOwnProperty(r, value.NamedKey(cx.Key(value.KeyLastIndex))); d.Writable() {
				index = d.Value()
			}
		}
	}
	// With a writable numeric lastIndex, the original exec can run without a native frame.
	// Coercion can otherwise run JavaScript, and a read-only lastIndex can throw on a write.
	if index.IsNumber() {
		return builtinExecRaw(cx, r, s, numericLastIndex(index.Number())), nil
	}
	result := regExpExecWith(cx, r, s, exec)
	if result.IsNull() {
		return nil, nil
	}
	return nil, result.Object()
}

// cloneRegExp returns a new RegExp object with the pattern src and the flags flags. It does what
// Construct(%RegExp%, « r, flags ») does for a RegExp object r with the source src for which
// [quiet.Context.UnmodifiedRegExpMatcher] returns a matcher.
func cloneRegExp(cx *engine.ExecutionContext, src wtf8.String, flags value.Value) *value.Object {
	return cx.RegExpInitialize(cx.RegExpAlloc(cx.Intrinsic(value.IntrinsicRegExp)), cx.NewString(src), flags)
}

// regExpExecWith implements RegExpExec with the value of r.exec already read.
func regExpExecWith(cx *engine.ExecutionContext, r *value.Object, s value.Value, exec value.Value) value.Value {
	if exec.IsCallable() {
		res := cx.Call(exec.Object(), value.ObjectValue(r), s)
		if !res.IsObject() && !res.IsNull() {
			cx.ThrowTypeError("the result of a RegExp exec method must be an object or null")
		}
		return res
	}
	if r.RegExpMatcher() == nil {
		cx.ThrowTypeError("RegExp exec method called on an incompatible receiver")
	}
	return builtinExec(cx, r, s)
}

// regExpExec implements RegExpExec.
func regExpExec(cx *engine.ExecutionContext, r *value.Object, s value.Value) value.Value {
	// The caller may execute r many times.
	cx.PollStep()
	exec := cx.Get(r, value.NamedKey(cx.Key(value.KeyExec)))
	return regExpExecWith(cx, r, s, exec)
}

// isRegExp implements IsRegExp.
func isRegExp(cx *engine.ExecutionContext, v value.Value) bool {
	if !v.IsObject() {
		return false
	}
	if m := cx.GetV(v, cx.WellKnownSymbol(value.SymbolMatch)); !m.IsUndefined() {
		return value.ToBoolean(m)
	}
	return v.Object().IsRegExpObject()
}

// requireGlobalRegExp throws the TypeError of String.prototype[name] when o is a RegExp
// object, by IsRegExp, whose flags do not include g.
func requireGlobalRegExp(cx *engine.ExecutionContext, o *value.Object, name string) {
	var global bool
	if m := cx.Quiet().UnmodifiedRegExpMatcher(o); m != nil {
		global = m.Flags()&regexp.FlagGlobal != 0
	} else {
		if !isRegExp(cx, value.ObjectValue(o)) {
			return
		}
		flags := cx.GetV(value.ObjectValue(o), cx.Intern("flags"))
		cx.RequireObjectCoercible(flags, "String.prototype."+name)
		global = wtf8.IndexByte(cx, cx.ToString(flags), 'g') >= 0
	}
	if !global {
		cx.ThrowTypeError(name + " must be called with a global RegExp")
	}
}

// regExpCreate implements RegExpCreate.
func regExpCreate(cx *engine.ExecutionContext, p, f value.Value) *value.Object {
	return cx.RegExpInitialize(cx.RegExpAlloc(cx.Intrinsic(value.IntrinsicRegExp)), p, f)
}

// speciesConstructor implements SpeciesConstructor.
func speciesConstructor(cx *engine.ExecutionContext, o *value.Object, def *value.Object) *value.Object {
	c := cx.Get(o, value.NamedKey(cx.Key(value.KeyConstructor)))
	if c.IsUndefined() {
		return def
	}
	if !c.IsObject() {
		cx.ThrowTypeError("object.constructor is not an object")
	}
	s := cx.GetV(c, cx.WellKnownSymbol(value.SymbolSpecies))
	if s.IsNullish() {
		return def
	}
	if s.IsObject() && cx.IsConstructor(s.Object()) {
		return s.Object()
	}
	cx.ThrowTypeError("object.constructor[Symbol.species] is not a constructor")
	return nil
}

// escapeRegExpPattern implements EscapeRegExpPattern.
func escapeRegExpPattern(cx *engine.ExecutionContext, src wtf8.String) wtf8.String {
	if src == "" {
		return "(?:)"
	}
	var needsEscape bool
	for i := 0; i < len(src); {
		if i > 0 {
			cx.Poll()
		}
		end := wtf8.ChunkEnd(src, i+min(mapChunk, len(src)-i))
		if strings.ContainsAny(string(src[i:end]), "/\n\r\u2028\u2029") {
			needsEscape = true
			break
		}
		i = end
	}
	if !needsEscape {
		return src
	}
	var b strings.Builder
	b.Grow(min(len(src), mapChunk))
	var pacer poll.Pacer
	inClass := false
	for i := 0; i < len(src); i++ {
		pacer.Step(cx)
		c := src[i]
		switch c {
		case '\\':
			b.WriteByte(c)
			if i+1 < len(src) {
				i++
				switch rest := src[i:]; {
				case rest[0] == '\n':
					b.WriteString("n")
				case rest[0] == '\r':
					b.WriteString("r")
				case strings.HasPrefix(string(rest), "\u2028"):
					b.WriteString("u2028")
					i += 2
				case strings.HasPrefix(string(rest), "\u2029"):
					b.WriteString("u2029")
					i += 2
				default:
					b.WriteByte(src[i])
				}
			}
			checkStringLength(cx, b.Len()+len(src)-i-1)
			continue
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				b.WriteString("\\/")
				checkStringLength(cx, b.Len()+len(src)-i-1)
				continue
			}
		case '\n':
			b.WriteString("\\n")
			checkStringLength(cx, b.Len()+len(src)-i-1)
			continue
		case '\r':
			b.WriteString("\\r")
			checkStringLength(cx, b.Len()+len(src)-i-1)
			continue
		case 0xE2:
			if i+2 < len(src) && src[i+1] == 0x80 && (src[i+2] == 0xA8 || src[i+2] == 0xA9) {
				if src[i+2] == 0xA8 {
					b.WriteString("\\u2028")
				} else {
					b.WriteString("\\u2029")
				}
				i += 2
				checkStringLength(cx, b.Len()+len(src)-i-1)
				continue
			}
		}
		b.WriteByte(c)
	}
	return wtf8.String(b.String())
}

// flagProps lists the flag accessors of RegExp.prototype in the order of the flags getter.
var flagProps = []struct {
	name   string
	key    value.CommonKey
	flag   regexp.Flags
	getter value.Native
}{
	{
		name:   "hasIndices",
		key:    value.KeyHasIndices,
		flag:   regexp.FlagHasIndices,
		getter: engine.RegisterNative(regExpFlagNative("hasIndices", regexp.FlagHasIndices)),
	},
	{
		name:   "global",
		key:    value.KeyGlobal,
		flag:   regexp.FlagGlobal,
		getter: engine.RegisterNative(regExpFlagNative("global", regexp.FlagGlobal)),
	},
	{
		name:   "ignoreCase",
		key:    value.KeyIgnoreCase,
		flag:   regexp.FlagIgnoreCase,
		getter: engine.RegisterNative(regExpFlagNative("ignoreCase", regexp.FlagIgnoreCase)),
	},
	{
		name:   "multiline",
		key:    value.KeyMultiline,
		flag:   regexp.FlagMultiline,
		getter: engine.RegisterNative(regExpFlagNative("multiline", regexp.FlagMultiline)),
	},
	{
		name:   "dotAll",
		key:    value.KeyDotAll,
		flag:   regexp.FlagDotAll,
		getter: engine.RegisterNative(regExpFlagNative("dotAll", regexp.FlagDotAll)),
	},
	{
		name:   "unicode",
		key:    value.KeyUnicode,
		flag:   regexp.FlagUnicode,
		getter: engine.RegisterNative(regExpFlagNative("unicode", regexp.FlagUnicode)),
	},
	{
		name:   "unicodeSets",
		key:    value.KeyUnicodeSets,
		flag:   regexp.FlagUnicodeSets,
		getter: engine.RegisterNative(regExpFlagNative("unicodeSets", regexp.FlagUnicodeSets)),
	},
	{
		name:   "sticky",
		key:    value.KeySticky,
		flag:   regexp.FlagSticky,
		getter: engine.RegisterNative(regExpFlagNative("sticky", regexp.FlagSticky)),
	},
}

// regExpFlagNative returns the getter of the property name of RegExp.prototype, which tells whether
// a regular expression has flag.
//
//go:noinline
func regExpFlagNative(name string, flag regexp.Flags) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		if !this.IsObject() {
			cx.ThrowTypeError("RegExp.prototype." + name + " getter called on non-object")
		}
		re := this.Object().RegExpMatcher()
		if re == nil {
			if this.Object() == cx.Intrinsic(value.IntrinsicRegExpPrototype) {
				return value.Undefined
			}
			cx.ThrowTypeError("RegExp.prototype." + name + " getter called on non-RegExp object")
		}
		return value.Bool(re.Flags()&flag != 0)
	}
}

func thisRegExp(cx *engine.ExecutionContext, this value.Value, what string) *value.Object {
	if !this.IsObject() || this.Object().RegExpMatcher() == nil {
		cx.ThrowTypeError("RegExp.prototype." + what + " requires that 'this' be a RegExp object")
	}
	return this.Object()
}

var (
	nativeRegExpConstructor = engine.RegisterNative(regExpConstructor)
	nativeRegExpExecMethod  = engine.RegisterNativeWithKernels(regExpExecMethod, engine.Kernels{
		Method1:  quiet.RegExpExecKernel,
		Contract: polledContract,
	})
	nativeRegExpTest = engine.RegisterNativeWithKernels(regExpTest, engine.Kernels{
		Method1:  quiet.RegExpTestKernel,
		Contract: polledContract,
	})
	nativeRegExpToString      = engine.RegisterNative(regExpToString)
	nativeRegExpCompile       = engine.RegisterNative(regExpCompile)
	nativeRegExpFlags         = engine.RegisterNative(regExpFlags)
	nativeRegExpSource        = engine.RegisterNative(regExpSource)
	nativeRegExpMatch         = engine.RegisterNative(regExpMatch)
	nativeRegExpMatchAll      = engine.RegisterNative(regExpMatchAll)
	nativeRegExpReplaceMethod = engine.RegisterNative(regExpReplaceMethod)
	nativeRegExpSearch        = engine.RegisterNative(regExpSearch)
	nativeRegExpSplitMethod   = engine.RegisterNative(regExpSplitMethod)
	nativeRegExpEscapeMethod  = engine.RegisterNative(regExpEscapeMethod)
)

func initRegExp(cx *engine.ExecutionContext) {
	proto := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.SetIntrinsic(value.IntrinsicRegExpPrototype, proto)
	ctor := lazyConstructor(cx, "RegExp", 2, value.IntrinsicRegExpPrototype, nativeRegExpConstructor)
	cx.SetIntrinsic(value.IntrinsicRegExp, ctor)
	cx.DefineAccessor(ctor, cx.WellKnownSymbol(value.SymbolSpecies), cx.NewNative("get [Symbol.species]", 0, nativeReturnThis), nil, value.FlagConfigurable)

	// exec and test borrow the RegExp object of a literal they are called on. They run no script
	// code before the last use of it, except the conversion of an object argument.
	exec := method(cx, proto, "exec", 1, nativeRegExpExecMethod)
	cx.SetIntrinsic(value.IntrinsicRegExpPrototypeExec, exec)
	cx.LendRegExpLiteralReceivers(exec)
	cx.LendRegExpLiteralReceivers(method(cx, proto, "test", 1, nativeRegExpTest))
	method(cx, proto, "toString", 0, nativeRegExpToString)
	method(cx, proto, "compile", 2, nativeRegExpCompile)
	for _, fp := range flagProps {
		getter(cx, proto, cx.Key(fp.key), wtf8.String(fp.name), fp.getter)
	}
	getter(cx, proto, cx.Key(value.KeyFlags), "flags", nativeRegExpFlags)
	getter(cx, proto, cx.Key(value.KeySource), "source", nativeRegExpSource)

	symMethod(cx, proto, cx.WellKnownSymbol(value.SymbolMatch), "[Symbol.match]", 1, nativeRegExpMatch)

	iterProto := cx.NewObject(cx.Intrinsic(value.IntrinsicIteratorPrototype))
	cx.SetIntrinsic(value.IntrinsicRegExpStringIteratorPrototype, iterProto)
	method(cx, iterProto, "next", 0, nativeRegExpStringIteratorNext)
	cx.Define(iterProto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("RegExp String Iterator"), value.FlagConfigurable)

	symMethod(cx, proto, cx.WellKnownSymbol(value.SymbolMatchAll), "[Symbol.matchAll]", 1, nativeRegExpMatchAll)
	symMethod(cx, proto, cx.WellKnownSymbol(value.SymbolReplace), "[Symbol.replace]", 2, nativeRegExpReplaceMethod)
	symMethod(cx, proto, cx.WellKnownSymbol(value.SymbolSearch), "[Symbol.search]", 1, nativeRegExpSearch)
	symMethod(cx, proto, cx.WellKnownSymbol(value.SymbolSplit), "[Symbol.split]", 2, nativeRegExpSplitMethod)

	method(cx, ctor, "escape", 1, nativeRegExpEscapeMethod)

	cx.InitLegacyRegExpStaticProperties()
	for _, p := range legacyStatics {
		cx.Define(ctor, cx.InternUnpolled(p.name), p.accessor, value.FlagConfigurable|value.FlagAccessor)
	}

	// The fast paths read these properties of an unmodified RegExp object without a lookup:
	// the flag accessors, exec, constructor and @@species for SpeciesConstructor, and @@match
	// for the IsRegExp of the RegExp constructor. The String methods that borrow RegExp objects
	// read @@match, @@replace, @@search and @@split without running script code.
	protoKeys := []*value.Object{
		cx.Key(value.KeyFlags),
		cx.Key(value.KeyExec),
		cx.Key(value.KeyConstructor),
		cx.WellKnownSymbol(value.SymbolMatch),
		cx.WellKnownSymbol(value.SymbolReplace),
		cx.WellKnownSymbol(value.SymbolSearch),
		cx.WellKnownSymbol(value.SymbolSplit),
	}
	for _, fp := range flagProps {
		protoKeys = append(protoKeys, cx.Key(fp.key))
	}
	cx.RecordRegExpOriginals(protoKeys, []*value.Object{cx.WellKnownSymbol(value.SymbolSpecies)})
}

func regExpConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	pattern, flags := arg(args, 0), arg(args, 1)
	patternIsRegExp := isRegExp(cx, pattern)
	nt := cx.GetNewTarget()
	if nt == nil {
		nt = cx.Intrinsic(value.IntrinsicRegExp)
		if patternIsRegExp && flags.IsUndefined() {
			pc := cx.GetV(pattern, cx.Key(value.KeyConstructor))
			if pc.IsObject() && pc.Object() == nt {
				return pattern
			}
		}
	}
	var p, f value.Value
	switch {
	case pattern.IsObject() && pattern.Object().IsRegExpObject():
		src, fl := pattern.Object().RegExpOriginal()
		p = cx.NewString(src)
		if flags.IsUndefined() {
			f = cx.NewString(fl)
		} else {
			f = flags
		}
	case patternIsRegExp:
		p = cx.GetV(pattern, cx.Key(value.KeySource))
		if flags.IsUndefined() {
			f = cx.GetV(pattern, cx.Key(value.KeyFlags))
		} else {
			f = flags
		}
	default:
		p, f = pattern, flags
	}
	o := cx.RegExpAlloc(nt)
	return value.ObjectValue(cx.RegExpInitialize(o, p, f))
}

func regExpExecMethod(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if arg(args, 0).IsObject() {
		this = cx.OwnRegExp(this)
	}
	r := thisRegExp(cx, this, "exec")
	s := cx.ToStringValue(arg(args, 0))
	return builtinExec(cx, r, s)
}

func regExpTest(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if arg(args, 0).IsObject() {
		this = cx.OwnRegExp(this)
	}
	r := thisObject(cx, this, "RegExp.prototype.test")
	s := cx.ToStringValue(arg(args, 0))
	caps, result := execMatch(cx, r, s)
	return value.Bool(caps != nil || result != nil)
}

func regExpToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	r := thisObject(cx, this, "RegExp.prototype.toString")
	src := cx.ToString(cx.Get(r, value.NamedKey(cx.Key(value.KeySource))))
	fl := cx.ToString(cx.Get(r, value.NamedKey(cx.Key(value.KeyFlags))))
	if len(src) > limits.MaxStringLength-2 || len(fl) > limits.MaxStringLength-2-len(src) {
		cx.ThrowRangeError("invalid string length")
	}
	b := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
	n := len(src) + len(fl) + 2
	poll.BeforeAlloc(cx, n)
	b.Grow(n)
	b.TryWriteByte(cx, '/')
	b.TryWriteString(cx, src)
	b.TryWriteByte(cx, '/')
	b.TryWriteString(cx, fl)
	return cx.NewBuilderString(&b.Builder)
}

func regExpCompile(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := thisRegExp(cx, this, "compile")
	if !cx.IsRegExpOfCurrentRealm(o) {
		cx.ThrowTypeError("RegExp.prototype.compile cannot be used on a RegExp object of another realm")
	}
	if !o.RegExpLegacyFeaturesEnabled() {
		cx.ThrowTypeError("RegExp.prototype.compile cannot be used on a subclass instance")
	}
	pattern, flags := arg(args, 0), arg(args, 1)
	p, f := pattern, flags
	if pattern.IsObject() && pattern.Object().IsRegExpObject() {
		if !flags.IsUndefined() {
			cx.ThrowTypeError("cannot supply flags when constructing one RegExp from another")
		}
		src, fl := pattern.Object().RegExpOriginal()
		p, f = cx.NewString(src), cx.NewString(fl)
	}
	return value.ObjectValue(cx.RegExpInitialize(o, p, f))
}

func regExpFlags(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	r := thisObject(cx, this, "RegExp.prototype.flags getter")
	if m := cx.Quiet().UnmodifiedRegExpMatcher(r); m != nil {
		return cx.RegExpFlagsString(m.Flags())
	}
	var f regexp.Flags
	for _, fp := range flagProps {
		if value.ToBoolean(cx.Get(r, value.NamedKey(cx.Key(fp.key)))) {
			f |= fp.flag
		}
	}
	return cx.RegExpFlagsString(f)
}

func regExpSource(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if !this.IsObject() {
		cx.ThrowTypeError("RegExp.prototype.source getter called on non-object")
	}
	o := this.Object()
	if o.RegExpMatcher() == nil {
		if o == cx.Intrinsic(value.IntrinsicRegExpPrototype) {
			return cx.NewString("(?:)")
		}
		cx.ThrowTypeError("RegExp.prototype.source getter called on non-RegExp object")
	}
	src, _ := o.RegExpOriginal()
	escaped := escapeRegExpPattern(cx, src)
	checkStringLength(cx, len(escaped))
	return cx.NewString(escaped)
}

func matchUnmodified(cx *engine.ExecutionContext, rx *value.Object, re *regexp.Regexp, s value.Value) (value.Value, bool) {
	if lastIndex, ok := cx.Quiet().RegExpLastIndex(rx); !ok || !lastIndex.IsNumber() {
		return value.Undefined, false
	}
	if re.Flags()&regexp.FlagGlobal == 0 {
		return builtinExec(cx, rx, s), true
	}
	v, st := quiet.MatchGlobalUnmodified(cx.Quiet(), rx, re, s, false)
	switch st {
	case quiet.UnmodifiedOK:
		return v, true
	case quiet.UnmodifiedStackOverflow:
		cx.ThrowRangeError("maximum call stack size exceeded")
	case quiet.UnmodifiedLengthOverflow:
		cx.ThrowRangeError("invalid array length")
	}
	return value.Undefined, false
}

func regExpMatch(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	rx := thisObject(cx, this, "RegExp.prototype[Symbol.match]")
	s := cx.ToStringValue(arg(args, 0))
	global, fullUnicode := getMatchFlags(cx, rx)
	if !global {
		return regExpExec(cx, rx, s)
	}
	setLastIndex(cx, rx, 0)
	var out []value.Value
	for {
		var matchStr value.Value
		caps, result := execMatch(cx, rx, s)
		if caps != nil {
			matchStr = quiet.Capture(cx.Quiet(), s, caps, 0)
		} else if result != nil {
			matchStr = cx.ToStringValue(cx.Get(result, value.IndexKey(0)))
		} else {
			break
		}
		out = cx.AppendListValue(out, matchStr)
		if matchStr.String() == "" {
			i := getLastIndex(cx, rx)
			setLastIndex(cx, rx, quiet.AdvanceStringIndex(cx, s, i, fullUnicode))
		}
	}
	if len(out) == 0 {
		return value.Null
	}
	return value.ObjectValue(cx.NewArray(out))
}

// nativeRegExpStringIteratorNext is %RegExpStringIteratorPrototype%.next.
var nativeRegExpStringIteratorNext = engine.RegisterIteratorNext(
	engine.IteratorMethodRealm,
	"%RegExpStringIteratorPrototype%.next requires that 'this' be a RegExp String Iterator",
	regExpStringIteratorStep,
)

func regExpStringIteratorStep(cx *engine.ExecutionContext, _ value.Value, st *regexpStringIterator) (value.Value, bool) {
	if st.done {
		return value.Undefined, false
	}
	r, s, global, fullUnicode := st.r, st.s, st.global, st.fullUnicode
	m := regExpExec(cx, r, s)
	if m.IsNull() {
		st.Release()
		return value.Undefined, false
	}
	if !global {
		st.Release()
		return m, true
	}
	if cx.ToString(cx.Get(m.Object(), value.IndexKey(0))) == "" {
		i := getLastIndex(cx, r)
		setLastIndex(cx, r, quiet.AdvanceStringIndex(cx, s, i, fullUnicode))
	}
	return m, true
}

func regExpMatchAll(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	r := thisObject(cx, this, "RegExp.prototype[Symbol.matchAll]")
	s := cx.CopyString(cx.ToStringValue(arg(args, 0)))
	var flags value.Value
	var matcher *value.Object
	if src, m, ok := quiet.UnmodifiedPattern(cx.Quiet(), r); ok {
		flags = cx.RegExpFlagsString(m.Flags())
		matcher = cloneRegExp(cx, src, flags)
	} else {
		c := speciesConstructor(cx, r, cx.Intrinsic(value.IntrinsicRegExp))
		flags = getFlags(cx, r)
		matcher = cx.Construct(c, []value.Value{value.ObjectValue(r), flags}, c)
	}
	lastIndex := getLastIndex(cx, r)
	setLastIndex(cx, matcher, lastIndex)
	fl := flags.String()
	return value.ObjectValue(cx.NewIteratorObject(cx.Intrinsic(value.IntrinsicRegExpStringIteratorPrototype), &regexpStringIterator{
		r:           matcher,
		s:           s,
		global:      wtf8.IndexByte(cx, fl, 'g') >= 0,
		fullUnicode: wtf8.IndexByte(cx, fl, 'u') >= 0 || wtf8.IndexByte(cx, fl, 'v') >= 0,
	}))
}

func regExpReplaceMethod(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	rx := thisObject(cx, this, "RegExp.prototype[Symbol.replace]")
	s := cx.ToStringValue(arg(args, 0))
	return regExpReplace(cx, rx, s, arg(args, 1))
}

func regExpSearch(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	rx := thisObject(cx, this, "RegExp.prototype[Symbol.search]")
	s := cx.ToStringValue(arg(args, 0))
	key := value.NamedKey(cx.Key(value.KeyLastIndex))
	prev := cx.Get(rx, key)
	if !value.SameValue(cx, prev, value.Number(0)) {
		cx.Set(rx, key, value.Number(0))
	}
	index := value.Number(-1)
	caps, result := execMatch(cx, rx, s)
	if caps != nil {
		index = value.Number(float64(caps[0]))
	}
	if cur := cx.Get(rx, key); !value.SameValue(cx, cur, prev) {
		cx.Set(rx, key, prev)
	}
	if result != nil {
		index = cx.Get(result, value.NamedKey(cx.Key(value.KeyIndex)))
	}
	return index
}

func regExpSplitMethod(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	rx := thisObject(cx, this, "RegExp.prototype[Symbol.split]")
	s := cx.ToStringValue(arg(args, 0))
	return regExpSplit(cx, rx, s, arg(args, 1))
}

func regExpEscapeMethod(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	v := arg(args, 0)
	if !v.IsString() {
		cx.ThrowTypeError("RegExp.escape requires a string")
	}
	if bits, n, ok := v.PackedShortString(); ok {
		if n == 0 {
			return cx.CopyString(v)
		}
		if bits&0x8080808080808080 == 0 {
			if c0 := byte(bits); !(c0 >= '0' && c0 <= '9' || c0 >= 'A' && c0 <= 'Z' || c0 >= 'a' && c0 <= 'z') {
				unchanged := true
				for j := range n {
					if regExpEscapeASCII[byte(bits>>(8*j))] != regExpEscapeNone {
						unchanged = false
						break
					}
				}
				if unchanged {
					return cx.CopyString(v)
				}
			}
		}
	}
	if escaped, changed := regExpEscape(cx, v.String()); changed {
		return cx.NewString(escaped)
	}
	return cx.CopyString(v)
}

type regexpStringIterator struct {
	r           *value.Object
	s           value.Value
	global      bool
	fullUnicode bool
	done        bool
}

func (st *regexpStringIterator) Release() {
	st.r = nil
	st.s = value.Undefined
	st.done = true
}

// match is one match that RegExp.prototype[Symbol.replace] uses.
type match struct {
	// res is the match array, when the original exec did not produce the match.
	res *value.Object
	// matcher produced the capture indices. A later exec lookup can recompile the receiver.
	matcher *regexp.Regexp
	// capsStart and capsEnd are the range of the capture indices of a match of the original
	// exec in the buffer that holds them.
	capsStart, capsEnd int
}

// matchBatch keeps pending matches in order without moving previously collected captures.
type matchBatch struct {
	matches []match
	caps    []int
	n       int
	used    int
	next    *matchBatch
	// remaining counts the words available for subsequent batches.
	remaining int64
}

// appendMatch returns the batch holding the new match.
func (b *matchBatch) appendMatch(cx *engine.ExecutionContext, m match, caps []int) *matchBatch {
	if b.n == len(b.matches) || len(caps) > len(b.caps)-b.used {
		// Account for reserved space even when a custom exec changes the pattern.
		const maxMatches = 1024
		words := 4 + int64(len(caps))
		room := min(maxMatches, 2*int64(len(b.matches)), max(1, poll.Interval/words), b.remaining/words)
		if room <= 0 {
			cx.ThrowRangeError("too many replacement matches")
		}
		if room == maxMatches || room*words >= poll.Interval/2 {
			cx.Poll()
		}
		b.next = &matchBatch{
			matches:   make([]match, room),
			caps:      make([]int, room*int64(len(caps))),
			remaining: b.remaining - room*words,
		}
		b = b.next
	}
	m.capsStart = b.used
	b.used += len(caps)
	m.capsEnd = b.used
	dst := b.caps[m.capsStart:m.capsEnd]
	for len(caps) > poll.Interval {
		copy(dst, caps[:poll.Interval])
		dst = dst[poll.Interval:]
		caps = caps[poll.Interval:]
		cx.Poll()
	}
	copy(dst, caps)
	b.matches[b.n] = m
	b.n++
	return b
}

func regExpReplace(cx *engine.ExecutionContext, rx *value.Object, s value.Value, replaceValue value.Value) value.Value {
	functional := replaceValue.IsCallable()
	var template wtf8.String
	var hasDollar bool
	if !functional {
		template = cx.ToString(replaceValue)
		if v, ok := replaceUnmodified(cx, rx, s, template); ok {
			return v
		}
		hasDollar = wtf8.IndexByte(cx, template, '$') >= 0
	}
	global, fullUnicode := getMatchFlags(cx, rx)
	if global {
		setLastIndex(cx, rx, 0)
	}
	length := s.StringLength()
	subst := substitution{
		str:      s,
		length:   length,
		template: template,
	}
	b := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
	// next is the index after the last replaced match, or -1 once the result is too long.
	next := 0
	found := false
	// Pending matches stay in batches until the final exec.
	// A match of the original exec with a string template is replaced as soon as it is
	// found, as long as no match is pending, since GetSubstitution then runs no JavaScript.
	var resultsArr [4]match
	var capsArr [16]int
	// Each match takes four words in addition to its capture indices.
	// Bound the batch storage to 256 MiB even on targets with eight-byte words.
	first := matchBatch{
		matches:   resultsArr[:],
		caps:      capsArr[:],
		remaining: min(value.MaxValueSliceLen(), 1<<25) - 4*int64(len(resultsArr)) - int64(len(capsArr)),
	}
	tail := &first
	for {
		caps, res := execMatch(cx, rx, s)
		if caps == nil && res == nil {
			break
		}
		found = true
		var empty bool
		if caps != nil {
			empty = caps[0] == caps[1]
			re := rx.RegExpMatcher()
			if !functional && tail.n == 0 {
				if b.Len() == 0 {
					b.Grow(min(s.StringByteLength(), poll.Interval))
				}
				// When the result gets too long, the remaining matches are found before the
				// error is thrown, as they can be observed.
				if next >= 0 {
					if !hasDollar {
						if caps[0] >= next {
							if !b.TryWriteString(cx, s.Substring(cx, next, caps[0])) || !b.TryWriteString(cx, template) {
								next = -1
							} else {
								next = caps[1]
							}
						}
					} else {
						next = subst.substituteMatch(cx, &b, re, caps, next)
					}
				}
			} else {
				tail = tail.appendMatch(cx, match{
					matcher: re,
				}, caps)
			}
		} else {
			tail = tail.appendMatch(cx, match{
				res: res,
			}, nil)
			if global {
				empty = cx.ToString(cx.Get(res, value.IndexKey(0))) == ""
			}
		}
		if !global {
			break
		}
		if empty {
			i := getLastIndex(cx, rx)
			setLastIndex(cx, rx, quiet.AdvanceStringIndex(cx, s, i, fullUnicode))
		}
	}
	if !found {
		return s
	}
	templateHasNamed := !functional && xstrings.Index(cx, template, "$<") >= 0
	for batch, i := &first, 0; batch != nil; {
		if i == batch.n {
			batch = batch.next
			i = 0
			continue
		}
		r := batch.matches[i]
		i++
		caps := batch.caps[r.capsStart:r.capsEnd]
		var matched wtf8.String
		var matchedVal value.Value
		var matchedUnits int
		var position int
		var captures []value.Value
		var named value.Value
		if re := r.matcher; re != nil {
			position = caps[0]
			matchedUnits = caps[1] - caps[0]
			if functional {
				matchedVal = cx.Substring(s, caps[0], caps[1])
			} else {
				matched = s.Substring(cx, caps[0], caps[1])
			}
			n := len(caps)/2 - 1
			captures = engine.MakeValues(cx, int64(n))
			for i := range captures {
				cx.PollAt(int64(i))
				captures[i] = quiet.Capture(cx.Quiet(), s, caps, i+1)
			}
			named = value.Undefined
			if len(re.Names()) > 0 && (functional || templateHasNamed) {
				named = groupsObject(cx, re, func(i int) value.Value { return captures[i-1] })
			}
		} else {
			res := r.res
			n := max(cx.LengthOfArrayLike(res)-1, 0)
			matchedVal = cx.ToStringValue(cx.Get(res, value.IndexKey(0)))
			matched = matchedVal.String()
			matchedUnits = matchedVal.StringLength()
			p := cx.ToIntegerOrInfinity(cx.Get(res, value.NamedKey(cx.Key(value.KeyIndex))))
			position = int(math.Max(math.Min(p, float64(length)), 0))
			// The length is not trusted to allocate: the values are read one by one, which may throw.
			captures = engine.MakeValuesInitialCap(n)
			for i := range n {
				c := getAt(cx, res, i+1)
				if !c.IsUndefined() {
					c = cx.ToStringValue(c)
				}
				captures = cx.AppendListValue(captures, c)
			}
			named = cx.Get(res, value.NamedKey(cx.Key(value.KeyGroups)))
		}
		if !functional {
			if !named.IsUndefined() {
				named = value.ObjectValue(cx.ToObject(named))
			}
			end := position + matchedUnits
			subCaptures := substCaptures{
				vals: captures,
			}
			if next < 0 {
				if !named.IsUndefined() && hasDollar {
					rb := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
					subst.write(cx, &rb, matched, position, end, subCaptures, named)
				}
				continue
			}
			if position < next {
				// The replacement is unused, but computing it can run JavaScript.
				rb := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
				subst.write(cx, &rb, matched, position, end, subCaptures, named)
				continue
			}
			if !named.IsUndefined() && hasDollar {
				rb := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
				subst.write(cx, &rb, matched, position, end, subCaptures, named)
				writeLimited(cx, &b, s.Substring(cx, next, position))
				replacement, _ := rb.OwnString(cx)
				writeLimited(cx, &b, replacement)
			} else {
				writeLimited(cx, &b, s.Substring(cx, next, position))
				subst.write(cx, &b, matched, position, end, subCaptures, named)
			}
			next = end
			continue
		}
		extra := 3
		if !named.IsUndefined() {
			extra = 4
		}
		if len(captures) > engine.MaxCallArgs-extra {
			cx.ThrowRangeError("too many arguments")
		}
		callArgs := engine.MakeValuesCap(cx, int64(len(captures))+int64(extra))
		callArgs = append(callArgs, matchedVal)
		callArgs = callArgs[:1+len(captures)]
		engine.Copy(cx, callArgs[1:], captures)
		callArgs = append(callArgs, value.Number(float64(position)), s)
		if !named.IsUndefined() {
			callArgs = append(callArgs, named)
		}
		replacement := cx.ToString(cx.Call(replaceValue.Object(), value.Undefined, callArgs...))
		if next >= 0 && position >= next {
			writeLimited(cx, &b, s.Substring(cx, next, position))
			writeLimited(cx, &b, replacement)
			next = position + matchedUnits
		}
	}
	if next < 0 {
		cx.ThrowRangeError("invalid string length")
	}
	if next >= length {
		return cx.NewBuilderString(&b.Builder)
	}
	writeLimited(cx, &b, s.Substring(cx, next, length))
	return cx.NewBuilderString(&b.Builder)
}

// replaceUnmodified is regExpReplace with the string template for a RegExp object rx whose
// matches run no JavaScript. It reports false, having done nothing, when rx is not such an object,
// its lastIndex is not a number, or it is sticky but not global.
func replaceUnmodified(cx *engine.ExecutionContext, rx *value.Object, s value.Value, template wtf8.String) (value.Value, bool) {
	re := cx.Quiet().UnmodifiedRegExpMatcher(rx)
	if re == nil {
		return value.Undefined, false
	}
	v, st := quiet.ReplaceUnmodified(cx.Quiet(), rx, re, s, template)
	switch st {
	case quiet.UnmodifiedOK:
		return v, true
	case quiet.UnmodifiedStackOverflow:
		cx.ThrowRangeError("maximum call stack size exceeded")
	case quiet.UnmodifiedLengthOverflow:
		cx.ThrowRangeError("invalid string length")
	}
	return value.Undefined, false
}

// substituteMatch writes to b the part of s from next up to a match of re with the capture
// indices caps, followed by its replacement by template (which contains '$'). It returns the
// index after the match, or -1 when b would get longer than MaxStringLength.
func (sub *substitution) substituteMatch(cx *engine.ExecutionContext, b *wtf8.LimitedBuilder, re *regexp.Regexp, caps []int, next int) int {
	s := sub.str
	position := caps[0]
	if position < next {
		return next
	}
	if !b.TryWriteString(cx, s.Substring(cx, next, position)) {
		return -1
	}
	matched := s.Substring(cx, caps[0], caps[1])
	captures := substCaptures{
		str:  s,
		caps: caps,
		re:   re,
	}
	if !sub.tryWrite(cx, b, matched, position, caps[1], captures, value.Undefined) {
		return -1
	}
	return caps[1]
}

func regExpSplit(cx *engine.ExecutionContext, rx *value.Object, s value.Value, limit value.Value) value.Value {
	// For an unmodified rx, finding the constructor and constructing the splitter run no
	// JavaScript, so the splitter is only made when the algorithm can observe it.
	patternSource, patternMatcher, unmodified := quiet.UnmodifiedPattern(cx.Quiet(), rx)
	var c *value.Object
	var splitter *value.Object
	var unicodeMatching bool
	if unmodified {
		c = cx.Intrinsic(value.IntrinsicRegExp)
		unicodeMatching = patternMatcher.Flags()&(regexp.FlagUnicode|regexp.FlagUnicodeSets) != 0
	} else {
		c = speciesConstructor(cx, rx, cx.Intrinsic(value.IntrinsicRegExp))
		flagsVal := getFlags(cx, rx)
		flags := flagsVal.String()
		unicodeMatching = wtf8.IndexByte(cx, flags, 'u') >= 0 || wtf8.IndexByte(cx, flags, 'v') >= 0
		newFlags := cx.CopyString(flagsVal)
		if wtf8.IndexByte(cx, flags, 'y') < 0 {
			newFlags = cx.Concat(flagsVal, cx.SharedString("y"))
		}
		splitter = cx.Construct(c, []value.Value{value.ObjectValue(rx), newFlags}, c)
	}
	lim := uint32(math.MaxUint32)
	if !limit.IsUndefined() {
		lim = cx.ToUint32(limit)
	}
	if lim == 0 {
		return value.ObjectValue(cx.NewArray(nil))
	}
	// When the splitter is a RegExp object that no code can see, and its exec is the original
	// one, searching for the next match is the same as trying every position. The matcher of rx
	// finds the same matches as that of the splitter, which differs only in the sticky flag.
	if splitter == nil {
		switch v, res := quiet.SplitUnmodified(cx.Quiet(), rx, patternMatcher, s, lim, unicodeMatching); res {
		case value.FastOK:
			return v
		case value.FastOverflow:
			cx.ThrowRangeError("invalid array length")
		}
		// ToUint32 changed rx or %RegExp.prototype%.
		splitter = cloneRegExp(cx, patternSource, cx.RegExpFlagsString(patternMatcher.Flags()|regexp.FlagSticky))
	}
	// Reading exec from a splitter that is not unmodified can run JavaScript, so it is read
	// only where RegExpExec reads it.
	if c == cx.Intrinsic(value.IntrinsicRegExp) {
		switch v, res := quiet.SplitUnmodified(cx.Quiet(), splitter, splitter.RegExpMatcher(), s, lim, unicodeMatching); res {
		case value.FastOK:
			return v
		case value.FastOverflow:
			cx.ThrowRangeError("invalid array length")
		}
	}
	size := s.StringLength()
	if size == 0 {
		caps, result := execMatch(cx, splitter, s)
		if caps != nil || result != nil {
			return value.ObjectValue(cx.NewArray(nil))
		}
		return value.ObjectValue(cx.NewArray([]value.Value{s}))
	}
	var out []value.Value
	p, q := 0, 0
	for q < size {
		setLastIndex(cx, splitter, int64(q))
		z := regExpExec(cx, splitter, s)
		if z.IsNull() {
			q = int(quiet.AdvanceStringIndex(cx, s, int64(q), unicodeMatching))
			continue
		}
		end := int(min(getLastIndex(cx, splitter), int64(size)))
		if end == p {
			q = int(quiet.AdvanceStringIndex(cx, s, int64(q), unicodeMatching))
			continue
		}
		var ok bool
		if out, ok = value.AppendValue(cx, out, cx.Substring(s, p, q)); !ok {
			cx.ThrowRangeError("invalid array length")
		}
		if uint32(len(out)) == lim {
			return value.ObjectValue(cx.NewArray(out))
		}
		p = end
		n := max(cx.LengthOfArrayLike(z.Object())-1, 0)
		for i := int64(1); i <= n; i++ {
			if out, ok = value.AppendValue(cx, out, getAt(cx, z.Object(), i)); !ok {
				cx.ThrowRangeError("invalid array length")
			}
			if uint32(len(out)) == lim {
				return value.ObjectValue(cx.NewArray(out))
			}
		}
		q = p
	}
	var ok bool
	if out, ok = value.AppendValue(cx, out, cx.Substring(s, p, size)); !ok {
		cx.ThrowRangeError("invalid array length")
	}
	return value.ObjectValue(cx.NewArray(out))
}

// substCaptures is the captures of a match for GetSubstitution. They are vals, which holds
// strings and undefined, unless str is set, in which case they are the capture indices caps in str.
// When re is also set, named captures are resolved directly from re, str, and caps without a JS
// groups object.
type substCaptures struct {
	vals []value.Value
	str  value.Value
	caps []int
	re   *regexp.Regexp
}

// count returns the number of the captures.
func (c *substCaptures) count() int {
	if c.str.IsUndefined() {
		return len(c.vals)
	}
	return len(c.caps)/2 - 1
}

// get returns the capture i, counted from 1, and whether it is not undefined.
func (c *substCaptures) get(cx *engine.ExecutionContext, i int) (wtf8.String, bool) {
	if c.str.IsUndefined() {
		v := c.vals[i-1]
		if v.IsUndefined() {
			return "", false
		}
		return v.String(), true
	}
	a, b := c.caps[2*i], c.caps[2*i+1]
	if a < 0 {
		return "", false
	}
	return c.str.Substring(cx, a, b), true
}

// hasNamed reports whether named captures are resolved directly from re and re has named groups.
func (c *substCaptures) hasNamed() bool {
	return c.re != nil && len(c.re.Names()) > 0
}

// getNamed returns the participating capture with the given name directly from re, str, and caps.
func (c *substCaptures) getNamed(cx *engine.ExecutionContext, pacer *poll.Pacer, name wtf8.String) (wtf8.String, bool) {
	for _, i := range c.re.GroupIndices(name) {
		pacer.Step(cx)
		if a := c.caps[2*i]; a >= 0 {
			return c.str.Substring(cx, a, c.caps[2*i+1]), true
		}
	}
	return "", false
}

// writeLimited writes s to b, and throws a RangeError instead when b would get longer than
// MaxStringLength.
func writeLimited(cx *engine.ExecutionContext, b *wtf8.LimitedBuilder, s wtf8.String) {
	if !b.TryWriteString(cx, s) {
		cx.ThrowRangeError("invalid string length")
	}
}

// A substitution shares the template and polling budget across all matches of a replacement.
type substitution struct {
	str      value.Value
	length   int
	template wtf8.String
	pacer    poll.Pacer
}

// write implements GetSubstitution for a match at the UTF-16 offsets [start, end).
func (sub *substitution) write(cx *engine.ExecutionContext, b *wtf8.LimitedBuilder, matched wtf8.String, start, end int, captures substCaptures, named value.Value) {
	if !sub.tryWrite(cx, b, matched, start, end, captures, named) {
		cx.ThrowRangeError("invalid string length")
	}
}

// tryWrite reports false when the substitution would make b longer than MaxStringLength.
func (sub *substitution) tryWrite(cx *engine.ExecutionContext, b *wtf8.LimitedBuilder, matched wtf8.String, start, end int, captures substCaptures, named value.Value) bool {
	str, template := sub.str, sub.template
	length := sub.length
	ncaps := captures.count()
	pacer := &sub.pacer
	noGT := false
	for i := 0; i < len(template); {
		pacer.Step(cx)
		c := template[i]
		if c != '$' || i+1 >= len(template) {
			j := wtf8.IndexByte(cx, template[i+1:], '$')
			if j < 0 {
				pacer.Steps(cx, len(template)-i)
				if !b.TryWriteString(cx, template[i:]) {
					return false
				}
				break
			}
			chunk := template[i : i+1+j]
			pacer.Steps(cx, len(chunk))
			if !b.TryWriteString(cx, chunk) {
				return false
			}
			i += 1 + j
			continue
		}
		switch next := template[i+1]; {
		case next == '$':
			if !b.TryWriteString(cx, "$") {
				return false
			}
			i += 2
		case next == '&':
			if !b.TryWriteString(cx, matched) {
				return false
			}
			i += 2
		case next == '`':
			if !b.TryWriteString(cx, str.Substring(cx, 0, start)) {
				return false
			}
			i += 2
		case next == '\'':
			if end < length {
				if !b.TryWriteString(cx, str.Substring(cx, end, length)) {
					return false
				}
			}
			i += 2
		case next >= '0' && next <= '9':
			digits := 1
			index := int(next - '0')
			if i+2 < len(template) && template[i+2] >= '0' && template[i+2] <= '9' {
				digits = 2
				index = index*10 + int(template[i+2]-'0')
			}
			if index > ncaps && digits == 2 {
				digits = 1
				index = int(next - '0')
			}
			ref := template[i : i+1+digits]
			if index >= 1 && index <= ncaps {
				if c, ok := captures.get(cx, index); ok {
					if !b.TryWriteString(cx, c) {
						return false
					}
				}
			} else {
				if !b.TryWriteString(cx, ref) {
					return false
				}
			}
			i += len(ref)
		case next == '<':
			hasDirectNamed := captures.hasNamed()
			if (!hasDirectNamed && named.IsUndefined()) || noGT {
				if !b.TryWriteString(cx, "$<") {
					return false
				}
				i += 2
				continue
			}
			gt := wtf8.IndexByte(cx, template[i:], '>')
			if gt < 0 {
				pacer.Steps(cx, len(template)-i)
				noGT = true
				if !b.TryWriteString(cx, "$<") {
					return false
				}
				i += 2
				continue
			}
			name := template[i+2 : i+gt]
			// Both finding the delimiter and looking up the group read the name.
			pacer.Steps(cx, gt+1+len(name))
			if hasDirectNamed {
				if c, ok := captures.getNamed(cx, pacer, name); ok {
					if !b.TryWriteString(cx, c) {
						return false
					}
				}
			} else {
				v := cx.Get(named.Object(), cx.ToPropertyKey(cx.NewString(name)))
				if !v.IsUndefined() {
					if !b.TryWriteString(cx, cx.ToString(v)) {
						return false
					}
				}
			}
			i += gt + 1
		default:
			if !b.TryWriteString(cx, "$") {
				return false
			}
			i++
		}
	}
	return true
}

const (
	regExpEscapeNone uint8 = 0
	regExpEscapeHex  uint8 = 1
	regExpLowerHex         = "0123456789abcdef"
)

// regExpEscapeASCII classifies ASCII bytes (< 0x80) for ECMA-262 EncodeForRegExpEscape
// after index 0 (ASCII alphanumerics at index 0 are handled separately):
//   - regExpEscapeNone (0): no escaping needed.
//   - regExpEscapeHex (1): escape as \xHH (space and otherPunctuators).
//   - any other byte c: escape as \<c> (SyntaxCharacter, '/', and control escapes \t\n\v\f\r).
var regExpEscapeASCII = [128]uint8{
	'\t': 't',
	'\n': 'n',
	'\v': 'v',
	'\f': 'f',
	'\r': 'r',
	' ':  regExpEscapeHex,
	'!':  regExpEscapeHex,
	'"':  regExpEscapeHex,
	'#':  regExpEscapeHex,
	'$':  '$',
	'%':  regExpEscapeHex,
	'&':  regExpEscapeHex,
	'\'': regExpEscapeHex,
	'(':  '(',
	')':  ')',
	'*':  '*',
	'+':  '+',
	',':  regExpEscapeHex,
	'-':  regExpEscapeHex,
	'.':  '.',
	'/':  '/',
	':':  regExpEscapeHex,
	';':  regExpEscapeHex,
	'<':  regExpEscapeHex,
	'=':  regExpEscapeHex,
	'>':  regExpEscapeHex,
	'?':  '?',
	'@':  regExpEscapeHex,
	'[':  '[',
	'\\': '\\',
	']':  ']',
	'^':  '^',
	'`':  regExpEscapeHex,
	'{':  '{',
	'|':  '|',
	'}':  '}',
	'~':  regExpEscapeHex,
}

func prepareRegExpEscape(cx *engine.ExecutionContext, b *strings.Builder, started *bool, s wtf8.String, last, pos, escLen, nextPos int) {
	checkStringLength(cx, b.Len()+(pos-last)+escLen+(len(s)-nextPos))
	if !*started {
		*started = true
		grow := min(len(s)+max(8, min((len(s)-pos)/2, 32)), limits.MaxStringLength, mapChunk)
		b.Grow(grow)
	}
	if pos > last {
		writeStringChunks(cx, b, string(s[last:pos]))
	}
}

func writeRegExpHex2(b *strings.Builder, v byte) {
	buf := [4]byte{'\\', 'x', regExpLowerHex[v>>4], regExpLowerHex[v&0x0f]}
	b.Write(buf[:])
}

func writeRegExpHex4(b *strings.Builder, v uint16) {
	buf := [6]byte{'\\', 'u', regExpLowerHex[v>>12], regExpLowerHex[(v>>8)&0x0f], regExpLowerHex[(v>>4)&0x0f], regExpLowerHex[v&0x0f]}
	b.Write(buf[:])
}

// regExpEscape implements RegExp.escape, checking for an interruption while it escapes a long
// string. It returns the escaped string and reports whether any character was escaped.
// Because every lone surrogate is escaped to ASCII and every unescaped span is already canonical
// WTF-8 without lone surrogates, writing spans and ASCII escapes into a strings.Builder always
// yields canonical WTF-8.
func regExpEscape(cx *engine.ExecutionContext, s wtf8.String) (wtf8.String, bool) {
	if len(s) == 0 {
		return s, false
	}

	var b strings.Builder
	started := false
	last := 0
	i := 0

	if c := s[0]; c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
		prepareRegExpEscape(cx, &b, &started, s, 0, 0, 4, 1)
		writeRegExpHex2(&b, c)
		last = 1
		i = 1
	}

	next := escapeRun
	for i < len(s) {
		if i >= next {
			if started {
				checkStringLength(cx, b.Len()+(len(s)-last))
			}
			cx.Poll()
			next = i + escapeRun
		}
		c := s[i]
		if c < 0x80 {
			esc := regExpEscapeASCII[c]
			if esc == regExpEscapeNone {
				i++
				continue
			}
			pos := i
			i++
			if esc == regExpEscapeHex {
				prepareRegExpEscape(cx, &b, &started, s, last, pos, 4, i)
				writeRegExpHex2(&b, c)
			} else {
				prepareRegExpEscape(cx, &b, &started, s, last, pos, 2, i)
				buf := [2]byte{'\\', esc}
				b.Write(buf[:])
			}
			last = i
			continue
		}
		r, size := wtf8.DecodeRune(s[i:])
		if xstrings.IsWhiteSpaceOrLineTerminator(r) || (r >= 0xD800 && r <= 0xDFFF) {
			pos := i
			i += size
			if r <= 0xFF {
				prepareRegExpEscape(cx, &b, &started, s, last, pos, 4, i)
				writeRegExpHex2(&b, byte(r))
			} else {
				prepareRegExpEscape(cx, &b, &started, s, last, pos, 6, i)
				writeRegExpHex4(&b, uint16(r))
			}
			last = i
			continue
		}
		i += size
	}

	if !started {
		return s, false
	}
	if last < len(s) {
		writeStringChunks(cx, &b, string(s[last:]))
	}
	checkStringLength(cx, b.Len())
	return wtf8.String(b.String()), true
}

// legacyStatic is a legacy static property of RegExp. Its accessors share it as their state.
type legacyStatic struct {
	name wtf8.String

	// span returns the range of the value in the subject s of the last match.
	// The start is -1 for an empty value. span is nil for input and $_.
	span func(s value.Value, match value.LegacyRegExpMatch, group int) (start, end int)

	// group is the capturing group that span gets.
	group int

	accessor value.Value
}

func lastMatchSpan(s value.Value, match value.LegacyRegExpMatch, group int) (start, end int) {
	return match.LastMatch()
}

func lastParenSpan(s value.Value, match value.LegacyRegExpMatch, group int) (start, end int) {
	return match.LastParen()
}

func leftContextSpan(s value.Value, match value.LegacyRegExpMatch, group int) (start, end int) {
	start, _ = match.LastMatch()
	return 0, start
}

func rightContextSpan(s value.Value, match value.LegacyRegExpMatch, group int) (start, end int) {
	_, end = match.LastMatch()
	return end, s.StringLength()
}

func groupSpan(s value.Value, match value.LegacyRegExpMatch, group int) (start, end int) {
	return match.Group(group)
}

func throwIncompatibleLegacyStatic(cx *engine.ExecutionContext, p *legacyStatic, what string) {
	cx.ThrowTypeError("RegExp." + string(p.name) + " " + what + " called on an incompatible receiver")
}

func throwUnavailableLegacyStatic(cx *engine.ExecutionContext, p *legacyStatic) {
	cx.ThrowTypeError("RegExp." + string(p.name) + " is not available after a match of a subclass instance")
}

func legacyInputGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	p := cx.ActiveNativeState().(*legacyStatic)
	if !this.IsObject() || this.Object() != cx.Intrinsic(value.IntrinsicRegExp) {
		throwIncompatibleLegacyStatic(cx, p, "getter")
	}
	v := cx.LegacyRegExpInput()
	if v.IsUndefined() {
		throwUnavailableLegacyStatic(cx, p)
	}
	return v
}

func legacyInputSetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	p := cx.ActiveNativeState().(*legacyStatic)
	if !this.IsObject() || this.Object() != cx.Intrinsic(value.IntrinsicRegExp) {
		throwIncompatibleLegacyStatic(cx, p, "setter")
	}
	cx.SetLegacyRegExpInput(cx.ToStringValue(arg(args, 0)))
	return value.Undefined
}

// legacyMatchGetter is the getter of the properties other than input and $_.
func legacyMatchGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	p := cx.ActiveNativeState().(*legacyStatic)
	if !this.IsObject() || this.Object() != cx.Intrinsic(value.IntrinsicRegExp) {
		throwIncompatibleLegacyStatic(cx, p, "getter")
	}
	s, match := cx.LegacyRegExpMatch()
	if s.IsUndefined() {
		throwUnavailableLegacyStatic(cx, p)
	}
	if !match.HasMatch() {
		return s
	}
	start, end := p.span(s, match, p.group)
	if start < 0 {
		return cx.NewString("")
	}
	return cx.Substring(s, start, end)
}

var (
	nativeLegacyInputSetter = engine.RegisterNative(legacyInputSetter)
	nativeLegacyInputGetter = engine.RegisterNative(legacyInputGetter)
	nativeLegacyMatchGetter = engine.RegisterNative(legacyMatchGetter)
)

var legacyStatics = func() []legacyStatic {
	properties := []legacyStatic{
		{
			name: "input",
		},
		{
			name: "$_",
		},
		{
			name: "lastMatch",
			span: lastMatchSpan,
		},
		{
			name: "$&",
			span: lastMatchSpan,
		},
		{
			name: "lastParen",
			span: lastParenSpan,
		},
		{
			name: "$+",
			span: lastParenSpan,
		},
		{
			name: "leftContext",
			span: leftContextSpan,
		},
		{
			name: "$`",
			span: leftContextSpan,
		},
		{
			name: "rightContext",
			span: rightContextSpan,
		},
		{
			name: "$'",
			span: rightContextSpan,
		},
	}
	for i := 1; i <= 9; i++ {
		properties = append(properties, legacyStatic{
			name:  wtf8.String("$" + strconv.Itoa(i)),
			span:  groupSpan,
			group: i,
		})
	}
	for i := range properties {
		p := &properties[i]
		get := nativeLegacyMatchGetter
		var set value.Native
		if p.span == nil {
			get = nativeLegacyInputGetter
			set = nativeLegacyInputSetter
		}
		p.accessor = value.NewDeferredNativeAccessor(p.name, get, set, p)
	}
	return properties
}()
