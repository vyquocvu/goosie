// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package number

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// roundingType is the [[roundingType]] of an Intl.NumberFormat or Intl.PluralRules.
type roundingType int

const (
	FractionDigits roundingType = iota
	SignificantDigits
	MorePrecision
	LessPrecision
)

// Digits holds the options that SetNumberFormatDigitOptions resolves, which decide how
// FormatNumericToString rounds a number.
type Digits struct {
	MinimumIntegerDigits     int
	MinimumFractionDigits    int
	MaximumFractionDigits    int
	MinimumSignificantDigits int
	MaximumSignificantDigits int
	RoundingType             roundingType
	RoundingIncrement        int
	// RoundingMode is the identifier of a rounding mode, such as "halfExpand".
	RoundingMode string
	// StripIfInteger is whether [[TrailingZeroDisplay]] is "stripIfInteger".
	StripIfInteger bool
}

// FormatToString implements FormatNumericToString for the finite x, calling poller
// periodically for large numbers.
func (d *Digits) FormatToString(poller poll.Poller, x Decimal) (string, Decimal) {
	text, rounded := d.formatToString(poller, x)
	return text.Str, rounded
}

func (d *Digits) formatToString(poller poll.Poller, x Decimal) (wtf8.BackedString, Decimal) {
	neg := x.neg
	x = x.abs()
	m := unsignedRoundingModeOf(d.RoundingMode, neg)
	var result rawResult
	switch d.RoundingType {
	case SignificantDigits:
		result = toRawPrecision(poller, x, d.MinimumSignificantDigits, d.MaximumSignificantDigits, m)
	case FractionDigits:
		result = toRawFixed(poller, x, d.MinimumFractionDigits, d.MaximumFractionDigits, d.RoundingIncrement, m)
	default:
		sr := toRawPrecision(poller, x, d.MinimumSignificantDigits, d.MaximumSignificantDigits, m)
		fr := toRawFixed(poller, x, d.MinimumFractionDigits, d.MaximumFractionDigits, d.RoundingIncrement, m)
		fixedIsMorePrecise := fr.roundingMagnitude < sr.roundingMagnitude
		switch {
		case d.RoundingType == MorePrecision && fixedIsMorePrecise:
			result = fr
		case d.RoundingType == LessPrecision && !fixedIsMorePrecise:
			result = fr
		default:
			result = sr
		}
	}
	rounded := result.roundedNumber
	s := result.formattedString.Str
	if d.StripIfInteger && rounded.exp >= 0 {
		s, _, _ = strings.Cut(s, ".")
	}
	if n := d.MinimumIntegerDigits - result.integerDigits; n > 0 {
		s = concatLeadingZeros(poller, "", n, s)
	}
	rounded.neg = neg
	return wtf8.NewBackedString(poller, s, result.formattedString.Backing), rounded
}
