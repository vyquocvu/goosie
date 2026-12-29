package js

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf16"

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

type intlDisplayNamesState struct {
	locale          string
	style           string
	typ             string
	fallback        string
	languageDisplay string
}

type intlSegmenterState struct {
	locale      string
	granularity string
}

func (r *Runtime) installIntlExtras(intlObj *goja.Object) {
	r.installIntlCollator(intlObj)
	r.installIntlPluralRules(intlObj)
	r.installIntlRelativeTimeFormat(intlObj)
	r.installIntlDisplayNames(intlObj)
	r.installIntlSegmenter(intlObj)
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

func (r *Runtime) installIntlDisplayNames(intlObj *goja.Object) {
	states := make(map[*goja.Object]*intlDisplayNamesState)

	ctor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		r.intlRequireNew(obj, "Intl.DisplayNames")
		states[obj] = r.parseIntlDisplayNames(call.Arguments)
		return nil
	}
	ctorObj := r.intlNamedConstructor("DisplayNames", "Intl.DisplayNames", r.vm.ToValue(ctor)).(*goja.Object)
	proto := ctorObj.Get("prototype").(*goja.Object)

	_ = proto.Set("of", func(call goja.FunctionCall) goja.Value {
		st := states[r.asObject(call.This)]
		if st == nil {
			panic(r.vm.NewTypeError("Intl.DisplayNames.prototype.of called on incompatible receiver"))
		}
		if len(call.Arguments) == 0 || goja.IsUndefined(call.Arguments[0]) {
			panic(r.vm.NewTypeError("Intl.DisplayNames.prototype.of requires a code argument"))
		}
		code := call.Arguments[0].String()
		if name, ok := lookupIntlDisplayName(st.typ, st.style, code); ok {
			return r.vm.ToValue(name)
		}
		if st.fallback == "none" {
			return goja.Undefined()
		}
		return r.vm.ToValue(code)
	})
	_ = proto.Set("resolvedOptions", func(call goja.FunctionCall) goja.Value {
		st := states[r.asObject(call.This)]
		if st == nil {
			panic(r.vm.NewTypeError("Intl.DisplayNames.prototype.resolvedOptions called on incompatible receiver"))
		}
		out := r.vm.NewObject()
		_ = out.Set("locale", st.locale)
		_ = out.Set("style", st.style)
		_ = out.Set("type", st.typ)
		_ = out.Set("fallback", st.fallback)
		if st.typ == "language" {
			_ = out.Set("languageDisplay", st.languageDisplay)
		}
		return out
	})
	_ = proto.SetSymbol(goja.SymToStringTag, "Intl.DisplayNames")
	_ = ctorObj.Set("supportedLocalesOf", r.intlSupportedLocalesOf)
	_ = intlObj.Set("DisplayNames", ctorObj)
}

func intlEnumOption(opts *goja.Object, key string, allowed []string, def string, panicRange func(string)) string {
	if opts == nil {
		return def
	}
	v := opts.Get(key)
	if v == nil || goja.IsUndefined(v) {
		return def
	}
	s := v.String()
	for _, a := range allowed {
		if s == a {
			return s
		}
	}
	panicRange(fmt.Sprintf("invalid %s option %q", key, s))
	return def
}

func (r *Runtime) intlFirstLocale(localesArg goja.Value) string {
	if localesArg == nil || goja.IsUndefined(localesArg) {
		return "en-US"
	}
	locales := r.intlCanonicalLocaleList(r.intlLocaleStrings(localesArg))
	if len(locales) > 0 {
		return locales[0]
	}
	return "en-US"
}

func (r *Runtime) parseIntlDisplayNames(args []goja.Value) *intlDisplayNamesState {
	var localesArg, optsArg goja.Value
	if len(args) > 0 {
		localesArg = args[0]
	}
	if len(args) > 1 {
		optsArg = args[1]
	}
	opts := r.intlOptionsObject(optsArg)
	if opts == nil {
		panic(r.vm.NewTypeError("Intl.DisplayNames requires an options object"))
	}
	rangePanic := func(msg string) { panic(r.newRangeError(msg)) }
	typ := intlEnumOption(opts, "type", []string{"language", "region", "script", "currency", "calendar", "dateTimeField"}, "", rangePanic)
	if typ == "" {
		panic(r.newRangeError("Intl.DisplayNames requires a valid type option"))
	}
	style := intlEnumOption(opts, "style", []string{"long", "short", "narrow"}, "long", rangePanic)
	fallback := intlEnumOption(opts, "fallback", []string{"code", "none"}, "code", rangePanic)
	langDisplay := intlEnumOption(opts, "languageDisplay", []string{"dialect", "standard"}, "dialect", rangePanic)
	return &intlDisplayNamesState{
		locale:          r.intlFirstLocale(localesArg),
		style:           style,
		typ:             typ,
		fallback:        fallback,
		languageDisplay: langDisplay,
	}
}

