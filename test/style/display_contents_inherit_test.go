package style_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/style"
)

const contentsNavHTML = `<html><body>
<nav id="globalnav"><ul id="globalnav-list" class="globalnav-list">
<li class="globalnav-item globalnav-item-apple"><a class="globalnav-link" href="/">Apple</a></li>
<li class="globalnav-item globalnav-menu">
<div class="globalnav-flyout">
<div class="globalnav-menu-list">
<div class="globalnav-item globalnav-item-store"><ul class="globalnav-submenu-trigger-group"><li class="globalnav-submenu-trigger-item"><a class="globalnav-link" href="/store/">Store</a></li></ul></div>
<div class="globalnav-item globalnav-item-mac"><ul class="globalnav-submenu-trigger-group"><li class="globalnav-submenu-trigger-item"><a class="globalnav-link" href="/mac/">Mac</a></li></ul></div>
</div>
</div>
</li>
</ul></nav>
</body></html>`

const contentsNavCSS = `
#globalnav .globalnav-list{display:flex;justify-content:space-between;margin:0;padding:0;list-style:none}
#globalnav .globalnav-item{height:44px}
#globalnav .globalnav-menu{display:contents}
#globalnav .globalnav-flyout{display:inherit}
#globalnav .globalnav-menu-list{display:inherit}
#globalnav .globalnav-submenu-trigger-item{list-style:none}
`

func TestDisplayInheritFromContentsParent(t *testing.T) {
	doc, styles := resolveTestDoc(contentsNavHTML, contentsNavCSS)
	for _, id := range []string{"globalnav-list"} {
		cs := styles[findElementByID(&doc.Node, id).ID]
		if cs == nil {
			t.Fatalf("no computed style for #%s", id)
		}
		if cs.Display != style.DisplayFlex {
			t.Errorf("#%s Display = %v, want DisplayFlex", id, cs.Display)
		}
		if cs.ListStyleType != style.ListStyleNone {
			t.Errorf("#%s ListStyleType = %v, want ListStyleNone", id, cs.ListStyleType)
		}
	}
	for _, class := range []string{"globalnav-menu", "globalnav-flyout", "globalnav-menu-list"} {
		n := findElementByClass(&doc.Node, class)
		if n == nil {
			t.Fatalf("no element with class %s", class)
		}
		cs := styles[n.ID]
		if cs == nil {
			t.Fatalf("no computed style for .%s", class)
		}
		if cs.Display != style.DisplayContents {
			t.Errorf(".%s Display = %v, want DisplayContents", class, cs.Display)
		}
	}
}

func TestListStyleNoneShorthandClearsTypeAndImage(t *testing.T) {
	doc, styles := resolveTestDoc(
		`<html><body><ul id="a"><li>one</li></ul><ul id="b"><li>one</li></ul></body></html>`,
		`#a{list-style:none} #b{list-style:square none}`)
	a := styles[findElementByID(&doc.Node, "a").ID]
	if a == nil {
		t.Fatal("no computed style for #a")
	}
	if a.ListStyleType != style.ListStyleNone || a.ListStyleTypeRaw != "none" {
		t.Errorf("#a list-style-type = %v/%q, want none", a.ListStyleType, a.ListStyleTypeRaw)
	}
	if a.ListStyleImage != "none" {
		t.Errorf("#a list-style-image = %q, want none", a.ListStyleImage)
	}
	b := styles[findElementByID(&doc.Node, "b").ID]
	if b == nil {
		t.Fatal("no computed style for #b")
	}
	if b.ListStyleType != style.ListStyleSquare {
		t.Errorf("#b list-style-type = %v, want square", b.ListStyleType)
	}
	if b.ListStyleImage != "none" {
		t.Errorf("#b list-style-image = %q, want none", b.ListStyleImage)
	}
}
