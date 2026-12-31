package css

import (
	"math"
	"strconv"
	"strings"
)

func IsWideKeyword(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "initial", "inherit", "unset", "revert", "revert-layer":
		return true
	}
	return false
}

func CanonicalNumber(n float64) string {
	if math.IsNaN(n) {
		return "0"
	}
	if n > math.MaxFloat32 {
		n = math.MaxFloat32
	} else if n < -math.MaxFloat32 {
		n = -math.MaxFloat32
	}
	f := float32(n)
	if f == 0 {
		return "0"
	}
	return strconv.FormatFloat(float64(f), 'g', 6, 32)
}

func formatScaledNumber(n float64, unit string) string {
	return CanonicalNumber(n) + unit
}

func splitNumberUnit(token string) (float64, string, bool) {
	s := strings.TrimSpace(token)
	if s == "" {
		return 0, "", false
	}
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		frac := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			frac++
			digits++
		}
		if frac == 0 {
			return 0, "", false
		}
	}
	if digits == 0 {
		return 0, "", false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		expStart := i
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		exp := 0
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
			exp++
		}
		if exp > 0 {
			i = j
		} else {
			i = expStart
		}
	}
	numText := s[:i]
	unit := s[i:]
	if unit != "" {
		for j := 0; j < len(unit); j++ {
			c := unit[j]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '%') {
				return 0, "", false
			}
		}
		if unit != "%" {
			if !(unit[0] >= 'a' && unit[0] <= 'z' || unit[0] >= 'A' && unit[0] <= 'Z') {
				return 0, "", false
			}
		}
	}
	n, err := strconv.ParseFloat(numText, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			if strings.HasPrefix(numText, "-") {
				n = -math.MaxFloat32
			} else {
				n = math.MaxFloat32
			}
		} else {
			return 0, "", false
		}
	}
	return n, strings.ToLower(unit), true
}

func canonicalDimensionOrNumber(token string) (string, float64, string, bool) {
	n, unit, ok := splitNumberUnit(token)
	if !ok {
		return "", 0, "", false
	}
	if unit == "" {
		return CanonicalNumber(n), n, "", true
	}
	return formatScaledNumber(n, unit), n, unit, true
}

func canonicalLengthToken(token string, allowPct, allowNegative bool) (string, bool) {
	s := strings.TrimSpace(token)
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "calc(") || strings.HasPrefix(lower, "min(") || strings.HasPrefix(lower, "max(") || strings.HasPrefix(lower, "clamp(") {
		if !balancedParens(s) {
			return "", false
		}
		if !allowNegative && negativeTopLevelTerm(s) {
			return "", false
		}
		return s, true
	}
	n, unit, ok := splitNumberUnit(s)
	if !ok {
		return "", false
	}
	switch unit {
	case "":
		if n != 0 {
			return "", false
		}
		return "0", true
	case "%":
		if !allowPct || !allowNegative && n < 0 {
			return "", false
		}
	case "px", "em", "rem", "ex", "ch", "vw", "vh", "vmin", "vmax", "vi", "vb", "cm", "mm", "q", "in", "pt", "pc", "svw", "svh", "lvw", "lvh", "dvw", "dvh", "cqw", "cqh", "cqi", "cqb", "svmin", "svmax", "lvmin", "lvmax", "dvmin", "dvmax", "cqmin", "cqmax":
		if !allowNegative && n < 0 {
			return "", false
		}
	default:
		return "", false
	}
	return formatScaledNumber(n, unit), true
}

func balancedParens(s string) bool {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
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
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0 && quote == 0
}

func negativeTopLevelTerm(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	for _, prefix := range []string{"calc(", "min(", "max(", "clamp("} {
		if strings.HasPrefix(lower, prefix) {
			return strings.Contains(lower, "-")
		}
	}
	return false
}

