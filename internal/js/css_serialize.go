package js

import (
	"math"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func cssRuleDeclarationText(declarations []css.Declaration) string {
	parts := make([]string, 0, len(declarations))
	for _, important := range []bool{false, true} {
		for _, declaration := range declarations {
			if declaration.Important != important {
				continue
			}
			value := serializeDeclarationValue(declaration.Property, declaration.Value)
			if declaration.Important {
				value += " !important"
			}
			parts = append(parts, declaration.Property+": "+value+";")
		}
	}
	return strings.Join(parts, " ")
}

func normalizeDeclarationValue(value string) string {
	out := make([]byte, 0, len(value)+8)
	var quote byte
	escaped := false
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			continue
		}
		out = append(out, ch)
		if ch == ',' && i+1 < len(value) {
			next := value[i+1]
			if next != ' ' && next != '\t' && next != '\n' && next != '\r' && next != '\f' {
				out = append(out, ' ')
			}
		}
	}
	return string(out)
}

func serializeDeclarationValue(property, value string) string {
	if strings.HasPrefix(property, "--") {
		return normalizeDeclarationValue(value)
	}
	return normalizeDeclarationValue(normalizeNumbers(normalizeHexColors(normalizeHslHwbColors(normalizeUrls(value)))))
}

func normalizeUrls(value string) string {
	out := make([]byte, 0, len(value)+8)
	var quote byte
	escaped := false
	for i := 0; i < len(value); {
		ch := value[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			i++
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			i++
			continue
		}
		if (ch == 'u' || ch == 'U') && strings.EqualFold(value[i:min(i+4, len(value))], "url(") && (i == 0 || !isIdentByte(value[i-1])) {
			if text, consumed, ok := canonicalURLToken(value[i:]); ok {
				out = append(out, text...)
				i += consumed
				continue
			}
			rp := strings.IndexByte(value[i:], ')')
			if rp < 0 {
				out = append(out, value[i:]...)
				break
			}
			end := i + rp + 1
			out = append(out, value[i:end]...)
			i = end
			continue
		}
		out = append(out, ch)
		i++
	}
	return string(out)
}

func canonicalURLToken(s string) (string, int, bool) {
	pos := 4
	for pos < len(s) && isURLSpace(s[pos]) {
		pos++
	}
	if pos >= len(s) {
		return "", 0, false
	}
	var decoded []byte
	switch s[pos] {
	case '"', '\'':
		q := s[pos]
		pos++
		closed := false
		for pos < len(s) {
			c := s[pos]
			if c == '\\' {
				b, n, ok := decodeCSSEscape(s[pos:])
				if !ok {
					pos++
					continue
				}
				decoded = append(decoded, b...)
				pos += n
				continue
			}
			if c == q {
				pos++
				closed = true
				break
			}
			decoded = append(decoded, c)
			pos++
		}
		if !closed {
			return "", 0, false
		}
		for pos < len(s) && isURLSpace(s[pos]) {
			pos++
		}
		if pos >= len(s) || s[pos] != ')' {
			return "", 0, false
		}
		pos++
	default:
		for pos < len(s) {
			c := s[pos]
			if c == '\\' {
				b, n, ok := decodeCSSEscape(s[pos:])
				if !ok {
					pos++
					continue
				}
				decoded = append(decoded, b...)
				pos += n
				continue
			}
			if c == ')' || isURLSpace(c) {
				break
			}
			if c == '"' || c == '\'' || c == '(' {
				return "", 0, false
			}
			decoded = append(decoded, c)
			pos++
		}
		for pos < len(s) && isURLSpace(s[pos]) {
			pos++
		}
		if pos >= len(s) || s[pos] != ')' {
			return "", 0, false
		}
		pos++
	}
	encoded := make([]byte, 0, len(decoded)+2)
	for _, c := range decoded {
		if c == '"' || c == '\\' {
			encoded = append(encoded, '\\')
		}
		encoded = append(encoded, c)
	}
	return "url(\"" + string(encoded) + "\")", pos, true
}

func isURLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func decodeCSSEscape(s string) ([]byte, int, bool) {
	if len(s) < 2 || s[0] != '\\' {
		return nil, 0, false
	}
	c := s[1]
	if c >= 0x80 {
		return []byte{c}, 2, true
	}
	hexDigits := 0
	for hexDigits < len(s)-1 && isHexByte(s[1+hexDigits]) {
		hexDigits++
	}
	if hexDigits > 0 {
		if hexDigits > 6 {
			hexDigits = 6
		}
		cp, err := strconv.ParseUint(s[1:1+hexDigits], 16, 32)
		j := 1 + hexDigits
		if j < len(s) && s[j] == ' ' {
			j++
		}
		if err != nil {
			return []byte{c}, 2, true
		}
		return []byte(string(rune(cp))), j, true
	}
	if c == '\n' || c == '\r' || c == '\f' {
		return nil, 0, false
	}
	return []byte{c}, 2, true
}

func normalizeHexColors(value string) string {
	out := make([]byte, 0, len(value)+8)
	var quote byte
	escaped := false
	for i := 0; i < len(value); {
		ch := value[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			i++
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			i++
			continue
		}
		if (ch == 'u' || ch == 'U') && strings.EqualFold(value[i:min(i+4, len(value))], "url(") {
			rp := strings.IndexByte(value[i:], ')')
			if rp < 0 {
				out = append(out, value[i:]...)
				break
			}
			end := i + rp + 1
			out = append(out, value[i:end]...)
			i = end
			continue
		}
		if ch == '#' && (i == 0 || !isIdentByte(value[i-1])) {
			if consumed, css, ok := parseHexColorToken(value[i:]); ok {
				out = append(out, css...)
				i += consumed
				continue
			}
		}
		out = append(out, ch)
		i++
	}
	return string(out)
}

func parseHexColorToken(s string) (int, string, bool) {
	body := s[1:]
	n := 0
	for n < len(body) && isHexByte(body[n]) {
		n++
	}
	if n != 3 && n != 4 && n != 6 && n != 8 {
		return 0, "", false
	}
	if n < len(body) && isIdentByte(body[n]) {
		return 0, "", false
	}
	var r, g, b, a uint8
	switch n {
	case 3:
		r, g, b = hexVal(body[0])*17, hexVal(body[1])*17, hexVal(body[2])*17
		a = 255
	case 4:
		r, g, b, a = hexVal(body[0])*17, hexVal(body[1])*17, hexVal(body[2])*17, hexVal(body[3])*17
	case 6:
		r, g, b = hexPair(body[0], body[1]), hexPair(body[2], body[3]), hexPair(body[4], body[5])
		a = 255
	case 8:
		r, g, b, a = hexPair(body[0], body[1]), hexPair(body[2], body[3]), hexPair(body[4], body[5]), hexPair(body[6], body[7])
	}
	channels := strconv.Itoa(int(r)) + ", " + strconv.Itoa(int(g)) + ", " + strconv.Itoa(int(b))
	if a == 255 {
		return 1 + n, "rgb(" + channels + ")", true
	}
	return 1 + n, "rgba(" + channels + ", " + formatHexAlpha(a) + ")", true
}

func formatHexAlpha(b uint8) string {
	v := float64(b) / 255
	for d := 1; d <= 4; d++ {
		s := strconv.FormatFloat(v, 'f', d, 64)
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		if int(math.Floor(x*255+0.5)) == int(b) {
			for len(s) > 1 && s[len(s)-1] == '0' {
				s = s[:len(s)-1]
			}
			return strings.TrimSuffix(s, ".")
		}
	}
	return strconv.FormatFloat(v, 'f', 3, 64)
}

func hexVal(c byte) uint8 {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return 0
}

func hexPair(hi, lo byte) uint8 {
	return hexVal(hi)<<4 | hexVal(lo)
}

func normalizeHslHwbColors(value string) string {
	out := make([]byte, 0, len(value)+8)
	var quote byte
	escaped := false
	for i := 0; i < len(value); {
		ch := value[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			i++
			continue
		}
		if quote != 0 {
			out = append(out, ch)
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			i++
			continue
		}
		if (ch == 'u' || ch == 'U') && strings.EqualFold(value[i:min(i+4, len(value))], "url(") {
			rp := strings.IndexByte(value[i:], ')')
			if rp < 0 {
				out = append(out, value[i:]...)
				break
			}
			end := i + rp + 1
			out = append(out, value[i:end]...)
			i = end
			continue
		}
		if (ch == 'h' || ch == 'H') && (i == 0 || !isIdentByte(value[i-1])) {
			if consumed, css, ok := serializeHslHwbToken(value[i:]); ok {
				out = append(out, css...)
				i += consumed
				continue
			}
		}
		out = append(out, ch)
		i++
	}
	return string(out)
}

