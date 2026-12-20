package css

import "testing"

func TestParseImportRulesKeepTheirOrderOutsideRules(t *testing.T) {
	sheet := Parse(`@import url("theme.css");
@import "screen.css" screen and (min-width: 100px);
p.b { color: red; }`)
	if len(sheet.Imports) != 2 {
		t.Fatalf("imports = %d, want 2", len(sheet.Imports))
	}
	if sheet.Imports[0].Href != "theme.css" || sheet.Imports[0].Media != "" || sheet.Imports[0].HasLayer || sheet.Imports[0].HasSupports {
		t.Fatalf("first import = %+v", sheet.Imports[0])
	}
	if sheet.Imports[1].Href != "screen.css" || sheet.Imports[1].Media != "screen and (min-width: 100px)" {
		t.Fatalf("second import = %+v", sheet.Imports[1])
	}
	if len(sheet.Rules) != 1 || len(sheet.Rules[0].SelectorStrs) != 1 || sheet.Rules[0].SelectorStrs[0] != "p.b" {
		t.Fatalf("rules = %+v, want only the style rule", sheet.Rules)
	}
}

func TestParseImportRuleLayerAndSupports(t *testing.T) {
	sheet := Parse(`@import url("a.css") layer(foo) supports(display: grid) screen;
@import url("b.css") layer;
p.x { color: red; }`)
	if len(sheet.Imports) != 2 {
		t.Fatalf("imports = %d, want 2", len(sheet.Imports))
	}
	if !sheet.Imports[0].HasLayer || sheet.Imports[0].Layer != "foo" || !sheet.Imports[0].HasSupports || sheet.Imports[0].Supports != "display: grid" || sheet.Imports[0].Media != "screen" {
		t.Fatalf("first import = %+v", sheet.Imports[0])
	}
	if !sheet.Imports[1].HasLayer || sheet.Imports[1].Layer != "" || sheet.Imports[1].HasSupports || sheet.Imports[1].Media != "" {
		t.Fatalf("second import = %+v", sheet.Imports[1])
	}
}

func TestParseImportRuleAfterOtherRulesIsDropped(t *testing.T) {
	sheet := Parse(`@import url("early.css");
p.b { color: red; }
@import url("late.css");`)
	if len(sheet.Imports) != 1 || sheet.Imports[0].Href != "early.css" {
		t.Fatalf("imports = %+v, want only early.css", sheet.Imports)
	}
}

func TestParseImportRuleInsideMediaIsDropped(t *testing.T) {
	sheet := Parse(`@media screen { @import url("inner.css"); p.b { color: red; } }`)
	if len(sheet.Imports) != 0 {
		t.Fatalf("imports = %+v, want none from inside @media", sheet.Imports)
	}
	if len(sheet.Rules) != 1 {
		t.Fatalf("rules = %d, want 1", len(sheet.Rules))
	}
}

func TestParseImportRuleAfterCharsetIsKept(t *testing.T) {
	sheet := Parse(`@charset "utf-8";
@import url("theme.css");
p.b { color: red; }`)
	if len(sheet.Imports) != 1 || sheet.Imports[0].Href != "theme.css" {
		t.Fatalf("imports = %+v, want theme.css after @charset", sheet.Imports)
	}
}
