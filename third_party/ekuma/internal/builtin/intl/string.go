// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/unorm"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xstrings"
)

// localeCompareState is the state of String.prototype.localeCompare.
type localeCompareState struct {
	// collator is for calls without locales and options, created for the default locale
	// stored in locale.
	collator *collatorData
	locale   string

	// lastCollator caches the most recent call with a string locale and undefined options.
	lastCollator      *collatorData
	lastDefaultLocale string
	lastLocale        wtf8.String
}

// defaultCollator returns the collator for calls without locales and options.
func (st *localeCompareState) defaultCollator(cx *engine.ExecutionContext) *collatorData {
	if l := defaultLocale(cx); st.collator == nil || st.locale != l {
		st.collator = createCollator(cx, value.Undefined, value.Undefined, true)
		st.locale = l
	}
	return st.collator
}

// stringLocaleCollator returns the collator for a string locale argument and undefined options.
func (st *localeCompareState) stringLocaleCollator(cx *engine.ExecutionContext, locales value.Value) *collatorData {
	loc := locales.String()
	defLoc := defaultLocale(cx)
	if st.lastCollator != nil && st.lastDefaultLocale == defLoc && st.lastLocale == loc {
		return st.lastCollator
	}
	cd := createCollator(cx, locales, value.Undefined, true)
	if len(loc) <= maxCachedLocaleLen {
		st.lastCollator = cd
		st.lastDefaultLocale = defLoc
		st.lastLocale = cloneCacheLocale(cx, loc)
	}
	return cd
}

// localeCaseState is the state of String.prototype.toLocaleUpperCase and toLocaleLowerCase.
type localeCaseState struct {
	base          *value.Object
	defaultLocale string
	hasLocale     bool
	locale        wtf8.String
	lang          string
	valid         bool
}

var nativeStringLocaleCompare = engine.RegisterNative(stringLocaleCompare)

// InitStringLocale installs the ECMA-402 String.prototype locale methods on proto.
func InitStringLocale(cx *engine.ExecutionContext, proto, baseUpper, baseLower *value.Object) {
	f := cx.NewNativeWithState("localeCompare", 1, nativeStringLocaleCompare, &localeCompareState{})
	cx.Define(proto, cx.InternUnpolled("localeCompare"), value.ObjectValue(f), value.FlagsHidden)
	define := func(name string, fn value.Native, base *value.Object) {
		key := cx.InternUnpolled(wtf8.String(name))
		// The state holds the base method and a one-entry case-language cache.
		st := &localeCaseState{
			base: base,
		}
		wrapped := cx.NewNativeWithState(wtf8.String(name), 0, fn, st)
		cx.Define(proto, key, value.ObjectValue(wrapped), value.FlagsHidden)
	}
	define("toLocaleUpperCase", nativeStringToLocaleUpperCase, baseUpper)
	define("toLocaleLowerCase", nativeStringToLocaleLowerCase, baseLower)
}

func stringLocaleCompare(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if this.IsNullish() {
		cx.ThrowTypeError("String.prototype.localeCompare called on null or undefined")
	}
	s := cx.ToString(this)
	that := cx.ToString(arg(args, 0))
	locales, options := arg(args, 1), arg(args, 2)
	var cd *collatorData
	if options.IsUndefined() {
		if locales.IsUndefined() {
			cd = cx.ActiveNativeState().(*localeCompareState).defaultCollator(cx)
		} else if locales.IsString() {
			cd = cx.ActiveNativeState().(*localeCompareState).stringLocaleCollator(cx, locales)
		} else {
			cd = createCollator(cx, locales, options, true)
		}
	} else {
		cd = createCollator(cx, locales, options, true)
	}
	return value.Number(float64(cd.compare(cx, s, that)))
}

// caseLocales are the languages that have language-sensitive case mappings.
var caseLocales = []string{"az", "el", "hy", "lt", "tr"}

var (
	nativeStringToLocaleUpperCase = engine.RegisterNative(stringLocaleCaseNative("toLocaleUpperCase", true))
	nativeStringToLocaleLowerCase = engine.RegisterNative(stringLocaleCaseNative("toLocaleLowerCase", false))
)

