// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package bytecode_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode/internal/opgen"
)

func TestGeneratedOpcodesUpToDate(t *testing.T) {
	want, err := opgen.Generate()
	if err != nil {
		t.Fatalf("opgen.Generate: %v", err)
	}
	got, err := os.ReadFile("opcodesgen.go")
	if err != nil {
		t.Fatalf("ReadFile(opcodesgen.go): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Error("opcodesgen.go is out of date; run `go generate ./internal/bytecode/...`")
	}
}
