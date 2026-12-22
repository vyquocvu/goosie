// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package datetime_test

import (
	"encoding/binary"
	"errors"
	"math"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/datetime"
)

func buildTZifWithFooter(version byte, footer string) []byte {
	be := binary.BigEndian
	var b []byte
	for range 2 {
		b = append(b, 'T', 'Z', 'i', 'f', version)
		b = append(b, make([]byte, 15+3*4)...)
		b = be.AppendUint32(b, 0) // tzh_timecnt
		b = be.AppendUint32(b, 1) // tzh_typecnt
		b = be.AppendUint32(b, 4) // tzh_charcnt
		b = be.AppendUint32(b, 0) // tt_utoff
		b = append(b, 0, 0)       // tt_isdst, tt_desigidx
		b = append(b, "UTC\x00"...)
	}
	b = append(b, "\n"+footer+"\n"...)
	return b
}

func TestParseTZifRuleTimeBounds(t *testing.T) {
	tests := []struct {
		name   string
		footer string
		wantV2 bool
		wantV3 bool
	}{
		{
			name:   "v2 max 24h",
			footer: "EST5EDT,M3.2.0/0,M11.1.0/24",
			wantV2: true,
			wantV3: true,
		},
		{
			name:   "v2 24:59:59",
			footer: "EST5EDT,M3.2.0/24:59:59,M11.1.0/2",
			wantV2: true,
			wantV3: true,
		},
		{
			name:   "negative rule time",
			footer: "EST5EDT,M3.2.0/-2,M11.1.0/2",
			wantV2: false,
			wantV3: true,
		},
		{
			name:   "explicit positive rule time",
			footer: "EST5EDT,M3.2.0/+2,M11.1.0/2",
			wantV2: false,
			wantV3: true,
		},
		{
			name:   "year-spanning J365/25",
			footer: "EST5EDT,0/0,J365/25",
			wantV2: false,
			wantV3: true,
		},
		{
			name:   "hour 25 on M rule",
			footer: "EST5EDT,M3.2.0/25,M11.1.0/2",
			wantV2: false,
			wantV3: true,
		},
		{
			name:   "3-digit leading-zero hour",
			footer: "EST5EDT,M3.2.0/002,M11.1.0/2",
			wantV2: false,
			wantV3: true,
		},
		{
			name:   "v3 max +167h",
			footer: "EST5EDT,M3.2.0/167,M11.1.0/2",
			wantV2: false,
			wantV3: true,
		},
		{
			name:   "v3 max -167h",
			footer: "EST5EDT,M3.2.0/-167,M11.1.0/2",
			wantV2: false,
			wantV3: true,
		},
		{
			name:   "above v3 max 168h",
			footer: "EST5EDT,M3.2.0/168,M11.1.0/2",
			wantV2: false,
			wantV3: false,
		},
		{
			name:   "4-digit hour",
			footer: "EST5EDT,M3.2.0/0100,M11.1.0/2",
			wantV2: false,
			wantV3: false,
		},
		{
			name:   "3-digit minutes",
			footer: "EST5EDT,M3.2.0/2:000,M11.1.0/2",
			wantV2: false,
			wantV3: false,
		},
		{
			name:   "3-digit seconds",
			footer: "EST5EDT,M3.2.0/2:00:000,M11.1.0/2",
			wantV2: false,
			wantV3: false,
		},
	}
	for _, tc := range tests {
		for _, v := range []struct {
			ver  byte
			want bool
		}{
			{
				ver:  '2',
				want: tc.wantV2,
			},
			{
				ver:  '3',
				want: tc.wantV3,
			},
		} {
			t.Run(tc.name+"/v"+string(v.ver), func(t *testing.T) {
				_, err := datetime.ParseTZif(buildTZifWithFooter(v.ver, tc.footer))
				if v.want {
					if err != nil {
						t.Errorf("ParseTZif(v%c, %q) failed: %v", v.ver, tc.footer, err)
					}
				} else if !errors.Is(err, datetime.ErrInvalidTZif) {
					t.Errorf("ParseTZif(v%c, %q) err = %v, want ErrInvalidTZif", v.ver, tc.footer, err)
				}
			})
		}
	}
}

