// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/temporal"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// createPlainYearMonth implements CreateTemporalYearMonth.
func createPlainYearMonth(cx *engine.ExecutionContext, d temporal.ISODate, cal string, nt *value.Object) value.Value {
	slots := makePlainYearMonthSlots(cx, d, cal)
	proto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicTemporalPlainYearMonthPrototype)
	return value.ObjectValue(cx.NewTemporalObject(proto, &slots))
}

// createPlainMonthDay implements CreateTemporalMonthDay.
func createPlainMonthDay(cx *engine.ExecutionContext, d temporal.ISODate, cal string, nt *value.Object) value.Value {
	slots := makePlainMonthDaySlots(cx, d, cal)
	proto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicTemporalPlainMonthDayPrototype)
	return value.ObjectValue(cx.NewTemporalObject(proto, &slots))
}

func thisPlainYearMonth(cx *engine.ExecutionContext, this value.Value, name string) *plainYearMonthSlots {
	s, ok := value.TemporalData(this).(*plainYearMonthSlots)
	if !ok {
		incompatible(cx, "Temporal.PlainYearMonth.prototype."+name, this)
	}
	return s
}

func thisPlainMonthDay(cx *engine.ExecutionContext, this value.Value, name string) *plainMonthDaySlots {
	s, ok := value.TemporalData(this).(*plainMonthDaySlots)
	if !ok {
		incompatible(cx, "Temporal.PlainMonthDay.prototype."+name, this)
	}
	return s
}

// toTemporalYearMonth implements ToTemporalYearMonth.
func toTemporalYearMonth(cx *engine.ExecutionContext, item, options value.Value) plainYearMonthSlots {
	if item.IsObject() {
		if s, ok := value.TemporalData(item).(*plainYearMonthSlots); ok {
			getOverflowOption(cx, getOptionsObject(cx, options))
			return *s
		}
		o := item.Object()
		cal := calendarWithISODefault(cx, o)
		f := prepareCalendarFields(cx, cal, o, yearMonthFieldNames, fieldsNoneRequired)
		overflow := getOverflowOption(cx, getOptionsObject(cx, options))
		d, err := temporal.CalendarYearMonthFromFields(cal, f, overflow)
		check(cx, err)
		return makePlainYearMonthSlots(cx, d, cal)
	}
	str := requireString(cx, item, "year-month")
	p, err := temporal.ParseISODateTime(cx, str, temporal.GoalYearMonth)
	check(cx, err)
	cal := canonicalizeParsedCalendar(cx, p.Calendar)
	getOverflowOption(cx, getOptionsObject(cx, options))
	d := makePlainYearMonthSlots(cx, temporal.ISODate{Year: p.Year, Month: p.Month, Day: p.Day}, cal).date
	f := temporal.ISODateToFields(cal, d, temporal.FieldsYearMonth)
	{
		var err error
		d, err = temporal.CalendarYearMonthFromFields(cal, f, temporal.OverflowConstrain)
		check(cx, err)
	}
	return makePlainYearMonthSlots(cx, d, cal)
}

// toTemporalMonthDay implements ToTemporalMonthDay.
func toTemporalMonthDay(cx *engine.ExecutionContext, item, options value.Value) plainMonthDaySlots {
	if item.IsObject() {
		if s, ok := value.TemporalData(item).(*plainMonthDaySlots); ok {
			getOverflowOption(cx, getOptionsObject(cx, options))
			return *s
		}
		o := item.Object()
		cal := calendarWithISODefault(cx, o)
		f := prepareCalendarFields(cx, cal, o, dateFieldNames, fieldsNoneRequired)
		overflow := getOverflowOption(cx, getOptionsObject(cx, options))
		d, err := temporal.CalendarMonthDayFromFields(cal, f, overflow)
		check(cx, err)
		return makePlainMonthDaySlots(cx, d, cal)
	}
	str := requireString(cx, item, "month-day")
	p, err := temporal.ParseISODateTime(cx, str, temporal.GoalMonthDay)
	check(cx, err)
	cal := canonicalizeParsedCalendar(cx, p.Calendar)
	getOverflowOption(cx, getOptionsObject(cx, options))
	if cal == temporal.ISO8601 {
		return makePlainMonthDaySlots(cx, temporal.ISODate{Year: 1972, Month: p.Month, Day: p.Day}, cal)
	}
	d := makePlainMonthDaySlots(cx, temporal.ISODate{Year: p.Year, Month: p.Month, Day: p.Day}, cal).date
	f := temporal.ISODateToFields(cal, d, temporal.FieldsMonthDay)
	v, err := temporal.CalendarMonthDayFromFields(cal, f, temporal.OverflowConstrain)
	check(cx, err)
	return makePlainMonthDaySlots(cx, v, cal)
}

