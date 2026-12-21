package js

import (
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/dop251/goja"
)

type intlCollatorState struct {
	locale            string
	usage             string
	sensitivity       string
	ignorePunctuation bool
	numeric           bool
	caseFirst         string
}

type intlPluralRulesState struct {
	locale string
	typ    string
}

type intlRelativeTimeState struct {
	locale  string
	style   string
	numeric string
}

func (r *Runtime) installIntlExtras(intlObj *goja.Object) {
	r.installIntlCollator(intlObj)
	r.installIntlPluralRules(intlObj)
	r.installIntlRelativeTimeFormat(intlObj)
}

func (r *Runtime) installIntlCollator(intlObj *goja.Object) {
	states := make(map[*goja.Object]*intlCollatorState)
	bound := make(map[*goja.Object]goja.Value)

	ctor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		states[obj] = r.parseIntlCollator(call.Arguments)
		return nil
	}
	ctorObj := r.vm.ToValue(ctor).(*goja.Object)
	proto := r.vm.NewObject()
	_ = proto.Set("constructor", ctorObj)
	proto.DefineAccessorProperty("compare", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		st, ok := states[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.Collator.prototype.compare called on incompatible receiver"))
		}
		if fn, ok := bound[obj]; ok {
			return fn
		}
		fn := r.vm.ToValue(func(fcall goja.FunctionCall) goja.Value {
			a := ""
			b := ""
			if len(fcall.Arguments) > 0 && !goja.IsUndefined(fcall.Arguments[0]) {
				a = fcall.Arguments[0].String()
			}
			if len(fcall.Arguments) > 1 && !goja.IsUndefined(fcall.Arguments[1]) {
				b = fcall.Arguments[1].String()
			}
			return r.vm.ToValue(st.compare(a, b))
		})
		bound[obj] = fn
		return fn
	}), goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = proto.Set("resolvedOptions", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		st, ok := states[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.Collator.prototype.resolvedOptions called on incompatible receiver"))
		}
		out := r.vm.NewObject()
		_ = out.Set("locale", st.locale)
		_ = out.Set("usage", st.usage)
		_ = out.Set("sensitivity", st.sensitivity)
		_ = out.Set("ignorePunctuation", st.ignorePunctuation)
		_ = out.Set("collation", "default")
		_ = out.Set("numeric", st.numeric)
		_ = out.Set("caseFirst", st.caseFirst)
		return out
	})
	_ = proto.SetSymbol(goja.SymToStringTag, "Intl.Collator")
	_ = ctorObj.Set("prototype", proto)
	_ = ctorObj.Set("supportedLocalesOf", r.intlSupportedLocalesOf)
	_ = intlObj.Set("Collator", ctorObj)
}

func (r *Runtime) parseIntlCollator(args []goja.Value) *intlCollatorState {
	st := &intlCollatorState{
		locale:      "en-US",
		usage:       "sort",
		sensitivity: "variant",
		caseFirst:   "false",
	}
	if len(args) > 0 && !goja.IsUndefined(args[0]) {
		locales := r.intlCanonicalLocaleList(r.intlLocaleStrings(args[0]))
		if len(locales) > 0 {
			st.locale = locales[0]
		}
	}
	if len(args) > 1 && !goja.IsUndefined(args[1]) && !goja.IsNull(args[1]) {
		opts := args[1].ToObject(r.vm)
		if v := opts.Get("usage"); v != nil && !goja.IsUndefined(v) {
			u := v.String()
			if u != "sort" && u != "search" {
				panic(r.vm.NewGoError(fmt.Errorf("RangeError: invalid usage %q", u)))
			}
			st.usage = u
		}
		if v := opts.Get("sensitivity"); v != nil && !goja.IsUndefined(v) {
			s := v.String()
			if s != "base" && s != "accent" && s != "case" && s != "variant" {
				panic(r.vm.NewGoError(fmt.Errorf("RangeError: invalid sensitivity %q", s)))
			}
			st.sensitivity = s
		}
		if v := opts.Get("ignorePunctuation"); v != nil && !goja.IsUndefined(v) {
			st.ignorePunctuation = v.ToBoolean()
		}
		if v := opts.Get("numeric"); v != nil && !goja.IsUndefined(v) {
			st.numeric = v.ToBoolean()
		}
		if v := opts.Get("caseFirst"); v != nil && !goja.IsUndefined(v) {
			cf := v.String()
			if cf != "upper" && cf != "lower" && cf != "false" {
				panic(r.vm.NewGoError(fmt.Errorf("RangeError: invalid caseFirst %q", cf)))
			}
			st.caseFirst = cf
		}
	}
	return st
}

