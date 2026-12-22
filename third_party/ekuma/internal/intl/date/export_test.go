// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package date

import "github.com/hajimehoshi/ekuma/internal/temporal"

// Pattern returns the pattern of f.
func (f *Format) Pattern() string {
	return f.items.String()
}

// FormatPattern formats t (Unix milliseconds) directly with the LDML pattern pat.
func FormatPattern(l, cal, nu, pat string, tz temporal.TimeZone, t int64) string {
	tag := parseLocale(l).WithKeyword("nu", nu)
	p := parsePattern(pat)
	f := newFormat(tag, cal, p)
	f.numbers = f.patternNumbers(p)
	return NewFormatter(f, nu, tz).FormatLocaleText(t)
}