func initTemporalPlainYearMonth(cx *engine.ExecutionContext, ns *value.Object) {
	ctor, proto := temporalConstructor(cx, ns, "PlainYearMonth", 2, value.IntrinsicTemporalPlainYearMonthPrototype, nativePlainYearMonthConstructor)
	method(cx, ctor, "from", 1, nativePlainYearMonthFrom)
	method(cx, ctor, "compare", 2, nativePlainYearMonthCompare)
	initYearMonthCalendarFields(cx, proto, calendarKindPlainYearMonth)
	method(cx, proto, "with", 1, nativePlainYearMonthWith)
	method(cx, proto, "add", 1, nativePlainYearMonthAdd)
	method(cx, proto, "subtract", 1, nativePlainYearMonthSubtract)
	method(cx, proto, "until", 1, nativePlainYearMonthUntil)
	method(cx, proto, "since", 1, nativePlainYearMonthSince)
	method(cx, proto, "equals", 1, nativePlainYearMonthEquals)
	method(cx, proto, "toString", 0, nativePlainYearMonthToString)
	method(cx, proto, "toJSON", 0, nativePlainYearMonthToJSON)
	method(cx, proto, "toLocaleString", 0, nativePlainYearMonthToLocaleString)
	temporalValueOfMethod(cx, proto, "PlainYearMonth")
	method(cx, proto, "toPlainDate", 1, nativePlainYearMonthToPlainDate)
}

// The native functions of Temporal.PlainYearMonth.
var (
	nativePlainYearMonthConstructor    = engine.RegisterNative(plainYearMonthConstructor)
	nativePlainYearMonthFrom           = engine.RegisterNative(plainYearMonthFrom)
	nativePlainYearMonthCompare        = engine.RegisterNative(plainYearMonthCompare)
	nativePlainYearMonthWith           = engine.RegisterNative(plainYearMonthWith)
	nativePlainYearMonthAdd            = engine.RegisterNative(plainYearMonthAddNative("add"))
	nativePlainYearMonthSubtract       = engine.RegisterNative(plainYearMonthAddNative("subtract"))
	nativePlainYearMonthUntil          = engine.RegisterNative(plainYearMonthUntilNative("until"))
	nativePlainYearMonthSince          = engine.RegisterNative(plainYearMonthUntilNative("since"))
	nativePlainYearMonthEquals         = engine.RegisterNative(plainYearMonthEquals)
	nativePlainYearMonthToString       = engine.RegisterNative(plainYearMonthToString)
	nativePlainYearMonthToJSON         = engine.RegisterNative(plainYearMonthToJSONNative("toJSON"))
	nativePlainYearMonthToLocaleString = engine.RegisterNative(plainYearMonthToJSONNative("toLocaleString"))
	nativePlainYearMonthToPlainDate    = engine.RegisterNative(plainYearMonthToPlainDate)
)

