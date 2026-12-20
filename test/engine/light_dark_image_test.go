package engine_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
)

const lightDarkImagePage = `<!DOCTYPE html><html><head><style>
  #light { color-scheme: light; background-image: light-dark(url('light.png'), url('dark.png')); }
  #dark { color-scheme: dark; background-image: light-dark(url('light.png'), url('dark.png')); }
  #none { color-scheme: light; background-image: light-dark(none, url('dark.png')); }
  #nested { color-scheme: dark; background-image: image-set(light-dark(url('a.png'), url('b.png')) 1x); }
  #list { color-scheme: dark; list-style-image: light-dark(url('light.png'), url('dark.png')); }
  #border { color-scheme: dark; border-image-source: light-dark(url('light.png'), url('dark.png')); }
  #content { color-scheme: dark; }
</style></head><body>
<div id="light"></div><div id="dark"></div><div id="none"></div>
<div id="nested"></div><div id="list"></div><div id="border"></div><div id="content"></div>
</body></html>`

func TestLightDarkImageResolvesByColorScheme(t *testing.T) {
	rt, err := js.New(js.Options{URL: "https://example.test/page"})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	sess, err := engine.NewSession(lightDarkImagePage, nil, 800, engine.WithJS(rt))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	cases := []struct {
		name, script, want string
		contains           bool
	}{
		{"light branch", `getComputedStyle(document.getElementById("light")).getPropertyValue("background-image")`, `url("light.png")`, false},
		{"dark branch", `getComputedStyle(document.getElementById("dark")).getPropertyValue("background-image")`, `url("dark.png")`, false},
		{"none branch in light", `getComputedStyle(document.getElementById("none")).getPropertyValue("background-image")`, `image(rgba(0, 0, 0, 0))`, false},
		{"nested light-dark inside image-set", `getComputedStyle(document.getElementById("nested")).getPropertyValue("background-image")`, `b.png`, true},
		{"list-style-image", `getComputedStyle(document.getElementById("list")).getPropertyValue("list-style-image")`, `url("dark.png")`, false},
		{"border-image-source", `getComputedStyle(document.getElementById("border")).getPropertyValue("border-image-source")`, `url("dark.png")`, false},
	}
	for _, c := range cases {
		got := engineComputed(t, rt, c.script)
		if c.contains {
			if !strings.Contains(got, c.want) || strings.Contains(got, "a.png") {
				t.Errorf("%s: got %q want it to contain %q and not a.png", c.name, got, c.want)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	if got := engineComputed(t, rt, `(() => { const e = document.getElementById("content"); e.style.content = "light-dark(url('light.png'), url('dark.png'))"; return getComputedStyle(e).getPropertyValue("content"); })()`); !strings.Contains(got, "dark.png") {
		t.Errorf("content light-dark with dark scheme: got %q, want the dark url", got)
	}
}

func TestLightDarkImageRejectsNonImageBranches(t *testing.T) {
	rt, err := js.New(js.Options{URL: "https://example.test/page"})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	sess, err := engine.NewSession(`<!DOCTYPE html><html><body><div id="t"></div></body></html>`, nil, 800, engine.WithJS(rt))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	for _, value := range []string{
		"light-dark()",
		"light-dark(url(a.png))",
		"light-dark(url(a.png) url(b.png))",
		"light-dark(url(a.png),,url(b.png))",
		"light-dark(red, green)",
		"light-dark(red, url(a.png))",
		"light-dark(url(a.png), red)",
		"light-dark(url(a.png), url(b.png), url(c.png))",
	} {
		script := `(() => { const e = document.getElementById("t"); e.style.backgroundImage = ""; e.style.backgroundImage = ` + quoteJS(value) + `; return e.style.backgroundImage; })()`
		if got := engineComputed(t, rt, script); got != "" {
			t.Errorf("background-image: %s was accepted as %q, want rejected", value, got)
		}
	}
}

func quoteJS(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}
