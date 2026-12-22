// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"math"

	"github.com/hajimehoshi/ekuma/internal/datetime"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// The indices of the components of a date, in the order of the arguments of the Date constructor.
const (
	dateYear = iota
	dateMonth
	dateDay
	dateHours
	dateMinutes
	dateSeconds
	dateMilliseconds
	dateComponentCount
)

// thisDate returns the [[DateValue]] of this, or throws a TypeError naming the method.
func thisDate(cx *engine.ExecutionContext, this value.Value, name string) float64 {
	tv, ok := value.ThisTimeValue(this)
	if !ok {
		cx.ThrowTypeError("Date.prototype." + name + " called on incompatible receiver " + cx.DisplayString(this))
	}
	return tv
}

// components returns the components of the time value t, which must be finite.
func components(t float64) [dateComponentCount]float64 {
	year, month, date := datetime.CalendarFromTime(t)
	return [dateComponentCount]float64{
		dateYear:         year,
		dateMonth:        float64(month),
		dateDay:          date,
		dateHours:        datetime.HourFromTime(t),
		dateMinutes:      datetime.MinFromTime(t),
		dateSeconds:      datetime.SecFromTime(t),
		dateMilliseconds: datetime.MsFromTime(t),
	}
}

// makeDate returns the time value of the components c, before TimeClip.
func makeDate(c *[dateComponentCount]float64) float64 {
	day := datetime.MakeDay(c[dateYear], c[dateMonth], c[dateDay])
	return datetime.MakeDate(day, datetime.MakeTime(c[dateHours], c[dateMinutes], c[dateSeconds], c[dateMilliseconds]))
}

// dateStringOffset returns the local UTC offset and the display name for Date strings.
func dateStringOffset(cx *engine.ExecutionContext, tz datetime.TimeZone, tv float64) (float64, string) {
	offset, name := tz.Offset(tv)
	if h := intlHooksOf(cx); h.DateTimeZoneName != nil {
		if tzOff, ok := datetime.MinuteOffsetFromMilliseconds(offset); ok {
			if s := h.DateTimeZoneName(cx, tz, int64(tv), tzOff); s != "" {
				name = s
			}
		}
	}
	return offset, name
}

func formatDateString(cx *engine.ExecutionContext, method string, tv float64) value.Value {
	tz := cx.DefaultTimeZone()
	var s string
	switch method {
	case "toString", "toTimeString":
		offset, name := dateStringOffset(cx, tz, tv)
		format := datetime.String
		if method == "toTimeString" {
			format = datetime.TimeString
		}
		// Measure the fixed fields and parentheses before copying a long zone name.
		if len(name) > limits.MaxStringLength-64 && name[0] != '+' && name[0] != '-' {
			if len(name) > limits.MaxStringLength-len(format(tv, offset, ""))-len(" ()") {
				cx.ThrowRangeError("invalid string length")
			}
		}
		s = format(tv, offset, name)
	case "toDateString":
		s = datetime.DateString(tv, tz)
	case "toUTCString":
		s = datetime.UTCString(tv)
	case "toLocaleString":
		s = datetime.LocaleString(tv, tz)
	case "toLocaleDateString":
		s = datetime.LocaleDateString(tv, tz)
	case "toLocaleTimeString":
		s = datetime.LocaleTimeString(tv, tz)
	default:
		panic("builtin: invalid Date format method")
	}
	return cx.HostString(s, true)
}

var (
	nativeDateConstructor = engine.RegisterNative(dateConstructor)
	nativeDateNow         = engine.RegisterNativeWithKernels(dateNow, engine.Kernels{
		Method0:  quiet.DateNowKernel,
		Contract: shortContract,
	})
	nativeDateParse = engine.RegisterNativeWithKernels(dateParse, engine.Kernels{
		Method1:  quiet.DateParseKernel,
		Contract: shortContract,
	})
	nativeDateUTC               = engine.RegisterNative(dateUTC)
	nativeDateGetDay            = engine.RegisterNative(dateGetDay)
	nativeDateGetUTCDay         = engine.RegisterNative(dateGetUTCDay)
	nativeDateGetTime           = engine.RegisterNative(dateGetTime)
	nativeDateGetTimezoneOffset = engine.RegisterNative(dateGetTimezoneOffset)
	nativeDateValueOf           = engine.RegisterNative(dateValueOf)
	nativeDateGetYear           = engine.RegisterNative(dateGetYear)
	nativeDateSetTime           = engine.RegisterNative(dateSetTime)
	nativeDateSetYear           = engine.RegisterNative(dateSetYear)
	nativeDateToISOString       = engine.RegisterNativeWithKernels(dateToISOString, engine.Kernels{
		Method0:  quiet.DateToISOStringKernel,
		Contract: shortContract,
	})
	nativeDateToJSON      = engine.RegisterNative(dateToJSON)
	nativeDateToPrimitive = engine.RegisterNative(dateToPrimitive)
)

