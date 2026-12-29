package js

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

type bgLayer struct {
	image      string
	position   string
	size       string
	repeat     string
	attachment string
	origin     string
	clip       string
	color      string
}

func isBgBoxToken(tok string) bool {
	switch strings.ToLower(tok) {
	case "border-box", "padding-box", "content-box", "text", "border-area":
		return true
	}
	return false
}

func isBgClipOnlyBox(tok string) bool {
	switch strings.ToLower(tok) {
	case "text", "border-area":
		return true
	}
	return false
}

func isBgOriginBox(tok string) bool {
	switch strings.ToLower(tok) {
	case "border-box", "padding-box", "content-box":
		return true
	}
	return false
}

func isBgRepeatToken(tok string) bool {
	switch strings.ToLower(tok) {
	case "repeat", "repeat-x", "repeat-y", "no-repeat", "space", "round":
		return true
	}
	return false
}

func isBgAttachmentToken(tok string) bool {
	switch strings.ToLower(tok) {
	case "scroll", "fixed", "local":
		return true
	}
	return false
}

func isBgPositionKeyword(tok string) bool {
	switch strings.ToLower(tok) {
	case "left", "center", "right", "top", "bottom":
		return true
	}
	return false
}

func isBgLengthOrPercent(tok string) bool {
	v := css.ParseValue(tok)
	return v.Type == css.ValueLength || v.Type == css.ValuePercentage || v.Type == css.ValueNumber && v.Num == 0
}

func isBgPositionToken(tok string) bool {
	return isBgPositionKeyword(tok) || isBgLengthOrPercent(tok)
}

func isBgSizeToken(tok string) bool {
	lower := strings.ToLower(tok)
	if lower == "auto" || lower == "cover" || lower == "contain" {
		return true
	}
	return isBgLengthOrPercent(tok)
}

func isBgImageToken(tok string) bool {
	lower := strings.ToLower(tok)
	if lower == "none" {
		return true
	}
	return strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "linear-gradient(") || strings.HasPrefix(lower, "radial-gradient(") || strings.HasPrefix(lower, "conic-gradient(") || strings.HasPrefix(lower, "image(") || strings.HasPrefix(lower, "repeating-linear-gradient(") || strings.HasPrefix(lower, "repeating-radial-gradient(") || strings.HasPrefix(lower, "repeating-conic-gradient(") || strings.HasPrefix(lower, "-webkit-")
}

func isBgColorToken(tok string) bool {
	lower := strings.ToLower(tok)
	if lower == "currentcolor" || lower == "transparent" {
		return true
	}
	v := css.ParseValue(tok)
	return v.Type == css.ValueColor
}

