// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package parser_test

import (
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func BenchmarkParseTopLevelParenAssigns(b *testing.B) {
	src := wtf8.String(strings.Repeat("(x++);\n", 400))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := parser.ParseScript(src, parser.Options{}); err != nil {
			b.Fatal(err)
		}
	}
}
