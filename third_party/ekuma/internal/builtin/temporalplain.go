// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/temporal"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// createPlainDate implements CreateTemporalDate.
func createPlainDate(cx *engine.ExecutionContext, d temporal.ISODate, cal string, nt *value.Object) value.Value {
	slots := makePlainDateSlots(cx, d, cal)
	proto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicTemporalPlainDatePrototype)
	return value.ObjectValue(cx.NewTemporalObject(proto, &slots))
}

// createPlainDateTime implements CreateTemporalDateTime.
func createPlainDateTime(cx *engine.ExecutionContext, dt temporal.ISODateTime, cal string, nt *value.Object) value.Value {
	slots := makePlainDateTimeSlots(cx, dt, cal)
	proto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicTemporalPlainDateTimePrototype)
	return value.ObjectValue(cx.NewTemporalObject(proto, &slots))
}

// newPlainTime implements CreateTemporalTime.
func newPlainTime(cx *engine.ExecutionContext, t temporal.Time, nt *value.Object) value.Value {
	slots := makePlainTimeSlots(cx, t)
	proto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicTemporalPlainTimePrototype)
	return value.ObjectValue(cx.NewTemporalObject(proto, &slots))
}

func thisPlainDate(cx *engine.ExecutionContext, this value.Value, name string) *plainDateSlots {
	s, ok := value.TemporalData(this).(*plainDateSlots)
	if !ok {
		incompatible(cx, "Temporal.PlainDate.prototype."+name, this)
	}
	return s
}

func thisPlainTime(cx *engine.ExecutionContext, this value.Value, name string) *plainTimeSlots {
	s, ok := value.TemporalData(this).(*plainTimeSlots)
	if !ok {
		incompatible(cx, "Temporal.PlainTime.prototype."+name, this)
	}
	return s
}

func thisPlainDateTime(cx *engine.ExecutionContext, this value.Value, name string) *plainDateTimeSlots {
	s, ok := value.TemporalData(this).(*plainDateTimeSlots)
	if !ok {
		incompatible(cx, "Temporal.PlainDateTime.prototype."+name, this)
	}
	return s
}

// toTemporalDate implements ToTemporalDate.
func toTemporalDate(cx *engine.ExecutionContext, item, options value.Value) plainDateSlots {
	if item.IsObject() {
		switch s := value.TemporalData(item).(type) {
		case *plainDateSlots:
			getOverflowOption(cx, getOptionsObject(cx, options))
			return *s
		case *zonedDateTimeSlots:
			dt := s.localDateTime()
			getOverflowOption(cx, getOptionsObject(cx, options))
			return makePlainDateSlots(cx, dt.Date, s.cal)
		case *plainDateTimeSlots:
			getOverflowOption(cx, getOptionsObject(cx, options))
			return makePlainDateSlots(cx, s.dt.Date, s.cal)
		}
		o := item.Object()
		cal := calendarWithISODefault(cx, o)
		f := prepareCalendarFields(cx, cal, o, dateFieldNames, fieldsNoneRequired)
		overflow := getOverflowOption(cx, getOptionsObject(cx, options))
		d, err := temporal.CalendarDateFromFields(cal, f, overflow)
		check(cx, err)
		return makePlainDateSlots(cx, d, cal)
	}
	str := requireString(cx, item, "date")
	p, err := temporal.ParseISODateTime(cx, str, temporal.GoalDateTime)
	check(cx, err)
	cal := canonicalizeParsedCalendar(cx, p.Calendar)
	getOverflowOption(cx, getOptionsObject(cx, options))
	return makePlainDateSlots(cx, temporal.ISODate{Year: p.Year, Month: p.Month, Day: p.Day}, cal)
}

// toTemporalDateTime implements ToTemporalDateTime.
func toTemporalDateTime(cx *engine.ExecutionContext, item, options value.Value) plainDateTimeSlots {
	if item.IsObject() {
		switch s := value.TemporalData(item).(type) {
		case *plainDateTimeSlots:
			getOverflowOption(cx, getOptionsObject(cx, options))
			return *s
		case *zonedDateTimeSlots:
			dt := s.localDateTime()
			getOverflowOption(cx, getOptionsObject(cx, options))
			return makePlainDateTimeSlots(cx, dt, s.cal)
		case *plainDateSlots:
			getOverflowOption(cx, getOptionsObject(cx, options))
			return makePlainDateTimeSlots(cx, temporal.ISODateTime{Date: s.date}, s.cal)
		}
		o := item.Object()
		cal := calendarWithISODefault(cx, o)
		f := prepareCalendarFields(cx, cal, o, dateTimeFieldNames, fieldsNoneRequired)
		overflow := getOverflowOption(cx, getOptionsObject(cx, options))
		dt := interpretDateTimeFields(cx, cal, f, overflow)
		return makePlainDateTimeSlots(cx, dt, cal)
	}
	str := requireString(cx, item, "date-time")
	p, err := temporal.ParseISODateTime(cx, str, temporal.GoalDateTime)
	check(cx, err)
	cal := canonicalizeParsedCalendar(cx, p.Calendar)
	getOverflowOption(cx, getOptionsObject(cx, options))
	return makePlainDateTimeSlots(cx, temporal.ISODateTime{
		Date: temporal.ISODate{Year: p.Year, Month: p.Month, Day: p.Day},
		Time: p.Time,
	}, cal)
}