func serializeHslHwbToken(s string) (int, string, bool) {
	rp := strings.IndexByte(s, ')')
	if rp < 0 {
		return 0, "", false
	}
	nameEnd := strings.IndexByte(s, '(')
	if nameEnd < 0 || nameEnd > rp {
		return 0, "", false
	}
	name := strings.ToLower(s[:nameEnd])
	if name != "hsl" && name != "hsla" && name != "hwb" {
		return 0, "", false
	}
	inner := s[nameEnd+1 : rp]
	css, ok := colorFunctionToRGB(name, inner)
	if !ok {
		return 0, "", false
	}
	return rp + 1, css, true
}

func colorFunctionToRGB(name, inner string) (string, bool) {
	list := inner
	alphaToken := ""
	hasAlpha := false
	if i := strings.IndexByte(inner, '/'); i >= 0 {
		list = inner[:i]
		alphaToken = inner[i+1:]
		hasAlpha = true
	}
	var toks []string
	if strings.ContainsRune(list, ',') {
		parts := strings.Split(list, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if !hasAlpha && len(parts) == 4 {
			alphaToken = parts[3]
			hasAlpha = true
			parts = parts[:3]
		}
		toks = parts
	} else {
		toks = strings.Fields(list)
	}
	if len(toks) != 3 {
		return "", false
	}
	h, ok := parseColorHue(toks[0])
	if !ok {
		return "", false
	}
	c1, ok := parseColorPercent(toks[1])
	if !ok {
		return "", false
	}
	c2, ok := parseColorPercent(toks[2])
	if !ok {
		return "", false
	}
	alpha := 1.0
	if hasAlpha {
		a, ok := parseColorAlpha(alphaToken)
		if !ok {
			return "", false
		}
		alpha = a
	}
	var r, g, b float64
	if name == "hwb" {
		r, g, b = hwbToChannels(h, c1, c2)
	} else {
		r, g, b = hslToChannels(h, c1, c2)
	}
	return emitRGB(r, g, b, alpha), true
}

func parseColorHue(tok string) (float64, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" || strings.EqualFold(tok, "none") {
		return 0, true
	}
	num := tok
	mult := 1.0
	switch {
	case strings.HasSuffix(strings.ToLower(tok), "deg"):
		num = tok[:len(tok)-3]
	case strings.HasSuffix(strings.ToLower(tok), "turn"):
		num = tok[:len(tok)-4]
		mult = 360
	case strings.HasSuffix(strings.ToLower(tok), "grad"):
		num = tok[:len(tok)-4]
		mult = 0.9
	case strings.HasSuffix(strings.ToLower(tok), "rad"):
		num = tok[:len(tok)-3]
		mult = 180 / math.Pi
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(num), 64)
	if err != nil {
		return 0, false
	}
	h := math.Mod(f*mult, 360)
	if h < 0 {
		h += 360
	}
	return h, true
}

func parseColorPercent(tok string) (float64, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" || strings.EqualFold(tok, "none") {
		return 0, true
	}
	if strings.HasSuffix(tok, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(tok[:len(tok)-1]), 64)
		if err != nil {
			return 0, false
		}
		return clampUnit(f / 100), true
	}
	f, err := strconv.ParseFloat(tok, 64)
	if err != nil {
		return 0, false
	}
	return clampUnit(f), true
}

func parseColorAlpha(tok string) (float64, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" || strings.EqualFold(tok, "none") {
		return 0, true
	}
	if strings.HasSuffix(tok, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(tok[:len(tok)-1]), 64)
		if err != nil {
			return 0, false
		}
		return clampUnit(f / 100), true
	}
	f, err := strconv.ParseFloat(tok, 64)
	if err != nil {
		return 0, false
	}
	return clampUnit(f), true
}

