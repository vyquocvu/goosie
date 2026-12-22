// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestTypedArrayJoinOverflows(t *testing.T) {
	sep1K := wtf8.String(strings.Repeat("x", 1024))
	sep1M := wtf8.String(strings.Repeat("y", 1<<20))
	var joinPairBuf wtf8.Buffer
	joinPairBuf.WriteRune(0xDC00)
	joinPairBuf.WriteRune(0xD800)
	joinPairSep := joinPairBuf.String()

	maxSep1M := limits.MaxStringLength / len(sep1M)
	maxSep1K := limits.MaxStringLength / len(sep1K)
	cases := []struct {
		name string
		n    int
		live int
		sep  wtf8.String
		want bool
	}{
		{
			name: "separators_alone_overflow",
			n:    maxSep1M + 2,
			live: maxSep1M + 2,
			sep:  sep1M,
			want: true,
		},
		{
			name: "separators_fit_but_live_elements_overflow",
			n:    maxSep1K + 1,
			live: maxSep1K + 1,
			sep:  sep1K,
			want: true,
		},
		{
			name: "detached_separators_fit",
			n:    maxSep1K + 1,
			live: 0,
			sep:  sep1K,
			want: false,
		},
		{
			name: "surrogate_joining_separator_fits_at_boundary",
			n:    (limits.MaxStringLength-6)/4 + 2,
			live: 0,
			sep:  joinPairSep,
			want: false,
		},
		{
			name: "surrogate_joining_separator_overflows_past_boundary",
			n:    (limits.MaxStringLength-6)/4 + 3,
			live: 0,
			sep:  joinPairSep,
			want: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := builtin.TypedArrayJoinOverflows(tc.n, tc.live, tc.sep); got != tc.want {
				t.Errorf("TypedArrayJoinOverflows(%d, %d, len=%d) = %v, want %v", tc.n, tc.live, len(tc.sep), got, tc.want)
			}
		})
	}
}

func TestJoinSeparatorsOverflow(t *testing.T) {
	sep1M := wtf8.String(strings.Repeat("y", 1<<20))
	var joinPairBuf wtf8.Buffer
	joinPairBuf.WriteRune(0xDC00)
	joinPairBuf.WriteRune(0xD800)
	joinPairSep := joinPairBuf.String()

	maxSep1M := int64(limits.MaxStringLength / len(sep1M))
	cases := []struct {
		name string
		n    int64
		sep  wtf8.String
		want bool
	}{
		{
			name: "within_limit",
			n:    maxSep1M + 1,
			sep:  sep1M,
			want: false,
		},
		{
			name: "exceeds_limit",
			n:    maxSep1M + 2,
			sep:  sep1M,
			want: true,
		},
		{
			name: "huge_array_like",
			n:    (1 << 53) - 1,
			sep:  "ab",
			want: true,
		},
		{
			name: "surrogate_joining_fits",
			n:    int64((limits.MaxStringLength-6)/4 + 2),
			sep:  joinPairSep,
			want: false,
		},
		{
			name: "surrogate_joining_overflows",
			n:    int64((limits.MaxStringLength-6)/4 + 3),
			sep:  joinPairSep,
			want: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := builtin.JoinSeparatorsOverflow(tc.n, tc.sep); got != tc.want {
				t.Errorf("JoinSeparatorsOverflow(%d, len=%d) = %v, want %v", tc.n, len(tc.sep), got, tc.want)
			}
		})
	}
}

func TestArrayJoinSymbolBeforeSeparatorOverflow(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	src := fmt.Sprintf(`
		const sep = "a".repeat(1 << 20);
		const arr = new Array(%d).fill("x");
		arr[1] = Symbol();
		let errName = "";
		try {
			arr.join(sep);
		} catch (e) {
			errName = e.name;
		}
		errName;
	`, limits.MaxStringLength/(1<<20)+3)
	s, err := cx.ParseScript(nil, "join_order.js", wtf8.String(src))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatalf("ScriptEvaluation: %v", err)
	}
	if got, want := string(v.String()), "TypeError"; got != want {
		t.Errorf("error name = %q, want %q", got, want)
	}
}
