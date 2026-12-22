// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package duration formats durations as Intl.DurationFormat does.
package duration

import (
	"math"
	"math/big"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/intl/list"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/intl/number"
	"github.com/hajimehoshi/ekuma/internal/temporal"
	"github.com/hajimehoshi/ekuma/internal/unicode/cldr"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Units are the units of a duration from the largest, in the plural form of Temporal.
var Units = [...]string{
	"years", "months", "weeks", "days", "hours", "minutes", "seconds", "milliseconds",
	"microseconds", "nanoseconds",
}

// Unit indices into [Units] and the arrays indexed like it.
const (
	Years = iota
	Months
	Weeks
	Days
	Hours
	Minutes
	Seconds
	Milliseconds
	Microseconds
	Nanoseconds
)

// UnitOptions is a Duration Unit Options Record.
type UnitOptions struct {
	// Style is "long", "short", "narrow", "numeric", "2-digit" or "fractional".
	Style string
	// Display is "auto" or "always".
	Display string
}

// DigitalFormat holds the locale data of numeric durations.
type DigitalFormat struct {
	HourMinuteSeparator   string
	MinuteSecondSeparator string
	TwoDigitHours         bool
}

// DigitalFormatOf returns the digital format of the CLDR locale l.
func DigitalFormatOf(l locale.CLDR) DigitalFormat {
	hm, _ := locale.LookupField(cldr.UnitData, l, "Dhm")
	ms, _ := locale.LookupField(cldr.UnitData, l, "Dms")
	return DigitalFormat{
		HourMinuteSeparator:   separator(hm, 'h', 'm'),
		MinuteSecondSeparator: separator(ms, 'm', 's'),
		TwoDigitHours:         strings.HasPrefix(hm, "hh"),
	}
}

// separator returns the text between the last a and the first b of the pattern p.
func separator(p string, a, b byte) string {
	i := strings.LastIndexByte(p, a)
	j := strings.IndexByte(p, b)
	if i < 0 || j <= i {
		return ":"
	}
	return strings.Trim(p[i+1:j], "'")
}

// Options holds the resolved options of an Intl.DurationFormat.
type Options struct {
	// Locale is the CLDR locale whose data is used.
	Locale          locale.CLDR
	NumberingSystem string
	// Style is "long", "short", "narrow" or "digital".
	Style string
	Units [len(Units)]UnitOptions
	// FractionalDigits is the number of fractional digits, or -1 when it is undefined.
	FractionalDigits int
	DigitalFormat
}

// part is a part of a formatted duration.
type part struct {
	Type  string
	Value string
	// Unit is the singular unit of a part of a number, or empty.
	Unit string
}

// Duration is a Duration Record. Every field is an integral Number, and no two fields have
// opposite signs.
type Duration [len(Units)]float64

// sign implements DurationSign.
func (d *Duration) sign() int {
	for _, v := range d {
		if v < 0 {
			return -1
		}
		if v > 0 {
			return 1
		}
	}
	return 0
}

// IsValid implements IsValidDuration.
func (d *Duration) IsValid() bool {
	td := temporal.DurationFromFields(*d)
	return temporal.IsValidDuration(&td)
}

func rat(f float64) *big.Rat {
	return new(big.Rat).SetFloat64(f)
}

// Formatter formats durations with resolved [Options] using cached list and number
// formatting state.
type Formatter struct {
	o       Options
	baseNum *number.Formatter
	listFmt *list.Formatter
}

// NewFormatter returns a formatter for o.
func NewFormatter(o Options) *Formatter {
	style := o.Style
	if style == "digital" {
		style = "short"
	}
	no := o.numberOptions()
	return &Formatter{
		o:       o,
		baseNum: number.NewFormatter(&no),
		listFmt: list.NewFormatter(o.Locale, "unit", style),
	}
}

var subsecondDens = [3]*big.Rat{
	big.NewRat(1_000, 1),
	big.NewRat(1_000_000, 1),
	big.NewRat(1_000_000_000, 1),
}

// hasNonZeroFraction reports whether any fractional subsecond unit of d is non-zero.
func (o *Options) hasNonZeroFraction(d *Duration) bool {
	for i := Milliseconds; i <= Nanoseconds; i++ {
		if o.Units[i].Style == "fractional" && d[i] != 0 {
			return true
		}
	}
	return false
}

// fraction implements ComputeFractionalDigits.
func (o *Options) fraction(d *Duration) *big.Rat {
	r := new(big.Rat)
	var tmp big.Rat
	k := 0
	for i := Milliseconds; i <= Nanoseconds; i++ {
		if o.Units[i].Style != "fractional" {
			continue
		}
		if d[i] != 0 {
			tmp.SetFloat64(d[i])
			tmp.Quo(&tmp, subsecondDens[k])
			r.Add(r, &tmp)
		}
		k++
	}
	return r
}

// nextUnitFractional implements NextUnitFractional.
func (o *Options) nextUnitFractional(unit int) bool {
	return unit >= Seconds && unit < Nanoseconds && o.Units[unit+1].Style == "fractional"
}

// decimal returns the exact decimal value of r, which has a denominator that divides 10^9.
func decimal(r *big.Rat) number.Decimal {
	s := strings.TrimRight(r.FloatString(9), "0")
	return number.Parse(nil, strings.TrimSuffix(s, "."))
}

// numberOptions returns the options of a NumberFormat with the default options of the
// constructor, for the locale and the numbering system of o.
func (o *Options) numberOptions() number.Options {
	return number.Options{
		Locale:                o.Locale,
		NumberingSystem:       o.NumberingSystem,
		Style:                 "decimal",
		Notation:              "standard",
		UseGrouping:           "auto",
		SignDisplay:           "auto",
		MinimumIntegerDigits:  1,
		MaximumFractionDigits: 3,
		RoundingType:          number.FractionDigits,
		RoundingIncrement:     1,
		RoundingMode:          "halfExpand",
	}
}

// setFractionDigits sets the fraction digits of the numbers with a fraction to no.
func (o *Options) setFractionDigits(no *number.Options) {
	if o.FractionalDigits < 0 {
		no.MinimumFractionDigits = 0
		no.MaximumFractionDigits = 9
	} else {
		no.MinimumFractionDigits = o.FractionalDigits
		no.MaximumFractionDigits = o.FractionalDigits
	}
	no.RoundingMode = "trunc"
}

// withUnit returns the parts of the number with the singular unit.
func withUnit(parts []number.Part, unit string) []part {
	out := make([]part, len(parts))
	for i, p := range parts {
		out[i] = part{
			Type:  p.Type,
			Value: p.Value,
			Unit:  unit,
		}
	}
	return out
}

// singular returns the singular form of the unit at the index i.
func singular(i int) string {
	return strings.TrimSuffix(Units[i], "s")
}

// formatNumeric implements FormatNumericHours, FormatNumericMinutes and FormatNumericSeconds
// for the unit i. separator is the separator before the number, or empty.
func (f *Formatter) formatNumeric(i int, x number.Decimal, separator string, signDisplayed bool) []part {
	no := f.o.numberOptions()
	if f.o.Units[i].Style == "2-digit" {
		no.MinimumIntegerDigits = 2
	}
	if !signDisplayed {
		no.SignDisplay = "never"
	}
	no.UseGrouping = ""
	if i == Seconds {
		f.o.setFractionDigits(&no)
	}
	numParts := f.baseNum.FormatWithOptions(nil, &no, x)
	unit := singular(i)
	extra := 0
	if separator != "" {
		extra = 1
	}
	out := make([]part, 0, extra+len(numParts))
	if separator != "" {
		out = append(out, part{
			Type:  "literal",
			Value: separator,
		})
	}
	for _, p := range numParts {
		out = append(out, part{
			Type:  p.Type,
			Value: p.Value,
			Unit:  unit,
		})
	}
	return out
}

// negativeZero is -0.
var negativeZero = number.FromFloat(math.Copysign(0, -1))

// formatNumericUnits implements FormatNumericUnits.
func (f *Formatter) formatNumericUnits(d *Duration, first int, signDisplayed bool) []part {
	o := &f.o
	var out []part
	hours, minutes := d[Hours], d[Minutes]
	var secondsNonZero bool
	var secondsDec number.Decimal
	if d[Milliseconds] == 0 && d[Microseconds] == 0 && d[Nanoseconds] == 0 {
		secondsNonZero = d[Seconds] != 0
		if secondsNonZero {
			if math.Abs(d[Seconds]) < 1<<53 {
				secondsDec = number.FromFloat(d[Seconds])
			} else {
				secondsDec = decimal(rat(d[Seconds]))
			}
		}
	} else {
		seconds := rat(d[Seconds])
		seconds.Add(seconds, o.fraction(d))
		secondsNonZero = seconds.Sign() != 0
		if secondsNonZero || o.Units[Seconds].Display == "always" {
			secondsDec = decimal(seconds)
		}
	}
	hoursFormatted := first == Hours && (hours != 0 || o.Units[Hours].Display == "always")
	secondsFormatted := secondsNonZero || o.Units[Seconds].Display == "always"
	minutesFormatted := false
	if first == Hours || first == Minutes {
		minutesFormatted = hoursFormatted && secondsFormatted || minutes != 0 || o.Units[Minutes].Display == "always"
	}
	value := func(v float64) number.Decimal {
		if signDisplayed && v == 0 && d.sign() < 0 {
			return negativeZero
		}
		return number.FromFloat(v)
	}
	if hoursFormatted {
		out = append(out, f.formatNumeric(Hours, value(hours), "", signDisplayed)...)
		signDisplayed = false
	}
	if minutesFormatted {
		sep := ""
		if hoursFormatted {
			sep = o.HourMinuteSeparator
		}
		out = append(out, f.formatNumeric(Minutes, value(minutes), sep, signDisplayed)...)
		signDisplayed = false
	}
	if secondsFormatted {
		sep := ""
		if minutesFormatted {
			sep = o.MinuteSecondSeparator
		}
		out = append(out, f.formatNumeric(Seconds, secondsDec, sep, signDisplayed)...)
	}
	return out
}

// Format implements PartitionDurationFormatPattern.
func (f *Formatter) Format(d *Duration) []part {
	o := &f.o
	var result [][]part
	signDisplayed := true
	for i := range len(Units) {
		uo := o.Units[i]
		if uo.Style == "numeric" || uo.Style == "2-digit" {
			if parts := f.formatNumericUnits(d, i, signDisplayed); len(parts) > 0 {
				result = append(result, parts)
			}
			break
		}
		if !o.nextUnitFractional(i) {
			val := d[i]
			if uo.Display != "always" && val == 0 {
				continue
			}
			no := o.numberOptions()
			var x number.Decimal
			if val == 0 {
				if signDisplayed && d.sign() < 0 {
					x = negativeZero
				}
			} else if math.Abs(val) < 1<<53 {
				x = number.FromFloat(val)
			} else {
				x = decimal(rat(val))
			}
			if signDisplayed {
				signDisplayed = false
			} else {
				no.SignDisplay = "never"
			}
			no.Style = "unit"
			no.Unit = singular(i)
			no.UnitDisplay = uo.Style
			result = append(result, withUnit(f.baseNum.FormatWithOptions(nil, &no, x), singular(i)))
			continue
		}
		no := o.numberOptions()
		o.setFractionDigits(&no)
		var x number.Decimal
		var emit bool
		if !o.hasNonZeroFraction(d) {
			val := d[i]
			if uo.Display == "always" || val != 0 {
				emit = true
				if val == 0 {
					if signDisplayed && d.sign() < 0 {
						x = negativeZero
					}
				} else if math.Abs(val) < 1<<53 {
					x = number.FromFloat(val)
				} else {
					x = decimal(rat(val))
				}
			}
		} else {
			v := rat(d[i])
			v.Add(v, o.fraction(d))
			if uo.Display == "always" || v.Sign() != 0 {
				emit = true
				x = decimal(v)
				if signDisplayed && v.Sign() == 0 && d.sign() < 0 {
					x = negativeZero
				}
			}
		}
		if emit {
			if signDisplayed {
				signDisplayed = false
			} else {
				no.SignDisplay = "never"
			}
			no.Style = "unit"
			no.Unit = singular(i)
			no.UnitDisplay = uo.Style
			result = append(result, withUnit(f.baseNum.FormatWithOptions(nil, &no, x), singular(i)))
		}
		break
	}
	return f.listParts(result)
}

// listParts implements ListFormatParts.
func (f *Formatter) listParts(partitioned [][]part) []part {
	switch len(partitioned) {
	case 0:
		return nil
	case 1:
		return partitioned[0]
	}
	strs := make([]wtf8.String, len(partitioned))
	for i, parts := range partitioned {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Value)
		}
		strs[i] = wtf8.String(b.String())
	}
	var out []part
	j := 0
	for _, lp := range f.listFmt.Format(nil, strs) {
		if lp.Type == "element" {
			out = append(out, partitioned[j]...)
			j++
			continue
		}
		out = append(out, part{
			Type:  "literal",
			Value: string(lp.Value),
		})
	}
	return out
}