// toTemporalTime implements ToTemporalTime.
func toTemporalTime(cx *engine.ExecutionContext, item, options value.Value) temporal.Time {
	if item.IsObject() {
		switch s := value.TemporalData(item).(type) {
		case *plainTimeSlots:
			getOverflowOption(cx, getOptionsObject(cx, options))
			return s.t
		case *plainDateTimeSlots:
			getOverflowOption(cx, getOptionsObject(cx, options))
			return s.dt.Time
		case *zonedDateTimeSlots:
			dt := s.localDateTime()
			getOverflowOption(cx, getOptionsObject(cx, options))
			return dt.Time
		}
		tr := toTemporalTimeRecord(cx, item.Object(), false)
		overflow := getOverflowOption(cx, getOptionsObject(cx, options))
		v := tr.values
		res, err := temporal.RegulateTime(v[0], v[1], v[2], v[3], v[4], v[5], overflow)
		check(cx, err)
		return res
	}
	str := requireString(cx, item, "time")
	p, err := temporal.ParseISODateTime(cx, str, temporal.GoalTime)
	check(cx, err)
	getOverflowOption(cx, getOptionsObject(cx, options))
	return p.Time
}

// toTimeRecordOrMidnight implements ToTimeRecordOrMidnight.
func toTimeRecordOrMidnight(cx *engine.ExecutionContext, item value.Value) temporal.Time {
	if item.IsUndefined() {
		return temporal.MidnightTime
	}
	return toTemporalTime(cx, item, value.Undefined)
}

type temporalCalendarKind uint8

const (
	calendarKindPlainDate temporalCalendarKind = iota
	calendarKindPlainDateTime
	calendarKindPlainYearMonth
	calendarKindPlainMonthDay
	calendarKindZonedDateTime
)

type calendarFieldSpec struct {
	name string
	kind temporalCalendarKind
}

type temporalTimeKind uint8

const (
	timeKindPlainTime temporalTimeKind = iota
	timeKindPlainDateTime
	timeKindZonedDateTime
)

type temporalTimeFieldSpec struct {
	name string
	kind temporalTimeKind
}

var (
	nativeCalendarField     = engine.RegisterNative(calendarField)
	nativeTemporalTimeField = engine.RegisterNative(temporalTimeField)

	fullCalendarFields = [...]wtf8.String{
		"calendarId", "era", "eraYear", "year", "month", "monthCode", "day",
		"dayOfWeek", "dayOfYear", "weekOfYear", "yearOfWeek",
		"daysInWeek", "daysInMonth", "daysInYear", "monthsInYear", "inLeapYear",
	}
	yearMonthCalendarFields = [...]wtf8.String{
		"calendarId", "era", "eraYear", "year", "month", "monthCode",
		"daysInMonth", "daysInYear", "monthsInYear", "inLeapYear",
	}
	monthDayCalendarFields = [...]wtf8.String{
		"calendarId", "monthCode", "day",
	}
	temporalTimeFields = [...]wtf8.String{
		"hour", "minute", "second", "millisecond", "microsecond", "nanosecond",
	}
)

func initCalendarField(cx *engine.ExecutionContext, proto *value.Object, name wtf8.String, kind temporalCalendarKind) {
	getterWithState(cx, proto, cx.InternUnpolled(name), name, nativeCalendarField, calendarFieldSpec{
		name: string(name),
		kind: kind,
	})
}

func initFullCalendarFields(cx *engine.ExecutionContext, proto *value.Object, kind temporalCalendarKind) {
	for _, name := range fullCalendarFields {
		initCalendarField(cx, proto, name, kind)
	}
}

func initYearMonthCalendarFields(cx *engine.ExecutionContext, proto *value.Object, kind temporalCalendarKind) {
	for _, name := range yearMonthCalendarFields {
		initCalendarField(cx, proto, name, kind)
	}
}

func initMonthDayCalendarFields(cx *engine.ExecutionContext, proto *value.Object, kind temporalCalendarKind) {
	for _, name := range monthDayCalendarFields {
		initCalendarField(cx, proto, name, kind)
	}
}

func initTemporalTimeFields(cx *engine.ExecutionContext, proto *value.Object, kind temporalTimeKind) {
	for _, name := range temporalTimeFields {
		getterWithState(cx, proto, cx.InternUnpolled(name), name, nativeTemporalTimeField, temporalTimeFieldSpec{
			name: string(name),
			kind: kind,
		})
	}
}

func temporalTimeField(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	spec := cx.ActiveNativeState().(temporalTimeFieldSpec)
	var t temporal.Time
	switch spec.kind {
	case timeKindPlainTime:
		t = thisPlainTime(cx, this, spec.name).t
	case timeKindPlainDateTime:
		t = thisPlainDateTime(cx, this, spec.name).dt.Time
	case timeKindZonedDateTime:
		t = thisZonedDateTime(cx, this, spec.name).localDateTime().Time
	}
	return value.Number(float64(timeField(t, spec.name)))
}