func lookupIntlDisplayName(typ, style, code string) (string, bool) {
	switch typ {
	case "language":
		base := strings.ToLower(strings.SplitN(code, "-", 2)[0])
		names := map[string]string{
			"en": "English", "vi": "Vietnamese", "fr": "French", "de": "German",
			"es": "Spanish", "ja": "Japanese", "ko": "Korean", "zh": "Chinese",
			"pt": "Portuguese", "it": "Italian", "ru": "Russian", "ar": "Arabic",
			"hi": "Hindi", "th": "Thai", "id": "Indonesian", "nl": "Dutch",
		}
		if name, ok := names[base]; ok {
			return name, true
		}
	case "region":
		names := map[string]string{
			"US": "United States", "VN": "Vietnam", "GB": "United Kingdom", "JP": "Japan",
			"KR": "South Korea", "CN": "China", "FR": "France", "DE": "Germany",
			"CA": "Canada", "AU": "Australia", "SG": "Singapore", "IN": "India",
		}
		if name, ok := names[strings.ToUpper(code)]; ok {
			return name, true
		}
	case "currency":
		upper := strings.ToUpper(code)
		if style == "narrow" || style == "short" {
			syms := map[string]string{"USD": "$", "EUR": "€", "GBP": "£", "JPY": "¥", "VND": "₫"}
			if s, ok := syms[upper]; ok {
				return s, true
			}
		}
		names := map[string]string{
			"USD": "US Dollar", "EUR": "Euro", "GBP": "British Pound", "JPY": "Japanese Yen",
			"VND": "Vietnamese Dong", "CNY": "Chinese Yuan", "KRW": "South Korean Won",
			"AUD": "Australian Dollar", "CAD": "Canadian Dollar", "SGD": "Singapore Dollar",
		}
		if name, ok := names[upper]; ok {
			return name, true
		}
	case "script":
		names := map[string]string{
			"Latn": "Latin", "Cyrl": "Cyrillic", "Arab": "Arabic", "Hans": "Simplified",
			"Hant": "Traditional", "Hani": "Han", "Kana": "Katakana", "Hira": "Hiragana",
		}
		if name, ok := names[code]; ok {
			return name, true
		}
	case "calendar":
		names := map[string]string{
			"gregory": "Gregorian Calendar", "iso8601": "ISO-8601 Calendar",
			"japanese": "Japanese Calendar", "buddhist": "Buddhist Calendar",
		}
		if name, ok := names[strings.ToLower(code)]; ok {
			return name, true
		}
	case "dateTimeField":
		names := map[string]string{
			"era": "era", "year": "year", "quarter": "quarter", "month": "month",
			"weekOfYear": "week", "weekday": "day of the week", "day": "day",
			"dayPeriod": "AM/PM", "hour": "hour", "minute": "minute", "second": "second",
			"timeZoneName": "time zone",
		}
		if name, ok := names[code]; ok {
			return name, true
		}
	}
	return "", false
}

type intlSegment struct {
	segment    string
	index      int
	isWordLike bool
}

