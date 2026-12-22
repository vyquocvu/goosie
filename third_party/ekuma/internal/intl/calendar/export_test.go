// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package calendar

var Canonicalize = canonicalize

type (
	Date      = date
	MonthCode = monthCode
)

func (c *Calendar) EpochDays(y, m, day int) int64 {
	return c.epochDays(y, m, day)
}