func splitBgLayers(value string) []string {
	var out []string
	depth := 0
	start := 0
	var quote byte
	for i := 0; i < len(value); i++ {
		c := value[i]
		if quote != 0 {
			if c == quote && (i == 0 || value[i-1] != '\\') {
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
				out = append(out, strings.TrimSpace(value[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(value[start:]))
	return out
}

func parseBgLayer(tokens []string, isFinal bool) (bgLayer, bool) {
	l := bgLayer{
		image:      "none",
		position:   "0% 0%",
		size:       "auto",
		repeat:     "repeat",
		attachment: "scroll",
		origin:     "padding-box",
		clip:       "border-box",
	}
	if isFinal {
		l.color = ""
	}
	var pos []string
	var boxes []string
	var repeat []string
	colorSet := false
	lastWasPos := false
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		lower := strings.ToLower(t)
		if t == "/" {
			if !lastWasPos || len(pos) == 0 {
				return bgLayer{}, false
			}
			var sz []string
			for j := i + 1; j < len(tokens); j++ {
				if !isBgSizeToken(tokens[j]) {
					break
				}
				sz = append(sz, tokens[j])
				i = j
				if len(sz) == 2 {
					break
				}
			}
			if len(sz) == 0 {
				return bgLayer{}, false
			}
			l.size = strings.Join(sz, " ")
			lastWasPos = false
			continue
		}
		if isBgAttachmentToken(lower) {
			l.attachment = lower
			lastWasPos = false
			continue
		}
		if isBgRepeatToken(lower) {
			repeat = append(repeat, lower)
			if len(repeat) > 2 {
				return bgLayer{}, false
			}
			lastWasPos = false
			continue
		}
		if isBgBoxToken(lower) {
			boxes = append(boxes, lower)
			if len(boxes) > 2 {
				return bgLayer{}, false
			}
			lastWasPos = false
			continue
		}
		if isBgImageToken(t) {
			if l.image != "none" {
				return bgLayer{}, false
			}
			l.image = t
			lastWasPos = false
			continue
		}
		if isBgPositionToken(t) {
			pos = append(pos, t)
			if len(pos) > 4 {
				return bgLayer{}, false
			}
			lastWasPos = true
			continue
		}
		if isFinal && isBgColorToken(t) {
			if colorSet {
				return bgLayer{}, false
			}
			l.color = t
			colorSet = true
			lastWasPos = false
			continue
		}
		return bgLayer{}, false
	}
	if len(repeat) == 1 {
		l.repeat = repeat[0]
	} else if len(repeat) == 2 {
		l.repeat = repeat[0] + " " + repeat[1]
	}
	if len(pos) > 0 {
		l.position = strings.Join(pos, " ")
	}
	if len(boxes) == 1 {
		b := boxes[0]
		if isBgClipOnlyBox(b) {
			l.clip = b
			l.origin = "border-box"
		} else {
			l.origin = b
			l.clip = b
		}
	} else if len(boxes) == 2 {
		b0, b1 := boxes[0], boxes[1]
		if isBgClipOnlyBox(b0) && isBgClipOnlyBox(b1) {
			sorted := []string{b0, b1}
			if sorted[0] > sorted[1] {
				sorted[0], sorted[1] = sorted[1], sorted[0]
			}
			l.origin = "border-box"
			l.clip = sorted[0] + " " + sorted[1]
		} else if isBgClipOnlyBox(b0) && !isBgClipOnlyBox(b1) {
			l.origin = b1
			l.clip = b0
		} else if !isBgClipOnlyBox(b0) && isBgClipOnlyBox(b1) {
			l.origin = b0
			l.clip = b1
		} else {
			l.origin = b0
			l.clip = b1
		}
	}
	return l, true
}

func parseBackgroundShorthand(value string) ([]bgLayer, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, false
	}
	layers := splitBgLayers(value)
	if len(layers) == 0 {
		return nil, false
	}
	out := make([]bgLayer, 0, len(layers))
	for i, layer := range layers {
		toks := splitInlineStyleTokens(strings.TrimSpace(layer))
		if len(toks) == 0 {
			return nil, false
		}
		if len(toks) == 1 && strings.EqualFold(toks[0], "none") && len(layers) == 1 {
			l := bgLayer{image: "none", position: "0% 0%", size: "auto", repeat: "repeat", attachment: "scroll", origin: "padding-box", clip: "border-box", color: "rgba(0, 0, 0, 0)"}
			return []bgLayer{l}, true
		}
		parsed, ok := parseBgLayer(toks, i == len(layers)-1)
		if !ok {
			return nil, false
		}
		if i != len(layers)-1 && parsed.color != "" {
			return nil, false
		}
		out = append(out, parsed)
	}
	return out, true
}

func bgSerializeColor(tok string) string {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return ""
	}
	lower := strings.ToLower(tok)
	if lower == "transparent" {
		return "rgba(0, 0, 0, 0)"
	}
	canon, ok := css.CanonicalComputedColor(tok)
	if ok {
		if !strings.Contains(lower, "(") && !strings.HasPrefix(lower, "#") {
			return lower
		}
		return canon
	}
	return lower
}

func bgSerializeImage(tok string) string {
	tok = strings.TrimSpace(tok)
	lower := strings.ToLower(tok)
	if lower == "none" {
		return "none"
	}
	if strings.HasPrefix(lower, "url(") {
		t, ok := css.ScanURL(tok)
		if ok {
			payload := css.URLPayload(t)
			return "url(\"" + payload + "\")"
		}
	}
	return tok
}

func bgCanonicalPosition(pos string) string {
	pos = strings.TrimSpace(pos)
	if pos == "" {
		return "0% 0%"
	}
	// Keep as-is but normalize spacing/case minimally
	parts := splitInlineStyleTokens(pos)
	if len(parts) == 0 {
		return "0% 0%"
	}
	// Map single keyword to 2-value form? The shorthand serialization expects "0% 0%" etc.
	// But tests give explicit positions; keep tokens joined.
	// Normalize "center" stays "center" etc.
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.ToLower(p))
	}
	// for two-value positions keep them
	if len(out) == 1 {
		switch out[0] {
		case "left":
			return "left center"
		case "right":
			return "right center"
		case "top":
			return "center top"
		case "bottom":
			return "center bottom"
		case "center":
			return "center center"
		default:
			return out[0] + " center"
		}
	}
	if len(out) == 2 {
		a, b := out[0], out[1]
		ax, ay, aok := bgPosAxis(a)
		bx, by, bok := bgPosAxis(b)
		if aok && bok {
			if ay && !ax && bx && !by {
				out[0], out[1] = b, a
			}
		}
		return out[0] + " " + out[1]
	}
	return strings.Join(out, " ")
}

