// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package archtest_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// loadAllowlistTSV reads a sorted two-column TSV allowlist (<symbol>\t<justification>) from
// testdata/name, ignoring blank lines and '#' comments. It fails t on malformed lines,
// duplicate symbols, or unsorted entries.
func loadAllowlistTSV(t *testing.T, name string) map[string]string {
	t.Helper()
	path := filepath.Join("testdata", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	out := map[string]string{}
	var prev string
	lineNum := 0
	for line := range strings.Lines(string(data)) {
		lineNum++
		line = strings.TrimRight(line, "\r\n")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		sym, reason, ok := strings.Cut(line, "\t")
		if !ok || strings.Contains(reason, "\t") {
			t.Fatalf("%s:%d: expected <symbol>\\t<justification>, got %q", path, lineNum, line)
		}
		sym = strings.TrimSpace(sym)
		reason = strings.TrimSpace(reason)
		if sym == "" || reason == "" {
			t.Fatalf("%s:%d: symbol and justification must be non-empty", path, lineNum)
		}
		if _, dup := out[sym]; dup {
			t.Fatalf("%s:%d: duplicate symbol %q", path, lineNum, sym)
		}
		if prev != "" && sym < prev {
			t.Fatalf("%s:%d: unsorted symbol %q after %q", path, lineNum, sym, prev)
		}
		out[sym] = reason
		prev = sym
	}
	return out
}
