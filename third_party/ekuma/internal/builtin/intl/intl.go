// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package intl implements the Intl built-in objects of ECMA-402.
package intl

import (
	"github.com/hajimehoshi/ekuma/internal/datetime"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/localetag"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/temporal"
	"github.com/hajimehoshi/ekuma/internal/unicode/cldr"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// InstallNamespace defines the lazy Intl namespace in the realm of cx.
func InstallNamespace(cx *engine.ExecutionContext) {
	ns := cx.NewLazyObject(cx.Intrinsic(value.IntrinsicObjectPrototype), initNamespace)
	cx.SetIntrinsic(value.IntrinsicIntl, ns)
	cx.FillBuiltinGlobal("Intl", value.ObjectValue(ns))
}

var (
	nativeIntlGetCanonicalLocales = engine.RegisterNative(intlGetCanonicalLocales)
	nativeIntlSupportedValuesOf   = engine.RegisterNative(intlSupportedValuesOf)
)

// initNamespace defines the properties of the Intl namespace ns.
func initNamespace(cx *engine.ExecutionContext, ns *value.Object) {
	cx.Define(ns, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Intl"), value.FlagConfigurable)
	method(cx, ns, "getCanonicalLocales", 1, nativeIntlGetCanonicalLocales)
	method(cx, ns, "supportedValuesOf", 1, nativeIntlSupportedValuesOf)
	initLocale(cx, ns)
	initNumberFormat(cx, ns)
	initPluralRules(cx, ns)
	initDateTimeFormat(cx, ns)
	initCollator(cx, ns)
	initSegmenter(cx, ns)
	initListFormat(cx, ns)
	initRelativeTimeFormat(cx, ns)
	initDisplayNames(cx, ns)
	initDurationFormat(cx, ns)
}

func intlGetCanonicalLocales(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return stringArray(cx, canonicalizeLocaleList(cx, arg(args, 0)))
}

func intlSupportedValuesOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	var values []string
	switch cx.ToString(arg(args, 0)) {
	case "calendar":
		values = locale.Calendars
	case "collation":
		values = locale.Collations()
	case "currency":
		values = make([]string, cldr.Currencies.Len())
		for i := range values {
			values[i] = cldr.Currencies.At(i)
		}
	case "numberingSystem":
		values = locale.NumberingSystems()
	case "timeZone":
		values = locale.TimeZones()
	case "unit":
		values = sanctionedUnits
	default:
		cx.ThrowRangeError("invalid key for Intl.supportedValuesOf")
	}
	return stringArray(cx, values)
}

// sanctionedUnits are the sanctioned single unit identifiers of ECMA-402, sorted.
var sanctionedUnits = []string{
	"acre", "bit", "byte", "celsius", "centimeter", "day", "degree", "fahrenheit", "fluid-ounce",
	"foot", "gallon", "gigabit", "gigabyte", "gram", "hectare", "hour", "inch", "kilobit",
	"kilobyte", "kilogram", "kilometer", "liter", "megabit", "megabyte", "meter", "microsecond",
	"mile", "mile-scandinavian", "milliliter", "millimeter", "millisecond", "minute", "month",
	"nanosecond", "ounce", "percent", "petabyte", "pound", "second", "stone", "terabit",
	"terabyte", "week", "yard", "year",
}

func ownedASCII(cx *engine.ExecutionContext, text value.Value, maxLen int) (string, bool) {
	raw, backing := value.StringWithBacking(text)
	s, ok := wtf8.ASCIIString(cx, raw, maxLen)
	// Option consumers may retain smaller substrings without a backing length.
	if ok && backing > len(s) && backing >= limits.MinDetachBackingBytes {
		s = wtf8.Clone(cx, s)
	}
	return s, ok
}

func localeTag(cx *engine.ExecutionContext, text value.Value) string {
	tag, ok := wtf8.ASCIIString(cx, text.String(), 0)
	if !ok {
		cx.ThrowRangeError("invalid language tag: " + cx.DisplayString(text))
	}
	return tag
}

func canonicalLocale(cx *engine.ExecutionContext, v value.Value) string {
	if l, ok := value.IntlData(v).(*localeData); ok {
		return l.String()
	}
	text := cx.ToStringValue(v)
	c, ok := locale.Canonicalize(cx, localeTag(cx, text))
	if !ok {
		cx.ThrowRangeError("invalid language tag: " + cx.DisplayString(text))
	}
	checkStringLength(cx, len(c))
	return c
}

// canonicalizeLocaleList implements CanonicalizeLocaleList.
func canonicalizeLocaleList(cx *engine.ExecutionContext, locales value.Value) []string {
	if locales.IsUndefined() {
		return nil
	}
	if l, ok := value.IntlData(locales).(*localeData); ok {
		return []string{l.String()}
	}
	if locales.IsString() {
		return []string{canonicalLocale(cx, locales)}
	}
	o := cx.ToObject(locales)
	n := cx.LengthOfArrayLike(o)
	var seen []string
	var seenSet map[string]struct{}
	for k := range n {
		cx.PollAt(k)
		cx.PollStep()
		pk := cx.ToPropertyKey(value.Number(float64(k)))
		if !cx.HasProperty(o, pk) {
			continue
		}
		v := cx.Get(o, pk)
		if !v.IsString() && !v.IsObject() {
			cx.ThrowTypeError("a locale must be a string or an object, not " + cx.DisplayString(v))
		}
		c := canonicalLocale(cx, v)
		if !localetag.HasDuplicate(&seenSet, seen, c) {
			seen = append(seen, c)
		}
	}
	return seen
}

// arg returns the argument i, or undefined when it was not passed.
func arg(args []value.Value, i int) value.Value {
	if i < len(args) {
		return args[i]
	}
	return value.Undefined
}

// maxStringLength is the maximum byte length for created strings; tests may lower it.
var maxStringLength = limits.MaxStringLength

// checkStringLength throws a RangeError when n is more bytes than a string may have.
func checkStringLength(cx *engine.ExecutionContext, n int) {
	if n > maxStringLength {
		cx.ThrowRangeError("invalid string length")
	}
}

// newString returns s as a String, throwing a RangeError when it exceeds MaxStringLength.
func newString(cx *engine.ExecutionContext, s string) value.Value {
	return newStringBacked(cx, s, 0)
}

func newStringBacked(cx *engine.ExecutionContext, s string, backingLen int) value.Value {
	checkStringLength(cx, len(s))
	return cx.NewStringBacked(wtf8.String(s), backingLen)
}

// constructor creates the constructor function name with the intrinsic prototype protoID, and
// defines it on the Intl namespace ns.
func constructor(cx *engine.ExecutionContext, ns *value.Object, name wtf8.String, length int, protoID value.Intrinsic, f value.Native) (ctor, proto *value.Object) {
	proto = cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.SetIntrinsic(protoID, proto)
	ctor = cx.NewNativeConstructor(name, length, f)
	cx.DefineConstructorPrototype(ctor, protoID)
	cx.Define(proto, cx.Key(value.KeyConstructor), value.ObjectValue(ctor), value.FlagsHidden)
	cx.Define(ns, cx.InternUnpolled(name), value.ObjectValue(ctor), value.FlagsHidden)
	return ctor, proto
}

// method defines the non-enumerable function name on o.
func method(cx *engine.ExecutionContext, o *value.Object, name string, length int, f value.Native) {
	cx.Define(o, cx.InternUnpolled(wtf8.String(name)), value.ObjectValue(cx.NewNative(wtf8.String(name), length, f)), value.FlagsHidden)
}

// getter defines the accessor property name on o with the getter f.
func getter(cx *engine.ExecutionContext, o *value.Object, name string, f value.Native) {
	cx.DefineAccessor(o, cx.InternUnpolled(wtf8.String(name)), cx.NewNative(wtf8.String("get "+name), 0, f), nil, value.FlagConfigurable)
}

// stringArray returns a new array of the strings ss.
func stringArray(cx *engine.ExecutionContext, ss []string) value.Value {
	return stringArrayBacked(cx, ss, 0)
}

func stringArrayBacked(cx *engine.ExecutionContext, ss []string, backingLen int) value.Value {
	b := cx.Quiet().NewArrayBuilder(min(len(ss), 1024))
	for i, s := range ss {
		cx.PollAt(int64(i))
		if !b.Append(newStringBacked(cx, s, backingLen)) {
			cx.ThrowRangeError("invalid array length")
		}
	}
	return value.ObjectValue(b.Array(uint32(len(ss))))
}

// stringOrUndefined returns s as a String when ok is true, or undefined otherwise.
func stringOrUndefined(cx *engine.ExecutionContext, s string, ok bool) value.Value {
	if !ok {
		return value.Undefined
	}
	return newString(cx, s)
}

// getOptionValue returns the property name of options, or undefined when options is nil.
func getOptionValue(cx *engine.ExecutionContext, options *value.Object, name string) value.Value {
	if options == nil {
		return value.Undefined
	}
	return cx.Get(options, value.NamedKey(cx.Intern(wtf8.String(name))))
}

func enumString(cx *engine.ExecutionContext, text value.Value, name string, values ...string) string {
	raw := text.String()
	var pace poll.Pacer
	for _, v := range values {
		pace.Step(cx)
		if string(raw) == v {
			return v
		}
	}
	cx.ThrowRangeError(cx.DisplayString(text) + " is not a valid value for " + name)
	return ""
}

// getOption implements GetOption for an option of the type string without a default: it
// returns the option name of options converted to a String, and reports false when it is
// undefined. A non-empty values lists the allowed values.
func getOption(cx *engine.ExecutionContext, options *value.Object, name string, values ...string) (string, bool) {
	if options == nil {
		return "", false
	}
	v := cx.Get(options, value.NamedKey(cx.Intern(wtf8.String(name))))
	if v.IsUndefined() {
		return "", false
	}
	text := cx.ToStringValue(v)
	if len(values) > 0 {
		return enumString(cx, text, name, values...), true
	}
	// A Unicode type or a sequence of variants can have arbitrarily many subtags.
	var limit int
	switch name {
	case "currency", "region":
		limit = 3
	case "script":
		limit = 4
	case "language":
		limit = 8
	case "unit":
		limit = len("mile-scandinavian-per-mile-scandinavian")
	}
	s, ok := ownedASCII(cx, text, limit)
	if !ok {
		cx.ThrowRangeError("invalid value for " + name)
	}
	return s, true
}

// defaultLocale implements DefaultLocale.
func defaultLocale(cx *engine.ExecutionContext) string {
	if l := cx.AvailableDefaultLocale(); l != "" {
		return l
	}
	var l string
	if t, ok := locale.Parse(cx, cx.DefaultLocale()); ok {
		l, _ = locale.BestAvailableLocale(cx, t.Canonicalize(cx).WithoutUnicode().String(cx))
	}
	if l == "" {
		l = locale.Default()
	}
	cx.SetAvailableDefaultLocale(l)
	return l
}

const (
	maxCachedLocaleLen    = 128
	maxCachedCollators    = 64
	maxCachedCollationLen = 32
)

type collatorCacheKey struct {
	defaultLocale  string
	requested      string
	usage          string
	bestFit        bool
	co             string
	hasCo          bool
	kn             string
	hasKn          bool
	kf             string
	hasKf          bool
	sensitivity    string
	hasIgnorePunct bool
	ignorePunct    bool
}

type numberLocaleCacheEntry struct {
	defaultLocale string
	hasLocale     bool
	locale        wtf8.String
	nf            *numberFormatData
}

type dateLocaleCacheEntry struct {
	defaultLocale string
	tzGen         uint64
	tz            datetime.TimeZone
	hasLocale     bool
	locale        wtf8.String
	dtf           *dateTimeFormatData
}

type realmLocaleCache struct {
	num       numberLocaleCacheEntry
	date      [3]dateLocaleCacheEntry
	collators map[collatorCacheKey]*collatorData
}

func getRealmLocaleCache(cx *engine.ExecutionContext) *realmLocaleCache {
	if c, ok := cx.IntlCache().(*realmLocaleCache); ok {
		return c
	}
	c := &realmLocaleCache{}
	cx.SetIntlCache(c)
	return c
}

func canCacheSystemTimeZone(cx *engine.ExecutionContext) bool {
	_, ok := temporal.SystemTimeZone(cx.DefaultTimeZone())
	return ok
}

func cloneCacheLocale(cx *engine.ExecutionContext, s wtf8.String) wtf8.String {
	return wtf8.Clone(cx, s)
}