// calendarField implements the calendar field getters of Temporal prototypes. Its state is a
// calendarFieldSpec.
func calendarField(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	spec := cx.ActiveNativeState().(calendarFieldSpec)
	name := spec.name
	var d temporal.ISODate
	var cal string
	switch spec.kind {
	case calendarKindPlainDate:
		s := thisPlainDate(cx, this, name)
		d, cal = s.date, s.cal
	case calendarKindPlainDateTime:
		s := thisPlainDateTime(cx, this, name)
		d, cal = s.dt.Date, s.cal
	case calendarKindPlainYearMonth:
		s := thisPlainYearMonth(cx, this, name)
		d, cal = s.date, s.cal
	case calendarKindPlainMonthDay:
		s := thisPlainMonthDay(cx, this, name)
		d, cal = s.date, s.cal
	case calendarKindZonedDateTime:
		s := thisZonedDateTime(cx, this, name)
		d, cal = s.localDateTime().Date, s.cal
	}
	if name == "calendarId" {
		return cx.NewString(wtf8.String(cal))
	}
	c := temporal.CalendarISOToDate(cal, d)
	switch name {
	case "era":
		if c.Era == "" {
			return value.Undefined
		}
		return cx.NewString(wtf8.String(c.Era))
	case "eraYear":
		if c.Era == "" {
			return value.Undefined
		}
		return value.Number(float64(c.EraYear))
	case "year":
		return value.Number(float64(c.Year))
	case "month":
		return value.Number(float64(c.Month))
	case "monthCode":
		return cx.NewString(wtf8.String(c.MonthCode))
	case "day":
		return value.Number(float64(c.Day))
	case "dayOfWeek":
		return value.Number(float64(c.DayOfWeek))
	case "dayOfYear":
		return value.Number(float64(c.DayOfYear))
	case "weekOfYear":
		if c.WeekOfYear == 0 {
			return value.Undefined
		}
		return value.Number(float64(c.WeekOfYear))
	case "yearOfWeek":
		if c.WeekOfYear == 0 {
			return value.Undefined
		}
		return value.Number(float64(c.YearOfWeek))
	case "daysInWeek":
		return value.Number(float64(c.DaysInWeek))
	case "daysInMonth":
		return value.Number(float64(c.DaysInMonth))
	case "daysInYear":
		return value.Number(float64(c.DaysInYear))
	case "monthsInYear":
		return value.Number(float64(c.MonthsInYear))
	case "inLeapYear":
		return value.Bool(c.InLeapYear)
	}
	return value.Undefined
}

// timeGetterNames are the names of the time getters.
var timeGetterNames = []string{"hour", "minute", "second", "millisecond", "microsecond", "nanosecond"}

// timeField returns the field name of t.
func timeField(t temporal.Time, name string) int {
	switch name {
	case "hour":
		return t.Hour
	case "minute":
		return t.Minute
	case "second":
		return t.Second
	case "millisecond":
		return t.Millisecond
	case "microsecond":
		return t.Microsecond
	}
	return t.Nanosecond
}

// calendarEquals implements CalendarEquals.
func calendarEquals(a, b string) bool {
	return a == b
}

// checkSameCalendar throws a RangeError when the calendars of a difference are not equal.
func checkSameCalendar(cx *engine.ExecutionContext, a, b string) {
	if !calendarEquals(a, b) {
		cx.ThrowRangeError("the calendars " + a + " and " + b + " differ")
	}
}

// toZonedDateTimeArgs reads the argument of PlainDate.prototype.toZonedDateTime.
func toZonedDateTimeArgs(cx *engine.ExecutionContext, item value.Value) (temporal.TimeZone, value.Value) {
	if item.IsObject() {
		o := item.Object()
		tzLike := get(cx, o, "timeZone")
		if tzLike.IsUndefined() {
			return toTimeZone(cx, item), value.Undefined
		}
		tz := toTimeZone(cx, tzLike)
		return tz, get(cx, o, "plainTime")
	}
	return toTimeZone(cx, item), value.Undefined
}

func initTemporalPlainDate(cx *engine.ExecutionContext, ns *value.Object) {
	ctor, proto := temporalConstructor(cx, ns, "PlainDate", 3, value.IntrinsicTemporalPlainDatePrototype, nativePlainDateConstructor)
	method(cx, ctor, "from", 1, nativePlainDateFrom)
	method(cx, ctor, "compare", 2, nativePlainDateCompare)

	initFullCalendarFields(cx, proto, calendarKindPlainDate)
	method(cx, proto, "toPlainYearMonth", 0, nativePlainDateToPlainYearMonth)
	method(cx, proto, "toPlainMonthDay", 0, nativePlainDateToPlainMonthDay)
	method(cx, proto, "toPlainDateTime", 0, nativePlainDateToPlainDateTime)
	method(cx, proto, "toZonedDateTime", 1, nativePlainDateToZonedDateTime)
	method(cx, proto, "with", 1, nativePlainDateWith)
	method(cx, proto, "withCalendar", 1, nativePlainDateWithCalendar)
	method(cx, proto, "add", 1, nativePlainDateAdd)
	method(cx, proto, "subtract", 1, nativePlainDateSubtract)
	method(cx, proto, "until", 1, nativePlainDateUntil)
	method(cx, proto, "since", 1, nativePlainDateSince)
	method(cx, proto, "equals", 1, nativePlainDateEquals)
	method(cx, proto, "toString", 0, nativePlainDateToString)
	method(cx, proto, "toJSON", 0, nativePlainDateToJSON)
	method(cx, proto, "toLocaleString", 0, nativePlainDateToLocaleString)
	temporalValueOfMethod(cx, proto, "PlainDate")
}

// The native functions of Temporal.PlainDate.
var (
	nativePlainDateConstructor      = engine.RegisterNative(plainDateConstructor)
	nativePlainDateFrom             = engine.RegisterNative(plainDateFrom)
	nativePlainDateCompare          = engine.RegisterNative(plainDateCompare)
	nativePlainDateToPlainYearMonth = engine.RegisterNative(plainDateToPlainYearMonth)
	nativePlainDateToPlainMonthDay  = engine.RegisterNative(plainDateToPlainMonthDay)
	nativePlainDateToPlainDateTime  = engine.RegisterNative(plainDateToPlainDateTime)
	nativePlainDateToZonedDateTime  = engine.RegisterNative(plainDateToZonedDateTime)
	nativePlainDateWith             = engine.RegisterNative(plainDateWith)
	nativePlainDateWithCalendar     = engine.RegisterNative(plainDateWithCalendar)
	nativePlainDateAdd              = engine.RegisterNative(plainDateAddNative("add"))
	nativePlainDateSubtract         = engine.RegisterNative(plainDateAddNative("subtract"))
	nativePlainDateUntil            = engine.RegisterNative(plainDateUntilNative("until"))
	nativePlainDateSince            = engine.RegisterNative(plainDateUntilNative("since"))
	nativePlainDateEquals           = engine.RegisterNative(plainDateEquals)
	nativePlainDateToString         = engine.RegisterNative(plainDateToString)
	nativePlainDateToJSON           = engine.RegisterNative(plainDateToJSONNative("toJSON"))
	nativePlainDateToLocaleString   = engine.RegisterNative(plainDateToJSONNative("toLocaleString"))
)

