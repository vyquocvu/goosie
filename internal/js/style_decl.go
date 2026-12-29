package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

type inlineDeclaration struct {
	name     string
	value    string
	priority string
}

func (r *Runtime) defineStyleAccessor(obj *goja.Object, node *dom.Node) {
	if node == nil || !node.Element() {
		return
	}
	getter := r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.styleDeclaration(node)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		value := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil {
			value = call.Arguments[0].String()
		}
		r.setInlineStyleText(node, value)
		return goja.Undefined()
	})
	_ = obj.DefineAccessorProperty("style", getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

var fontLonghandProperties = []string{
	"font-style", "font-variant-ligatures", "font-variant-caps", "font-variant-numeric",
	"font-variant-east-asian", "font-variant-alternates", "font-variant-position", "font-variant-emoji",
	"font-weight", "font-stretch", "font-size", "line-height", "font-family",
	"font-size-adjust", "font-kerning", "font-feature-settings", "font-variation-settings",
	"font-language-override", "font-optical-sizing",
}

func isSystemFontKeyword(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "caption", "icon", "menu", "message-box", "small-caption", "status-bar", "-webkit-mini-control", "-webkit-small-control", "-webkit-control":
		return true
	}
	return false
}

func isFontLonghandProperty(name string) bool {
	switch name {
	case "font-style", "font-variant", "font-variant-ligatures", "font-variant-caps", "font-variant-numeric",
		"font-variant-east-asian", "font-variant-alternates", "font-variant-position", "font-variant-emoji",
		"font-weight", "font-stretch", "font-width", "font-size", "line-height", "font-family",
		"font-size-adjust", "font-kerning", "font-feature-settings", "font-variation-settings",
		"font-language-override", "font-optical-sizing":
		return true
	}
	return false
}

var inlineShorthandLonghands = map[string][]string{
	"border-width": {"border-top-width", "border-right-width", "border-bottom-width", "border-left-width"},
	"border-style": {"border-top-style", "border-right-style", "border-bottom-style", "border-left-style"},
	"border-color": {"border-top-color", "border-right-color", "border-bottom-color", "border-left-color"},
}