func stripPunctuation(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, rn := range s {
		if !unicode.IsPunct(rn) && !unicode.IsSpace(rn) {
			b.WriteRune(rn)
		}
	}
	return b.String()
}

func (st *intlCollatorState) compare(a, b string) int {
	if st.ignorePunctuation {
		a = stripPunctuation(a)
		b = stripPunctuation(b)
	}
	foldCase := st.sensitivity == "base" || st.sensitivity == "accent"
	if st.numeric {
		return compareNumericStrings(a, b, foldCase)
	}
	if foldCase {
		la, lb := strings.ToLower(a), strings.ToLower(b)
		if la < lb {
			return -1
		}
		if la > lb {
			return 1
		}
		return 0
	}
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la < lb {
		return -1
	}
	if la > lb {
		return 1
	}
	if a == b {
		return 0
	}
	if st.caseFirst == "upper" {
		if a < b {
			return -1
		}
		return 1
	}
	if a < b {
		return 1
	}
	return -1
}

func compareNumericStrings(a, b string, foldCase bool) int {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		da := a[ia] >= '0' && a[ia] <= '9'
		db := b[ib] >= '0' && b[ib] <= '9'
		if da && db {
			ja := ia
			for ja < len(a) && a[ja] >= '0' && a[ja] <= '9' {
				ja++
			}
			jb := ib
			for jb < len(b) && b[jb] >= '0' && b[jb] <= '9' {
				jb++
			}
			na := strings.TrimLeft(a[ia:ja], "0")
			nb := strings.TrimLeft(b[ib:jb], "0")
			if len(na) != len(nb) {
				if len(na) < len(nb) {
					return -1
				}
				return 1
			}
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
			ia, ib = ja, jb
			continue
		}
		ca, cb := a[ia], b[ib]
		if foldCase {
			if ca >= 'A' && ca <= 'Z' {
				ca += 'a' - 'A'
			}
			if cb >= 'A' && cb <= 'Z' {
				cb += 'a' - 'A'
			}
		}
		if ca != cb {
			if ca < cb {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	if ia < len(a) {
		return 1
	}
	if ib < len(b) {
		return -1
	}
	return 0
}

func (r *Runtime) installIntlPluralRules(intlObj *goja.Object) {
	states := make(map[*goja.Object]*intlPluralRulesState)

	ctor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		r.intlRequireNew(obj, "Intl.PluralRules")
		states[obj] = r.parseIntlPluralRules(call.Arguments)
		return nil
	}
	ctorObj := r.intlNamedConstructor("PluralRules", "Intl.PluralRules", r.vm.ToValue(ctor)).(*goja.Object)
	proto := r.vm.NewObject()
	_ = proto.Set("constructor", ctorObj)
	_ = proto.Set("select", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		st, ok := states[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.PluralRules.prototype.select called on incompatible receiver"))
		}
		n := math.NaN()
		if len(call.Arguments) > 0 {
			n = call.Arguments[0].ToFloat()
		}
		return r.vm.ToValue(st.selectCategory(n))
	})
	_ = proto.Set("resolvedOptions", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		st, ok := states[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.PluralRules.prototype.resolvedOptions called on incompatible receiver"))
		}
		out := r.vm.NewObject()
		_ = out.Set("locale", st.locale)
		_ = out.Set("type", st.typ)
		_ = out.Set("minimumIntegerDigits", 1)
		_ = out.Set("minimumFractionDigits", 0)
		_ = out.Set("maximumFractionDigits", 3)
		if st.typ == "ordinal" {
			_ = out.Set("pluralCategories", r.intlStringArray([]string{"one", "two", "few", "other"}))
		} else {
			_ = out.Set("pluralCategories", r.intlStringArray([]string{"one", "other"}))
		}
		return out
	})
	_ = proto.SetSymbol(goja.SymToStringTag, "Intl.PluralRules")
	_ = ctorObj.Set("prototype", proto)
	_ = ctorObj.Set("supportedLocalesOf", r.intlSupportedLocalesOf)
	_ = intlObj.Set("PluralRules", ctorObj)
}

