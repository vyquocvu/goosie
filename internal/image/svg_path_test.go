package image

import (
	"math"
	"os"
	"testing"
)

func TestSVGPathFill(t *testing.T) {
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 20 20"><g fill="#000"><path d="M1 3h18v2H1zm0 6h18v2H1zm0 6h18v2H1z"/></g></svg>`)
	img, err := Decode(data)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	opaque := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a > 0x8000 {
				opaque++
			}
		}
	}
	if opaque < 80 {
		t.Errorf("opaque pixels = %d, want >= 80", opaque)
	}
}

func TestSVGPathRelative(t *testing.T) {
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><path d="M1 1l8 0 0 8 -8 0z" fill="red"/></svg>`)
	img, err := Decode(data)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	r, g, b, a := img.At(5, 5).RGBA()
	if a < 0x8000 || r < 0x8000 || g > 0x8000 || b > 0x8000 {
		t.Errorf("center = (%d,%d,%d,%d), want opaque red", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestSVGMenuIconFile(t *testing.T) {
	data, err := os.ReadFile("/tmp/dbg/menu.svg")
	if err != nil {
		t.Skip(err)
	}
	img, err := Decode(data)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	opaque := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a > 0x8000 {
				opaque++
			}
		}
	}
	if opaque < 80 {
		t.Errorf("menu opaque pixels = %d, want >= 80", opaque)
	}
}

func TestSVGArcFlagGeometry(t *testing.T) {
	cases := []struct {
		d                      string
		minX, minY, maxX, maxY float64
	}{
		{"M0 0 A50 50 0 0 1 50 50", 0, 0, 50, 50},
		{"M0 0 A50 50 0 0 0 50 50", 0, 0, 50, 50},
		{"M0 0 A50 50 0 1 1 50 50", 0, -50, 100, 50},
		{"M0 0 A50 50 0 1 0 50 50", -50, 0, 50, 100},
	}
	for _, c := range cases {
		subs := svgPath(c.d)
		if len(subs) != 1 || len(subs[0].pts) == 0 {
			t.Fatalf("%s: subpaths = %d", c.d, len(subs))
		}
		minX, minY, maxX, maxY := 1e9, 1e9, -1e9, -1e9
		for _, p := range subs[0].pts {
			if p[0] < minX {
				minX = p[0]
			}
			if p[0] > maxX {
				maxX = p[0]
			}
			if p[1] < minY {
				minY = p[1]
			}
			if p[1] > maxY {
				maxY = p[1]
			}
		}
		if math.Abs(minX-c.minX) > 0.1 || math.Abs(minY-c.minY) > 0.1 ||
			math.Abs(maxX-c.maxX) > 0.1 || math.Abs(maxY-c.maxY) > 0.1 {
			t.Errorf("%s: bbox = (%.1f,%.1f)-(%.1f,%.1f), want (%.1f,%.1f)-(%.1f,%.1f)",
				c.d, minX, minY, maxX, maxY, c.minX, c.minY, c.maxX, c.maxY)
		}
	}
}

func svgAlphaAt(t *testing.T, body string, x, y int) uint32 {
	t.Helper()
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 20 20">` + body + `</svg>`)
	img, err := Decode(data)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	_, _, _, a := img.At(x, y).RGBA()
	return a
}

func TestSVGPathFillRuleSeparatesContours(t *testing.T) {
	outer := "M2 2h16v16H2z"
	holeSame := "M6 6h8v8H6z"
	holeOpposite := "M6 6v8h8V6z"
	cases := []struct {
		name  string
		rule  string
		inner string
		want  bool
	}{
		{"nonzero same winding fills the overlap", "", holeSame, true},
		{"evenodd leaves a hole", "evenodd", holeSame, false},
		{"nonzero opposite winding leaves a hole", "", holeOpposite, false},
		{"evenodd opposite winding leaves a hole", "evenodd", holeOpposite, false},
	}
	for _, c := range cases {
		attr := ""
		if c.rule != "" {
			attr = ` fill-rule="` + c.rule + `"`
		}
		a := svgAlphaAt(t, `<path`+attr+` d="`+outer+` `+c.inner+`" fill="#000"/>`, 10, 10)
		got := a > 0x8000
		if got != c.want {
			t.Errorf("%s: center alpha = %d, want filled=%v", c.name, a, c.want)
		}
		if a := svgAlphaAt(t, `<path`+attr+` d="`+outer+` `+c.inner+`" fill="#000"/>`, 3, 3); a <= 0x8000 {
			t.Errorf("%s: outer ring at (3,3) alpha = %d, want filled", c.name, a)
		}
	}
}