// plainDateAddNative returns the method name of Temporal.PlainDate.prototype, which is add or
// subtract.
//
//go:noinline
func plainDateAddNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainDate(cx, this, name)
		d := toTemporalDuration(cx, arg(args, 0))
		if name == "subtract" {
			d = d.Negated()
		}
		dd, err := temporal.ToDateDurationRecordWithoutTime(&d)
		check(cx, err)
		overflow := getOverflowOption(cx, getOptionsObject(cx, arg(args, 1)))
		v, err := temporal.CalendarDateAdd(s.cal, s.date, dd, overflow)
		check(cx, err)
		return createPlainDate(cx, v, s.cal, nil)
	}
}

// plainDateUntilNative returns the method name of Temporal.PlainDate.prototype, which is until or
// since.
//
//go:noinline
func plainDateUntilNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainDate(cx, this, name)
		other := toTemporalDate(cx, arg(args, 0), value.Undefined)
		checkSameCalendar(cx, s.cal, other.cal)
		opts := getOptionsObject(cx, arg(args, 1))
		settings := getDifferenceSettings(cx, name == "since", opts, unitGroupDate, nil, temporal.UnitDay, temporal.UnitDay)
		if temporal.CompareISODate(s.date, other.date) == 0 {
			return newDuration(cx, temporal.Duration{}, nil)
		}
		dd := temporal.CalendarDateUntil(s.cal, s.date, other.date, settings.largestUnit)
		id := temporal.InternalDuration{
			Date: dd,
		}
		if settings.smallestUnit != temporal.UnitDay || settings.increment != 1 {
			from := temporal.ISODateTime{
				Date: s.date,
			}
			to := temporal.ISODateTime{
				Date: other.date,
			}
			var err error
			id, err = temporal.RoundRelativeDuration(id, from.UTCEpochNanoseconds(), to.UTCEpochNanoseconds(), from, s.cal, nil,
				settings.largestUnit, settings.increment, settings.smallestUnit, settings.mode)
			check(cx, err)
		}
		d, err := temporal.TemporalDurationFromInternal(id, temporal.UnitDay)
		check(cx, err)
		if name == "since" {
			d = d.Negated()
		}
		return newDuration(cx, d, nil)
	}
}

// plainDateToJSONNative returns the method name of Temporal.PlainDate.prototype, which is toJSON or
// toLocaleString.
//
//go:noinline
func plainDateToJSONNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainDate(cx, this, name)
		return cx.NewString(wtf8.String(temporal.TemporalDateToString(s.date, s.cal, temporal.ShowCalendarAuto)))
	}
}

func plainDateConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := newTarget(cx, "Temporal.PlainDate")
	y := toIntegerWithTruncation(cx, arg(args, 0), "year")
	m := toIntegerWithTruncation(cx, arg(args, 1), "month")
	d := toIntegerWithTruncation(cx, arg(args, 2), "day")
	cal := temporal.ISO8601
	if c := arg(args, 3); !c.IsUndefined() {
		{
			var err error
			cal, err = temporal.CanonicalizeCalendar(requireString(cx, c, "calendar"))
			check(cx, err)
		}
	}
	date, err := temporal.CreateISODateRecord(y, m, d)
	check(cx, err)
	return createPlainDate(cx, date, cal, nt)
}

func plainDateFrom(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := toTemporalDate(cx, arg(args, 0), arg(args, 1))
	return createPlainDate(cx, s.date, s.cal, nil)
}

func plainDateCompare(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	one := toTemporalDate(cx, arg(args, 0), value.Undefined)
	two := toTemporalDate(cx, arg(args, 1), value.Undefined)
	return compareResult(temporal.CompareISODate(one.date, two.date))
}

func plainDateToPlainYearMonth(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDate(cx, this, "toPlainYearMonth")
	f := temporal.ISODateToFields(s.cal, s.date, temporal.FieldsDate)
	v, err := temporal.CalendarYearMonthFromFields(s.cal, f, temporal.OverflowConstrain)
	check(cx, err)
	return createPlainYearMonth(cx, v, s.cal, nil)
}

func plainDateToPlainMonthDay(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDate(cx, this, "toPlainMonthDay")
	f := temporal.ISODateToFields(s.cal, s.date, temporal.FieldsDate)
	v, err := temporal.CalendarMonthDayFromFields(s.cal, f, temporal.OverflowConstrain)
	check(cx, err)
	return createPlainMonthDay(cx, v, s.cal, nil)
}

func plainDateToPlainDateTime(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDate(cx, this, "toPlainDateTime")
	t := toTimeRecordOrMidnight(cx, arg(args, 0))
	return createPlainDateTime(cx, temporal.ISODateTime{
		Date: s.date,
		Time: t,
	}, s.cal, nil)
}