func splitInlineStyleTokens(value string) []string {
	var out []string
	depth, start := 0, -1
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '(':
			depth++
			if start < 0 {
				start = i
			}
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t':
			if depth == 0 {
				if start >= 0 {
					out = append(out, value[start:i])
					start = -1
				}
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

func stripFlexSignCalls(token string) string {
	for {
		idx := strings.Index(token, "sign(")
		if idx < 0 {
			return token
		}
		depth := 0
		end := idx + len("sign(") - 1
		for end < len(token) {
			if token[end] == '(' {
				depth++
			} else if token[end] == ')' {
				depth--
				if depth == 0 {
					end++
					break
				}
			}
			end++
		}
		token = token[:idx] + token[end:]
	}
}

func flexCalcHasUnit(token string) bool {
	lower := strings.ToLower(stripFlexSignCalls(token))
	for i := 0; i < len(lower); i++ {
		if !(lower[i] >= '0' && lower[i] <= '9' || lower[i] == '.') {
			continue
		}
		j := i
		for j < len(lower) && (lower[j] >= '0' && lower[j] <= '9' || lower[j] == '.') {
			j++
		}
		k := j
		for k < len(lower) && (lower[k] >= 'a' && lower[k] <= 'z' || lower[k] == '%') {
			k++
		}
		switch lower[j:k] {
		case "%", "px", "em", "rem", "vw", "vh", "vmin", "vmax", "ex", "ch", "cm", "mm", "in", "pt", "pc", "fr", "deg", "rad", "grad", "turn", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
			return true
		}
		i = k - 1
	}
	return false
}

func expandFlexInlineShorthand(value string) ([]string, []string, bool) {
	longhands := []string{"flex-grow", "flex-shrink", "flex-basis"}
	value = strings.TrimSpace(value)
	if value == "" {
		return longhands, []string{"", "", ""}, true
	}
	switch strings.ToLower(value) {
	case "none":
		return longhands, []string{"0", "0", "auto"}, true
	case "auto":
		return longhands, []string{"1", "1", "auto"}, true
	case "inherit", "initial", "unset", "revert", "revert-layer":
		return longhands, []string{value, value, value}, true
	}
	numbers := []string{}
	basis := ""
	for _, token := range splitInlineStyleTokens(value) {
		lower := strings.ToLower(token)
		switch lower {
		case "content", "max-content", "min-content", "fit-content":
			if basis != "" {
				return nil, nil, false
			}
			basis = lower
			continue
		}
		parsed := css.ParseValue(token)
		if parsed.Type == css.ValueNumber && parsed.Num >= 0 {
			if len(numbers) >= 2 {
				if parsed.Num == 0 && basis == "" {
					basis = token
					continue
				}
				return nil, nil, false
			}
			numbers = append(numbers, token)
			continue
		}
		if parsed.Type == css.ValueFunc {
			if !flexCalcHasUnit(token) {
				if len(numbers) >= 2 {
					return nil, nil, false
				}
				numbers = append(numbers, token)
				continue
			}
			if basis != "" {
				return nil, nil, false
			}
			basis = token
			continue
		}
		if basis != "" {
			return nil, nil, false
		}
		basis = token
	}
	grow, shrink := "1", "1"
	switch len(numbers) {
	case 1:
		grow = numbers[0]
	case 2:
		grow, shrink = numbers[0], numbers[1]
	case 0:
		if basis == "" {
			return nil, nil, false
		}
	}
	if basis == "" {
		basis = "0%"
	}
	return longhands, []string{grow, shrink, basis}, true
}

func expandListStyleInlineShorthand(value string) ([]string, []string, bool) {
	longhands := []string{"list-style-type", "list-style-position", "list-style-image"}
	value = strings.TrimSpace(value)
	if value == "" {
		return longhands, []string{"", "", ""}, true
	}
	typ, position, image := "", "", ""
	typeSet, positionSet, imageSet := false, false, false
	tokens := splitInlineStyleTokens(value)
	hasType, hasImage := false, false
	for _, token := range tokens {
		lower := strings.ToLower(token)
		if lower == "inside" || lower == "outside" || lower == "none" {
			continue
		}
		if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") ||
			strings.HasPrefix(lower, "linear-gradient(") || strings.HasPrefix(lower, "radial-gradient(") ||
			strings.HasPrefix(lower, "conic-gradient(") {
			hasImage = true
			continue
		}
		hasType = true
	}
	noneIsImage := hasType && !hasImage
	for _, token := range tokens {
		lower := strings.ToLower(token)
		switch lower {
		case "inside", "outside":
			if positionSet {
				return nil, nil, false
			}
			position, positionSet = lower, true
		case "none":
			if noneIsImage && !imageSet {
				image, imageSet = "none", true
			} else if !typeSet {
				typ, typeSet = "none", true
			} else if !imageSet {
				image, imageSet = "none", true
			} else {
				return nil, nil, false
			}
		default:
			if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") ||
				strings.HasPrefix(lower, "linear-gradient(") || strings.HasPrefix(lower, "radial-gradient(") ||
				strings.HasPrefix(lower, "conic-gradient(") {
				if imageSet {
					return nil, nil, false
				}
				image, imageSet = token, true
				continue
			}
			if typeSet {
				return nil, nil, false
			}
			typ, typeSet = token, true
		}
	}
	if !typeSet {
		typ = "disc"
	}
	if !positionSet {
		position = "outside"
	}
	if !imageSet {
		image = "none"
	}
	return longhands, []string{typ, position, image}, true
}

func preserveWholeShorthandValue(value string) bool {
	trimmed := strings.TrimSpace(value)
	switch strings.ToLower(trimmed) {
	case "inherit", "initial", "unset", "revert", "revert-layer":
		return true
	}
	lower := strings.ToLower(trimmed)
	return strings.Contains(lower, "var(") || strings.Contains(lower, "env(")
}

func expandInlineShorthand(name, value string) ([]string, []string, bool) {
	if name == "border-width" || name == "border-style" || name == "border-color" {
		return nil, nil, false
	}
	if name == "flex" {
		return expandFlexInlineShorthand(value)
	}
	if name == "list-style" {
		return expandListStyleInlineShorthand(value)
	}
	if name == "background" {
		return expandBackgroundInlineShorthand(value)
	}
	longhands, ok := inlineShorthandLonghands[name]
	if !ok {
		return nil, nil, false
	}
	tokens := splitInlineStyleTokens(strings.TrimSpace(value))
	switch len(tokens) {
	case 0:
		return longhands, []string{"", "", "", ""}, true
	case 1:
		return longhands, []string{tokens[0], tokens[0], tokens[0], tokens[0]}, true
	case 2:
		return longhands, []string{tokens[0], tokens[1], tokens[0], tokens[1]}, true
	case 3:
		return longhands, []string{tokens[0], tokens[1], tokens[2], tokens[1]}, true
	case 4:
		return longhands, []string{tokens[0], tokens[1], tokens[2], tokens[3]}, true
	}
	return nil, nil, false
}

func collapseInlineBox(values []string) string {
	top, right, bottom, left := values[0], values[1], values[2], values[3]
	if top == bottom && right == left {
		if top == right {
			return top
		}
		return top + " " + right
	}
	if right == left {
		return top + " " + right + " " + bottom
	}
	return top + " " + right + " " + bottom + " " + left
}

func fontStretchKeywordForShorthand(value string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	switch v {
	case "", "normal", "100%":
		return "", true
	case "ultra-condensed", "50%", "50.0%", "50.00%", "50.000%", "50.0000%", "50.00000%":
		return "ultra-condensed", true
	case "extra-condensed", "62.5%":
		return "extra-condensed", true
	case "condensed", "75%":
		return "condensed", true
	case "semi-condensed", "87.5%":
		return "semi-condensed", true
	case "semi-expanded", "112.5%":
		return "semi-expanded", true
	case "expanded", "125%":
		return "expanded", true
	case "extra-expanded", "150%":
		return "extra-expanded", true
	case "ultra-expanded", "200%":
		return "ultra-expanded", true
	}
	if strings.HasPrefix(v, "calc(") && strings.HasSuffix(v, ")") {
		inner := strings.TrimSpace(v[len("calc(") : len(v)-1])
		if strings.HasSuffix(inner, "%") {
			num := strings.TrimSpace(strings.TrimSuffix(inner, "%"))
			if n, err := strconv.ParseFloat(num, 64); err == nil {
				return fontStretchKeywordForShorthand(strconv.FormatFloat(n, 'f', -1, 64) + "%")
			}
		}
		return "", false
	}
	if strings.HasSuffix(v, "%") {
		if n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "%")), 64); err == nil {
			switch n {
			case 50:
				return "ultra-condensed", true
			case 62.5:
				return "extra-condensed", true
			case 75:
				return "condensed", true
			case 87.5:
				return "semi-condensed", true
			case 100:
				return "", true
			case 112.5:
				return "semi-expanded", true
			case 125:
				return "expanded", true
			case 150:
				return "extra-expanded", true
			case 200:
				return "ultra-expanded", true
			default:
				return "", false
			}
		}
	}
	return "", false
}

