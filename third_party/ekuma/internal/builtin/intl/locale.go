// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl

import (
	"slices"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/localetag"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// localeData holds the internal slots of an Intl.Locale object.
type localeData struct {
	// tag is the [[Locale]] of the object in canonical form.
	tag locale.Tag
	// str is tag as a string.
	str string
}

func newLocaleData(cx *engine.ExecutionContext, t locale.Tag) *localeData {
	checkStringLength(cx, t.StringLen(cx))
	str := t.String(cx)
	// Canonicalization and options can drop most of the input. Rebuild the
	// subtag views from the freshly serialized tag before retaining them.
	t, ok := locale.Parse(cx, str)
	if !ok {
		cx.ThrowRangeError("invalid canonical language tag")
	}
	return &localeData{
		tag: t,
		str: str,
	}
}

// String returns the [[Locale]] of l.
func (l *localeData) String() string {
	return l.str
}

// thisLocale returns the internal slots of the Intl.Locale object this, or throws a TypeError
// naming the method.
func thisLocale(cx *engine.ExecutionContext, this value.Value, name string) *localeData {
	l, ok := value.IntlData(this).(*localeData)
	if !ok {
		cx.ThrowTypeError("Intl.Locale.prototype." + name + " called on an object that is not an Intl.Locale")
	}
	return l
}

// asciiLower returns s in lower case, and reports whether s is ASCII, polling cx for long strings.
func asciiLower(cx *engine.ExecutionContext, s string) (string, bool) {
	const chunk = 1 << 16
	firstUpper := -1
	for i := 0; i < len(s); {
		end := i + min(chunk, len(s)-i)
		for j := i; j < end; j++ {
			c := s[j]
			if c >= 0x80 {
				return "", false
			}
			if firstUpper < 0 && 'A' <= c && c <= 'Z' {
				firstUpper = j
			}
		}
		if end < len(s) {
			cx.Poll()
		}
		i = end
	}
	if firstUpper < 0 {
		return s, true
	}
	if len(s) <= chunk {
		buf := make([]byte, len(s))
		copy(buf[:firstUpper], s[:firstUpper])
		for j := firstUpper; j < len(s); j++ {
			c := s[j]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			buf[j] = c
		}
		return string(buf), true
	}
	var b strings.Builder
	for i, end := range poll.Ranges(cx, firstUpper, chunk) {
		b.WriteString(s[i:end])
	}
	if firstUpper > 0 {
		cx.Poll()
	}
	var tmp [4096]byte
	for i := firstUpper; i < len(s); {
		end := i + min(chunk, len(s)-i)
		for pos := i; pos < end; {
			n := min(len(tmp), end-pos)
			for j := range n {
				c := s[pos+j]
				if 'A' <= c && c <= 'Z' {
					c += 'a' - 'A'
				}
				tmp[j] = c
			}
			b.Write(tmp[:n])
			pos += n
		}
		if end < len(s) {
			cx.Poll()
		}
		i = end
	}
	return b.String(), true
}

// subtagOption returns the option name of options in lower case if it is a subtag that valid
// accepts, or the fallback when the option is undefined. It throws a RangeError for any other
// value.
func subtagOption(cx *engine.ExecutionContext, options *value.Object, name string, valid func(string) bool, fallback string) string {
	s, ok := getOption(cx, options, name)
	if !ok {
		return fallback
	}
	l, ok := asciiLower(cx, s)
	if !ok || !valid(l) {
		cx.ThrowRangeError(cx.DisplayString(cx.NewString(wtf8.String(s))) + " is not a valid value for " + name)
	}
	return l
}

// parseVariants parses s, in lower case, as a sequence of distinct variant subtags, polling cx
// periodically for long inputs.
func parseVariants(cx *engine.ExecutionContext, s string) ([]string, bool) {
	if s == "" {
		return nil, false
	}
	var vs []string
	var seen map[string]struct{}
	var count int
	for start := 0; ; {
		if count++; count&(poll.Interval-1) == 0 {
			cx.Poll()
		}
		end := start
		for end < len(s) && s[end] != '-' && end-start <= 8 {
			end++
		}
		v := s[start:end]
		if !localetag.IsVariantSubtag(v) || localetag.HasDuplicate(&seen, vs, v) {
			return nil, false
		}
		vs = append(vs, v)
		if end == len(s) {
			return vs, true
		}
		start = end + 1
	}
}

// weekdayToString implements WeekdayToString.
func weekdayToString(s string) string {
	switch s {
	case "0", "7":
		return "sun"
	case "1":
		return "mon"
	case "2":
		return "tue"
	case "3":
		return "wed"
	case "4":
		return "thu"
	case "5":
		return "fri"
	case "6":
		return "sat"
	}
	return s
}

// newLocale implements the Intl.Locale constructor.
func newLocale(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		cx.ThrowTypeError("constructor Intl.Locale requires 'new'")
	}
	proto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicIntlLocalePrototype)
	tagV := arg(args, 0)
	if !tagV.IsString() && !tagV.IsObject() {
		cx.ThrowTypeError("the tag of Intl.Locale must be a string or an object, not " + cx.DisplayString(tagV))
	}
	var tag string
	if l, ok := value.IntlData(tagV).(*localeData); ok {
		tag = l.String()
	} else {
		tagV = cx.ToStringValue(tagV)
	}
	options := optionsObject(cx, arg(args, 1))
	if tagV.IsString() {
		tag = localeTag(cx, tagV)
	}
	t, ok := locale.Parse(cx, tag)
	if !ok {
		cx.ThrowRangeError("invalid language tag: " + cx.DisplayString(cx.NewString(wtf8.String(tag))))
	}
	t = t.Canonicalize(cx)

	// UpdateLanguageId.
	t.Language = subtagOption(cx, options, "language", localetag.IsLanguageSubtag, t.Language)
	if s := subtagOption(cx, options, "script", localetag.IsScriptSubtag, strings.ToLower(t.Script)); s != "" {
		t.Script = strings.ToUpper(s[:1]) + s[1:]
	}
	t.Region = strings.ToUpper(subtagOption(cx, options, "region", localetag.IsRegionSubtag, t.Region))
	if s, ok := getOption(cx, options, "variants"); ok {
		l, ok := asciiLower(cx, s)
		if !ok {
			cx.ThrowRangeError(cx.DisplayString(cx.NewString(wtf8.String(s))) + " is not a valid value for variants")
		}
		vs, ok := parseVariants(cx, l)
		if !ok {
			cx.ThrowRangeError(cx.DisplayString(cx.NewString(wtf8.String(s))) + " is not a valid value for variants")
		}
		t.Variants = vs
	}

	// The options of the relevant extension keys, in the order that they are read.
	var kws []locale.Keyword
	typeOption := func(name, key string, conv func(string) string) {
		s, ok := getOption(cx, options, name)
		if !ok {
			return
		}
		if conv != nil {
			s = conv(s)
		}
		l, ok := asciiLower(cx, s)
		if !ok || !localetag.IsType(cx, l) {
			cx.ThrowRangeError(cx.DisplayString(cx.NewString(wtf8.String(s))) + " is not a valid value for " + name)
		}
		kws = append(kws, locale.Keyword{
			Key:   key,
			Value: l,
		})
	}
	enumOption := func(name, key string, values ...string) {
		if s, ok := getOption(cx, options, name, values...); ok {
			kws = append(kws, locale.Keyword{
				Key:   key,
				Value: s,
			})
		}
	}
	typeOption("calendar", "ca", nil)
	typeOption("collation", "co", nil)
	typeOption("firstDayOfWeek", "fw", weekdayToString)
	enumOption("hourCycle", "hc", "h11", "h12", "h23", "h24")
	enumOption("caseFirst", "kf", "upper", "lower", "false")
	if v := getOptionValue(cx, options, "numeric"); !v.IsUndefined() {
		s := "false"
		if value.ToBoolean(v) {
			s = "true"
		}
		kws = append(kws, locale.Keyword{
			Key:   "kn",
			Value: s,
		})
	}
	typeOption("numberingSystem", "nu", nil)

	// MakeLocaleRecord.
	if len(kws) > 0 {
		t.HasUnicode = true
		t.Keywords = slices.Clone(t.Keywords)
		for _, k := range kws {
			if i := slices.IndexFunc(t.Keywords, func(e locale.Keyword) bool { return e.Key == k.Key }); i >= 0 {
				t.Keywords[i] = k
			} else {
				t.Keywords = append(t.Keywords, k)
			}
		}
	}
	return value.ObjectValue(cx.NewIntlObject(proto, newLocaleData(cx, t.Canonicalize(cx))))
}