// stringLocaleCaseNative returns the method name of String.prototype, which maps a string to
// uppercase with upper and to lowercase otherwise.
//
//go:noinline
func stringLocaleCaseNative(name string, upper bool) engine.NativeFunc {
	return func(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
		if this.IsNullish() {
			cx.ThrowTypeError("String.prototype." + name + " called on null or undefined")
		}
		value := cx.ToStringValue(this)
		// TransformCase.
		locArg := arg(args, 0)
		var lang string
		if locArg.IsUndefined() || locArg.IsString() {
			st := cx.ActiveNativeState().(*localeCaseState)
			hasLoc := locArg.IsString()
			var loc wtf8.String
			if hasLoc {
				loc = locArg.String()
			}
			defLoc := defaultLocale(cx)
			if st.valid && st.defaultLocale == defLoc && st.hasLocale == hasLoc && st.locale == loc {
				lang = st.lang
			} else {
				requested := canonicalizeLocaleList(cx, locArg)
				var tag string
				if len(requested) > 0 {
					tag = requested[0]
				} else {
					tag = defLoc
				}
				if t, ok := locale.Parse(cx, tag); ok && slices.Contains(caseLocales, t.Language) {
					lang = t.Language
				}
				if len(loc) <= maxCachedLocaleLen {
					st.defaultLocale = defLoc
					st.hasLocale = hasLoc
					st.locale = cloneCacheLocale(cx, loc)
					st.lang = lang
					st.valid = true
				}
			}
		} else {
			requested := canonicalizeLocaleList(cx, locArg)
			var tag string
			if len(requested) > 0 {
				tag = requested[0]
			} else {
				tag = defaultLocale(cx)
			}
			if t, ok := locale.Parse(cx, tag); ok && slices.Contains(caseLocales, t.Language) {
				lang = t.Language
			}
		}
		if lang == "" || !upper && (lang == "el" || lang == "hy") {
			if mapped, ok := cx.MapASCII(value, upper); ok {
				return mapped
			}
			return cx.Call(baseCaseMethod(cx), value)
		}
		mapped, ok := wtf8.MapWellFormedLimited(cx, value.String(), maxStringLength, func(_ poll.Poller, s string, rem int) (string, bool) {
			m := caseMapper{
				src:   s,
				upper: upper,
				limit: rem,
			}
			if lang == "el" {
				greekUpper(cx, &m)
			} else {
				m.mapLocale(cx, lang)
			}
			m.writeDefault(cx, len(s))
			return m.out.String(), true
		})
		if !ok {
			cx.ThrowRangeError("invalid string length")
		}
		return cx.NewString(mapped)
	}
}

// baseCaseMethod returns the method of the base that the active case mapping method replaces.
func baseCaseMethod(cx *engine.ExecutionContext) *value.Object {
	return cx.ActiveNativeState().(*localeCaseState).base
}

const pollRunes = 1 << 14

// caseMapper writes the final casing of one well-formed run. The original
// run supplies the Final_Sigma context across chunks and tailored letters.
type caseMapper struct {
	src   string
	upper bool
	limit int
	start int
	out   strings.Builder
}

func (m *caseMapper) write(cx *engine.ExecutionContext, s string) {
	if len(s) > m.limit-m.out.Len() {
		cx.ThrowRangeError("invalid string length")
	}
	m.out.WriteString(s)
}

func (m *caseMapper) writeDefault(cx *engine.ExecutionContext, end int) {
	for m.start < end {
		stop := m.start + wtf8.ChunkEnd(m.src[m.start:end], poll.Interval)
		var part string
		if m.upper {
			part = xstrings.ToUpperCase(cx, m.src[m.start:stop])
		} else {
			part = xstrings.ToLowerCase(cx, m.src, m.start, stop)
		}
		m.write(cx, part)
		m.start = stop
		if stop < end {
			cx.Poll()
		}
	}
}

func (m *caseMapper) mapLocale(cx *engine.ExecutionContext, lang string) {
	var afterI, afterSoftDotted bool
	var pace poll.Pacer
	for i, r := range m.src {
		pace.Step(cx)
		var replacement string
		switch {
		case lang == "hy":
			if r != 'և' {
				continue
			}
			replacement = "ԵՎ"
		case lang == "lt" && m.upper:
			remove := r == '\u0307' && afterSoftDotted
			switch unorm.CombiningClass(r) {
			case 0:
				afterSoftDotted = unicode.Is(unicode.Soft_Dotted, r)
			case 230:
				afterSoftDotted = false
			}
			if !remove {
				continue
			}
		case lang == "lt":
			switch r {
			case 'I', 'J', 'Į':
				if !moreAbove(cx, m.src[i+utf8.RuneLen(r):]) {
					continue
				}
				replacement = string(unicode.ToLower(r)) + "\u0307"
			case 'Ì':
				replacement = "i\u0307\u0300"
			case 'Í':
				replacement = "i\u0307\u0301"
			case 'Ĩ':
				replacement = "i\u0307\u0303"
			default:
				continue
			}
		case m.upper: // Turkish and Azerbaijani.
			if r != 'i' {
				continue
			}
			replacement = "İ"
		default:
			remove := r == '\u0307' && afterI
			switch unorm.CombiningClass(r) {
			case 0:
				afterI = r == 'I'
			case 230:
				afterI = false
			}
			switch {
			case r == 'İ':
				replacement = "i"
			case r == 'I' && !beforeDot(cx, m.src[i+1:]):
				replacement = "ı"
			case !remove:
				continue
			}
		}
		m.writeDefault(cx, i)
		m.write(cx, replacement)
		m.start = i + utf8.RuneLen(r)
	}
}

// moreAbove reports whether s starts with combining marks that include one of the combining
// class Above (230).
func moreAbove(poller poll.Poller, s string) bool {
	var k int
	for _, r := range s {
		if k++; poller != nil && k%pollRunes == 0 {
			poller.Poll()
		}
		switch unorm.CombiningClass(r) {
		case 0:
			return false
		case 230:
			return true
		}
	}
	return false
}

// beforeDot reports whether s starts with combining marks that include U+0307 COMBINING DOT
// ABOVE before any other of the combining class Above (230).
func beforeDot(poller poll.Poller, s string) bool {
	var k int
	for _, r := range s {
		if k++; poller != nil && k%pollRunes == 0 {
			poller.Poll()
		}
		if r == '\u0307' {
			return true
		}
		switch unorm.CombiningClass(r) {
		case 0, 230:
			return false
		}
	}
	return false
}
