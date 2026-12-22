// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package datetime

// NewJSZone constructs a jsZone with the given IANA identifier for testing.
func NewJSZone(id string) TimeZone {
	return jsZone{
		id: id,
	}
}
