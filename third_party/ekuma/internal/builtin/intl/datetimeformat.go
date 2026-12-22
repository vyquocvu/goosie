// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl

import (
	"math"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/datetime"
	"github.com/hajimehoshi/ekuma/internal/intl/date"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/localetag"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/temporal"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// dateTimeFormatData holds the internal slots of an Intl.DateTimeFormat object.
type dateTimeFormatData struct {
	locale   string
	calendar string
	nu       string
	// timeZone is [[TimeZone]], and tz the time zone it identifies.
	timeZone string
	tz       temporal.TimeZone
	// hourCycle is [[HourCycle]], or empty when it is undefined.
	hourCycle string
	dateStyle string
	timeStyle string

	format *date.Format
	// Inputs retained to lazily compute the six Temporal *date.Format slots on first use.
	hc                  string
	comps               date.Components
	hasStyle            bool
	hasToLocaleStringTZ bool
	temporalFormats     [6]*date.Format
	temporalComputed    uint8

	formatters  map[*date.Format]*date.Formatter
	boundFormat *value.Object
}

// DateTimeZoneName returns the localized name for Date strings, or empty if unavailable.
func DateTimeZoneName(cx *engine.ExecutionContext, tz datetime.TimeZone, t int64, offset datetime.MinuteOffset) string {
	return date.DateTimeZoneName(locale.DataLocale(defaultLocale(cx)), tz, t, offset)
}

// calendarsOf returns the calendars that DateTimeFormat supports for the available locale l,
// its default first.
func calendarsOf(l string) []string {
	def := "gregory"
	if t, ok := locale.Parse(nil, l); ok {
		if cals := locale.CalendarsOf(t); len(cals) > 0 {
			def = cals[0]
		}
	}
	// "islamic" stands for "islamic-tbla".
	return append(append([]string{def}, locale.Calendars...), "islamic")
}

// resolvedCalendar returns the calendar that DateTimeFormat uses for the calendar cal of its
// locale.
func resolvedCalendar(cal string) string {
	if cal == "islamic" {
		return "islamic-tbla"
	}
	return cal
}

// hourCyclesOf returns the values of the key "hc": null, which is an empty string, first.
func hourCyclesOf(string) []string {
	return []string{"", "h11", "h12", "h23", "h24"}
}

// typeOption reads the option name, which must match the type production of a Unicode locale
// identifier.
func typeOption(cx *engine.ExecutionContext, options *value.Object, name string) (string, bool) {
	s, ok := getOption(cx, options, name)
	if !ok {
		return "", false
	}
	c, okASCII := asciiLower(cx, s)
	if !okASCII || !localetag.IsType(cx, c) {
		cx.ThrowRangeError(cx.DisplayString(cx.NewString(wtf8.String(s))) + " is not a valid value for " + name)
	}
	return c, true
}

// componentOptions are the options of the components in the order of Table 16, with their
// values.
var componentOptions = []struct {
	name   string
	values []string
}{
	{"weekday", []string{"narrow", "short", "long"}},
	{"era", []string{"narrow", "short", "long"}},
	{"year", []string{"2-digit", "numeric"}},
	{"month", []string{"2-digit", "numeric", "narrow", "short", "long"}},
	{"day", []string{"2-digit", "numeric"}},
	{"dayPeriod", []string{"narrow", "short", "long"}},
	{"hour", []string{"2-digit", "numeric"}},
	{"minute", []string{"2-digit", "numeric"}},
	{"second", []string{"2-digit", "numeric"}},
	{"fractionalSecondDigits", nil},
	{"timeZoneName", []string{"short", "long", "shortOffset", "longOffset", "shortGeneric", "longGeneric"}},
}

// createDateTimeFormat implements CreateDateTimeFormat after OrdinaryCreateFromConstructor.
// toLocaleStringTZ is the time zone of Temporal.ZonedDateTime.prototype.toLocaleString, or
// nil.
func createDateTimeFormat(cx *engine.ExecutionContext, locales, opts value.Value, required, defaults string, toLocaleStringTZ *temporal.TimeZone) *dateTimeFormatData {
	requested := canonicalizeLocaleList(cx, locales)
	options := optionsObject(cx, opts)
	bestFit := localeMatcher(cx, options)
	cal, hasCal := typeOption(cx, options, "calendar")
	nu, hasNu := typeOption(cx, options, "numberingSystem")
	hour12 := getOptionValue(cx, options, "hour12")
	if !hour12.IsUndefined() {
		hour12 = value.Bool(value.ToBoolean(hour12))
	}
	hourCycle, hasHourCycle := getOption(cx, options, "hourCycle", "h11", "h12", "h23", "h24")
	hcKey := locale.ExtensionKey{
		Key:       "hc",
		Option:    hourCycle,
		HasOption: hasHourCycle,
		Values:    hourCyclesOf,
	}
	if !hour12.IsUndefined() {
		hcKey.Option = ""
		hcKey.HasOption = true
		hcKey.OptionNull = true
	}
	res := locale.ResolveLocale(cx, requested, defaultLocale(cx), bestFit, []locale.ExtensionKey{{
		Key:       "ca",
		Option:    cal,
		HasOption: hasCal,
		Values:    calendarsOf,
	}, hcKey, {
		Key:       "nu",
		Option:    nu,
		HasOption: hasNu,
		Values:    numberingSystemsOf,
	}})
	dtf := &dateTimeFormatData{
		locale:   res.Locale,
		calendar: resolvedCalendar(res.Values[0]),
		nu:       res.Values[2],
	}
	def, hc12, hc24 := date.HourCycles(res.Locale)
	hc := res.Values[1]
	switch {
	case hour12.IsUndefined():
		if hc == "" {
			hc = def
		}
	case value.ToBoolean(hour12):
		hc = hc12
	default:
		hc = hc24
	}

	tzv := getOptionValue(cx, options, "timeZone")
	switch {
	case tzv.IsUndefined() && toLocaleStringTZ != nil:
		dtf.tz = *toLocaleStringTZ
	case tzv.IsUndefined():
		dtf.tz = builtin.SystemTimeZone(cx)
	default:
		if toLocaleStringTZ != nil {
			cx.ThrowTypeError("the timeZone option is not allowed in Temporal.ZonedDateTime.prototype.toLocaleString")
		}
		text := cx.ToStringValue(tzv)
		name, ok := wtf8.ASCIIString(cx, text.String(), 0)
		if !ok {
			cx.ThrowRangeError("invalid time zone: " + cx.DisplayString(text))
		}
		id, offset, isOffset, err := temporal.ParseTimeZoneIdentifier(cx, name)
		switch {
		case err != nil:
			cx.ThrowRangeError("invalid time zone: " + cx.DisplayString(text))
		case isOffset:
			dtf.tz = temporal.OffsetTimeZone(offset)
		default:
			z, ok := temporal.GetAvailableNamedTimeZone(id)
			if !ok {
				cx.ThrowRangeError("invalid time zone: " + cx.DisplayString(text))
			}
			dtf.tz = z
		}
	}
	dtf.timeZone = dtf.tz.ID()

	var comps date.Components
	hasExplicit := false
	for _, o := range componentOptions {
		var v string
		if o.name == "fractionalSecondDigits" {
			if n := getNumberOption(cx, options, o.name, 1, 3, -1); n > 0 {
				comps.FractionalSecondDigits = n
				hasExplicit = true
			}
			continue
		}
		v, _ = getOption(cx, options, o.name, o.values...)
		if v != "" {
			hasExplicit = true
		}
		setComponent(&comps, o.name, v)
	}
	// The basic format matcher is the best fit one.
	getStringOption(cx, options, "formatMatcher", "best fit", "basic", "best fit")
	dtf.dateStyle, _ = getOption(cx, options, "dateStyle", "full", "long", "medium", "short")
	dtf.timeStyle, _ = getOption(cx, options, "timeStyle", "full", "long", "medium", "short")

	l, c := dtf.locale, dtf.calendar
	dtf.hc = hc
	dtf.comps = comps
	dtf.hasToLocaleStringTZ = toLocaleStringTZ != nil
	if dtf.dateStyle != "" || dtf.timeStyle != "" {
		if hasExplicit {
			cx.ThrowTypeError("dateStyle and timeStyle cannot be used with date and time components")
		}
		if required == date.Date && dtf.timeStyle != "" {
			cx.ThrowTypeError("timeStyle is not allowed for a date")
		}
		if required == date.Time && dtf.dateStyle != "" {
			cx.ThrowTypeError("dateStyle is not allowed for a time")
		}
		dtf.hasStyle = true
		dtf.format = date.NewStyleFormat(l, c, hc, dtf.nu, dtf.dateStyle, dtf.timeStyle)
	} else {
		fc, ok := date.TemporalComponents(comps, required, defaults, date.InheritAll)
		if ok {
			dtf.format = date.NewFormat(l, c, hc, dtf.nu, fc)
		}
	}
	if dtf.format.HasHour() {
		dtf.hourCycle = hc
	}
	return dtf
}

// setComponent sets the component name of c to v.
func setComponent(c *date.Components, name, v string) {
	switch name {
	case "weekday":
		c.Weekday = v
	case "era":
		c.Era = v
	case "year":
		c.Year = v
	case "month":
		c.Month = v
	case "day":
		c.Day = v
	case "dayPeriod":
		c.DayPeriod = v
	case "hour":
		c.Hour = v
	case "minute":
		c.Minute = v
	case "second":
		c.Second = v
	case "timeZoneName":
		c.TimeZoneName = v
	}
}

// formatter returns the formatter of the format f.
func (dtf *dateTimeFormatData) formatter(f *date.Format) *date.Formatter {
	if dtf.formatters == nil {
		dtf.formatters = map[*date.Format]*date.Formatter{}
	}
	fm, ok := dtf.formatters[f]
	if !ok {
		fm = date.NewFormatter(f, dtf.nu, dtf.tz)
		dtf.formatters[f] = fm
	}
	return fm
}

// temporalFormat lazily computes and caches the format for a Temporal kind.
func (dtf *dateTimeFormatData) temporalFormat(kind temporalKind) *date.Format {
	var idx int
	switch kind {
	case temporalPlainDate:
		idx = 0
	case temporalPlainYearMonth:
		idx = 1
	case temporalPlainMonthDay:
		idx = 2
	case temporalPlainTime:
		idx = 3
	case temporalPlainDateTime:
		idx = 4
	case temporalInstant:
		idx = 5
	default:
		return nil
	}
	bit := uint8(1) << idx
	if dtf.temporalComputed&bit != 0 {
		return dtf.temporalFormats[idx]
	}
	var f *date.Format
	if dtf.hasStyle {
		best := dtf.format
		switch kind {
		case temporalPlainDate:
			if dtf.dateStyle != "" {
				f = best.Adjust(dtf.hc, "weekday", "era", "year", "month", "day")
			}
		case temporalPlainYearMonth:
			if dtf.dateStyle != "" {
				f = best.Adjust(dtf.hc, "era", "year", "month")
			}
		case temporalPlainMonthDay:
			if dtf.dateStyle != "" {
				f = best.Adjust(dtf.hc, "month", "day")
			}
		case temporalPlainTime:
			if dtf.timeStyle != "" {
				f = best.Adjust(dtf.hc, "dayPeriod", "hour", "minute", "second", "fractionalSecondDigits")
			}
		case temporalPlainDateTime:
			f = best.Adjust(dtf.hc, "weekday", "era", "year", "month", "day", "dayPeriod", "hour", "minute", "second", "fractionalSecondDigits")
		case temporalInstant:
			f = best
		}
	} else {
		format := func(required, defaults, inherit string) *date.Format {
			fc, ok := date.TemporalComponents(dtf.comps, required, defaults, inherit)
			if !ok {
				return nil
			}
			return date.NewFormat(dtf.locale, dtf.calendar, dtf.hc, dtf.nu, fc)
		}
		switch kind {
		case temporalPlainDate:
			f = format(date.Date, date.Date, date.InheritRelevant)
		case temporalPlainYearMonth:
			f = format(date.YearMonth, date.YearMonth, date.InheritRelevant)
		case temporalPlainMonthDay:
			f = format(date.MonthDay, date.MonthDay, date.InheritRelevant)
		case temporalPlainTime:
			f = format(date.Time, date.Time, date.InheritRelevant)
		case temporalPlainDateTime:
			f = format(date.Any, date.All, date.InheritRelevant)
		case temporalInstant:
			if dtf.hasToLocaleStringTZ {
				f = format(date.Any, date.ZonedDateTime, date.InheritAll)
			} else {
				f = format(date.Any, date.All, date.InheritAll)
			}
		}
	}
	if kind == temporalPlainMonthDay && f != nil {
		f = f.ForPlainMonthDay()
	}
	dtf.temporalFormats[idx] = f
	dtf.temporalComputed |= bit
	return f
}

// temporalKind is a type of the Temporal objects that DateTimeFormat formats.
type temporalKind int

const (
	temporalNone temporalKind = iota
	temporalPlainDate
	temporalPlainYearMonth
	temporalPlainMonthDay
	temporalPlainTime
	temporalPlainDateTime
	temporalZonedDateTime
	temporalInstant
)

// temporalValue is the internal slots of a Temporal object that DateTimeFormat formats.
type temporalValue struct {
	kind temporalKind
	// dateTime is the date and time of a plain object.
	dateTime temporal.ISODateTime
	calendar string
	// epochNs is the instant of a ZonedDateTime or an Instant.
	epochNs  temporal.Int128
	timeZone temporal.TimeZone
}

// temporalValueOf implements IsTemporalObject: it returns the internal slots of v, and
// reports whether v is a Temporal object that DateTimeFormat formats.
func temporalValueOf(v value.Value) (temporalValue, bool) {
	if d, cal, ok := builtin.TemporalPlainDateOf(v); ok {
		return temporalValue{
			kind: temporalPlainDate,
			dateTime: temporal.ISODateTime{
				Date: d,
			},
			calendar: cal,
		}, true
	}
	if d, cal, ok := builtin.TemporalPlainYearMonthOf(v); ok {
		return temporalValue{
			kind: temporalPlainYearMonth,
			dateTime: temporal.ISODateTime{
				Date: d,
			},
			calendar: cal,
		}, true
	}
	if d, cal, ok := builtin.TemporalPlainMonthDayOf(v); ok {
		return temporalValue{
			kind: temporalPlainMonthDay,
			dateTime: temporal.ISODateTime{
				Date: d,
			},
			calendar: cal,
		}, true
	}
	if t, ok := builtin.TemporalPlainTimeOf(v); ok {
		return temporalValue{
			kind: temporalPlainTime,
			dateTime: temporal.ISODateTime{
				Date: temporal.ISODate{
					Year:  1970,
					Month: 1,
					Day:   1,
				},
				Time: t,
			},
		}, true
	}
	if dt, cal, ok := builtin.TemporalPlainDateTimeOf(v); ok {
		return temporalValue{
			kind:     temporalPlainDateTime,
			dateTime: dt,
			calendar: cal,
		}, true
	}
	if ns, tz, cal, ok := builtin.TemporalZonedDateTimeOf(v); ok {
		return temporalValue{
			kind:     temporalZonedDateTime,
			calendar: cal,
			epochNs:  ns,
			timeZone: tz,
		}, true
	}
	if ns, ok := builtin.TemporalInstantOf(v); ok {
		return temporalValue{
			kind:    temporalInstant,
			epochNs: ns,
		}, true
	}
	return temporalValue{}, false
}

// formattable is a value that DateTimeFormat formats: a time value or a Temporal object.
type formattable struct {
	t        float64
	temporal temporalValue
	// isTemporal reports whether the value is a Temporal object.
	isTemporal bool
}

// toDateTimeFormattable implements ToDateTimeFormattable.
func toDateTimeFormattable(cx *engine.ExecutionContext, v value.Value) formattable {
	if tv, ok := temporalValueOf(v); ok {
		return formattable{
			temporal:   tv,
			isTemporal: true,
		}
	}
	return formattable{
		t: cx.ToNumber(v),
	}
}

// dateArg implements the conversion of the argument date of format and formatToParts.
func dateArg(cx *engine.ExecutionContext, v value.Value) formattable {
	if v.IsUndefined() {
		return formattable{
			t: cx.SystemUTCEpochMilliseconds(),
		}
	}
	return toDateTimeFormattable(cx, v)
}

// epochMilliseconds returns the epoch nanoseconds ns in milliseconds, rounded toward negative
// infinity.
func epochMilliseconds(ns temporal.Int128) int64 {
	q, _ := ns.FloorDivInt64(temporal.NsPerMillisecond)
	ms, _ := q.Int64()
	return ms
}

// handleDateTimeValue implements HandleDateTimeValue, returning the format, the time in
// milliseconds since the epoch and whether it is a plain time.
func (dtf *dateTimeFormatData) handleDateTimeValue(cx *engine.ExecutionContext, x formattable) (*date.Format, int64, bool) {
	if !x.isTemporal {
		t := datetime.TimeClip(x.t)
		if math.IsNaN(t) {
			cx.ThrowRangeError("invalid time value")
		}
		return dtf.format, int64(t), false
	}
	tv := x.temporal
	var f *date.Format
	switch tv.kind {
	case temporalPlainDate:
		if tv.calendar != dtf.calendar && tv.calendar != temporal.ISO8601 {
			cx.ThrowRangeError("the calendar of the Temporal.PlainDate differs from that of the DateTimeFormat")
		}
		tv.dateTime.Time = temporal.Time{Hour: 12}
		f = dtf.temporalFormat(temporalPlainDate)
	case temporalPlainYearMonth:
		if tv.calendar != dtf.calendar {
			cx.ThrowRangeError("the calendar of the Temporal.PlainYearMonth differs from that of the DateTimeFormat")
		}
		tv.dateTime.Time = temporal.Time{Hour: 12}
		f = dtf.temporalFormat(temporalPlainYearMonth)
	case temporalPlainMonthDay:
		if tv.calendar != dtf.calendar {
			cx.ThrowRangeError("the calendar of the Temporal.PlainMonthDay differs from that of the DateTimeFormat")
		}
		tv.dateTime.Time = temporal.Time{Hour: 12}
		f = dtf.temporalFormat(temporalPlainMonthDay)
	case temporalPlainTime:
		f = dtf.temporalFormat(temporalPlainTime)
	case temporalPlainDateTime:
		if tv.calendar != dtf.calendar && tv.calendar != temporal.ISO8601 {
			cx.ThrowRangeError("the calendar of the Temporal.PlainDateTime differs from that of the DateTimeFormat")
		}
		f = dtf.temporalFormat(temporalPlainDateTime)
	case temporalInstant:
		return dtf.temporalFormat(temporalInstant), epochMilliseconds(tv.epochNs), false
	default:
		cx.ThrowTypeError("Intl.DateTimeFormat cannot format a Temporal.ZonedDateTime")
	}
	if f == nil {
		cx.ThrowTypeError("the DateTimeFormat has no format for the Temporal object")
	}
	return f, epochMilliseconds(tv.dateTime.UTCEpochNanoseconds()), true
}

// partitionDateTimePattern implements PartitionDateTimePattern.
func (dtf *dateTimeFormatData) partitionDateTimePattern(cx *engine.ExecutionContext, x formattable) []date.Part {
	f, t, plain := dtf.handleDateTimeValue(cx, x)
	return dtf.formatter(f).Format(t, plain)
}

// formatDateTime implements FormatDateTime.
func (dtf *dateTimeFormatData) formatDateTime(cx *engine.ExecutionContext, x formattable) value.Value {
	var b strings.Builder
	for _, p := range dtf.partitionDateTimePattern(cx, x) {
		b.WriteString(p.Value)
	}
	return cx.NewStringBuilder(&b, false)
}

// partitionDateTimeRangePattern implements PartitionDateTimeRangePattern.
func (dtf *dateTimeFormatData) partitionDateTimeRangePattern(cx *engine.ExecutionContext, x, y formattable) []date.RangePart {
	if x.isTemporal || y.isTemporal {
		if !x.isTemporal || !y.isTemporal || x.temporal.kind != y.temporal.kind {
			cx.ThrowTypeError("formatRange requires two Temporal objects of the same type")
		}
	}
	f, tx, plain := dtf.handleDateTimeValue(cx, x)
	_, ty, _ := dtf.handleDateTimeValue(cx, y)
	return dtf.formatter(f).FormatRange(tx, ty, plain)
}

// newDateTimeFormat implements the Intl.DateTimeFormat constructor.
func newDateTimeFormat(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	proto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicIntlDateTimeFormatPrototype)
	dtf := cx.NewIntlObject(proto, createDateTimeFormat(cx, arg(args, 0), arg(args, 1), date.Any, date.Date, nil))
	// ChainDateTimeFormat.
	if nt == nil && cx.OrdinaryHasInstance(value.ObjectValue(cx.Intrinsic(value.IntrinsicIntlDateTimeFormat)), this) {
		var d value.PropDesc
		d.SetValue(value.ObjectValue(dtf))
		d.SetWritable(false)
		d.SetEnumerable(false)
		d.SetConfigurable(false)
		cx.DefinePropertyOrThrow(this.Object(), value.NamedKey(cx.IntlFallbackSymbol()), d)
		return this
	}
	return value.ObjectValue(dtf)
}

