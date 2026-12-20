package layout_test

import (
	"testing"
)

func TestCarouselSlidesShareOneGridRow(t *testing.T) {
	arena := sessionH(t, `<!DOCTYPE html><html><body style="margin:0">
<ul style="display:grid;grid-template-columns:434px 434px 434px;gap:16px;overflow-x:scroll;overflow-y:hidden;position:relative;margin:0;padding:0">
<li style="display:flex;flex-direction:column;align-items:center;list-style-type:none;margin:0"><div id="card0" style="height:0;position:relative;width:100%;padding-bottom:133.108%"><div style="padding:12px;position:absolute;top:0;left:0;right:0;bottom:0;height:100%;width:100%"><div style="position:absolute;top:0;left:0;right:0;bottom:0;width:100%"><img style="position:absolute;top:0;left:0;right:0;bottom:0;width:100%" src="slide1.png"></div></div></div></li>
<li style="display:flex;flex-direction:column;align-items:center;list-style-type:none;margin:0"><div id="card1" style="height:0;position:relative;width:100%;padding-bottom:133.108%"><div style="padding:12px;position:absolute;top:0;left:0;right:0;bottom:0;height:100%;width:100%"><div style="position:absolute;top:0;left:0;right:0;bottom:0;width:100%"><img style="position:absolute;top:0;left:0;right:0;bottom:0;width:100%" src="slide2.png"></div></div></div></li>
<li style="display:flex;flex-direction:column;align-items:center;list-style-type:none;margin:0"><div id="card2" style="height:0;position:relative;width:100%;padding-bottom:133.108%"><div style="padding:12px;position:absolute;top:0;left:0;right:0;bottom:0;height:100%;width:100%"><div style="position:absolute;top:0;left:0;right:0;bottom:0;width:100%"><img style="position:absolute;top:0;left:0;right:0;bottom:0;width:100%" src="slide3.png"></div></div></div></li>
</ul>
</body></html>`, 800, 600)

	slides := findAllByTag(arena, "li")
	if len(slides) != 3 {
		t.Fatalf("slides = %d, want 3", len(slides))
	}
	imgs := findAllByTag(arena, "img")
	if len(imgs) != 3 {
		t.Fatalf("images = %d, want 3", len(imgs))
	}
	for i, slide := range slides {
		if !almostEqual(slide.Y, slides[0].Y) {
			t.Errorf("slide %d Y = %v, want %v (all slides share one row)", i, slide.Y, slides[0].Y)
		}
		if !almostEqual(slide.W, 434) {
			t.Errorf("slide %d W = %v, want 434", i, slide.W)
		}
		if !almostEqual(imgs[i].Y, slide.Y) {
			t.Errorf("image %d Y = %v, want its own slide's Y %v", i, imgs[i].Y, slide.Y)
		}
	}
	for i := 0; i < 3; i++ {
		card := findByID(arena, "card"+string(rune('0'+i)))
		if card == nil {
			t.Fatalf("card %d not found", i)
		}
		if want := float32(434 * 1.33108); !almostEqual(card.PaddingBottom, want) {
			t.Errorf("card %d padding-bottom = %v, want %v", i, card.PaddingBottom, want)
		}
	}
}
