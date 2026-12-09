package userscript

import (
	"testing"
)

func TestParseUserScript(t *testing.T) {
	content := `// ==UserScript==
// @name Test Script
// @match https://example.com/*
// @run-at document-start
// ==/UserScript==
console.log("hello");
`
	script, err := Parse(content, "test.user.js")
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if script.Name != "Test Script" {
		t.Errorf("Name = %q, want 'Test Script'", script.Name)
	}
	if script.RunAt != RunAtDocumentStart {
		t.Errorf("RunAt = %q, want document-start", script.RunAt)
	}
	if len(script.Matches) != 1 || script.Matches[0] != "https://example.com/*" {
		t.Errorf("Matches = %v", script.Matches)
	}
	if !script.MatchesURL("https://example.com/foo") {
		t.Error("expected script to match https://example.com/foo")
	}
}
