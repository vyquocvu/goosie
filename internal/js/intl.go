package js

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"golang.org/x/text/currency"
	"golang.org/x/text/language"
)

type intlPart struct {
	typ string
	val string
}

type intlNumberFormat struct {
	locale          string
	style           string
	currencyCode    string
	currencyDisplay string
	minInteger      int
	minFraction     int
	maxFraction     int
	useGrouping     bool
	roundingMode    string
	signDisplay     string
}

type intlDateTimeFormat struct {
	locale           string
	timeZone         string
	loc              *time.Location
	weekday          string
	era              string
	year             string
	month            string
	day              string
	hour             string
	minute           string
	second           string
	dayPeriod        string
	fractionalSecond int
	hasFractional    bool
	hourCycle        string
	dateStyle        string
	timeStyle        string
	timeZoneName     string
	showZoneName     bool
}

type intlListFormat struct {
	locale string
	typ    string
	style  string
}

func (r *Runtime) setupIntl() {
	numberStates := make(map[*goja.Object]*intlNumberFormat)
	datetimeStates := make(map[*goja.Object]*intlDateTimeFormat)
	listStates := make(map[*goja.Object]*intlListFormat)
	numberBound := make(map[*goja.Object]goja.Value)
	datetimeBound := make(map[*goja.Object]goja.Value)
	listBound := make(map[*goja.Object]goja.Value)

	numberFormatCtor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		state := r.parseIntlNumberFormat(call.Arguments)
		numberStates[obj] = state
		return nil
	}
	numberFormatObj := r.intlCallableConstructor("NumberFormat", r.vm.ToValue(numberFormatCtor)).(*goja.Object)
	numberProto := r.vm.NewObject()
	_ = numberProto.Set("constructor", numberFormatObj)
	numberProto.DefineAccessorProperty("format", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		state, ok := numberStates[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.NumberFormat.prototype.format called on incompatible receiver"))
		}
		if bound, ok := numberBound[obj]; ok {
			return bound
		}
		bound := r.vm.ToValue(func(fcall goja.FunctionCall) goja.Value {
			return r.vm.ToValue(state.formatIntlNumber(intlCallNumber(fcall)))
		})
		numberBound[obj] = bound
		return bound
	}), goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = numberProto.Set("formatToParts", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		state, ok := numberStates[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.NumberFormat.prototype.formatToParts called on incompatible receiver"))
		}
		return r.intlPartsArray(state.partsIntlNumber(intlCallNumber(call)))
	})
	_ = numberProto.Set("resolvedOptions", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		state, ok := numberStates[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.NumberFormat.prototype.resolvedOptions called on incompatible receiver"))
		}
		return r.intlNumberResolvedOptions(state)
	})
	_ = numberProto.SetSymbol(goja.SymToStringTag, "Intl.NumberFormat")
	_ = numberFormatObj.Set("prototype", numberProto)
	_ = numberFormatObj.Set("supportedLocalesOf", r.intlSupportedLocalesOf)

	datetimeFormatCtor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		state := r.parseIntlDateTimeFormat(call.Arguments)
		datetimeStates[obj] = state
		return nil
	}
	datetimeFormatObj := r.intlCallableConstructor("DateTimeFormat", r.vm.ToValue(datetimeFormatCtor)).(*goja.Object)
	datetimeProto := r.vm.NewObject()
	_ = datetimeProto.Set("constructor", datetimeFormatObj)
	datetimeProto.DefineAccessorProperty("format", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		state, ok := datetimeStates[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.DateTimeFormat.prototype.format called on incompatible receiver"))
		}
		if bound, ok := datetimeBound[obj]; ok {
			return bound
		}
		bound := r.vm.ToValue(func(fcall goja.FunctionCall) goja.Value {
			return r.vm.ToValue(state.formatIntlDateTime(r, fcall))
		})
		datetimeBound[obj] = bound
		return bound
	}), goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = datetimeProto.Set("formatToParts", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		state, ok := datetimeStates[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.DateTimeFormat.prototype.formatToParts called on incompatible receiver"))
		}
		return r.intlPartsArray(state.partsIntlDateTime(r, call))
	})
	_ = datetimeProto.Set("resolvedOptions", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		state, ok := datetimeStates[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.DateTimeFormat.prototype.resolvedOptions called on incompatible receiver"))
		}
		return r.intlDateTimeResolvedOptions(state)
	})
	_ = datetimeProto.SetSymbol(goja.SymToStringTag, "Intl.DateTimeFormat")
	_ = datetimeFormatObj.Set("prototype", datetimeProto)
	_ = datetimeFormatObj.Set("supportedLocalesOf", r.intlSupportedLocalesOf)

	listFormatCtor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		r.intlRequireNew(obj, "Intl.ListFormat")
		state := r.parseIntlListFormat(call.Arguments)
		listStates[obj] = state
		return nil
	}
	listFormatObj := r.intlNamedConstructor("ListFormat", "Intl.ListFormat", r.vm.ToValue(listFormatCtor)).(*goja.Object)
	listProto := r.vm.NewObject()
	_ = listProto.Set("constructor", listFormatObj)
	listProto.DefineAccessorProperty("format", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		state, ok := listStates[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.ListFormat.prototype.format called on incompatible receiver"))
		}
		if bound, ok := listBound[obj]; ok {
			return bound
		}
		bound := r.vm.ToValue(func(fcall goja.FunctionCall) goja.Value {
			return r.vm.ToValue(state.formatIntlList(r, fcall))
		})
		listBound[obj] = bound
		return bound
	}), goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = listProto.Set("formatToParts", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		state, ok := listStates[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.ListFormat.prototype.formatToParts called on incompatible receiver"))
		}
		return r.intlPartsArray(state.partsIntlList(r, call))
	})
	_ = listProto.Set("resolvedOptions", func(call goja.FunctionCall) goja.Value {
		obj := call.This.ToObject(r.vm)
		state, ok := listStates[obj]
		if !ok {
			panic(r.vm.NewTypeError("Intl.ListFormat.prototype.resolvedOptions called on incompatible receiver"))
		}
		out := r.vm.NewObject()
		_ = out.Set("locale", state.locale)
		_ = out.Set("type", state.typ)
		_ = out.Set("style", state.style)
		return out
	})
	_ = listProto.SetSymbol(goja.SymToStringTag, "Intl.ListFormat")
	_ = listFormatObj.Set("prototype", listProto)
	_ = listFormatObj.Set("supportedLocalesOf", r.intlSupportedLocalesOf)

	intlObj := r.vm.NewObject()
	_ = intlObj.Set("NumberFormat", numberFormatObj)
	_ = intlObj.Set("DateTimeFormat", datetimeFormatObj)
	_ = intlObj.Set("ListFormat", listFormatObj)
	_ = intlObj.Set("getCanonicalLocales", func(call goja.FunctionCall) goja.Value {
		raw := r.intlLocaleStrings(call.Argument(0))
		canonical := r.intlCanonicalLocaleList(raw)
		return r.intlStringArray(canonical)
	})
	r.installIntlExtras(intlObj)
	_ = intlObj.SetSymbol(goja.SymToStringTag, "Intl")
	_ = r.installGlobal("Intl", intlObj)
}

