package css

import (
	"strings"
)

var paletteMixColorSpaces = map[string]string{
	"srgb": "srgb", "srgb-linear": "srgb-linear",
	"display-p3": "display-p3", "display-p3-linear": "display-p3-linear",
	"a98-rgb": "a98-rgb", "prophoto-rgb": "prophoto-rgb", "rec2020": "rec2020",
	"lab": "lab", "xyz": "xyz-d65", "xyz-d50": "xyz-d50", "xyz-d65": "xyz-d65",
	"hsl": "hsl", "hwb": "hwb", "lch": "lch", "oklch": "oklch", "oklab": "oklab",
}

var paletteMixPolarSpaces = map[string]bool{"hsl": true, "hwb": true, "lch": true, "oklch": true}

func paletteIdent(tok string) (string, bool) {
	lower := strings.ToLower(tok)
	switch lower {
	case "normal", "light", "dark":
		return lower, true
	}
	if strings.HasPrefix(tok, "--") && validIdent(tok) {
		return tok, true
	}
	return "", false
}

func canonicalPaletteMixMethod(text string) (string, bool) {
	fields := splitFontTokens(strings.ToLower(strings.TrimSpace(text)))
	if len(fields) < 2 || fields[0] != "in" {
		return "", false
	}
	space, ok := paletteMixColorSpaces[fields[1]]
	if !ok {
		return "", false
	}
	hue := ""
	if len(fields) > 2 {
		if len(fields) != 4 || fields[3] != "hue" {
			return "", false
		}
		switch fields[2] {
		case "shorter", "longer", "increasing", "decreasing":
			hue = fields[2]
		default:
			return "", false
		}
		if !paletteMixPolarSpaces[space] {
			return "", false
		}
	}
	if hue == "" || hue == "shorter" {
		return "in " + space, true
	}
	return "in " + space + " " + hue + " hue", true
}

type paletteMixComponent struct {
	text    string
	pctText string
	pct     float64
	has     bool
	calc    bool
}

func parsePaletteComponent(text string, computed bool) (paletteMixComponent, bool) {
	var out paletteMixComponent
	tokens := splitFontTokens(strings.TrimSpace(text))
	if len(tokens) == 0 || len(tokens) > 2 {
		return out, false
	}
	for _, tok := range tokens {
		lowerTok := strings.ToLower(tok)
		if strings.HasPrefix(lowerTok, "calc(") {
			if out.has {
				return out, false
			}
			n, ok := evalFontCalc(tok, 3)
			if !ok || n < 0 || n > 100 {
				return out, false
			}
			out.has = true
			if computed {
				out.pct = n
			} else {
				out.calc = true
				out.pctText = tok
			}
			continue
		}
		if strings.HasSuffix(tok, "%") {
			if out.has {
				return out, false
			}
			n, unit, ok := fontNumericToken(tok)
			if !ok || unit != "%" || n < 0 || n > 100 {
				return out, false
			}
			out.pct, out.has = n, true
			continue
		}
		if strings.HasPrefix(lowerTok, "palette-mix(") {
			if out.text != "" {
				return out, false
			}
			canonical, ok := PaletteMixValue(tok, computed)
			if !ok {
				return out, false
			}
			out.text = canonical
			continue
		}
		ident, ok := paletteIdent(tok)
		if !ok || out.text != "" {
			return out, false
		}
		out.text = ident
	}
	if out.text == "" {
		return out, false
	}
	return out, true
}

func PaletteMixValue(value string, computed bool) (string, bool) {
	s := strings.TrimSpace(value)
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "palette-mix(") || !strings.HasSuffix(s, ")") {
		return "", false
	}
	inner := s[len("palette-mix(") : len(s)-1]
	parts := splitTopLevel(inner, ',')
	if len(parts) < 2 {
		return "", false
	}
	method := ""
	if first := strings.TrimSpace(parts[0]); strings.HasPrefix(strings.ToLower(first), "in ") {
		canonical, ok := canonicalPaletteMixMethod(first)
		if !ok {
			return "", false
		}
		method = canonical
		parts = parts[1:]
	}
	if len(parts) == 0 {
		return "", false
	}
	components := make([]paletteMixComponent, 0, len(parts))
	for _, part := range parts {
		component, ok := parsePaletteComponent(part, computed)
		if !ok {
			return "", false
		}
		components = append(components, component)
	}
	if len(components) == 2 {
		a, b := &components[0], &components[1]
		switch {
		case a.has && !a.calc && !b.has:
			b.pct, b.has = 100-a.pct, true
		case b.has && !b.calc && !a.has:
			a.pct, a.has = 100-b.pct, true
		case !a.has && !b.has:
			a.pct, a.has = 50, true
			b.pct, b.has = 50, true
		}
	} else if len(components) > 2 {
		specified := 0.0
		missing := 0
		anySpecified := false
		anyCalc := false
		for _, component := range components {
			if component.has {
				anySpecified = true
				specified += component.pct
				anyCalc = anyCalc || component.calc
			} else {
				missing++
			}
		}
		if anySpecified && !anyCalc && missing > 0 {
			share := (100 - specified) / float64(missing)
			if share > 0 {
				for i := range components {
					if !components[i].has {
						components[i].pct, components[i].has = share, true
					}
				}
			}
		}
	}
	omitAll := false
	if len(components) == 1 && components[0].has && !components[0].calc && components[0].pct == 100 {
		omitAll = true
	}
	omitBoth := len(components) == 2 && components[0].has && components[1].has &&
		!components[0].calc && !components[1].calc &&
		components[0].pct == 50 && components[1].pct == 50
	serialized := make([]string, 0, len(components))
	for _, component := range components {
		text := component.text
		switch {
		case component.calc:
			text += " " + component.pctText
		case component.has && !omitBoth && !omitAll:
			text += " " + formatFontNumber(component.pct) + "%"
		}
		serialized = append(serialized, text)
	}
	out := "palette-mix("
	if method != "" && method != "in oklab" {
		out += method + ", "
	}
	return out + strings.Join(serialized, ", ") + ")", true
}

func FontPaletteValue(value string, computed bool) (string, bool) {
	v := strings.TrimSpace(value)
	if kw, ok := fontWideKeyword(v); ok {
		return kw, true
	}
	lower := strings.ToLower(v)
	switch lower {
	case "normal", "light", "dark":
		return lower, true
	}
	if strings.HasPrefix(v, "--") && validIdent(v) {
		return v, true
	}
	return PaletteMixValue(v, computed)
}