func splitSpaceTokens(value string) []string {
	var out []string
	depth := 0
	var quote byte
	start := -1
	for i := 0; i < len(value); i++ {
		c := value[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
			if start < 0 {
				start = i
			}
		case '(':
			depth++
			if start < 0 {
				start = i
			}
		case ')':
			depth--
			if depth < 0 {
				return nil
			}
		case ' ', '\t', '\n', '\r', '\f':
			if depth == 0 && start >= 0 {
				out = append(out, value[start:i])
				start = -1
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		out = append(out, value[start:])
	}
	return out
}

func splitTopLevelSlashTokens(value string) []string {
	var out []string
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(value); i++ {
		c := value[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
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
		case '/':
			if depth == 0 {
				out = append(out, value[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, value[start:])
	return out
}

func validateContent(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	if lower == "normal" || lower == "none" {
		return trimmed, true
	}
	parts := splitTopLevelSlashTokens(trimmed)
	if len(parts) > 2 {
		return "", false
	}
	mainTokens := splitSpaceTokens(strings.TrimSpace(parts[0]))
	if len(mainTokens) == 0 {
		return "", false
	}
	for _, token := range mainTokens {
		if !validContentToken(token, false) {
			return "", false
		}
	}
	if len(parts) == 2 {
		alt := splitSpaceTokens(strings.TrimSpace(parts[1]))
		if len(alt) == 0 {
			return "", false
		}
		for _, token := range alt {
			if !validContentToken(token, true) {
				return "", false
			}
		}
	}
	return strings.Join(splitSpaceTokens(trimmed), " "), true
}

func validContentToken(token string, alt bool) bool {
	if token == "" {
		return false
	}
	first := token[0]
	if first == '"' || first == '\'' {
		return validCSSString(token)
	}
	lower := strings.ToLower(token)
	if idx := strings.IndexByte(token, '('); idx > 0 {
		if !strings.HasSuffix(token, ")") || !balancedParens(token) {
			return false
		}
		name := strings.ToLower(token[:idx])
		inner := strings.TrimSpace(token[idx+1 : len(token)-1])
		switch name {
		case "url":
			if inner == "" {
				return false
			}
			return true
		case "attr":
			if inner == "" {
				return false
			}
			return validAttrFunction(inner)
		case "counter":
			if inner == "" {
				return false
			}
			args := SplitTopLevel(inner, ',')
			if len(args) > 2 {
				return false
			}
			for _, a := range args {
				a = strings.TrimSpace(a)
				if a == "" || !validIdentToken(a) {
					return false
				}
			}
			return true
		case "counters":
			if inner == "" {
				return false
			}
			args := SplitTopLevel(inner, ',')
			if len(args) < 2 || len(args) > 3 {
				return false
			}
			if !validIdentToken(strings.TrimSpace(args[0])) || !validCSSString(strings.TrimSpace(args[1])) {
				return false
			}
			if len(args) == 3 && !validIdentToken(strings.TrimSpace(args[2])) {
				return false
			}
			return true
		case "image", "image-set", "cross-fade", "linear-gradient", "radial-gradient", "repeating-linear-gradient", "repeating-radial-gradient", "conic-gradient", "repeating-conic-gradient":
			return !alt
		}
		return false
	}
	switch lower {
	case "open-quote", "close-quote", "no-open-quote", "no-close-quote":
		return !alt
	}
	return false
}

func validIdentToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c >= 0x80) {
			return false
		}
	}
	return !(s[0] >= '0' && s[0] <= '9')
}

func validAttrFunction(inner string) bool {
	fields := splitSpaceTokens(inner)
	if len(fields) == 0 {
		return false
	}
	name := fields[0]
	if idx := strings.IndexByte(name, ':'); idx >= 0 {
		name = name[:idx]
	}
	if !validIdentToken(name) && !strings.HasPrefix(name, "--") {
		return false
	}
	return len(fields) <= 4
}

func validCSSString(token string) bool {
	if len(token) < 2 {
		return false
	}
	quote := token[0]
	if quote != '"' && quote != '\'' {
		return false
	}
	if token[len(token)-1] != quote {
		return false
	}
	if len(token) == 2 {
		return true
	}
	for i := 1; i < len(token)-1; i++ {
		c := token[i]
		if c == '\\' {
			i++
			if i >= len(token)-1 {
				return false
			}
			continue
		}
		if c == '\n' || c == '\r' || c == quote {
			return false
		}
	}
	return true
}

func validateOffsetPath(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	if lower == "none" {
		return trimmed, true
	}
	if strings.HasPrefix(lower, "path(") && strings.HasSuffix(trimmed, ")") {
		canonical, ok := validatePathFunction(strings.TrimSpace(trimmed[5 : len(trimmed)-1]))
		if !ok {
			return "", false
		}
		return "path(" + canonical + ")", true
	}
	if strings.HasPrefix(lower, "ray(") && strings.HasSuffix(trimmed, ")") {
		return validateRay(trimmed[4 : len(trimmed)-1])
	}
	if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "shape(") || strings.HasPrefix(lower, "polygon(") ||
		strings.HasPrefix(lower, "circle(") || strings.HasPrefix(lower, "ellipse(") || strings.HasPrefix(lower, "inset(") || strings.HasPrefix(lower, "xywh(") || strings.HasPrefix(lower, "rect(") {
		return trimmed, true
	}
	return "", false
}

func validatePathFunction(args string) (string, bool) {
	trimmed := strings.TrimSpace(args)
	if len(trimmed) < 2 || !validCSSString(trimmed) {
		return "", false
	}
	quote := trimmed[0]
	data := trimmed[1 : len(trimmed)-1]
	if strings.TrimSpace(data) == "" {
		return "", false
	}
	if !validPathData(data) {
		return "", false
	}
	data = strings.ReplaceAll(data, string(quote), "\"")
	return "\"" + data + "\"", true
}

func validPathData(data string) bool {
	tokens := pathTokens(data)
	if len(tokens) == 0 {
		return false
	}
	i := 0
	var cmd byte
	counts := map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4, 'Q': 4, 'T': 2, 'A': 7, 'Z': 0}
	for i < len(tokens) {
		tok := tokens[i]
		if len(tok) == 1 {
			c := tok[0]
			if c >= 'a' && c <= 'z' {
				c = c - 'a' + 'A'
			}
			if _, ok := counts[c]; ok {
				cmd = c
				i++
				if c == 'Z' {
					continue
				}
				if i >= len(tokens) || !validPathNumber(tokens[i]) {
					return false
				}
				i++
				need := counts[c] - 1
				for n := 0; n < need; n++ {
					if i >= len(tokens) || !validPathNumber(tokens[i]) {
						return false
					}
					i++
				}
				continue
			}
		}
		if cmd == 0 || cmd == 'Z' {
			return false
		}
		if !validPathNumber(tok) {
			return false
		}
		i++
	}
	if cmd == 0 {
		return false
	}
	return true
}

func pathTokens(data string) []string {
	var out []string
	i := 0
	for i < len(data) {
		c := data[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ',' {
			i++
			continue
		}
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			out = append(out, string(c))
			i++
			continue
		}
		start := i
		if c == '+' || c == '-' {
			i++
		}
		for i < len(data) && data[i] >= '0' && data[i] <= '9' {
			i++
		}
		if i < len(data) && data[i] == '.' {
			i++
			for i < len(data) && data[i] >= '0' && data[i] <= '9' {
				i++
			}
		}
		if i < len(data) && (data[i] == 'e' || data[i] == 'E') {
			i++
			if i < len(data) && (data[i] == '+' || data[i] == '-') {
				i++
			}
			for i < len(data) && data[i] >= '0' && data[i] <= '9' {
				i++
			}
		}
		if i == start {
			return nil
		}
		out = append(out, data[start:i])
	}
	return out
}

func validPathNumber(tok string) bool {
	_, _, ok := splitNumberUnit(tok)
	if !ok {
		return false
	}
	_, unit, ok2 := splitNumberUnit(tok)
	return ok && ok2 && unit == ""
}

func validateRay(args string) (string, bool) {
	inner := strings.TrimSpace(args)
	if inner == "" {
		return "", false
	}
	tokens := splitSpaceTokens(inner)
	if len(tokens) == 0 {
		return "", false
	}
	angle := ""
	extent := ""
	contain := false
	for _, tok := range tokens {
		lower := strings.ToLower(tok)
		if isAngleToken(tok) {
			if angle != "" {
				return "", false
			}
			angle = canonicalAngleCalc(tok)
			continue
		}
		switch lower {
		case "closest-side", "closest-corner", "farthest-side", "farthest-corner", "sides":
			if extent != "" {
				return "", false
			}
			extent = lower
			continue
		case "contain":
			if contain {
				return "", false
			}
			contain = true
			continue
		}
		return "", false
	}
	if angle == "" {
		return "", false
	}
	out := "ray(" + angle
	if extent != "" && extent != "closest-side" {
		out += " " + extent
	}
	if contain {
		out += " contain"
	}
	out += ")"
	return out, true
}

func isAngleToken(token string) bool {
	lower := strings.ToLower(strings.TrimSpace(token))
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(lower, ")") {
		return true
	}
	n, unit, ok := splitNumberUnit(token)
	if !ok {
		return false
	}
	_ = n
	switch unit {
	case "deg", "grad", "rad", "turn":
		return true
	}
	return false
}

func canonicalAngleCalc(token string) string {
	trimmed := strings.TrimSpace(token)
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(trimmed, ")") {
		return trimmed
	}
	inner := strings.TrimSpace(trimmed[5 : len(trimmed)-1])
	return foldAngleCalc(inner)
}

func foldAngleCalc(inner string) string {
	toks := calcAngleTokens(inner)
	if len(toks) == 0 {
		return "calc(" + inner + ")"
	}
	pos := 0
	unit := ""
	eval := func(allowSign bool) (float64, bool) {
		if pos >= len(toks) {
			return 0, false
		}
		sign := 1.0
		if allowSign && (toks[pos] == "+" || toks[pos] == "-") {
			if toks[pos] == "-" {
				sign = -1
			}
			pos++
		}
		if pos >= len(toks) {
			return 0, false
		}
		n, u, ok := splitNumberUnit(toks[pos])
		if !ok {
			return 0, false
		}
		if u == "" {
			pos++
			return sign * n, true
		}
		switch u {
		case "deg", "grad", "rad", "turn":
		default:
			return 0, false
		}
		if unit == "" {
			unit = u
		} else if u != unit {
			n = convertAngle(n, u, unit)
		}
		pos++
		return sign * n, true
	}
	var term func() (float64, bool)
	term = func() (float64, bool) {
		left, ok := eval(false)
		if !ok {
			return 0, false
		}
		for pos < len(toks) {
			op := toks[pos]
			if op != "*" && op != "/" {
				break
			}
			pos++
			right, ok := eval(false)
			if !ok {
				return 0, false
			}
			if op == "*" {
				left *= right
			} else {
				if right == 0 {
					return 0, false
				}
				left /= right
			}
		}
		return left, true
	}
	value, ok := term()
	if !ok {
		return "calc(" + inner + ")"
	}
	for pos < len(toks) {
		op := toks[pos]
		if op != "+" && op != "-" {
			return "calc(" + inner + ")"
		}
		pos++
		right, ok := term()
		if !ok {
			return "calc(" + inner + ")"
		}
		if op == "+" {
			value += right
		} else {
			value -= right
		}
	}
	return "calc(" + formatScaledNumber(value, unit) + ")"
}

func convertAngle(n float64, from, to string) float64 {
	deg := n
	switch from {
	case "deg":
	case "grad":
		deg = n * 0.9
	case "rad":
		deg = n * 180 / math.Pi
	case "turn":
		deg = n * 360
	}
	switch to {
	case "deg":
		return deg
	case "grad":
		return deg / 0.9
	case "rad":
		return deg * math.Pi / 180
	case "turn":
		return deg / 360
	}
	return deg
}

func calcAngleTokens(inner string) []string {
	var toks []string
	i := 0
	for i < len(inner) {
		c := inner[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
			continue
		}
		if c == '+' || c == '-' || c == '*' || c == '/' {
			toks = append(toks, string(c))
			i++
			continue
		}
		start := i
		for i < len(inner) {
			c = inner[i]
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '+' || c == '-' || c == '*' || c == '/' {
				break
			}
			i++
		}
		toks = append(toks, inner[start:i])
	}
	return toks
}

func validateTransform(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if strings.EqualFold(trimmed, "none") {
		return "none", true
	}
	funcs, ok := parseTransformFunctionsStrict(trimmed)
	if !ok || len(funcs) == 0 {
		return "", false
	}
	var out []string
	for _, fn := range funcs {
		out = append(out, fn)
	}
	return strings.Join(out, " "), true
}

func parseTransformFunctionsStrict(value string) ([]string, bool) {
	var out []string
	i := 0
	for i < len(value) {
		for i < len(value) && (value[i] == ' ' || value[i] == '\t' || value[i] == '\n' || value[i] == '\r') {
			i++
		}
		if i >= len(value) {
			break
		}
		start := i
		for i < len(value) && (value[i] >= 'a' && value[i] <= 'z' || value[i] >= 'A' && value[i] <= 'Z' || value[i] >= '0' && value[i] <= '9' || value[i] == '-') {
			i++
		}
		if i == start || i >= len(value) || value[i] != '(' {
			return nil, false
		}
		name := strings.ToLower(value[start:i])
		i++
		depth := 1
		argStart := i
		for i < len(value) && depth > 0 {
			switch value[i] {
			case '(':
				depth++
			case ')':
				depth--
			}
			i++
		}
		if depth != 0 {
			return nil, false
		}
		args := strings.TrimSpace(value[argStart : i-1])
		canonical, ok := canonicalTransformFunction(name, args)
		if !ok {
			return nil, false
		}
		out = append(out, canonical)
	}
	return out, true
}

func canonicalTransformFunction(name, args string) (string, bool) {
	parts := SplitTopLevel(args, ',')
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	canonicalName := ""
	switch name {
	case "matrix":
		if len(parts) != 6 {
			return "", false
		}
		canonicalName = "matrix"
	case "matrix3d":
		if len(parts) != 16 {
			return "", false
		}
		canonicalName = "matrix3d"
	case "translate":
		if len(parts) < 1 || len(parts) > 2 {
			return "", false
		}
		canonicalName = "translate"
	case "translatex":
		if len(parts) != 1 {
			return "", false
		}
		canonicalName = "translateX"
	case "translatey":
		if len(parts) != 1 {
			return "", false
		}
		canonicalName = "translateY"
	case "translatez":
		if len(parts) != 1 {
			return "", false
		}
		canonicalName = "translateZ"
	case "translate3d":
		if len(parts) != 3 {
			return "", false
		}
		canonicalName = "translate3d"
	case "scale":
		if len(parts) < 1 || len(parts) > 2 {
			return "", false
		}
		canonicalName = "scale"
	case "scalex":
		if len(parts) != 1 {
			return "", false
		}
		canonicalName = "scaleX"
	case "scaley":
		if len(parts) != 1 {
			return "", false
		}
		canonicalName = "scaleY"
	case "scalez":
		if len(parts) != 1 {
			return "", false
		}
		canonicalName = "scaleZ"
	case "scale3d":
		if len(parts) != 3 {
			return "", false
		}
		canonicalName = "scale3d"
	case "rotate":
		if len(parts) != 1 {
			return "", false
		}
		canonicalName = "rotate"
	case "rotatex", "rotatey", "rotatez":
		if len(parts) != 1 {
			return "", false
		}
		canonicalName = "rotate" + strings.ToUpper(name[len(name)-1:])
	case "rotate3d":
		if len(parts) != 4 {
			return "", false
		}
		canonicalName = "rotate3d"
	case "skew":
		if len(parts) < 1 || len(parts) > 2 {
			return "", false
		}
		canonicalName = "skew"
	case "skewx", "skewy":
		if len(parts) != 1 {
			return "", false
		}
		canonicalName = "skew" + strings.ToUpper(name[len(name)-1:])
	case "perspective":
		if len(parts) != 1 {
			return "", false
		}
		lower := strings.ToLower(parts[0])
		if lower == "none" {
			return "", false
		}
		c, ok := canonicalLengthToken(parts[0], false, false)
		if !ok {
			return "", false
		}
		if n, _, numeric := splitNumberUnit(strings.TrimSpace(parts[0])); numeric && n <= 0 {
			return "", false
		}
		return "perspective(" + c + ")", true
	default:
		return "", false
	}
	var out []string
	for idx, p := range parts {
		switch {
		case canonicalName == "matrix" || canonicalName == "matrix3d":
			nums, ok := canonicalTransformNumbers([]string{p}, 0, 0, true)
			if !ok {
				return "", false
			}
			out = append(out, nums[0])
		case strings.HasPrefix(canonicalName, "translate"):
			allowPct := !(canonicalName == "translateZ" || canonicalName == "translate3d" && idx == 2)
			c, ok := canonicalLengthToken(p, allowPct, true)
			if !ok {
				return "", false
			}
			if c == "0" {
				c = "0px"
			}
			out = append(out, c)
		case strings.HasPrefix(canonicalName, "scale"):
			n, unit, ok := splitNumberUnit(p)
			if !ok {
				return "", false
			}
			switch unit {
			case "":
				out = append(out, CanonicalNumber(n))
			case "%":
				out = append(out, CanonicalNumber(n/100))
			default:
				return "", false
			}
		case canonicalName == "rotate3d" && idx < 3:
			n, unit, ok := splitNumberUnit(p)
			if !ok || unit != "" {
				return "", false
			}
			out = append(out, CanonicalNumber(n))
		case strings.HasPrefix(canonicalName, "rotate") || strings.HasPrefix(canonicalName, "skew"):
			c, ok := canonicalAngleToken(p)
			if !ok {
				return "", false
			}
			out = append(out, c)
		default:
			out = append(out, p)
		}
	}
	return canonicalName + "(" + strings.Join(out, ", ") + ")", true
}

func canonicalAngleToken(token string) (string, bool) {
	s := strings.TrimSpace(token)
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "calc(") || strings.HasPrefix(lower, "min(") || strings.HasPrefix(lower, "max(") || strings.HasPrefix(lower, "clamp(") {
		if !balancedParens(s) {
			return "", false
		}
		return canonicalAngleCalc(s), true
	}
	n, unit, ok := splitNumberUnit(s)
	if !ok {
		return "", false
	}
	if unit == "" {
		if n == 0 {
			return "0deg", true
		}
		return "", false
	}
	switch unit {
	case "deg", "grad", "rad", "turn":
		return formatScaledNumber(n, unit), true
	}
	return "", false
}

