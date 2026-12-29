package style

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func parseBackgroundRepeat(v string) (BgRepeat, BgRepeat) {
	fields := strings.Fields(v)
	if len(fields) == 0 {
		return BgRepeatRepeat, BgRepeatRepeat
	}
	one := func(tok string) BgRepeat {
		switch strings.ToLower(tok) {
		case "repeat-x":
			return BgRepeatRepeatX
		case "repeat-y":
			return BgRepeatRepeatY
		case "no-repeat":
			return BgRepeatNoRepeat
		case "round":
			return BgRepeatRound
		case "space":
			return BgRepeatSpace
		default:
			return BgRepeatRepeat
		}
	}
	x := one(fields[0])
	if len(fields) < 2 {
		return x, x
	}
	y := one(fields[1])
	if y == BgRepeatRepeatX {
		y = BgRepeatRepeat
	}
	if y == BgRepeatRepeatY {
		y = BgRepeatNoRepeat
	}
	return x, y
}

func ParseBackgroundBox(v string, allowText bool) BgBox { return parseBackgroundBox(v, allowText) }

func parseBackgroundBlendModes(v string) ([]string, bool) {
	parts := strings.Split(v, ",")
	modes := make([]string, 0, len(parts))
	for _, p := range parts {
		m := strings.ToLower(strings.TrimSpace(p))
		switch m {
		case "normal", "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn", "hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity":
			modes = append(modes, m)
		default:
			return nil, false
		}
	}
	if len(modes) == 0 {
		return nil, false
	}
	return modes, true
}

func parseBackgroundBox(v string, allowText bool) BgBox {
	fields := strings.Fields(strings.ToLower(v))
	hasText, hasBorderArea := false, false
	for _, f := range fields {
		if f == "text" {
			hasText = true
		}
		if f == "border-area" {
			hasBorderArea = true
		}
	}
	if hasText && hasBorderArea && allowText {
		return BgBoxBorderArea
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "padding-box":
		return BgBoxPadding
	case "content-box":
		return BgBoxContent
	case "border-area":
		return BgBoxBorderArea
	case "text":
		if allowText {
			return BgBoxText
		}
	case "border-box":
		return BgBoxBorder
	}
	if allowText {
		return BgBoxBorder
	}
	return BgBoxPadding
}

func isRepeatTok(t string) bool {
	switch strings.ToLower(t) {
	case "repeat", "repeat-x", "repeat-y", "no-repeat", "round", "space":
		return true
	}
	return false
}

func parseBackgroundShorthandExtras(cs *ComputedStyle, v string) {
	toks := firstBackgroundLayer(tokenizeBackground(v))
	var pos []string
	var boxes []string
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t == "/" {
			var size []string
			for j := i + 1; j < len(toks) && toks[j] != "/"; j++ {
				if !isSizeTok(cs, toks[j]) {
					break
				}
				size = append(size, toks[j])
				i = j
			}
			if len(size) > 0 {
				joined := strings.Join(size, " ")
				parseBackgroundSize(cs, joined)
				cs.ensureRare().BackgroundSizeRaw = joined
			}
			continue
		}
		if isRepeatTok(t) {
			if i+1 < len(toks) && isRepeatTok(toks[i+1]) {
				cs.BackgroundRepeat, cs.BackgroundRepeatY = parseBackgroundRepeat(t + " " + toks[i+1])
				i++
			} else {
				cs.BackgroundRepeat, cs.BackgroundRepeatY = parseBackgroundRepeat(t)
			}
			continue
		}
		switch strings.ToLower(t) {
		case "scroll", "fixed", "local":
			cs.BackgroundAttachment = strings.ToLower(t)
		case "border-box", "padding-box", "content-box", "text", "border-area":
			boxes = append(boxes, strings.ToLower(t))
		default:
			if isPositionTok(cs, t) {
				pos = append(pos, t)
			}
		}
	}
	if len(pos) > 0 {
		joined := strings.Join(pos, " ")
		parseBackgroundPosition(cs, joined)
		cs.ensureRare().BackgroundPositionRaw = joined
	}
	switch len(boxes) {
	case 1:
		b := boxes[0]
		if b == "text" || b == "border-area" {
			cs.BackgroundOrigin = BgBoxBorder
			cs.BackgroundClip = parseBackgroundBox(b, true)
			cs.ensureRare().BackgroundOriginRaw = "border-box"
			cs.ensureRare().BackgroundClipRaw = b
		} else {
			box := parseBackgroundBox(b, false)
			cs.BackgroundOrigin = box
			cs.BackgroundClip = box
			cs.ensureRare().BackgroundOriginRaw = b
			cs.ensureRare().BackgroundClipRaw = b
		}
	case 2:
		b0, b1 := boxes[0], boxes[1]
		clipOnly0 := b0 == "text" || b0 == "border-area"
		clipOnly1 := b1 == "text" || b1 == "border-area"
		switch {
		case clipOnly0 && clipOnly1:
			sorted := []string{b0, b1}
			if sorted[0] > sorted[1] {
				sorted[0], sorted[1] = sorted[1], sorted[0]
			}
			cs.BackgroundOrigin = BgBoxBorder
			cs.BackgroundClip = parseBackgroundBox(sorted[0], true)
			cs.ensureRare().BackgroundOriginRaw = "border-box"
			cs.ensureRare().BackgroundClipRaw = strings.Join(sorted, " ")
		case clipOnly0:
			cs.BackgroundOrigin = parseBackgroundBox(b1, false)
			cs.BackgroundClip = parseBackgroundBox(b0, true)
			cs.ensureRare().BackgroundOriginRaw = b1
			cs.ensureRare().BackgroundClipRaw = b0
		case clipOnly1:
			cs.BackgroundOrigin = parseBackgroundBox(b0, false)
			cs.BackgroundClip = parseBackgroundBox(b1, true)
			cs.ensureRare().BackgroundOriginRaw = b0
			cs.ensureRare().BackgroundClipRaw = b1
		default:
			cs.BackgroundOrigin = parseBackgroundBox(b0, false)
			cs.BackgroundClip = parseBackgroundBox(b1, true)
			cs.ensureRare().BackgroundOriginRaw = b0
			cs.ensureRare().BackgroundClipRaw = b1
		}
	}
}

