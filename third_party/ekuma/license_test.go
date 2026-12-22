// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// readLeadingSPDX reads the leading comments of path (before the package clause) and returns the
// SPDX-License-Identifier value (empty if absent), whether a leading SPDX-FileCopyrightText header
// is present, and whether a Code generated header is present.
func readLeadingSPDX(path string) (spdx string, hasCopyright, generated bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, false, err
	}
	defer f.Close()

	const (
		spdxPrefix      = "// SPDX-License-Identifier:"
		copyrightPrefix = "// SPDX-FileCopyrightText:"
	)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "package ") {
			break
		}
		if rest, ok := strings.CutPrefix(line, spdxPrefix); ok && spdx == "" {
			spdx = strings.TrimSpace(rest)
		}
		if rest, ok := strings.CutPrefix(line, copyrightPrefix); ok && strings.TrimSpace(rest) != "" {
			hasCopyright = true
		}
		if strings.HasPrefix(line, "// Code generated ") {
			generated = true
		}
	}
	if err := scanner.Err(); err != nil {
		return "", false, false, err
	}
	return spdx, hasCopyright, generated, nil
}

func shouldSkipLicenseDir(name string) bool {
	switch name {
	case ".git", ".claude", "_investigation", "_optimization", ".test262", ".v8":
		return true
	}
	return strings.HasPrefix(name, ".icu")
}

func TestLicenseSPDXHeaders(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("repository filesystem walk is unsupported on js/wasm")
	}
	unicodeTables := map[string]bool{
		"internal/unicode/collation/tables.go":      true,
		"internal/xstrings/casetables.go":           true,
		"internal/regexp/tables.go":                 true,
		"internal/intl/segment/tables.go":           true,
		"internal/intl/calendar/years.go":           true,
		"internal/intl/calendar/persian.go":         true,
		"internal/datetime/windowszones_windows.go": true,
	}
	mitTables := map[string]bool{
		"internal/intl/calendar/qinghistory.go":   true,
		"internal/intl/calendar/koreanhistory.go": true,
	}

	seenUnicode := map[string]bool{}
	seenMIT := map[string]bool{}
	var cldrGeneratedCount int

	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path != "." && shouldSkipLicenseDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}

		rel := filepath.ToSlash(path)
		spdx, hasCopyright, generated, err := readLeadingSPDX(path)
		if err != nil {
			t.Errorf("%s: read header: %v", rel, err)
			return nil
		}
		if spdx == "" {
			t.Errorf("%s: missing SPDX-License-Identifier header", rel)
			return nil
		}
		if !hasCopyright {
			t.Errorf("%s: missing SPDX-FileCopyrightText header", rel)
		}

		if strings.HasPrefix(rel, "internal/unicode/cldr/") && generated {
			cldrGeneratedCount++
			if spdx != "Unicode-3.0" {
				t.Errorf("%s: got SPDX-License-Identifier %q, want %q", rel, spdx, "Unicode-3.0")
			}
			return nil
		}
		if unicodeTables[rel] {
			seenUnicode[rel] = true
			if spdx != "Unicode-3.0" {
				t.Errorf("%s: got SPDX-License-Identifier %q, want %q", rel, spdx, "Unicode-3.0")
			}
			return nil
		}
		if mitTables[rel] {
			seenMIT[rel] = true
			if spdx != "MIT" {
				t.Errorf("%s: got SPDX-License-Identifier %q, want %q", rel, spdx, "MIT")
			}
			return nil
		}
		if spdx != "0BSD" {
			t.Errorf("%s: got SPDX-License-Identifier %q, want %q", rel, spdx, "0BSD")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repository: %v", err)
	}

	if cldrGeneratedCount == 0 {
		t.Error("found no generated files under internal/unicode/cldr/")
	}
	for rel := range unicodeTables {
		if !seenUnicode[rel] {
			t.Errorf("expected Unicode data table %s was not found", rel)
		}
	}
	for rel := range mitTables {
		if !seenMIT[rel] {
			t.Errorf("expected MIT data table %s was not found", rel)
		}
	}
}

func TestLicenseDistributionNotices(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("repository filesystem walk is unsupported on js/wasm")
	}
	const distributionPath = "docs/distribution.md"
	data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	content := string(data)
	_, after, ok := strings.Cut(content, "\n## License\n")
	if !ok {
		t.Fatal("README.md has no ## License section")
	}
	if section, _, cut := strings.Cut(after, "\n## "); cut {
		after = section
	}

	if !strings.Contains(after, "]("+distributionPath+")") {
		t.Errorf("README.md ## License section does not link to %s", distributionPath)
	}

	data, err = os.ReadFile(distributionPath)
	if err != nil {
		t.Fatalf("read %s: %v", distributionPath, err)
	}
	linkRe := regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)
	matches := linkRe.FindAllStringSubmatch(string(data), -1)
	if len(matches) == 0 {
		t.Fatalf("found no links in %s", distributionPath)
	}

	linked := map[string]bool{}
	var checked int
	for _, m := range matches {
		target := strings.TrimSpace(m[1])
		if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
			continue
		}
		checked++
		path := filepath.Join(filepath.Dir(distributionPath), filepath.FromSlash(target))
		linked[filepath.ToSlash(path)] = true
		info, err := os.Stat(path)
		if err != nil {
			t.Errorf("%s link %q: %v", distributionPath, target, err)
			continue
		}
		if info.IsDir() {
			t.Errorf("%s link %q is a directory, want file", distributionPath, target)
			continue
		}
		if info.Size() == 0 {
			t.Errorf("%s link %q is empty", distributionPath, target)
		}
	}
	if checked == 0 {
		t.Errorf("found no relative notice or license file links in %s", distributionPath)
	}

	err = filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path != "." && shouldSkipLicenseDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasPrefix(name, "LICENSE") && !strings.HasPrefix(name, "NOTICE") {
			return nil
		}
		rel := filepath.ToSlash(path)
		if !linked[rel] {
			t.Errorf("license/notice file %s is not linked from %s", rel, distributionPath)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repository: %v", err)
	}
}