func canonicalTransformLengths(parts []string, allowPct bool) ([]string, bool) {
	out := make([]string, len(parts))
	for i, p := range parts {
		c, ok := canonicalLengthToken(p, allowPct, true)
		if !ok {
			return nil, false
		}
		out[i] = c
	}
	return out, true
}

func canonicalTransformNumbers(parts []string, lo, hi int, allowSign bool) ([]string, bool) {
	out := make([]string, 0, hi-lo+1)
	for i := lo; i <= hi; i++ {
		if i >= len(parts) {
			return nil, false
		}
		n, unit, ok := splitNumberUnit(parts[i])
		if !ok || unit != "" {
			return nil, false
		}
		out = append(out, CanonicalNumber(n))
	}
	return out, true
}

func canonicalTransformAngles(parts []string) ([]string, bool) {
	out := make([]string, len(parts))
	for i, p := range parts {
		if !isAngleToken(p) {
			return nil, false
		}
		out[i] = canonicalAngleCalc(p)
	}
	return out, true
}

func canonicalAngleValue(p string) string {
	if !isAngleToken(p) {
		return p
	}
	return canonicalAngleCalc(p)
}

func validateScrollPadding(value string, allowNegative bool, allowPercent bool) (string, bool) {
	tokens := splitSpaceTokens(strings.TrimSpace(value))
	if len(tokens) == 0 || len(tokens) > 4 {
		return "", false
	}
	out := make([]string, len(tokens))
	for i, tok := range tokens {
		lower := strings.ToLower(tok)
		if lower == "auto" {
			if allowNegative {
				return "", false
			}
			out[i] = "auto"
			continue
		}
		c, ok := canonicalLengthToken(tok, allowPercent, allowNegative)
		if !ok {
			return "", false
		}
		out[i] = c
	}
	if len(out) == 2 && out[0] == out[1] {
		out = out[:1]
	}
	if len(out) == 3 && out[0] == out[2] {
		out = out[:2]
	} else if len(out) == 4 && out[1] == out[3] {
		if out[0] == out[2] {
			out = out[:2]
		} else {
			out = out[:3]
		}
	}
	if len(out) == 2 && out[0] == out[1] {
		out = out[:1]
	}
	return strings.Join(out, " "), true
}

