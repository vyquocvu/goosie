package history

import (
	"path/filepath"
	"testing"
)

func TestHistoryStoreBasic(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "history.json")
	store, err := Load(tmp)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	store.RecordVisit("https://example.com/1", "Example 1", TransitionTyped)
	store.RecordVisit("https://example.com/2", "Example 2", TransitionLink)
	store.RecordVisit("https://example.com/2", "Example 2", TransitionReload)

	entries := store.Entries()
	if len(entries) != 2 {
		t.Errorf("entries count = %d, want 2", len(entries))
	}
	if entries[1].Transition != TransitionReload {
		t.Errorf("entry 2 transition = %s, want reload", entries[1].Transition)
	}

	search := store.Search("Example")
	if len(search) != 2 {
		t.Errorf("search results count = %d, want 2", len(search))
	}

	store.Clear()
	if len(store.Entries()) != 0 {
		t.Errorf("entries after Clear = %d, want 0", len(store.Entries()))
	}
}
