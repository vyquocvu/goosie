package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func fontLonghandInitial(prop string) string {
	switch prop {
	case "font-variant-caps", "font-variant-ligatures", "font-variant-east-asian",
		"font-variant-alternates", "font-variant-position", "font-variant-emoji",
		"font-feature-settings", "font-variation-settings", "font-language-override":
		return "normal"
	case "font-kerning":
		return "auto"
	case "font-optical-sizing":
		return "auto"
	case "font-size-adjust":
		return "none"
	case "font-synthesis", "font-synthesis-weight", "font-synthesis-style",
		"font-synthesis-small-caps", "font-synthesis-position":
		return "auto"
	case "font-stretch", "font-width":
		return "100%"
	}
	return "normal"
}

func parseFontVariantShorthand(cs *ComputedStyle, value string) {
	cs.ensureRare().FontVariant = strings.ToLower(strings.TrimSpace(value))
	caps := map[string]bool{"small-caps": true, "all-small-caps": true, "petite-caps": true, "all-petite-caps": true, "unicase": true, "titling-caps": true}
	ligatures := map[string]bool{"none": true, "common-ligatures": true, "no-common-ligatures": true, "discretionary-ligatures": true, "no-discretionary-ligatures": true, "historical-ligatures": true, "no-historical-ligatures": true, "contextual": true, "no-contextual": true}
	eastAsian := map[string]bool{"jis78": true, "jis83": true, "jis90": true, "jis04": true, "simplified": true, "traditional": true, "full-width": true, "proportional-width": true, "ruby": true}
	position := map[string]bool{"sub": true, "super": true}
	emoji := map[string]bool{"text": true, "emoji": true, "unicode": true}
	for _, token := range splitTopLevelSpace(strings.ToLower(strings.TrimSpace(value))) {
		switch {
		case caps[token]:
			cs.ensureRare().FontVariantCaps = token
		case ligatures[token]:
			cs.ensureRare().FontVariantLigatures = token
		case eastAsian[token]:
			cs.ensureRare().FontVariantEastAsian = token
		case position[token]:
			cs.ensureRare().FontVariantPosition = token
		case emoji[token]:
			cs.ensureRare().FontVariantEmoji = token
		case strings.HasPrefix(token, "historical-forms"), strings.HasPrefix(token, "styleset("),
			strings.HasPrefix(token, "stylistic("), strings.HasPrefix(token, "character-variant("),
			strings.HasPrefix(token, "swash("), strings.HasPrefix(token, "ornaments("),
			strings.HasPrefix(token, "annotation("):
			cs.ensureRare().FontVariantAlternates = token
		default:
			if strings.HasPrefix(token, "lining-nums") || strings.HasPrefix(token, "oldstyle-nums") ||
				strings.HasPrefix(token, "proportional-nums") || strings.HasPrefix(token, "tabular-nums") ||
				strings.HasPrefix(token, "diagonal-fractions") || strings.HasPrefix(token, "stacked-fractions") ||
				token == "ordinal" || token == "slashed-zero" {
				cs.FontVariantNumeric = token
			}
		}
	}
}

func parseListStyleShorthand(cs *ComputedStyle, value string) {
	value = strings.TrimSpace(value)
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
	typeSet, imageSet, positionSet := false, false, false
	typeLower, typeRaw, imageRaw, position := "disc", "disc", "none", "outside"
	noneCount := 0
	for _, part := range parts {
		lower := strings.ToLower(part)
		switch lower {
		case "inside", "outside":
			position, positionSet = lower, true
		case "none":
			noneCount++
		default:
			if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") ||
				strings.HasPrefix(lower, "linear-gradient(") || strings.HasPrefix(lower, "radial-gradient(") {
				imageRaw, imageSet = part, true
				continue
			}
			typeLower, typeRaw, typeSet = lower, CanonicalListStyleType(part), true
		}
	}
	if noneCount > 0 {
		if !typeSet {
			typeLower, typeRaw = "none", "none"
		}
		if !imageSet {
			imageRaw = "none"
		}
	}
	if !positionSet {
		position = "outside"
	}
	cs.ListStyleTypeRaw = typeRaw
	cs.ListStyleType = parseListStyleType(typeLower)
	cs.ListStyleImage = imageRaw
	cs.ensureRare().ListStylePosition = position
}

func validAlignKeyword(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "normal", "auto", "stretch", "center", "start", "end", "self-start", "self-end",
		"flex-start", "flex-end", "left", "right", "baseline", "first baseline", "last baseline",
		"space-between", "space-around", "space-evenly", "safe center", "unsafe center",
		"safe flex-start", "unsafe flex-start", "safe flex-end", "unsafe flex-end":
		return true
	}
	return false
}

func resolveBorderSpacingLength(token string, fontSize float32) float32 {
	parsed := css.ParseValue(token)
	if parsed.Type == css.ValueFunc {
		if v, ok := css.EvalCalc(token, fontSize, 0, 0); ok && v > 0 {
			return v
		}
		return 0
	}
	v := resolveLengthEm(parsed, 0, fontSize)
	if v < 0 {
		return 0
	}
	return v
}

func isValidWillChange(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return false
	}
	if s == "auto" {
		return true
	}
	for _, part := range strings.Split(s, ",") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			return false
		}
		switch tok {
		case "will-change", "none", "all", "auto", "default", "initial", "inherit", "unset", "revert", "revert-layer":
			return false
		}
		if tok == "scroll-position" || tok == "contents" {
			continue
		}
		for i := 0; i < len(tok); i++ {
			c := tok[i]
			if i == 0 && c >= '0' && c <= '9' {
				return false
			}
			isIdent := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
			if !isIdent {
				return false
			}
		}
	}
	return true
}