func canonicalPerspective(prop, value string) (string, bool) {
	lower := strings.ToLower(value)
	if lower == "none" {
		return "none", true
	}
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(value, ")") {
		if !balancedParens(value) {
			return "", false
		}
		inner := strings.TrimSpace(value[5 : len(value)-1])
		if prop == "-webkit-perspective" {
			compact := strings.ReplaceAll(inner, " ", "")
			if n, unit, ok := splitNumberUnit(compact); ok && unit == "" {
				if n <= 0 {
					return "0px", true
				}
				return CanonicalNumber(n) + "px", true
			}
		}
		return value, true
	}
	n, unit, ok := splitNumberUnit(value)
	if !ok {
		return "", false
	}
	switch unit {
	case "":
		if prop == "-webkit-perspective" {
			if n < 0 {
				return "", false
			}
			if n == 0 {
				return "0px", true
			}
			return CanonicalNumber(n) + "px", true
		}
		if n == 0 {
			return "0px", true
		}
		return "", false
	case "%":
		return "", false
	default:
		if !isLengthUnitName(unit) || n < 0 {
			return "", false
		}
		return formatScaledNumber(n, unit), true
	}
}

func isLengthUnitName(unit string) bool {
	switch unit {
	case "px", "em", "rem", "ex", "ch", "vw", "vh", "vmin", "vmax", "vi", "vb", "cm", "mm", "q", "in", "pt", "pc",
		"svw", "svh", "lvw", "lvh", "dvw", "dvh", "cqw", "cqh", "cqi", "cqb", "svmin", "svmax", "lvmin", "lvmax", "dvmin", "dvmax", "cqmin", "cqmax":
		return true
	}
	return false
}

