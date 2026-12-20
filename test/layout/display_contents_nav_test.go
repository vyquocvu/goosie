package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
	"github.com/vyquocvu/goosie/test/domtest"
)

const contentsNavLayoutHTML = `<html><body>
<nav id="globalnav"><ul id="list" style="display:flex;justify-content:space-between;margin:0;padding:0;list-style:none">
<li style="height:44px"><a href="/">Apple</a></li>
<li id="menu" style="display:contents"><div id="flyout" style="display:inherit"><div id="menu-list" style="display:inherit">
<div style="height:44px"><a href="/store/">Store</a></div>
<div style="height:44px"><a href="/mac/">Mac</a></div>
<div style="height:44px"><a href="/ipad/">iPad</a></div>
</div></div></li>
</ul></nav>
</body></html>`

func navMetricsSession(t *testing.T, html string, viewportW float32) *layout.Arena {
	t.Helper()
	doc := domtest.Parse(html)
	styles := style.Resolve(doc, nil, nil)
	arena := layout.Build(doc, styles, nil)
	arena.Metrics = controlLineMetrics{}
	layout.Block(arena, layout.ObjectID(1), viewportW, 0)
	return arena
}

func TestDisplayContentsInheritKeepsNavItemsInRow(t *testing.T) {
	arena := navMetricsSession(t, contentsNavLayoutHTML, 1440)
	order := []string{"/", "/store/", "/mac/", "/ipad/"}
	byHref := make(map[string]layout.Object)
	var walk func(id layout.ObjectID)
	walk = func(id layout.ObjectID) {
		obj := arena.Get(id)
		if obj == nil {
			return
		}
		if obj.Node != nil && obj.Node.Data == "a" && obj.Style != nil {
			href := obj.Node.GetAttribute("href")
			for _, want := range order {
				if href == want {
					byHref[href] = *obj
				}
			}
		}
		for kid := obj.FirstKid; kid != 0; kid = arena.Get(kid).NextSibling {
			walk(kid)
		}
	}
	walk(1)
	if len(byHref) != len(order) {
		t.Fatalf("laid out %d of %d nav links: %v", len(byHref), len(order), byHref)
	}
	for i := 1; i < len(order); i++ {
		prev, cur := byHref[order[i-1]], byHref[order[i]]
		if cur.X <= prev.X || cur.Y != prev.Y {
			t.Errorf("nav link %s at (%v,%v) not after %s at (%v,%v); nav items stacked instead of in a row",
				order[i], cur.X, cur.Y, order[i-1], prev.X, prev.Y)
		}
	}
}
