// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/intl/collate"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// collatorData holds the internal slots of an Intl.Collator object.
type collatorData struct {
	locale            string
	usage             string
	sensitivity       string
	ignorePunctuation bool
	collation         string
	numeric           bool
	caseFirst         string

	c            *collate.Collator
	boundCompare *value.Object
}

// compare implements CompareStrings.
func (cd *collatorData) compare(cx *engine.ExecutionContext, x, y wtf8.String) int {
	return cd.c.Compare(cx, x, y)
}

// sortCollationTypes returns the sort collations supported by l, with the default first.
func sortCollationTypes(l string) []string {
	t, ok := locale.Parse(nil, l)
	if !ok {
		return []string{""}
	}
	return append([]string{""}, locale.CollationsOf(nil, t)...)
}

// createCollator implements the steps of the Intl.Collator constructor after the prototype.
// When shared is true, the returned collatorData may be shared across calls and must not have
// per-instance state such as boundCompare populated.
func createCollator(cx *engine.ExecutionContext, locales, opts value.Value, shared bool) *collatorData {
	requested := canonicalizeLocaleList(cx, locales)
	options := optionsObject(cx, opts)
	usage := getStringOption(cx, options, "usage", "sort", "sort", "search")
	bestFit := localeMatcher(cx, options)
	co, hasCo := typeOption(cx, options, "collation")
	var kn string
	hasKn := false
	if v := getOptionValue(cx, options, "numeric"); !v.IsUndefined() {
		kn, hasKn = "false", true
		if value.ToBoolean(v) {
			kn = "true"
		}
	}
	kf, hasKf := getOption(cx, options, "caseFirst", "upper", "lower", "false")
	sensitivity := getStringOption(cx, options, "sensitivity", "variant", "base", "accent", "case", "variant")
	var ignorePunct, hasIgnorePunct bool
	if v := getOptionValue(cx, options, "ignorePunctuation"); !v.IsUndefined() {
		ignorePunct = value.ToBoolean(v)
		hasIgnorePunct = true
	}
	defLocale := defaultLocale(cx)

	var cacheKey collatorCacheKey
	cacheable := len(requested) <= 1 && len(co) <= maxCachedCollationLen
	if cacheable {
		var req0 string
		if len(requested) == 1 {
			if len(requested[0]) > maxCachedLocaleLen {
				cacheable = false
			} else {
				req0 = requested[0]
			}
		}
		if cacheable {
			cacheKey = collatorCacheKey{
				defaultLocale:  defLocale,
				requested:      req0,
				usage:          usage,
				bestFit:        bestFit,
				co:             co,
				hasCo:          hasCo,
				kn:             kn,
				hasKn:          hasKn,
				kf:             kf,
				hasKf:          hasKf,
				sensitivity:    sensitivity,
				hasIgnorePunct: hasIgnorePunct,
				ignorePunct:    ignorePunct,
			}
			cache := getRealmLocaleCache(cx)
			if cached := cache.collators[cacheKey]; cached != nil {
				if shared {
					return cached
				}
				cp := *cached
				cp.boundCompare = nil
				return &cp
			}
		}
	}

	resolvedTyp := "standard"
	coValues := sortCollationTypes
	if usage == "search" {
		resolvedTyp = "search"
		coValues = func(string) []string { return []string{""} }
	}
	res := locale.ResolveLocale(cx, requested, defLocale, bestFit, []locale.ExtensionKey{
		{
			Key:       "co",
			Option:    co,
			HasOption: hasCo,
			Values:    coValues,
		},
		{
			Key:       "kf",
			Option:    kf,
			HasOption: hasKf,
			ValuesWithResolved: func(l string, resolved []string) []string {
				if usage != "search" && resolved[0] != "" {
					resolvedTyp = resolved[0]
				}
				d, _ := collate.Defaults(locale.DataLocale(l), resolvedTyp)
				vs := []string{d}
				for _, v := range []string{"false", "lower", "upper"} {
					if v != d {
						vs = append(vs, v)
					}
				}
				return vs
			},
		},
		{
			Key:       "kn",
			Option:    kn,
			HasOption: hasKn,
			Values: func(string) []string {
				return []string{"false", "true"}
			},
		},
	})
	cd := &collatorData{
		locale:      res.Locale,
		usage:       usage,
		sensitivity: sensitivity,
		collation:   res.Values[0],
		caseFirst:   res.Values[1],
		numeric:     res.Values[2] == "true",
	}
	if cd.collation == "" {
		cd.collation = "default"
	}
	dataLocale := res.DataLocale
	if hasIgnorePunct {
		cd.ignorePunctuation = ignorePunct
	} else {
		_, cd.ignorePunctuation = collate.Defaults(dataLocale, resolvedTyp)
	}

	o := collate.Options{
		CaseFirst:         cd.caseFirst,
		Numeric:           cd.numeric,
		IgnorePunctuation: cd.ignorePunctuation,
	}
	switch cd.sensitivity {
	case "base":
		o.Strength = 1
	case "accent":
		o.Strength = 2
	case "case":
		o.Strength = 1
		o.CaseLevel = true
	case "variant":
		o.Strength = 3
	}
	cd.c = collate.New(dataLocale, resolvedTyp, o)
	if cacheable {
		cache := getRealmLocaleCache(cx)
		if cache.collators == nil {
			cache.collators = make(map[collatorCacheKey]*collatorData)
		} else if len(cache.collators) >= maxCachedCollators {
			clear(cache.collators)
		}
		cached := *cd
		cached.boundCompare = nil
		cacheKey.requested = strings.Clone(cacheKey.requested)
		cacheKey.co = strings.Clone(cacheKey.co)
		cache.collators[cacheKey] = &cached
	}
	return cd
}