func inlineShorthandValue(node *dom.Node, name string) (string, bool) {
	if name == "background" {
		return inlineBackgroundShorthandValue(node)
	}
	if name == "border-spacing" || name == "borderSpacing" {
		return canonicalInlineBorderSpacing(inlineProperty(node, "border-spacing").value), true
	}
	if name == "list-style" {
		typ := inlineProperty(node, "list-style-type").value
		position := inlineProperty(node, "list-style-position").value
		image := inlineProperty(node, "list-style-image").value
		if typ == "" && position == "" && image == "" {
			return "", false
		}
		if typ == "" {
			typ = "disc"
		}
		if position == "" {
			position = "outside"
		}
		if image == "" {
			image = "none"
		}
		var parts []string
		if position != "outside" {
			parts = append(parts, position)
		}
		if image != "none" {
			parts = append(parts, image)
		}
		if typ != "disc" {
			parts = append(parts, typ)
		}
		if len(parts) == 0 {
			if typ == "outside" && image == "none" && position == "outside" {
				return "outside outside", true
			}
			return "outside", true
		}
		if position == "outside" && typ == "outside" && image == "none" {
			return "outside outside", true
		}
		return strings.Join(parts, " "), true
	}
	if name == "flex" {
		if stored := inlineProperty(node, "flex").value; stored != "" {
			return stored, true
		}
		grow := inlineProperty(node, "flex-grow").value
		shrink := inlineProperty(node, "flex-shrink").value
		basis := inlineProperty(node, "flex-basis").value
		if grow == "" || shrink == "" || basis == "" {
			return "", false
		}
		if basis == "0" {
			basis = "0px"
		}
		return grow + " " + shrink + " " + basis, true
	}
	if name == "font" {
		base := inlineProperty(node, "font").value
		if base == "" {
			return "", false
		}
		if isSystemFontKeyword(base) && inlineFontLonghandPresent(node) {
			return "", true
		}
		for _, prop := range []struct {
			name     string
			initials []string
		}{
			{"font-variant-ligatures", []string{"normal"}},
			{"font-variant-caps", []string{"normal", "small-caps"}},
			{"font-variant-numeric", []string{"normal"}},
			{"font-variant-east-asian", []string{"normal"}},
			{"font-variant-alternates", []string{"normal"}},
			{"font-variant-position", []string{"normal"}},
			{"font-variant-emoji", []string{"normal"}},
			{"font-size-adjust", []string{"none"}},
			{"font-kerning", []string{"auto"}},
			{"font-feature-settings", []string{"normal"}},
			{"font-variation-settings", []string{"normal"}},
			{"font-optical-sizing", []string{"auto"}},
			{"font-language-override", []string{"normal"}},
		} {
			v := strings.ToLower(strings.TrimSpace(inlineProperty(node, prop.name).value))
			if v == "" {
				continue
			}
			ok := false
			for _, ini := range prop.initials {
				if v == ini {
					ok = true
					break
				}
			}
			if !ok {
				return "", true
			}
		}
		variant := strings.ToLower(strings.TrimSpace(inlineProperty(node, "font-variant").value))
		stretchValue := inlineProperty(node, "font-stretch").value
		stretchKeyword, stretchOK := fontStretchKeywordForShorthand(stretchValue)
		if stretchValue != "" && !stretchOK {
			return "", true
		}
		prefix := ""
		if stretchKeyword != "" {
			prefix = stretchKeyword + " "
		}
		switch variant {
		case "", "normal":
			return prefix + base, true
		case "small-caps":
			if strings.HasPrefix(strings.ToLower(base), "small-caps ") {
				return prefix + base, true
			}
			return prefix + "small-caps " + base, true
		default:
			return "", true
		}
	}
	if name == "font-variant" {
		order := []string{"font-variant-ligatures", "font-variant-caps", "font-variant-alternates", "font-variant-numeric", "font-variant-east-asian", "font-variant-position", "font-variant-emoji"}
		var parts []string
		for _, longhand := range order {
			value := inlineProperty(node, longhand).value
			if value == "" || strings.EqualFold(value, "normal") {
				continue
			}
			parts = append(parts, value)
		}
		if len(parts) > 0 {
			return strings.Join(parts, " "), true
		}
		return "", false
	}
	longhands, ok := inlineShorthandLonghands[name]
	if !ok {
		return "", false
	}
	if stored := inlineProperty(node, name).value; stored != "" {
		return stored, true
	}
	values := make([]string, 4)
	for i, longhand := range longhands {
		values[i] = inlineProperty(node, longhand).value
		if values[i] == "" {
			return "", false
		}
	}
	return collapseInlineBox(values), true
}

