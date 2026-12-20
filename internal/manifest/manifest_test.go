package manifest

import (
	"testing"
)

func TestManifestParsingAndResolution(t *testing.T) {
	data := []byte(`{
		"name": "Test PWA",
		"short_name": "Test",
		"start_url": "/start",
		"display": "standalone"
	}`)

	m, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	if m.EffectiveName() != "Test PWA" {
		t.Errorf("EffectiveName = %q, want 'Test PWA'", m.EffectiveName())
	}
	if !m.IsStandalone() {
		t.Error("expected IsStandalone to be true")
	}

	resolved := m.ResolveStartURL("https://example.com/app/index.html")
	if resolved != "https://example.com/start" {
		t.Errorf("ResolvedStartURL = %q, want 'https://example.com/start'", resolved)
	}

	htmlStr := `<html><head><link rel="manifest" href="/manifest.webmanifest"></head></html>`
	manifestURL := ExtractManifestURL(htmlStr, "https://example.com/")
	if manifestURL != "https://example.com/manifest.webmanifest" {
		t.Errorf("ExtractManifestURL = %q", manifestURL)
	}
}
