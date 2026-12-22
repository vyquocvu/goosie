// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build ignore

package main

import (
	"fmt"
	"os"

	"github.com/hajimehoshi/ekuma/internal/bytecode/internal/opgen"
)

func main() {
	src, err := opgen.Generate()
	if err != nil {
		fmt.Fprintf(os.Stderr, "opgen: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile("opcodesgen.go", src, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "write opcodesgen.go: %v\n", err)
		os.Exit(1)
	}
}