func (r *Runtime) parseIntlPluralRules(args []goja.Value) *intlPluralRulesState {
	st := &intlPluralRulesState{
		locale: "en-US",
		typ:    "cardinal",
	}
	if len(args) > 0 && !goja.IsUndefined(args[0]) {
		locales := r.intlCanonicalLocaleList(r.intlLocaleStrings(args[0]))
		if len(locales) > 0 {
			st.locale = locales[0]
		}
	}
	if len(args) > 1 && !goja.IsUndefined(args[1]) && !goja.IsNull(args[1]) {
		opts := args[1].ToObject(r.vm)
		if v := opts.Get("type"); v != nil && !goja.IsUndefined(v) {
			t := v.String()
			if t != "cardinal" && t != "ordinal" {
				panic(r.vm.NewGoError(fmt.Errorf("RangeError: invalid PluralRules type %q", t)))
			}
			st.typ = t
		}
	}
	return st
}

func (st *intlPluralRulesState) selectCategory(n float64) string {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return "other"
	}
	absN := math.Abs(n)
	if st.typ == "ordinal" {
		if absN != math.Trunc(absN) {
			return "other"
		}
		i := int64(absN)
		mod100 := i % 100
		if mod100 >= 11 && mod100 <= 13 {
			return "other"
		}
		switch i % 10 {
		case 1:
			return "one"
		case 2:
			return "two"
		case 3:
			return "few"
		default:
			return "other"
		}
	}
	if absN == 1 {
		return "one"
	}
	return "other"
}

func (r *Runtime) installIntlRelativeTimeFormat(intlObj *goja.Object) {
	states := make(map[*goja.Object]*intlRelativeTimeState)

	ctor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		r.intlRequireNew(obj, "Intl.RelativeTimeFormat")
		states[obj] = r.parseIntlRelativeTime(call.Arguments)
		return nil
	}
	ctorObj := r.intlNamedConstructor("RelativeTimeFormat", "Intl.RelativeTimeFormat", r.vm.ToValue(ctor)).(*goja.Object)
	proto := r.vm.NewObject()
	_ = proto.Set("constructor", ctorObj)
	_ = proto.Set("format", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		st, ok := states[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.RelativeTimeFormat.prototype.format called on incompatible receiver"))
		}
		val, unit := st.validateArgs(r, call)
		return r.vm.ToValue(st.format(val, unit))
	})
	_ = proto.Set("formatToParts", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		st, ok := states[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.RelativeTimeFormat.prototype.formatToParts called on incompatible receiver"))
		}
		val, unit := st.validateArgs(r, call)
		return st.formatToParts(r, val, unit)
	})
	_ = proto.Set("resolvedOptions", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		st, ok := states[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.RelativeTimeFormat.prototype.resolvedOptions called on incompatible receiver"))
		}
		out := r.vm.NewObject()
		_ = out.Set("locale", st.locale)
		_ = out.Set("style", st.style)
		_ = out.Set("numeric", st.numeric)
		_ = out.Set("numberingSystem", "latn")
		return out
	})
	_ = proto.SetSymbol(goja.SymToStringTag, "Intl.RelativeTimeFormat")
	_ = ctorObj.Set("prototype", proto)
	_ = ctorObj.Set("supportedLocalesOf", r.intlSupportedLocalesOf)
	_ = intlObj.Set("RelativeTimeFormat", ctorObj)
}

func (r *Runtime) parseIntlRelativeTime(args []goja.Value) *intlRelativeTimeState {
	st := &intlRelativeTimeState{
		locale:  "en-US",
		style:   "long",
		numeric: "always",
	}
	if len(args) > 0 && !goja.IsUndefined(args[0]) {
		locales := r.intlCanonicalLocaleList(r.intlLocaleStrings(args[0]))
		if len(locales) > 0 {
			st.locale = locales[0]
		}
	}
	if len(args) > 1 && !goja.IsUndefined(args[1]) && !goja.IsNull(args[1]) {
		opts := args[1].ToObject(r.vm)
		if v := opts.Get("style"); v != nil && !goja.IsUndefined(v) {
			s := v.String()
			if s != "long" && s != "short" && s != "narrow" {
				panic(r.vm.NewGoError(fmt.Errorf("RangeError: invalid style %q", s)))
			}
			st.style = s
		}
		if v := opts.Get("numeric"); v != nil && !goja.IsUndefined(v) {
			n := v.String()
			if n != "always" && n != "auto" {
				panic(r.vm.NewGoError(fmt.Errorf("RangeError: invalid numeric %q", n)))
			}
			st.numeric = n
		}
	}
	return st
}