// unwrapDateTimeFormat implements UnwrapDateTimeFormat followed by the check of the internal
// slot.
func unwrapDateTimeFormat(cx *engine.ExecutionContext, this value.Value, name string) *dateTimeFormatData {
	if !this.IsObject() {
		cx.ThrowTypeError("Intl.DateTimeFormat.prototype." + name + " called on a value that is not an object")
	}
	if dtf, ok := value.IntlData(this).(*dateTimeFormatData); ok {
		return dtf
	}
	if cx.OrdinaryHasInstance(value.ObjectValue(cx.Intrinsic(value.IntrinsicIntlDateTimeFormat)), this) {
		if dtf, ok := value.IntlData(cx.Get(this.Object(), value.NamedKey(cx.IntlFallbackSymbol()))).(*dateTimeFormatData); ok {
			return dtf
		}
	}
	cx.ThrowTypeError("Intl.DateTimeFormat.prototype." + name + " called on an object that is not an Intl.DateTimeFormat")
	return nil
}

// thisDateTimeFormat implements RequireInternalSlot for an Intl.DateTimeFormat.
func thisDateTimeFormat(cx *engine.ExecutionContext, this value.Value, name string) *dateTimeFormatData {
	dtf, ok := value.IntlData(this).(*dateTimeFormatData)
	if !ok {
		cx.ThrowTypeError("Intl.DateTimeFormat.prototype." + name + " called on an object that is not an Intl.DateTimeFormat")
	}
	return dtf
}

