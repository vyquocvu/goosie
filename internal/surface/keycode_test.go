package surface

import "testing"

func TestMacKeyCodeToUIEventsCode(t *testing.T) {
	for _, tc := range []struct {
		keyCode uint16
		want    string
	}{
		{0, "KeyA"},
		{6, "KeyZ"},
		{29, "Digit0"},
		{25, "Digit9"},
		{49, "Space"},
		{36, "Enter"},
		{76, "NumpadEnter"},
		{122, "F1"},
		{118, "F4"},
		{64, "F17"},
		{123, "ArrowLeft"},
		{124, "ArrowRight"},
		{125, "ArrowDown"},
		{126, "ArrowUp"},
		{48, "Tab"},
		{51, "Backspace"},
		{117, "Delete"},
		{53, "Escape"},
		{115, "Home"},
		{119, "End"},
		{116, "PageUp"},
		{121, "PageDown"},
		{200, ""},
		{0xFFFF, ""},
	} {
		if got := MacKeyCodeToUIEventsCode(tc.keyCode); got != tc.want {
			t.Errorf("MacKeyCodeToUIEventsCode(%d) = %q, want %q", tc.keyCode, got, tc.want)
		}
	}
}
