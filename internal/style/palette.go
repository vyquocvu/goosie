package style

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func resolveFontPaletteUsed(cs *ComputedStyle, index *ruleIndex) {
	cs.FontPaletteUsed = ""
	if cs == nil {
		return
	}
	value := strings.TrimSpace(cs.FontPalette)
	lower := strings.ToLower(value)
	switch lower {
	case "", "normal", "light", "dark":
		if lower == "" {
			cs.FontPaletteUsed = "normal"
		} else {
			cs.FontPaletteUsed = lower
		}
		return
	}
	if !strings.HasPrefix(value, "--") {
		cs.FontPaletteUsed = "normal"
		return
	}
	if index == nil {
		cs.FontPaletteUsed = "normal"
		return
	}
	families := paletteFamilyCandidates(cs)
	var matched *css.FontPaletteValuesRule
	for i := range index.fontPalettes {
		rule := &index.fontPalettes[i]
		if rule.Name != value || rule.FontFamily == "" {
			continue
		}
		if paletteRuleFamilyMatches(rule.FontFamily, families) {
			matched = rule
		}
	}
	if matched == nil {
		cs.FontPaletteUsed = "normal"
		return
	}
	base := strings.ToLower(strings.TrimSpace(matched.BasePalette))
	if base == "" {
		base = "normal"
	}
	overrides := paletteColorOverrides(matched.OverrideColors)
	if len(overrides) == 0 {
		cs.FontPaletteUsed = base
		return
	}
	cs.FontPaletteUsed = base + "|" + strings.Join(overrides, ",")
}

func paletteFamilyCandidates(cs *ComputedStyle) map[string]bool {
	out := map[string]bool{}
	if name := normalizeFontName(cs.CustomFamily); name != "" {
		out[name] = true
	}
	for _, part := range splitPaletteList(cs.FontFamilyRaw) {
		if name := normalizeFontName(part); name != "" {
			out[name] = true
		}
	}
	if name := normalizeFontName(cs.FontFamilyRaw); name != "" {
		out[name] = true
	}
	return out
}

func paletteRuleFamilyMatches(list string, families map[string]bool) bool {
	for _, part := range splitPaletteList(list) {
		if families[normalizeFontName(part)] {
			return true
		}
	}
	return false
}

func splitPaletteList(s string) []string {
	var out []string
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func paletteColorOverrides(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	var out []string
	for _, item := range splitPaletteList(value) {
		item = strings.TrimSpace(item)
		sp := strings.IndexByte(item, ' ')
		if sp <= 0 {
			continue
		}
		idx, err := strconv.Atoi(strings.TrimSpace(item[:sp]))
		if err != nil || idx < 0 {
			continue
		}
		colorText := strings.TrimSpace(item[sp+1:])
		c, ok := css.ParseColor(colorText)
		if !ok {
			continue
		}
		out = append(out, fmt.Sprintf("%d=#%02x%02x%02x%02x", idx, c.R, c.G, c.B, c.A))
	}
	return out
}