func plainDateToZonedDateTime(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDate(cx, this, "toZonedDateTime")
	tz, plainTime := toZonedDateTimeArgs(cx, arg(args, 0))
	var epochNs temporal.Int128
	if plainTime.IsUndefined() {
		{
			var err error
			epochNs, err = tz.StartOfDay(s.date)
			check(cx, err)
		}
	} else {
		t := toTemporalTime(cx, plainTime, value.Undefined)
		var err error
		epochNs, err = tz.EpochNanosecondsFor(temporal.ISODateTime{
			Date: s.date,
			Time: t,
		}, temporal.DisambiguationCompatible)
		check(cx, err)
	}
	return newZonedDateTime(cx, epochNs, tz, s.cal, nil)
}

func plainDateWith(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDate(cx, this, "with")
	bag := rejectTemporalLikeObject(cx, arg(args, 0))
	f := temporal.ISODateToFields(s.cal, s.date, temporal.FieldsDate)
	partial := prepareCalendarFields(cx, s.cal, bag, dateFieldNames, fieldsPartial)
	f = temporal.CalendarMergeFields(s.cal, f, partial)
	overflow := getOverflowOption(cx, getOptionsObject(cx, arg(args, 1)))
	v, err := temporal.CalendarDateFromFields(s.cal, f, overflow)
	check(cx, err)
	return createPlainDate(cx, v, s.cal, nil)
}

func plainDateWithCalendar(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDate(cx, this, "withCalendar")
	cal := toCalendar(cx, arg(args, 0))
	return createPlainDate(cx, s.date, cal, nil)
}

func plainDateEquals(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDate(cx, this, "equals")
	other := toTemporalDate(cx, arg(args, 0), value.Undefined)
	return value.Bool(temporal.CompareISODate(s.date, other.date) == 0 && calendarEquals(s.cal, other.cal))
}

func plainDateToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDate(cx, this, "toString")
	show := getShowCalendarOption(cx, getOptionsObject(cx, arg(args, 0)))
	return cx.NewString(wtf8.String(temporal.TemporalDateToString(s.date, s.cal, show)))
}

// maximumTimeIncrements are the maximum rounding increments of the time units within a day.
var maximumTimeIncrements = map[temporal.Unit]int64{
	temporal.UnitDay:         1,
	temporal.UnitHour:        24,
	temporal.UnitMinute:      60,
	temporal.UnitSecond:      60,
	temporal.UnitMillisecond: 1000,
	temporal.UnitMicrosecond: 1000,
	temporal.UnitNanosecond:  1000,
}

// toStringRounding reads the options of the toString methods of PlainTime, PlainDateTime and
// ZonedDateTime that are common to them, after the options that come before them.
func toStringRounding(cx *engine.ExecutionContext, opts *value.Object) (temporal.Precision, temporal.RoundingMode, temporal.Unit) {
	digits := getFractionalSecondDigitsOption(cx, opts)
	mode := getRoundingModeOption(cx, opts, temporal.RoundTrunc)
	unit := getUnitOption(cx, opts, "smallestUnit", false)
	return digits, mode, unit
}

// checkToStringUnit validates the smallestUnit of a toString method.
func checkToStringUnit(cx *engine.ExecutionContext, unit temporal.Unit) {
	validateUnit(cx, unit, unitGroupTime)
	if unit == temporal.UnitHour {
		cx.ThrowRangeError("smallestUnit must not be hour")
	}
}

// roundOptions reads the options of the round methods of PlainTime, PlainDateTime and
// ZonedDateTime. withDay allows the day unit.
func roundOptions(cx *engine.ExecutionContext, roundTo value.Value, withDay bool) (int64, temporal.RoundingMode, temporal.Unit) {
	opts := roundToOptions(cx, roundTo, "smallestUnit")
	increment := getRoundingIncrementOption(cx, opts)
	mode := getRoundingModeOption(cx, opts, temporal.RoundHalfExpand)
	unit := getUnitOption(cx, opts, "smallestUnit", true)
	if withDay {
		validateUnit(cx, unit, unitGroupTime, temporal.UnitDay)
	} else {
		validateUnit(cx, unit, unitGroupTime)
	}
	maximum := maximumTimeIncrements[unit]
	check(cx, temporal.ValidateTemporalRoundingIncrement(increment, maximum, maximum == 1))
	return increment, mode, unit
}

func initTemporalPlainTime(cx *engine.ExecutionContext, ns *value.Object) {
	ctor, proto := temporalConstructor(cx, ns, "PlainTime", 0, value.IntrinsicTemporalPlainTimePrototype, nativePlainTimeConstructor)
	method(cx, ctor, "from", 1, nativePlainTimeFrom)
	method(cx, ctor, "compare", 2, nativePlainTimeCompare)
	initTemporalTimeFields(cx, proto, timeKindPlainTime)
	method(cx, proto, "with", 1, nativePlainTimeWith)
	method(cx, proto, "add", 1, nativePlainTimeAdd)
	method(cx, proto, "subtract", 1, nativePlainTimeSubtract)
	method(cx, proto, "until", 1, nativePlainTimeUntil)
	method(cx, proto, "since", 1, nativePlainTimeSince)
	method(cx, proto, "round", 1, nativePlainTimeRound)
	method(cx, proto, "equals", 1, nativePlainTimeEquals)
	method(cx, proto, "toString", 0, nativePlainTimeToString)
	method(cx, proto, "toJSON", 0, nativePlainTimeToJSON)
	method(cx, proto, "toLocaleString", 0, nativePlainTimeToLocaleString)
	temporalValueOfMethod(cx, proto, "PlainTime")
}

