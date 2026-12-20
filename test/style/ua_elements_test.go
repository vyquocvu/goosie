package style_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/style"
)

func TestUADefaultsForHgroupMarkNobrXmp(t *testing.T) {
	hgroup := styleFor(t, `<html><body><hgroup><h1>t</h1></hgroup></body></html>`, "", "hgroup")
	if hgroup.Display != style.DisplayBlock {
		t.Errorf("hgroup display = %v, want block", hgroup.Display)
	}
	mark := styleFor(t, `<html><body><p><mark>m</mark></p></body></html>`, "", "mark")
	if mark.BackgroundColor != (css.Color{R: 255, G: 255, B: 0, A: 255}) {
		t.Errorf("mark background = %+v, want yellow", mark.BackgroundColor)
	}
	nobr := styleFor(t, `<html><body><nobr>x</nobr></body></html>`, "", "nobr")
	if nobr.WhiteSpace != style.WhiteSpaceNowrap {
		t.Errorf("nobr white-space = %v, want nowrap", nobr.WhiteSpace)
	}
	for _, tag := range []string{"xmp", "plaintext"} {
		s := styleFor(t, `<html><body><`+tag+`>x</`+tag+`></body></html>`, "", tag)
		if s.Display != style.DisplayBlock {
			t.Errorf("%s display = %v, want block", tag, s.Display)
		}
		if s.WhiteSpace != style.WhiteSpacePre {
			t.Errorf("%s white-space = %v, want pre", tag, s.WhiteSpace)
		}
	}
}
