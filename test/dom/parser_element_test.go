package dom_test

import (
	"testing"

	"github.com/vyquocvu/goosie/test/domtest"
)

func TestNobrEndTagStopsFormattingReconstruction(t *testing.T) {
	doc := domtest.Parse(`<html><body><p><nobr id="nb">x</nobr><xmp id="xp">y</xmp></body></html>`)
	xp := doc.ElementByID("xp")
	if xp == nil {
		t.Fatal("missing xmp element")
	}
	for n := xp.Parent; n != nil; n = n.Parent {
		if n.Data == "nobr" {
			t.Fatal("xmp was reconstructed inside a nobr clone")
		}
	}
}

func TestImageStartTagBecomesImg(t *testing.T) {
	doc := domtest.Parse(`<html><body><image id="i" src="a.png"></body></html>`)
	img := doc.ElementByID("i")
	if img == nil {
		t.Fatal("missing element")
	}
	if img.Data != "img" {
		t.Errorf("element = %q, want img", img.Data)
	}
}