// The native functions of Temporal.PlainTime.
var (
	nativePlainTimeConstructor    = engine.RegisterNative(plainTimeConstructor)
	nativePlainTimeFrom           = engine.RegisterNative(plainTimeFrom)
	nativePlainTimeCompare        = engine.RegisterNative(plainTimeCompare)
	nativePlainTimeWith           = engine.RegisterNative(plainTimeWith)
	nativePlainTimeAdd            = engine.RegisterNative(plainTimeAddNative("add"))
	nativePlainTimeSubtract       = engine.RegisterNative(plainTimeAddNative("subtract"))
	nativePlainTimeUntil          = engine.RegisterNative(plainTimeUntilNative("until"))
	nativePlainTimeSince          = engine.RegisterNative(plainTimeUntilNative("since"))
	nativePlainTimeRound          = engine.RegisterNative(plainTimeRound)
	nativePlainTimeEquals         = engine.RegisterNative(plainTimeEquals)
	nativePlainTimeToString       = engine.RegisterNative(plainTimeToString)
	nativePlainTimeToJSON         = engine.RegisterNative(plainTimeToJSONNative("toJSON"))
	nativePlainTimeToLocaleString = engine.RegisterNative(plainTimeToJSONNative("toLocaleString"))
)

// plainTimeAddNative returns the method name of Temporal.PlainTime.prototype, which is add or
// subtract.
//
//go:noinline
func plainTimeAddNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainTime(cx, this, name)
		d := toTemporalDuration(cx, arg(args, 0))
		if name == "subtract" {
			d = d.Negated()
		}
		id := temporal.ToInternalDurationRecordWith24HourDays(&d)
		t, _ := temporal.AddTime(s.t, id.Time)
		return newPlainTime(cx, t, nil)
	}
}

// plainTimeUntilNative returns the method name of Temporal.PlainTime.prototype, which is until or
// since.
//
//go:noinline
func plainTimeUntilNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainTime(cx, this, name)
		other := toTemporalTime(cx, arg(args, 0), value.Undefined)
		opts := getOptionsObject(cx, arg(args, 1))
		settings := getDifferenceSettings(cx, name == "since", opts, unitGroupTime, nil, temporal.UnitNanosecond, temporal.UnitHour)
		t, err := temporal.RoundTimeDuration(temporal.DifferenceTime(s.t, other), settings.increment, settings.smallestUnit, settings.mode)
		check(cx, err)
		d, err := temporal.TemporalDurationFromInternal(temporal.CombineDateAndTimeDuration(temporal.DateDuration{}, t), settings.largestUnit)
		check(cx, err)
		if name == "since" {
			d = d.Negated()
		}
		return newDuration(cx, d, nil)
	}
}

// plainTimeToJSONNative returns the method name of Temporal.PlainTime.prototype, which is toJSON or
// toLocaleString.
//
//go:noinline
func plainTimeToJSONNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		return cx.NewString(wtf8.String(temporal.TimeRecordToString(thisPlainTime(cx, this, name).t, temporal.PrecisionAuto)))
	}
}

func plainTimeConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := newTarget(cx, "Temporal.PlainTime")
	var v [6]float64
	for i := range v {
		if a := arg(args, i); !a.IsUndefined() {
			v[i] = toIntegerWithTruncation(cx, a, timeGetterNames[i])
		}
	}
	t, err := temporal.CreateTimeRecord(v[0], v[1], v[2], v[3], v[4], v[5])
	check(cx, err)
	return newPlainTime(cx, t, nt)
}

func plainTimeFrom(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return newPlainTime(cx, toTemporalTime(cx, arg(args, 0), arg(args, 1)), nil)
}

func plainTimeCompare(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	one := toTemporalTime(cx, arg(args, 0), value.Undefined)
	two := toTemporalTime(cx, arg(args, 1), value.Undefined)
	return compareResult(temporal.CompareTimeRecord(one, two))
}

func plainTimeWith(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainTime(cx, this, "with")
	bag := rejectTemporalLikeObject(cx, arg(args, 0))
	partial := toTemporalTimeRecord(cx, bag, true)
	t := s.t
	v := [6]float64{float64(t.Hour), float64(t.Minute), float64(t.Second), float64(t.Millisecond), float64(t.Microsecond), float64(t.Nanosecond)}
	for i := range v {
		if partial.has[i] {
			v[i] = partial.values[i]
		}
	}
	overflow := getOverflowOption(cx, getOptionsObject(cx, arg(args, 1)))
	res, err := temporal.RegulateTime(v[0], v[1], v[2], v[3], v[4], v[5], overflow)
	check(cx, err)
	return newPlainTime(cx, res, nil)
}

func plainTimeRound(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainTime(cx, this, "round")
	increment, mode, unit := roundOptions(cx, arg(args, 0), false)
	t, _ := temporal.RoundTime(s.t, increment, unit, mode)
	return newPlainTime(cx, t, nil)
}

func plainTimeEquals(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainTime(cx, this, "equals")
	return value.Bool(temporal.CompareTimeRecord(s.t, toTemporalTime(cx, arg(args, 0), value.Undefined)) == 0)
}

func plainTimeToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainTime(cx, this, "toString")
	digits, mode, unit := toStringRounding(cx, getOptionsObject(cx, arg(args, 0)))
	checkToStringUnit(cx, unit)
	p := temporal.ToSecondsStringPrecisionRecord(unit, digits)
	t, _ := temporal.RoundTime(s.t, p.Increment, p.Unit, mode)
	return cx.NewString(wtf8.String(temporal.TimeRecordToString(t, p.Precision)))
}

