package engine_test

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

const fixturePlaceholderGIF = "data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7"

func fixturePNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func loadPictureFixture(t *testing.T, markup string, opts ...engine.Option) (*engine.Session, *[]string) {
	t.Helper()
	var requested []string
	fetcher := func(base, url string) ([]byte, error) {
		requested = append(requested, url)
		return fixturePNG(t), nil
	}
	all := append([]engine.Option{
		engine.WithMetrics(&fixedMetrics{advance: 7}),
		engine.WithDevicePixelRatio(1),
		engine.WithImages("https://example.com/", fetcher),
	}, opts...)
	s, err := engine.NewSession(markup, nil, 800, all...)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	return s, &requested
}

func requestedURL(requested []string, want string) bool {
	for _, u := range requested {
		if u == want {
			return true
		}
	}
	return false
}

func TestPictureDataPlaceholderYieldsToImgSrc(t *testing.T) {
	html := `<html><body style="margin:0"><picture>
<source srcset="` + fixturePlaceholderGIF + `" media="(min-width:0px)">
<img id="i" src="/real.png" width="40" height="40">
</picture></body></html>`
	_, requested := loadPictureFixture(t, html)
	if !requestedURL(*requested, "https://example.com/real.png") {
		t.Fatalf("requested %v, want the img src", *requested)
	}
	for _, u := range *requested {
		if u == fixturePlaceholderGIF {
			t.Fatalf("placeholder source was fetched: %v", *requested)
		}
	}
}

func TestPictureDataPlaceholderWinsWithoutImgSrc(t *testing.T) {
	html := `<html><body style="margin:0"><picture>
<source srcset="` + fixturePlaceholderGIF + `" media="(min-width:0px)">
<img id="i" width="40" height="40">
</picture></body></html>`
	s, requested := loadPictureFixture(t, html)
	if len(*requested) != 0 {
		t.Fatalf("requested %v, want no network fetch", *requested)
	}
	img := s.Doc.ElementByID("i")
	if img == nil {
		t.Fatal("img element missing")
	}
	id, ok := s.Arena.ForNode(img.ID)
	if !ok {
		t.Fatal("img not laid out")
	}
	if obj := s.Arena.Get(id); obj.Image == nil {
		t.Fatal("placeholder data image was not applied")
	}
}

func TestPictureSourceSelectionRules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		markup string
		want   string
		absent string
	}{
		{
			name:   "non matching media falls through",
			markup: `<picture><source srcset="/small.png" media="(max-width: 400px)"><source srcset="/large.png" media="(min-width: 401px)"><img src="/fallback.png"></picture>`,
			want:   "https://example.com/large.png",
			absent: "https://example.com/small.png",
		},
		{
			name:   "unsupported type is skipped",
			markup: `<picture><source srcset="/hero.avif" type="image/avif"><img src="/fallback.png"></picture>`,
			want:   "https://example.com/fallback.png",
			absent: "https://example.com/hero.avif",
		},
		{
			name:   "type parameters are the same mime",
			markup: `<picture><source srcset="/hero.png" type="image/png;codecs=x"><img src="/fallback.png"></picture>`,
			want:   "https://example.com/hero.png",
			absent: "https://example.com/fallback.png",
		},
		{
			name:   "invalid source srcset falls through",
			markup: `<picture><source srcset="/broken.png 2w 3x"><img src="/fallback.png"></picture>`,
			want:   "https://example.com/fallback.png",
			absent: "https://example.com/broken.png",
		},
		{
			name:   "source sizes fall back to img sizes",
			markup: `<picture><source srcset="/s.png 400w, /m.png 800w"><img src="/fallback.png" sizes="50vw"></picture>`,
			want:   "https://example.com/s.png",
			absent: "https://example.com/m.png",
		},
		{
			name:   "img src is the 1x candidate",
			markup: `<img src="/plain.png" srcset="/dense.png 2x">`,
			want:   "https://example.com/plain.png",
			absent: "https://example.com/dense.png",
		},
		{
			name:   "h descriptor alone is invalid",
			markup: `<img src="/plain.png" srcset="/tall.png 50h">`,
			want:   "https://example.com/plain.png",
			absent: "https://example.com/tall.png",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, requested := loadPictureFixture(t, "<html><body>"+tc.markup+"</body></html>")
			if !requestedURL(*requested, tc.want) {
				t.Fatalf("requested %v, want %q", *requested, tc.want)
			}
			if requestedURL(*requested, tc.absent) {
				t.Fatalf("requested %v, do not want %q", *requested, tc.absent)
			}
		})
	}
}
