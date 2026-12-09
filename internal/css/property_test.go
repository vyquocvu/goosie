package css

import (
	"testing"
)

func TestMatchesPropertySyntaxColor(t *testing.T) {
	if !MatchesPropertySyntax("<color>", "red") {
		t.Error("MatchesPropertySyntax(<color>, red) = false, want true")
	}
	if !MatchesPropertySyntax("<color>", "#ff0000") {
		t.Error("MatchesPropertySyntax(<color>, #ff0000) = false, want true")
	}
	if MatchesPropertySyntax("<color>", "not-a-color") {
		t.Error("MatchesPropertySyntax(<color>, not-a-color) = true, want false")
	}
}

func TestCleanAndValidatePropertySyntax(t *testing.T) {
	if got := CleanSyntax("  '<length>'  "); got != "<length>" {
		t.Errorf("CleanSyntax = %q, want %q", got, "<length>")
	}
	if err := ValidatePropertySyntax("<length> | <percentage>"); err != nil {
		t.Errorf("ValidatePropertySyntax failed: %v", err)
	}
	if err := ValidatePropertySyntax(""); err == nil {
		t.Error("ValidatePropertySyntax(empty) expected error, got nil")
	}
}