func inlineFontLonghandPresent(node *dom.Node) bool {
	for _, decl := range parseInlineStyle(inlineStyleAttributeValue(node)) {
		if isFontLonghandProperty(decl.name) {
			return true
		}
	}
	return false
}

func inlineStylePropertyNames(node *dom.Node) []string {
	names := make([]string, 0)
	seen := make(map[string]bool)
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	for _, decl := range parseInlineStyle(inlineStyleAttributeValue(node)) {
		if decl.name == "font" {
			for _, longhand := range fontLonghandProperties {
				add(longhand)
			}
			continue
		}
		add(decl.name)
	}
	return names
}

func inlineSystemFontLonghandValue(node *dom.Node, name string) (string, bool) {
	if name != "font-variant" && !isFontLonghandProperty(name) {
		return "", false
	}
	if inlineProperty(node, name).value != "" {
		return "", false
	}
	if isSystemFontKeyword(inlineProperty(node, "font").value) {
		return "", true
	}
	return "", false
}

func radiusCornerIndex(name string) (int, bool) {
	switch name {
	case "border-top-left-radius":
		return 0, true
	case "border-top-right-radius":
		return 1, true
	case "border-bottom-right-radius":
		return 2, true
	case "border-bottom-left-radius":
		return 3, true
	}
	return 0, false
}

