// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/intl/displaynames"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/localetag"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// displayNamesData holds the internal slots of an Intl.DisplayNames object.
type displayNamesData struct {
	locale          string
	style           string
	typ             string
	fallback        string
	languageDisplay string
	names           displaynames.Names
}

// newDisplayNames implements the Intl.DisplayNames constructor.
func newDisplayNames(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	if nt == nil {
		cx.ThrowTypeError("constructor Intl.DisplayNames requires 'new'")
	}
	proto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicIntlDisplayNamesPrototype)
	requested := canonicalizeLocaleList(cx, arg(args, 0))
	// GetOptionsObject, with the options required.
	o := arg(args, 1)
	if !o.IsObject() {
		cx.ThrowTypeError("the options of Intl.DisplayNames must be an object")
	}
	options := o.Object()
	bestFit := localeMatcher(cx, options)
	res := locale.ResolveLocale(cx, requested, defaultLocale(cx), bestFit, nil)
	dn := &displayNamesData{
		style: getStringOption(cx, options, "style", "long", "narrow", "short", "long"),
	}
	typ, ok := getOption(cx, options, "type", "language", "region", "script", "currency", "calendar", "dateTimeField")
	if !ok {
		cx.ThrowTypeError("the type option of Intl.DisplayNames is required")
	}
	dn.typ = typ
	dn.fallback = getStringOption(cx, options, "fallback", "code", "code", "none")
	dn.locale = res.Locale
	languageDisplay := getStringOption(cx, options, "languageDisplay", "dialect", "dialect", "standard")
	if typ == "language" {
		dn.languageDisplay = languageDisplay
	}
	dn.names = displaynames.New(res.DataLocale, dn.style != "long")
	return value.ObjectValue(cx.NewIntlObject(proto, dn))
}

// thisDisplayNames implements RequireInternalSlot for an Intl.DisplayNames.
func thisDisplayNames(cx *engine.ExecutionContext, this value.Value, name string) *displayNamesData {
	dn, ok := value.IntlData(this).(*displayNamesData)
	if !ok {
		cx.ThrowTypeError("Intl.DisplayNames.prototype." + name + " called on an object that is not an Intl.DisplayNames")
	}
	return dn
}

// of implements Intl.DisplayNames.prototype.of after the conversion of code to a String.
func (dn *displayNamesData) of(cx *engine.ExecutionContext, codeVal value.Value) value.Value {
	invalid := func() {
		cx.ThrowRangeError(cx.DisplayString(codeVal) + " is not a valid code for the type " + dn.typ)
	}
	var limit int
	switch dn.typ {
	case "region", "currency":
		limit = 3
	case "script":
		limit = 4
	case "dateTimeField":
		limit = len("timeZoneName")
	}
	code, ok := wtf8.ASCIIString(cx, codeVal.String(), limit)
	if !ok {
		invalid()
	}
	var name string
	switch dn.typ {
	case "language":
		t, valid := locale.Parse(cx, code)
		if !valid || t.HasUnicode || t.HasTransformed || len(t.Others) > 0 || t.PrivateUse != "" {
			invalid()
		}
		ct := t.Canonicalize(cx)
		checkStringLength(cx, ct.StringLen(cx))
		code = ct.String(cx)
		name, ok = dn.names.Language(ct.LanguageID, dn.languageDisplay == "dialect")
	case "region":
		if len(code) != 2 && len(code) != 3 || !localetag.IsRegionSubtag(strings.ToLower(code)) {
			invalid()
		}
		code = strings.ToUpper(code)
		name, ok = dn.names.Region(code)
	case "script":
		if len(code) != 4 || !localetag.IsScriptSubtag(strings.ToLower(code)) {
			invalid()
		}
		code = strings.ToUpper(code[:1]) + strings.ToLower(code[1:])
		name, ok = dn.names.Script(code)
	case "calendar":
		c, okASCII := asciiLower(cx, code)
		if !okASCII || !localetag.IsType(cx, c) {
			invalid()
		}
		code = c
		name, ok = dn.names.Calendar(code)
	case "dateTimeField":
		if !displaynames.IsDateTimeField(code) {
			invalid()
		}
		name, ok = dn.names.DateTimeField(code, dn.style)
	case "currency":
		if !isWellFormedCurrencyCode(code) {
			invalid()
		}
		code = strings.ToUpper(code)
		name, ok = dn.names.Currency(code)
	}
	switch {
	case ok:
		return newString(cx, name)
	case dn.fallback == "code":
		if wtf8.Equal(cx, wtf8.String(code), codeVal.String()) {
			return cx.CopyString(codeVal)
		}
		return newString(cx, code)
	}
	return value.Undefined
}

var (
	nativeNewDisplayNames             = engine.RegisterNative(newDisplayNames)
	nativeDisplayNamesOf              = engine.RegisterNative(displayNamesOf)
	nativeDisplayNamesResolvedOptions = engine.RegisterNative(displayNamesResolvedOptions)
)

// initDisplayNames defines Intl.DisplayNames.
func initDisplayNames(cx *engine.ExecutionContext, ns *value.Object) {
	ctor, proto := constructor(cx, ns, "DisplayNames", 2, value.IntrinsicIntlDisplayNamesPrototype, nativeNewDisplayNames)

	method(cx, ctor, "supportedLocalesOf", 1, nativeSupportedLocalesOf)
	method(cx, proto, "of", 1, nativeDisplayNamesOf)
	method(cx, proto, "resolvedOptions", 0, nativeDisplayNamesResolvedOptions)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Intl.DisplayNames"), value.FlagConfigurable)
}

func displayNamesOf(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	dn := thisDisplayNames(cx, this, "of")
	codeVal := cx.ToStringValue(arg(args, 0))
	return dn.of(cx, codeVal)
}

func displayNamesResolvedOptions(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	dn := thisDisplayNames(cx, this, "resolvedOptions")
	return resolvedOptions(cx, "locale", dn.locale, "style", dn.style, "type", dn.typ, "fallback", dn.fallback, "languageDisplay", dn.languageDisplay)
}
