package engine_test

import (
	"errors"
	"image"
	"sync"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/paint"
)

type backgroundProbe struct {
	sizes     map[string][2]int
	fail      map[string]bool
	requested map[string]bool
}

func (p *backgroundProbe) fetch(t *testing.T) func(base, u string) ([]byte, error) {
	t.Helper()
	var mu sync.Mutex
	p.requested = make(map[string]bool)
	return func(base, u string) ([]byte, error) {
		mu.Lock()
		p.requested[u] = true
		mu.Unlock()
		if p.fail[u] {
			return nil, errors.New("offline")
		}
		size, ok := p.sizes[u]
		if !ok {
			return nil, errors.New("unknown")
		}
		return pngOf(t, size[0], size[1]), nil
	}
}

func renderBackgrounds(t *testing.T, html string, sizes map[string][2]int, fail map[string]bool) (map[string]bool, []paint.DisplayCmd) {
	t.Helper()
	probe := &backgroundProbe{sizes: sizes, fail: fail}
	fetcher := probe.fetch(t)
	sess, err := engine.NewSession(html, nil, 200,
		engine.WithMetrics(&fixedMetrics{advance: 7}),
		engine.WithViewportH(200),
		engine.WithImages("https://example.test/", fetcher))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatal(err)
	}
	return probe.requested, imageDisplayCommands(list.Build(1))
}

func paintedImageBounds(t *testing.T, cmds []paint.DisplayCmd) image.Rectangle {
	t.Helper()
	for _, cmd := range cmds {
		if cmd.Image.Src == nil {
			continue
		}
		return cmd.Image.Src.Bounds()
	}
	t.Fatal("no image painted")
	return image.Rectangle{}
}

func TestBackgroundImageCollectsEveryLayerAndPaintsTopmost(t *testing.T) {
	html := `<html><body style="margin:0"><div style="width:100px;height:100px;` +
		`background-image:url(/top.png),url(/bottom.png);background-repeat:no-repeat"></div></body></html>`
	requested, cmds := renderBackgrounds(t, html, map[string][2]int{
		"https://example.test/top.png":    {2, 2},
		"https://example.test/bottom.png": {4, 4},
	}, nil)
	if !requested["https://example.test/top.png"] || !requested["https://example.test/bottom.png"] {
		t.Fatalf("requested = %v, want both background layers", requested)
	}
	if got := paintedImageBounds(t, cmds); got != image.Rect(0, 0, 2, 2) {
		t.Fatalf("painted bounds = %v, want the topmost layer 2x2", got)
	}
}

func TestBackgroundImageSetCollectsEveryCandidate(t *testing.T) {
	html := `<html><body style="margin:0"><div style="width:100px;height:100px;` +
		`background-image:image-set(url(/one.png) 1x,url(/two.png) 2x);background-repeat:no-repeat"></div></body></html>`
	requested, cmds := renderBackgrounds(t, html, map[string][2]int{
		"https://example.test/one.png": {2, 2},
		"https://example.test/two.png": {4, 4},
	}, nil)
	if !requested["https://example.test/one.png"] || !requested["https://example.test/two.png"] {
		t.Fatalf("requested = %v, want both image-set candidates", requested)
	}
	if got := paintedImageBounds(t, cmds); got != image.Rect(0, 0, 2, 2) {
		t.Fatalf("painted bounds = %v, want the first candidate 2x2", got)
	}
}

func TestWebkitImageSetCollectsEveryCandidate(t *testing.T) {
	html := `<html><body style="margin:0"><div style="width:100px;height:100px;` +
		`background-image:-webkit-image-set(url(/one.png) 1x,url(/two.png) 2x);background-repeat:no-repeat"></div></body></html>`
	requested, _ := renderBackgrounds(t, html, map[string][2]int{
		"https://example.test/one.png": {2, 2},
		"https://example.test/two.png": {4, 4},
	}, nil)
	if !requested["https://example.test/one.png"] || !requested["https://example.test/two.png"] {
		t.Fatalf("requested = %v, want both -webkit-image-set candidates", requested)
	}
}

func TestBackgroundImageFallsBackToNextLayerWhenFirstFails(t *testing.T) {
	html := `<html><body style="margin:0"><div style="width:100px;height:100px;` +
		`background-image:url(/missing.png),url(/fallback.png);background-repeat:no-repeat"></div></body></html>`
	_, cmds := renderBackgrounds(t, html, map[string][2]int{
		"https://example.test/fallback.png": {4, 4},
	}, map[string]bool{"https://example.test/missing.png": true})
	if got := paintedImageBounds(t, cmds); got != image.Rect(0, 0, 4, 4) {
		t.Fatalf("painted bounds = %v, want the loaded fallback layer 4x4", got)
	}
}

func TestBackgroundImageVarCustomPropertyRequestsURL(t *testing.T) {
	html := `<html><body style="margin:0"><div style="width:100px;height:100px;` +
		`--hero:url(/hero.png);background-image:var(--hero);background-repeat:no-repeat"></div></body></html>`
	requested, cmds := renderBackgrounds(t, html, map[string][2]int{
		"https://example.test/hero.png": {6, 5},
	}, nil)
	if !requested["https://example.test/hero.png"] {
		t.Fatalf("requested = %v, want the var() background URL", requested)
	}
	if got := paintedImageBounds(t, cmds); got != image.Rect(0, 0, 6, 5) {
		t.Fatalf("painted bounds = %v, want 6x5", got)
	}
}

func TestGradientLayeredWithURLRequestsURL(t *testing.T) {
	html := `<html><body style="margin:0"><div style="width:100px;height:100px;` +
		`background-image:linear-gradient(red,blue),url(/grad.png);background-repeat:no-repeat"></div></body></html>`
	requested, _ := renderBackgrounds(t, html, map[string][2]int{
		"https://example.test/grad.png": {3, 3},
	}, nil)
	if !requested["https://example.test/grad.png"] {
		t.Fatalf("requested = %v, want the URL layered under a gradient", requested)
	}
}

func TestPseudoBackgroundImageRequestsURL(t *testing.T) {
	html := `<html><head><style>.host{width:100px;height:100px}` +
		`.host::before{content:"";display:block;width:50px;height:50px;background-image:url(/before.png)}` +
		`.host::after{content:"";display:block;width:50px;height:50px;background-image:url(/after.png)}` +
		`</style></head><body style="margin:0"><div class="host"></div></body></html>`
	requested, _ := renderBackgrounds(t, html, map[string][2]int{
		"https://example.test/before.png": {2, 2},
		"https://example.test/after.png":  {3, 3},
	}, nil)
	if !requested["https://example.test/before.png"] || !requested["https://example.test/after.png"] {
		t.Fatalf("requested = %v, want both pseudo background URLs", requested)
	}
}
