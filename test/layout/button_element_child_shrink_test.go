package layout_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

func TestButtonWithElementChildShrinksToItsContent(t *testing.T) {
	session, err := engine.NewSession(`<html><body style="margin:0">
<div style="display:flex; flex-wrap:wrap; width:960px">
<div id="logo" style="flex-grow:1; flex-shrink:0">X</div>
<div id="menu"><button id="btn" style="position:relative"><span style="display:inline-block; padding:5px 20px; border-right:1px solid #000">Menu</span></button></div>
</div>
<div id="plain" style="width:300px"><button id="plain-btn" style="position:relative"><span style="display:inline-block; padding:5px 20px; border-right:1px solid #000">Menu</span></button></div>
</body></html>`, nil, 1280, engine.WithViewportH(600))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	btn := findByID(session.Arena, "btn")
	menu := findByID(session.Arena, "menu")
	logo := findByID(session.Arena, "logo")
	plainBtn := findByID(session.Arena, "plain-btn")
	if btn == nil || menu == nil || logo == nil || plainBtn == nil {
		t.Fatal("missing layout objects")
	}
	if btn.W >= 200 {
		t.Errorf("flex button width = %v, want its content width, not the flex line width", btn.W)
	}
	if plainBtn.W >= 150 {
		t.Errorf("plain button width = %v, want its content width, not the containing block width", plainBtn.W)
	}
	if menu.Y != logo.Y {
		t.Errorf("menu y = %v, logo y = %v; want the menu beside the logo on one flex line", menu.Y, logo.Y)
	}
	if menu.X <= logo.X {
		t.Errorf("menu x = %v, logo x = %v; want the menu after the logo", menu.X, logo.X)
	}
}