// rangeArgs implements the checks and conversions of the arguments of formatRange and
// formatRangeToParts.
func rangeArgs(cx *engine.ExecutionContext, args []value.Value) (formattable, formattable) {
	start, end := arg(args, 0), arg(args, 1)
	if start.IsUndefined() || end.IsUndefined() {
		cx.ThrowTypeError("formatRange requires a start and an end")
	}
	return toDateTimeFormattable(cx, start), toDateTimeFormattable(cx, end)
}

// dateTimeFormatFunction is the code of the DateTime format functions. Their state is a
// *dateTimeFormatData.
func dateTimeFormatFunction(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	dtf := cx.ActiveNativeState().(*dateTimeFormatData)
	return dtf.formatDateTime(cx, dateArg(cx, arg(args, 0)))
}

var (
	nativeNewDateTimeFormat                = engine.RegisterNative(newDateTimeFormat)
	nativeDateTimeFormatResolvedOptions    = engine.RegisterNative(dateTimeFormatResolvedOptions)
	nativeDateTimeFormatFormat             = engine.RegisterNative(dateTimeFormatFormat)
	nativeDateTimeFormatFormatToParts      = engine.RegisterNative(dateTimeFormatFormatToParts)
	nativeDateTimeFormatFormatRange        = engine.RegisterNative(dateTimeFormatFormatRange)
	nativeDateTimeFormatFormatRangeToParts = engine.RegisterNative(dateTimeFormatFormatRangeToParts)
)

