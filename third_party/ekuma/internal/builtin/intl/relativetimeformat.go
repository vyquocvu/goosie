// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl

import (
	"math"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/intl/number"
	"github.com/hajimehoshi/ekuma/internal/intl/plural"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	rtvalue "github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/unicode/cldr"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// relativeTimeFormatData holds the internal slots of an Intl.RelativeTimeFormat object.
type relativeTimeFormatData struct {
	locale string
	// dataLocale is the CLDR locale whose data is used.
	dataLocale      locale.CLDR
	numberingSystem string
	style           string
	numeric         string
	nf              *number.Formatter
	// pluralDigits are the digit options of [[PluralRules]].
	pluralDigits number.Digits
}

// defaultDigits returns the digit options of a PluralRules, or of a decimal NumberFormat in
// standard notation, constructed without digit options.
func defaultDigits() number.Digits {
	return number.Digits{
		MinimumIntegerDigits:  1,
		MaximumFractionDigits: 3,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}
}

// newRelativeTimeFormat implements the Intl.RelativeTimeFormat constructor.
func newRelativeTimeFormat(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		cx.ThrowTypeError("constructor Intl.RelativeTimeFormat requires 'new'")
	}
	proto := cx.GetPrototypeFromConstructor(nt, rtvalue.IntrinsicIntlRelativeTimeFormatPrototype)
	requested := canonicalizeLocaleList(cx, arg(args, 0))
	options := optionsObject(cx, arg(args, 1))
	res := resolveNumberingSystemLocale(cx, requested, options)
	rtf := &relativeTimeFormatData{
		locale:          res.Locale,
		dataLocale:      res.DataLocale,
		numberingSystem: res.Values[0],
		style:           getStringOption(cx, options, "style", "long", "long", "short", "narrow"),
		numeric:         getStringOption(cx, options, "numeric", "always", "always", "auto"),
		pluralDigits:    defaultDigits(),
	}
	rtf.nf = number.NewFormatter(&number.Options{
		Locale:          res.DataLocale,
		NumberingSystem: rtf.numberingSystem,
		Style:           "decimal",
		Notation:        "standard",
		UseGrouping:     "auto",
		SignDisplay:     "auto",
		Digits:          defaultDigits(),
	})
	return rtvalue.ObjectValue(cx.NewIntlObject(proto, rtf))
}

// thisRelativeTimeFormat implements RequireInternalSlot for an Intl.RelativeTimeFormat.
func thisRelativeTimeFormat(cx *engine.ExecutionContext, this rtvalue.Value, name string) *relativeTimeFormatData {
	rtf, ok := rtvalue.IntlData(this).(*relativeTimeFormatData)
	if !ok {
		cx.ThrowTypeError("Intl.RelativeTimeFormat.prototype." + name + " called on an object that is not an Intl.RelativeTimeFormat")
	}
	return rtf
}

// relativeTimePart is a part of a formatted relative time.
type relativeTimePart struct {
	typ, value string
	// unit is the unit of a part of the number, or empty.
	unit string
}

// partition implements PartitionRelativeTimePattern after the conversion of the arguments.
func (rtf *relativeTimeFormatData) partition(cx *engine.ExecutionContext, value float64, text rtvalue.Value) []relativeTimePart {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		cx.ThrowRangeError("the value of a relative time must be finite")
	}
	unit := strings.TrimSuffix(enumString(cx, text, "unit",
		"seconds", "minutes", "hours", "days", "weeks", "months", "quarters", "years",
		"second", "minute", "hour", "day", "week", "month", "quarter", "year"), "s")
	patterns := relTimePatternsOf(rtf.dataLocale, unit, rtf.style)
	if rtf.numeric == "auto" {
		if s, ok := patterns.named(string(cx.ToString(rtvalue.Number(value)))); ok {
			return []relativeTimePart{{typ: "literal", value: s}}
		}
	}
	past := math.Signbit(value)
	x := number.FromFloat(math.Abs(value))
	s, _ := rtf.pluralDigits.FormatToString(cx, x)
	category := plural.Select(cx, rtf.dataLocale, false, s, 0)
	pattern := patterns.pattern(past, category)
	formatted := rtf.nf.Format(cx, x)
	var out []relativeTimePart
	for pattern != "" {
		before, after, ok := strings.Cut(pattern, "{0}")
		if before != "" {
			out = append(out, relativeTimePart{typ: "literal", value: before})
		}
		if !ok {
			break
		}
		for _, p := range formatted {
			out = append(out, relativeTimePart{typ: p.Type, value: p.Value, unit: unit})
		}
		pattern = after
	}
	return out
}

// partitionArgs implements PartitionRelativeTimePattern for the arguments of format and
// formatToParts, converting them first.
func (rtf *relativeTimeFormatData) partitionArgs(cx *engine.ExecutionContext, args []rtvalue.Value) []relativeTimePart {
	value := cx.ToNumber(arg(args, 0))
	unit := cx.ToStringValue(arg(args, 1))
	return rtf.partition(cx, value, unit)
}