func expandRadiusGroup(value string) []string {
	tokens := splitInlineStyleTokens(strings.TrimSpace(value))
	switch len(tokens) {
	case 0:
		return []string{"0px", "0px", "0px", "0px"}
	case 1:
		return []string{tokens[0], tokens[0], tokens[0], tokens[0]}
	case 2:
		return []string{tokens[0], tokens[1], tokens[0], tokens[1]}
	case 3:
		return []string{tokens[0], tokens[1], tokens[2], tokens[1]}
	default:
		return []string{tokens[0], tokens[1], tokens[2], tokens[3]}
	}
}

func derivedRadiusValue(node *dom.Node, name string) (string, bool) {
	corner, ok := radiusCornerIndex(name)
	if !ok || node == nil {
		return "", false
	}
	if inlineProperty(node, name).value != "" {
		return "", false
	}
	shorthand := inlineProperty(node, "border-radius").value
	if shorthand == "" {
		return "", false
	}
	horizontal, vertical := shorthand, ""
	if i := strings.Index(shorthand, "/"); i >= 0 {
		horizontal, vertical = strings.TrimSpace(shorthand[:i]), strings.TrimSpace(shorthand[i+1:])
	}
	h := expandRadiusGroup(horizontal)
	v := append([]string(nil), h...)
	if vertical != "" {
		v = expandRadiusGroup(vertical)
	}
	if h[corner] == v[corner] {
		return h[corner], true
	}
	return h[corner] + " " + v[corner], true
}

func updateRadiusCorner(shorthand string, corner int, value string) (string, bool) {
	horizontal, vertical := shorthand, ""
	if i := strings.Index(shorthand, "/"); i >= 0 {
		horizontal, vertical = strings.TrimSpace(shorthand[:i]), strings.TrimSpace(shorthand[i+1:])
	}
	h := expandRadiusGroup(horizontal)
	v := append([]string(nil), h...)
	if vertical != "" {
		v = expandRadiusGroup(vertical)
	}
	parts := splitInlineStyleTokens(strings.TrimSpace(value))
	if len(parts) == 0 {
		return "", false
	}
	h[corner] = parts[0]
	v[corner] = parts[0]
	if len(parts) > 1 {
		v[corner] = parts[1]
	}
	hc := collapseInlineBox(h)
	vc := collapseInlineBox(v)
	if hc == vc {
		return hc, true
	}
	return hc + " / " + vc, true
}

func borderShorthandTokens(value string) (width, style, color string) {
	for _, token := range splitInlineStyleTokens(strings.TrimSpace(value)) {
		lower := strings.ToLower(token)
		switch lower {
		case "none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset":
			style = lower
			continue
		case "thin", "medium", "thick":
			width = lower
			continue
		}
		parsed := css.ParseValue(token)
		if parsed.Type == css.ValueColor {
			if strings.HasPrefix(token, "#") {
				color = jsColorString(parsed.Color)
			} else {
				color = strings.ToLower(token)
			}
			continue
		}
		if parsed.Type == css.ValueLength || parsed.Type == css.ValueNumber || parsed.Type == css.ValueFunc {
			width = token
		}
	}
	return
}