func buildTZifV1(utoff int32, isDST byte, abbrev []byte) []byte {
	be := binary.BigEndian
	var b []byte
	b = append(b, 'T', 'Z', 'i', 'f', 0)
	b = append(b, make([]byte, 15+3*4)...)
	b = be.AppendUint32(b, 0)                   // tzh_timecnt
	b = be.AppendUint32(b, 1)                   // tzh_typecnt
	b = be.AppendUint32(b, uint32(len(abbrev))) // tzh_charcnt
	b = be.AppendUint32(b, uint32(utoff))       // tt_utoff
	b = append(b, isDST, 0)                     // tt_isdst, tt_desigidx
	b = append(b, abbrev...)
	return b
}

func buildTZifTwoBlock(v1, v2 byte, utoff int32, isDST byte, abbrev []byte, footer []byte) []byte {
	be := binary.BigEndian
	var b []byte
	for _, ver := range []byte{v1, v2} {
		b = append(b, 'T', 'Z', 'i', 'f', ver)
		b = append(b, make([]byte, 15+3*4)...)
		b = be.AppendUint32(b, 0)                   // tzh_timecnt
		b = be.AppendUint32(b, 1)                   // tzh_typecnt
		b = be.AppendUint32(b, uint32(len(abbrev))) // tzh_charcnt
		b = be.AppendUint32(b, uint32(utoff))       // tt_utoff
		b = append(b, isDST, 0)                     // tt_isdst, tt_desigidx
		b = append(b, abbrev...)
	}
	b = append(b, footer...)
	return b
}

func TestParseTZifRFC9636Validation(t *testing.T) {
	tests := []struct {
		name   string
		data   []byte
		wantOK bool
	}{
		{
			name:   "valid v1 exact length",
			data:   buildTZifV1(0, 0, []byte("UTC\x00")),
			wantOK: true,
		},
		{
			name:   "valid v2 empty footer",
			data:   buildTZifTwoBlock('2', '2', 0, 0, []byte("UTC\x00"), []byte("\n\n")),
			wantOK: true,
		},
		{
			name:   "v3 stdoffset > 24h",
			data:   buildTZifWithFooter('3', "<+25>-25"),
			wantOK: false,
		},
		{
			name:   "v3 stdoffset 24:00:01",
			data:   buildTZifWithFooter('3', "<+24>-24:00:01"),
			wantOK: false,
		},
		{
			name:   "v3 dstoffset > 24h",
			data:   buildTZifWithFooter('3', "EST5EDT-25,M3.2.0,M11.1.0"),
			wantOK: false,
		},
		{
			name:   "v1 trailing bytes",
			data:   append(buildTZifV1(0, 0, []byte("UTC\x00")), 0),
			wantOK: false,
		},
		{
			name:   "v2 missing footer",
			data:   buildTZifTwoBlock('2', '2', 0, 0, []byte("UTC\x00"), nil),
			wantOK: false,
		},
		{
			name:   "v1/v2+ version mismatch",
			data:   buildTZifTwoBlock('2', '3', 0, 0, []byte("UTC\x00"), []byte("\nUTC0\n")),
			wantOK: false,
		},
		{
			name:   "utoff == MinInt32",
			data:   buildTZifTwoBlock('2', '2', math.MinInt32, 0, []byte("UTC\x00"), []byte("\nUTC0\n")),
			wantOK: false,
		},
		{
			name:   "isdst > 1",
			data:   buildTZifTwoBlock('2', '2', 0, 2, []byte("UTC\x00"), []byte("\nUTC0\n")),
			wantOK: false,
		},
		{
			name:   "unterminated designation string",
			data:   buildTZifTwoBlock('2', '2', 0, 0, []byte("UTC"), []byte("\nUTC0\n")),
			wantOK: false,
		},
		{
			name:   "NUL inside footer",
			data:   buildTZifTwoBlock('2', '2', 0, 0, []byte("UTC\x00"), []byte("\nUTC0\x00\n")),
			wantOK: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := datetime.ParseTZif(tc.data)
			if tc.wantOK {
				if err != nil {
					t.Errorf("ParseTZif failed: %v", err)
				}
				return
			}
			if !errors.Is(err, datetime.ErrInvalidTZif) {
				t.Errorf("ParseTZif err = %v, want ErrInvalidTZif", err)
			}
		})
	}
}