func bgPosAxis(tok string) (x bool, y bool, ok bool) {
	switch strings.ToLower(tok) {
	case "left", "right":
		return true, false, true
	case "top", "bottom":
		return false, true, true
	case "center":
		return true, true, true
	}
	if isBgLengthOrPercent(tok) {
		return true, true, true
	}
	return false, false, false
}

func bgIsDefaultLayer(l bgLayer, isFinal bool) bool {
	if bgSerializeImage(l.image) != "none" {
		return false
	}
	if l.position != "" {
		p := bgCanonicalPosition(l.position)
		if p != "0% 0%" && p != "left top" {
			return false
		}
	}
	if strings.TrimSpace(l.size) != "" && strings.ToLower(strings.TrimSpace(l.size)) != "auto" && strings.ToLower(strings.TrimSpace(l.size)) != "auto auto" {
		return false
	}
	rep := strings.ToLower(strings.TrimSpace(l.repeat))
	if rep != "" && rep != "repeat" && rep != "repeat repeat" {
		return false
	}
	att := strings.ToLower(strings.TrimSpace(l.attachment))
	if att != "" && att != "scroll" {
		return false
	}
	origin := strings.ToLower(strings.TrimSpace(l.origin))
	clip := strings.ToLower(strings.TrimSpace(l.clip))
	if origin == "" {
		origin = "padding-box"
	}
	if clip == "" {
		clip = "border-box"
	}
	if origin != "padding-box" || clip != "border-box" {
		return false
	}
	if isFinal {
		c := bgSerializeColor(l.color)
		if c != "" && c != "rgba(0, 0, 0, 0)" && strings.ToLower(strings.TrimSpace(l.color)) != "transparent" {
			return false
		}
	}
	return true
}

func bgNormalizeSize(size string) string {
	size = strings.ToLower(strings.TrimSpace(size))
	if size == "" || size == "auto" || size == "auto auto" {
		return "auto"
	}
	parts := splitInlineStyleTokens(size)
	if len(parts) == 1 {
		v := strings.ToLower(parts[0])
		if v == "cover" || v == "contain" || v == "auto" {
			return v
		}
		return v + " auto"
	}
	if len(parts) == 2 {
		return strings.ToLower(parts[0]) + " " + strings.ToLower(parts[1])
	}
	return size
}