func tokenizeBackground(v string) []string {
	var (
		toks  []string
		cur   strings.Builder
		depth int
	)
	flush := func() {
		if cur.Len() > 0 {
			toks = append(toks, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c == '(':
			depth++
			cur.WriteByte(c)
		case c == ')':
			if depth > 0 {
				depth--
			}
			cur.WriteByte(c)
		case depth == 0 && (c == ' ' || c == '\t' || c == '\n' || c == '\r'):
			flush()
		case depth == 0 && c == '/':
			flush()
			toks = append(toks, "/")
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return toks
}

func firstBackgroundLayer(toks []string) []string {
	for i, t := range toks {
		depth := 0
		for j := 0; j < len(t); j++ {
			switch t[j] {
			case '(':
				depth++
			case ')':
				if depth > 0 {
					depth--
				}
			case ',':
				if depth == 0 {
					head := strings.TrimSpace(t[:j])
					out := make([]string, 0, i+1)
					out = append(out, toks[:i]...)
					if head != "" {
						out = append(out, head)
					}
					return out
				}
			}
		}
	}
	return toks
}

func isPositionTok(cs *ComputedStyle, t string) bool {
	switch strings.ToLower(t) {
	case "top", "bottom", "left", "right", "center":
		return true
	}
	_, _, ok := parseBgLen(cs, t)
	return ok
}

func isSizeTok(cs *ComputedStyle, t string) bool {
	switch strings.ToLower(t) {
	case "auto", "contain", "cover":
		return true
	}
	_, _, ok := parseBgLen(cs, t)
	return ok
}

func parseBackgroundSize(cs *ComputedStyle, v string) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return
	}
	switch strings.ToLower(parts[0]) {
	case "auto":
		if len(parts) > 1 && strings.ToLower(parts[1]) != "auto" {
			if h, hPct, okH := parseBgLen(cs, parts[1]); okH {
				cs.BackgroundSize = BgSizeLength
				cs.BgSizeW, cs.BgSizeWPct = -1, false
				cs.BgSizeH, cs.BgSizeHPct = h, hPct
				return
			}
		}
		cs.BackgroundSize = BgSizeAuto
		return
	case "contain":
		cs.BackgroundSize = BgSizeContain
		return
	case "cover":
		cs.BackgroundSize = BgSizeCover
		return
	}
	w, wPct, okW := parseBgLen(cs, parts[0])
	if !okW {
		cs.BackgroundSize = BgSizeAuto
		return
	}
	cs.BackgroundSize = BgSizeLength
	cs.BgSizeW, cs.BgSizeWPct = w, wPct
	cs.BgSizeH = -1
	if len(parts) > 1 && strings.ToLower(parts[1]) != "auto" {
		if h, hPct, okH := parseBgLen(cs, parts[1]); okH {
			cs.BgSizeH, cs.BgSizeHPct = h, hPct
		}
	}
}

func parseBackgroundPosition(cs *ComputedStyle, v string) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return
	}
	setX := func(tok string) {
		setPosX(cs, tok)
	}
	setY := func(tok string) {
		setPosY(cs, tok)
	}
	if len(parts) == 1 {
		lower := strings.ToLower(parts[0])
		switch lower {
		case "top", "bottom":
			setY(parts[0])
		default:
			setX(parts[0])
			cs.BackgroundPosYMode = BgPosCenter
		}
		return
	}
	if len(parts) >= 3 {
		if parsePositionRun(cs, parts) {
			return
		}
	}
	if isVerticalKeyword(parts[0]) {
		setY(parts[0])
		setX(parts[1])
	} else {
		setX(parts[0])
		setY(parts[1])
	}
}

