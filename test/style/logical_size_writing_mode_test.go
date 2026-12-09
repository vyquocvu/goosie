package style_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

func styleByID(t *testing.T, doc *dom.Document, styles map[dom.NodeID]*style.ComputedStyle, id string) *style.ComputedStyle {
	t.Helper()
	n := findElementByID(&doc.Node, id)
	if n == nil {
		t.Fatalf("no element with id %q", id)
	}
	s, ok := styles[n.ID]
	if !ok || s == nil {
		t.Fatalf("no computed style for id %q", id)
	}
	return s
}

func TestLogicalSizeVerticalInherited(t *testing.T) {
	doc, styles := resolveTestDoc(
		`<div id="p" style="writing-mode: vertical-rl"><div id="c">x</div></div>`,
		`#c { inline-size: 250px; block-size: 150px; min-inline-size: 100px; max-inline-size: 400px; min-block-size: 50px; max-block-size: 300px; }`,
	)
	s := styleByID(t, doc, styles, "c")
	if s.WritingMode != "vertical-rl" {
		t.Fatalf("writing-mode = %q, want vertical-rl", s.WritingMode)
	}
	if s.Height != 250 {
		t.Errorf("inline-size in vertical-rl: Height = %v, want 250", s.Height)
	}
	if s.Width != 150 {
		t.Errorf("block-size in vertical-rl: Width = %v, want 150", s.Width)
	}
	if s.MinHeight != 100 {
		t.Errorf("min-inline-size in vertical-rl: MinHeight = %v, want 100", s.MinHeight)
	}
	if s.MaxHeight != 400 {
		t.Errorf("max-inline-size in vertical-rl: MaxHeight = %v, want 400", s.MaxHeight)
	}
	if s.MinWidth != 50 {
		t.Errorf("min-block-size in vertical-rl: MinWidth = %v, want 50", s.MinWidth)
	}
	if s.MaxWidth != 300 {
		t.Errorf("max-block-size in vertical-rl: MaxWidth = %v, want 300", s.MaxWidth)
	}
}

func TestLogicalSizeVerticalDeclaredAfterSize(t *testing.T) {
	cases := []struct {
		name   string
		sheet  string
		width  float32
		height float32
	}{
		{"inline after", `#c { inline-size: 250px; writing-mode: vertical-rl; }`, -1, 250},
		{"block after", `#c { block-size: 150px; writing-mode: vertical-lr; }`, 150, -1},
		{"both after", `#c { inline-size: 250px; block-size: 150px; writing-mode: vertical-rl; }`, 150, 250},
		{"both before", `#c { writing-mode: vertical-rl; inline-size: 250px; block-size: 150px; }`, 150, 250},
		{"sideways", `#c { inline-size: 250px; block-size: 150px; writing-mode: sideways-rl; }`, 150, 250},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc, styles := resolveTestDoc(`<div id="c">x</div>`, tc.sheet)
			s := styleByID(t, doc, styles, "c")
			if s.Width != tc.width {
				t.Errorf("Width = %v, want %v", s.Width, tc.width)
			}
			if s.Height != tc.height {
				t.Errorf("Height = %v, want %v", s.Height, tc.height)
			}
		})
	}
}

func TestLogicalSizeChildFlipsWritingModeLocally(t *testing.T) {
	doc, styles := resolveTestDoc(
		`<div id="p" style="writing-mode: vertical-rl; inline-size: 200px"><div id="gc" style="writing-mode: horizontal-tb; inline-size: 90px; block-size: 40px">x</div></div>`,
		``,
	)
	p := styleByID(t, doc, styles, "p")
	if p.Height != 200 || p.Width != -1 {
		t.Errorf("parent vertical inline-size: Width/Height = %v/%v, want -1/200", p.Width, p.Height)
	}
	gc := styleByID(t, doc, styles, "gc")
	if gc.WritingMode != "horizontal-tb" {
		t.Fatalf("child writing-mode = %q, want horizontal-tb", gc.WritingMode)
	}
	if gc.Width != 90 || gc.Height != 40 {
		t.Errorf("child horizontal inline/block-size: Width/Height = %v/%v, want 90/40", gc.Width, gc.Height)
	}
}