func bgSerializeLayer(l bgLayer, isFinal bool) string {
	var parts []string
	img := bgSerializeImage(l.image)
	defImg := img == "none"
	pos := bgCanonicalPosition(l.position)
	defPos := pos == "0% 0%"
	size := bgNormalizeSize(l.size)
	defSize := size == "auto"
	rep := strings.ToLower(strings.TrimSpace(l.repeat))
	if rep == "" {
		rep = "repeat"
	}
	defRep := rep == "repeat" || rep == "repeat repeat"
	att := strings.ToLower(strings.TrimSpace(l.attachment))
	if att == "" {
		att = "scroll"
	}
	defAtt := att == "scroll"
	origin := strings.ToLower(strings.TrimSpace(l.origin))
	clip := strings.ToLower(strings.TrimSpace(l.clip))
	if origin == "" {
		origin = "padding-box"
	}
	if clip == "" {
		clip = "border-box"
	}
	defBox := origin == "padding-box" && clip == "border-box"

	if !defImg {
		parts = append(parts, img)
	}
	if !defPos || !defSize {
		if !defPos {
			if defSize {
				parts = append(parts, pos)
			} else {
				parts = append(parts, pos+" / "+size)
			}
		} else {
			parts = append(parts, pos+" / "+size)
		}
	}
	if !defRep {
		parts = append(parts, rep)
	}
	if !defAtt {
		parts = append(parts, att)
	}
	if !defBox {
		if origin == clip && origin != "text" && origin != "border-area" {
			parts = append(parts, origin)
		} else {
			if origin == "border-box" && (clip == "border-area" || clip == "text") {
				parts = append(parts, clip)
			} else if origin == "padding-box" && clip == "border-box" {
			} else if origin == "border-box" && clip == "border-box" {
			} else {
				parts = append(parts, origin, clip)
			}
		}
	}
	if isFinal {
		c := strings.TrimSpace(l.color)
		defColor := c == "" || strings.EqualFold(c, "transparent") || bgSerializeColor(c) == "rgba(0, 0, 0, 0)"
		if !defColor {
			parts = append(parts, bgSerializeColor(c))
		} else if len(parts) == 0 && defImg {
			// all initial
			return ""
		}
	}
	return strings.Join(parts, " ")
}

