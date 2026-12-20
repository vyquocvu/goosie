package style_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/style"
	"github.com/vyquocvu/goosie/test/domtest"
)

// qc:BR-333
func TestCustomPropertyNamesKeepTheirCase(t *testing.T) {
	doc := domtest.Parse(`<html><body><p id="p">text</p></body></html>`)
	sheet := css.Parse(`:root{--xhUGwc:#ffffff;--XHUGWC:#000000}body{background:var(--xhUGwc)}p{color:var(--XHUGWC)}`)
	styles := style.Resolve(doc, []*css.Stylesheet{sheet}, nil)

	body := styles[doc.ElementsByTagName("body")[0].ID]
	p := styles[doc.ElementByID("p").ID]
	if body == nil || p == nil {
		t.Fatal("missing body or paragraph style")
	}
	if want := col(0xff, 0xff, 0xff, 0xff); body.BackgroundColor != want {
		t.Errorf("body background = %+v, want %+v from --xhUGwc", body.BackgroundColor, want)
	}
	if want := col(0x00, 0x00, 0x00, 0xff); p.Color != want {
		t.Errorf("p color = %+v, want %+v from --XHUGWC", p.Color, want)
	}
	if p.Custom["--xhUGwc"] != "#ffffff" {
		t.Errorf("--xhUGwc = %q, want the lower-camel definition", p.Custom["--xhUGwc"])
	}
	if p.Custom["--XHUGWC"] != "#000000" {
		t.Errorf("--XHUGWC = %q, want the upper-case definition", p.Custom["--XHUGWC"])
	}
}

// qc:BR-333
func TestCustomPropertyCaseSurvivesInlineStyle(t *testing.T) {
	const html = `<html><body><p id="p" style="--Foo:#123456;color:var(--Foo)">text</p></body></html>`
	p := styleFor(t, html, ``, "p")
	if want := col(0x12, 0x34, 0x56, 0xff); p.Color != want {
		t.Errorf("inline custom property color = %+v, want %+v", p.Color, want)
	}
}
