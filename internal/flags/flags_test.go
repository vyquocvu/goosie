package flags

import (
	"path/filepath"
	"testing"
)

func TestFlagsManagerBasic(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "flags.json")
	mgr := NewManager(tmp)

	if !mgr.IsEnabled("smooth-scrolling") {
		t.Error("expected smooth-scrolling flag to be enabled by default")
	}
	if mgr.IsEnabled("doh-dns") {
		t.Error("expected doh-dns flag to be disabled by default")
	}

	mgr.SetEnabled("doh-dns", true)
	if !mgr.IsEnabled("doh-dns") {
		t.Error("expected doh-dns flag to be enabled after SetEnabled(true)")
	}

	list := mgr.Flags()
	if len(list) == 0 {
		t.Error("expected non-empty flag list")
	}
}