// plainYearMonthAddNative returns the method name of Temporal.PlainYearMonth.prototype, which is
// add or subtract.
//
//go:noinline
func plainYearMonthAddNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainYearMonth(cx, this, name)
		d := toTemporalDuration(cx, arg(args, 0))
		if name == "subtract" {
			d = d.Negated()
		}
		id := temporal.ToInternalDurationRecord(&d)
		overflow := getOverflowOption(cx, getOptionsObject(cx, arg(args, 1)))
		if id.Date.Weeks != 0 || id.Date.Days != 0 || !id.Time.IsZero() {
			cx.ThrowRangeError("only years and months can be added to a PlainYearMonth")
		}
		f := temporal.ISODateToFields(s.cal, s.date, temporal.FieldsYearMonth)
		f.Day, f.HasDay = 1, true
		date, err := temporal.CalendarDateFromFields(s.cal, f, temporal.OverflowConstrain)
		check(cx, err)
		added, err := temporal.CalendarDateAdd(s.cal, date, id.Date, overflow)
		check(cx, err)
		af := temporal.ISODateToFields(s.cal, added, temporal.FieldsYearMonth)
		v, err := temporal.CalendarYearMonthFromFields(s.cal, af, overflow)
		check(cx, err)
		return createPlainYearMonth(cx, v, s.cal, nil)
	}
}

// plainYearMonthUntilNative returns the method name of Temporal.PlainYearMonth.prototype, which is
// until or since.
//
//go:noinline
func plainYearMonthUntilNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainYearMonth(cx, this, name)
		other := toTemporalYearMonth(cx, arg(args, 0), value.Undefined)
		checkSameCalendar(cx, s.cal, other.cal)
		opts := getOptionsObject(cx, arg(args, 1))
		settings := getDifferenceSettings(cx, name == "since", opts, unitGroupDate, []temporal.Unit{temporal.UnitWeek, temporal.UnitDay}, temporal.UnitMonth, temporal.UnitYear)
		if temporal.CompareISODate(s.date, other.date) == 0 {
			return newDuration(cx, temporal.Duration{}, nil)
		}
		tf := temporal.ISODateToFields(s.cal, s.date, temporal.FieldsYearMonth)
		tf.Day, tf.HasDay = 1, true
		thisDate, err := temporal.CalendarDateFromFields(s.cal, tf, temporal.OverflowConstrain)
		check(cx, err)
		of := temporal.ISODateToFields(s.cal, other.date, temporal.FieldsYearMonth)
		of.Day, of.HasDay = 1, true
		otherDate, err := temporal.CalendarDateFromFields(s.cal, of, temporal.OverflowConstrain)
		check(cx, err)
		dd := temporal.CalendarDateUntil(s.cal, thisDate, otherDate, settings.largestUnit)
		{
			var err error
			dd, err = temporal.AdjustDateDurationRecord(dd, 0, 0, -1<<63)
			check(cx, err)
		}
		id := temporal.InternalDuration{
			Date: dd,
		}
		if settings.smallestUnit != temporal.UnitMonth || settings.increment != 1 {
			from := temporal.ISODateTime{
				Date: thisDate,
			}
			to := temporal.ISODateTime{
				Date: otherDate,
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

// plainYearMonthToJSONNative returns the method name of Temporal.PlainYearMonth.prototype, which is
// toJSON or toLocaleString.
//
//go:noinline
func plainYearMonthToJSONNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainYearMonth(cx, this, name)
		return cx.NewString(wtf8.String(temporal.TemporalYearMonthToString(s.date, s.cal, temporal.ShowCalendarAuto)))
	}
}

func plainYearMonthConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := newTarget(cx, "Temporal.PlainYearMonth")
	y := toIntegerWithTruncation(cx, arg(args, 0), "year")
	m := toIntegerWithTruncation(cx, arg(args, 1), "month")
	cal := temporal.ISO8601
	if c := arg(args, 2); !c.IsUndefined() {
		{
			var err error
			cal, err = temporal.CanonicalizeCalendar(requireString(cx, c, "calendar"))
			check(cx, err)
		}
	}
	day := 1.0
	if d := arg(args, 3); !d.IsUndefined() {
		day = toIntegerWithTruncation(cx, d, "referenceISODay")
	}
	date, err := temporal.CreateISODateRecord(y, m, day)
	check(cx, err)
	return createPlainYearMonth(cx, date, cal, nt)
}

