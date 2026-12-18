package engine_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
)

func TestEvalConstantLogicalChain(t *testing.T) {
	rt, err := js.New(js.Options{URL: "https://example.test/"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	html := `<!doctype html><html><body><script>
		var source = "true";
		for (var i = 0; i < 200; i++) { source += "&&true"; }
		window.evalChainValue = eval(source);
	</script></body></html>`
	sess, err := engine.NewSession(html, nil, 800, engine.WithJS(rt))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Close() })
	if got := sess.ScriptErrorCount(); got != 0 {
		t.Fatalf("ScriptErrorCount = %d, want 0", got)
	}
	got, ok := rt.Global("evalChainValue")
	if !ok || got.Kind != js.KindBool || !got.Bool {
		t.Fatalf("evalChainValue = %+v, present %v; want true", got, ok)
	}
}