func clampUnit(x float64) float64 {
	if math.IsNaN(x) || x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

func hslToChannels(h, s, l float64) (float64, float64, float64) {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r1, g1, b1 float64
	switch int(h / 60) {
	case 0:
		r1, g1, b1 = c, x, 0
	case 1:
		r1, g1, b1 = x, c, 0
	case 2:
		r1, g1, b1 = 0, c, x
	case 3:
		r1, g1, b1 = 0, x, c
	case 4:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	return r1 + m, g1 + m, b1 + m
}

func hwbToChannels(h, w, b float64) (float64, float64, float64) {
	if w+b >= 1 {
		grey := w / (w + b)
		return grey, grey, grey
	}
	r1, g1, b1 := hslToChannels(h, 1, 0.5)
	k := 1 - w - b
	return r1*k + w, g1*k + w, b1*k + w
}

func roundColorChannel(x float64) uint8 {
	v := int(math.RoundToEven(float64(float32(x * 255))))
	if v < 0 {
		v = 0
	}
	if v > 255 {
		v = 255
	}
	return uint8(v)
}

func emitRGB(r, g, b, alpha float64) string {
	channels := strconv.Itoa(int(roundColorChannel(r))) + ", " + strconv.Itoa(int(roundColorChannel(g))) + ", " + strconv.Itoa(int(roundColorChannel(b)))
	a := roundColorChannel(alpha)
	if a == 255 {
		return "rgb(" + channels + ")"
	}
	return "rgba(" + channels + ", " + formatHexAlpha(a) + ")"
}

func normalizeNumbers(value string) string {
	out := make([]byte, 0, len(value))
	var quote byte
	escaped := false
	for i := 0; i < len(value); {
		ch := value[i]
		if escaped {
			out = append(out, ch)
			escaped = false
			i++
			continue
		}
		if quote != 0 {
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			out = append(out, ch)
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			out = append(out, ch)
			i++
			continue
		}
		if numberStart(value, i) && (i == 0 || !isIdentByte(value[i-1])) {
			end, normalized, ok := scanNumberLiteral(value, i)
			if ok {
				out = append(out, normalized...)
				i = end
				continue
			}
		}
		out = append(out, ch)
		i++
	}
	return string(out)
}

func numberStart(value string, i int) bool {
	c := value[i]
	if isDigitByte(c) {
		return true
	}
	if c == '.' {
		return i+1 < len(value) && isDigitByte(value[i+1])
	}
	if c == '+' || c == '-' {
		if i+1 < len(value) && isDigitByte(value[i+1]) {
			return true
		}
		return i+2 < len(value) && value[i+1] == '.' && isDigitByte(value[i+2])
	}
	return false
}

func scanNumberLiteral(value string, start int) (int, []byte, bool) {
	i := start
	if value[i] == '+' || value[i] == '-' {
		i++
	}
	for i < len(value) && isDigitByte(value[i]) {
		i++
	}
	if i < len(value) && value[i] == '.' {
		j := i + 1
		for j < len(value) && isDigitByte(value[j]) {
			j++
		}
		if j > i+1 {
			i = j
		}
	}
	if i >= len(value) {
		return i, []byte(normalizeMantissa(value[start:i])), true
	}
	if value[i] == 'e' || value[i] == 'E' {
		return start, nil, false
	}
	return i, []byte(normalizeMantissa(value[start:i])), true
}

func normalizeMantissa(mantissa string) string {
	negative := false
	digits := mantissa
	if digits[0] == '+' {
		digits = digits[1:]
	} else if digits[0] == '-' {
		negative = true
		digits = digits[1:]
	}
	intPart := digits
	fracPart := ""
	if dot := strings.IndexByte(digits, '.'); dot >= 0 {
		intPart = digits[:dot]
		fracPart = digits[dot+1:]
	}
	if intPart == "" {
		intPart = "0"
	}
	for len(intPart) > 1 && intPart[0] == '0' {
		intPart = intPart[1:]
	}
	for len(fracPart) > 0 && fracPart[len(fracPart)-1] == '0' {
		fracPart = fracPart[:len(fracPart)-1]
	}
	if intPart == "0" && fracPart == "" {
		return "0"
	}
	result := intPart
	if fracPart != "" {
		result += "." + fracPart
	}
	if negative {
		result = "-" + result
	}
	return result
}

func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }

func isIdentByte(c byte) bool {
	return isDigitByte(c) || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '-' || c >= 0x80
}

func normalizeFontFaceRuleText(raw string) string {
	out := raw
	for _, fn := range []string{"local(", "url("} {
		pos := 0
		for {
			rel := strings.Index(out[pos:], fn)
			if rel < 0 {
				break
			}
			start := pos + rel
			depth := 0
			end := start + len(fn) - 1
			for end < len(out) {
				if out[end] == '(' {
					depth++
				} else if out[end] == ')' {
					depth--
					if depth == 0 {
						break
					}
				}
				end++
			}
			if end >= len(out) || depth != 0 {
				break
			}
			inner := strings.TrimSpace(out[start+len(fn) : end])
			if inner == "" {
				pos = end + 1
				continue
			}
			if inner[0] != '"' && inner[0] != '\'' {
				inner = "\"" + canonicalizeCSSEscapes(inner) + "\""
			} else if len(inner) >= 2 && inner[len(inner)-1] == inner[0] {
				inner = "\"" + canonicalizeCSSEscapes(inner[1:len(inner)-1]) + "\""
			} else {
				inner = canonicalizeCSSEscapes(inner)
			}
			out = out[:start+len(fn)] + inner + out[end:]
			pos = start + len(fn) + len(inner) + 1
		}
	}
	return out
}

func canonicalizeCSSEscapes(value string) string {
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' || i+1 >= len(value) {
			b.WriteByte(value[i])
			continue
		}
		if value[i+1] == '"' || value[i+1] == '\'' || value[i+1] == '\\' {
			b.WriteByte(value[i])
			b.WriteByte(value[i+1])
			i++
			continue
		}
		r, next, ok := consumeCSSHexEscape(value, i)
		if !ok {
			b.WriteByte(value[i])
			continue
		}
		if r > 0x7f {
			b.WriteRune(r)
			i = next - 1
			continue
		}
		j := i + 1
		for j < len(value) && j < i+7 && isHexDigit(value[j]) {
			j++
		}
		b.WriteByte('\\')
		b.WriteString(strings.ToLower(value[i+1 : j]))
		for j < len(value) && (value[j] == ' ' || value[j] == '\t') {
			b.WriteByte(value[j])
			j++
		}
		i = j - 1
	}
	return b.String()
}