func jsColorString(c css.Color) string {
	if c.A == 255 {
		return "rgb(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ")"
	}
	return "rgba(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ", " + strconv.FormatFloat(float64(c.A)/255, 'f', -1, 64) + ")"
}

func inlineStyleAttributeValue(node *dom.Node) string {
	if node == nil {
		return ""
	}
	value, _ := node.GetAttributeNS("", "style")
	return value
}

func (r *Runtime) styleDeclaration(node *dom.Node) *goja.Object {
	if r.styleObjects == nil {
		r.styleObjects = make(map[*dom.Node]*goja.Object)
	}
	if obj := r.styleObjects[node]; obj != nil {
		return obj
	}
	obj := r.vm.NewDynamicObject(&inlineStyleDeclaration{runtime: r, node: node})
	if r.cssStyleDeclarationProto != nil {
		_ = obj.SetPrototype(r.cssStyleDeclarationProto)
	}
	r.styleObjects[node] = obj
	return obj
}

func normalizeInlineBackgroundClip(text string) string {
	decls := parseInlineStyle(text)
	backgroundIdx, clipIdx := -1, -1
	for i, decl := range decls {
		switch decl.name {
		case "background":
			backgroundIdx = i
		case "background-clip":
			clipIdx = i
		}
	}
	if backgroundIdx >= 0 {
		switch strings.ToLower(strings.TrimSpace(decls[backgroundIdx].value)) {
		case "inherit", "initial", "unset", "revert", "revert-layer":
			for i, decl := range decls {
				if i == backgroundIdx {
					continue
				}
				if strings.HasPrefix(decl.name, "background-") {
					updated := make([]inlineDeclaration, 0, len(decls)-1)
					for j, item := range decls {
						if j == backgroundIdx {
							continue
						}
						updated = append(updated, item)
					}
					parts := make([]string, 0, len(updated))
					for _, item := range updated {
						part := item.name + ": " + item.value
						if item.priority != "" {
							part += " !important"
						}
						parts = append(parts, part+";")
					}
					return strings.Join(parts, " ")
				}
			}
		}
	}
	if backgroundIdx < 0 || clipIdx < 0 {
		return text
	}
	merged, ok := rewriteBackgroundClip(decls[backgroundIdx].value, decls[clipIdx].value)
	if !ok {
		return text
	}
	decls[backgroundIdx].value = merged
	updated := make([]inlineDeclaration, 0, len(decls)-1)
	for i, decl := range decls {
		if i == clipIdx {
			continue
		}
		updated = append(updated, decl)
	}
	parts := make([]string, 0, len(updated))
	for _, decl := range updated {
		part := decl.name + ": " + decl.value
		if decl.priority != "" {
			part += " !important"
		}
		parts = append(parts, part+";")
	}
	return strings.Join(parts, " ")
}

func (r *Runtime) setInlineStyleText(node *dom.Node, value string) {
	if node == nil || !node.Element() {
		return
	}
	value = normalizeInlineBackgroundClip(value)
	value = serializeInlineStyle(value)
	before, had := node.GetAttributeNS("", "style")
	if value == "" {
		if had {
			node.SetAttribute("style", "")
			r.notifyCustomElementAttributeChanged(node, "style", before, true, "", true, "")
			r.notifyMutation()
		}
		return
	}
	if !had || before != value {
		node.SetAttribute("style", value)
		r.notifyCustomElementAttributeChanged(node, "style", before, had, value, true, "")
		r.notifyMutation()
	}
}

func canonicalInlineBorderSpacing(value string) string {
	if value == "" {
		return ""
	}
	fields := strings.Fields(value)
	for i, field := range fields {
		lower := strings.ToLower(field)
		if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(field, ")") {
			continue
		}
		inner := field[len("calc(") : len(field)-1]
		idx := strings.Index(inner, " + ")
		if idx < 0 {
			continue
		}
		left := strings.TrimSpace(inner[:idx])
		right := strings.TrimSpace(inner[idx+3:])
		if !strings.Contains(strings.ToLower(left), "px") || strings.Contains(strings.ToLower(right), "px") {
			continue
		}
		fields[i] = "calc(" + right + " + " + left + ")"
	}
	return strings.Join(fields, " ")
}