func serializeBackgroundLayers(layers []bgLayer) string {
	if len(layers) == 0 {
		return ""
	}
	allDefault := true
	for i, l := range layers {
		if !bgIsDefaultLayer(l, i == len(layers)-1) {
			allDefault = false
			break
		}
	}
	if allDefault {
		last := layers[len(layers)-1]
		c := bgSerializeColor(last.color)
		if c == "" || c == "rgba(0, 0, 0, 0)" || strings.EqualFold(strings.TrimSpace(last.color), "transparent") {
			return "none"
		}
	}
	out := make([]string, 0, len(layers))
	for i, l := range layers {
		s := bgSerializeLayer(l, i == len(layers)-1)
		if s == "" {
			// default layer
			if len(layers) == 1 {
				// could be just color
				last := layers[len(layers)-1]
				c := bgSerializeColor(last.color)
				if c != "" && c != "rgba(0, 0, 0, 0)" {
					return c
				}
				return "none"
			}
			s = "none"
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func expandBackgroundInlineShorthand(value string) ([]string, []string, bool) {
	layers, ok := parseBackgroundShorthand(value)
	if !ok {
		return nil, nil, false
	}
	longhands := []string{"background-image", "background-position", "background-size", "background-repeat", "background-attachment", "background-origin", "background-clip", "background-color"}
	imgs := make([]string, 0, len(layers))
	poss := make([]string, 0, len(layers))
	sizes := make([]string, 0, len(layers))
	reps := make([]string, 0, len(layers))
	atts := make([]string, 0, len(layers))
	origins := make([]string, 0, len(layers))
	clips := make([]string, 0, len(layers))
	color := "rgba(0, 0, 0, 0)"
	for i, l := range layers {
		imgs = append(imgs, bgSerializeImage(l.image))
		poss = append(poss, bgCanonicalPosition(l.position))
		sz := bgNormalizeSize(l.size)
		sizes = append(sizes, sz)
		rep := strings.TrimSpace(l.repeat)
		if rep == "" {
			rep = "repeat"
		}
		reps = append(reps, rep)
		att := strings.TrimSpace(l.attachment)
		if att == "" {
			att = "scroll"
		}
		atts = append(atts, att)
		origin := strings.TrimSpace(l.origin)
		if origin == "" {
			origin = "padding-box"
		}
		clip := strings.TrimSpace(l.clip)
		if clip == "" {
			clip = "border-box"
		}
		origins = append(origins, origin)
		clips = append(clips, clip)
		if i == len(layers)-1 {
			if strings.TrimSpace(l.color) != "" {
				color = bgSerializeColor(l.color)
			} else {
				color = "transparent"
			}
		}
	}
	values := []string{
		strings.Join(imgs, ", "),
		strings.Join(poss, ", "),
		strings.Join(sizes, ", "),
		strings.Join(reps, ", "),
		strings.Join(atts, ", "),
		strings.Join(origins, ", "),
		strings.Join(clips, ", "),
		color,
	}
	return longhands, values, true
}

func inlineBackgroundLonghandFromShorthand(node *dom.Node, name string) (string, bool) {
	bg := inlineProperty(node, "background").value
	if strings.TrimSpace(bg) == "" {
		return "", false
	}
	if inlineProperty(node, name).value != "" {
		return "", false
	}
	longhands, values, ok := expandBackgroundInlineShorthand(bg)
	if !ok {
		return "", false
	}
	for i, lh := range longhands {
		if lh == name {
			return values[i], true
		}
	}
	return "", false
}

func inlineBackgroundShorthandValue(node *dom.Node) (string, bool) {
	bgDecl := inlineProperty(node, "background")
	if bgDecl.value != "" {
		layers, ok := parseBackgroundShorthand(bgDecl.value)
		if ok {
			for i := range layers {
				layers[i].position = bgCanonicalPosition(layers[i].position)
				sz := strings.TrimSpace(layers[i].size)
				if strings.EqualFold(sz, "auto auto") {
					sz = "auto"
				}
				layers[i].size = sz
				layers[i].repeat = strings.ToLower(strings.TrimSpace(layers[i].repeat))
				layers[i].attachment = strings.ToLower(strings.TrimSpace(layers[i].attachment))
				layers[i].origin = strings.ToLower(strings.TrimSpace(layers[i].origin))
				layers[i].clip = strings.ToLower(strings.TrimSpace(layers[i].clip))
				layers[i].image = bgSerializeImage(layers[i].image)
			}
			return serializeBackgroundLayers(layers), true
		}
		return bgDecl.value, true
	}
	names := []string{"background-image", "background-position", "background-size", "background-repeat", "background-attachment", "background-origin", "background-clip", "background-color"}
	vals := map[string]string{}
	any := false
	for _, n := range names {
		v := inlineProperty(node, n).value
		if v != "" {
			vals[n] = v
			any = true
		}
	}
	if !any {
		return "", false
	}
	for _, n := range names {
		if _, ok := vals[n]; !ok {
			return "", false
		}
	}
	imgs := splitBgLayers(vals["background-image"])
	poss := splitBgLayers(vals["background-position"])
	sizes := splitBgLayers(vals["background-size"])
	reps := splitBgLayers(vals["background-repeat"])
	atts := splitBgLayers(vals["background-attachment"])
	origins := splitBgLayers(vals["background-origin"])
	clips := splitBgLayers(vals["background-clip"])
	n := len(imgs)
	if n == 0 {
		return "", false
	}
	if len(poss) != n || len(sizes) != n || len(reps) != n || len(atts) != n || len(origins) != n || len(clips) != n {
		return "", false
	}
	layers := make([]bgLayer, 0, n)
	for i := 0; i < n; i++ {
		l := bgLayer{image: imgs[i], position: poss[i], size: sizes[i], repeat: reps[i], attachment: atts[i], origin: origins[i], clip: clips[i]}
		if i == n-1 {
			l.color = vals["background-color"]
		}
		layers = append(layers, l)
	}
	return serializeBackgroundLayers(layers), true
}

func rewriteBackgroundClip(background, clip string) (string, bool) {
	boxes := map[string]bool{"border-box": true, "padding-box": true, "content-box": true, "text": true, "border-area": true}
	clip = strings.ToLower(strings.TrimSpace(clip))
	if !boxes[clip] {
		return "", false
	}
	var rest []string
	var existing []string
	for _, token := range splitInlineStyleTokens(background) {
		if boxes[strings.ToLower(token)] {
			existing = append(existing, strings.ToLower(token))
			continue
		}
		rest = append(rest, token)
	}
	origin := "padding-box"
	if len(existing) > 0 {
		origin = existing[0]
	}
	newOrigin := origin
	if newOrigin == "text" || newOrigin == "border-area" {
		newOrigin = "padding-box"
	}
	var prefix []string
	if newOrigin != "padding-box" || clip != "border-box" {
		if newOrigin == clip && newOrigin != "text" && newOrigin != "border-area" {
			prefix = append(prefix, newOrigin)
		} else {
			prefix = append(prefix, newOrigin, clip)
		}
	}
	out := append(prefix, rest...)
	return strings.Join(out, " "), true
}