func initDate(cx *engine.ExecutionContext) {
	proto := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	cx.SetIntrinsic(value.IntrinsicDatePrototype, proto)

	ctor := lazyConstructor(cx, "Date", 7, value.IntrinsicDatePrototype, nativeDateConstructor)

	now := method(cx, ctor, "now", 0, nativeDateNow)
	cx.SetIntrinsic(value.IntrinsicDateNow, now)
	method(cx, ctor, "parse", 1, nativeDateParse)
	method(cx, ctor, "UTC", 7, nativeDateUTC)

	for i := range dateGetterSpecs {
		spec := &dateGetterSpecs[i]
		methodWithState(cx, proto, spec.name, 0, nativeDateGetComponent, spec)
	}
	method(cx, proto, "getDay", 0, nativeDateGetDay)
	method(cx, proto, "getUTCDay", 0, nativeDateGetUTCDay)
	method(cx, proto, "getTime", 0, nativeDateGetTime)
	method(cx, proto, "getTimezoneOffset", 0, nativeDateGetTimezoneOffset)
	method(cx, proto, "valueOf", 0, nativeDateValueOf)
	method(cx, proto, "getYear", 0, nativeDateGetYear)

	for i := range dateSetterSpecs {
		spec := &dateSetterSpecs[i]
		methodWithState(cx, proto, spec.name, spec.count, nativeDateSetComponent, spec)
	}
	method(cx, proto, "setTime", 1, nativeDateSetTime)
	method(cx, proto, "setYear", 1, nativeDateSetYear)

	method(cx, proto, "toString", 0, nativeDateToString)
	method(cx, proto, "toDateString", 0, nativeDateToDateString)
	method(cx, proto, "toTimeString", 0, nativeDateToTimeString)
	toUTCString := method(cx, proto, "toUTCString", 0, nativeDateToUTCString)
	cx.Define(proto, cx.InternUnpolled("toGMTString"), value.ObjectValue(toUTCString), value.FlagsHidden)
	h := intlHooksOf(cx)
	toLocaleString := nativeDateToLocaleString
	if h.DateToLocaleString != (value.Native{}) {
		toLocaleString = h.DateToLocaleString
	}
	toLocaleDateString := nativeDateToLocaleDateString
	if h.DateToLocaleDateString != (value.Native{}) {
		toLocaleDateString = h.DateToLocaleDateString
	}
	toLocaleTimeString := nativeDateToLocaleTimeString
	if h.DateToLocaleTimeString != (value.Native{}) {
		toLocaleTimeString = h.DateToLocaleTimeString
	}
	method(cx, proto, "toLocaleString", 0, toLocaleString)
	method(cx, proto, "toLocaleDateString", 0, toLocaleDateString)
	method(cx, proto, "toLocaleTimeString", 0, toLocaleTimeString)
	method(cx, proto, "toISOString", 0, nativeDateToISOString)
	method(cx, proto, "toJSON", 1, nativeDateToJSON)

	toPrimitive := cx.NewNative("[Symbol.toPrimitive]", 1, nativeDateToPrimitive)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToPrimitive), value.ObjectValue(toPrimitive), value.FlagConfigurable)
	method(cx, proto, "toTemporalInstant", 0, nativeDateToTemporalInstant)
}

func dateConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		return formatDateString(cx, "toString", cx.SystemUTCEpochMilliseconds())
	}
	var tv float64
	switch len(args) {
	case 0:
		tv = cx.SystemUTCEpochMilliseconds()
	case 1:
		if t, ok := value.ThisTimeValue(args[0]); ok {
			tv = t
			break
		}
		v := cx.ToPrimitive(args[0], engine.HintDefault)
		if v.IsString() {
			tv = datetime.Parse(cx, string(v.String()), cx.DefaultTimeZone())
		} else {
			tv = datetime.TimeClip(cx.ToNumber(v))
		}
	default:
		c := [dateComponentCount]float64{dateDay: 1}
		for i := range min(len(args), dateComponentCount) {
			c[i] = cx.ToNumber(args[i])
		}
		c[dateYear] = datetime.MakeFullYear(c[dateYear])
		tv = datetime.TimeClip(datetime.UTC(makeDate(&c), cx.DefaultTimeZone()))
	}
	return value.ObjectValue(cx.NewDateObject(cx.GetPrototypeFromConstructor(nt, value.IntrinsicDatePrototype), tv))
}

func dateNow(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Number(cx.SystemUTCEpochMilliseconds())
}

func dateParse(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Number(datetime.Parse(cx, string(cx.ToString(arg(args, 0))), cx.DefaultTimeZone()))
}