// localeFromTag returns a new Intl.Locale for t.
func localeFromTag(cx *engine.ExecutionContext, t locale.Tag) value.Value {
	return value.ObjectValue(cx.NewIntlObject(cx.Intrinsic(value.IntrinsicIntlLocalePrototype), newLocaleData(cx, t)))
}

var (
	nativeNewLocale          = engine.RegisterNative(newLocale)
	nativeLocaleMaximize     = engine.RegisterNative(localeMaximize)
	nativeLocaleMinimize     = engine.RegisterNative(localeMinimize)
	nativeLocaleToString     = engine.RegisterNative(localeToString)
	nativeLocaleBaseName     = engine.RegisterNative(localeBaseName)
	nativeLocaleNumeric      = engine.RegisterNative(localeNumeric)
	nativeLocaleLanguage     = engine.RegisterNative(localeLanguage)
	nativeLocaleScript       = engine.RegisterNative(localeScript)
	nativeLocaleRegion       = engine.RegisterNative(localeRegion)
	nativeLocaleVariants     = engine.RegisterNative(localeVariants)
	nativeLocaleGetTimeZones = engine.RegisterNative(localeGetTimeZones)
	nativeLocaleGetTextInfo  = engine.RegisterNative(localeGetTextInfo)
	nativeLocaleGetWeekInfo  = engine.RegisterNative(localeGetWeekInfo)
)