// initDateTimeFormat defines Intl.DateTimeFormat.
func initDateTimeFormat(cx *engine.ExecutionContext, ns *value.Object) {
	ctor, proto := constructor(cx, ns, "DateTimeFormat", 0, value.IntrinsicIntlDateTimeFormatPrototype, nativeNewDateTimeFormat)
	cx.SetIntrinsic(value.IntrinsicIntlDateTimeFormat, ctor)

	method(cx, ctor, "supportedLocalesOf", 1, nativeSupportedLocalesOf)
	method(cx, proto, "resolvedOptions", 0, nativeDateTimeFormatResolvedOptions)
	getter(cx, proto, "format", nativeDateTimeFormatFormat)
	method(cx, proto, "formatToParts", 1, nativeDateTimeFormatFormatToParts)
	method(cx, proto, "formatRange", 2, nativeDateTimeFormatFormatRange)
	method(cx, proto, "formatRangeToParts", 2, nativeDateTimeFormatFormatRangeToParts)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Intl.DateTimeFormat"), value.FlagConfigurable)
}

func dateTimeFormatResolvedOptions(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return unwrapDateTimeFormat(cx, this, "resolvedOptions").resolvedOptions(cx)
}

var nativeDateTimeFormatFunction = engine.RegisterNative(dateTimeFormatFunction)