func dateUTC(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	c := [dateComponentCount]float64{dateDay: 1}
	c[dateYear] = cx.ToNumber(arg(args, 0))
	for i := 1; i < min(len(args), dateComponentCount); i++ {
		c[i] = cx.ToNumber(args[i])
	}
	c[dateYear] = datetime.MakeFullYear(c[dateYear])
	return value.Number(datetime.TimeClip(makeDate(&c)))
}

type dateGetterSpec struct {
	name      wtf8.String
	local     bool
	component func(float64) float64
}

var dateGetterSpecs = [...]dateGetterSpec{
	{
		name:      "getFullYear",
		local:     true,
		component: datetime.YearFromTime,
	},
	{
		name:      "getUTCFullYear",
		local:     false,
		component: datetime.YearFromTime,
	},
	{
		name:      "getMonth",
		local:     true,
		component: datetime.MonthFromTime,
	},
	{
		name:      "getUTCMonth",
		local:     false,
		component: datetime.MonthFromTime,
	},
	{
		name:      "getDate",
		local:     true,
		component: datetime.DateFromTime,
	},
	{
		name:      "getUTCDate",
		local:     false,
		component: datetime.DateFromTime,
	},
	{
		name:      "getHours",
		local:     true,
		component: datetime.HourFromTime,
	},
	{
		name:      "getUTCHours",
		local:     false,
		component: datetime.HourFromTime,
	},
	{
		name:      "getMinutes",
		local:     true,
		component: datetime.MinFromTime,
	},
	{
		name:      "getUTCMinutes",
		local:     false,
		component: datetime.MinFromTime,
	},
	{
		name:      "getSeconds",
		local:     true,
		component: datetime.SecFromTime,
	},
	{
		name:      "getUTCSeconds",
		local:     false,
		component: datetime.SecFromTime,
	},
	{
		name:      "getMilliseconds",
		local:     true,
		component: datetime.MsFromTime,
	},
	{
		name:      "getUTCMilliseconds",
		local:     false,
		component: datetime.MsFromTime,
	},
}

var nativeDateGetComponent = engine.RegisterNative(dateGetComponent)

// dateGetComponent implements the component getters of Date.prototype. Its state is a *dateGetterSpec.
func dateGetComponent(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	spec := cx.ActiveNativeState().(*dateGetterSpec)
	t := thisDate(cx, this, string(spec.name))
	if math.IsNaN(t) {
		return value.Number(t)
	}
	if spec.local {
		t = datetime.LocalTime(t, cx.DefaultTimeZone())
	}
	return value.Number(spec.component(t))
}

func dateGetDay(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisDate(cx, this, "getDay")
	if math.IsNaN(t) {
		return value.Number(t)
	}
	return value.Number(datetime.WeekDay(datetime.LocalTime(t, cx.DefaultTimeZone())))
}

func dateGetUTCDay(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisDate(cx, this, "getUTCDay")
	if math.IsNaN(t) {
		return value.Number(t)
	}
	return value.Number(datetime.WeekDay(t))
}

func dateGetTime(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Number(thisDate(cx, this, "getTime"))
}

func dateGetTimezoneOffset(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisDate(cx, this, "getTimezoneOffset")
	if math.IsNaN(t) {
		return value.Number(t)
	}
	return value.Number((t - datetime.LocalTime(t, cx.DefaultTimeZone())) / 60000)
}

func dateValueOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	return value.Number(thisDate(cx, this, "valueOf"))
}

func dateGetYear(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisDate(cx, this, "getYear")
	if math.IsNaN(t) {
		return value.Number(t)
	}
	return value.Number(datetime.YearFromTime(datetime.LocalTime(t, cx.DefaultTimeZone())) - 1900)
}

type dateSetterSpec struct {
	name  wtf8.String
	local bool
	first int
	count int
}

var dateSetterSpecs = [...]dateSetterSpec{
	{
		name:  "setFullYear",
		local: true,
		first: dateYear,
		count: 3,
	},
	{
		name:  "setUTCFullYear",
		local: false,
		first: dateYear,
		count: 3,
	},
	{
		name:  "setMonth",
		local: true,
		first: dateMonth,
		count: 2,
	},
	{
		name:  "setUTCMonth",
		local: false,
		first: dateMonth,
		count: 2,
	},
	{
		name:  "setDate",
		local: true,
		first: dateDay,
		count: 1,
	},
	{
		name:  "setUTCDate",
		local: false,
		first: dateDay,
		count: 1,
	},
	{
		name:  "setHours",
		local: true,
		first: dateHours,
		count: 4,
	},
	{
		name:  "setUTCHours",
		local: false,
		first: dateHours,
		count: 4,
	},
	{
		name:  "setMinutes",
		local: true,
		first: dateMinutes,
		count: 3,
	},
	{
		name:  "setUTCMinutes",
		local: false,
		first: dateMinutes,
		count: 3,
	},
	{
		name:  "setSeconds",
		local: true,
		first: dateSeconds,
		count: 2,
	},
	{
		name:  "setUTCSeconds",
		local: false,
		first: dateSeconds,
		count: 2,
	},
	{
		name:  "setMilliseconds",
		local: true,
		first: dateMilliseconds,
		count: 1,
	},
	{
		name:  "setUTCMilliseconds",
		local: false,
		first: dateMilliseconds,
		count: 1,
	},
}