func initTemporalPlainDateTime(cx *engine.ExecutionContext, ns *value.Object) {
	ctor, proto := temporalConstructor(cx, ns, "PlainDateTime", 3, value.IntrinsicTemporalPlainDateTimePrototype, nativePlainDateTimeConstructor)
	method(cx, ctor, "from", 1, nativePlainDateTimeFrom)
	method(cx, ctor, "compare", 2, nativePlainDateTimeCompare)

	initFullCalendarFields(cx, proto, calendarKindPlainDateTime)
	initTemporalTimeFields(cx, proto, timeKindPlainDateTime)
	method(cx, proto, "with", 1, nativePlainDateTimeWith)
	method(cx, proto, "withPlainTime", 0, nativePlainDateTimeWithPlainTime)
	method(cx, proto, "withCalendar", 1, nativePlainDateTimeWithCalendar)
	method(cx, proto, "add", 1, nativePlainDateTimeAdd)
	method(cx, proto, "subtract", 1, nativePlainDateTimeSubtract)
	method(cx, proto, "until", 1, nativePlainDateTimeUntil)
	method(cx, proto, "since", 1, nativePlainDateTimeSince)
	method(cx, proto, "round", 1, nativePlainDateTimeRound)
	method(cx, proto, "equals", 1, nativePlainDateTimeEquals)
	method(cx, proto, "toString", 0, nativePlainDateTimeToString)
	method(cx, proto, "toJSON", 0, nativePlainDateTimeToJSON)
	method(cx, proto, "toLocaleString", 0, nativePlainDateTimeToLocaleString)
	temporalValueOfMethod(cx, proto, "PlainDateTime")
	method(cx, proto, "toZonedDateTime", 1, nativePlainDateTimeToZonedDateTime)
	method(cx, proto, "toPlainDate", 0, nativePlainDateTimeToPlainDate)
	method(cx, proto, "toPlainTime", 0, nativePlainDateTimeToPlainTime)
}

// The native functions of Temporal.PlainDateTime.
var (
	nativePlainDateTimeConstructor     = engine.RegisterNative(plainDateTimeConstructor)
	nativePlainDateTimeFrom            = engine.RegisterNative(plainDateTimeFrom)
	nativePlainDateTimeCompare         = engine.RegisterNative(plainDateTimeCompare)
	nativePlainDateTimeWith            = engine.RegisterNative(plainDateTimeWith)
	nativePlainDateTimeWithPlainTime   = engine.RegisterNative(plainDateTimeWithPlainTime)
	nativePlainDateTimeWithCalendar    = engine.RegisterNative(plainDateTimeWithCalendar)
	nativePlainDateTimeAdd             = engine.RegisterNative(plainDateTimeAddNative("add"))
	nativePlainDateTimeSubtract        = engine.RegisterNative(plainDateTimeAddNative("subtract"))
	nativePlainDateTimeUntil           = engine.RegisterNative(plainDateTimeUntilNative("until"))
	nativePlainDateTimeSince           = engine.RegisterNative(plainDateTimeUntilNative("since"))
	nativePlainDateTimeRound           = engine.RegisterNative(plainDateTimeRound)
	nativePlainDateTimeEquals          = engine.RegisterNative(plainDateTimeEquals)
	nativePlainDateTimeToString        = engine.RegisterNative(plainDateTimeToString)
	nativePlainDateTimeToJSON          = engine.RegisterNative(plainDateTimeToJSONNative("toJSON"))
	nativePlainDateTimeToLocaleString  = engine.RegisterNative(plainDateTimeToJSONNative("toLocaleString"))
	nativePlainDateTimeToZonedDateTime = engine.RegisterNative(plainDateTimeToZonedDateTime)
	nativePlainDateTimeToPlainDate     = engine.RegisterNative(plainDateTimeToPlainDate)
	nativePlainDateTimeToPlainTime     = engine.RegisterNative(plainDateTimeToPlainTime)
)

// plainDateTimeAddNative returns the method name of Temporal.PlainDateTime.prototype, which is add
// or subtract.
//
//go:noinline
func plainDateTimeAddNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainDateTime(cx, this, name)
		d := toTemporalDuration(cx, arg(args, 0))
		if name == "subtract" {
			d = d.Negated()
		}
		overflow := getOverflowOption(cx, getOptionsObject(cx, arg(args, 1)))
		id := temporal.ToInternalDurationRecordWith24HourDays(&d)
		t, days := temporal.AddTime(s.dt.Time, id.Time)
		dd, err := temporal.AdjustDateDurationRecord(id.Date, days, -1<<63, -1<<63)
		check(cx, err)
		date, err := temporal.CalendarDateAdd(s.cal, s.dt.Date, dd, overflow)
		check(cx, err)
		return createPlainDateTime(cx, temporal.ISODateTime{
			Date: date,
			Time: t,
		}, s.cal, nil)
	}
}

// plainDateTimeUntilNative returns the method name of Temporal.PlainDateTime.prototype, which is
// until or since.
//
//go:noinline
func plainDateTimeUntilNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainDateTime(cx, this, name)
		other := toTemporalDateTime(cx, arg(args, 0), value.Undefined)
		checkSameCalendar(cx, s.cal, other.cal)
		opts := getOptionsObject(cx, arg(args, 1))
		settings := getDifferenceSettings(cx, name == "since", opts, unitGroupDateTime, nil, temporal.UnitNanosecond, temporal.UnitDay)
		if temporal.CompareISODateTime(s.dt, other.dt) == 0 {
			return newDuration(cx, temporal.Duration{}, nil)
		}
		id, err := temporal.DifferencePlainDateTimeWithRounding(s.dt, other.dt, s.cal, settings.largestUnit, settings.increment, settings.smallestUnit, settings.mode)
		check(cx, err)
		d, err := temporal.TemporalDurationFromInternal(id, settings.largestUnit)
		check(cx, err)
		if name == "since" {
			d = d.Negated()
		}
		return newDuration(cx, d, nil)
	}
}