func dateTimeFormatFormat(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	dtf := unwrapDateTimeFormat(cx, this, "format")
	if dtf.boundFormat == nil {
		dtf.boundFormat = cx.NewNativeWithState("", 1, nativeDateTimeFormatFunction, dtf)
	}
	return value.ObjectValue(dtf.boundFormat)
}

func dateTimeFormatFormatToParts(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	dtf := thisDateTimeFormat(cx, this, "formatToParts")
	parts := dtf.partitionDateTimePattern(cx, dateArg(cx, arg(args, 0)))
	return partsArray(cx, len(parts), func(i int) (string, string, string) {
		return parts[i].Type, parts[i].Value, ""
	})
}

func dateTimeFormatFormatRange(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	dtf := thisDateTimeFormat(cx, this, "formatRange")
	x, y := rangeArgs(cx, args)
	var b strings.Builder
	for _, p := range dtf.partitionDateTimeRangePattern(cx, x, y) {
		b.WriteString(p.Value)
	}
	return cx.NewStringBuilder(&b, false)
}

func dateTimeFormatFormatRangeToParts(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	dtf := thisDateTimeFormat(cx, this, "formatRangeToParts")
	x, y := rangeArgs(cx, args)
	parts := dtf.partitionDateTimeRangePattern(cx, x, y)
	return partsArray(cx, len(parts), func(i int) (string, string, string) {
		return parts[i].Type, parts[i].Value, parts[i].Source
	})
}