func (r *Runtime) installIntlSegmenter(intlObj *goja.Object) {
	states := make(map[*goja.Object]*intlSegmenterState)

	ctor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		r.intlRequireNew(obj, "Intl.Segmenter")
		states[obj] = r.parseIntlSegmenter(call.Arguments)
		return nil
	}
	ctorObj := r.intlNamedConstructor("Segmenter", "Intl.Segmenter", r.vm.ToValue(ctor)).(*goja.Object)
	proto := ctorObj.Get("prototype").(*goja.Object)

	_ = proto.Set("segment", func(call goja.FunctionCall) goja.Value {
		st := states[r.asObject(call.This)]
		if st == nil {
			panic(r.vm.NewTypeError("Intl.Segmenter.prototype.segment called on incompatible receiver"))
		}
		input := ""
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			input = call.Arguments[0].String()
		}
		segs := computeIntlSegments(input, st.granularity)
		segmentsObj := r.vm.NewObject()
		toSegmentValue := func(seg intlSegment) *goja.Object {
			o := r.vm.NewObject()
			_ = o.Set("segment", seg.segment)
			_ = o.Set("index", seg.index)
			_ = o.Set("input", input)
			if st.granularity == "word" {
				_ = o.Set("isWordLike", seg.isWordLike)
			}
			return o
		}
		_ = segmentsObj.Set("containing", func(c goja.FunctionCall) goja.Value {
			idx := 0
			if len(c.Arguments) > 0 && !goja.IsUndefined(c.Arguments[0]) {
				idx = int(c.Arguments[0].ToInteger())
			}
			totalUTF16 := len(utf16.Encode([]rune(input)))
			if idx < 0 || idx >= totalUTF16 {
				return goja.Undefined()
			}
			for i, seg := range segs {
				nextIdx := totalUTF16
				if i+1 < len(segs) {
					nextIdx = segs[i+1].index
				}
				if idx >= seg.index && idx < nextIdx {
					return toSegmentValue(seg)
				}
			}
			return goja.Undefined()
		})
		_ = segmentsObj.SetSymbol(goja.SymIterator, func(goja.FunctionCall) goja.Value {
			pos := 0
			iter := r.vm.NewObject()
			_ = iter.Set("next", func(goja.FunctionCall) goja.Value {
				res := r.vm.NewObject()
				if pos >= len(segs) {
					_ = res.Set("value", goja.Undefined())
					_ = res.Set("done", true)
					return res
				}
				_ = res.Set("value", toSegmentValue(segs[pos]))
				_ = res.Set("done", false)
				pos++
				return res
			})
			return iter
		})
		return segmentsObj
	})
	_ = proto.Set("resolvedOptions", func(call goja.FunctionCall) goja.Value {
		st := states[r.asObject(call.This)]
		if st == nil {
			panic(r.vm.NewTypeError("Intl.Segmenter.prototype.resolvedOptions called on incompatible receiver"))
		}
		out := r.vm.NewObject()
		_ = out.Set("locale", st.locale)
		_ = out.Set("granularity", st.granularity)
		return out
	})
	_ = proto.SetSymbol(goja.SymToStringTag, "Intl.Segmenter")
	_ = ctorObj.Set("supportedLocalesOf", r.intlSupportedLocalesOf)
	_ = intlObj.Set("Segmenter", ctorObj)
}

func (r *Runtime) parseIntlSegmenter(args []goja.Value) *intlSegmenterState {
	var localesArg, optsArg goja.Value
	if len(args) > 0 {
		localesArg = args[0]
	}
	if len(args) > 1 {
		optsArg = args[1]
	}
	opts := r.intlOptionsObject(optsArg)
	granularity := intlEnumOption(opts, "granularity", []string{"grapheme", "word", "sentence"}, "grapheme", func(msg string) {
		panic(r.newRangeError(msg))
	})
	return &intlSegmenterState{
		locale:      r.intlFirstLocale(localesArg),
		granularity: granularity,
	}
}

func computeIntlSegments(input, granularity string) []intlSegment {
	if input == "" {
		return nil
	}
	runes := []rune(input)
	utf16Offsets := make([]int, len(runes)+1)
	for i, ru := range runes {
		utf16Offsets[i+1] = utf16Offsets[i] + len(utf16.Encode([]rune{ru}))
	}
	switch granularity {
	case "word":
		var out []intlSegment
		i := 0
		for i < len(runes) {
			wordLike := unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_'
			j := i + 1
			if wordLike {
				for j < len(runes) && (unicode.IsLetter(runes[j]) || unicode.IsDigit(runes[j]) || runes[j] == '_') {
					j++
				}
			} else if unicode.IsSpace(runes[i]) {
				for j < len(runes) && unicode.IsSpace(runes[j]) {
					j++
				}
			}
			out = append(out, intlSegment{
				segment:    string(runes[i:j]),
				index:      utf16Offsets[i],
				isWordLike: wordLike,
			})
			i = j
		}
		return out
	case "sentence":
		var out []intlSegment
		start := 0
		for i := 0; i < len(runes); i++ {
			if runes[i] == '.' || runes[i] == '!' || runes[i] == '?' {
				j := i + 1
				for j < len(runes) && unicode.IsSpace(runes[j]) {
					j++
				}
				out = append(out, intlSegment{segment: string(runes[start:j]), index: utf16Offsets[start]})
				start = j
				i = j - 1
			}
		}
		if start < len(runes) {
			out = append(out, intlSegment{segment: string(runes[start:]), index: utf16Offsets[start]})
		}
		return out
	default:
		out := make([]intlSegment, len(runes))
		for i, ru := range runes {
			out[i] = intlSegment{segment: string(ru), index: utf16Offsets[i]}
		}
		return out
	}
}
