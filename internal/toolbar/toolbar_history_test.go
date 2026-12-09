package toolbar

import (
	"testing"
)

func TestToolbarHistoryNav(t *testing.T) {
	h := NewHistory()
	if h.CanBack() || h.CanForward() {
		t.Error("new history should not have back/forward entries")
	}

	h.Push("https://example.com/1")
	h.Push("https://example.com/2")

	if !h.CanBack() {
		t.Error("expected CanBack to be true")
	}
	if h.Current() != "https://example.com/2" {
		t.Errorf("Current() = %q, want https://example.com/2", h.Current())
	}

	url, ok := h.Back()
	if !ok || url != "https://example.com/1" {
		t.Errorf("Back() = %q, %v", url, ok)
	}

	if !h.CanForward() {
		t.Error("expected CanForward to be true after going back")
	}

	url, ok = h.Forward()
	if !ok || url != "https://example.com/2" {
		t.Errorf("Forward() = %q, %v", url, ok)
	}
}