// initLocale defines Intl.Locale.
func initLocale(cx *engine.ExecutionContext, ns *value.Object) {
	_, proto := constructor(cx, ns, "Locale", 1, value.IntrinsicIntlLocalePrototype, nativeNewLocale)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Intl.Locale"), value.FlagConfigurable)

	method(cx, proto, "maximize", 0, nativeLocaleMaximize)
	method(cx, proto, "minimize", 0, nativeLocaleMinimize)
	method(cx, proto, "toString", 0, nativeLocaleToString)
	getter(cx, proto, "baseName", nativeLocaleBaseName)
	getter(cx, proto, "calendar", nativeLocaleCalendar)
	getter(cx, proto, "caseFirst", nativeLocaleCaseFirst)
	getter(cx, proto, "collation", nativeLocaleCollation)
	getter(cx, proto, "firstDayOfWeek", nativeLocaleFirstDayOfWeek)
	getter(cx, proto, "hourCycle", nativeLocaleHourCycle)
	getter(cx, proto, "numberingSystem", nativeLocaleNumberingSystem)
	getter(cx, proto, "numeric", nativeLocaleNumeric)
	getter(cx, proto, "language", nativeLocaleLanguage)
	getter(cx, proto, "script", nativeLocaleScript)
	getter(cx, proto, "region", nativeLocaleRegion)
	getter(cx, proto, "variants", nativeLocaleVariants)
	method(cx, proto, "getCalendars", 0, nativeLocaleGetCalendars)
	method(cx, proto, "getCollations", 0, nativeLocaleGetCollations)
	method(cx, proto, "getHourCycles", 0, nativeLocaleGetHourCycles)
	method(cx, proto, "getNumberingSystems", 0, nativeLocaleGetNumberingSystems)
	method(cx, proto, "getTimeZones", 0, nativeLocaleGetTimeZones)
	method(cx, proto, "getTextInfo", 0, nativeLocaleGetTextInfo)
	method(cx, proto, "getWeekInfo", 0, nativeLocaleGetWeekInfo)
}

func localeMaximize(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisLocale(cx, this, "maximize").tag
	if max, ok := locale.AddLikelySubtags(t.LanguageID); ok {
		t.LanguageID = max
	}
	return localeFromTag(cx, t)
}

func localeMinimize(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisLocale(cx, this, "minimize").tag
	if min, ok := locale.RemoveLikelySubtags(t.LanguageID); ok {
		t.LanguageID = min
	}
	return localeFromTag(cx, t)
}

func localeToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return newString(cx, thisLocale(cx, this, "toString").String())
}

