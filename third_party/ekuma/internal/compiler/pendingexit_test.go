// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestPendingExitDeduplication(t *testing.T) {
	depth := 200
	exits := 500
	if runtime.GOARCH == "wasm" {
		depth = 50
		exits = 200
	}

	t.Run("TryFinallyBreakContinue", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("function f(c) { L: for (;;) { ")
		for range depth {
			b.WriteString("try { ")
		}
		for range exits {
			b.WriteString("if (c) break L; if (c) continue L; ")
		}
		for range depth {
			b.WriteString("} finally {} ")
		}
		b.WriteString("} }")
		f := compileF(t, b.String())
		// Without deduplication, each of the depth finally blocks emits dispatch and exit
		// code for every break and continue (O(depth * exits)).
		maxCode := 30*depth + 20*exits + 100
		if len(f.Code) > maxCode {
			t.Errorf("len(Code) = %d, want <= %d", len(f.Code), maxCode)
		}
	})

	t.Run("ForOfBreakReturn", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("function f(xs, c) { L: for (const a of xs) { ")
		for range depth {
			b.WriteString("for (const x of xs) { ")
		}
		for range exits {
			b.WriteString("if (c) break L; if (c) return 1; ")
		}
		for range depth {
			b.WriteString("} ")
		}
		b.WriteString("} }")
		f := compileF(t, b.String())
		maxCode := 30*depth + 20*exits + 100
		if len(f.Code) > maxCode {
			t.Errorf("len(Code) = %d, want <= %d", len(f.Code), maxCode)
		}
	})

	t.Run("ForAwaitOfBreak", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("async function f(xs, c) { L: for await (const a of xs) { ")
		for range depth {
			b.WriteString("for await (const x of xs) { ")
		}
		for range exits {
			b.WriteString("if (c) break L; ")
		}
		for range depth {
			b.WriteString("} ")
		}
		b.WriteString("} }")
		f := compileF(t, b.String())
		maxCode := 30*depth + 20*exits + 100
		if len(f.Code) > maxCode {
			t.Errorf("len(Code) = %d, want <= %d", len(f.Code), maxCode)
		}
	})
}

func TestPendingExitCancellation(t *testing.T) {
	depth := 200
	if runtime.GOARCH == "wasm" {
		depth = 50
	}

	for _, tc := range []struct {
		name  string
		build func(depth int) string
	}{
		{
			name: "TryFinally",
			build: func(depth int) string {
				var b strings.Builder
				b.WriteString("function f(c) { ")
				for i := range depth {
					b.WriteString("L")
					b.WriteString(strconv.Itoa(i))
					b.WriteString(": for (;;) { try { ")
				}
				for i := range depth {
					b.WriteString("if (c) break L")
					b.WriteString(strconv.Itoa(i))
					b.WriteString("; ")
				}
				for range depth {
					b.WriteString("} finally {} } ")
				}
				b.WriteString("}")
				return b.String()
			},
		},
		{
			name: "ForOf",
			build: func(depth int) string {
				var b strings.Builder
				b.WriteString("function f(xs, c) { ")
				for i := range depth {
					b.WriteString("L")
					b.WriteString(strconv.Itoa(i))
					b.WriteString(": for (const x of xs) { ")
				}
				for i := range depth {
					b.WriteString("if (c) break L")
					b.WriteString(strconv.Itoa(i))
					b.WriteString("; ")
				}
				for range depth {
					b.WriteString("} ")
				}
				b.WriteString("}")
				return b.String()
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := parser.ParseScript(wtf8.String(tc.build(depth)), parser.Options{})
			if err != nil {
				t.Fatal(err)
			}
			type aborted struct{}
			var polls int
			var didAbort bool
			func() {
				defer func() {
					if r := recover(); r != nil {
						if _, ok := r.(aborted); ok {
							didAbort = true
							return
						}
						panic(r)
					}
				}()
				_, err = compiler.CompileScript(poll.Func(func() {
					polls++
					panic(aborted{})
				}), prog, "cancel.js")
			}()
			if runtime.GOARCH != "wasm" {
				if polls == 0 || !didAbort {
					t.Errorf("polls = %d, didAbort = %v, want poll-triggered abort", polls, didAbort)
				}
			}
		})
	}
}
