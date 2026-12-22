// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package temporal

import "github.com/hajimehoshi/ekuma/internal/datetime"

// NamedTimeZone returns the named time zone id with the rules of z.
func NamedTimeZone(id string, z datetime.Zone) TimeZone {
	return TimeZone{
		id:      id,
		primary: id,
		zone:    z,
	}
}

var (
	DivToFloat64                       = divToFloat64
	RoundNumberToIncrement             = roundNumberToIncrement
	RoundNumberToIncrementAsIfPositive = roundNumberToIncrementAsIfPositive
	TimeDurationFromComponents         = timeDurationFromComponents
)

func (x Int128) QuoRem(d Int128) (Int128, Int128) {
	return x.quoRem(d)
}

func (x Int128) Neg() Int128 {
	return x.neg()
}

func (x Int128) Sign() int {
	return x.sign()
}

func (x Int128) Abs() Int128 {
	return x.abs()
}

func (x Int128) MulInt64(m int64) Int128 {
	return x.mulInt64(m)
}

func (z TimeZone) PossibleEpochNanoseconds(dt ISODateTime) ([]Int128, error) {
	return z.possibleEpochNanoseconds(dt)
}

const (
	DisambiguationEarlier = disambiguationEarlier
	DisambiguationLater   = disambiguationLater
	DisambiguationReject  = disambiguationReject
	NsPerHour             = nsPerHour
	NsPerMicrosecond      = nsPerMicrosecond
	NsPerMinute           = nsPerMinute
	RoundCeil             = roundCeil
	RoundExpand           = roundExpand
	RoundFloor            = roundFloor
	RoundHalfCeil         = roundHalfCeil
	RoundHalfEven         = roundHalfEven
	RoundHalfFloor        = roundHalfFloor
	RoundHalfTrunc        = roundHalfTrunc
)