func ValidateDeclaration(prop, value string) (canonical string, handled bool, ok bool) {
	prop = strings.ToLower(strings.TrimSpace(prop))
	if strings.HasPrefix(prop, "webkit-") {
		prop = "-" + prop
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", true, false
	}
	if IsWideKeyword(trimmed) {
		switch prop {
		case "content", "image-orientation", "scroll-padding", "scroll-padding-top", "scroll-padding-right", "scroll-padding-bottom", "scroll-padding-left",
			"scroll-padding-inline", "scroll-padding-inline-start", "scroll-padding-inline-end", "scroll-padding-block", "scroll-padding-block-start", "scroll-padding-block-end",
			"scroll-margin", "scroll-margin-top", "scroll-margin-right", "scroll-margin-bottom", "scroll-margin-left",
			"scroll-margin-inline", "scroll-margin-inline-start", "scroll-margin-inline-end", "scroll-margin-block", "scroll-margin-block-start", "scroll-margin-block-end",
			"perspective", "-webkit-perspective", "transform", "-webkit-transform", "d", "offset-path", "font-size", "opacity":
			return strings.ToLower(trimmed), true, true
		}
		return "", false, false
	}
	switch prop {
	case "content":
		c, ok := validateContent(trimmed)
		return c, true, ok
	case "image-orientation", "-webkit-image-orientation":
		lower := strings.ToLower(trimmed)
		if lower == "none" || lower == "from-image" {
			return lower, true, true
		}
		return "", true, false
	case "font-size":
		if strings.EqualFold(trimmed, "-webkit-xxx-large") {
			return "-webkit-xxx-large", true, true
		}
		return "", false, false
	case "scroll-padding", "scroll-padding-inline", "scroll-padding-block",
		"scroll-padding-top", "scroll-padding-right", "scroll-padding-bottom", "scroll-padding-left",
		"scroll-padding-inline-start", "scroll-padding-inline-end", "scroll-padding-block-start", "scroll-padding-block-end":
		if prop != "scroll-padding" && prop != "scroll-padding-inline" && prop != "scroll-padding-block" {
			c, ok := validateScrollPadding(trimmed, false, true)
			if !ok || strings.Contains(c, " ") && strings.Contains(c, " ") {
				if !ok {
					return "", true, false
				}
				return "", true, false
			}
		}
		c, ok := validateScrollPadding(trimmed, false, true)
		if prop != "scroll-padding" && prop != "scroll-padding-inline" && prop != "scroll-padding-block" {
			if ok && len(strings.Fields(c)) != 1 {
				return "", true, false
			}
		}
		return c, true, ok
	case "scroll-margin", "scroll-margin-inline", "scroll-margin-block",
		"scroll-margin-top", "scroll-margin-right", "scroll-margin-bottom", "scroll-margin-left",
		"scroll-margin-inline-start", "scroll-margin-inline-end", "scroll-margin-block-start", "scroll-margin-block-end":
		c, ok := validateScrollPadding(trimmed, true, false)
		if prop != "scroll-margin" && prop != "scroll-margin-inline" && prop != "scroll-margin-block" {
			if ok && len(strings.Fields(c)) != 1 {
				return "", true, false
			}
		}
		return c, true, ok
	case "perspective", "-webkit-perspective":
		c, ok := canonicalPerspective(prop, trimmed)
		return c, true, ok
	case "transform", "-webkit-transform":
		c, ok := validateTransform(trimmed)
		return c, true, ok
	case "d":
		lower := strings.ToLower(trimmed)
		if lower == "none" {
			return "none", true, true
		}
		if strings.HasPrefix(lower, "path(") && strings.HasSuffix(trimmed, ")") {
			arg := strings.TrimSpace(trimmed[5 : len(trimmed)-1])
			if arg == `""` || arg == "''" {
				return "none", true, true
			}
			canonical, ok := validatePathFunction(arg)
			if !ok {
				return "", true, false
			}
			return "path(" + canonical + ")", true, true
		}
		return "", true, false
	case "offset-path":
		c, ok := validateOffsetPath(trimmed)
		return c, true, ok
	case "color", "border-color", "-webkit-text-fill-color", "caret-color", "outline-color", "text-decoration-color", "column-rule-color", "accent-color":
		if strings.Contains(trimmed, "\\") {
			decoded, ok := safeColorEscapeValue(trimmed)
			if !ok {
				return "", true, false
			}
			return decoded, true, true
		}
		return "", false, false
	case "background-color", "background-image":
		if strings.Contains(trimmed, "\\") {
			if prop == "background-color" {
				decoded, ok := safeColorEscapeValue(trimmed)
				if !ok {
					return "", true, false
				}
				return decoded, true, true
			}
			return "", false, false
		}
		if strings.Contains(strings.ToLower(trimmed), "-webkit-gradient(") {
			if !validWebkitGradient(trimmed) {
				return "", true, false
			}
			return trimmed, true, true
		}
		return "", false, false
	case "opacity":
		c, ok := CanonicalOpacity(trimmed)
		return c, true, ok
	case "width", "height", "min-width", "min-height", "max-width", "max-height",
		"top", "right", "bottom", "left", "inset-block-start", "inset-block-end", "inset-inline-start", "inset-inline-end":
		lower := strings.ToLower(trimmed)
		if lower == "auto" || strings.HasSuffix(lower, "content") || lower == "none" || lower == "min-content" || lower == "max-content" || lower == "fit-content" {
			return "", false, false
		}
		first := trimmed[0]
		if !((first >= '0' && first <= '9') || first == '.' || first == '+' || first == '-' || strings.HasPrefix(lower, "calc(") || strings.HasPrefix(lower, "min(") || strings.HasPrefix(lower, "max(") || strings.HasPrefix(lower, "clamp(")) {
			return "", false, false
		}
		allowPct := true
		allowNeg := prop == "top" || prop == "right" || prop == "bottom" || prop == "left" ||
			prop == "inset-block-start" || prop == "inset-block-end" || prop == "inset-inline-start" || prop == "inset-inline-end"
		c, ok := canonicalLengthToken(trimmed, allowPct, allowNeg)
		if !ok {
			return "", true, false
		}
		return c, true, true
	case "padding-top", "padding-right", "padding-bottom", "padding-left",
		"padding-inline-start", "padding-inline-end", "padding-block-start", "padding-block-end",
		"margin-top", "margin-right", "margin-bottom", "margin-left",
		"margin-inline-start", "margin-inline-end", "margin-block-start", "margin-block-end",
		"outline-width", "offset-distance":
		lower := strings.ToLower(trimmed)
		if lower == "thin" || lower == "medium" || lower == "thick" {
			return "", false, false
		}
		allowNeg := strings.HasPrefix(prop, "margin")
		if allowNeg && lower == "auto" {
			return "auto", true, true
		}
		allowPct := !strings.HasPrefix(prop, "offset-distance")
		c, ok := canonicalLengthToken(trimmed, allowPct, allowNeg)
		if !ok {
			if strings.HasPrefix(lower, "calc(") || strings.HasPrefix(lower, "min(") || strings.HasPrefix(lower, "max(") || strings.HasPrefix(lower, "clamp(") {
				return trimmed, true, true
			}
			return "", true, false
		}
		return c, true, true
	case "padding", "padding-inline", "padding-block", "margin", "margin-inline", "margin-block":
		tokens := splitSpaceTokens(trimmed)
		if len(tokens) == 0 || len(tokens) > 4 {
			return "", true, false
		}
		allowNeg := strings.HasPrefix(prop, "margin")
		out := make([]string, len(tokens))
		for i, tok := range tokens {
			if allowNeg && strings.EqualFold(tok, "auto") {
				out[i] = "auto"
				continue
			}
			c, ok := canonicalLengthToken(tok, true, allowNeg)
			if !ok {
				if strings.HasPrefix(strings.ToLower(tok), "calc(") || strings.HasPrefix(strings.ToLower(tok), "min(") || strings.HasPrefix(strings.ToLower(tok), "max(") || strings.HasPrefix(strings.ToLower(tok), "clamp(") {
					out[i] = tok
					continue
				}
				return "", true, false
			}
			out[i] = c
		}
		return strings.Join(out, " "), true, true
	}
	if strings.HasPrefix(prop, "-webkit-") {
		if c, ok := CanonicalSpecifiedColor(trimmed); ok {
			return c, true, true
		}
	}
	return "", false, false
}