func (r *Runtime) intlCallableConstructor(name string, native goja.Value) goja.Value {
	functionCtor := r.vm.Get("Function")
	createWrapper, ok := goja.AssertFunction(functionCtor)
	if !ok {
		return native
	}
	body := fmt.Sprintf("return function %s() { var target = new.target || %s; return Reflect.construct(native, arguments, target); }", name, name)
	factoryValue, err := createWrapper(functionCtor, r.vm.ToValue("native"), r.vm.ToValue(body))
	if err != nil {
		return native
	}
	factory, ok := goja.AssertFunction(factoryValue)
	if !ok {
		return native
	}
	wrapped, err := factory(goja.Undefined(), native)
	if err != nil {
		return native
	}
	return wrapped
}

func (r *Runtime) intlNamedConstructor(name, display string, native goja.Value) goja.Value {
	functionCtor := r.vm.Get("Function")
	createWrapper, ok := goja.AssertFunction(functionCtor)
	if !ok {
		return native
	}
	body := fmt.Sprintf("return function %s() { if (!new.target) throw new TypeError(%q); return Reflect.construct(native, arguments, %s); }", name, display+" requires 'new'", name)
	factoryValue, err := createWrapper(functionCtor, r.vm.ToValue("native"), r.vm.ToValue(body))
	if err != nil {
		return native
	}
	factory, ok := goja.AssertFunction(factoryValue)
	if !ok {
		return native
	}
	wrapped, err := factory(goja.Undefined(), native)
	if err != nil {
		return native
	}
	return wrapped
}

func (r *Runtime) intlRequireNew(obj *goja.Object, name string) {
	if obj == nil || obj == r.vm.GlobalObject() {
		panic(r.vm.NewTypeError(name + " requires 'new'"))
	}
}

func intlCallNumber(call goja.FunctionCall) float64 {
	if len(call.Arguments) == 0 {
		return math.NaN()
	}
	value := call.Argument(0)
	if value == nil || goja.IsUndefined(value) {
		return math.NaN()
	}
	return value.ToFloat()
}

func (r *Runtime) intlSupportedLocalesOf(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) == 0 || goja.IsUndefined(call.Argument(0)) {
		panic(r.newRangeError("Missing locale"))
	}
	raw := r.intlLocaleStrings(call.Argument(0))
	canonical := r.intlCanonicalLocaleList(raw)
	supported := make([]string, 0, len(canonical))
	for _, locale := range canonical {
		if intlPrimarySubtag(locale) == "en" {
			supported = append(supported, locale)
		}
	}
	return r.intlStringArray(supported)
}

func (r *Runtime) intlStringArray(items []string) *goja.Object {
	arr := r.vm.NewArray()
	for i, item := range items {
		_ = arr.Set(strconv.Itoa(i), item)
	}
	return arr
}

func (r *Runtime) intlPartsArray(parts []intlPart) *goja.Object {
	arr := r.vm.NewArray()
	for i, part := range parts {
		obj := r.vm.NewObject()
		_ = obj.Set("type", part.typ)
		_ = obj.Set("value", part.val)
		_ = arr.Set(strconv.Itoa(i), obj)
	}
	return arr
}

func (r *Runtime) intlLocaleStrings(value goja.Value) []string {
	if value == nil || goja.IsUndefined(value) {
		return nil
	}
	if obj, ok := value.(*goja.Object); ok {
		lengthValue := obj.Get("length")
		if lengthValue != nil && !goja.IsUndefined(lengthValue) && !goja.IsNull(lengthValue) {
			count := int(lengthValue.ToInteger())
			if count < 0 {
				count = 0
			}
			if count > 100000 {
				panic(r.newRangeError("Incorrect locale information provided"))
			}
			out := make([]string, 0, count)
			for i := 0; i < count; i++ {
				element := obj.Get(strconv.Itoa(i))
				if element == nil || goja.IsUndefined(element) {
					out = append(out, "undefined")
				} else {
					out = append(out, element.String())
				}
			}
			return out
		}
	}
	return []string{value.String()}
}

