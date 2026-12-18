package engine_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

func jsFontFaceSession(t *testing.T, reg engine.FontRegistry, fetched *string) *engine.Session {
	t.Helper()
	html := `<html><head><style>p{font-family:'jsFace'}</style></head><body><p id="p">hi</p></body></html>`
	fetch := func(base, url string) (engine.FontResult, error) {
		*fetched = url
		return engine.FontResult{Data: []byte("font bytes")}, nil
	}
	s, err := engine.NewSession(html, nil, 800,
		engine.WithCustomFontLoading("https://example.com/", fetch, reg))
	if err != nil {
		t.Fatalf("build session: %v", err)
	}
	return s
}

func TestLoadJSFontFaceRegistersFamily(t *testing.T) {
	reg := &fakeRegistry{}
	var fetched string
	s := jsFontFaceSession(t, reg, &fetched)
	if err := s.LoadJSFontFace("jsFace", "url(/js-face.ttf)", nil, nil); err != nil {
		t.Fatalf("LoadJSFontFace: %v", err)
	}
	if fetched != "https://example.com/js-face.ttf" {
		t.Errorf("fetched %q, want the resolved font URL", fetched)
	}
	if got := customIdx(t, s); got != 1 {
		t.Errorf("paragraph resolves jsFace to index %d, want 1: the JS font face never reached the cascade", got)
	}
}

func TestLoadJSFontFaceAcceptsFontData(t *testing.T) {
	reg := &fakeRegistry{}
	var fetched string
	s := jsFontFaceSession(t, reg, &fetched)
	if err := s.LoadJSFontFace("jsFace", "", []byte("raw ttf"), nil); err != nil {
		t.Fatalf("LoadJSFontFace with data: %v", err)
	}
	if fetched != "" {
		t.Errorf("fetched %q for a data source, want no fetch", fetched)
	}
	if got := customIdx(t, s); got != 1 {
		t.Errorf("paragraph resolves jsFace to index %d, want 1", got)
	}
}

func TestLoadJSFontFaceRejectsUnusableInput(t *testing.T) {
	reg := &fakeRegistry{}
	var fetched string
	s := jsFontFaceSession(t, reg, &fetched)
	if err := s.LoadJSFontFace("", "url(/f.ttf)", nil, nil); err == nil {
		t.Error("empty family was accepted")
	}
	if err := s.LoadJSFontFace("jsFace", "local(Arial)", nil, nil); err == nil {
		t.Error("local() source was accepted")
	}
	if err := s.LoadJSFontFace("jsFace", "url(/f.ttf)", nil, nil); err != nil {
		t.Errorf("url source rejected: %v", err)
	}
}
