package engine_test

import (
	"math"
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/paint"
)

type findBox struct {
	text           string
	x0, y0, x1, y1 float32
}

func findWordBoxes(sess *engine.Session) []findBox {
	objs := sess.Arena.Objects
	var out []findBox
	var walk func(layout.ObjectID)
	walk = func(id layout.ObjectID) {
		if id == 0 || int(id) >= len(objs) {
			return
		}
		o := &objs[id]
		if o.Node != nil && o.Node.Type == dom.NodeText {
			if x0, y0, x1, y1 := o.BorderRect(); x0 < x1 && y0 < y1 {
				out = append(out, findBox{text: o.Node.DataContent, x0: x0, y0: y0, x1: x1, y1: y1})
			}
		}
		for k := o.FirstKid; k != 0; k = objs[k].NextSibling {
			walk(k)
		}
	}
	walk(1)
	return out
}

func rectsNear(m engine.Match, x0, y0, x1, y1 float32) bool {
	const eps = 0.05
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < eps }
	return near(m.X0, x0) && near(m.Y0, y0) && near(m.X1, x1) && near(m.Y1, y1)
}

func TestFindFindsWord(t *testing.T) {
	sess, err := engine.NewSession(`<html><body style="margin: 0;"><p>hello world hello</p></body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}

	var world *findBox
	for i := range findWordBoxes(sess) {
		b := findWordBoxes(sess)[i]
		if b.text == "world" {
			world = &b
			break
		}
	}
	if world == nil {
		t.Fatal("word box for \"world\" not found")
	}

	got := sess.Find("world")
	if len(got) != 1 {
		t.Fatalf("Find(\"world\") = %d matches, want 1", len(got))
	}
	if !rectsNear(got[0], world.x0, world.y0, world.x1, world.y1) {
		t.Fatalf("Find(\"world\")[0] = %+v, want the world box rect %+v", got[0], *world)
	}
}

// qc:BR-136
func TestFindCaseInsensitive(t *testing.T) {
	sess, err := engine.NewSession(`<html><body style="margin: 0;"><p>hello world hello</p></body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}

	var hellos []findBox
	for _, b := range findWordBoxes(sess) {
		if b.text == "hello" {
			hellos = append(hellos, b)
		}
	}
	if len(hellos) != 2 {
		t.Fatalf("expected 2 hello boxes, got %d", len(hellos))
	}

	got := sess.Find("HELLO")
	if len(got) != 2 {
		t.Fatalf("Find(\"HELLO\") = %d matches, want 2", len(got))
	}
	for i, b := range hellos {
		if !rectsNear(got[i], b.x0, b.y0, b.x1, b.y1) {
			t.Fatalf("Find(\"HELLO\")[%d] = %+v, want %+v", i, got[i], b)
		}
	}
}

// qc:BR-136
func TestFindUnicodeCaseInsensitive(t *testing.T) {
	sess, err := engine.NewSession(`<html><body style="margin: 0;"><p>Tiếng Việt đất nước</p></body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}

	if got := sess.Find("TIẾNG VIỆT"); len(got) != 1 {
		t.Fatalf("Find(\"TIẾNG VIỆT\") = %d matches, want 1", len(got))
	}
	if got := sess.Find("việt"); len(got) != 1 {
		t.Fatalf("Find(\"việt\") = %d matches, want 1", len(got))
	}
	if got := sess.Find("ĐẤT"); len(got) != 1 {
		t.Fatalf("Find(\"ĐẤT\") = %d matches, want 1", len(got))
	}
	if got := sess.Find("tiếng"); len(got) != 1 {
		t.Fatalf("Find(\"tiếng\") = %d matches, want 1", len(got))
	}
	if got := sess.Find("tieng viet"); len(got) != 0 {
		t.Fatalf("Find without diacritics = %d matches, want 0 (no accent folding)", len(got))
	}
}

func TestFindSpansWords(t *testing.T) {
	sess, err := engine.NewSession(`<html><body style="margin: 0;"><p>hello world hello</p></body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}

	var boxes []findBox
	for _, b := range findWordBoxes(sess) {
		if b.text == "hello" || b.text == "world" {
			boxes = append(boxes, b)
		}
	}
	if len(boxes) != 3 {
		t.Fatalf("expected hello/world/hello boxes, got %d", len(boxes))
	}

	got := sess.Find("hello world")
	if len(got) != 1 {
		t.Fatalf("Find(\"hello world\") = %d matches, want 1", len(got))
	}
	want := boxes[0]
	if !rectsNear(got[0], want.x0, want.y0, boxes[1].x1, want.y1) {
		t.Fatalf("Find(\"hello world\")[0] = %+v, want span from hello x0 %v to world x1 %v", got[0], want.x0, boxes[1].x1)
	}
}