func ValidatePropertyForSupports(prop, value string) (bool, bool) {
	prop = strings.ToLower(strings.TrimSpace(prop))
	trimmed := strings.TrimSpace(value)
	if prop == "" || trimmed == "" {
		return false, true
	}
	if prop == "src" || prop == "unicode-range" || prop == "font-display" {
		return false, true
	}
	if c, handled, ok := ValidateDeclaration(prop, value); handled {
		_ = c
		return ok, true
	}
	switch prop {
	case "margin", "padding", "top", "right", "bottom", "left", "width", "height", "min-width", "min-height", "max-width", "max-height",
		"padding-inline-start", "padding-inline-end", "padding-block-start", "padding-block-end", "margin-inline-start", "margin-inline-end", "margin-block-start", "margin-block-end",
		"outline-width", "offset-distance":
		tokens := splitSpaceTokens(trimmed)
		for _, tok := range tokens {
			if _, unit, ok := splitNumberUnit(tok); ok && unit == "" {
				n, _, _ := splitNumberUnit(tok)
				if n != 0 {
					return false, true
				}
			}
		}
	}
	return false, false
}

func validWebkitGradient(value string) bool {
	lower := strings.ToLower(value)
	idx := strings.Index(lower, "-webkit-gradient(")
	for idx >= 0 {
		start := idx + len("-webkit-gradient(")
		depth := 1
		end := -1
		for i := start; i < len(value); i++ {
			switch value[i] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					end = i
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			return false
		}
		args := SplitTopLevel(value[start:end], ',')
		if len(args) == 0 {
			return false
		}
		kind := strings.ToLower(strings.TrimSpace(args[0]))
		if kind == "radial" {
			for i := 1; i < len(args); i++ {
				part := strings.TrimSpace(args[i])
				fields := strings.Fields(part)
				if len(fields) == 0 {
					continue
				}
				for _, field := range fields {
					if n, unit, ok := splitNumberUnit(field); ok && unit == "" && n < 0 && !strings.Contains(field, "%") {
						return false
					}
				}
			}
		}
		lower = lower[end+1:]
		idx = strings.Index(lower, "-webkit-gradient(")
	}
	return true
}

func safeColorEscapeValue(value string) (string, bool) {
	if !strings.HasPrefix(value, "\\") || strings.Count(value, "\\") != 1 {
		return "", false
	}
	rest := value[1:]
	if rest == "" || !(rest[0] >= 'a' && rest[0] <= 'z' || rest[0] >= 'A' && rest[0] <= 'Z') {
		return "", false
	}
	decoded := DecodeEscapes(value)
	if _, ok := ParseColor(decoded); !ok {
		return "", false
	}
	lower := strings.ToLower(decoded)
	if strings.HasPrefix(lower, "rgb(") || strings.HasPrefix(lower, "rgba(") || strings.HasPrefix(lower, "hsl(") || strings.HasPrefix(lower, "hsla(") || strings.HasPrefix(lower, "hwb(") || strings.HasPrefix(lower, "lab(") || strings.HasPrefix(lower, "lch(") || strings.HasPrefix(lower, "oklab(") || strings.HasPrefix(lower, "oklch(") || strings.HasPrefix(lower, "color(") {
		return decoded, true
	}
	return "", false
}