func setPosX(cs *ComputedStyle, tok string) {
	switch strings.ToLower(tok) {
	case "left":
		cs.BackgroundPosXMode = BgPosStart
	case "center":
		cs.BackgroundPosXMode = BgPosCenter
	case "right":
		cs.BackgroundPosXMode = BgPosEnd
	default:
		if v, pct, ok := parseBgLen(cs, tok); ok {
			cs.BackgroundPosXMode = BgPosLength
			cs.BackgroundPosX, cs.BgPosXPct = v, pct
		}
	}
}

func setPosY(cs *ComputedStyle, tok string) {
	switch strings.ToLower(tok) {
	case "top":
		cs.BackgroundPosYMode = BgPosStart
	case "center":
		cs.BackgroundPosYMode = BgPosCenter
	case "bottom":
		cs.BackgroundPosYMode = BgPosEnd
	default:
		if v, pct, ok := parseBgLen(cs, tok); ok {
			cs.BackgroundPosYMode = BgPosLength
			cs.BackgroundPosY, cs.BgPosYPct = v, pct
		}
	}
}

func parsePositionRun(cs *ComputedStyle, parts []string) bool {
	type run struct {
		key, off string
		isX      bool
	}
	isOff := func(s string) bool {
		_, _, ok := parseBgLen(cs, s)
		return ok
	}
	var runs []run
	i := 0
	for i < len(parts) && len(runs) < 2 {
		k := parts[i]
		lk := strings.ToLower(k)
		var isX bool
		switch lk {
		case "left", "right":
			isX = true
		case "top", "bottom":
			isX = false
		case "center":
			isX = len(runs) == 0
		default:
			return false
		}
		r := run{key: k, isX: isX}
		if i+1 < len(parts) && isOff(parts[i+1]) {
			if lk == "center" {
				return false
			}
			r.off = parts[i+1]
			i++
		}
		runs = append(runs, r)
		i++
	}
	if i != len(parts) || len(runs) != 2 || runs[0].isX == runs[1].isX {
		return false
	}
	apply := func(r run) {
		lk := strings.ToLower(r.key)
		var start string
		if r.isX {
			start = "left"
		} else {
			start = "top"
		}
		if r.off == "" {
			if r.isX {
				setPosX(cs, r.key)
			} else {
				setPosY(cs, r.key)
			}
			return
		}
		v, isPct, ok := parseBgLen(cs, r.off)
		if !ok {
			if r.isX {
				setPosX(cs, r.key)
			} else {
				setPosY(cs, r.key)
			}
			return
		}
		if r.isX {
			cs.BackgroundPosX, cs.BgPosXPct = v, isPct
			if lk == start {
				cs.BackgroundPosXMode = BgPosStartOffset
			} else {
				cs.BackgroundPosXMode = BgPosEndOffset
			}
		} else {
			cs.BackgroundPosY, cs.BgPosYPct = v, isPct
			if lk == start {
				cs.BackgroundPosYMode = BgPosStartOffset
			} else {
				cs.BackgroundPosYMode = BgPosEndOffset
			}
		}
	}
	apply(runs[0])
	apply(runs[1])
	return true
}

func isVerticalKeyword(tok string) bool {
	switch strings.ToLower(tok) {
	case "top", "bottom":
		return true
	}
	return false
}

func parseBgLen(cs *ComputedStyle, tok string) (float32, bool, bool) {
	tok = strings.ToLower(strings.TrimSpace(tok))
	if tok == "0" {
		return 0, false, true
	}
	if strings.HasSuffix(tok, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(tok[:len(tok)-1]), 32)
		if err != nil {
			return 0, false, false
		}
		return float32(f) / 100, true, true
	}
	if strings.HasSuffix(tok, "px") {
		f, err := strconv.ParseFloat(strings.TrimSpace(tok[:len(tok)-2]), 32)
		if err != nil {
			return 0, false, false
		}
		return float32(f), false, true
	}
	if v := css.ParseValue(tok); v.Type == css.ValueFunc && v.Str != "" && !strings.Contains(v.Str, "%") {
		return resolveLengthEm(v, 0, cs.FontSize), false, true
	}
	if v := css.ParseValue(tok); v.Type == css.ValueLength {
		return resolveLengthEm(v, 0, cs.FontSize), false, true
	}
	return 0, false, false
}