var (
	nativeNewRelativeTimeFormat             = engine.RegisterNative(newRelativeTimeFormat)
	nativeRelativeTimeFormatFormat          = engine.RegisterNative(relativeTimeFormatFormat)
	nativeRelativeTimeFormatFormatToParts   = engine.RegisterNative(relativeTimeFormatFormatToParts)
	nativeRelativeTimeFormatResolvedOptions = engine.RegisterNative(relativeTimeFormatResolvedOptions)
)

// initRelativeTimeFormat defines Intl.RelativeTimeFormat.
func initRelativeTimeFormat(cx *engine.ExecutionContext, ns *rtvalue.Object) {
	ctor, proto := constructor(cx, ns, "RelativeTimeFormat", 0, rtvalue.IntrinsicIntlRelativeTimeFormatPrototype, nativeNewRelativeTimeFormat)

	method(cx, ctor, "supportedLocalesOf", 1, nativeSupportedLocalesOf)
	method(cx, proto, "format", 2, nativeRelativeTimeFormatFormat)
	method(cx, proto, "formatToParts", 2, nativeRelativeTimeFormatFormatToParts)
	method(cx, proto, "resolvedOptions", 0, nativeRelativeTimeFormatResolvedOptions)
	cx.Define(proto, cx.WellKnownSymbol(rtvalue.SymbolToStringTag), cx.SharedString("Intl.RelativeTimeFormat"), rtvalue.FlagConfigurable)
}

func relativeTimeFormatFormat(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	rtf := thisRelativeTimeFormat(cx, this, "format")
	var b strings.Builder
	for _, p := range rtf.partitionArgs(cx, args) {
		b.WriteString(p.value)
	}
	return newString(cx, b.String())
}

func relativeTimeFormatFormatToParts(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	rtf := thisRelativeTimeFormat(cx, this, "formatToParts")
	parts := rtf.partitionArgs(cx, args)
	return unitPartsArray(cx, len(parts), func(i int) (string, string, string) {
		return parts[i].typ, parts[i].value, parts[i].unit
	})
}

func relativeTimeFormatResolvedOptions(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	rtf := thisRelativeTimeFormat(cx, this, "resolvedOptions")
	return resolvedOptions(cx, "locale", rtf.locale, "style", rtf.style, "numeric", rtf.numeric, "numberingSystem", rtf.numberingSystem)
}

// unitPartsArray returns the parts as an array of objects with the properties "type" and
// "value", and "unit" for the parts with a unit.
func unitPartsArray(cx *engine.ExecutionContext, n int, part func(i int) (typ, value, unit string)) rtvalue.Value {
	keys := [...]rtvalue.PropKey{
		rtvalue.NamedKey(cx.Intern("type")),
		rtvalue.NamedKey(cx.Intern("value")),
		rtvalue.NamedKey(cx.Intern("unit")),
	}
	vals := engine.MakeValues(cx, int64(n))
	var p poll.Pacer
	for i := range n {
		p.Step(cx)
		typ, value, unit := part(i)
		checkStringLength(cx, len(value))
		props := [3]rtvalue.Value{cx.NewString(wtf8.String(typ)), cx.NewString(wtf8.String(value))}
		propertyCount := 2
		if unit != "" {
			props[2] = cx.NewString(wtf8.String(unit))
			propertyCount++
		}
		vals[i] = rtvalue.ObjectValue(cx.NewObjectFromProperties(keys[:propertyCount], props[:propertyCount]))
	}
	return cx.NewArrayOf(vals)
}

// relTimePatterns holds the patterns of a unit in a width for a locale.
type relTimePatterns struct {
	locale locale.CLDR
	// prefix is the prefix of the keys of the patterns in the records.
	prefix string
}

// relTimePatternsOf returns the patterns of the CLDR locale l for the singular unit and the
// style ("long", "short" or "narrow").
func relTimePatternsOf(l locale.CLDR, unit, style string) relTimePatterns {
	return relTimePatterns{
		locale: l,
		prefix: unit + style[:1] + "|",
	}
}

// named returns the name of the relative time at offset, such as "-1" for "yesterday" with
// the unit day, and reports whether there is one.
func (p relTimePatterns) named(offset string) (string, bool) {
	return locale.LookupField(cldr.RelativeTimeData, p.locale, p.prefix+offset)
}

// relTimePluralLetters maps the plural categories to the letters of the keys of the records.
var relTimePluralLetters = map[string]string{
	"zero":  "z",
	"one":   "o",
	"two":   "t",
	"few":   "f",
	"many":  "m",
	"other": "x",
}

// pattern returns the pattern with the placeholder {0} for the future, or the past when past
// is true, and the plural category, falling back to that of "other".
func (p relTimePatterns) pattern(past bool, category string) string {
	tense := "f"
	if past {
		tense = "p"
	}
	if v, ok := locale.LookupField(cldr.RelativeTimeData, p.locale, p.prefix+tense+relTimePluralLetters[category]); ok {
		return v
	}
	v, _ := locale.LookupField(cldr.RelativeTimeData, p.locale, p.prefix+tense+"x")
	return v
}
