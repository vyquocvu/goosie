package css_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
)

func TestFontPaletteValuesRuleParsing(t *testing.T) {
	input := `
@font-palette-values --BrandPalette {
	font-family: "CoolFont";
	base-palette: 2;
	override-colors: 0 #ff0000, 1 #00ff00;
}
`
	sheet := css.Parse(input)
	if len(sheet.FontPalettes) != 1 {
		t.Fatalf("expected 1 font-palette-values rule, got %d", len(sheet.FontPalettes))
	}

	fp := sheet.FontPalettes[0]
	if fp.Name != "--BrandPalette" {
		t.Errorf("expected name '--BrandPalette', got %q", fp.Name)
	}
	if fp.FontFamily != "\"CoolFont\"" {
		t.Errorf("expected font-family '\"CoolFont\"', got %q", fp.FontFamily)
	}
	if fp.BasePalette != "2" {
		t.Errorf("expected base-palette '2', got %q", fp.BasePalette)
	}
	if fp.OverrideColors != "0 rgb(255, 0, 0), 1 rgb(0, 255, 0)" {
		t.Errorf("expected override colors '0 rgb(255, 0, 0), 1 rgb(0, 255, 0)', got %q", fp.OverrideColors)
	}
}
