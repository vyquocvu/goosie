package engine

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"sync/atomic"
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestParseImageSrcset(t *testing.T) {
	for _, tc := range []struct {
		name   string
		srcset string
		want   []imageCandidate
	}{
		{
			name:   "url then density without comma",
			srcset: "a.jpg, b.jpg 2x",
			want:   []imageCandidate{{src: "a.jpg", density: 1}, {src: "b.jpg", density: 2}},
		},
		{
			name:   "density on every candidate",
			srcset: "a.jpg 1x, b.jpg 2x",
			want:   []imageCandidate{{src: "a.jpg", density: 1}, {src: "b.jpg", density: 2}},
		},
		{
			name:   "width descriptors",
			srcset: "s.jpg 400w, m.jpg 800w",
			want:   []imageCandidate{{src: "s.jpg", width: 400, density: 1}, {src: "m.jpg", width: 800, density: 1}},
		},
		{
			name:   "trailing commas inside url",
			srcset: "a.jpg,, b.jpg 2x",
			want:   []imageCandidate{{src: "a.jpg", density: 1}, {src: "b.jpg", density: 2}},
		},
		{
			name:   "zero density is parsed",
			srcset: "a.jpg 0x, b.jpg 2x",
			want:   []imageCandidate{{src: "a.jpg", density: 0}, {src: "b.jpg", density: 2}},
		},
		{
			name:   "h alone is invalid",
			srcset: "a.jpg 50h, b.jpg 2x",
			want:   []imageCandidate{{src: "b.jpg", density: 2}},
		},
		{
			name:   "h after w is allowed",
			srcset: "a.jpg 400w 200h",
			want:   []imageCandidate{{src: "a.jpg", width: 400, density: 1}},
		},
		{
			name:   "h before w is allowed",
			srcset: "a.jpg 200h 400w",
			want:   []imageCandidate{{src: "a.jpg", width: 400, density: 1}},
		},
		{
			name:   "x after h is invalid",
			srcset: "a.jpg 400w 200h 2x",
			want:   nil,
		},
		{
			name:   "fractional width is invalid",
			srcset: "a.jpg 1.5w, b.jpg 2x",
			want:   []imageCandidate{{src: "b.jpg", density: 2}},
		},
		{
			name:   "empty",
			srcset: "  ",
			want:   nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := parseImageSrcset(tc.srcset)
			if len(got) != len(tc.want) {
				t.Fatalf("parseImageSrcset(%q) = %v, want %v", tc.srcset, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("parseImageSrcset(%q)[%d] = %v, want %v", tc.srcset, i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestSelectImageSrcset(t *testing.T) {
	for _, tc := range []struct {
		name   string
		srcset string
		sizes  string
		vw     float32
		dpr    float32
		want   string
		ok     bool
	}{
		{"comma separated picks 1x", "a.jpg, b.jpg 2x", "", 800, 1, "a.jpg", true},
		{"comma separated picks 2x", "a.jpg, b.jpg 2x", "", 800, 2, "b.jpg", true},
		{"density picks 2x", "a.jpg 1x, b.jpg 2x", "", 800, 2, "b.jpg", true},
		{"single 2x serves 1x", "a.jpg 2x", "", 800, 1, "a.jpg", true},
		{"width with sizes at 1x", "s.jpg 400w, m.jpg 800w, l.jpg 1600w", "50vw", 1000, 1, "m.jpg", true},
		{"width with sizes at 2x", "s.jpg 400w, m.jpg 800w, l.jpg 1600w", "50vw", 1000, 2, "l.jpg", true},
		{"width default sizes 100vw", "s.jpg 400w, m.jpg 800w", "", 800, 1, "m.jpg", true},
		{"empty srcset", "", "", 800, 1, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := selectImageSrcset(tc.srcset, tc.sizes, tc.vw, tc.dpr)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("selectImageSrcset(%q, %q, %v, %v) = %q, %v; want %q, %v", tc.srcset, tc.sizes, tc.vw, tc.dpr, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestSelectImageSrcsetWithDefault(t *testing.T) {
	for _, tc := range []struct {
		name       string
		srcset     string
		sizes      string
		defaultSrc string
		vw         float32
		dpr        float32
		want       string
		ok         bool
	}{
		{"src is the 1x fallback", "dense.jpg 2x", "", "plain.jpg", 800, 1, "plain.jpg", true},
		{"src is the 1x fallback at 2x", "dense.jpg 2x", "", "plain.jpg", 800, 2, "dense.jpg", true},
		{"src not added when 1x present", "a.jpg 1x, b.jpg 2x", "", "plain.jpg", 800, 1, "a.jpg", true},
		{"src not added with width descriptors", "w400.jpg 400w, w800.jpg 800w", "", "plain.jpg", 800, 1, "w800.jpg", true},
		{"src alone", "", "", "plain.jpg", 800, 1, "plain.jpg", true},
		{"nothing", "", "", "", 800, 1, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := selectImageSrcsetWithDefault(tc.srcset, tc.sizes, tc.defaultSrc, tc.vw, tc.dpr)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("selectImageSrcsetWithDefault(%q, %q, %q, %v, %v) = %q, %v; want %q, %v", tc.srcset, tc.sizes, tc.defaultSrc, tc.vw, tc.dpr, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func testImageNode(t *testing.T, markup string) *dom.Node {
	t.Helper()
	doc, err := dom.ParseBounded(markup, dom.ParseLimits{Nodes: 256, Depth: 32, Attributes: 64, AttributeBytes: 1 << 12})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var img *dom.Node
	doc.Node.Walk(func(n *dom.Node) bool {
		if n.Element() && n.Data == "img" {
			img = n
			return false
		}
		return true
	})
	if img == nil {
		t.Fatal("no img element")
	}
	return img
}

func TestSelectedImageSource(t *testing.T) {
	for _, tc := range []struct {
		name   string
		markup string
		dpr    float32
		want   string
	}{
		{
			name:   "picture source with comma separated srcset",
			markup: `<html><body><picture><source srcset="hero.jpg, hero2x.jpg 2x" media="(min-width:0px)"><img src="fallback.jpg"></picture></body></html>`,
			dpr:    1,
			want:   "hero.jpg",
		},
		{
			name:   "picture source at 2x",
			markup: `<html><body><picture><source srcset="hero.jpg, hero2x.jpg 2x" media="(min-width:0px)"><img src="fallback.jpg"></picture></body></html>`,
			dpr:    2,
			want:   "hero2x.jpg",
		},
		{
			name:   "img srcset without src",
			markup: `<html><body><img srcset="only.jpg 1x"></body></html>`,
			dpr:    1,
			want:   "only.jpg",
		},
		{
			name:   "img srcset beats src",
			markup: `<html><body><img src="plain.jpg" srcset="dense.jpg 2x"></body></html>`,
			dpr:    2,
			want:   "dense.jpg",
		},
		{
			name:   "unsupported source type falls back",
			markup: `<html><body><picture><source type="image/avif" srcset="hero.avif"><img src="fallback.jpg"></picture></body></html>`,
			dpr:    1,
			want:   "fallback.jpg",
		},
		{
			name:   "data placeholder yields to img src",
			markup: `<html><body><picture><source srcset="data:image/gif;base64,R0lGODlhAQABAAAAACw="><img src="real.jpg"></picture></body></html>`,
			dpr:    1,
			want:   "real.jpg",
		},
		{
			name:   "data placeholder wins without img src",
			markup: `<html><body><picture><source srcset="data:image/gif;base64,R0lGODlhAQABAAAAACw="><img></picture></body></html>`,
			dpr:    1,
			want:   "data:image/gif;base64,R0lGODlhAQABAAAAACw=",
		},
		{
			name:   "data placeholder with non matching media falls back",
			markup: `<html><body><picture><source srcset="data:image/gif;base64,R0lGODlhAQABAAAAACw=" media="(max-width: 400px)"><img src="real.jpg"></picture></body></html>`,
			dpr:    1,
			want:   "real.jpg",
		},
		{
			name:   "source sizes fall back to img sizes",
			markup: `<html><body><picture><source srcset="s.jpg 400w, m.jpg 800w"><img src="fallback.jpg" sizes="50vw"></picture></body></html>`,
			dpr:    1,
			want:   "s.jpg",
		},
		{
			name:   "img src is 1x candidate",
			markup: `<html><body><img src="plain.jpg" srcset="dense.jpg 2x"></body></html>`,
			dpr:    1,
			want:   "plain.jpg",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := testImageNode(t, tc.markup)
			if got := selectedImageSource(img, 800, tc.dpr).Src; got != tc.want {
				t.Fatalf("selectedImageSource = %q, want %q", got, tc.want)
			}
		})
	}
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{0, 128, 0, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestLoadImagesReusesDecodedCache(t *testing.T) {
	data := testPNG(t)
	var fetches atomic.Int32
	s, err := NewSession(
		`<html><body><img src="a.png"><img src="a.png"><img src="b.png"></body></html>`,
		nil, 800,
		WithImages("https://example.test/", func(base, u string) ([]byte, error) {
			fetches.Add(1)
			return data, nil
		}),
	)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if got := fetches.Load(); got != 2 {
		t.Fatalf("first pass fetched %d URLs, want 2", got)
	}
	reserved := s.imgReservation.reserved
	s.loadImages()
	if got := fetches.Load(); got != 2 {
		t.Errorf("reload fetched %d URLs, want cached 2", got)
	}
	if s.imgReservation.reserved != reserved {
		t.Errorf("reload reserved %d pixels, want unchanged %d", s.imgReservation.reserved, reserved)
	}
	if len(s.images) != 3 {
		t.Errorf("images applied = %d, want 3", len(s.images))
	}
}
