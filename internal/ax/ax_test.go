package ax

import (
	"testing"
)

func TestAccessibilityRoleStringAndProps(t *testing.T) {
	if got := RoleButton.String(); got != "button" {
		t.Errorf("RoleButton.String() = %q, want 'button'", got)
	}
	if got := Role(255).String(); got != "generic" {
		t.Errorf("Unknown Role.String() = %q, want 'generic'", got)
	}

	p1 := BoolProp("disabled", true)
	if p1.Name != "disabled" || p1.Value != "true" {
		t.Errorf("BoolProp = %+v", p1)
	}

	p2 := StringProp("label", "hello")
	if p2.Name != "label" || p2.Value != "hello" {
		t.Errorf("StringProp = %+v", p2)
	}

	p3 := RefProp("controls", 42)
	if p3.Name != "controls" || p3.Ref != 42 {
		t.Errorf("RefProp = %+v", p3)
	}
}