// resolvedOptions implements Intl.DateTimeFormat.prototype.resolvedOptions after the check of
// the internal slot.
func (dtf *dateTimeFormatData) resolvedOptions(cx *engine.ExecutionContext) value.Value {
	out := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	set := func(name string, v value.Value) {
		cx.CreateDataPropertyOrThrow(out, value.NamedKey(cx.Intern(wtf8.String(name))), v)
	}
	str := func(name, v string) {
		if v != "" {
			set(name, cx.NewString(wtf8.String(v)))
		}
	}
	str("locale", dtf.locale)
	str("calendar", dtf.calendar)
	str("numberingSystem", dtf.nu)
	str("timeZone", dtf.timeZone)
	if dtf.hourCycle != "" {
		str("hourCycle", dtf.hourCycle)
		set("hour12", value.Bool(dtf.hourCycle == "h11" || dtf.hourCycle == "h12"))
	}
	if dtf.dateStyle == "" && dtf.timeStyle == "" {
		c := dtf.format.Components()
		str("weekday", c.Weekday)
		str("era", c.Era)
		str("year", c.Year)
		str("month", c.Month)
		str("day", c.Day)
		str("dayPeriod", c.DayPeriod)
		str("hour", c.Hour)
		str("minute", c.Minute)
		str("second", c.Second)
		if c.FractionalSecondDigits > 0 {
			set("fractionalSecondDigits", value.Number(float64(c.FractionalSecondDigits)))
		}
		str("timeZoneName", c.TimeZoneName)
	}
	str("dateStyle", dtf.dateStyle)
	str("timeStyle", dtf.timeStyle)
	return value.ObjectValue(out)
}