func canonicalRelativeUnit(raw string) (string, bool) {
	switch raw {
	case "year", "years":
		return "year", true
	case "quarter", "quarters":
		return "quarter", true
	case "month", "months":
		return "month", true
	case "week", "weeks":
		return "week", true
	case "day", "days":
		return "day", true
	case "hour", "hours":
		return "hour", true
	case "minute", "minutes":
		return "minute", true
	case "second", "seconds":
		return "second", true
	default:
		return "", false
	}
}

func (st *intlRelativeTimeState) validateArgs(r *Runtime, call goja.FunctionCall) (float64, string) {
	val := math.NaN()
	if len(call.Arguments) > 0 {
		val = call.Arguments[0].ToFloat()
	}
	if math.IsNaN(val) || math.IsInf(val, 0) {
		panic(r.vm.NewGoError(fmt.Errorf("RangeError: value must be finite")))
	}
	rawUnit := ""
	if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) {
		rawUnit = call.Arguments[1].String()
	}
	unit, ok := canonicalRelativeUnit(rawUnit)
	if !ok {
		panic(r.vm.NewGoError(fmt.Errorf("RangeError: invalid unit %q", rawUnit)))
	}
	return val, unit
}

func relativeUnitLabel(unit, style string, singular bool) string {
	switch style {
	case "short":
		switch unit {
		case "year":
			if singular {
				return "yr."
			}
			return "yr."
		case "quarter":
			return "qtr."
		case "month":
			return "mo."
		case "week":
			return "wk."
		case "day":
			if singular {
				return "day"
			}
			return "days"
		case "hour":
			return "hr."
		case "minute":
			return "min."
		case "second":
			return "sec."
		}
	case "narrow":
		switch unit {
		case "year":
			return "y"
		case "quarter":
			return "q"
		case "month":
			return "mo"
		case "week":
			return "w"
		case "day":
			return "d"
		case "hour":
			return "h"
		case "minute":
			return "m"
		case "second":
			return "s"
		}
	}
	if singular {
		return unit
	}
	return unit + "s"
}

func (st *intlRelativeTimeState) autoLabel(val float64, unit string) (string, bool) {
	if st.numeric != "auto" {
		return "", false
	}
	switch unit {
	case "day":
		if val == -1 {
			return "yesterday", true
		}
		if val == 0 {
			return "today", true
		}
		if val == 1 {
			return "tomorrow", true
		}
	case "second":
		if val == 0 {
			return "now", true
		}
	case "year", "quarter", "month", "week":
		if val == -1 {
			return "last " + unit, true
		}
		if val == 0 {
			return "this " + unit, true
		}
		if val == 1 {
			return "next " + unit, true
		}
	}
	return "", false
}

func (st *intlRelativeTimeState) format(val float64, unit string) string {
	if auto, ok := st.autoLabel(val, unit); ok {
		return auto
	}
	absVal := math.Abs(val)
	numStr := fmt.Sprintf("%g", absVal)
	label := relativeUnitLabel(unit, st.style, absVal == 1)
	if math.Signbit(val) {
		return fmt.Sprintf("%s %s ago", numStr, label)
	}
	return fmt.Sprintf("in %s %s", numStr, label)
}

func (st *intlRelativeTimeState) formatToParts(r *Runtime, val float64, unit string) goja.Value {
	if auto, ok := st.autoLabel(val, unit); ok {
		p := r.vm.NewObject()
		_ = p.Set("type", "literal")
		_ = p.Set("value", auto)
		return r.vm.NewArray(p)
	}
	absVal := math.Abs(val)
	numStr := fmt.Sprintf("%g", absVal)
	label := relativeUnitLabel(unit, st.style, absVal == 1)
	makePart := func(typ, val string, withUnit bool) *goja.Object {
		o := r.vm.NewObject()
		_ = o.Set("type", typ)
		_ = o.Set("value", val)
		if withUnit {
			_ = o.Set("unit", unit)
		}
		return o
	}
	if math.Signbit(val) {
		return r.vm.NewArray(
			makePart("integer", numStr, true),
			makePart("literal", " "+label+" ago", false),
		)
	}
	return r.vm.NewArray(
		makePart("literal", "in ", false),
		makePart("integer", numStr, true),
		makePart("literal", " "+label, false),
	)
}