func intlPrimarySubtag(locale string) string {
	primary := locale
	if idx := strings.IndexByte(locale, '-'); idx >= 0 {
		primary = locale[:idx]
	}
	return strings.ToLower(primary)
}

func intlCanonicalLocale(candidate string) (string, bool) {
	if candidate == "" {
		return "", false
	}
	if tag, err := language.Parse(candidate); err == nil {
		return tag.String(), true
	}
	return intlStructuralCanonical(candidate)
}

func intlStructuralCanonical(candidate string) (string, bool) {
	normalized := strings.ReplaceAll(candidate, "_", "-")
	subtags := strings.Split(normalized, "-")
	if len(subtags) == 0 {
		return "", false
	}
	languageSubtag := subtags[0]
	if len(languageSubtag) < 2 || len(languageSubtag) > 8 || len(languageSubtag) == 4 || !intlAllLetters(languageSubtag) {
		return "", false
	}
	out := []string{strings.ToLower(languageSubtag)}
	afterSingleton := false
	seenScript := false
	seenRegion := false
	for _, subtag := range subtags[1:] {
		if len(subtag) == 0 || len(subtag) > 8 || !intlAllAlnum(subtag) {
			return "", false
		}
		if len(subtag) == 1 {
			out = append(out, strings.ToLower(subtag))
			afterSingleton = true
			continue
		}
		if !afterSingleton && len(subtag) == 4 && intlAllLetters(subtag) && !seenScript && !seenRegion {
			out = append(out, intlTitleCase(subtag))
			seenScript = true
			continue
		}
		if !afterSingleton && !seenRegion && ((len(subtag) == 2 && intlAllLetters(subtag)) || (len(subtag) == 3 && intlAllDigits(subtag))) {
			out = append(out, strings.ToUpper(subtag))
			seenRegion = true
			continue
		}
		if !afterSingleton && len(subtag) < 4 {
			return "", false
		}
		out = append(out, strings.ToLower(subtag))
	}
	return strings.Join(out, "-"), true
}

func intlAllLetters(value string) bool {
	for _, ch := range value {
		if (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') {
			return false
		}
	}
	return len(value) > 0
}

func intlAllDigits(value string) bool {
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return len(value) > 0
}

func intlAllAlnum(value string) bool {
	for _, ch := range value {
		if (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') && (ch < '0' || ch > '9') {
			return false
		}
	}
	return len(value) > 0
}

func intlTitleCase(value string) string {
	lower := strings.ToLower(value)
	if lower == "" {
		return lower
	}
	return strings.ToUpper(lower[:1]) + lower[1:]
}

func (r *Runtime) intlCanonicalLocaleList(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, candidate := range raw {
		canonical, ok := intlCanonicalLocale(candidate)
		if !ok {
			panic(r.newRangeError("Incorrect locale information provided"))
		}
		if !seen[canonical] {
			seen[canonical] = true
			out = append(out, canonical)
		}
	}
	return out
}

func (r *Runtime) intlResolveLocale(value goja.Value) string {
	raw := r.intlLocaleStrings(value)
	canonical := r.intlCanonicalLocaleList(raw)
	for _, locale := range canonical {
		if intlPrimarySubtag(locale) == "en" {
			if locale == "en" {
				return "en-US"
			}
			return locale
		}
	}
	return "en-US"
}

func (r *Runtime) intlOptionsObject(value goja.Value) *goja.Object {
	if value == nil || goja.IsUndefined(value) {
		return r.vm.NewObject()
	}
	if goja.IsNull(value) {
		panic(r.vm.NewTypeError("Cannot convert null to object"))
	}
	return value.ToObject(r.vm)
}

func intlOptionPresent(opts *goja.Object, key string) (goja.Value, bool) {
	value := opts.Get(key)
	if value == nil || goja.IsUndefined(value) {
		return value, false
	}
	return value, true
}

func (r *Runtime) intlEnumOption(opts *goja.Object, key string, allowed []string, fallback string) string {
	value, present := intlOptionPresent(opts, key)
	if !present {
		return fallback
	}
	text := value.String()
	for _, candidate := range allowed {
		if text == candidate {
			return text
		}
	}
	panic(r.newRangeError(key + " value is out of range"))
}

func (r *Runtime) intlIntOption(opts *goja.Object, key string, fallback, min, max int) (int, bool) {
	value, present := intlOptionPresent(opts, key)
	if !present {
		return fallback, false
	}
	number := value.ToFloat()
	if math.IsNaN(number) {
		panic(r.newRangeError(key + " value is out of range"))
	}
	truncated := math.Trunc(number)
	if truncated < float64(min) || truncated > float64(max) {
		panic(r.newRangeError(key + " value is out of range"))
	}
	return int(truncated), true
}

func intlCurrencySymbol(code string) string {
	switch code {
	case "USD":
		return "$"
	case "EUR":
		return "€"
	case "GBP":
		return "£"
	case "VND":
		return "₫"
	case "JPY":
		return "¥"
	case "SGD":
		return "S$"
	case "AUD":
		return "A$"
	case "CAD":
		return "C$"
	}
	return code
}

