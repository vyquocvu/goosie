package css

import (
	"testing"
)

func TestEvalCalcBasic(t *testing.T) {
	val, ok := EvalCalc("10px + 20px", 16, 800, 600)
	if !ok || val != 30 {
		t.Errorf("EvalCalc = %f, %v, want 30, true", val, ok)
	}

	val, ok = EvalCalc("100px - 40px", 16, 800, 600)
	if !ok || val != 60 {
		t.Errorf("EvalCalc = %f, %v, want 60, true", val, ok)
	}
}

func TestParseColor4(t *testing.T) {
	c, ok := ParseColor("lab(50% 20 30)")
	if !ok {
		t.Error("expected ParseColor to parse lab(...)")
	}
	if c.A != 255 {
		t.Errorf("alpha = %d, want 255", c.A)
	}

	c2, ok := ParseColor("oklab(0.6 0.1 0.1)")
	if !ok {
		t.Error("expected ParseColor to parse oklab(...)")
	}
	if c2.A != 255 {
		t.Errorf("alpha = %d, want 255", c2.A)
	}
}

func TestParseColorMix(t *testing.T) {
	c, ok := ParseColor("color-mix(in srgb, red, blue)")
	if !ok {
		t.Error("expected ParseColor to parse color-mix(...)")
	}
	if c.A != 255 {
		t.Errorf("alpha = %d, want 255", c.A)
	}

	c2, ok := ParseColor("light-dark(red, blue)")
	if !ok {
		t.Error("expected ParseColor to parse light-dark(...)")
	}
	if c2.R == 0 && c2.G == 0 && c2.B == 0 {
		t.Error("expected valid resolved color for light-dark")
	}
}

func TestParseColorMixGrammar(t *testing.T) {
	invalid := []string{
		"color-mix(in hsl, red -10%, blue)",
		"color-mix(in hsl, red 150%, blue)",
		"color-mix(in hsl hue, red, blue)",
		"color-mix(in hsl shorter, red, blue)",
		"color-mix(in hsl foo, red, blue)",
		"color-mix(in lab longer hue, red, blue)",
		"color-mix(in hsl, red blue)",
	}
	for _, value := range invalid {
		if _, ok := ParseColor(value); ok {
			t.Errorf("ParseColor(%q) accepted an invalid color-mix", value)
		}
	}
	valid := []string{
		"color-mix(in hsl, red calc(20%), blue)",
		"color-mix(in hsl longer hue, red, blue)",
		"color-mix(in srgb, red 70%, blue 30%)",
	}
	for _, value := range valid {
		if _, ok := ParseColor(value); !ok {
			t.Errorf("ParseColor(%q) rejected a valid color-mix", value)
		}
	}
}

func TestParseRelativeColorGrammar(t *testing.T) {
	invalid := []string{
		"rgb(from red r 10deg b)",
		"rgb(from red l g b)",
		"rgb(from red calc(r + 1%) g b)",
		"hsl(from red 10% s l)",
		"hsl(from red calc(h + 1deg) s l)",
		"lch(from lch(50 40 30) l 10deg h)",
		"lch(from lch(50 40 30) l c calc(h + 1deg))",
		"color(from red srgb x y z)",
		"color(from red xyz r g b)",
	}
	for _, value := range invalid {
		if _, ok := ParseColor(value); ok {
			t.Errorf("ParseColor(%q) accepted an invalid relative color", value)
		}
	}
	valid := []string{
		"rgb(from red calc(r + 1) g b)",
		"hsl(from red 10deg s l)",
		"lch(from lch(50 40 30) l c calc(h * 2))",
		"color(from red srgb r g b)",
	}
	for _, value := range valid {
		if _, ok := ParseColor(value); !ok {
			t.Errorf("ParseColor(%q) rejected a valid relative color", value)
		}
	}
}

func TestParseColorLayersComposite(t *testing.T) {
	c, ok := ParseColorLayers("color-layers(red, blue)", Color{}, "")
	if !ok || c.R != 255 || c.G != 0 || c.B != 0 || c.A != 255 {
		t.Errorf("color-layers(red, blue) = %+v, %v; want opaque red", c, ok)
	}
	c, ok = ParseColorLayers("color-layers(rgba(255, 0, 0, 0.5), blue)", Color{}, "")
	if !ok || c.A != 255 || c.R != 128 || c.G != 0 || c.B != 127 {
		t.Errorf("color-layers(rgba(255, 0, 0, 0.5), blue) = %+v, %v; want half red over blue", c, ok)
	}
	if _, ok := ParseColorLayers("color-layers(multiply, red, blue)", Color{}, ""); ok {
		t.Error("color-layers with a blend mode should not composite as normal")
	}
}

func TestParseFilterAndTransform(t *testing.T) {
	filters := ParseFilter("blur(5px) brightness(1.2)")
	if len(filters) != 2 {
		t.Errorf("parsed filters count = %d, want 2", len(filters))
	}

	transforms := ParseTransform("translateX(10px) rotate(45deg)")
	if len(transforms) != 2 {
		t.Errorf("parsed transforms count = %d, want 2", len(transforms))
	}
}

func TestParseBoxAndTextShadow(t *testing.T) {
	boxShadows := ParseBoxShadow("2px 4px 6px 8px rgba(0,0,0,0.5) inset")
	if len(boxShadows) != 1 {
		t.Errorf("box shadows count = %d, want 1", len(boxShadows))
	}
	if !boxShadows[0].Inset {
		t.Error("expected inset box shadow")
	}

	textShadows := ParseTextShadow("1px 2px 3px red")
	if len(textShadows) != 1 {
		t.Errorf("text shadows count = %d, want 1", len(textShadows))
	}
}

func TestParseBorderImage(t *testing.T) {
	src := ParseBorderImageSource("url(foo.png)")
	if src != "foo.png" {
		t.Errorf("ParseBorderImageSource = %q", src)
	}

	slice, ok := ParseBorderImageSlice("10 20 30 40 fill")
	if !ok {
		t.Error("expected ParseBorderImageSlice to succeed")
	}
	if !slice.Fill {
		t.Error("expected border image slice fill to be true")
	}
}

func TestParseKeyframesAndDuration(t *testing.T) {
	stops, err := ParseKeyframes("0% { opacity: 0; } 100% { opacity: 1; }")
	if err != nil {
		t.Fatalf("ParseKeyframes failed: %v", err)
	}
	if len(stops) != 2 {
		t.Errorf("keyframes stops count = %d, want 2", len(stops))
	}

	d := ParseDuration("500ms")
	if d.Milliseconds() != 500 {
		t.Errorf("ParseDuration(500ms) = %v", d)
	}
}

func TestScanAndPayloadURL(t *testing.T) {
	tok, ok := ScanURL("url('https://example.com/img.png')")
	if !ok {
		t.Error("expected ScanURL to succeed")
	}
	payload := URLPayload(tok)
	if payload != "https://example.com/img.png" {
		t.Errorf("URLPayload = %q, want 'https://example.com/img.png'", payload)
	}
}
