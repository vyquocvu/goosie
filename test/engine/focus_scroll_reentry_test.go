package engine_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
)

func TestFocusScrollingToAnOffscreenControlDoesNotDeadlock(t *testing.T) {
	rt, err := js.New(js.Options{URL: "https://focus.test/"})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	html := `<!doctype html><html><body>
<div style="height:2000px"></div>
<input id="far" style="display:block">
<script>window.focusResult = "not-run";</script>
</body></html>`
	s, err := engine.NewSession(html, nil, 400, engine.WithJS(rt), engine.WithViewportH(200))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var scrolled float64
	s.SetViewportScrollCallback(func(x, y float64) { scrolled = y })

	done := make(chan error, 1)
	go func() {
		_, err := s.EvaluateJS(`document.getElementById("far").focus(); window.focusResult = "ok"`)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("focus() scrolling the viewport deadlocked on the operation lock")
	}
	if scrolled <= 0 {
		t.Fatalf("viewport scroll callback saw y=%v, want the viewport to move to reveal the control", scrolled)
	}
}