// newCollator implements the Intl.Collator constructor.
func newCollator(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	nt := cx.GetNewTarget()
	proto := cx.GetPrototypeFromConstructor(nt, value.IntrinsicIntlCollatorPrototype)
	cd := createCollator(cx, arg(args, 0), arg(args, 1), false)
	return value.ObjectValue(cx.NewIntlObject(proto, cd))
}

// thisCollator implements RequireInternalSlot for an Intl.Collator.
func thisCollator(cx *engine.ExecutionContext, this value.Value, name string) *collatorData {
	cd, ok := value.IntlData(this).(*collatorData)
	if !ok {
		cx.ThrowTypeError("Intl.Collator.prototype." + name + " called on an object that is not an Intl.Collator")
	}
	return cd
}

// collatorCompare is the code of the collator compare functions. Their state is a *collatorData.
func collatorCompare(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cd := cx.ActiveNativeState().(*collatorData)
	x := cx.ToString(arg(args, 0))
	y := cx.ToString(arg(args, 1))
	return value.Number(float64(cd.compare(cx, x, y)))
}

var (
	nativeNewCollator             = engine.RegisterNative(newCollator)
	nativeSupportedLocalesOf      = engine.RegisterNative(supportedLocalesOf)
	nativeCollatorCompareGetter   = engine.RegisterNative(collatorCompareGetter)
	nativeCollatorResolvedOptions = engine.RegisterNative(collatorResolvedOptions)
)

// initCollator defines Intl.Collator.
func initCollator(cx *engine.ExecutionContext, ns *value.Object) {
	ctor, proto := constructor(cx, ns, "Collator", 0, value.IntrinsicIntlCollatorPrototype, nativeNewCollator)

	method(cx, ctor, "supportedLocalesOf", 1, nativeSupportedLocalesOf)
	getter(cx, proto, "compare", nativeCollatorCompareGetter)
	method(cx, proto, "resolvedOptions", 0, nativeCollatorResolvedOptions)
	cx.Define(proto, cx.WellKnownSymbol(value.SymbolToStringTag), cx.SharedString("Intl.Collator"), value.FlagConfigurable)
}

var nativeCollatorCompare = engine.RegisterNative(collatorCompare)

func collatorCompareGetter(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cd := thisCollator(cx, this, "compare")
	if cd.boundCompare == nil {
		cd.boundCompare = cx.NewNativeWithState("", 2, nativeCollatorCompare, cd)
	}
	return value.ObjectValue(cd.boundCompare)
}

func collatorResolvedOptions(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cd := thisCollator(cx, this, "resolvedOptions")
	out := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	set := func(name string, v value.Value) {
		cx.CreateDataPropertyOrThrow(out, value.NamedKey(cx.Intern(wtf8.String(name))), v)
	}
	set("locale", cx.NewString(wtf8.String(cd.locale)))
	set("usage", cx.NewString(wtf8.String(cd.usage)))
	set("sensitivity", cx.NewString(wtf8.String(cd.sensitivity)))
	set("ignorePunctuation", value.Bool(cd.ignorePunctuation))
	set("collation", cx.NewString(wtf8.String(cd.collation)))
	set("numeric", value.Bool(cd.numeric))
	set("caseFirst", cx.NewString(wtf8.String(cd.caseFirst)))
	return value.ObjectValue(out)
}