func intlCurrencyScale(code string) int {
	if unit, err := currency.ParseISO(code); err == nil {
		scale, _ := currency.Standard.Rounding(unit)
		return scale
	}
	return 2
}

func (r *Runtime) parseIntlNumberFormat(args []goja.Value) *intlNumberFormat {
	var localesValue goja.Value = goja.Undefined()
	var optionsValue goja.Value = goja.Undefined()
	if len(args) >= 1 {
		localesValue = args[0]
	}
	if len(args) >= 2 {
		optionsValue = args[1]
	}
	state := &intlNumberFormat{
		locale:       r.intlResolveLocale(localesValue),
		minInteger:   1,
		useGrouping:  true,
		roundingMode: "halfEven",
		signDisplay:  "auto",
	}
	opts := r.intlOptionsObject(optionsValue)
	state.style = r.intlEnumOption(opts, "style", []string{"decimal", "percent", "currency"}, "decimal")
	state.signDisplay = r.intlEnumOption(opts, "signDisplay", []string{"auto", "always", "exceptZero", "never"}, "auto")
	state.roundingMode = r.intlEnumOption(opts, "roundingMode", []string{"ceil", "floor", "expand", "trunc", "halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven"}, "halfEven")
	r.intlEnumOption(opts, "notation", []string{"standard"}, "standard")
	if value, present := intlOptionPresent(opts, "useGrouping"); present {
		if text, isString := value.Export().(string); isString {
			switch text {
			case "always", "auto", "min2":
				state.useGrouping = true
			default:
				panic(r.newRangeError("useGrouping value is out of range"))
			}
		} else {
			state.useGrouping = value.ToBoolean()
		}
	}
	state.minInteger, _ = r.intlIntOption(opts, "minimumIntegerDigits", 1, 1, 21)
	var currencyDigits int
	if state.style == "currency" {
		value, present := intlOptionPresent(opts, "currency")
		if !present {
			panic(r.vm.NewTypeError("Missing currency in currency style"))
		}
		code := strings.ToUpper(value.String())
		if len(code) != 3 || !intlAllLetters(code) {
			panic(r.newRangeError("Invalid currency code"))
		}
		state.currencyCode = code
		currencyDigits = intlCurrencyScale(code)
		state.currencyDisplay = r.intlEnumOption(opts, "currencyDisplay", []string{"symbol", "code", "narrowSymbol", "name"}, "symbol")
	}
	minFraction, minPresent := r.intlIntOption(opts, "minimumFractionDigits", 0, 0, 100)
	maxFraction, maxPresent := r.intlIntOption(opts, "maximumFractionDigits", 0, 0, 100)
	switch state.style {
	case "percent":
		if !minPresent {
			minFraction = 0
		}
		if !maxPresent {
			maxFraction = 0
		}
		if maxFraction < minFraction {
			maxFraction = minFraction
		}
	case "currency":
		if !minPresent && !maxPresent {
			minFraction = currencyDigits
			maxFraction = currencyDigits
		} else if minPresent && !maxPresent {
			maxFraction = minFraction
		} else if !minPresent && maxPresent {
			minFraction = maxFraction
		}
	default:
		if !minPresent {
			minFraction = 0
		}
		if !maxPresent {
			maxFraction = 3
		}
		if maxFraction < minFraction {
			maxFraction = minFraction
		}
	}
	state.minFraction = minFraction
	state.maxFraction = maxFraction
	return state
}

func (s *intlNumberFormat) signIntl(negative, zero bool) string {
	switch s.signDisplay {
	case "always":
		if negative {
			return "-"
		}
		return "+"
	case "exceptZero":
		if negative {
			return "-"
		}
		if !zero {
			return "+"
		}
	case "never":
		return ""
	}
	if negative {
		return "-"
	}
	return ""
}

func roundIntlScaled(rat *big.Rat, mode string, negative bool) *big.Int {
	quotient := new(big.Int)
	remainder := new(big.Int)
	quotient.QuoRem(rat.Num(), rat.Denom(), remainder)
	if remainder.Sign() == 0 {
		return quotient
	}
	doubled := new(big.Int).Lsh(remainder, 1)
	comparison := doubled.Cmp(rat.Denom())
	increment := false
	switch mode {
	case "ceil":
		increment = !negative
	case "floor":
		increment = negative
	case "expand":
		increment = true
	case "trunc":
		increment = false
	case "halfCeil":
		increment = comparison > 0 || (comparison == 0 && !negative)
	case "halfFloor":
		increment = comparison > 0 || (comparison == 0 && negative)
	case "halfExpand":
		increment = comparison >= 0
	case "halfTrunc":
		increment = comparison > 0
	case "halfEven":
		increment = comparison > 0 || (comparison == 0 && quotient.Bit(0) == 1)
	default:
		increment = comparison > 0 || (comparison == 0 && quotient.Bit(0) == 1)
	}
	if increment {
		quotient.Add(quotient, big.NewInt(1))
	}
	return quotient
}

func (s *intlNumberFormat) wrapIntlNumberParts(core []intlPart, sign string) []intlPart {
	parts := make([]intlPart, 0, len(core)+3)
	if sign != "" {
		parts = append(parts, intlPart{typ: "minusSign", val: sign})
	}
	if s.style == "currency" {
		if s.currencyDisplay == "code" {
			parts = append(parts, intlPart{typ: "currency", val: s.currencyCode})
			parts = append(parts, intlPart{typ: "literal", val: " "})
		} else {
			parts = append(parts, intlPart{typ: "currency", val: intlCurrencySymbol(s.currencyCode)})
		}
	}
	parts = append(parts, core...)
	if s.style == "percent" {
		parts = append(parts, intlPart{typ: "percentSign", val: "%"})
	}
	return parts
}

