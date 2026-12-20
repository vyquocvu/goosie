package engine_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
)

func TestWikiHeaderBootstrapReplacesClientNojs(t *testing.T) {
	cases := []struct {
		name string
		html string
		want string
	}{
		{
			name: "plain head script",
			html: `<!DOCTYPE html><html class="client-nojs foo"><head><script>document.documentElement.className="client-js foo bar";</script></head><body><p>hi</p></body></html>`,
			want: "client-js foo bar",
		},
		{
			name: "wiki iife bootstrap",
			html: "<!DOCTYPE html><html class=\"client-nojs foo\"><head><script>(function(){var className=\"client-js foo\";var cookie=document.cookie.match(/(?:^|; )viwikimwclientpreferences=([^;]+)/);if(cookie){cookie[1].split('%2C').forEach(function(pref){className=className.replace(new RegExp('(^| )'+pref.replace(/-clientpref-\\w+$|[^\\w-]+/g,'')+'-clientpref-\\\\w+( |$)'),'$1'+pref+'$2');});}document.documentElement.className=className;}());RLCONF={\"a\":1};</script></head><body><p>hi</p></body></html>",
			want: "client-js foo",
		},
		{
			name: "wiki iife with client preferences cookie",
			html: "<!DOCTYPE html><html class=\"client-nojs vector-feature-limited-width-clientpref-1\"><head><script>document.cookie=\"viwikimwclientpreferences=vector-feature-limited-width-clientpref-0\";</script><script>(function(){var className=\"client-js vector-feature-limited-width-clientpref-1\";var cookie=document.cookie.match(/(?:^|; )viwikimwclientpreferences=([^;]+)/);if(cookie){cookie[1].split('%2C').forEach(function(pref){className=className.replace(new RegExp('(^| )'+pref.replace(/-clientpref-\\w+$|[^\\w-]+/g,'')+'-clientpref-\\\\w+( |$)'),'$1'+pref+'$2');});}document.documentElement.className=className;}());</script></head><body><p>hi</p></body></html>",
			want: "client-js vector-feature-limited-width-clientpref-0",
		},
		{
			name: "classList remove and add",
			html: `<!DOCTYPE html><html class="client-nojs foo"><head><script>document.documentElement.classList.remove("client-nojs");document.documentElement.classList.add("client-js");</script></head><body><p>hi</p></body></html>`,
			want: "foo client-js",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, err := js.New(js.Options{URL: "https://example.test/"})
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close()
			sess, err := engine.NewSession(tc.html, nil, 800, engine.WithJS(rt))
			if err != nil {
				t.Fatal(err)
			}
			defer sess.Close()
			got := sess.Doc.HTML.GetAttribute("class")
			if got != tc.want {
				t.Errorf("documentElement class = %q, want %q", got, tc.want)
			}
			if errs := sess.ScriptErrors(); len(errs) != 0 {
				t.Errorf("script errors = %v, want none", errs)
			}
		})
	}
}