func TestLogicalSizeWidthAndInlineSizeCascadeOrder(t *testing.T) {
	cases := []struct {
		name   string
		html   string
		sheet  string
		width  float32
		height float32
	}{
		{"vertical width then inline", `<div id="c">x</div>`, `#c { writing-mode: vertical-rl; width: 60px; inline-size: 250px; }`, 60, 250},
		{"vertical inline then width", `<div id="c">x</div>`, `#c { writing-mode: vertical-rl; inline-size: 250px; width: 60px; }`, 60, 250},
		{"vertical width then block", `<div id="c">x</div>`, `#c { writing-mode: vertical-rl; width: 60px; block-size: 150px; }`, 150, -1},
		{"vertical block then width", `<div id="c">x</div>`, `#c { writing-mode: vertical-rl; block-size: 150px; width: 60px; }`, 60, -1},
		{"vertical height then inline", `<div id="c">x</div>`, `#c { writing-mode: vertical-rl; height: 70px; inline-size: 250px; }`, -1, 250},
		{"vertical inline then height", `<div id="c">x</div>`, `#c { writing-mode: vertical-rl; inline-size: 250px; height: 70px; }`, -1, 70},
		{"horizontal width then inline", `<div id="c">x</div>`, `#c { width: 60px; inline-size: 250px; }`, 250, -1},
		{"horizontal inline then width", `<div id="c">x</div>`, `#c { inline-size: 250px; width: 60px; }`, 60, -1},
		{"vertical important block beats id width", `<div id="c" class="x">x</div>`, `#c { writing-mode: vertical-rl; width: 60px; } .x { block-size: 150px !important; }`, 150, -1},
		{"vertical min competition", `<div id="c">x</div>`, `#c { writing-mode: vertical-rl; min-width: 10px; min-inline-size: 30px; min-height: 20px; min-block-size: 40px; }`, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc, styles := resolveTestDoc(tc.html, tc.sheet)
			s := styleByID(t, doc, styles, "c")
			if tc.name == "vertical min competition" {
				if s.MinWidth != 40 {
					t.Errorf("MinWidth = %v, want 40 (min-block-size last for the physical width slot)", s.MinWidth)
				}
				if s.MinHeight != 20 {
					t.Errorf("MinHeight = %v, want 20 (min-height after min-inline-size)", s.MinHeight)
				}
				return
			}
			if s.Width != tc.width {
				t.Errorf("Width = %v, want %v", s.Width, tc.width)
			}
			if s.Height != tc.height {
				t.Errorf("Height = %v, want %v", s.Height, tc.height)
			}
		})
	}
}

func TestLogicalSizeInheritAcrossWritingModes(t *testing.T) {
	doc, styles := resolveTestDoc(
		`<div id="p" style="writing-mode: vertical-rl; inline-size: 200px; block-size: 80px"><div id="gc" style="writing-mode: horizontal-tb; inline-size: inherit; block-size: inherit">x</div><div id="gc2" style="writing-mode: horizontal-tb; width: inherit">y</div></div>`,
		``,
	)
	gc := styleByID(t, doc, styles, "gc")
	if gc.Width != 200 {
		t.Errorf("inline-size: inherit from vertical parent: Width = %v, want 200", gc.Width)
	}
	if gc.Height != 80 {
		t.Errorf("block-size: inherit from vertical parent: Height = %v, want 80", gc.Height)
	}
	gc2 := styleByID(t, doc, styles, "gc2")
	if gc2.Width != 80 {
		t.Errorf("width: inherit from vertical parent: Width = %v, want 80 (physical)", gc2.Width)
	}
}
