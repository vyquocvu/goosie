package perms

import (
	"path/filepath"
	"testing"
)

func TestPermissionManagerBasic(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "permissions.json")
	mgr := NewManager(tmp)

	origin := "https://example.com/page"
	canonical := NormalizeOrigin(origin)
	if canonical != "https://example.com" {
		t.Errorf("NormalizeOrigin = %q, want https://example.com", canonical)
	}

	if st := mgr.State(origin, PermissionJavaScript); st != StateDefault {
		t.Errorf("initial state = %s, want default", st)
	}

	mgr.Set(origin, PermissionJavaScript, StateBlock)
	if mgr.State(origin, PermissionJavaScript) != StateBlock {
		t.Error("expected state to be block")
	}
	if mgr.IsAllowed(origin, PermissionJavaScript) {
		t.Error("expected IsAllowed to be false when blocked")
	}

	mgr.Set(origin, PermissionJavaScript, StateAllow)
	if !mgr.IsAllowed(origin, PermissionJavaScript) {
		t.Error("expected IsAllowed to be true when allowed")
	}
}
