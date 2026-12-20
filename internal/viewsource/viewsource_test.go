package viewsource

import (
	"testing"
)

func TestViewSourceURLHelpers(t *testing.T) {
	raw := "view-source:https://example.com"
	target, isVS := IsViewSourceURL(raw)
	if !isVS || target != "https://example.com" {
		t.Errorf("IsViewSourceURL(%q) = %q, %v", raw, target, isVS)
	}

	wrapped := WrapViewSourceURL("https://example.com")
	if wrapped != raw {
		t.Errorf("WrapViewSourceURL = %q, want %q", wrapped, raw)
	}

	wrappedTwice := WrapViewSourceURL(raw)
	if wrappedTwice != raw {
		t.Errorf("WrapViewSourceURL(already wrapped) = %q, want %q", wrappedTwice, raw)
	}
}

func TestHighlightHTML(t *testing.T) {
	htmlSrc := `<!DOCTYPE html><!-- comment --><a href="https://example.com">Link</a>`
	highlighted := HighlightHTML(htmlSrc, "https://base.example")
	if highlighted == "" {
		t.Error("HighlightHTML returned empty string")
	}
}
