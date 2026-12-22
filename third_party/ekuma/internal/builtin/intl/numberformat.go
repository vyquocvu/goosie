// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/intl/number"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	rtvalue "github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xstrings"
)

// numberFormatData holds the internal slots of an Intl.NumberFormat object.
type numberFormatData struct {
	locale string
	opts   number.Options
	digits digitSlots
	// useGrouping is false when [[UseGrouping]] is false.
	useGrouping bool
	f           *number.Formatter
	boundFormat *rtvalue.Object
}

// digitSlots tells which digit slots SetNumberFormatDigitOptions set, and the resolved
// rounding priority.
type digitSlots struct {
	hasFraction    bool
	hasSignificant bool
	priority       string
}

// optionsObject implements CoerceOptionsToObject, returning nil when v is undefined.
func optionsObject(cx *engine.ExecutionContext, v rtvalue.Value) *rtvalue.Object {
	if v.IsUndefined() {
		return nil
	}
	return cx.ToObject(v)
}

// getNumberOption implements GetNumberOption, with -1 for an undefined fallback.
func getNumberOption(cx *engine.ExecutionContext, options *rtvalue.Object, name string, minimum, maximum, fallback int) int {
	if options == nil {
		return fallback
	}
	return defaultNumberOption(cx, cx.Get(options, rtvalue.NamedKey(cx.Intern(wtf8.String(name)))), name, minimum, maximum, fallback)
}

// defaultNumberOption implements DefaultNumberOption, with -1 for an undefined fallback.
func defaultNumberOption(cx *engine.ExecutionContext, v rtvalue.Value, name string, minimum, maximum, fallback int) int {
	if v.IsUndefined() {
		return fallback
	}
	n := cx.ToNumber(v)
	if math.IsNaN(n) || math.IsInf(n, 0) || n < float64(minimum) || n > float64(maximum) {
		cx.ThrowRangeError(name + " value is out of range")
	}
	return int(math.Trunc(n))
}

// getStringOption implements GetOption for a string option with a default.
func getStringOption(cx *engine.ExecutionContext, options *rtvalue.Object, name, fallback string, values ...string) string {
	if s, ok := getOption(cx, options, name, values...); ok {
		return s
	}
	return fallback
}

// localeMatcher reads the localeMatcher option and reports whether it is "best fit".
func localeMatcher(cx *engine.ExecutionContext, options *rtvalue.Object) bool {
	return getStringOption(cx, options, "localeMatcher", "best fit", "lookup", "best fit") == "best fit"
}

// supportedLocalesOf is the method supportedLocalesOf of the constructors. It implements
// FilterLocales.
func supportedLocalesOf(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	requested := canonicalizeLocaleList(cx, arg(args, 0))
	bestFit := localeMatcher(cx, optionsObject(cx, arg(args, 1)))
	return stringArray(cx, locale.SupportedLocales(cx, requested, bestFit))
}

