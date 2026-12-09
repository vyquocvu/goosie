package bookmarks

import (
	"path/filepath"
	"testing"
)

func TestBookmarksStoreBasic(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "bookmarks.json")
	store, err := Load(tmp)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if store.Contains("https://example.com") {
		t.Error("expected no bookmark initially")
	}

	added := store.Toggle("https://example.com", "Example")
	if !added {
		t.Error("expected Toggle to add bookmark")
	}
	if !store.Contains("https://example.com") {
		t.Error("expected Contains to return true")
	}

	store.Rename("https://example.com", "New Title")
	if store.List()[0].Title != "New Title" {
		t.Errorf("title = %q, want 'New Title'", store.List()[0].Title)
	}

	results := store.Search("New Title")
	if len(results) != 1 {
		t.Errorf("search results = %d, want 1", len(results))
	}

	removed := store.Delete("https://example.com")
	if !removed {
		t.Error("expected Delete to return true")
	}
	if store.Contains("https://example.com") {
		t.Error("expected bookmark to be removed")
	}
}