func consumeCSSHexEscape(value string, backslash int) (rune, int, bool) {
	if backslash >= len(value) || value[backslash] != '\\' || backslash+1 >= len(value) {
		return 0, backslash, false
	}
	j := backslash + 1
	var cp rune
	count := 0
	for j < len(value) && count < 6 && isHexDigit(value[j]) {
		c := value[j]
		var d rune
		switch {
		case c >= '0' && c <= '9':
			d = rune(c - '0')
		case c >= 'a' && c <= 'f':
			d = rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = rune(c-'A') + 10
		}
		cp = (cp << 4) | d
		j++
		count++
	}
	if count == 0 {
		return 0, backslash, false
	}
	if j < len(value) && (value[j] == ' ' || value[j] == '\t' || value[j] == '\n' || value[j] == '\r' || value[j] == '\f') {
		if value[j] == '\r' && j+1 < len(value) && value[j+1] == '\n' {
			j += 2
		} else {
			j++
		}
	}
	if cp == 0 || cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff) {
		cp = 0xfffd
	}
	return cp, j, true
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func cssRuleStyleText(rule css.Rule) string {
	if isNamespaceCSSRule(rule) {
		prefix, uri := parseCSSNamespaceAtRule(rule.AtRule)
		if prefix != "" {
			return `@namespace ` + prefix + ` url("` + uri + `");`
		}
		return `@namespace url("` + uri + `");`
	}
	if rule.Media != nil {
		head := "@media"
		if rule.Media.Condition != "" {
			head += " " + rule.Media.Condition
		}
		if len(rule.Media.Rules) == 0 {
			return head + " { }"
		}
		parts := make([]string, len(rule.Media.Rules))
		for i, inner := range rule.Media.Rules {
			parts[i] = cssRuleStyleText(inner)
		}
		return head + " { " + strings.Join(parts, " ") + " }"
	}
	if rule.FontPalette != nil {
		return cssFontPaletteRuleText(*rule.FontPalette)
	}
	if rule.Raw != "" {
		return normalizeFontFaceRuleText(rule.Raw)
	}
	decls := cssRuleDeclarationText(rule.Declarations)
	if decls == "" {
		return cssRuleSelectorText(rule) + " { }"
	}
	return cssRuleSelectorText(rule) + " { " + decls + " }"
}