// setDigitOptions implements SetNumberFormatDigitOptions.
func setDigitOptions(cx *engine.ExecutionContext, d *number.Digits, slots *digitSlots, options *rtvalue.Object, minFDDefault, maxFDDefault int, notation string) {
	minInt := getNumberOption(cx, options, "minimumIntegerDigits", 1, 21, 1)
	minFD := getOptionValue(cx, options, "minimumFractionDigits")
	maxFD := getOptionValue(cx, options, "maximumFractionDigits")
	minSD := getOptionValue(cx, options, "minimumSignificantDigits")
	maxSD := getOptionValue(cx, options, "maximumSignificantDigits")
	inc := getNumberOption(cx, options, "roundingIncrement", 1, 5000, 1)
	if !slices.Contains([]int{1, 2, 5, 10, 20, 25, 50, 100, 200, 250, 500, 1000, 2000, 2500, 5000}, inc) {
		cx.ThrowRangeError("invalid roundingIncrement")
	}
	mode := getStringOption(cx, options, "roundingMode", "halfExpand", "ceil", "floor", "expand", "trunc", "halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven")
	priority := getStringOption(cx, options, "roundingPriority", "auto", "auto", "morePrecision", "lessPrecision")
	tzd := getStringOption(cx, options, "trailingZeroDisplay", "auto", "auto", "stripIfInteger")
	if inc != 1 {
		maxFDDefault = minFDDefault
	}
	d.MinimumIntegerDigits = minInt
	d.RoundingIncrement = inc
	d.RoundingMode = mode
	d.StripIfInteger = tzd == "stripIfInteger"
	hasSD := !minSD.IsUndefined() || !maxSD.IsUndefined()
	hasFD := !minFD.IsUndefined() || !maxFD.IsUndefined()
	needSD, needFD := true, true
	if priority == "auto" {
		needSD = hasSD
		needFD = !hasSD && (hasFD || notation != "compact")
	}
	if needSD {
		if hasSD {
			d.MinimumSignificantDigits = defaultNumberOption(cx, minSD, "minimumSignificantDigits", 1, 21, 1)
			d.MaximumSignificantDigits = defaultNumberOption(cx, maxSD, "maximumSignificantDigits", d.MinimumSignificantDigits, 21, 21)
		} else {
			d.MinimumSignificantDigits = 1
			d.MaximumSignificantDigits = 21
		}
	}
	if needFD {
		if hasFD {
			lo := defaultNumberOption(cx, minFD, "minimumFractionDigits", 0, 100, -1)
			hi := defaultNumberOption(cx, maxFD, "maximumFractionDigits", 0, 100, -1)
			switch {
			case lo < 0:
				lo = min(minFDDefault, hi)
			case hi < 0:
				hi = max(maxFDDefault, lo)
			case lo > hi:
				cx.ThrowRangeError("minimumFractionDigits is greater than maximumFractionDigits")
			}
			d.MinimumFractionDigits = lo
			d.MaximumFractionDigits = hi
		} else {
			d.MinimumFractionDigits = minFDDefault
			d.MaximumFractionDigits = maxFDDefault
		}
	}
	slots.hasFraction = needFD
	slots.hasSignificant = needSD
	switch {
	case !needSD && !needFD:
		d.MinimumFractionDigits = 0
		d.MaximumFractionDigits = 0
		d.MinimumSignificantDigits = 1
		d.MaximumSignificantDigits = 2
		d.RoundingType = number.MorePrecision
		slots.priority = "morePrecision"
		slots.hasFraction = true
		slots.hasSignificant = true
	case priority == "morePrecision":
		d.RoundingType = number.MorePrecision
		slots.priority = "morePrecision"
	case priority == "lessPrecision":
		d.RoundingType = number.LessPrecision
		slots.priority = "lessPrecision"
	case hasSD:
		d.RoundingType = number.SignificantDigits
		slots.priority = "auto"
	default:
		d.RoundingType = number.FractionDigits
		slots.priority = "auto"
	}
	if inc != 1 {
		if d.RoundingType != number.FractionDigits {
			cx.ThrowTypeError("roundingIncrement requires fraction digits rounding")
		}
		if d.MaximumFractionDigits != d.MinimumFractionDigits {
			cx.ThrowRangeError("roundingIncrement requires equal minimumFractionDigits and maximumFractionDigits")
		}
	}
}

