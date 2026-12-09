package layout

import (
	"testing"
)

func TestNormalizedControlLabel(t *testing.T) {
	if got := normalizedControlLabel("  hello   world  "); got != "hello world" {
		t.Errorf("normalizedControlLabel = %q, want 'hello world'", got)
	}

	if got := applyTextTransform("hello", "uppercase"); got != "HELLO" {
		t.Errorf("applyTextTransform = %q, want 'HELLO'", got)
	}

	if got := collapseWhitespace("   foo\n\tbar   "); got != " foo bar " {
		t.Errorf("collapseWhitespace = %q", got)
	}
}

func TestApplyTextTransformExtra(t *testing.T) {
	if got := applyTextTransform("hello world", "capitalize"); got != "Hello World" {
		t.Errorf("applyTextTransform(capitalize) = %q, want 'Hello World'", got)
	}
	if got := applyTextTransform("HELLO", "lowercase"); got != "hello" {
		t.Errorf("applyTextTransform(lowercase) = %q, want 'hello'", got)
	}
}

func TestCollapseWhitespacePreserveNewlines(t *testing.T) {
	if got := collapseWhitespacePreserveNewlines("hello   \n   world"); got != "hello \nworld" {
		t.Errorf("collapseWhitespacePreserveNewlines = %q", got)
	}
	if got := isSpaceWord("   "); !got {
		t.Error("expected isSpaceWord to return true for whitespace string")
	}
}
