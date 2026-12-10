package engine_test

import (
	"encoding/base64"
	"errors"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
)

func imageDisplayCommands(dl *paint.LayerDL) []paint.DisplayCmd {
	var out []paint.DisplayCmd
	for _, cmd := range dl.All() {
		if cmd.Kind == paint.CmdImage {
			out = append(out, cmd)
		}
	}
	return out
}

func pseudoHostHTML(bg string) string {
	return `<html><head><style>
		body { margin: 0; }
		.host { position: relative; width: 600px; height: 400px; }
		.host::after {
			content: "";
			position: absolute;
			top: 40px; left: 40px; width: 400px; height: 300px;
			background-color: rgb(0, 0, 255);
			background-image: url("` + bg + `");
			background-repeat: no-repeat;
			background-size: cover;
		}
	</style></head><body><div class="host"></div></body></html>`
}

func TestAbsolutePseudoBackgroundImagePaintsCoverInsideItsBox(t *testing.T) {
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 2, 2))
	sess, err := engine.NewSession(pseudoHostHTML(uri), nil, 800)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)

	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatal(err)
	}
	imgs := imageDisplayCommands(list.Build(1))
	if len(imgs) != 1 {
		t.Fatalf("pseudo background-image painted %d image commands, want 1: %v", len(imgs), imgs)
	}
	want := frame.Rect{X0: 40, Y0: 40, X1: 440, Y1: 340}
	if imgs[0].Rect != want {
		t.Fatalf("image rect = %v, want the pseudo border box %v (cover fills it)", imgs[0].Rect, want)
	}
	if imgs[0].Image.Src == nil {
		t.Fatal("image command carries no decoded source")
	}
}

func TestAbsolutePseudoVectorBackgroundImagePaints(t *testing.T) {
	svg := "data:image/svg+xml," + url.PathEscape(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10" fill="red"/></svg>`)
	sess, err := engine.NewSession(pseudoHostHTML(svg), nil, 800)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)

	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatal(err)
	}
	imgs := imageDisplayCommands(list.Build(1))
	if len(imgs) != 1 {
		t.Fatalf("pseudo vector background-image painted %d image commands, want 1", len(imgs))
	}
	if imgs[0].Image.Src == nil {
		t.Fatal("vector image command carries no decoded source")
	}
}

func TestAbsolutePseudoBackgroundImageHonorsExplicitSize(t *testing.T) {
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 2, 2))
	html := `<html><head><style>
		body { margin: 0; }
		.host { position: relative; width: 600px; height: 400px; }
		.host::after {
			content: "";
			position: absolute;
			top: 40px; left: 40px; width: 400px; height: 300px;
			background-image: url("` + uri + `");
			background-repeat: no-repeat;
			background-size: 40px 30px;
		}
	</style></head><body><div class="host"></div></body></html>`
	sess, err := engine.NewSession(html, nil, 800)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)

	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatal(err)
	}
	imgs := imageDisplayCommands(list.Build(1))
	if len(imgs) != 1 {
		t.Fatalf("pseudo background-image painted %d image commands, want 1", len(imgs))
	}
	want := frame.Rect{X0: 40, Y0: 40, X1: 80, Y1: 70}
	if imgs[0].Rect != want {
		t.Fatalf("image rect = %v, want %v for background-size 40px 30px at the box origin", imgs[0].Rect, want)
	}
}

func TestAbsolutePseudoBackgroundImageFetchesOnceAndSurvivesRestyle(t *testing.T) {
	pngBytes := pngOf(t, 2, 2)
	var fetched int32
	fetcher := func(base, url string) ([]byte, error) {
		atomic.AddInt32(&fetched, 1)
		return pngBytes, nil
	}
	sess, err := engine.NewSession(pseudoHostHTML("/htmldog.png"), nil, 800,
		engine.WithImages("https://example.com/", fetcher))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)

	if got := atomic.LoadInt32(&fetched); got != 1 {
		t.Fatalf("fetched %d times, want 1", got)
	}
	sess.RefreshAfterFonts()
	if err := sess.Reflow(800); err != nil {
		t.Fatal(err)
	}
	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatal(err)
	}
	if imgs := imageDisplayCommands(list.Build(1)); len(imgs) != 1 {
		t.Fatalf("after a full restyle the pseudo background-image painted %d image commands, want 1", len(imgs))
	}
}

func TestAbsolutePseudoBackgroundImageFetchFailureIsSoft(t *testing.T) {
	fetcher := func(base, url string) ([]byte, error) {
		return nil, errors.New("404")
	}
	sess, err := engine.NewSession(pseudoHostHTML("/missing.png"), nil, 800,
		engine.WithImages("https://example.com/", fetcher))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)

	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatal(err)
	}
	dl := list.Build(1)
	if imgs := imageDisplayCommands(dl); len(imgs) != 0 {
		t.Fatalf("a failed fetch painted %d image commands, want 0", len(imgs))
	}
	hasBox := false
	for _, cmd := range dl.All() {
		if cmd.Kind == paint.CmdFill && cmd.Rect == (frame.Rect{X0: 40, Y0: 40, X1: 440, Y1: 340}) {
			hasBox = true
		}
	}
	if !hasBox {
		t.Fatal("a failed background-image fetch dropped the pseudo box background-color")
	}
}
