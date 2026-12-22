// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package duration

// Format implements PartitionDurationFormatPattern.
func (o *Options) Format(d *Duration) []part {
	return NewFormatter(*o).Format(d)
}

type Part = part
