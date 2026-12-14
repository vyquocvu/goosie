package engine_test

import (
	"encoding/base64"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/paint"
)

func TestPseudoGeneratedImageIsNotText(t *testing.T) {
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 24, 16))
	cases := []struct {
		name, content, text string
		images              int
	}{
		{"valid image", `url("` + uri + `")`, "Label", 1},
		{"valid image mixed with text", `"A" url("` + uri + `") "B" / "accessible label"`, "ABLabel", 1},
		{"broken image mixed with text", `"A" url("data:image/png,broken") "B"`, "ABLabel", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			html := `<!doctype html><style>body{margin:0}.icon::before{content:` + tc.content + `}</style><span class="icon">Label</span>`
			sess, err := engine.NewSession(html, nil, 800)
			if err != nil {
				t.Fatal(err)
			}
			defer sess.Close()
			list, err := sess.PaintChecked(1)
			if err != nil {
				t.Fatal(err)
			}
			layer := list.Build(1)
			imgs := imageDisplayCommands(layer)
			if len(imgs) != tc.images {
				t.Errorf("painted %d images, want %d", len(imgs), tc.images)
			}
			if len(imgs) == 1 && (imgs[0].Rect.X1-imgs[0].Rect.X0 != 24 || imgs[0].Rect.Y1-imgs[0].Rect.Y0 != 16) {
				t.Errorf("image rect = %v, want natural 24x16", imgs[0].Rect)
			}
			var glyphs strings.Builder
			for _, command := range layer.All() {
				if command.Kind == paint.CmdText {
					for _, glyph := range command.Text.Glyphs {
						glyphs.WriteRune(glyph.Rune)
					}
				}
			}
			if got := glyphs.String(); got != tc.text {
				t.Errorf("painted text = %q, want %q", got, tc.text)
			}
		})
	}
}

func TestPseudoGeneratedImageResolvesLinkedSheetAndReusesFetch(t *testing.T) {
	const page = "https://example.test/docs/page.html"
	const sheet = "https://example.test/assets/css/site.css"
	const icon = "https://example.test/assets/icons/mark.png"
	data := pngOf(t, 24, 16)
	var fetched atomic.Int32
	sess, err := engine.NewSession(`<!doctype html><link rel="stylesheet" href="/assets/css/site.css"><p class="icon">One</p><p class="icon">Two</p>`, nil, 800,
		engine.WithLinkedCSS(page, func(_, u string) (string, error) {
			if u != sheet {
				t.Errorf("stylesheet URL = %q, want %q", u, sheet)
			}
			return `.icon::before{content:url(../icons/mark.png)}`, nil
		}),
		engine.WithDeferredImages(page, func(_, u string) ([]byte, error) {
			fetched.Add(1)
			if u != icon {
				t.Errorf("image URL = %q, want %q", u, icon)
			}
			return data, nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	for _, want := range []int{0, 2, 2} {
		list, err := sess.PaintChecked(1)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(imageDisplayCommands(list.Build(1))); got != want {
			t.Fatalf("painted images = %d, want %d", got, want)
		}
		if want == 0 {
			sess.LoadDeferredImages(nil)
		}
		if err := sess.Reflow(800); err != nil {
			t.Fatal(err)
		}
	}
	if got := fetched.Load(); got != 1 {
		t.Fatalf("fetched %d times, want 1", got)
	}
}

func TestPseudoGeneratedImageHonorsImagePolicy(t *testing.T) {
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 24, 16))
	calls := 0
	sess, err := engine.NewSession(`<!doctype html><style>.icon::before{content:url("`+uri+`")}</style><p class="icon">Label</p>`, nil, 800,
		engine.WithGeneratedContentImagePolicy(func(source string) bool {
			calls++
			if source != uri {
				t.Errorf("policy observed %q, want the decoded CSS URL", source)
			}
			return false
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(imageDisplayCommands(list.Build(1))) != 0 {
		t.Fatalf("policy was called %d times and denied image must not paint", calls)
	}
}