func localeBaseName(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return newString(cx, thisLocale(cx, this, "baseName").tag.BaseName(cx))
}

var (
	nativeLocaleCalendar        = engine.RegisterNative(localeKeywordNative("calendar", "ca"))
	nativeLocaleCaseFirst       = engine.RegisterNative(localeKeywordNative("caseFirst", "kf"))
	nativeLocaleCollation       = engine.RegisterNative(localeKeywordNative("collation", "co"))
	nativeLocaleFirstDayOfWeek  = engine.RegisterNative(localeKeywordNative("firstDayOfWeek", "fw"))
	nativeLocaleHourCycle       = engine.RegisterNative(localeKeywordNative("hourCycle", "hc"))
	nativeLocaleNumberingSystem = engine.RegisterNative(localeKeywordNative("numberingSystem", "nu"))
)

// localeKeywordNative returns the getter of the property name of Intl.Locale.prototype, which
// returns the value of the keyword key.
//
//go:noinline
func localeKeywordNative(name, key string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		l := thisLocale(cx, this, name)
		v, ok := l.tag.Keyword(key)
		if !ok {
			return value.Undefined
		}
		return newStringBacked(cx, v, len(l.str))
	}
}

func localeNumeric(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	v, ok := thisLocale(cx, this, "numeric").tag.Keyword("kn")
	return value.Bool(ok && (v == "" || v == "true"))
}

func localeLanguage(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return newString(cx, thisLocale(cx, this, "language").tag.Language)
}

func localeScript(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisLocale(cx, this, "script").tag.Script
	return stringOrUndefined(cx, s, s != "")
}

func localeRegion(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisLocale(cx, this, "region").tag.Region
	return stringOrUndefined(cx, s, s != "")
}

func localeVariants(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	vs := thisLocale(cx, this, "variants").tag.Variants
	if len(vs) == 0 {
		return value.Undefined
	}
	var b strings.Builder
	for i, v := range vs {
		cx.PollAt(int64(i))
		if i > 0 {
			b.WriteByte('-')
		}
		b.WriteString(v)
	}
	return newString(cx, b.String())
}

var (
	nativeLocaleGetCalendars = engine.RegisterNative(localeListNative("getCalendars", func(_ poll.Poller, t locale.Tag) []string {
		return locale.CalendarsOf(t)
	}))
	nativeLocaleGetCollations = engine.RegisterNative(localeListNative("getCollations", locale.CollationsOf))
	nativeLocaleGetHourCycles = engine.RegisterNative(localeListNative("getHourCycles", func(_ poll.Poller, t locale.Tag) []string {
		return locale.HourCyclesOf(t)
	}))
	nativeLocaleGetNumberingSystems = engine.RegisterNative(localeListNative("getNumberingSystems", locale.NumberingSystemsOf))
)

// localeListNative returns the method name of Intl.Locale.prototype, which returns the array of the
// strings that f returns for a locale.
//
//go:noinline
func localeListNative(name string, f func(poll.Poller, locale.Tag) []string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		l := thisLocale(cx, this, name)
		return stringArrayBacked(cx, f(cx, l.tag), len(l.str))
	}
}

func localeGetTimeZones(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	zones, ok := locale.TimeZonesOf(thisLocale(cx, this, "getTimeZones").tag)
	if !ok {
		return value.Undefined
	}
	return stringArray(cx, zones)
}

func localeGetTextInfo(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	d := locale.TextDirectionOf(thisLocale(cx, this, "getTextInfo").tag)
	info := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.CreateDataPropertyOrThrow(info, value.NamedKey(cx.Intern("direction")), stringOrUndefined(cx, d, d != ""))
	return value.ObjectValue(info)
}

func localeGetWeekInfo(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	firstDay, weekend := locale.WeekInfoOf(thisLocale(cx, this, "getWeekInfo").tag)
	days := make([]value.Value, len(weekend))
	for i, d := range weekend {
		days[i] = value.Number(float64(d))
	}
	info := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.CreateDataPropertyOrThrow(info, value.NamedKey(cx.Intern("firstDay")), value.Number(float64(firstDay)))
	cx.CreateDataPropertyOrThrow(info, value.NamedKey(cx.Intern("weekend")), cx.NewArrayOf(days))
	return value.ObjectValue(info)
}