func (s *intlNumberFormat) partsIntlNumber(value float64) []intlPart {
	negative := math.Signbit(value)
	if math.IsNaN(value) {
		return s.wrapIntlNumberParts([]intlPart{{typ: "nan", val: "NaN"}}, s.signIntl(false, false))
	}
	if math.IsInf(value, 0) {
		return s.wrapIntlNumberParts([]intlPart{{typ: "infinity", val: "∞"}}, s.signIntl(negative, false))
	}
	rat := new(big.Rat).SetFloat64(math.Abs(value))
	if s.style == "percent" {
		rat.Mul(rat, big.NewRat(100, 1))
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(s.maxFraction)), nil)
	scaledRat := new(big.Rat).Mul(rat, new(big.Rat).SetInt(scale))
	scaled := roundIntlScaled(scaledRat, s.roundingMode, negative)
	digits := scaled.String()
	if len(digits) <= s.maxFraction {
		digits = strings.Repeat("0", s.maxFraction-len(digits)+1) + digits
	}
	intDigits := digits
	fracDigits := ""
	if s.maxFraction > 0 {
		intDigits = digits[:len(digits)-s.maxFraction]
		fracDigits = digits[len(digits)-s.maxFraction:]
	}
	for len(fracDigits) > s.minFraction && strings.HasSuffix(fracDigits, "0") {
		fracDigits = fracDigits[:len(fracDigits)-1]
	}
	if len(intDigits) < s.minInteger {
		intDigits = strings.Repeat("0", s.minInteger-len(intDigits)) + intDigits
	}
	parts := make([]intlPart, 0, 8)
	if s.useGrouping && len(intDigits) > 3 {
		chunks := make([]string, 0, (len(intDigits)+2)/3)
		for end := len(intDigits); end > 0; {
			start := end - 3
			if start < 0 {
				start = 0
			}
			chunks = append([]string{intDigits[start:end]}, chunks...)
			end = start
		}
		for i, chunk := range chunks {
			if i > 0 {
				parts = append(parts, intlPart{typ: "group", val: ","})
			}
			parts = append(parts, intlPart{typ: "integer", val: chunk})
		}
	} else {
		parts = append(parts, intlPart{typ: "integer", val: intDigits})
	}
	if fracDigits != "" {
		parts = append(parts, intlPart{typ: "decimal", val: "."})
		parts = append(parts, intlPart{typ: "fraction", val: fracDigits})
	}
	return s.wrapIntlNumberParts(parts, s.signIntl(negative, scaled.Sign() == 0))
}

func (s *intlNumberFormat) formatIntlNumber(value float64) string {
	var builder strings.Builder
	for _, part := range s.partsIntlNumber(value) {
		builder.WriteString(part.val)
	}
	return builder.String()
}

func (r *Runtime) intlNumberResolvedOptions(s *intlNumberFormat) *goja.Object {
	out := r.vm.NewObject()
	_ = out.Set("locale", s.locale)
	_ = out.Set("numberingSystem", "latn")
	_ = out.Set("style", s.style)
	if s.style == "currency" {
		_ = out.Set("currency", s.currencyCode)
		_ = out.Set("currencyDisplay", s.currencyDisplay)
	}
	_ = out.Set("minimumIntegerDigits", s.minInteger)
	_ = out.Set("minimumFractionDigits", s.minFraction)
	_ = out.Set("maximumFractionDigits", s.maxFraction)
	_ = out.Set("useGrouping", s.useGrouping)
	_ = out.Set("notation", "standard")
	_ = out.Set("roundingMode", s.roundingMode)
	_ = out.Set("roundingIncrement", 1)
	_ = out.Set("signDisplay", s.signDisplay)
	return out
}

