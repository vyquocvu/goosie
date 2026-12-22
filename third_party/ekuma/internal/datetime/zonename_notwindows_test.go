// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !windows && !js

package datetime_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/datetime"
)

func TestParseEtcTimezone(t *testing.T) {
	if _, _, _, ok := datetime.LoadZone("America/New_York"); !ok {
		t.Skip("no time zone database")
	}
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "trimmed newline",
			data: "America/New_York\n",
			want: "America/New_York",
		},
		{
			name: "surrounding ASCII whitespace and case normalization",
			data: " \tasia/tokyo\r\n ",
			want: "Asia/Tokyo",
		},
		{
			name: "empty",
			data: "  \t\r\n",
			want: "",
		},
		{
			name: "unknown zone",
			data: "Not/A_Zone\n",
			want: "",
		},
		{
			name: "disallowed Factory zone",
			data: "Factory\n",
			want: "",
		},
		{
			name: "trailing garbage",
			data: "UTC extra\n",
			want: "",
		},
	}
	for _, tt := range tests {
		if got := datetime.ParseEtcTimezone([]byte(tt.data)); got != tt.want {
			t.Errorf("%s: ParseEtcTimezone(%q) = %q, want %q", tt.name, tt.data, got, tt.want)
		}
	}
}