func plainYearMonthFrom(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := toTemporalYearMonth(cx, arg(args, 0), arg(args, 1))
	return createPlainYearMonth(cx, s.date, s.cal, nil)
}

func plainYearMonthCompare(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	one := toTemporalYearMonth(cx, arg(args, 0), value.Undefined)
	two := toTemporalYearMonth(cx, arg(args, 1), value.Undefined)
	return compareResult(temporal.CompareISODate(one.date, two.date))
}

func plainYearMonthWith(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainYearMonth(cx, this, "with")
	bag := rejectTemporalLikeObject(cx, arg(args, 0))
	f := temporal.ISODateToFields(s.cal, s.date, temporal.FieldsYearMonth)
	partial := prepareCalendarFields(cx, s.cal, bag, yearMonthFieldNames, fieldsPartial)
	f = temporal.CalendarMergeFields(s.cal, f, partial)
	overflow := getOverflowOption(cx, getOptionsObject(cx, arg(args, 1)))
	v, err := temporal.CalendarYearMonthFromFields(s.cal, f, overflow)
	check(cx, err)
	return createPlainYearMonth(cx, v, s.cal, nil)
}

func plainYearMonthEquals(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainYearMonth(cx, this, "equals")
	other := toTemporalYearMonth(cx, arg(args, 0), value.Undefined)
	return value.Bool(temporal.CompareISODate(s.date, other.date) == 0 && calendarEquals(s.cal, other.cal))
}

func plainYearMonthToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainYearMonth(cx, this, "toString")
	show := getShowCalendarOption(cx, getOptionsObject(cx, arg(args, 0)))
	return cx.NewString(wtf8.String(temporal.TemporalYearMonthToString(s.date, s.cal, show)))
}

func plainYearMonthToPlainDate(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainYearMonth(cx, this, "toPlainDate")
	item := arg(args, 0)
	if !item.IsObject() {
		cx.ThrowTypeError("argument must be an object")
	}
	f := temporal.ISODateToFields(s.cal, s.date, temporal.FieldsYearMonth)
	in := prepareCalendarFields(cx, s.cal, item.Object(), dayFieldNames, fieldsNoneRequired)
	f = temporal.CalendarMergeFields(s.cal, f, in)
	v, err := temporal.CalendarDateFromFields(s.cal, f, temporal.OverflowConstrain)
	check(cx, err)
	return createPlainDate(cx, v, s.cal, nil)
}

func initTemporalPlainMonthDay(cx *engine.ExecutionContext, ns *value.Object) {
	ctor, proto := temporalConstructor(cx, ns, "PlainMonthDay", 2, value.IntrinsicTemporalPlainMonthDayPrototype, nativePlainMonthDayConstructor)
	method(cx, ctor, "from", 1, nativePlainMonthDayFrom)
	initMonthDayCalendarFields(cx, proto, calendarKindPlainMonthDay)
	method(cx, proto, "with", 1, nativePlainMonthDayWith)
	method(cx, proto, "equals", 1, nativePlainMonthDayEquals)
	method(cx, proto, "toString", 0, nativePlainMonthDayToString)
	method(cx, proto, "toJSON", 0, nativePlainMonthDayToJSON)
	method(cx, proto, "toLocaleString", 0, nativePlainMonthDayToLocaleString)
	temporalValueOfMethod(cx, proto, "PlainMonthDay")
	method(cx, proto, "toPlainDate", 1, nativePlainMonthDayToPlainDate)
}

