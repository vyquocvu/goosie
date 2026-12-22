// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package number_test

import (
	"math"
	"runtime"
	"strings"
	"testing"
	"unsafe"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/intl/number"
	"github.com/hajimehoshi/ekuma/internal/intl/plural"
	"github.com/hajimehoshi/ekuma/internal/poll"
)

func mustFormatToString(f *number.Formatter, poller poll.Poller, x number.Decimal) string {
	s, _ := f.FormatToStringLimited(poller, x, math.MaxInt)
	return s
}

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{
			// More digits than a Number holds stay exact.
			in:   " 1.00000000000000000000001e2\n",
			want: "100.000000000000000000001",
		},
		{
			in:   "0x1F",
			want: "31",
		},
		{
			in:   "-0",
			want: "-0",
		},
		{
			// A value that rounds to zero as a Number is zero.
			in:   "-1e-400",
			want: "-0",
		},
		{
			// A value that rounds to an infinity as a Number is one.
			in:   "1e400",
			want: "Infinity",
		},
		{
			in:   "1e1000000000000",
			want: "Infinity",
		},
		{
			in:   "-0x1",
			want: "NaN",
		},
		{
			in:   "1e",
			want: "NaN",
		},
		{
			in:   "1e2147483647",
			want: "Infinity",
		},
		{
			in:   "1e2147483648",
			want: "Infinity",
		},
		{
			in:   "1e4294967296",
			want: "Infinity",
		},
		{
			in:   "-1e-2147483648",
			want: "-0",
		},
		{
			in:   "-1e-4294967296",
			want: "-0",
		},
		{
			in:   "-0.0e10000000000000000",
			want: "-0",
		},
		{
			in:   "1e000000000000000000002",
			want: "100",
		},
		{
			in:   "1e9999999999999999999x",
			want: "NaN",
		},
		{
			in:   "0x1" + strings.Repeat("0", 276),
			want: "Infinity",
		},
		{
			in:   "0o1" + strings.Repeat("0", 367),
			want: "Infinity",
		},
		{
			in:   "0b1" + strings.Repeat("0", 1101),
			want: "Infinity",
		},
	} {
		d := number.Parse(nil, tc.in)
		var got string
		switch {
		case d.IsNaN():
			got = "NaN"
		case d.IsInf():
			got = "Infinity"
			if d.Neg() {
				got = "-Infinity"
			}
		default:
			got = d.String()
		}
		if got != tc.want {
			t.Errorf("Parse(%q): got %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseLargeExponentArithmetic(t *testing.T) {
	for _, tc := range []struct {
		name   string
		digits string
		expStr string
		expNeg bool
		adj    int64
		want   string
	}{
		{
			name:   "10-digit negative exponent offset by trailing zeros",
			digits: "1",
			expStr: "1000000005",
			expNeg: true,
			adj:    1_000_000_005,
			want:   "1",
		},
		{
			name:   "10-digit negative exponent beyond 400 offset by trailing zeros",
			digits: "1",
			expStr: "1000000500",
			expNeg: true,
			adj:    1_000_000_500,
			want:   "1",
		},
		{
			name:   "10-digit positive exponent offset by fractional zeros",
			digits: "1",
			expStr: "1000000005",
			expNeg: false,
			adj:    -1_000_000_005,
			want:   "1",
		},
		{
			name:   "10-digit positive exponent beyond 400 offset by fractional zeros",
			digits: "1",
			expStr: "1000000500",
			expNeg: false,
			adj:    -1_000_000_500,
			want:   "1",
		},
		{
			name:   "int32 boundary negative exponent offset",
			digits: "1",
			expStr: "2147483648",
			expNeg: true,
			adj:    2_147_483_648,
			want:   "1",
		},
		{
			name:   "2^32 positive exponent without offset",
			digits: "1",
			expStr: "4294967296",
			expNeg: false,
			adj:    0,
			want:   "Infinity",
		},
		{
			name:   "2^32 negative exponent without offset",
			digits: "1",
			expStr: "4294967296",
			expNeg: true,
			adj:    0,
			want:   "0",
		},
		{
			name:   "16-digit exact exponent offset",
			digits: "1",
			expStr: "9999999999999999",
			expNeg: true,
			adj:    9_999_999_999_999_999,
			want:   "1",
		},
		{
			name:   "17-digit clamped exponent",
			digits: "1",
			expStr: "10000000000000000",
			expNeg: false,
			adj:    0,
			want:   "Infinity",
		},
	} {
		exp := number.ParseExponent(nil, tc.expStr, tc.expNeg)
		d := number.DecimalFromAdjusted(tc.digits, exp, tc.adj)
		var got string
		switch {
		case d.IsInf():
			got = "Infinity"
		default:
			got = d.String()
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestParsePoll(t *testing.T) {
	type stop struct{}
	for _, tc := range []struct {
		name string
		in   string
		want string
	}{
		{
			name: "leading white space",
			in:   strings.Repeat(" ", 1<<20) + "1",
			want: "1",
		},
		{
			name: "trailing white space",
			in:   "1" + strings.Repeat("\u3000", 1<<18),
			want: "1",
		},
		{
			name: "integer trailing zeros with offsetting exponent",
			in:   "1" + strings.Repeat("0", 1<<20) + "e-1048576",
			want: "1",
		},
		{
			name: "fraction leading zeros with offsetting exponent",
			in:   "0." + strings.Repeat("0", 1<<20) + "1e1048577",
			want: "1",
		},
		{
			name: "exponent leading zeros",
			in:   "1e" + strings.Repeat("0", 1<<20) + "2",
			want: "100",
		},
		{
			name: "hexadecimal leading zeros",
			in:   "0x" + strings.Repeat("0", 1<<20) + "1",
			want: "1",
		},
	} {
		polls := 0
		got := number.Parse(poll.Func(func() { polls++ }), tc.in).String()
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
		if polls == 0 {
			t.Errorf("%s: no polls", tc.name)
		}
		func() {
			defer func() {
				if _, ok := recover().(stop); !ok {
					t.Errorf("%s: parse did not stop on poll panic", tc.name)
				}
			}()
			number.Parse(poll.Func(func() { panic(stop{}) }), tc.in)
		}()
	}
}

func TestFormatToString(t *testing.T) {
	for _, tc := range []struct {
		name   string
		in     string
		digits number.Digits
		want   string
	}{
		{
			// Rounding up to the next power of ten keeps the number of significant digits.
			name: "precision carry",
			in:   "9.996",
			digits: number.Digits{
				MinimumIntegerDigits:     1,
				MinimumSignificantDigits: 3,
				MaximumSignificantDigits: 3,
				RoundingType:             number.SignificantDigits,
				RoundingMode:             "halfExpand",
			},
			want: "10.0",
		},
		{
			name: "increment",
			in:   "1.125",
			digits: number.Digits{
				MinimumIntegerDigits:  1,
				MinimumFractionDigits: 2,
				MaximumFractionDigits: 2,
				RoundingType:          number.FractionDigits,
				RoundingIncrement:     25,
				RoundingMode:          "halfEven",
			},
			want: "1.00",
		},
		{
			// The tie is exact in decimal, though not in binary.
			name: "exact tie",
			in:   "0.125",
			digits: number.Digits{
				MinimumIntegerDigits:  1,
				MaximumFractionDigits: 2,
				RoundingType:          number.FractionDigits,
				RoundingIncrement:     1,
				RoundingMode:          "halfTrunc",
			},
			want: "0.12",
		},
		{
			name: "negative floor",
			in:   "-1.01",
			digits: number.Digits{
				MinimumIntegerDigits:  1,
				MaximumFractionDigits: 1,
				RoundingType:          number.FractionDigits,
				RoundingIncrement:     1,
				RoundingMode:          "floor",
			},
			want: "1.1",
		},
		{
			// Only the digits near the rounding position matter, however long the input is.
			name: "long fraction above a tie",
			in:   "1.005" + strings.Repeat("0", 1<<23) + "1",
			digits: number.Digits{
				MinimumIntegerDigits:  1,
				MaximumFractionDigits: 2,
				RoundingType:          number.FractionDigits,
				RoundingIncrement:     1,
				RoundingMode:          "halfTrunc",
			},
			want: "1.01",
		},
	} {
		got, _ := tc.digits.FormatToString(nil, number.Parse(nil, tc.in))
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFormat(t *testing.T) {
	digits := number.Digits{
		MinimumIntegerDigits:  1,
		MaximumFractionDigits: 3,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}
	for _, tc := range []struct {
		name string
		o    number.Options
		in   string
		want string
	}{
		{
			// zh-TW is available as the language-region form of zh-Hant-TW, whose data
			// applies.
			name: "data of the full locale",
			o: number.Options{
				Locale:          locale.DataLocale("zh-TW"),
				NumberingSystem: "latn",
				Style:           "decimal",
				Notation:        "compact",
				CompactDisplay:  "long",
				UseGrouping:     "min2",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "12000",
			want: "1.2萬",
		},
		{
			// Indian grouping has groups of two digits above the first three, and the
			// digits are transliterated.
			name: "groups of the integer digits",
			o: number.Options{
				Locale:          "hi-IN",
				NumberingSystem: "deva",
				Style:           "decimal",
				Notation:        "standard",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "123456789.5",
			want: "१२,३४,५६,७८९.५",
		},
		{
			// CLDR has no liter-per-hour, but a pattern for "per hour".
			name: "per unit pattern",
			o: number.Options{
				Locale:          "en",
				NumberingSystem: "latn",
				Style:           "unit",
				Unit:            "liter-per-hour",
				UnitDisplay:     "long",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "2",
			want: "2 liters per hour",
		},
		{
			// CLDR has no pattern for "per acre", so the compound pattern applies.
			name: "compound unit pattern",
			o: number.Options{
				Locale:          "en",
				NumberingSystem: "latn",
				Style:           "unit",
				Unit:            "liter-per-acre",
				UnitDisplay:     "short",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "2",
			want: "2 L/ac",
		},
		{
			// A currency symbol that ends in a letter is separated from the digits.
			name: "currency spacing",
			o: number.Options{
				Locale:          "en",
				NumberingSystem: "latn",
				Style:           "currency",
				Currency:        "CHF",
				CurrencyDisplay: "symbol",
				CurrencySign:    "standard",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "-1",
			want: "-CHF 1",
		},
		{
			// de-AT groups currency amounts with a symbol of its own.
			name: "currency group",
			o: number.Options{
				Locale:          "de-AT",
				NumberingSystem: "latn",
				Style:           "currency",
				Currency:        "EUR",
				CurrencyDisplay: "symbol",
				CurrencySign:    "standard",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "1234567.5",
			want: "€\u00a01.234.567,5",
		},
		{
			// The currency symbols apply to currency names too.
			name: "currency decimal",
			o: number.Options{
				Locale:          "fr-CH",
				NumberingSystem: "latn",
				Style:           "currency",
				Currency:        "EUR",
				CurrencyDisplay: "name",
				CurrencySign:    "standard",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "1234567.5",
			want: "1'234'567.5 euros",
		},
		{
			// en-DE has a pattern of its own for EUR, which replaces the accounting pattern.
			// The separators stay those of en-DE.
			name: "currency pattern",
			o: number.Options{
				Locale:          "en-DE",
				NumberingSystem: "latn",
				Style:           "currency",
				Currency:        "EUR",
				CurrencyDisplay: "symbol",
				CurrencySign:    "accounting",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "-1234567.5",
			want: "-€1.234.567,5",
		},
		{
			// kea has a decimal separator of its own for CVE.
			name: "currency separator",
			o: number.Options{
				Locale:          "kea",
				NumberingSystem: "latn",
				Style:           "currency",
				Currency:        "CVE",
				CurrencyDisplay: "symbol",
				CurrencySign:    "standard",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "1234567.5",
			want: "1\u00a0234\u00a0567$5\u00a0\u200b",
		},
		{
			name: "plain group outside currency",
			o: number.Options{
				Locale:          "de-AT",
				NumberingSystem: "latn",
				Style:           "decimal",
				Notation:        "standard",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "1234567.5",
			want: "1\u00a0234\u00a0567,5",
		},
		{
			// en has no symbols for arab, which come from the root locale.
			name: "symbols of the root locale",
			o: number.Options{
				Locale:          "en",
				NumberingSystem: "arab",
				Style:           "decimal",
				Notation:        "standard",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits:          digits,
			},
			in:   "1.5",
			want: "١٫٥",
		},
	} {
		f := number.NewFormatter(&tc.o)
		x := number.Parse(nil, tc.in)
		if got := mustFormatToString(f, nil, x); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
		if got := number.String(nil, f.Format(nil, x)); got != tc.want {
			t.Errorf("%s: the parts make %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCompactPatternSelection(t *testing.T) {
	f := number.NewFormatter(&number.Options{
		Locale:                "fr",
		NumberingSystem:       "latn",
		Style:                 "decimal",
		Notation:              "compact",
		CompactDisplay:        "long",
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 1,
		MaximumFractionDigits: 1,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	})
	for _, tc := range []struct {
		in   string
		want string
	}{
		{
			in:   "1000",
			want: "mille",
		},
		{
			// Rounding carries into the thousands and the compact value is 1.0.
			in:   "-999.99",
			want: "-mille",
		},
		{
			in:   "1100",
			want: "1,1 millier",
		},
	} {
		if got := mustFormatToString(f, nil, number.Parse(nil, tc.in)); got != tc.want {
			t.Errorf("formatting %s: got %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestFormatPoll checks that the poll function can stop the formatting of a long number.
func TestFormatPoll(t *testing.T) {
	type stop struct{}
	x := number.FromInteger(nil, strings.Repeat("9", 1<<20))
	cases := []struct {
		name string
		opts number.Options
	}{
		{
			name: "grouped_latn",
			opts: number.Options{
				Locale:          "en",
				NumberingSystem: "latn",
				Style:           "decimal",
				Notation:        "standard",
				UseGrouping:     "auto",
				SignDisplay:     "auto",
				Digits: number.Digits{
					MinimumIntegerDigits: 1,
					RoundingType:         number.FractionDigits,
					RoundingIncrement:    1,
					RoundingMode:         "halfExpand",
				},
			},
		},
		{
			name: "ungrouped_latn",
			opts: number.Options{
				Locale:          "en",
				NumberingSystem: "latn",
				Style:           "decimal",
				Notation:        "standard",
				UseGrouping:     "",
				SignDisplay:     "auto",
				Digits: number.Digits{
					MinimumIntegerDigits: 1,
					RoundingType:         number.FractionDigits,
					RoundingIncrement:    1,
					RoundingMode:         "halfExpand",
				},
			},
		},
		{
			name: "rounding_increment_5",
			opts: number.Options{
				Locale:          "en",
				NumberingSystem: "latn",
				Style:           "decimal",
				Notation:        "standard",
				UseGrouping:     "",
				SignDisplay:     "auto",
				Digits: number.Digits{
					MinimumIntegerDigits: 1,
					RoundingType:         number.FractionDigits,
					RoundingIncrement:    5,
					RoundingMode:         "halfExpand",
				},
			},
		},
		{
			name: "non_latn_supplementary",
			opts: number.Options{
				Locale:          "en",
				NumberingSystem: "adlm",
				Style:           "decimal",
				Notation:        "standard",
				UseGrouping:     "",
				SignDisplay:     "auto",
				Digits: number.Digits{
					MinimumIntegerDigits: 1,
					RoundingType:         number.FractionDigits,
					RoundingIncrement:    1,
					RoundingMode:         "halfExpand",
				},
			},
		},
		{
			name: "unit_plural",
			opts: number.Options{
				Locale:          "ru",
				NumberingSystem: "latn",
				Style:           "unit",
				Unit:            "meter",
				UnitDisplay:     "long",
				Notation:        "standard",
				UseGrouping:     "",
				SignDisplay:     "auto",
				Digits: number.Digits{
					MinimumIntegerDigits: 1,
					RoundingType:         number.FractionDigits,
					RoundingIncrement:    1,
					RoundingMode:         "halfExpand",
				},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := number.NewFormatter(&tc.opts)
			for _, format := range []func(poll.Poller){
				func(p poll.Poller) { f.Format(p, x) },
				func(p poll.Poller) { mustFormatToString(f, p, x) },
			} {
				func() {
					defer func() {
						if _, ok := recover().(stop); !ok {
							t.Errorf("the formatting did not stop")
						}
					}()
					format(poll.Func(func() { panic(stop{}) }))
				}()
			}
		})
	}
	t.Run("FromInteger", func(t *testing.T) {
		raw := "1" + strings.Repeat("0", 1<<18)
		var stopped bool
		func() {
			defer func() {
				if _, ok := recover().(stop); ok {
					stopped = true
				}
			}()
			number.FromInteger(poll.Func(func() { panic(stop{}) }), raw)
		}()
		if !stopped {
			t.Errorf("FromInteger did not stop")
		}
	})
}

func TestScientificEngineeringShiftPointGuard(t *testing.T) {
	digits := number.Digits{
		MinimumIntegerDigits:  1,
		MaximumFractionDigits: 3,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}
	big := number.FromInteger(nil, "1"+strings.Repeat("0", 50000))
	for _, tc := range []struct {
		name string
		opts number.Options
		x    number.Decimal
		want string
	}{
		{
			name: "decimal scientific large exponent",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "decimal", Notation: "scientific", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			x:    big,
			want: "1E50000",
		},
		{
			name: "decimal engineering large exponent",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "decimal", Notation: "engineering", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			x:    big,
			want: "100E49998",
		},
		{
			name: "percent scientific large exponent",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "percent", Notation: "scientific", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			x:    big,
			want: "1E50002%",
		},
		{
			name: "currency symbol scientific large exponent",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "currency", Currency: "USD", CurrencyDisplay: "symbol", Notation: "scientific", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			x:    big,
			want: "$1E50000",
		},
		{
			name: "unit scientific singular",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "unit", Unit: "meter", UnitDisplay: "long", Notation: "scientific", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			x:    number.FromInteger(nil, "1"),
			want: "1E0 meter",
		},
		{
			name: "unit scientific plural",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "unit", Unit: "meter", UnitDisplay: "long", Notation: "scientific", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			x:    number.FromInteger(nil, "1000"),
			want: "1E3 meters",
		},
		{
			name: "currency name scientific singular",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "currency", Currency: "USD", CurrencyDisplay: "name", Notation: "scientific", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			x:    number.FromInteger(nil, "1"),
			want: "1E0 US dollar",
		},
		{
			name: "currency name scientific plural",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "currency", Currency: "USD", CurrencyDisplay: "name", Notation: "scientific", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			x:    number.FromInteger(nil, "1000"),
			want: "1E3 US dollars",
		},
	} {
		f := number.NewFormatter(&tc.opts)
		if got := mustFormatToString(f, nil, tc.x); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFormatLargeExponentPluralAllocations(t *testing.T) {
	const exp = 100000
	big := number.FromInteger(nil, "1"+strings.Repeat("0", exp))
	digits := number.Digits{
		MinimumIntegerDigits:  1,
		MaximumFractionDigits: 3,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}
	for _, tc := range []struct {
		name string
		opts number.Options
		want string
	}{
		{
			name: "unit scientific",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "unit", Unit: "meter", UnitDisplay: "long", Notation: "scientific", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			want: "1E100000 meters",
		},
		{
			name: "unit engineering",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "unit", Unit: "meter", UnitDisplay: "long", Notation: "engineering", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			want: "10E99999 meters",
		},
		{
			name: "currency name scientific",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "currency", Currency: "USD", CurrencyDisplay: "name", Notation: "scientific", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			want: "1E100000 US dollars",
		},
		{
			name: "currency name engineering",
			opts: number.Options{Locale: "en", NumberingSystem: "latn", Style: "currency", Currency: "USD", CurrencyDisplay: "name", Notation: "engineering", UseGrouping: "auto", SignDisplay: "auto", Digits: digits},
			want: "10E99999 US dollars",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := number.NewFormatter(&tc.opts)
			if got := mustFormatToString(f, nil, big); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			const runs = 100
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			for range runs {
				if got := mustFormatToString(f, nil, big); got != tc.want {
					t.Fatalf("got %q, want %q", got, tc.want)
				}
			}
			runtime.ReadMemStats(&after)
			bytesPerOp := (after.TotalAlloc - before.TotalAlloc) / runs
			if bytesPerOp > 8192 {
				t.Errorf("allocated %d bytes/op, want <= 8192", bytesPerOp)
			}
		})
	}

	for _, notation := range []string{"scientific", "engineering"} {
		t.Run("PluralFormatter/"+notation, func(t *testing.T) {
			pf := number.NewPluralFormatter("fr", notation, false, digits)
			s, e := pf.Format(big)
			if len(s) > 30 {
				t.Fatalf("plural string len = %d, want <= 30", len(s))
			}
			if got := plural.Select(nil, "fr", false, s, e); got != "many" {
				t.Errorf("plural.Select(fr, %q, %d, nil) = %q, want %q", s, e, got, "many")
			}
			if got := plural.Select(nil, "en", false, s, e); got != "other" {
				t.Errorf("plural.Select(en, %q, %d, nil) = %q, want %q", s, e, got, "other")
			}
			const runs = 100
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			for range runs {
				s, e = pf.Format(big)
			}
			runtime.ReadMemStats(&after)
			bytesPerOp := (after.TotalAlloc - before.TotalAlloc) / runs
			if bytesPerOp > 4096 {
				t.Errorf("allocated %d bytes/op, want <= 4096", bytesPerOp)
			}

			bigPlus3 := number.FromInteger(nil, "1"+strings.Repeat("0", exp+3))
			bigNeg := number.FromInteger(nil, "-1"+strings.Repeat("0", exp))
			s1, e1, id1 := pf.FormatWithIdentity(nil, big)
			s2, e2, id2 := pf.FormatWithIdentity(nil, bigPlus3)
			_, _, idNeg := pf.FormatWithIdentity(nil, bigNeg)
			if s1 != s || e1 != e {
				t.Errorf("FormatWithIdentity(big) = (%q, %d), want (%q, %d)", s1, e1, s, e)
			}
			if s2 != s || e2 != e {
				t.Errorf("FormatWithIdentity(bigPlus3) = (%q, %d), want (%q, %d)", s2, e2, s, e)
			}
			if id1 == id2 {
				t.Errorf("FormatWithIdentity(%s): distinct exponents %d and %d produced equal identities", notation, exp, exp+3)
			}
			if id1 != idNeg {
				t.Errorf("FormatWithIdentity(%s): opposite-sign equal magnitudes produced distinct identities", notation)
			}
		})
	}
}

func TestPluralFormatterZeroRounded(t *testing.T) {
	digitsInt := number.Digits{
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 0,
		MaximumFractionDigits: 0,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     5,
		RoundingMode:          "trunc",
	}
	digitsFrac := number.Digits{
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 2,
		MaximumFractionDigits: 2,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     500,
		RoundingMode:          "trunc",
	}

	cases := []struct {
		notation string
		inputs   []string
		hugeExp  int // 0 if notation has no unbounded exponent
	}{
		{
			notation: "scientific",
			inputs:   []string{"0", "-0", "10", "100", "1000", "1000000", "0.1", "0.01", "-10", "-0.1"},
			hugeExp:  100000,
		},
		{
			notation: "engineering",
			inputs:   []string{"0", "-0", "1", "1000", "1000000", "0.001", "0.000001", "-1000", "-0.001"},
			hugeExp:  99999,
		},
		{
			notation: "compact",
			inputs:   []string{"0", "-0", "1", "1000", "1000000", "1000000000", "1000000000000", "0.1", "-1000", "-1000000"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.notation+"/minF0", func(t *testing.T) {
			pf := number.NewPluralFormatter("ru", tc.notation, false, digitsInt)
			s0, e0, id0 := pf.FormatWithIdentity(nil, number.Parse(nil, "0"))
			if s0 != "0" || e0 != 0 {
				t.Fatalf("FormatWithIdentity(0) = (%q, %d), want (%q, 0)", s0, e0, "0")
			}
			for _, in := range tc.inputs {
				s, e, id := pf.FormatWithIdentity(nil, number.Parse(nil, in))
				if s != "0" || e != 0 {
					t.Errorf("FormatWithIdentity(%s) = (%q, %d), want (%q, 0)", in, s, e, "0")
				}
				if id != id0 {
					t.Errorf("FormatWithIdentity(%s) identity != identity(0)", in)
				}
				if got := plural.Select(nil, "ru", false, s, e); got != "many" {
					t.Errorf("plural.Select(ru, %q, %d, nil) for %s = %q, want %q", s, e, in, got, "many")
				}
			}
			if tc.hugeExp > 0 {
				// Huge exponent that rounds to zero stays O(1) and matches zero identity.
				big := number.FromInteger(nil, "1"+strings.Repeat("0", tc.hugeExp))
				sb, eb, idb := pf.FormatWithIdentity(nil, big)
				if sb != "0" || eb != 0 || idb != id0 {
					t.Errorf("FormatWithIdentity(1e%d) = (%q, %d, equal=%v), want (%q, 0, true)", tc.hugeExp, sb, eb, idb == id0, "0")
				}
			}
		})

		t.Run(tc.notation+"/minF2", func(t *testing.T) {
			pf := number.NewPluralFormatter("ru", tc.notation, false, digitsFrac)
			s0, e0, id0 := pf.FormatWithIdentity(nil, number.Parse(nil, "0"))
			if s0 != "0.00" || e0 != 0 {
				t.Fatalf("FormatWithIdentity(0) = (%q, %d), want (%q, 0)", s0, e0, "0.00")
			}
			for _, in := range tc.inputs {
				s, e, id := pf.FormatWithIdentity(nil, number.Parse(nil, in))
				if s != "0.00" || e != 0 {
					t.Errorf("FormatWithIdentity(%s) = (%q, %d), want (%q, 0)", in, s, e, "0.00")
				}
				if id != id0 {
					t.Errorf("FormatWithIdentity(%s) identity != identity(0)", in)
				}
				if got := plural.Select(nil, "ru", false, s, e); got != "other" {
					t.Errorf("plural.Select(ru, %q, %d, nil) for %s = %q, want %q", s, e, in, got, "other")
				}
			}
		})
	}

	// Formatter.format outer unit plural selection should match zero when rounding to zero.
	f := number.NewFormatter(&number.Options{
		Locale:          "ru",
		NumberingSystem: "latn",
		Style:           "unit",
		Unit:            "meter",
		UnitDisplay:     "long",
		Notation:        "scientific",
		UseGrouping:     "auto",
		SignDisplay:     "auto",
		Digits:          digitsInt,
	})
	zeroUnit := mustFormatToString(f, nil, number.Parse(nil, "0"))
	negExpUnit := mustFormatToString(f, nil, number.Parse(nil, "0.1"))
	// Both select the "many" unit form ("метров"), differing only in the exponent part.
	if !strings.HasSuffix(zeroUnit, "метров") {
		t.Fatalf("FormatToString(0) = %q, want suffix %q", zeroUnit, "метров")
	}
	if !strings.HasSuffix(negExpUnit, "метров") {
		t.Errorf("FormatToString(0.1) = %q, want suffix %q", negExpUnit, "метров")
	}
}

func TestComputeExponentNegativeDirectionalRounding(t *testing.T) {
	cases := []struct {
		notation   string
		mode       string
		in         string
		wantFormat string
		wantPlural string
		wantExp    int
	}{
		// Compact notation
		{"compact", "ceil", "-999.9", "-999", "999", 0},
		{"compact", "floor", "-999.9", "-1K", "1000", 3},
		{"compact", "halfCeil", "-999.9", "-1K", "1000", 3},
		{"compact", "halfFloor", "-999.9", "-1K", "1000", 3},
		{"compact", "ceil", "-999.5", "-999", "999", 0},
		{"compact", "floor", "-999.5", "-1K", "1000", 3},
		{"compact", "halfCeil", "-999.5", "-999", "999", 0},
		{"compact", "halfFloor", "-999.5", "-1K", "1000", 3},
		// Scientific notation
		{"scientific", "ceil", "-9.99", "-9E0", "9", 0},
		{"scientific", "floor", "-9.99", "-1E1", "10", 0},
		{"scientific", "halfCeil", "-9.99", "-1E1", "10", 0},
		{"scientific", "halfFloor", "-9.99", "-1E1", "10", 0},
		{"scientific", "ceil", "-9.5", "-9E0", "9", 0},
		{"scientific", "floor", "-9.5", "-1E1", "10", 0},
		{"scientific", "halfCeil", "-9.5", "-9E0", "9", 0},
		{"scientific", "halfFloor", "-9.5", "-1E1", "10", 0},
		// Engineering notation
		{"engineering", "ceil", "-999.9", "-999E0", "999", 0},
		{"engineering", "floor", "-999.9", "-1E3", "1000", 0},
		{"engineering", "halfCeil", "-999.9", "-1E3", "1000", 0},
		{"engineering", "halfFloor", "-999.9", "-1E3", "1000", 0},
		{"engineering", "ceil", "-999.5", "-999E0", "999", 0},
		{"engineering", "floor", "-999.5", "-1E3", "1000", 0},
		{"engineering", "halfCeil", "-999.5", "-999E0", "999", 0},
		{"engineering", "halfFloor", "-999.5", "-1E3", "1000", 0},
	}

	for _, tc := range cases {
		digits := number.Digits{
			MinimumIntegerDigits:  1,
			MaximumFractionDigits: 0,
			RoundingType:          number.FractionDigits,
			RoundingIncrement:     1,
			RoundingMode:          tc.mode,
		}
		f := number.NewFormatter(&number.Options{
			Locale:          "en",
			NumberingSystem: "latn",
			Style:           "decimal",
			Notation:        tc.notation,
			CompactDisplay:  "short",
			UseGrouping:     "auto",
			SignDisplay:     "auto",
			Digits:          digits,
		})
		x := number.Parse(nil, tc.in)
		if got := mustFormatToString(f, nil, x); got != tc.wantFormat {
			t.Errorf("Formatter(%s, %s).FormatToString(%s) = %q, want %q", tc.notation, tc.mode, tc.in, got, tc.wantFormat)
		}
		pf := number.NewPluralFormatter("en", tc.notation, false, digits)
		gotS, gotExp, _ := pf.FormatWithIdentity(nil, x)
		if gotS != tc.wantPlural || gotExp != tc.wantExp {
			t.Errorf("PluralFormatter(%s, %s).FormatWithIdentity(%s) = (%q, %d), want (%q, %d)", tc.notation, tc.mode, tc.in, gotS, gotExp, tc.wantPlural, tc.wantExp)
		}
	}
}

func BenchmarkFormatScientificLargeExponent(b *testing.B) {
	x := number.FromInteger(nil, "1"+strings.Repeat("0", 50000))
	for _, tc := range []struct {
		name            string
		style           string
		currency        string
		currencyDisplay string
		notation        string
	}{
		{name: "DecimalScientific", style: "decimal", notation: "scientific"},
		{name: "DecimalEngineering", style: "decimal", notation: "engineering"},
		{name: "PercentScientific", style: "percent", notation: "scientific"},
		{name: "CurrencySymbolScientific", style: "currency", currency: "USD", currencyDisplay: "symbol", notation: "scientific"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			f := number.NewFormatter(&number.Options{
				Locale:               "en",
				NumberingSystem:      "latn",
				Style:                tc.style,
				Currency:             tc.currency,
				CurrencyDisplay:      tc.currencyDisplay,
				Notation:             tc.notation,
				UseGrouping:          "auto",
				SignDisplay:          "auto",
				MinimumIntegerDigits: 1, MaximumFractionDigits: 3, RoundingType: number.FractionDigits, RoundingIncrement: 1, RoundingMode: "halfExpand",
			})
			b.ReportAllocs()
			for b.Loop() {
				_ = mustFormatToString(f, nil, x)
			}
		})
	}
}

func BenchmarkFormatForPluralCompact(b *testing.B) {
	digits := number.Digits{
		MinimumIntegerDigits:  1,
		MaximumFractionDigits: 1,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}
	x := number.Parse(nil, "1234567")
	b.Run("FormatForPlural", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _ = number.FormatForPlural("en", "compact", false, digits, x)
		}
	})
	b.Run("PluralFormatter", func(b *testing.B) {
		pf := number.NewPluralFormatter("en", "compact", false, digits)
		b.ReportAllocs()
		for b.Loop() {
			_, _ = pf.Format(x)
		}
	})
}

func BenchmarkNumberFormatHotPaths(b *testing.B) {
	baseDigits := number.Digits{
		MinimumIntegerDigits:  1,
		MaximumFractionDigits: 2,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}
	b.Run("CurrencyCode", func(b *testing.B) {
		f := number.NewFormatter(&number.Options{
			Locale:          "en-US",
			NumberingSystem: "latn",
			Style:           "currency",
			Currency:        "USD",
			CurrencyDisplay: "code",
			Notation:        "standard",
			UseGrouping:     "auto",
			SignDisplay:     "auto",
			Digits:          baseDigits,
		})
		x := number.FromFloat(1234.56)
		b.ReportAllocs()
		for b.Loop() {
			_ = mustFormatToString(f, nil, x)
		}
	})
	b.Run("NegativeDecimal", func(b *testing.B) {
		f := number.NewFormatter(&number.Options{
			Locale:          "en-US",
			NumberingSystem: "latn",
			Style:           "decimal",
			Notation:        "standard",
			UseGrouping:     "auto",
			SignDisplay:     "auto",
			Digits:          baseDigits,
		})
		x := number.FromFloat(-1234.56)
		b.ReportAllocs()
		for b.Loop() {
			_ = mustFormatToString(f, nil, x)
		}
	})
	b.Run("CompactShort", func(b *testing.B) {
		f := number.NewFormatter(&number.Options{
			Locale:          "en-US",
			NumberingSystem: "latn",
			Style:           "decimal",
			Notation:        "compact",
			CompactDisplay:  "short",
			UseGrouping:     "auto",
			SignDisplay:     "auto",
			Digits:          baseDigits,
		})
		x := number.FromFloat(1234567)
		b.ReportAllocs()
		for b.Loop() {
			_ = mustFormatToString(f, nil, x)
		}
	})
}

func TestCompactAutoGroupingUsesMin2(t *testing.T) {
	digits := number.Digits{
		MinimumIntegerDigits:     1,
		MinimumSignificantDigits: 1,
		MaximumSignificantDigits: 2,
		MinimumFractionDigits:    0,
		MaximumFractionDigits:    0,
		RoundingType:             number.MorePrecision,
		RoundingIncrement:        1,
		RoundingMode:             "halfExpand",
	}
	fAuto := number.NewFormatter(&number.Options{
		Locale:          "en-US",
		NumberingSystem: "latn",
		Style:           "unit",
		Unit:            "byte",
		UnitDisplay:     "narrow",
		Notation:        "compact",
		CompactDisplay:  "short",
		UseGrouping:     "auto",
		SignDisplay:     "auto",
		Digits:          digits,
	})
	if got, want := mustFormatToString(fAuto, nil, number.FromFloat(-9007199254740991)), "-9007TB"; got != want {
		t.Errorf("compact useGrouping=auto: got %q, want %q", got, want)
	}
	fAlways := number.NewFormatter(&number.Options{
		Locale:          "en-US",
		NumberingSystem: "latn",
		Style:           "unit",
		Unit:            "byte",
		UnitDisplay:     "narrow",
		Notation:        "compact",
		CompactDisplay:  "short",
		UseGrouping:     "always",
		SignDisplay:     "auto",
		Digits:          digits,
	})
	if got, want := mustFormatToString(fAlways, nil, number.FromFloat(-9007199254740991)), "-9,007TB"; got != want {
		t.Errorf("compact useGrouping=always: got %q, want %q", got, want)
	}
}

func TestUnitPartsTrimBidiControlsToLiteral(t *testing.T) {
	digits := number.Digits{
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 0,
		MaximumFractionDigits: 3,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}
	t.Run("fa-IR-kmh", func(t *testing.T) {
		f := number.NewFormatter(&number.Options{
			Locale:          "fa-IR",
			NumberingSystem: "arabext",
			Style:           "unit",
			Unit:            "kilometer-per-hour",
			UnitDisplay:     "narrow",
			Notation:        "standard",
			UseGrouping:     "auto",
			SignDisplay:     "exceptZero",
			Digits:          digits,
		})
		parts := f.Format(nil, number.FromFloat(0.004))
		last := parts[len(parts)-1]
		prev := parts[len(parts)-2]
		if prev.Type != "literal" || prev.Value != "\u200e " || last.Type != "unit" || last.Value != "km/h" {
			t.Errorf("got trailing parts %+v, %+v; want literal %q + unit %q", prev, last, "\u200e ", "km/h")
		}
	})
	t.Run("he-IL-byte", func(t *testing.T) {
		f := number.NewFormatter(&number.Options{
			Locale:          "he-IL",
			NumberingSystem: "latn",
			Style:           "unit",
			Unit:            "byte",
			UnitDisplay:     "narrow",
			Notation:        "standard",
			UseGrouping:     "auto",
			SignDisplay:     "always",
			Digits:          digits,
		})
		parts := f.Format(nil, number.FromFloat(-0.001))
		if parts[0].Type != "unit" || parts[0].Value != "B" || parts[1].Type != "literal" || parts[1].Value != "\u200f\u200e" {
			t.Errorf("got leading parts %+v, %+v; want unit %q + literal %q", parts[0], parts[1], "B", "\u200f\u200e")
		}
	})
	t.Run("ar-EG-KWD-currency", func(t *testing.T) {
		f := number.NewFormatter(&number.Options{
			Locale:          "ar-EG",
			NumberingSystem: "arab",
			Style:           "currency",
			Currency:        "KWD",
			CurrencyDisplay: "symbol",
			CurrencySign:    "standard",
			Notation:        "compact",
			CompactDisplay:  "short",
			UseGrouping:     "min2",
			SignDisplay:     "never",
			Digits:          digits,
		})
		parts := f.Format(nil, number.FromFloat(-1234.5))
		last := parts[len(parts)-1]
		prev := parts[len(parts)-2]
		if prev.Type != "currency" || prev.Value != "د.ك." || last.Type != "literal" || last.Value != "\u200f" {
			t.Errorf("got trailing parts %+v, %+v; want currency %q + literal %q", prev, last, "د.ك.", "\u200f")
		}
	})
}

func TestFormatRangeCompactCollapse(t *testing.T) {
	digits := number.Digits{
		MinimumIntegerDigits:     1,
		MaximumFractionDigits:    0,
		RoundingType:             number.MorePrecision,
		MinimumSignificantDigits: 1,
		MaximumSignificantDigits: 2,
		RoundingIncrement:        1,
		RoundingMode:             "halfExpand",
		StripIfInteger:           true,
	}
	cases := []struct {
		name           string
		locale         locale.CLDR
		compactDisplay string
		x, y           string
		want           string
	}{
		{
			name:           "ru short does not collapse compact affix",
			locale:         "ru",
			compactDisplay: "short",
			x:              "44344.84",
			y:              "100000",
			want:           "44\u00a0тыс. – 100\u00a0тыс.",
		},
		{
			name:           "ru short stays distinct from uncompacted start",
			locale:         "ru",
			compactDisplay: "short",
			x:              "44",
			y:              "100000",
			want:           "44–100\u00a0тыс.",
		},
		{
			name:           "ru long does not collapse differing plural affixes",
			locale:         "ru",
			compactDisplay: "long",
			x:              "1000",
			y:              "100000",
			want:           "1 тысяча – 100 тысяч",
		},
		{
			name:           "ru long does not collapse matching plural affixes",
			locale:         "ru",
			compactDisplay: "long",
			x:              "5000",
			y:              "100000",
			want:           "5 тысяч – 100 тысяч",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := number.NewFormatter(&number.Options{
				Locale:          tc.locale,
				NumberingSystem: "latn",
				Style:           "decimal",
				Notation:        "compact",
				CompactDisplay:  tc.compactDisplay,
				UseGrouping:     "min2",
				SignDisplay:     "auto",
				Digits:          digits,
			})
			parts, _ := f.FormatRangeLimited(nil, number.Parse(nil, tc.x), number.Parse(nil, tc.y), math.MaxInt, math.MaxInt)
			var b strings.Builder
			for _, p := range parts {
				b.WriteString(p.Value)
			}
			if got := b.String(); got != tc.want {
				t.Errorf("FormatRange(%s, %s) = %q, want %q", tc.x, tc.y, got, tc.want)
			}
		})
	}
}

func TestFormatLimitedStrictBounds(t *testing.T) {
	f := number.NewFormatter(&number.Options{
		Locale:                "en-US",
		NumberingSystem:       "latn",
		Style:                 "decimal",
		Notation:              "standard",
		UseGrouping:           "auto",
		SignDisplay:           "auto",
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 0,
		MaximumFractionDigits: 3,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	})
	huge := number.FromInteger(nil, "1"+strings.Repeat("0", 50000))
	huge2 := number.FromInteger(nil, "2"+strings.Repeat("0", 50000))

	for _, limit := range []int{-1, 0} {
		var polls int
		p := poll.Func(func() { polls++ })

		if ps, ok := f.FormatLimited(p, huge, limit, 10); ok || ps != nil {
			t.Errorf("FormatLimited(huge, maxBytes=%d, 10) = (%d parts, %v), want (nil, false)", limit, len(ps), ok)
		}
		if ps, ok := f.FormatLimited(p, huge, 10, limit); ok || ps != nil {
			t.Errorf("FormatLimited(huge, 10, maxParts=%d) = (%d parts, %v), want (nil, false)", limit, len(ps), ok)
		}
		if s, ok := f.FormatToStringLimited(p, huge, limit); ok || s != "" {
			t.Errorf("FormatToStringLimited(huge, maxBytes=%d) = (%d bytes, %v), want (\"\", false)", limit, len(s), ok)
		}
		if ps, ok := f.FormatRangeLimited(p, huge, huge2, limit, 10); ok || ps != nil {
			t.Errorf("FormatRangeLimited(huge, huge2, maxBytes=%d, 10) = (%d parts, %v), want (nil, false)", limit, len(ps), ok)
		}
		if ps, ok := f.FormatRangeLimited(p, huge, huge2, 10, limit); ok || ps != nil {
			t.Errorf("FormatRangeLimited(huge, huge2, 10, maxParts=%d) = (%d parts, %v), want (nil, false)", limit, len(ps), ok)
		}
		if s, ok := f.FormatRangeToStringLimited(p, huge, huge2, limit); ok || s != "" {
			t.Errorf("FormatRangeToStringLimited(huge, huge2, maxBytes=%d) = (%d bytes, %v), want (\"\", false)", limit, len(s), ok)
		}
		if polls != 0 {
			t.Errorf("limit=%d polled %d times, want 0", limit, polls)
		}
	}

	// Unbounded convenience wrappers continue to succeed via math.MaxInt.
	x := number.FromFloat(1234.5)
	y := number.FromFloat(6789.5)
	if got := number.String(nil, f.Format(nil, x)); got != "1,234.5" {
		t.Errorf("String(Format(1234.5)) = %q, want %q", got, "1,234.5")
	}
	if got := mustFormatToString(f, nil, x); got != "1,234.5" {
		t.Errorf("FormatToString(1234.5) = %q, want %q", got, "1,234.5")
	}
	if got, _ := f.FormatRangeLimited(nil, x, y, math.MaxInt, math.MaxInt); len(got) == 0 {
		t.Errorf("FormatRangeLimited(1234.5, 6789.5) returned empty parts")
	}
}

func TestParseLongFraction(t *testing.T) {
	input := "12." + strings.Repeat("3", poll.Chunk) + "40"
	var count int
	d := number.Parse(poll.Func(func() { count++ }), input)
	if count < 2*poll.Chunk/poll.Interval {
		t.Errorf("only %d polls scanning and copying digits", count)
	}
	if d.String() != input[:len(input)-1] {
		t.Error("long fraction lost significant digits")
	}
}

func TestNumberPartBacking(t *testing.T) {
	check := func(t *testing.T, makePart func() (weak.Pointer[byte], string)) {
		t.Helper()
		ref, part := makePart()
		if len(part) != 20 {
			t.Fatalf("expected a 20-digit part, got %d digits", len(part))
		}
		runtime.GC()
		runtime.GC()
		if ref.Value() != nil {
			t.Error("part retains the original digit buffer")
		}
		runtime.KeepAlive(part)
	}
	t.Run("coefficient", func(t *testing.T) {
		check(t, func() (weak.Pointer[byte], string) {
			x := number.Parse(nil, "12345678901234567890."+strings.Repeat("1", 1<<20))
			d := number.Digits{
				MinimumIntegerDigits: 1,
				RoundingType:         number.FractionDigits,
				RoundingIncrement:    1,
				RoundingMode:         "halfExpand",
			}
			s, _ := d.FormatToString(nil, x)
			return weak.Make(unsafe.StringData(x.Coefficient())), s
		})
	})
	t.Run("fraction", func(t *testing.T) {
		check(t, func() (weak.Pointer[byte], string) {
			f := number.NewFormatter(&number.Options{
				Locale:          "en",
				NumberingSystem: "latn",
				Style:           "decimal",
				UseGrouping:     "auto",
				Notation:        "standard",
			})
			s := strings.Repeat("9", 1<<15) + "." + strings.Repeat("0", 20)
			parts := f.DigitParts(s)
			return weak.Make(unsafe.StringData(s)), parts[len(parts)-1].Value
		})
	})
}

func TestNumberPartTrimmedCoefficient(t *testing.T) {
	input := strings.Repeat(" ", 12278) + "123456789" + strings.Repeat("1", 4086) + "e-4086"
	x := number.Parse(nil, input)
	d := number.Digits{
		RoundingIncrement: 1,
	}
	s, _ := d.FormatToString(nil, x)
	ref := weak.Make(unsafe.StringData(input))
	runtime.GC()
	runtime.GC()
	if ref.Value() != nil {
		t.Error("rounded digits retained the untrimmed input")
	}
	if s != "123456789" {
		t.Errorf("got %q, want 123456789", s)
	}
}