// plainDateTimeToJSONNative returns the method name of Temporal.PlainDateTime.prototype, which is
// toJSON or toLocaleString.
//
//go:noinline
func plainDateTimeToJSONNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainDateTime(cx, this, name)
		return cx.NewString(wtf8.String(temporal.ISODateTimeToString(s.dt, s.cal, temporal.PrecisionAuto, temporal.ShowCalendarAuto)))
	}
}

func plainDateTimeConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := newTarget(cx, "Temporal.PlainDateTime")
	y := toIntegerWithTruncation(cx, arg(args, 0), "year")
	m := toIntegerWithTruncation(cx, arg(args, 1), "month")
	d := toIntegerWithTruncation(cx, arg(args, 2), "day")
	var v [6]float64
	for i := range v {
		if a := arg(args, 3+i); !a.IsUndefined() {
			v[i] = toIntegerWithTruncation(cx, a, timeGetterNames[i])
		}
	}
	cal := temporal.ISO8601
	if c := arg(args, 9); !c.IsUndefined() {
		{
			var err error
			cal, err = temporal.CanonicalizeCalendar(requireString(cx, c, "calendar"))
			check(cx, err)
		}
	}
	date, err := temporal.CreateISODateRecord(y, m, d)
	check(cx, err)
	t, err := temporal.CreateTimeRecord(v[0], v[1], v[2], v[3], v[4], v[5])
	check(cx, err)
	return createPlainDateTime(cx, temporal.ISODateTime{
		Date: date,
		Time: t,
	}, cal, nt)
}

func plainDateTimeFrom(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := toTemporalDateTime(cx, arg(args, 0), arg(args, 1))
	return createPlainDateTime(cx, s.dt, s.cal, nil)
}

func plainDateTimeCompare(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	one := toTemporalDateTime(cx, arg(args, 0), value.Undefined)
	two := toTemporalDateTime(cx, arg(args, 1), value.Undefined)
	return compareResult(temporal.CompareISODateTime(one.dt, two.dt))
}

func plainDateTimeWith(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDateTime(cx, this, "with")
	bag := rejectTemporalLikeObject(cx, arg(args, 0))
	f := temporal.ISODateToFields(s.cal, s.dt.Date, temporal.FieldsDate)
	f.SetTime(s.dt.Time)
	partial := prepareCalendarFields(cx, s.cal, bag, dateTimeFieldNames, fieldsPartial)
	f = temporal.CalendarMergeFields(s.cal, f, partial)
	overflow := getOverflowOption(cx, getOptionsObject(cx, arg(args, 1)))
	return createPlainDateTime(cx, interpretDateTimeFields(cx, s.cal, f, overflow), s.cal, nil)
}

func plainDateTimeWithPlainTime(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDateTime(cx, this, "withPlainTime")
	t := toTimeRecordOrMidnight(cx, arg(args, 0))
	return createPlainDateTime(cx, temporal.ISODateTime{
		Date: s.dt.Date,
		Time: t,
	}, s.cal, nil)
}

func plainDateTimeWithCalendar(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDateTime(cx, this, "withCalendar")
	cal := toCalendar(cx, arg(args, 0))
	return createPlainDateTime(cx, s.dt, cal, nil)
}

func plainDateTimeRound(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDateTime(cx, this, "round")
	increment, mode, unit := roundOptions(cx, arg(args, 0), true)
	if unit == temporal.UnitNanosecond && increment == 1 {
		return createPlainDateTime(cx, s.dt, s.cal, nil)
	}
	return createPlainDateTime(cx, temporal.RoundISODateTime(s.dt, increment, unit, mode), s.cal, nil)
}

func plainDateTimeEquals(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDateTime(cx, this, "equals")
	other := toTemporalDateTime(cx, arg(args, 0), value.Undefined)
	return value.Bool(temporal.CompareISODateTime(s.dt, other.dt) == 0 && calendarEquals(s.cal, other.cal))
}

func plainDateTimeToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDateTime(cx, this, "toString")
	opts := getOptionsObject(cx, arg(args, 0))
	show := getShowCalendarOption(cx, opts)
	digits, mode, unit := toStringRounding(cx, opts)
	checkToStringUnit(cx, unit)
	p := temporal.ToSecondsStringPrecisionRecord(unit, digits)
	dt := temporal.RoundISODateTime(s.dt, p.Increment, p.Unit, mode)
	if !temporal.ISODateTimeWithinLimits(dt) {
		cx.ThrowRangeError("date-time is out of range")
	}
	return cx.NewString(wtf8.String(temporal.ISODateTimeToString(dt, s.cal, p.Precision, show)))
}

func plainDateTimeToZonedDateTime(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDateTime(cx, this, "toZonedDateTime")
	tz := toTimeZone(cx, arg(args, 0))
	d := getDisambiguationOption(cx, getOptionsObject(cx, arg(args, 1)))
	epochNs, err := tz.EpochNanosecondsFor(s.dt, d)
	check(cx, err)
	return newZonedDateTime(cx, epochNs, tz, s.cal, nil)
}

func plainDateTimeToPlainDate(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDateTime(cx, this, "toPlainDate")
	return createPlainDate(cx, s.dt.Date, s.cal, nil)
}

func plainDateTimeToPlainTime(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainDateTime(cx, this, "toPlainTime")
	return newPlainTime(cx, s.dt.Time, nil)
}