// isWellFormedCurrencyCode implements IsWellFormedCurrencyCode.
func isWellFormedCurrencyCode(s string) bool {
	if len(s) != 3 {
		return false
	}
	for i := range 3 {
		c := s[i] | 0x20
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

// isWellFormedUnitIdentifier implements IsWellFormedUnitIdentifier.
func isWellFormedUnitIdentifier(s string) bool {
	if _, ok := slices.BinarySearch(sanctionedUnits, s); ok {
		return true
	}
	num, den, ok := strings.Cut(s, "-per-")
	if !ok {
		return false
	}
	_, okN := slices.BinarySearch(sanctionedUnits, num)
	_, okD := slices.BinarySearch(sanctionedUnits, den)
	return okN && okD
}

// numberingSystemsOf returns the numbering systems that NumberFormat supports for the
// available locale l, its default first.
func numberingSystemsOf(l string) []string {
	def := locale.NumberingSystemOf(locale.DataLocale(l))
	return append([]string{def}, locale.NumberingSystems()...)
}

func resolveNumberingSystemLocale(cx *engine.ExecutionContext, requested []string, options *rtvalue.Object) locale.Resolution {
	bestFit := localeMatcher(cx, options)
	nu, hasNu := typeOption(cx, options, "numberingSystem")
	return locale.ResolveLocale(cx, requested, defaultLocale(cx), bestFit, []locale.ExtensionKey{{
		Key:       "nu",
		Option:    nu,
		HasOption: hasNu,
		Values:    numberingSystemsOf,
	}})
}

// createNumberFormat implements the steps of the Intl.NumberFormat constructor that resolve
// the internal slots.
func createNumberFormat(cx *engine.ExecutionContext, locales, opts rtvalue.Value) *numberFormatData {
	requested := canonicalizeLocaleList(cx, locales)
	options := optionsObject(cx, opts)
	res := resolveNumberingSystemLocale(cx, requested, options)
	nf := &numberFormatData{
		locale: res.Locale,
	}
	o := &nf.opts
	o.Locale = res.DataLocale
	o.NumberingSystem = res.Values[0]

	// SetNumberFormatUnitOptions.
	o.Style = getStringOption(cx, options, "style", "decimal", "decimal", "percent", "currency", "unit")
	currency, hasCurrency := getOption(cx, options, "currency")
	if !hasCurrency {
		if o.Style == "currency" {
			cx.ThrowTypeError("currency is required with the currency style")
		}
	} else if !isWellFormedCurrencyCode(currency) {
		cx.ThrowRangeError("invalid currency code: " + cx.DisplayString(cx.NewString(wtf8.String(currency))))
	}
	currencyDisplay := getStringOption(cx, options, "currencyDisplay", "symbol", "code", "symbol", "narrowSymbol", "name")
	currencySign := getStringOption(cx, options, "currencySign", "standard", "standard", "accounting")
	unit, hasUnit := getOption(cx, options, "unit")
	if !hasUnit {
		if o.Style == "unit" {
			cx.ThrowTypeError("unit is required with the unit style")
		}
	} else if !isWellFormedUnitIdentifier(unit) {
		cx.ThrowRangeError("invalid unit: " + cx.DisplayString(cx.NewString(wtf8.String(unit))))
	}
	unitDisplay := getStringOption(cx, options, "unitDisplay", "short", "short", "narrow", "long")
	if o.Style == "currency" {
		o.Currency = strings.ToUpper(currency)
		o.CurrencyDisplay = currencyDisplay
		o.CurrencySign = currencySign
	}
	if o.Style == "unit" {
		o.Unit = unit
		o.UnitDisplay = unitDisplay
	}

	o.Notation = getStringOption(cx, options, "notation", "standard", "standard", "scientific", "engineering", "compact")
	minFD, maxFD := 0, 3
	switch {
	case o.Style == "currency" && o.Notation == "standard":
		minFD = number.CurrencyDigits(o.Currency)
		maxFD = minFD
	case o.Style == "percent":
		minFD, maxFD = 0, 0
	}
	setDigitOptions(cx, &o.Digits, &nf.digits, options, minFD, maxFD, o.Notation)
	compactDisplay := getStringOption(cx, options, "compactDisplay", "short", "short", "long")
	defaultUseGrouping := "auto"
	if o.Notation == "compact" {
		o.CompactDisplay = compactDisplay
		defaultUseGrouping = "min2"
	}
	o.UseGrouping = defaultUseGrouping
	nf.useGrouping = true
	if v := getOptionValue(cx, options, "useGrouping"); !v.IsUndefined() {
		switch {
		case v.IsBool() && rtvalue.ToBoolean(v):
			o.UseGrouping = "always"
		case !rtvalue.ToBoolean(v):
			o.UseGrouping = ""
			nf.useGrouping = false
		default:
			s := enumString(cx, cx.ToStringValue(v), "useGrouping", "min2", "auto", "always", "true", "false")
			if s != "true" && s != "false" {
				o.UseGrouping = s
			}
		}
	}
	o.SignDisplay = getStringOption(cx, options, "signDisplay", "auto", "auto", "never", "always", "exceptZero", "negative")
	nf.f = number.NewFormatter(o)
	return nf
}

func bigIntDecimal(cx *engine.ExecutionContext, x rtvalue.Value) number.Decimal {
	if i, ok := x.BigInt64(); ok {
		return number.FromInteger(cx, strconv.FormatInt(i, 10))
	}
	// Only the formatted output is subject to the JavaScript string length limit.
	return number.FromInteger(cx, string(numconv.FormatBigInt(cx, x.BigInt(), 10)))
}

// toIntlMathematicalValue implements ToIntlMathematicalValue.
func toIntlMathematicalValue(cx *engine.ExecutionContext, v rtvalue.Value) number.Decimal {
	p := cx.ToPrimitive(v, engine.HintNumber)
	switch {
	case p.IsBigInt():
		return bigIntDecimal(cx, p)
	case p.IsString():
		s, backingLen := rtvalue.StringWithBacking(p)
		body, ok := wtf8.ASCIIString(cx, xstrings.TrimWhiteSpace(cx, s, true, true), 0)
		if !ok {
			return number.FromFloat(math.NaN())
		}
		return number.ParseBacked(cx, body, backingLen)
	}
	return number.FromFloat(cx.ToNumber(p))
}

// newNumberFormat implements the Intl.NumberFormat constructor.
func newNumberFormat(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	nt := cx.GetNewTarget()
	proto := cx.GetPrototypeFromConstructor(nt, rtvalue.IntrinsicIntlNumberFormatPrototype)
	nf := cx.NewIntlObject(proto, createNumberFormat(cx, arg(args, 0), arg(args, 1)))
	// ChainNumberFormat.
	if nt == nil && cx.OrdinaryHasInstance(rtvalue.ObjectValue(cx.Intrinsic(rtvalue.IntrinsicIntlNumberFormat)), this) {
		var d rtvalue.PropDesc
		d.SetValue(rtvalue.ObjectValue(nf))
		d.SetWritable(false)
		d.SetEnumerable(false)
		d.SetConfigurable(false)
		cx.DefinePropertyOrThrow(this.Object(), rtvalue.NamedKey(cx.IntlFallbackSymbol()), d)
		return this
	}
	return rtvalue.ObjectValue(nf)
}

// unwrapNumberFormat implements UnwrapNumberFormat followed by the check of the internal
// slot.
func unwrapNumberFormat(cx *engine.ExecutionContext, this rtvalue.Value, name string) *numberFormatData {
	if !this.IsObject() {
		cx.ThrowTypeError("Intl.NumberFormat.prototype." + name + " called on a value that is not an object")
	}
	if nf, ok := rtvalue.IntlData(this).(*numberFormatData); ok {
		return nf
	}
	if cx.OrdinaryHasInstance(rtvalue.ObjectValue(cx.Intrinsic(rtvalue.IntrinsicIntlNumberFormat)), this) {
		if nf, ok := rtvalue.IntlData(cx.Get(this.Object(), rtvalue.NamedKey(cx.IntlFallbackSymbol()))).(*numberFormatData); ok {
			return nf
		}
	}
	cx.ThrowTypeError("Intl.NumberFormat.prototype." + name + " called on an object that is not an Intl.NumberFormat")
	return nil
}

// thisNumberFormat implements RequireInternalSlot for an Intl.NumberFormat.
func thisNumberFormat(cx *engine.ExecutionContext, this rtvalue.Value, name string) *numberFormatData {
	nf, ok := rtvalue.IntlData(this).(*numberFormatData)
	if !ok {
		cx.ThrowTypeError("Intl.NumberFormat.prototype." + name + " called on an object that is not an Intl.NumberFormat")
	}
	return nf
}

// partsArray returns the parts as an array of objects with the properties "type" and
// "value", and "source" for range parts.
func partsArray[S ~string](cx *engine.ExecutionContext, n int, part func(i int) (typ string, value S, source string)) rtvalue.Value {
	keys := [...]rtvalue.PropKey{
		rtvalue.NamedKey(cx.Intern("type")),
		rtvalue.NamedKey(cx.Intern("value")),
		rtvalue.NamedKey(cx.Intern("source")),
	}
	vals := engine.MakeValues(cx, int64(n))
	var p poll.Pacer
	for i := range n {
		p.Step(cx)
		typ, value, source := part(i)
		checkStringLength(cx, len(value))
		props := [3]rtvalue.Value{cx.NewString(wtf8.String(typ)), cx.NewString(wtf8.String(value))}
		propertyCount := 2
		if source != "" {
			props[2] = cx.NewString(wtf8.String(source))
			propertyCount++
		}
		vals[i] = rtvalue.ObjectValue(cx.NewObjectFromProperties(keys[:propertyCount], props[:propertyCount]))
	}
	return cx.NewArrayOf(vals)
}

// maxNumberFormatParts bounds the number of parts materialized by formatToParts and
// formatRangeToParts to avoid multi-GiB allocations and 32-bit slice panics on huge BigInts.
const maxNumberFormatParts = 1 << 20

// parseRangeArgs validates and converts the start and end arguments of formatRange / formatRangeToParts.
func (nf *numberFormatData) parseRangeArgs(cx *engine.ExecutionContext, args []rtvalue.Value) (number.Decimal, number.Decimal) {
	start, end := arg(args, 0), arg(args, 1)
	if start.IsUndefined() || end.IsUndefined() {
		cx.ThrowTypeError("formatRange requires a start and an end")
	}
	x := toIntlMathematicalValue(cx, start)
	y := toIntlMathematicalValue(cx, end)
	if x.IsNaN() || y.IsNaN() {
		cx.ThrowRangeError("the start or the end of a range is NaN")
	}
	return x, y
}

// numberFormatFunction is the code of the number format functions. Their state is a
// *numberFormatData.
func numberFormatFunction(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	nf := cx.ActiveNativeState().(*numberFormatData)
	x := toIntlMathematicalValue(cx, arg(args, 0))
	return formatNumberString(cx, nf, x)
}

var (
	nativeNewNumberFormat                = engine.RegisterNative(newNumberFormat)
	nativeNumberFormatResolvedOptions    = engine.RegisterNative(numberFormatResolvedOptions)
	nativeNumberFormatFormat             = engine.RegisterNative(numberFormatFormat)
	nativeNumberFormatFormatRange        = engine.RegisterNative(numberFormatFormatRange)
	nativeNumberFormatFormatRangeToParts = engine.RegisterNative(numberFormatFormatRangeToParts)
	nativeNumberFormatFormatToParts      = engine.RegisterNative(numberFormatFormatToParts)
)

// initNumberFormat defines Intl.NumberFormat.
func initNumberFormat(cx *engine.ExecutionContext, ns *rtvalue.Object) {
	ctor, proto := constructor(cx, ns, "NumberFormat", 0, rtvalue.IntrinsicIntlNumberFormatPrototype, nativeNewNumberFormat)
	cx.SetIntrinsic(rtvalue.IntrinsicIntlNumberFormat, ctor)

	method(cx, ctor, "supportedLocalesOf", 1, nativeSupportedLocalesOf)
	method(cx, proto, "resolvedOptions", 0, nativeNumberFormatResolvedOptions)
	getter(cx, proto, "format", nativeNumberFormatFormat)
	method(cx, proto, "formatRange", 2, nativeNumberFormatFormatRange)
	method(cx, proto, "formatRangeToParts", 2, nativeNumberFormatFormatRangeToParts)
	method(cx, proto, "formatToParts", 1, nativeNumberFormatFormatToParts)
	cx.Define(proto, cx.WellKnownSymbol(rtvalue.SymbolToStringTag), cx.SharedString("Intl.NumberFormat"), rtvalue.FlagConfigurable)
}

func numberFormatResolvedOptions(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	nf := unwrapNumberFormat(cx, this, "resolvedOptions")
	return nf.resolvedOptions(cx)
}

var nativeNumberFormatFunction = engine.RegisterNative(numberFormatFunction)

func numberFormatFormat(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	nf := unwrapNumberFormat(cx, this, "format")
	if nf.boundFormat == nil {
		nf.boundFormat = cx.NewNativeWithState("", 1, nativeNumberFormatFunction, nf)
	}
	return rtvalue.ObjectValue(nf.boundFormat)
}

func numberFormatFormatRange(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	nf := thisNumberFormat(cx, this, "formatRange")
	x, y := nf.parseRangeArgs(cx, args)
	s, ok := nf.f.FormatRangeToStringLimited(cx, x, y, maxStringLength)
	if !ok {
		cx.ThrowRangeError("invalid string length")
	}
	return formattedString(cx, s)
}

func numberFormatFormatRangeToParts(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	nf := thisNumberFormat(cx, this, "formatRangeToParts")
	x, y := nf.parseRangeArgs(cx, args)
	parts, ok := nf.f.FormatRangeLimited(cx, x, y, maxStringLength, maxNumberFormatParts)
	if !ok {
		cx.ThrowRangeError("invalid string length")
	}
	return partsArray(cx, len(parts), func(i int) (string, string, string) {
		return parts[i].Type, parts[i].Value, parts[i].Source
	})
}

func numberFormatFormatToParts(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	nf := thisNumberFormat(cx, this, "formatToParts")
	parts, ok := nf.f.FormatLimited(cx, toIntlMathematicalValue(cx, arg(args, 0)), maxStringLength, maxNumberFormatParts)
	if !ok {
		cx.ThrowRangeError("invalid string length")
	}
	return partsArray(cx, len(parts), func(i int) (string, string, string) {
		return parts[i].Type, parts[i].Value, ""
	})
}

// resolvedOptions implements Intl.NumberFormat.prototype.resolvedOptions after the check of
// the internal slot.
func (nf *numberFormatData) resolvedOptions(cx *engine.ExecutionContext) rtvalue.Value {
	o := &nf.opts
	out := cx.NewObject(cx.Intrinsic(rtvalue.IntrinsicObjectPrototype))
	set := func(name string, v rtvalue.Value) {
		cx.CreateDataPropertyOrThrow(out, rtvalue.NamedKey(cx.Intern(wtf8.String(name))), v)
	}
	str := func(name, v string) {
		if v != "" {
			set(name, cx.NewString(wtf8.String(v)))
		}
	}
	num := func(name string, v int) {
		set(name, rtvalue.Number(float64(v)))
	}
	str("locale", nf.locale)
	str("numberingSystem", o.NumberingSystem)
	str("style", o.Style)
	str("currency", o.Currency)
	str("currencyDisplay", o.CurrencyDisplay)
	str("currencySign", o.CurrencySign)
	str("unit", o.Unit)
	str("unitDisplay", o.UnitDisplay)
	num("minimumIntegerDigits", o.MinimumIntegerDigits)
	if nf.digits.hasFraction {
		num("minimumFractionDigits", o.MinimumFractionDigits)
		num("maximumFractionDigits", o.MaximumFractionDigits)
	}
	if nf.digits.hasSignificant {
		num("minimumSignificantDigits", o.MinimumSignificantDigits)
		num("maximumSignificantDigits", o.MaximumSignificantDigits)
	}
	if nf.useGrouping {
		str("useGrouping", o.UseGrouping)
	} else {
		set("useGrouping", rtvalue.Bool(false))
	}
	str("notation", o.Notation)
	str("compactDisplay", o.CompactDisplay)
	str("signDisplay", o.SignDisplay)
	num("roundingIncrement", o.RoundingIncrement)
	str("roundingMode", o.RoundingMode)
	str("roundingPriority", nf.digits.priority)
	if o.StripIfInteger {
		str("trailingZeroDisplay", "stripIfInteger")
	} else {
		str("trailingZeroDisplay", "auto")
	}
	return rtvalue.ObjectValue(out)
}

// formattedString returns the formatted string s, and throws a RangeError instead when it is
// longer than MaxStringLength.
func formattedString(cx *engine.ExecutionContext, s string) rtvalue.Value {
	checkStringLength(cx, len(s))
	return cx.NewString(wtf8.String(s))
}

func formatNumberString(cx *engine.ExecutionContext, nf *numberFormatData, x number.Decimal) rtvalue.Value {
	s, ok := nf.f.FormatToStringLimited(cx, x, maxStringLength)
	if !ok {
		cx.ThrowRangeError("invalid string length")
	}
	return formattedString(cx, s)
}

func localeNumberFormat(cx *engine.ExecutionContext, args []rtvalue.Value) *numberFormatData {
	locales := arg(args, 0)
	options := arg(args, 1)
	if options.IsUndefined() && (locales.IsUndefined() || locales.IsString()) {
		defLoc := defaultLocale(cx)
		hasLoc := locales.IsString()
		var loc wtf8.String
		if hasLoc {
			loc = locales.String()
		}
		cache := getRealmLocaleCache(cx)
		e := &cache.num
		if e.nf != nil && e.defaultLocale == defLoc && e.hasLocale == hasLoc && e.locale == loc {
			return e.nf
		}
		nf := createNumberFormat(cx, locales, options)
		if len(loc) <= maxCachedLocaleLen {
			*e = numberLocaleCacheEntry{
				defaultLocale: defLoc,
				hasLocale:     hasLoc,
				locale:        cloneCacheLocale(cx, loc),
				nf:            nf,
			}
		}
		return nf
	}
	return createNumberFormat(cx, locales, options)
}

var (
	nativeNumberToLocaleString = engine.RegisterNative(numberToLocaleString)
	nativeBigIntToLocaleString = engine.RegisterNative(bigIntToLocaleString)
)

// NumberToLocaleString implements ECMA-402 Number.prototype.toLocaleString.
var NumberToLocaleString = nativeNumberToLocaleString

// BigIntToLocaleString implements ECMA-402 BigInt.prototype.toLocaleString.
var BigIntToLocaleString = nativeBigIntToLocaleString

func numberToLocaleString(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	x, ok := rtvalue.ThisNumberValue(this)
	if !ok {
		cx.ThrowTypeError("Number.prototype.toLocaleString requires that 'this' be a Number")
	}
	return formatNumberString(cx, localeNumberFormat(cx, args), number.FromFloat(x))
}

func bigIntToLocaleString(cx *engine.ExecutionContext, this rtvalue.Value, args []rtvalue.Value) rtvalue.Value {
	x, ok := rtvalue.ThisBigIntValue(this)
	if !ok {
		cx.ThrowTypeError("BigInt.prototype.toLocaleString requires that 'this' be a BigInt")
	}
	nf := localeNumberFormat(cx, args)
	return formatNumberString(cx, nf, bigIntDecimal(cx, x))
}
