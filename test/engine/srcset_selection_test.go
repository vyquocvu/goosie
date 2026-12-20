package engine_test

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

func TestPictureSrcsetCommaSeparatedURLIsClean(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 100, 100))); err != nil {
		t.Fatal(err)
	}
	pngBytes := buf.Bytes()
	var requested []string
	fetcher := func(base, url string) ([]byte, error) {
		requested = append(requested, url)
		return pngBytes, nil
	}
	html := `<html><body style="margin:0">
<picture>
  <source media="(min-width: 0px)" srcset="/hero.png, /hero2x.png 2x">
  <img id="pic" src="/fallback.png" style="width:100px;height:100px">
</picture>
</body></html>`
	s, err := engine.NewSession(html, nil, 800,
		engine.WithMetrics(&fixedMetrics{advance: 7}),
		engine.WithImages("https://example.com/", fetcher))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	want := "https://example.com/hero.png"
	found := false
	for _, u := range requested {
		if strings.HasSuffix(u, ",") {
			t.Errorf("requested URL keeps a trailing comma: %q", u)
		}
		if u == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("requested %v, want %q", requested, want)
	}
	img := s.Doc.ElementByID("pic")
	if img == nil {
		t.Fatal("img element missing")
	}
	id, ok := s.Arena.ForNode(img.ID)
	if !ok {
		t.Fatal("img not laid out")
	}
	if obj := s.Arena.Get(id); obj.Image == nil {
		t.Fatal("selected srcset image was not applied to the layout object")
	}
}
