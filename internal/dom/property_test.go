package dom

import (
	"testing"
)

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