func (r *Runtime) parseIntlDateTimeFormat(args []goja.Value) *intlDateTimeFormat {
	var localesValue goja.Value = goja.Undefined()
	var optionsValue goja.Value = goja.Undefined()
	if len(args) >= 1 {
		localesValue = args[0]
	}
	if len(args) >= 2 {
		optionsValue = args[1]
	}
	state := &intlDateTimeFormat{
		locale:    r.intlResolveLocale(localesValue),
		timeZone:  "UTC",
		loc:       time.UTC,
		hourCycle: "h12",
	}
	opts := r.intlOptionsObject(optionsValue)
	if value, present := intlOptionPresent(opts, "timeZone"); present {
		zoneName := value.String()
		if zoneName == "" || strings.EqualFold(zoneName, "UTC") {
			state.timeZone = "UTC"
			state.loc = time.UTC
		} else if loc, err := time.LoadLocation(zoneName); err == nil {
			state.timeZone = zoneName
			state.loc = loc
		}
	}
	r.intlEnumOption(opts, "calendar", []string{"gregory", "buddhist", "chinese", "coptic", "dangi", "ethioaa", "ethiopic", "hebrew", "indian", "islamic", "islamic-civil", "islamic-rggsa", "islamic-tbla", "islamic-umalqura", "iso8601", "japanese", "persian", "roc"}, "gregory")
	r.intlEnumOption(opts, "numberingSystem", []string{"latn", "arab", "beng", "deva", "fullwide", "gujr", "guru", "hanidec", "khmr", "knda", "laoo", "mlym", "mymr", "orya", "tamldec", "telu", "thai"}, "latn")
	state.dateStyle = r.intlEnumOption(opts, "dateStyle", []string{"full", "long", "medium", "short"}, "")
	state.timeStyle = r.intlEnumOption(opts, "timeStyle", []string{"full", "long", "medium", "short"}, "")
	state.weekday = r.intlEnumOption(opts, "weekday", []string{"long", "short", "narrow"}, "")
	state.era = r.intlEnumOption(opts, "era", []string{"long", "short", "narrow"}, "")
	state.year = r.intlEnumOption(opts, "year", []string{"numeric", "2-digit"}, "")
	state.month = r.intlEnumOption(opts, "month", []string{"numeric", "2-digit", "long", "short", "narrow"}, "")
	state.day = r.intlEnumOption(opts, "day", []string{"numeric", "2-digit"}, "")
	state.hour = r.intlEnumOption(opts, "hour", []string{"numeric", "2-digit"}, "")
	state.minute = r.intlEnumOption(opts, "minute", []string{"numeric", "2-digit"}, "")
	state.second = r.intlEnumOption(opts, "second", []string{"numeric", "2-digit"}, "")
	state.dayPeriod = r.intlEnumOption(opts, "dayPeriod", []string{"long", "short", "narrow"}, "")
	state.timeZoneName = r.intlEnumOption(opts, "timeZoneName", []string{"long", "short", "longOffset", "shortOffset", "longGeneric", "shortGeneric"}, "")
	if digits, present := r.intlIntOption(opts, "fractionalSecondDigits", 0, 1, 3); present {
		state.fractionalSecond = digits
		state.hasFractional = true
	}
	_, hasHourCycle := intlOptionPresent(opts, "hourCycle")
	hour12Value, hasHour12 := intlOptionPresent(opts, "hour12")
	if hasHourCycle {
		state.hourCycle = r.intlEnumOption(opts, "hourCycle", []string{"h11", "h12", "h23", "h24"}, "h12")
	} else if hasHour12 {
		if hour12Value.ToBoolean() {
			state.hourCycle = "h12"
		} else {
			state.hourCycle = "h23"
		}
	}
	if state.dateStyle != "" || state.timeStyle != "" {
		switch state.dateStyle {
		case "full":
			state.weekday, state.month, state.day, state.year = "long", "long", "numeric", "numeric"
		case "long":
			state.weekday, state.month, state.day, state.year = "", "long", "numeric", "numeric"
		case "medium":
			state.weekday, state.month, state.day, state.year = "", "short", "numeric", "numeric"
		case "short":
			state.weekday, state.month, state.day, state.year = "", "numeric", "numeric", "2-digit"
		}
		switch state.timeStyle {
		case "full", "long":
			state.hour, state.minute, state.second = "numeric", "2-digit", "2-digit"
			state.showZoneName = true
			if state.timeZoneName == "" {
				state.timeZoneName = "long"
			}
		case "medium":
			state.hour, state.minute, state.second = "numeric", "2-digit", "2-digit"
		case "short":
			state.hour, state.minute, state.second = "numeric", "2-digit", ""
		}
	} else if state.weekday == "" && state.era == "" && state.year == "" && state.month == "" && state.day == "" && state.hour == "" && state.minute == "" && state.second == "" && !state.hasFractional {
		state.year, state.month, state.day = "numeric", "numeric", "numeric"
	}
	if state.timeZoneName != "" {
		state.showZoneName = true
	}
	return state
}

func (r *Runtime) intlDateTimeValue(call goja.FunctionCall) time.Time {
	if len(call.Arguments) == 0 {
		return time.Now()
	}
	value := call.Argument(0)
	if value == nil || goja.IsUndefined(value) {
		return time.Now()
	}
	var millis float64
	if obj, ok := value.(*goja.Object); ok {
		if getTime, ok := goja.AssertFunction(obj.Get("getTime")); ok {
			result, err := getTime(obj)
			if err != nil {
				panic(err)
			}
			millis = result.ToFloat()
		} else {
			millis = value.ToFloat()
		}
	} else {
		millis = value.ToFloat()
	}
	if math.IsNaN(millis) || math.IsInf(millis, 0) || math.Abs(millis) > 8640000000000000 {
		panic(r.newRangeError("Invalid time value"))
	}
	return time.UnixMilli(int64(millis))
}

func intlTwoDigit(value int) string {
	return fmt.Sprintf("%02d", value)
}

func intlYearText(year int, style string) string {
	if style == "2-digit" {
		mod := year % 100
		if mod < 0 {
			mod += 100
		}
		return intlTwoDigit(mod)
	}
	return strconv.Itoa(year)
}