func TestFindAcrossParagraphs(t *testing.T) {
	sess, err := engine.NewSession(`<html><body style="margin: 0;"><p>needle one</p><p>two needle</p></body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}

	got := sess.Find("needle")
	if len(got) != 2 {
		t.Fatalf("Find(\"needle\") = %d matches, want 2", len(got))
	}
	if got[0].Y0 >= got[1].Y0 {
		t.Fatalf("matches not in document order: first y %v, second y %v", got[0].Y0, got[1].Y0)
	}
}

// qc:BR-134
func TestFindNoMatch(t *testing.T) {
	sess, err := engine.NewSession(`<html><body style="margin: 0;"><p>hello world</p></body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}
	if got := sess.Find("xyzzy"); len(got) != 0 {
		t.Fatalf("Find(\"xyzzy\") = %d matches, want 0", len(got))
	}
	if got := sess.Find(""); len(got) != 0 {
		t.Fatalf("Find(\"\") = %d matches, want 0", len(got))
	}
}

func findHighlightFills(list *paint.List, m engine.Match, scale float32) []paint.DisplayCmd {
	want := frame.RectF4(m.X0, m.Y0, m.X1, m.Y1).ToDevice(scale)
	var out []paint.DisplayCmd
	for _, c := range list.All() {
		if c.Kind == paint.CmdFill && c.Color.A() != 0 && c.Rect == want {
			out = append(out, c)
		}
	}
	return out
}

// qc:BR-133
func TestFindHighlightsPainted(t *testing.T) {
	sess, err := engine.NewSession(`<html><body style="margin: 0;"><p>hello world hello</p></body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}

	matches := sess.Find("hello")
	if len(matches) != 2 {
		t.Fatalf("Find(\"hello\") = %d matches, want 2", len(matches))
	}
	sess.SetFindActive(1)

	list, err := sess.PaintChecked(1)
	if err != nil {
		t.Fatalf("PaintChecked: %v", err)
	}
	inactive := findHighlightFills(list, matches[0], 1)
	if len(inactive) != 1 {
		t.Fatalf("inactive match highlights = %d, want 1", len(inactive))
	}
	active := findHighlightFills(list, matches[1], 1)
	if len(active) != 1 {
		t.Fatalf("active match highlights = %d, want 1", len(active))
	}
	if inactive[0].Color == active[0].Color {
		t.Fatalf("active highlight color %v equals inactive %v, want a distinct color", active[0].Color, inactive[0].Color)
	}

	sess.ClearFind()
	list, err = sess.PaintChecked(1)
	if err != nil {
		t.Fatalf("PaintChecked after ClearFind: %v", err)
	}
	for _, m := range matches {
		if n := len(findHighlightFills(list, m, 1)); n != 0 {
			t.Fatalf("highlights after ClearFind = %d, want 0", n)
		}
	}
}

func TestFindWithCaseSensitive(t *testing.T) {
	sess, err := engine.NewSession(`<html><body style="margin: 0;"><p>hello HELLO Hello</p></body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}
	if got := sess.FindWithCase("HELLO", true); len(got) != 1 {
		t.Fatalf("FindWithCase(\"HELLO\", true) = %d matches, want 1", len(got))
	}
	if got := sess.FindWithCase("hello", true); len(got) != 1 {
		t.Fatalf("FindWithCase(\"hello\", true) = %d matches, want 1", len(got))
	}
	if got := sess.FindWithCase("HELLO", false); len(got) != 3 {
		t.Fatalf("FindWithCase(\"HELLO\", false) = %d matches, want 3", len(got))
	}
	if got := sess.Find("HELLO"); len(got) != 3 {
		t.Fatalf("Find(\"HELLO\") = %d matches, want 3", len(got))
	}
}

func TestWindowFindDuringParseUsesDocumentSearch(t *testing.T) {
	rt, err := js.New(js.Options{URL: "https://example.test/"})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	sess, err := engine.NewSession(`<html><body style="margin: 0;"><p>needle here</p><p id="result"></p><script>document.getElementById("result").textContent = String(window.find("NEEDLE")) + "/" + String(window.find("absent"));</script></body></html>`, nil, 800, engine.WithJS(rt))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	result := sess.Doc.ElementByID("result")
	if result == nil {
		t.Fatal("result element missing")
	}
	if got := result.TextContent(); got != "true/false" {
		t.Fatalf("result = %q, want %q", got, "true/false")
	}
}

func TestWindowFindOnLoadUsesEngineFind(t *testing.T) {
	rt, err := js.New(js.Options{URL: "https://example.test/"})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	sess, err := engine.NewSession(`<html><body style="margin: 0;"><p>hello needle world</p><p id="result"></p><script>window.addEventListener("load", function() { document.getElementById("result").textContent = [window.find("NEEDLE"), window.find("NEEDLE", true), window.find("absent")].join("/"); });</script></body></html>`, nil, 800, engine.WithJS(rt))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	result := sess.Doc.ElementByID("result")
	if result == nil {
		t.Fatal("result element missing")
	}
	if got := result.TextContent(); got != "true/false/false" {
		t.Fatalf("result = %q, want %q", got, "true/false/false")
	}
	if _, err := sess.PaintChecked(1); err != nil {
		t.Fatalf("PaintChecked after window.find: %v", err)
	}
}

func TestFindEmptyArena(t *testing.T) {
	sess, err := engine.NewSession(`<html><body>hello</body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}
	sess.Arena = &layout.Arena{}
	if got := sess.Find("hello"); len(got) != 0 {
		t.Fatalf("Find with empty arena = %d matches, want 0", len(got))
	}
}
