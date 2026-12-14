package engine_test

import (
	"os"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
)

func TestViewportHitAfterRootAndNestedScroll(t *testing.T) {
	document, err := os.ReadFile("../../testdata/dev-loop/js-scroll-hit.html")
	if err != nil {
		t.Fatal(err)
	}
	rt, err := js.New(js.Options{URL: "https://hit-scroll.example.test/"})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := engine.NewSession(string(document), nil, 400, engine.WithJS(rt), engine.WithViewportH(300))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	for _, tc := range []struct{ script, want string }{
		{"qaHitState(0,0)", "0|0|upper|fixed-child|"},
		{"qaHitState(300,0)", "300|0|lower|fixed-child|nested-upper"},
		{"qaHitState(300,124)", "300|124|lower|fixed-child|nested-lower"},
	} {
		got, err := sess.EvaluateJS(tc.script)
		t.Logf("DEV_LOOP_SCROLL_HIT=%s", got)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q (%v), want %q", tc.script, got, err, tc.want)
		}
	}
}