var nativeDurationToLocaleString = engine.RegisterNative(durationToLocaleString)

// InitTemporalToLocaleString installs the ECMA-402 toLocaleString methods on the Temporal prototypes.
func InitTemporalToLocaleString(cx *engine.ExecutionContext, _ *value.Object) {
	define := func(protoID value.Intrinsic, f value.Native) {
		method(cx, cx.Intrinsic(protoID), "toLocaleString", 0, f)
	}
	define(value.IntrinsicTemporalInstantPrototype, nativeInstantToLocaleString)
	define(value.IntrinsicTemporalPlainDatePrototype, nativePlainDateToLocaleString)
	define(value.IntrinsicTemporalPlainDateTimePrototype, nativePlainDateTimeToLocaleString)
	define(value.IntrinsicTemporalPlainMonthDayPrototype, nativePlainMonthDayToLocaleString)
	define(value.IntrinsicTemporalPlainTimePrototype, nativePlainTimeToLocaleString)
	define(value.IntrinsicTemporalPlainYearMonthPrototype, nativePlainYearMonthToLocaleString)
	define(value.IntrinsicTemporalZonedDateTimePrototype, nativeZonedDateTimeToLocaleString)
	define(value.IntrinsicTemporalDurationPrototype, nativeDurationToLocaleString)
}

var (
	nativeInstantToLocaleString        = engine.RegisterNative(temporalToLocaleStringNative("Instant", temporalInstant))
	nativePlainDateToLocaleString      = engine.RegisterNative(temporalToLocaleStringNative("PlainDate", temporalPlainDate))
	nativePlainDateTimeToLocaleString  = engine.RegisterNative(temporalToLocaleStringNative("PlainDateTime", temporalPlainDateTime))
	nativePlainMonthDayToLocaleString  = engine.RegisterNative(temporalToLocaleStringNative("PlainMonthDay", temporalPlainMonthDay))
	nativePlainTimeToLocaleString      = engine.RegisterNative(temporalToLocaleStringNative("PlainTime", temporalPlainTime))
	nativePlainYearMonthToLocaleString = engine.RegisterNative(temporalToLocaleStringNative("PlainYearMonth", temporalPlainYearMonth))
	nativeZonedDateTimeToLocaleString  = engine.RegisterNative(temporalToLocaleStringNative("ZonedDateTime", temporalZonedDateTime))
)

