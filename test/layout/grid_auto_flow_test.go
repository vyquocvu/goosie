package layout_test

import "testing"

func TestGridAutoFlowColumnCarouselSlidesShareOneRow(t *testing.T) {
	arena := sessionH(t, `<!DOCTYPE html><html><body style="margin:0">
<section id="hero" style="margin:0">
<ul id="carousel" style="display:grid;grid-auto-flow:column;grid-auto-columns:1320px;max-height:fit-content;margin:0;padding:0;list-style:none">
<li style="height:600px;margin:0"></li>
<li style="height:600px;margin:0"></li>
<li style="height:600px;margin:0"></li>
<li style="height:600px;margin:0"></li>
<li style="height:600px;margin:0"></li>
<li style="height:600px;margin:0"></li>
<li style="height:600px;margin:0"></li>
</ul>
</section>
</body></html>`, 1600, 900)

	slides := findAllByTag(arena, "li")
	if len(slides) != 7 {
		t.Fatalf("slides = %d, want 7", len(slides))
	}
	for i, slide := range slides {
		if !almostEqual(slide.Y, slides[0].Y) {
			t.Errorf("slide %d Y = %v, want %v (one row)", i, slide.Y, slides[0].Y)
		}
		if !almostEqual(slide.X, float32(i)*1320) {
			t.Errorf("slide %d X = %v, want %v", i, slide.X, float32(i)*1320)
		}
		if !almostEqual(slide.W, 1320) {
			t.Errorf("slide %d W = %v, want 1320 (grid-auto-columns)", i, slide.W)
		}
	}

	carousel := findByID(arena, "carousel")
	if carousel == nil {
		t.Fatal("carousel not found")
	}
	if !almostEqual(carousel.H, 600) {
		t.Errorf("carousel H = %v, want 600 (one 600px row, not 7 stacked slides)", carousel.H)
	}
	hero := findByID(arena, "hero")
	if hero == nil {
		t.Fatal("hero section not found")
	}
	if !almostEqual(hero.H, 600) {
		t.Errorf("hero section H = %v, want 600", hero.H)
	}
}

func TestGridAutoFlowRowKeepsSlidesStacked(t *testing.T) {
	arena := sessionH(t, `<!DOCTYPE html><html><body style="margin:0">
<ul id="stack" style="display:grid;margin:0;padding:0;list-style:none">
<li style="height:100px;margin:0"></li>
<li style="height:100px;margin:0"></li>
<li style="height:100px;margin:0"></li>
</ul>
</body></html>`, 800, 600)

	slides := findAllByTag(arena, "li")
	if len(slides) != 3 {
		t.Fatalf("slides = %d, want 3", len(slides))
	}
	for i := 1; i < len(slides); i++ {
		if !almostEqual(slides[i].Y, slides[i-1].Y+100) {
			t.Errorf("slide %d Y = %v, want %v", i, slides[i].Y, slides[i-1].Y+100)
		}
	}
}