func (s *intlDateTimeFormat) partsIntlDateTime(r *Runtime, call goja.FunctionCall) []intlPart {
	instant := r.intlDateTimeValue(call).In(s.loc)
	weekdaysLong := []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	weekdaysShort := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	weekdaysNarrow := []string{"S", "M", "T", "W", "T", "F", "S"}
	monthsLong := []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	monthsShort := []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	monthsNarrow := []string{"J", "F", "M", "A", "M", "J", "J", "A", "S", "O", "N", "D"}
	dayText := func(style string) string {
		if style == "2-digit" {
			return intlTwoDigit(instant.Day())
		}
		return strconv.Itoa(instant.Day())
	}
	monthNumeric := func(style string) string {
		if style == "2-digit" {
			return intlTwoDigit(int(instant.Month()))
		}
		return strconv.Itoa(int(instant.Month()))
	}
	dateParts := make([]intlPart, 0, 8)
	if s.weekday != "" {
		var name string
		switch s.weekday {
		case "long":
			name = weekdaysLong[int(instant.Weekday())]
		case "short":
			name = weekdaysShort[int(instant.Weekday())]
		default:
			name = weekdaysNarrow[int(instant.Weekday())]
		}
		dateParts = append(dateParts, intlPart{typ: "weekday", val: name})
	}
	hasDate := s.month != "" || s.day != "" || s.year != ""
	if s.weekday != "" && hasDate {
		dateParts = append(dateParts, intlPart{typ: "literal", val: ", "})
	}
	textualMonth := s.month == "long" || s.month == "short" || s.month == "narrow"
	if textualMonth {
		var name string
		switch s.month {
		case "long":
			name = monthsLong[int(instant.Month())-1]
		case "short":
			name = monthsShort[int(instant.Month())-1]
		default:
			name = monthsNarrow[int(instant.Month())-1]
		}
		dateParts = append(dateParts, intlPart{typ: "month", val: name})
		if s.day != "" {
			dateParts = append(dateParts, intlPart{typ: "literal", val: " "})
			dateParts = append(dateParts, intlPart{typ: "day", val: dayText(s.day)})
		}
		if s.year != "" {
			if s.day != "" {
				dateParts = append(dateParts, intlPart{typ: "literal", val: ", "})
			} else {
				dateParts = append(dateParts, intlPart{typ: "literal", val: " "})
			}
			dateParts = append(dateParts, intlPart{typ: "year", val: intlYearText(instant.Year(), s.year)})
		}
	} else if s.month != "" {
		dateParts = append(dateParts, intlPart{typ: "month", val: monthNumeric(s.month)})
		if s.day != "" {
			dateParts = append(dateParts, intlPart{typ: "literal", val: "/"})
			dateParts = append(dateParts, intlPart{typ: "day", val: dayText(s.day)})
		}
		if s.year != "" {
			dateParts = append(dateParts, intlPart{typ: "literal", val: "/"})
			dateParts = append(dateParts, intlPart{typ: "year", val: intlYearText(instant.Year(), s.year)})
		}
	} else {
		if s.day != "" {
			dateParts = append(dateParts, intlPart{typ: "day", val: dayText(s.day)})
			if s.year != "" {
				dateParts = append(dateParts, intlPart{typ: "literal", val: ", "})
			}
		}
		if s.year != "" {
			dateParts = append(dateParts, intlPart{typ: "year", val: intlYearText(instant.Year(), s.year)})
		}
	}
	timeParts := make([]intlPart, 0, 8)
	hasHour := s.hour != ""
	if hasHour {
		hour := instant.Hour()
		switch s.hourCycle {
		case "h12":
			hour %= 12
			if hour == 0 {
				hour = 12
			}
		case "h11":
			hour %= 12
		case "h24":
			if hour == 0 {
				hour = 24
			}
		}
		hourText := strconv.Itoa(hour)
		if s.hour == "2-digit" {
			hourText = intlTwoDigit(hour)
		}
		timeParts = append(timeParts, intlPart{typ: "hour", val: hourText})
	}
	if s.minute != "" {
		if hasHour {
			timeParts = append(timeParts, intlPart{typ: "literal", val: ":"})
		}
		minuteText := strconv.Itoa(instant.Minute())
		if s.minute == "2-digit" {
			minuteText = intlTwoDigit(instant.Minute())
		}
		timeParts = append(timeParts, intlPart{typ: "minute", val: minuteText})
	}
	if s.second != "" {
		timeParts = append(timeParts, intlPart{typ: "literal", val: ":"})
		secondText := strconv.Itoa(instant.Second())
		if s.second == "2-digit" {
			secondText = intlTwoDigit(instant.Second())
		}
		timeParts = append(timeParts, intlPart{typ: "second", val: secondText})
	}
	if s.hasFractional {
		millis := fmt.Sprintf("%03d", instant.Nanosecond()/1000000)
		timeParts = append(timeParts, intlPart{typ: "literal", val: "."})
		timeParts = append(timeParts, intlPart{typ: "fractionalSecond", val: millis[:s.fractionalSecond]})
	}
	if (s.hourCycle == "h12" || s.hourCycle == "h11") && (hasHour || s.minute != "" || s.second != "") {
		dayPeriod := "AM"
		if instant.Hour() >= 12 {
			dayPeriod = "PM"
		}
		if s.dayPeriod == "narrow" {
			dayPeriod = dayPeriod[:1]
		}
		timeParts = append(timeParts, intlPart{typ: "literal", val: " "})
		timeParts = append(timeParts, intlPart{typ: "dayPeriod", val: dayPeriod})
	}
	if s.showZoneName && len(timeParts) > 0 {
		timeParts = append(timeParts, intlPart{typ: "literal", val: " "})
		timeParts = append(timeParts, intlPart{typ: "timeZoneName", val: instant.Format("MST")})
	}
	parts := make([]intlPart, 0, len(dateParts)+len(timeParts)+1)
	parts = append(parts, dateParts...)
	if len(dateParts) > 0 && len(timeParts) > 0 {
		parts = append(parts, intlPart{typ: "literal", val: ", "})
	}
	parts = append(parts, timeParts...)
	if s.era != "" && len(parts) > 0 {
		eraText := "AD"
		if instant.Year() <= 0 {
			eraText = "BC"
		}
		parts = append(parts, intlPart{typ: "literal", val: " "})
		parts = append(parts, intlPart{typ: "era", val: eraText})
	}
	return parts
}