func cssFontFeatureValuesRuleText(rule css.FontFeatureValuesRule) string {
	family := cssFontFeatureFamilyText(rule)
	var blocks []string
	for _, block := range rule.Blocks {
		if len(block.Entries) == 0 {
			continue
		}
		var decls []string
		for _, entry := range block.Entries {
			nums := make([]string, len(entry.Values))
			for i, n := range entry.Values {
				nums[i] = strconv.Itoa(n)
			}
			decls = append(decls, serializeCSSIdent(entry.Name)+": "+strings.Join(nums, " ")+";")
		}
		blocks = append(blocks, "@"+block.Name+" { "+strings.Join(decls, " ")+" }")
	}
	head := "@font-feature-values"
	if family != "" {
		head += " " + family
	}
	if len(blocks) == 0 {
		return head + " { }"
	}
	return head + " { " + strings.Join(blocks, " ") + " }"
}

func cssFontFeatureFamilyText(rule css.FontFeatureValuesRule) string {
	if len(rule.Families) == 0 {
		return rule.Family
	}
	parts := make([]string, len(rule.Families))
	for i, family := range rule.Families {
		if family.Quoted {
			parts[i] = serializeCSSString(family.Text)
			continue
		}
		tokens := strings.Fields(family.Text)
		for j, token := range tokens {
			tokens[j] = serializeCSSIdent(token)
		}
		parts[i] = strings.Join(tokens, " ")
	}
	return strings.Join(parts, ", ")
}

func serializeCSSString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString("\\a ")
		case '\r':
			b.WriteString("\\d ")
		case '\f':
			b.WriteString("\\c ")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func serializeCSSIdent(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if r == 0 {
			b.WriteRune(0xFFFD)
			continue
		}
		if r >= 0x01 && r <= 0x1F || r == 0x7F {
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
			continue
		}
		if i == 0 && r >= '0' && r <= '9' {
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
			continue
		}
		if i == 1 && r >= '0' && r <= '9' && runes[0] == '-' {
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
			continue
		}
		if i == 0 && r == '-' && len(runes) == 1 {
			b.WriteString("\\-")
			continue
		}
		if r >= 0x80 || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('\\')
		b.WriteRune(r)
	}
	return b.String()
}

func cssFontPaletteRuleText(rule css.FontPaletteValuesRule) string {
	body := ""
	if rule.FontFamily != "" {
		body += "font-family: " + rule.FontFamily + "; "
	}
	if rule.BasePalette != "" {
		body += "base-palette: " + rule.BasePalette + "; "
	}
	if rule.OverrideColors != "" {
		body += "override-colors: " + rule.OverrideColors + "; "
	}
	if body == "" {
		return "@font-palette-values " + rule.Name + " { }"
	}
	return "@font-palette-values " + rule.Name + " { " + body + "}"
}

func normalizeSelectorFunctionWhitespace(selector string) string {
	buf := make([]byte, 0, len(selector))
	type paren struct {
		start int
		quote byte
	}
	stack := make([]paren, 0, 4)
	escaped := false
	for i := 0; i < len(selector); i++ {
		ch := selector[i]
		if escaped {
			buf = append(buf, ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			buf = append(buf, ch)
			escaped = true
			continue
		}
		if len(stack) > 0 && stack[len(stack)-1].quote != 0 {
			buf = append(buf, ch)
			if ch == stack[len(stack)-1].quote {
				stack[len(stack)-1].quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			buf = append(buf, ch)
			if len(stack) > 0 {
				stack[len(stack)-1].quote = ch
			}
			continue
		}
		if ch == '(' {
			buf = append(buf, ch)
			stack = append(stack, paren{start: len(buf)})
			continue
		}
		if len(stack) > 0 && len(buf) == stack[len(stack)-1].start && (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f') {
			continue
		}
		if ch == ')' && len(stack) > 0 {
			frame := stack[len(stack)-1]
			for len(buf) > frame.start && (buf[len(buf)-1] == ' ' || buf[len(buf)-1] == '\t' || buf[len(buf)-1] == '\n' || buf[len(buf)-1] == '\r' || buf[len(buf)-1] == '\f') {
				buf = buf[:len(buf)-1]
			}
			stack = stack[:len(stack)-1]
		}
		buf = append(buf, ch)
	}
	return string(buf)
}

func hasASCIITokenFold(s, target string) bool {
	n := len(s)
	i := 0
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '\f') {
			i++
		}
		start := i
		for i < n && s[i] != ' ' && s[i] != '\t' && s[i] != '\n' && s[i] != '\r' && s[i] != '\f' {
			i++
		}
		if i > start && len(target) == i-start && strings.EqualFold(s[start:i], target) {
			return true
		}
	}
	return false
}
