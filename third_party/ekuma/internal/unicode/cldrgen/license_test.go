// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package cldrgen_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/unicode/cldrgen"
)

func TestCopyright(t *testing.T) {
	t.Parallel()
	const releaseLicense = `UNICODE LICENSE V3

COPYRIGHT AND PERMISSION NOTICE

Copyright © 1991-2026 Unicode, Inc.

NOTICE TO USER: Carefully read the following legal agreement.
Permission is hereby granted.
SPDX-License-Identifier: Unicode-3.0
`

	dir := t.TempDir()
	licensePath := filepath.Join(dir, "LICENSE")
	noticePath := filepath.Join(dir, "NOTICE")
	if err := os.WriteFile(licensePath, []byte("Header\nNOTICE TO USER: Carefully read the following legal agreement.\nPermission is hereby granted.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noticePath, []byte("CLDR\nCopyright © 1991-2026 Unicode, Inc.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := cldrgen.Copyright([]byte(releaseLicense), licensePath, noticePath)
	if err != nil {
		t.Fatalf("Copyright valid: %v", err)
	}
	if want := "1991-2026 Unicode, Inc."; got != want {
		t.Errorf("Copyright = %q, want %q", got, want)
	}

	if _, err := cldrgen.Copyright([]byte("no markers"), licensePath, noticePath); err == nil {
		t.Error("Copyright with missing markers succeeded, want error")
	}

	badLicense := filepath.Join(dir, "BAD_LICENSE")
	if err := os.WriteFile(badLicense, []byte("different license text\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := cldrgen.Copyright([]byte(releaseLicense), badLicense, noticePath); err == nil {
		t.Error("Copyright with mismatched license succeeded, want error")
	}

	badNotice := filepath.Join(dir, "BAD_NOTICE")
	if err := os.WriteFile(badNotice, []byte("Copyright © 1991-2020 Unicode, Inc.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := cldrgen.Copyright([]byte(releaseLicense), licensePath, badNotice); err == nil {
		t.Error("Copyright with mismatched notice succeeded, want error")
	}
}