func (s *intlDateTimeFormat) formatIntlDateTime(r *Runtime, call goja.FunctionCall) string {
	var builder strings.Builder
	for _, part := range s.partsIntlDateTime(r, call) {
		builder.WriteString(part.val)
	}
	return builder.String()
}

func (r *Runtime) intlDateTimeResolvedOptions(s *intlDateTimeFormat) *goja.Object {
	out := r.vm.NewObject()
	_ = out.Set("locale", s.locale)
	_ = out.Set("numberingSystem", "latn")
	_ = out.Set("timeZone", s.timeZone)
	_ = out.Set("calendar", "gregory")
	if s.dateStyle != "" {
		_ = out.Set("dateStyle", s.dateStyle)
	}
	if s.timeStyle != "" {
		_ = out.Set("timeStyle", s.timeStyle)
	}
	if s.weekday != "" {
		_ = out.Set("weekday", s.weekday)
	}
	if s.era != "" {
		_ = out.Set("era", s.era)
	}
	if s.year != "" {
		_ = out.Set("year", s.year)
	}
	if s.month != "" {
		_ = out.Set("month", s.month)
	}
	if s.day != "" {
		_ = out.Set("day", s.day)
	}
	if s.dayPeriod != "" {
		_ = out.Set("dayPeriod", s.dayPeriod)
	}
	if s.hour != "" {
		_ = out.Set("hour", s.hour)
		_ = out.Set("hourCycle", s.hourCycle)
	}
	if s.minute != "" {
		_ = out.Set("minute", s.minute)
	}
	if s.second != "" {
		_ = out.Set("second", s.second)
	}
	if s.hasFractional {
		_ = out.Set("fractionalSecondDigits", s.fractionalSecond)
	}
	if s.timeZoneName != "" {
		_ = out.Set("timeZoneName", s.timeZoneName)
	}
	return out
}

func (r *Runtime) parseIntlListFormat(args []goja.Value) *intlListFormat {
	var localesValue goja.Value = goja.Undefined()
	var optionsValue goja.Value = goja.Undefined()
	if len(args) >= 1 {
		localesValue = args[0]
	}
	if len(args) >= 2 {
		optionsValue = args[1]
	}
	state := &intlListFormat{
		locale: r.intlResolveLocale(localesValue),
		typ:    "conjunction",
		style:  "standard",
	}
	opts := r.intlOptionsObject(optionsValue)
	state.typ = r.intlEnumOption(opts, "type", []string{"conjunction", "disjunction", "unit"}, "conjunction")
	state.style = r.intlEnumOption(opts, "style", []string{"long", "short", "narrow", "standard"}, "standard")
	return state
}

func (s *intlListFormat) intlListItems(r *Runtime, call goja.FunctionCall) []string {
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Intl.ListFormat format requires an iterable"))
	}
	value := call.Argument(0)
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		panic(r.vm.NewTypeError("Intl.ListFormat format requires an iterable"))
	}
	obj, ok := value.(*goja.Object)
	if !ok {
		panic(r.vm.NewTypeError("Intl.ListFormat format requires an iterable"))
	}
	if exported, ok := obj.Export().([]interface{}); ok {
		items := make([]string, 0, len(exported))
		for _, element := range exported {
			items = append(items, r.vm.ToValue(element).String())
		}
		return items
	}
	lengthValue := obj.Get("length")
	if lengthValue == nil || goja.IsUndefined(lengthValue) || goja.IsNull(lengthValue) {
		panic(r.vm.NewTypeError("Intl.ListFormat format requires an iterable"))
	}
	count := int(lengthValue.ToInteger())
	if count < 0 {
		count = 0
	}
	if count > 100000 {
		panic(r.newRangeError("Intl.ListFormat list is too large"))
	}
	items := make([]string, 0, count)
	for i := 0; i < count; i++ {
		element := obj.Get(strconv.Itoa(i))
		if element == nil || goja.IsUndefined(element) {
			items = append(items, "undefined")
		} else {
			items = append(items, element.String())
		}
	}
	return items
}

func (s *intlListFormat) partsIntlList(r *Runtime, call goja.FunctionCall) []intlPart {
	items := s.intlListItems(r, call)
	if len(items) == 0 {
		return nil
	}
	parts := make([]intlPart, 0, len(items)*2)
	for i, item := range items {
		if i > 0 {
			var separator string
			switch {
			case s.typ == "unit":
				separator = ", "
			case i == len(items)-1 && len(items) == 2:
				if s.typ == "disjunction" {
					separator = " or "
				} else {
					separator = " and "
				}
			case i == len(items)-1:
				if s.typ == "disjunction" {
					separator = ", or "
				} else {
					separator = ", and "
				}
			default:
				separator = ", "
			}
			parts = append(parts, intlPart{typ: "literal", val: separator})
		}
		parts = append(parts, intlPart{typ: "element", val: item})
	}
	return parts
}

func (s *intlListFormat) formatIntlList(r *Runtime, call goja.FunctionCall) string {
	var builder strings.Builder
	for _, part := range s.partsIntlList(r, call) {
		builder.WriteString(part.val)
	}
	return builder.String()
}
