// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package number

import (
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/cache"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/intl/plural"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/unicode/cldr"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Options holds the resolved options of an Intl.NumberFormat.
type Options struct {
	// Locale is the CLDR locale whose data is used.
	Locale locale.CLDR
	// NumberingSystem is the numbering system, one with digits.
	NumberingSystem string
	// Style is "decimal", "percent", "currency" or "unit".
	Style string
	// Currency is the currency code in upper case for the style "currency".
	Currency string
	// CurrencyDisplay is "code", "symbol", "narrowSymbol" or "name".
	CurrencyDisplay string
	// CurrencySign is "standard" or "accounting".
	CurrencySign string
	// Unit is the unit identifier for the style "unit".
	Unit string
	// UnitDisplay is "short", "narrow" or "long".
	UnitDisplay string
	// Notation is "standard", "scientific", "engineering" or "compact".
	Notation string
	// CompactDisplay is "short" or "long".
	CompactDisplay string
	// UseGrouping is "always", "auto", "min2", or empty for no grouping.
	UseGrouping string
	// SignDisplay is "auto", "never", "always", "exceptZero" or "negative".
	SignDisplay string
	Digits
}

// Part is a part of a formatted number.
type Part struct {
	Type  string
	Value string
}

// Formatter formats numbers as an Intl.NumberFormat does.
type Formatter struct {
	o *Options
	d *localeData
	// pluralLocale is the CLDR locale for plural rules.
	pluralLocale locale.CLDR

	decimal, group, minus, plus, percent, approximately, exponential, infinity, nan string
	digits                                                                          []string
	minGrouping                                                                     int
	// standard is the pattern of the style for standard notation.
	standard *pattern
	// compact holds the compact patterns, when the notation is compact.
	compact *compact
	// currency is the currency string for the style "currency" with a currency display other
	// than "name".
	currency string
	// currencySpaceBefore and currencySpaceAfter cache CLDR "B" and "b" currency spacing.
	currencySpaceBefore, currencySpaceAfter string
	// compactPatterns caches parsed compact patterns (after applying standard affixes).
	compactPatterns map[string]*pattern
}

type formatterKey struct {
	locale          locale.CLDR
	numberingSystem string
	style           string
	currency        string
	currencyDisplay string
	currencySign    string
	notation        string
	compactDisplay  string
	useGrouping     string
}

const maxNumberFormatterCache = 128

var numberFormatterCache = cache.TwoGen[formatterKey, Formatter]{
	Max: maxNumberFormatterCache,
}

func lookupNumberFormatterCache(k formatterKey) (Formatter, bool) {
	return numberFormatterCache.Get(k)
}

func storeNumberFormatterCache(k formatterKey, f Formatter) Formatter {
	return numberFormatterCache.Store(k, f)
}

// NewFormatter returns a formatter with the options o.
func NewFormatter(o *Options) *Formatter {
	k := formatterKey{
		locale:          o.Locale,
		numberingSystem: o.NumberingSystem,
		style:           o.Style,
		currency:        o.Currency,
		currencyDisplay: o.CurrencyDisplay,
		currencySign:    o.CurrencySign,
		notation:        o.Notation,
		compactDisplay:  o.CompactDisplay,
		useGrouping:     o.UseGrouping,
	}
	if tmpl, ok := lookupNumberFormatterCache(k); ok {
		tmpl.o = o
		return &tmpl
	}
	k = formatterKey{
		locale:          locale.CLDR(strings.Clone(string(o.Locale))),
		numberingSystem: strings.Clone(o.NumberingSystem),
		style:           strings.Clone(o.Style),
		currency:        strings.Clone(o.Currency),
		currencyDisplay: strings.Clone(o.CurrencyDisplay),
		currencySign:    strings.Clone(o.CurrencySign),
		notation:        strings.Clone(o.Notation),
		compactDisplay:  strings.Clone(o.CompactDisplay),
		useGrouping:     strings.Clone(o.UseGrouping),
	}
	d := newLocaleData(k.locale, k.numberingSystem)
	f := Formatter{
		d:             d,
		pluralLocale:  d.chain[0],
		decimal:       d.number("d"),
		group:         d.number("g"),
		minus:         d.number("-"),
		plus:          d.number("+"),
		percent:       d.number("p"),
		approximately: d.number("~"),
		exponential:   d.number("e"),
		infinity:      d.number("i"),
		nan:           d.number("n"),
	}
	if o.Style == "currency" {
		f.decimal = d.currencySymbol(o.Currency, "d")
		f.group = d.currencySymbol(o.Currency, "g")
	}
	f.digits = DigitsOf(o.NumberingSystem)
	switch o.UseGrouping {
	case "always":
		f.minGrouping = 1
	case "auto":
		f.minGrouping = d.minimumGroupingDigits()
		if o.Notation == "compact" {
			f.minGrouping = max(2, f.minGrouping)
		}
	case "min2":
		f.minGrouping = max(2, d.minimumGroupingDigits())
	}
	var p string
	switch {
	case o.Style == "percent":
		p = d.number("P")
	case o.Style == "currency" && o.CurrencyDisplay != "name":
		// The locale's own pattern of the currency replaces both standard and accounting
		// patterns.
		if cp, ok := d.lookup(cldr.CurrencyData, o.Currency+"p"); ok {
			p = cp
		} else if o.CurrencySign == "accounting" {
			p = d.number("A")
		} else {
			p = d.number("C")
		}
	default:
		p = d.number("D")
	}
	f.standard = parsePattern(p)
	if o.Style == "currency" {
		f.currencySpaceBefore = d.number("B")
		f.currencySpaceAfter = d.number("b")
		switch o.CurrencyDisplay {
		case "code":
			f.currency = k.currency
		case "symbol", "narrowSymbol":
			f.currency = k.currency
			if s, ok := d.lookup(cldr.CurrencyData, k.currency+"s"); ok {
				f.currency = s
			}
			if o.CurrencyDisplay == "narrowSymbol" {
				if s, ok := d.lookup(cldr.CurrencyData, k.currency+"n"); ok {
					f.currency = s
				}
			}
		}
	}
	if o.Notation == "compact" {
		kind := "s"
		switch {
		case o.Style == "currency" && o.CurrencyDisplay != "name":
			// CLDR has compact currency patterns only in the short form.
			kind = "c"
		case o.CompactDisplay == "long":
			kind = "l"
		}
		c := d.compactOf(kind)
		f.compact = &c
	}
	f = storeNumberFormatterCache(k, f)
	f.o = o
	return &f
}

type middleKey struct {
	sign          signType
	compactExp    int
	approximately bool
}

// formatted is a number formatted into the layers that a range collapses separately.
type formatted struct {
	// number are the parts of the number with its notation.
	number []Part
	// exponent are the parts of the exponent of scientific notation.
	exponent []Part
	// middle is the affix of the pattern: signs, currency, percent and compact symbols.
	middlePrefix, middleSuffix []Part
	// middleKey identifies the affix of the pattern regardless of plural forms.
	middleKey middleKey
	// compactMag and compactExp are the magnitude and divisor exponent of the compact
	// pattern, or -1.
	compactMag int
	compactExp int
	sign       signType
	// outer is the unit or the currency name around the number.
	outerPrefix, outerSuffix []Part
	hasOuter                 bool
	// tooLarge reports that formatting exceeded the configured byte or part limit.
	tooLarge bool
	// omitsNumber reports whether the pattern of the unit or the currency name has no
	// placeholder for the number, as the Arabic "سنة" for one year.
	omitsNumber bool
	// pluralString and pluralExponent select the plural form of the unit or currency name.
	pluralString   string
	pluralExponent int
	// compactString selects the plural form of the compact pattern.
	compactString string
}

// signOf returns the sign that the pattern shows for x, a rounded value.
func (f *Formatter) signOf(x Decimal) signType {
	negNonZero := x.neg && !x.nan && (x.inf || x.digits != "")
	posNonZero := !x.neg && !x.nan && (x.inf || x.digits != "")
	negZero := x.neg && x.isZero()
	switch f.o.SignDisplay {
	case "never":
		return signNone
	case "always":
		if x.neg && !x.nan {
			return signMinus
		}
		return signPlus
	case "exceptZero":
		switch {
		case posNonZero:
			return signPlus
		case negNonZero:
			return signMinus
		}
		return signNone
	case "negative":
		if negNonZero {
			return signMinus
		}
		return signNone
	}
	if negNonZero || negZero {
		return signMinus
	}
	return signNone
}

// computeExponent implements ComputeExponent for the finite x. It also returns the magnitude
// of the compact pattern, or -1, and when the exponent did not change after rounding, the
// already-formatted digits and rounded value.
func (f *Formatter) computeExponent(poller poll.Poller, x Decimal) (exp, pmag int, digits wtf8.BackedString, rounded Decimal, hasFormatted bool) {
	if f.o.Notation == "standard" || x.isZero() {
		return 0, -1, wtf8.BackedString{}, Decimal{}, false
	}
	mag := x.magnitude()
	exp, pmag = f.exponentForMagnitude(mag)
	digits, rounded = f.o.Digits.formatToString(poller, x.scale(-exp))
	if rounded.isZero() || rounded.magnitude() == mag-exp {
		return exp, pmag, digits, rounded, true
	}
	exp, pmag = f.exponentForMagnitude(mag + 1)
	return exp, pmag, wtf8.BackedString{}, Decimal{}, false
}

// exponentForMagnitude implements ComputeExponentForMagnitude.
func (f *Formatter) exponentForMagnitude(mag int) (int, int) {
	switch f.o.Notation {
	case "scientific":
		return mag, -1
	case "engineering":
		e := mag / 3
		if mag < 0 && mag%3 != 0 {
			e--
		}
		return e * 3, -1
	case "compact":
		return f.compact.exponentForMagnitude(mag)
	}
	return 0, -1
}

// format formats x into its layers. approximately adds the approximately sign. joined makes
// the integer digits and their group separators one part, for a formatted string. maxBytes and
// maxParts bound the formatted output. poller, which may be nil, is called now and then during a
// long number.
func (f *Formatter) format(poller poll.Poller, x Decimal, approximately, joined bool, maxBytes, maxParts int) *formatted {
	r := &formatted{
		compactMag: -1,
		compactExp: -1,
	}
	if maxBytes <= 0 || maxParts <= 0 {
		r.tooLarge = true
		return r
	}
	rounded := x
	var digits wtf8.BackedString
	switch {
	case x.nan:
		r.number = []Part{{
			Type:  "nan",
			Value: f.nan,
		}}
		r.compactString = "0"
		// Not-a-number has the pattern of positive zero.
		rounded = Decimal{}
	case x.inf:
		r.number = []Part{{
			Type:  "infinity",
			Value: f.infinity,
		}}
		r.compactString = "0"
	default:
		if f.o.Style == "percent" {
			x = x.scale(2)
		}
		exp, pmag, fmtDigits, fmtRounded, hasFormatted := f.computeExponent(poller, x)
		if hasFormatted {
			digits, rounded = fmtDigits, fmtRounded
		} else {
			digits, rounded = f.o.Digits.formatToString(poller, x.scale(-exp))
		}
		r.compactString = digits.Str
		r.pluralString = digits.Str
		if f.o.Notation == "compact" {
			if !rounded.isZero() {
				r.pluralExponent = exp
			}
			r.compactMag = pmag
			if pmag >= 0 {
				r.compactExp = exp
			}
		}
		if f.o.Notation == "scientific" || f.o.Notation == "engineering" {
			r.exponent = f.exponentParts(exp)
			if f.hasOuter() && !rounded.isZero() {
				// The plural form is that of the number that the notation stands for.
				r.pluralString = shiftPointForPlural(digits.Str, exp)
			}
		}
	}
	r.sign = f.signOf(rounded)
	var compactPattern string
	if r.compactMag >= 0 {
		var ok bool
		compactPattern, ok = f.compact.exactPattern(r.compactMag, rounded)
		if !ok {
			compactPattern, _ = f.compact.pattern(r.compactMag, f.pluralOf(poller, r.compactString, 0))
		}
	}
	if hasNumber := f.setMiddle(r, approximately, compactPattern); hasNumber && digits.Str != "" {
		var ok bool
		r.number, ok = f.digitParts(poller, digits, joined, maxBytes, maxParts)
		if !ok {
			r.tooLarge = true
			return r
		}
	}
	f.setOuter(poller, r, "")
	return r
}

// pluralOf returns the plural category of the formatted number s with the compact exponent
// e. An empty s, as for not-a-number and infinity, is of the category "other".
func (f *Formatter) pluralOf(poller poll.Poller, s string, e int) string {
	if s == "" {
		return "other"
	}
	if e > 0 {
		// The operands are those of the number that the compact notation stands for.
		s = shiftPointForPlural(s, e)
	}
	return plural.Select(poller, f.pluralLocale, false, s, e)
}

// pluralShiftZeros caps trailing zeros appended when shifting a decimal string for CLDR plural
// rule selection. With at least 20 trailing zeros after a non-zero prefix, the integer part
// exceeds plural's 18-digit huge-number threshold and is divisible by every CLDR plural modulus
// (powers of 10 up to 1000000), preserving exact plural semantics in O(1) time and memory.
const pluralShiftZeros = "00000000000000000000"

// isZeroDecimal reports whether the ASCII decimal string s represents zero.
func isZeroDecimal(s string) bool {
	for i := range len(s) {
		if c := s[i]; c != '0' && c != '.' {
			return false
		}
	}
	return true
}

// shiftPointForPlural returns a decimal string with the same CLDR plural operands as s
// multiplied by 10**e, capping trailing zeros to avoid unbounded allocation on huge exponents.
func shiftPointForPlural(s string, e int) string {
	if e == 0 || isZeroDecimal(s) {
		return s
	}
	i, frac, _ := strings.Cut(s, ".")
	if e > 0 {
		n := min(e, len(frac))
		zeros := min(e-n, len(pluralShiftZeros))
		i += frac[:n] + pluralShiftZeros[:zeros]
		if frac = frac[n:]; frac != "" {
			return i + "." + frac
		}
		return i
	}
	n := min(-e, len(i))
	frac = strings.Repeat("0", -e-n) + i[len(i)-n:] + frac
	if i = i[:len(i)-n]; i == "" {
		i = "0"
	}
	return i + "." + frac
}

// setMiddle sets the pattern affixes and reports whether the pattern has a number placeholder.
func (f *Formatter) setMiddle(r *formatted, approximately bool, compactPattern string) bool {
	p := f.standard
	useCompact := compactPattern != "" && !isOnlyZeros(compactPattern)
	if useCompact {
		if cached, ok := f.compactPatterns[compactPattern]; ok {
			p = cached
		} else {
			p = parsePattern(compactPattern)
			switch {
			case f.o.Style == "currency" && f.o.CurrencyDisplay != "name" && !p.positive.has(tokenCurrency):
				p = f.withStandardAffix(p, tokenCurrency)
			case f.o.Style == "percent" && !p.positive.has(tokenPercent):
				p = f.withStandardAffix(p, tokenPercent)
			}
			if f.compactPatterns == nil {
				f.compactPatterns = map[string]*pattern{}
			}
			f.compactPatterns[compactPattern] = p
		}
	}
	r.middlePrefix = f.affixParts(p.affix(true, r.sign, approximately), useCompact)
	r.middleSuffix = f.affixParts(p.affix(false, r.sign, approximately), useCompact)
	r.middleKey = middleKey{
		sign:          r.sign,
		compactExp:    r.compactExp,
		approximately: approximately,
	}
	return p.hasNumber
}

// withStandardAffix adds the tokens of the kind of the standard pattern, with its literals,
// to the compact pattern cp.
func (f *Formatter) withStandardAffix(cp *pattern, kind tokenKind) *pattern {
	out := *cp
	if f.standard.positive.has(kind) {
		out.positive = withAffixOf(out.positive, f.standard.positive, kind)
		if out.hasNegative {
			out.negative = withAffixOf(out.negative, f.standard.positive, kind)
		}
	}
	return &out
}

// withAffixOf returns the subpattern s with the tokens of the kind and the literals of the
// subpattern std appended to its prefix and its suffix.
func withAffixOf(s, std subpattern, kind tokenKind) subpattern {
	for _, t := range std.prefix {
		if t.kind == kind || t.kind == tokenLiteral {
			s.prefix = append(s.prefix[:len(s.prefix):len(s.prefix)], t)
		}
	}
	for _, t := range std.suffix {
		if t.kind == kind || t.kind == tokenLiteral {
			s.suffix = append(s.suffix[:len(s.suffix):len(s.suffix)], t)
		}
	}
	return s
}

// affixParts converts the tokens of an affix to parts. In a compact pattern, literal text is
// the compact symbol.
func (f *Formatter) affixParts(tokens []token, compactPattern bool) []Part {
	var parts []Part
	for _, t := range tokens {
		switch t.kind {
		case tokenLiteral:
			if compactPattern {
				parts = appendAffixParts(parts, "compact", t.text, func(r rune) bool {
					return unicode.IsSpace(r) || isBidiControl(r)
				})
			} else {
				parts = append(parts, Part{
					Type:  "literal",
					Value: t.text,
				})
			}
		case tokenMinus:
			parts = appendAffixParts(parts, "minusSign", f.minus, isBidiControl)
		case tokenPlus:
			parts = appendAffixParts(parts, "plusSign", f.plus, isBidiControl)
		case tokenApproximately:
			parts = append(parts, Part{
				Type:  "approximatelySign",
				Value: f.approximately,
			})
		case tokenPercent:
			if f.o.Style == "percent" {
				parts = appendAffixParts(parts, "percentSign", f.percent, isBidiControl)
			}
		case tokenPermille:
		case tokenCurrency:
			if f.o.Style == "currency" {
				parts = appendAffixParts(parts, "currency", f.currency, isBidiControl)
			}
		}
	}
	return parts
}

func isBidiControl(r rune) bool {
	return unicode.Is(unicode.Bidi_Control, r)
}

// appendAffixParts appends s as a part of type typ with its leading and trailing
// literal characters in separate parts.
func appendAffixParts(parts []Part, typ, s string, isLiteral func(rune) bool) []Part {
	trimmed := strings.TrimLeftFunc(s, isLiteral)
	lead := s[:len(s)-len(trimmed)]
	core := strings.TrimRightFunc(trimmed, isLiteral)
	trail := trimmed[len(core):]
	for _, p := range []Part{{
		Type:  "literal",
		Value: lead,
	}, {
		Type:  typ,
		Value: core,
	}, {
		Type:  "literal",
		Value: trail,
	}} {
		if p.Value != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

// hasOuter reports whether f formats an outer unit or currency name that depends on pluralString.
func (f *Formatter) hasOuter() bool {
	return f.o.Style == "unit" || f.o.Style == "currency" && f.o.CurrencyDisplay == "name"
}

// setOuter sets the unit or the currency name around the number of r. A non-empty category
// overrides the plural category.
func (f *Formatter) setOuter(poller poll.Poller, r *formatted, category string) {
	if !f.hasOuter() {
		return
	}
	if category == "" {
		category = f.pluralOf(poller, r.pluralString, r.pluralExponent)
	}
	r.hasOuter = true
	if f.o.Style == "unit" {
		p := f.unitPattern(category)
		before, after, ok := strings.Cut(p, "{0}")
		r.omitsNumber = !ok
		isUnitLiteral := func(r rune) bool {
			return unicode.IsSpace(r) || isBidiControl(r)
		}
		r.outerPrefix = appendAffixParts(nil, "unit", before, isUnitLiteral)
		r.outerSuffix = appendAffixParts(nil, "unit", after, isUnitLiteral)
		return
	}
	p, ok := f.d.plural(cldr.NumberData, f.d.nu+".U", category)
	if !ok {
		p, ok = f.d.plural(cldr.NumberData, "latn.U", category)
	}
	if !ok {
		p = "{0} {1}"
	}
	name, ok := f.d.plural(cldr.CurrencyData, f.o.Currency, category)
	if !ok {
		if name, ok = f.d.lookup(cldr.CurrencyData, f.o.Currency+"d"); !ok {
			name = f.o.Currency
		}
	}
	before, after, ok := strings.Cut(p, "{0}")
	r.omitsNumber = !ok
	r.outerPrefix = currencyNameParts(before, name)
	r.outerSuffix = currencyNameParts(after, name)
}

// currencyNameParts returns the parts of the text s of a currency unit pattern, where "{1}"
// stands for the currency name.
func currencyNameParts(s, name string) []Part {
	var parts []Part
	before, after, ok := strings.Cut(s, "{1}")
	if before != "" {
		parts = append(parts, Part{
			Type:  "literal",
			Value: before,
		})
	}
	if ok {
		parts = append(parts, Part{
			Type:  "currency",
			Value: name,
		})
		if after != "" {
			parts = append(parts, Part{
				Type:  "literal",
				Value: after,
			})
		}
	}
	return parts
}

// unitPattern returns the pattern of the unit of f for the plural category, with "{0}" for
// the number.
func (f *Formatter) unitPattern(category string) string {
	w := "s"
	switch f.o.UnitDisplay {
	case "long":
		w = "l"
	case "narrow":
		w = "n"
	}
	u := f.o.Unit
	if p, ok := f.d.plural(cldr.UnitData, w+u+".", category); ok {
		return p
	}
	num, den, ok := strings.Cut(u, "-per-")
	if !ok {
		return "{0} " + u
	}
	p, ok := f.d.plural(cldr.UnitData, w+num+".", category)
	if !ok {
		p = "{0} " + num
	}
	if per, ok := f.d.lookup(cldr.UnitData, w+den+".p"); ok {
		return strings.Replace(per, "{0}", p, 1)
	}
	compound, ok := f.d.lookup(cldr.UnitData, w+"/")
	if !ok {
		compound = "{0}/{1}"
	}
	name, ok := f.d.plural(cldr.UnitData, w+den+".", "one")
	if !ok {
		name = den
	}
	name = strings.TrimSpace(strings.Replace(name, "{0}", "", 1))
	return strings.Replace(strings.Replace(compound, "{0}", p, 1), "{1}", name, 1)
}

// DigitsOf returns the digits from zero to nine of the numbering system nu, or nil for "latn"
// and the numbering systems that have no digits.
func DigitsOf(nu string) []string {
	ds, ok := cldr.NumberingSystemDigits.Lookup(nu)
	if !ok || nu == "latn" {
		return nil
	}
	var digits []string
	for _, r := range ds {
		digits = append(digits, string(r))
	}
	return digits
}

// Transliterate replaces the ASCII digits of s with digits from [DigitsOf], calling poller
// periodically for long strings.
func Transliterate(poller poll.Poller, digits []string, s string) string {
	if digits == nil {
		return s
	}
	var b strings.Builder
	b.Grow(min(len(s)*len(digits[0]), scanStep))
	for i := range len(s) {
		if poller != nil && i&(scanStep-1) == scanStep-1 {
			poller.Poll()
		}
		if c := s[i]; '0' <= c && c <= '9' {
			b.WriteString(digits[c-'0'])
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func (f *Formatter) writeTransliterated(b *strings.Builder, s string) {
	if f.digits == nil {
		b.WriteString(s)
		return
	}
	for i := range len(s) {
		if c := s[i]; '0' <= c && c <= '9' {
			b.WriteString(f.digits[c-'0'])
		} else {
			b.WriteByte(c)
		}
	}
}

// pollGroups is the number of digit groups between two calls of the poll function of a
// formatting.
const pollGroups = 1 << 14

// digitParts returns the parts of the formatted string of ASCII digits and a full stop. joined
// makes the integer digits and their group separators one part. maxBytes and maxParts bound the
// output size and part count. poller, which may be nil, is called now and then during a long number.
func (f *Formatter) digitParts(poller poll.Poller, text wtf8.BackedString, joined bool, maxBytes, maxParts int) ([]Part, bool) {
	intDigits, frac, hasFrac := strings.Cut(text.Str, ".")
	var parts []Part
	// Both single values and range endpoints expose these slices independently.
	appendDigits := func(typ, digits string) {
		if f.digits == nil {
			digits = wtf8.NewBackedString(poller, digits, text.Backing).Str
		} else {
			digits = Transliterate(poller, f.digits, digits)
		}
		part := Part{
			Type:  typ,
			Value: digits,
		}
		if typ == "fraction" {
			parts = append(parts, Part{
				Type:  "decimal",
				Value: f.decimal,
			}, part)
		} else {
			parts = append(parts, part)
		}
	}
	p := f.standard
	n := len(intDigits)
	digitBytes := 1
	if f.digits != nil {
		digitBytes = len(f.digits[0])
	}
	var fracBytes int64
	if hasFrac {
		fracBytes = int64(len(f.decimal)) + int64(len(frac))*int64(digitBytes)
	}
	if f.o.UseGrouping != "" && p.primary > 0 && n-p.primary >= f.minGrouping {
		sec := p.secondary
		if sec <= 0 {
			sec = p.primary
		}
		rem := n - p.primary
		first := rem % sec
		if first == 0 {
			first = sec
		}
		numGroups := 1 + (rem+sec-1)/sec
		totalIntBytes := int64(n)*int64(digitBytes) + int64(numGroups-1)*int64(len(f.group))
		if totalIntBytes+fracBytes > int64(maxBytes) {
			return nil, false
		}
		if joined {
			if totalIntBytes > int64(math.MaxInt) {
				return nil, false
			}
			var b strings.Builder
			b.Grow(min(int(totalIntBytes), scanStep))
			pos := 0
			size := first
			for g := range numGroups {
				if poller != nil && g&(pollGroups-1) == pollGroups-1 {
					poller.Poll()
				}
				if g == numGroups-1 {
					size = p.primary
				}
				f.writeTransliterated(&b, intDigits[pos:pos+size])
				pos += size
				if g < numGroups-1 {
					b.WriteString(f.group)
				}
				size = sec
			}
			parts = append(parts, Part{
				Type:  "integer",
				Value: b.String(),
			})
		} else {
			needParts := 2*int64(numGroups) - 1
			if hasFrac {
				needParts += 2
			}
			if needParts > int64(maxParts) {
				return nil, false
			}
			// Guard against 32-bit makeslice overflow on []Part.
			const maxPartSlice = math.MaxInt / 32
			if needParts > int64(maxPartSlice) {
				return nil, false
			}
			parts = poll.MakeSliceCap[Part](poller, 0, int(needParts))
			pos := 0
			size := first
			for g := range numGroups {
				if poller != nil && g&(pollGroups-1) == pollGroups-1 {
					poller.Poll()
				}
				if g == numGroups-1 {
					size = p.primary
				}
				appendDigits("integer", intDigits[pos:pos+size])
				pos += size
				if g < numGroups-1 {
					parts = append(parts, Part{
						Type:  "group",
						Value: f.group,
					})
				}
				size = sec
			}
		}
	} else {
		totalIntBytes := int64(n) * int64(digitBytes)
		if totalIntBytes+fracBytes > int64(maxBytes) {
			return nil, false
		}
		if poller != nil && n >= scanStep {
			poller.Poll()
		}
		appendDigits("integer", intDigits)
	}
	if hasFrac {
		appendDigits("fraction", frac)
	}
	return parts, true
}

// exponentParts returns the parts of the exponent e of scientific notation.
func (f *Formatter) exponentParts(e int) []Part {
	parts := []Part{{
		Type:  "exponentSeparator",
		Value: f.exponential,
	}}
	if e < 0 {
		parts = appendAffixParts(parts, "exponentMinusSign", f.minus, isBidiControl)
		e = -e
	}
	return append(parts, Part{
		Type:  "exponentInteger",
		Value: Transliterate(nil, f.digits, strconv.Itoa(e)),
	})
}

// surroundParts returns body with the given affixes. The result may share body.
func surroundParts(poller poll.Poller, prefix, body, suffix []Part) []Part {
	if len(prefix) == 0 && len(suffix) == 0 {
		return body
	}
	out := poll.MakeSlice[Part](poller, len(prefix)+len(body)+len(suffix))
	n := poll.Copy(poller, out, prefix)
	n += poll.Copy(poller, out[n:], body)
	poll.Copy(poller, out[n:], suffix)
	return out
}

// wrapMiddle returns body with the affix of the pattern, inserting the currency spacing.
func (f *Formatter) wrapMiddle(poller poll.Poller, prefix, body, suffix []Part) []Part {
	before, after := f.currencySpacing(prefix, body, suffix)
	prefix = append(prefix[:len(prefix):len(prefix)], before...)
	return surroundParts(poller, prefix, body, append(after, suffix...))
}

// currencySpacing returns the spacing to insert between the affixes of the pattern and body,
// when a currency of the affixes is next to a digit.
func (f *Formatter) currencySpacing(prefix, body, suffix []Part) (before, after []Part) {
	if len(body) == 0 {
		return nil, nil
	}
	if len(prefix) > 0 && prefix[len(prefix)-1].Type == "currency" {
		r, _ := utf8.DecodeLastRuneInString(prefix[len(prefix)-1].Value)
		d, _ := utf8.DecodeRuneInString(body[0].Value)
		if !isSymbolOrSeparator(r) && unicode.IsDigit(d) {
			before = []Part{{
				Type:  "literal",
				Value: f.currencySpaceBefore,
			}}
		}
	}
	if len(suffix) > 0 && suffix[0].Type == "currency" {
		r, _ := utf8.DecodeRuneInString(suffix[0].Value)
		d, _ := utf8.DecodeLastRuneInString(body[len(body)-1].Value)
		if !isSymbolOrSeparator(r) && unicode.IsDigit(d) {
			after = []Part{{
				Type:  "literal",
				Value: f.currencySpaceAfter,
			}}
		}
	}
	return before, after
}

func isSymbolOrSeparator(r rune) bool {
	return unicode.Is(unicode.S, r) || unicode.Is(unicode.Z, r)
}

// parts returns all the parts of r.
func (f *Formatter) parts(poller poll.Poller, r *formatted) []Part {
	if r.omitsNumber {
		// The unit word expresses the magnitude and takes any sign on the number.
		return mergeLiterals(poller, f.wrapMiddle(poller, r.middlePrefix, r.outerPrefix, r.middleSuffix))
	}
	body := surroundParts(poller, nil, r.number, r.exponent)
	body = f.wrapMiddle(poller, r.middlePrefix, body, r.middleSuffix)
	return mergeLiterals(poller, surroundParts(poller, r.outerPrefix, body, r.outerSuffix))
}

// mergeLiterals merges adjacent literal parts.
func mergeLiterals(poller poll.Poller, parts []Part) []Part {
	out := poll.MakeSliceCap[Part](poller, 0, len(parts))
	for i, p := range parts {
		if poller != nil && i > 0 && i&(pollGroups-1) == 0 {
			poller.Poll()
		}
		if p.Value == "" {
			continue
		}
		if n := len(out); n > 0 && p.Type == "literal" && out[n-1].Type == "literal" {
			out[n-1].Value += p.Value
			continue
		}
		out = append(out, p)
	}
	return out
}

// Format implements PartitionNumberPattern. poller, which may be nil, is called now and then
// during a long number, and may stop the formatting by panicking.
func (f *Formatter) Format(poller poll.Poller, x Decimal) []Part {
	parts, _ := f.FormatLimited(poller, x, math.MaxInt, math.MaxInt)
	return parts
}

// FormatLimited is [Formatter.Format] bounded to at most maxBytes total bytes and maxParts parts.
// It reports false when either bound is exceeded.
func (f *Formatter) FormatLimited(poller poll.Poller, x Decimal, maxBytes, maxParts int) ([]Part, bool) {
	if maxBytes <= 0 || maxParts <= 0 {
		return nil, false
	}
	r := f.format(poller, x, false, false, maxBytes, maxParts)
	if r.tooLarge {
		return nil, false
	}
	ps := f.parts(poller, r)
	if len(ps) > maxParts {
		return nil, false
	}
	var total int64
	for i, p := range ps {
		if poller != nil && i > 0 && i&(pollGroups-1) == 0 {
			poller.Poll()
		}
		total += int64(len(p.Value))
		if total > int64(maxBytes) {
			return nil, false
		}
	}
	return ps, true
}

// FormatWithOptions formats x with options o while reusing f's resolved locale data,
// symbols, digits, and standard decimal pattern when o shares f's Locale and
// NumberingSystem with standard notation and "decimal" or "unit" style.
func (f *Formatter) FormatWithOptions(poller poll.Poller, o *Options, x Decimal) []Part {
	if o.Locale != f.o.Locale || o.NumberingSystem != f.o.NumberingSystem ||
		o.Notation != "standard" || f.o.Notation != "standard" ||
		(o.Style != "decimal" && o.Style != "unit") ||
		(f.o.Style != "decimal" && f.o.Style != "unit") {
		return NewFormatter(o).Format(poller, x)
	}
	nf := *f
	nf.o = o
	switch o.UseGrouping {
	case "":
		nf.minGrouping = 0
	case "always":
		nf.minGrouping = 1
	case "auto":
		if f.o.UseGrouping != "auto" {
			nf.minGrouping = f.d.minimumGroupingDigits()
		}
	case "min2":
		if f.o.UseGrouping != "min2" {
			nf.minGrouping = max(2, f.d.minimumGroupingDigits())
		}
	}
	return nf.Format(poller, x)
}

// FormatToStringLimited formats x as a string bounded to at most maxBytes bytes.
// It reports false when the formatted string would exceed maxBytes.
func (f *Formatter) FormatToStringLimited(poller poll.Poller, x Decimal, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		return "", false
	}
	r := f.format(poller, x, false, true, maxBytes, math.MaxInt)
	if r.tooLarge {
		return "", false
	}
	return stringLimited(poller, f.parts(poller, r), maxBytes)
}

// partsString returns the concatenation of the values of parts, calling poller periodically over
// long part slices.
func partsString(poller poll.Poller, parts []Part) string {
	s, _ := stringLimited(poller, parts, math.MaxInt)
	return s
}

func stringLimited(poller poll.Poller, parts []Part, maxBytes int) (string, bool) {
	if maxBytes < 0 {
		return "", false
	}
	var b strings.Builder
	for i, p := range parts {
		if poller != nil && i > 0 && i&(pollGroups-1) == 0 {
			poller.Poll()
		}
		if len(p.Value) > maxBytes-b.Len() {
			return "", false
		}
		b.WriteString(p.Value)
	}
	return b.String(), true
}
