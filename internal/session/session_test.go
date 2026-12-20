package session

import (
	"path/filepath"
	"testing"
)

func TestSessionSaveAndLoad(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "session.json")
	state := State{
		Tabs: []TabState{
			{URL: "https://example.com", Title: "Example", ScrollY: 100},
		},
		Active: 0,
	}

	if err := Save(tmp, state); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := Load(tmp)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if len(loaded.Tabs) != 1 || loaded.Tabs[0].URL != "https://example.com" {
		t.Errorf("loaded state = %+v", loaded)
	}
	if loaded.Tabs[0].ScrollY != 100 {
		t.Errorf("ScrollY = %d, want 100", loaded.Tabs[0].ScrollY)
	}
}