var nativeDateSetComponent = engine.RegisterNative(dateSetComponent)

// dateSetComponent implements the component setters of Date.prototype. Its state is a *dateSetterSpec.
func dateSetComponent(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	spec := cx.ActiveNativeState().(*dateSetterSpec)
	t := thisDate(cx, this, string(spec.name))
	var vals [dateComponentCount]float64
	n := max(1, min(len(args), spec.count))
	for i := range n {
		vals[i] = cx.ToNumber(arg(args, i))
	}
	tz := cx.DefaultTimeZone()
	switch {
	case math.IsNaN(t) && spec.first == dateYear:
		t = 0
	case math.IsNaN(t):
		return value.Number(t)
	case spec.local:
		t = datetime.LocalTime(t, tz)
	}
	c := components(t)
	copy(c[spec.first:spec.first+n], vals[:n])
	u := makeDate(&c)
	if spec.local {
		u = datetime.UTC(u, tz)
	}
	u = datetime.TimeClip(u)
	value.SetDateValue(this, u)
	return value.Number(u)
}

func dateSetTime(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	thisDate(cx, this, "setTime")
	t := datetime.TimeClip(cx.ToNumber(arg(args, 0)))
	value.SetDateValue(this, t)
	return value.Number(t)
}

func dateSetYear(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	t := thisDate(cx, this, "setYear")
	y := cx.ToNumber(arg(args, 0))
	tz := cx.DefaultTimeZone()
	if math.IsNaN(t) {
		t = 0
	} else {
		t = datetime.LocalTime(t, tz)
	}
	c := components(t)
	c[dateYear] = datetime.MakeFullYear(y)
	u := datetime.TimeClip(datetime.UTC(makeDate(&c), tz))
	value.SetDateValue(this, u)
	return value.Number(u)
}

var (
	nativeDateToString = engine.RegisterNativeWithKernels(dateStringNative("toString"), engine.Kernels{
		Method0:  quiet.DateToStringKernel,
		Contract: shortContract,
	})
	nativeDateToDateString = engine.RegisterNative(dateStringNative("toDateString"))
	nativeDateToTimeString = engine.RegisterNative(dateStringNative("toTimeString"))
	nativeDateToUTCString  = engine.RegisterNativeWithKernels(dateStringNative("toUTCString"), engine.Kernels{
		Method0:  quiet.DateToUTCStringKernel,
		Contract: shortContract,
	})
	nativeDateToLocaleString     = engine.RegisterNative(dateStringNative("toLocaleString"))
	nativeDateToLocaleDateString = engine.RegisterNative(dateStringNative("toLocaleDateString"))
	nativeDateToLocaleTimeString = engine.RegisterNative(dateStringNative("toLocaleTimeString"))
)

// dateStringNative returns the method name of Date.prototype, which formats the date.
//
//go:noinline
func dateStringNative(name string) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		tv := thisDate(cx, this, name)
		if math.IsNaN(tv) {
			return cx.NewString("Invalid Date")
		}
		return formatDateString(cx, name, tv)
	}
}

func dateToISOString(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	tv := thisDate(cx, this, "toISOString")
	if math.IsNaN(tv) {
		cx.ThrowRangeError("invalid time value")
	}
	return cx.NewString(wtf8.String(datetime.ISOString(tv)))
}

func dateToJSON(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := value.ObjectValue(cx.ToObject(this))
	tv := cx.ToPrimitive(o, engine.HintNumber)
	if tv.IsNumber() {
		if n := tv.Number(); math.IsNaN(n) || math.IsInf(n, 0) {
			return value.Null
		}
	}
	return cx.CallValue(cx.GetV(o, cx.Key(value.KeyToISOString)), o)
}

func dateToPrimitive(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	o := thisObject(cx, this, "Date.prototype[Symbol.toPrimitive]")
	h := arg(args, 0)
	if h.IsString() {
		switch h.String() {
		case "string", "default":
			return cx.OrdinaryToPrimitive(o, engine.HintString)
		case "number":
			return cx.OrdinaryToPrimitive(o, engine.HintNumber)
		}
	}
	cx.ThrowTypeError("invalid hint: " + cx.DisplayString(h))
	return value.Undefined
}