// temporalToLocaleStringNative returns the toLocaleString method of the prototype of the Temporal
// type name, whose objects are of kind.
//
//go:noinline
func temporalToLocaleStringNative(name string, kind temporalKind) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		tv, ok := temporalValueOf(this)
		if !ok || tv.kind != kind {
			cx.ThrowTypeError("Temporal." + name + ".prototype.toLocaleString called on an object that is not a Temporal." + name)
		}
		return formatTemporalLocaleString(cx, tv, arg(args, 0), arg(args, 1))
	}
}

// formatTemporalLocaleString implements the toLocaleString method of the Temporal object tv.
func formatTemporalLocaleString(cx *engine.ExecutionContext, tv temporalValue, locales, options value.Value) value.Value {
	switch tv.kind {
	case temporalPlainDate, temporalPlainYearMonth, temporalPlainMonthDay:
		dtf := createDateTimeFormat(cx, locales, options, date.Date, date.Date, nil)
		return dtf.formatDateTime(cx, formattable{temporal: tv, isTemporal: true})
	case temporalPlainTime:
		dtf := createDateTimeFormat(cx, locales, options, date.Time, date.Time, nil)
		return dtf.formatDateTime(cx, formattable{temporal: tv, isTemporal: true})
	case temporalZonedDateTime:
		tz := tv.timeZone
		dtf := createDateTimeFormat(cx, locales, options, date.Any, date.All, &tz)
		if tv.calendar != temporal.ISO8601 && tv.calendar != dtf.calendar {
			cx.ThrowRangeError("the calendar of the Temporal.ZonedDateTime differs from that of the DateTimeFormat")
		}
		return dtf.formatDateTime(cx, formattable{
			temporal: temporalValue{
				kind:    temporalInstant,
				epochNs: tv.epochNs,
			},
			isTemporal: true,
		})
	}
	dtf := createDateTimeFormat(cx, locales, options, date.Any, date.All, nil)
	return dtf.formatDateTime(cx, formattable{temporal: tv, isTemporal: true})
}

// DateToLocaleString, DateToLocaleDateString, and DateToLocaleTimeString implement the ECMA-402
// Date.prototype locale formatting methods.
var (
	DateToLocaleString     = nativeDateToLocaleString
	DateToLocaleDateString = nativeDateToLocaleDateString
	DateToLocaleTimeString = nativeDateToLocaleTimeString
)

var (
	nativeDateToLocaleString     = engine.RegisterNative(dateToLocaleStringNative("toLocaleString", 0, date.Any, date.All))
	nativeDateToLocaleDateString = engine.RegisterNative(dateToLocaleStringNative("toLocaleDateString", 1, date.Date, date.Date))
	nativeDateToLocaleTimeString = engine.RegisterNative(dateToLocaleStringNative("toLocaleTimeString", 2, date.Time, date.Time))
)

// dateToLocaleStringNative returns the method name of Date.prototype, which formats a date with the
// components required and defaults.
//
//go:noinline
func dateToLocaleStringNative(name string, cacheSlot int, required, defaults string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		t, ok := value.ThisTimeValue(this)
		if !ok {
			cx.ThrowTypeError("Date.prototype." + name + " requires that 'this' be a Date")
		}
		if math.IsNaN(t) {
			return cx.NewString("Invalid Date")
		}
		locales := arg(args, 0)
		options := arg(args, 1)
		if options.IsUndefined() && (locales.IsUndefined() || locales.IsString()) {
			defLoc := defaultLocale(cx)
			tzGen := cx.DefaultTimeZoneGen()
			tz := cx.DefaultTimeZone()
			hasLoc := locales.IsString()
			var loc wtf8.String
			if hasLoc {
				loc = locales.String()
			}
			cache := getRealmLocaleCache(cx)
			e := &cache.date[cacheSlot]
			if e.dtf != nil && e.defaultLocale == defLoc && e.tzGen == tzGen && e.tz == tz && e.hasLocale == hasLoc && e.locale == loc {
				return e.dtf.formatDateTime(cx, formattable{
					t: t,
				})
			}
			dtf := createDateTimeFormat(cx, locales, options, required, defaults, nil)
			if len(loc) <= maxCachedLocaleLen && canCacheSystemTimeZone(cx) {
				*e = dateLocaleCacheEntry{
					defaultLocale: defLoc,
					tzGen:         tzGen,
					tz:            tz,
					hasLocale:     hasLoc,
					locale:        cloneCacheLocale(cx, loc),
					dtf:           dtf,
				}
			}
			return dtf.formatDateTime(cx, formattable{
				t: t,
			})
		}
		dtf := createDateTimeFormat(cx, locales, options, required, defaults, nil)
		return dtf.formatDateTime(cx, formattable{
			t: t,
		})
	}
}
