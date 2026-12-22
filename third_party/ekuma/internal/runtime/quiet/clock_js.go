// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/datetime"
)

// defaultTimeZone reports no host-free local time zone on js.
func (q Context) defaultTimeZone() (datetime.TimeZone, bool) {
	return nil, false
}