// The native functions of Temporal.PlainMonthDay.
var (
	nativePlainMonthDayConstructor    = engine.RegisterNative(plainMonthDayConstructor)
	nativePlainMonthDayFrom           = engine.RegisterNative(plainMonthDayFrom)
	nativePlainMonthDayWith           = engine.RegisterNative(plainMonthDayWith)
	nativePlainMonthDayEquals         = engine.RegisterNative(plainMonthDayEquals)
	nativePlainMonthDayToString       = engine.RegisterNative(plainMonthDayToString)
	nativePlainMonthDayToJSON         = engine.RegisterNative(plainMonthDayToJSONNative("toJSON"))
	nativePlainMonthDayToLocaleString = engine.RegisterNative(plainMonthDayToJSONNative("toLocaleString"))
	nativePlainMonthDayToPlainDate    = engine.RegisterNative(plainMonthDayToPlainDate)
)

// plainMonthDayToJSONNative returns the method name of Temporal.PlainMonthDay.prototype, which is
// toJSON or toLocaleString.
//
//go:noinline
func plainMonthDayToJSONNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		s := thisPlainMonthDay(cx, this, name)
		return cx.NewString(wtf8.String(temporal.TemporalMonthDayToString(s.date, s.cal, temporal.ShowCalendarAuto)))
	}
}

func plainMonthDayConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := newTarget(cx, "Temporal.PlainMonthDay")
	m := toIntegerWithTruncation(cx, arg(args, 0), "month")
	d := toIntegerWithTruncation(cx, arg(args, 1), "day")
	cal := temporal.ISO8601
	if c := arg(args, 2); !c.IsUndefined() {
		{
			var err error
			cal, err = temporal.CanonicalizeCalendar(requireString(cx, c, "calendar"))
			check(cx, err)
		}
	}
	year := 1972.0
	if y := arg(args, 3); !y.IsUndefined() {
		year = toIntegerWithTruncation(cx, y, "referenceISOYear")
	}
	date, err := temporal.CreateISODateRecord(year, m, d)
	check(cx, err)
	return createPlainMonthDay(cx, date, cal, nt)
}

func plainMonthDayFrom(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := toTemporalMonthDay(cx, arg(args, 0), arg(args, 1))
	return createPlainMonthDay(cx, s.date, s.cal, nil)
}

func plainMonthDayWith(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainMonthDay(cx, this, "with")
	bag := rejectTemporalLikeObject(cx, arg(args, 0))
	f := temporal.ISODateToFields(s.cal, s.date, temporal.FieldsMonthDay)
	partial := prepareCalendarFields(cx, s.cal, bag, dateFieldNames, fieldsPartial)
	f = temporal.CalendarMergeFields(s.cal, f, partial)
	overflow := getOverflowOption(cx, getOptionsObject(cx, arg(args, 1)))
	v, err := temporal.CalendarMonthDayFromFields(s.cal, f, overflow)
	check(cx, err)
	return createPlainMonthDay(cx, v, s.cal, nil)
}

func plainMonthDayEquals(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainMonthDay(cx, this, "equals")
	other := toTemporalMonthDay(cx, arg(args, 0), value.Undefined)
	return value.Bool(temporal.CompareISODate(s.date, other.date) == 0 && calendarEquals(s.cal, other.cal))
}

func plainMonthDayToString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainMonthDay(cx, this, "toString")
	show := getShowCalendarOption(cx, getOptionsObject(cx, arg(args, 0)))
	return cx.NewString(wtf8.String(temporal.TemporalMonthDayToString(s.date, s.cal, show)))
}

func plainMonthDayToPlainDate(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	s := thisPlainMonthDay(cx, this, "toPlainDate")
	item := arg(args, 0)
	if !item.IsObject() {
		cx.ThrowTypeError("argument must be an object")
	}
	f := temporal.ISODateToFields(s.cal, s.date, temporal.FieldsMonthDay)
	in := prepareCalendarFields(cx, s.cal, item.Object(), yearFieldNames, fieldsNoneRequired)
	f = temporal.CalendarMergeFields(s.cal, f, in)
	v, err := temporal.CalendarDateFromFields(s.cal, f, temporal.OverflowConstrain)
	check(cx, err)
	return createPlainDate(cx, v, s.cal, nil)
}
