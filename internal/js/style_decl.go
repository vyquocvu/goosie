package js

import (
	"strconv"
	"strings"
	"unicode"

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
	for _, unit := range []string{"%", "px", "em", "rem", "vw", "vh", "ex", "ch", "cm", "mm", "in", "pt", "pc", "fr"} {
		if strings.Contains(lower, unit) {
			return true
		}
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
		if parsed.Type == css.ValueFunc && !flexCalcHasUnit(token) && strings.HasPrefix(strings.ToLower(token), "calc(") {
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

func inlineShorthandValue(node *dom.Node, name string) (string, bool) {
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
		variant := strings.ToLower(strings.TrimSpace(inlineProperty(node, "font-variant").value))
		switch variant {
		case "", "normal":
			return base, true
		case "small-caps":
			if strings.HasPrefix(strings.ToLower(base), "small-caps ") {
				return base, true
			}
			return "small-caps " + base, true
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

func splitBorderImageParts(value string) []string {
	var out []string
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(value); i++ {
		c := value[i]
		if quote != 0 {
			if c == quote && (i == 0 || value[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				out = append(out, strings.TrimSpace(value[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(value[start:]))
	return out
}

func parseBorderImageShorthandParts(value string) (source, sliceValue, widthValue, outsetValue, repeatValue string) {
	source, sliceValue, widthValue, outsetValue, repeatValue = "none", "100%", "1", "0", "stretch"
	parts := splitBorderImageParts(value)
	var slices []string
	var repeats []string
	fill := false
	for _, token := range splitInlineStyleTokens(strings.TrimSpace(parts[0])) {
		lower := strings.ToLower(token)
		switch lower {
		case "none":
			source = "none"
			continue
		case "stretch", "repeat", "round", "space":
			repeats = append(repeats, lower)
			continue
		case "fill":
			fill = true
			continue
		}
		if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") || strings.Contains(lower, "gradient(") {
			source = token
			continue
		}
		slices = append(slices, token)
	}
	if len(slices) > 0 {
		sliceValue = strings.Join(slices, " ")
		if fill {
			sliceValue += " fill"
		}
	}
	if len(repeats) > 0 {
		repeatValue = strings.Join(repeats, " ")
	}
	if len(parts) > 1 && strings.TrimSpace(parts[1]) != "" {
		widthValue = strings.TrimSpace(parts[1])
	}
	if len(parts) > 2 && strings.TrimSpace(parts[2]) != "" {
		outsetValue = strings.TrimSpace(parts[2])
	}
	return
}

func borderShorthandsForClear(name string) []string {
	if strings.HasPrefix(name, "border-image-") {
		return []string{"border-image", "border"}
	}
	switch name {
	case "border-top", "border-right", "border-bottom", "border-left",
		"border-width", "border-style", "border-color":
		return []string{"border"}
	case "flex-direction", "flex-wrap":
		return []string{"flex-flow"}
	}
	for _, side := range []string{"top", "right", "bottom", "left"} {
		for _, part := range []string{"width", "style", "color"} {
			if name == "border-"+side+"-"+part {
				return []string{"border-" + side, "border"}
			}
		}
	}
	return nil
}

func flexFlowParts(value string) (direction, wrap string) {
	direction, wrap = "row", "nowrap"
	for _, field := range splitInlineStyleTokens(strings.ToLower(strings.TrimSpace(value))) {
		switch field {
		case "row", "row-reverse", "column", "column-reverse":
			direction = field
		case "nowrap", "wrap", "wrap-reverse":
			wrap = field
		}
	}
	return
}

func derivedFlexValue(node *dom.Node, name string) (string, bool) {
	if inlineProperty(node, name).value != "" {
		return "", false
	}
	if name != "flex-direction" && name != "flex-wrap" {
		return "", false
	}
	source := inlineProperty(node, "flex-flow").value
	if source == "" {
		return "", false
	}
	direction, wrap := flexFlowParts(source)
	if name == "flex-direction" {
		return direction, true
	}
	return wrap, true
}

func borderSidePartIndex(name string) (string, string, int, bool) {
	for side, index := range map[string]int{"top": 0, "right": 1, "bottom": 2, "left": 3} {
		for _, part := range []string{"width", "style", "color"} {
			if name == "border-"+side+"-"+part {
				return side, part, index, true
			}
		}
	}
	return "", "", 0, false
}

func borderGroupTokens(value string) ([]string, bool) {
	tokens := splitInlineStyleTokens(strings.TrimSpace(value))
	switch len(tokens) {
	case 1:
		return []string{tokens[0], tokens[0], tokens[0], tokens[0]}, true
	case 2:
		return []string{tokens[0], tokens[1], tokens[0], tokens[1]}, true
	case 3:
		return []string{tokens[0], tokens[1], tokens[2], tokens[1]}, true
	case 4:
		return tokens, true
	}
	return nil, false
}

func updateBorderGroupValue(value string, index int, token string) (string, bool) {
	values, ok := borderGroupTokens(value)
	if !ok || index < 0 || index >= len(values) {
		return "", false
	}
	values[index] = token
	return collapseInlineBox(values), true
}

func derivedBorderValue(node *dom.Node, name string) (string, bool) {
	if inlineProperty(node, name).value != "" {
		return "", false
	}
	sides := map[string]string{"top": "border-top", "right": "border-right", "bottom": "border-bottom", "left": "border-left"}
	for side, shorthand := range sides {
		for _, longhand := range []string{"border-" + side + "-width", "border-" + side + "-style", "border-" + side + "-color"} {
			if name != longhand {
				continue
			}
			source := inlineProperty(node, shorthand).value
			if source == "" {
				source = inlineProperty(node, "border").value
			}
			if source == "" {
				if _, part, index, ok := borderSidePartIndex(name); ok {
					if groupValue := inlineProperty(node, "border-"+part).value; groupValue != "" {
						if values, ok := borderGroupTokens(groupValue); ok {
							return values[index], true
						}
					}
				}
				return "", false
			}
			width, style, color := borderShorthandTokens(source)
			if width == "" {
				width = "medium"
			}
			if style == "" {
				style = "none"
			}
			if color == "" {
				color = "currentcolor"
			}
			switch name[len(name)-5:] {
			case "width":
				return width, true
			case "style":
				return style, true
			case "color":
				return color, true
			}
		}
	}
	switch name {
	case "border-width", "border-style", "border-color":
		source := inlineProperty(node, "border").value
		if source == "" {
			return "", false
		}
		width, style, color := borderShorthandTokens(source)
		if width == "" {
			width = "medium"
		}
		if style == "" {
			style = "none"
		}
		if color == "" {
			color = "currentcolor"
		}
		switch name {
		case "border-width":
			return width, true
		case "border-style":
			return style, true
		default:
			return color, true
		}
	case "border-image":
		if inlineProperty(node, "border").value != "" {
			return "none", true
		}
	case "border-image-source", "border-image-slice", "border-image-width", "border-image-outset", "border-image-repeat":
		imageSource := inlineProperty(node, "border-image").value
		if imageSource == "" {
			if inlineProperty(node, "border").value == "" {
				return "", false
			}
			imageSource = "none"
		}
		source, sliceValue, widthValue, outsetValue, repeatValue := parseBorderImageShorthandParts(imageSource)
		switch name {
		case "border-image-source":
			return source, true
		case "border-image-slice":
			return sliceValue, true
		case "border-image-width":
			return widthValue, true
		case "border-image-outset":
			return outsetValue, true
		default:
			return repeatValue, true
		}
	}
	return "", false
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
	before, had := node.GetAttribute("style"), node.HasAttribute("style")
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

type inlineStyleDeclaration struct {
	runtime *Runtime
	node    *dom.Node
}

func (s *inlineStyleDeclaration) Get(key string) goja.Value {
	if s == nil || s.runtime == nil || s.runtime.vm == nil || s.node == nil {
		return nil
	}
	if isJSIntrinsicKey(key) {
		return nil
	}
	switch key {
	case "cssText":
		return s.runtime.vm.ToValue(serializeInlineStyle(s.node.GetAttribute("style")))
	case "length":
		return s.runtime.vm.ToValue(len(parseInlineStyle(s.node.GetAttribute("style"))))
	case "parentRule":
		return goja.Null()
	case "item":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			i, err := strconv.Atoi(call.Arguments[0].String())
			decls := parseInlineStyle(s.node.GetAttribute("style"))
			if err != nil || i < 0 || i >= len(decls) {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue(decls[i].name)
		})
	case "getPropertyValue":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			name := normalizeInlineProperty(call.Arguments[0].String())
			if value, ok := inlineShorthandValue(s.node, name); ok {
				return s.runtime.vm.ToValue(value)
			}
			if value, ok := derivedBorderValue(s.node, name); ok {
				return s.runtime.vm.ToValue(value)
			}
			if value, ok := derivedFlexValue(s.node, name); ok {
				return s.runtime.vm.ToValue(value)
			}
			if value, ok := derivedRadiusValue(s.node, name); ok {
				return s.runtime.vm.ToValue(value)
			}
			return s.runtime.vm.ToValue(inlineProperty(s.node, name).value)
		})
	case "getPropertyPriority":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue(inlineProperty(s.node, call.Arguments[0].String()).priority)
		})
	case "setProperty":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 2 {
				return goja.Undefined()
			}
			priority := ""
			if len(call.Arguments) > 2 {
				priority = call.Arguments[2].String()
			}
			s.setProperty(call.Arguments[0].String(), call.Arguments[1].String(), priority)
			return goja.Undefined()
		})
	case "removeProperty":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			name := normalizeInlineProperty(call.Arguments[0].String())
			previous := inlineProperty(s.node, name).value
			s.replaceProperty(name, "", "", true)
			return s.runtime.vm.ToValue(previous)
		})
	}
	if i, err := strconv.Atoi(key); err == nil {
		decls := parseInlineStyle(s.node.GetAttribute("style"))
		if i >= 0 && i < len(decls) {
			return s.runtime.vm.ToValue(decls[i].name)
		}
		return nil
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return nil
	}
	if value, ok := inlineShorthandValue(s.node, name); ok {
		return s.runtime.vm.ToValue(value)
	}
	if value, ok := derivedBorderValue(s.node, name); ok {
		return s.runtime.vm.ToValue(value)
	}
	if value, ok := derivedFlexValue(s.node, name); ok {
		return s.runtime.vm.ToValue(value)
	}
	if value, ok := derivedRadiusValue(s.node, name); ok {
		return s.runtime.vm.ToValue(value)
	}
	return s.runtime.vm.ToValue(inlineProperty(s.node, name).value)
}

func (s *inlineStyleDeclaration) Set(key string, value goja.Value) bool {
	if s == nil || s.runtime == nil || s.node == nil || value == nil {
		return false
	}
	text := value.String()
	if key == "cssText" {
		s.runtime.setInlineStyleText(s.node, text)
		return true
	}
	if key == "length" || key == "item" || key == "getPropertyValue" || key == "getPropertyPriority" || key == "setProperty" || key == "removeProperty" || key == "parentRule" {
		return false
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return false
	}
	if name == "list-style" && text != "" && !s.runtime.acceptsCSSOMDeclaration(name, text) {
		return true
	}
	if longhands, values, ok := expandInlineShorthand(name, text); ok {
		s.setProperty(name, "", "")
		for i, longhand := range longhands {
			s.setProperty(longhand, values[i], "")
		}
		return true
	}
	s.setProperty(name, text, "")
	return true
}

func (s *inlineStyleDeclaration) Has(key string) bool {
	switch key {
	case "cssText", "length", "item", "getPropertyValue", "getPropertyPriority", "setProperty", "removeProperty", "parentRule":
		return true
	}
	if i, err := strconv.Atoi(key); err == nil {
		return i >= 0 && i < len(parseInlineStyle(s.node.GetAttribute("style")))
	}
	return idlCSSPropertyName(key) != ""
}

func (s *inlineStyleDeclaration) Delete(key string) bool {
	if key == "cssText" || key == "length" {
		return false
	}
	if i, err := strconv.Atoi(key); err == nil {
		decls := parseInlineStyle(s.node.GetAttribute("style"))
		if i >= 0 && i < len(decls) {
			s.replaceProperty(decls[i].name, "", "", true)
		}
		return true
	}
	name := idlCSSPropertyName(key)
	if name != "" {
		s.replaceProperty(name, "", "", true)
	}
	return true
}

func (s *inlineStyleDeclaration) Keys() []string {
	decls := parseInlineStyle(s.node.GetAttribute("style"))
	keys := make([]string, len(decls))
	for i := range decls {
		keys[i] = strconv.Itoa(i)
	}
	return keys
}

func (s *inlineStyleDeclaration) setProperty(name, value, priority string) {
	name = normalizeInlineProperty(name)
	priority = strings.ToLower(strings.TrimSpace(priority))
	if name == "" || priority != "" && priority != "important" {
		return
	}
	value = strings.TrimSpace(value)
	if i := strings.LastIndex(value, "!"); i >= 0 && strings.EqualFold(strings.TrimSpace(value[i:]), "!important") {
		value = strings.TrimSpace(value[:i])
		priority = "important"
	}
	if value != "" {
		canonical, ok := s.runtime.canonicalCSSOMDeclaration(name, value)
		if !ok {
			return
		}
		value = canonical
	}
	for _, shorthand := range borderShorthandsForClear(name) {
		s.replaceProperty(shorthand, "", "", true)
	}
	if name == "background-clip" {
		if background := inlineProperty(s.node, "background").value; background != "" {
			if merged, ok := rewriteBackgroundClip(background, value); ok {
				s.replaceProperty("background-clip", "", "", true)
				s.replaceProperty("background", merged, priority, merged == "")
				return
			}
		}
	}
	if longhands, values, ok := expandInlineShorthand(name, value); ok {
		s.replaceProperty(name, "", "", true)
		for i, longhand := range longhands {
			s.replaceProperty(longhand, values[i], priority, values[i] == "")
		}
		return
	}
	if longhands, ok := inlineShorthandLonghands[name]; ok && value != "" {
		for _, longhand := range longhands {
			s.replaceProperty(longhand, "", "", true)
			if side, _, _, ok := borderSidePartIndex(longhand); ok {
				s.replaceProperty("border-"+side, "", "", true)
			}
		}
		if name == "border-color" {
			if tokens, ok := borderGroupTokens(value); ok {
				for i, token := range tokens {
					if canonical, ok := s.runtime.canonicalCSSOMDeclaration("border-top-color", token); ok {
						tokens[i] = canonical
					}
				}
				s.replaceProperty(name, collapseInlineBox(tokens), priority, false)
				return
			}
		}
	}
	if _, part, index, ok := borderSidePartIndex(name); ok && value == "" {
		group := "border-" + part
		groupDecl := inlineProperty(s.node, group)
		if groupDecl.value != "" {
			if values, ok := borderGroupTokens(groupDecl.value); ok {
				s.replaceProperty(group, "", "", true)
				for i, longhand := range inlineShorthandLonghands[group] {
					if i != index {
						s.replaceProperty(longhand, values[i], groupDecl.priority, false)
					}
				}
				return
			}
		}
	}
	if _, part, index, ok := borderSidePartIndex(name); ok && value != "" {
		group := "border-" + part
		if groupValue := inlineProperty(s.node, group).value; groupValue != "" {
			if updated, ok := updateBorderGroupValue(groupValue, index, value); ok {
				s.replaceProperty(group, updated, priority, false)
				return
			}
		}
	}
	if corner, ok := radiusCornerIndex(name); ok {
		if shorthand := inlineProperty(s.node, "border-radius").value; shorthand != "" {
			if updated, ok := updateRadiusCorner(shorthand, corner, value); ok {
				s.replaceProperty(name, "", "", true)
				s.replaceProperty("border-radius", updated, priority, false)
				return
			}
		}
	}
	s.replaceProperty(name, value, priority, value == "")
}

func (s *inlineStyleDeclaration) replaceProperty(name, value, priority string, remove bool) {
	decls := parseInlineStyle(s.node.GetAttribute("style"))
	updated := make([]inlineDeclaration, 0, len(decls)+1)
	inserted := false
	for _, decl := range decls {
		if sameInlineProperty(decl.name, name) {
			if !remove && !inserted {
				updated = append(updated, inlineDeclaration{name: name, value: value, priority: priority})
				inserted = true
			}
			continue
		}
		updated = append(updated, decl)
	}
	if !remove && !inserted {
		updated = append(updated, inlineDeclaration{name: name, value: value, priority: priority})
	}
	parts := make([]string, 0, len(updated))
	for _, decl := range updated {
		part := decl.name + ": " + decl.value
		if decl.priority != "" {
			part += " !important"
		}
		parts = append(parts, part)
	}
	s.runtime.setInlineStyleText(s.node, strings.Join(parts, "; ")+";")
}

func parseInlineStyle(text string) []inlineDeclaration {
	var decls []inlineDeclaration
	for _, part := range splitInlineDeclarations(text) {
		colon := topLevelColon(part)
		if colon < 0 {
			continue
		}
		name := normalizeInlineProperty(strings.TrimSpace(part[:colon]))
		value := strings.TrimSpace(part[colon+1:])
		if name == "" || value == "" {
			continue
		}
		priority := ""
		if i := strings.LastIndex(value, "!"); i >= 0 && strings.EqualFold(strings.TrimSpace(value[i:]), "!important") {
			value = strings.TrimSpace(value[:i])
			priority = "important"
		}
		if !validInlineStyleValue(name, value) {
			continue
		}
		decls = append(decls, inlineDeclaration{name: name, value: value, priority: priority})
	}
	return decls
}

func isInlineSystemColor(value string) bool {
	switch value {
	case "activetext", "buttonborder", "buttonface", "buttontext", "canvas", "canvastext",
		"field", "fieldtext", "graytext", "highlight", "highlighttext", "linktext",
		"mark", "marktext", "visitedtext", "selecteditem", "selecteditemtext",
		"accentcolor", "accentcolortext":
		return true
	}
	return false
}

func validInlineStyleValue(name, value string) bool {
	if value == "" || strings.HasPrefix(value, ":") {
		return false
	}
	if strings.HasPrefix(name, "--") {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "inherit", "initial", "unset", "revert", "revert-layer", "currentcolor":
		return true
	}
	if name == "color" || (strings.HasSuffix(name, "-color") && name != "border-color") {
		lowerValue := strings.ToLower(strings.TrimSpace(value))
		if isInlineSystemColor(lowerValue) {
			return true
		}
		if strings.HasPrefix(lowerValue, "alpha(") || strings.HasPrefix(lowerValue, "color-layers(") || strings.HasPrefix(lowerValue, "color-mix(") || strings.HasPrefix(lowerValue, "color(") || strings.Contains(lowerValue, "contrast-color(") || (strings.Contains(lowerValue, "from ") && strings.HasSuffix(lowerValue, ")")) {
			return true
		}
		_, ok := css.ParseColor(value)
		return ok
	}
	return true
}

func serializeInlineStyle(text string) string {
	decls := parseInlineStyle(text)
	parts := make([]string, 0, len(decls))
	for _, decl := range decls {
		part := decl.name + ": " + decl.value
		if decl.priority != "" {
			part += " !important"
		}
		parts = append(parts, part+";")
	}
	return strings.Join(parts, " ")
}

func splitInlineDeclarations(text string) []string {
	parts := make([]string, 0, 4)
	start, depth := 0, 0
	var quote rune
	for i, r := range text {
		if quote != 0 {
			if r == quote && (i == 0 || text[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				parts = append(parts, text[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, text[start:])
}

func topLevelColon(text string) int {
	depth := 0
	var quote rune
	for i, r := range text {
		if quote != 0 {
			if r == quote && (i == 0 || text[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func inlineProperty(node *dom.Node, name string) inlineDeclaration {
	name = normalizeInlineProperty(name)
	decls := parseInlineStyle(node.GetAttribute("style"))
	for i := len(decls) - 1; i >= 0; i-- {
		if sameInlineProperty(decls[i].name, name) {
			return decls[i]
		}
	}
	return inlineDeclaration{name: name}
}

func normalizeInlineProperty(name string) string {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "--") {
		return name
	}
	lower := strings.ToLower(name)
	if lower == "font-stretch" {
		return "font-width"
	}
	if lower == "-webkit-border-radius" {
		return "border-radius"
	}
	if lower == "-webkit-filter" || lower == "webkit-filter" {
		return "filter"
	}
	for _, corner := range []string{"top-left", "top-right", "bottom-right", "bottom-left"} {
		if lower == "-webkit-border-"+corner+"-radius" {
			return "border-" + corner + "-radius"
		}
	}
	return lower
}

func sameInlineProperty(a, b string) bool {
	if strings.HasPrefix(a, "--") || strings.HasPrefix(b, "--") {
		return a == b
	}
	return strings.EqualFold(a, b)
}

func isJSIntrinsicKey(key string) bool {
	switch key {
	case "constructor", "hasOwnProperty", "isPrototypeOf", "propertyIsEnumerable",
		"toLocaleString", "toString", "valueOf", "__defineGetter__", "__defineSetter__",
		"__lookupGetter__", "__lookupSetter__", "__proto__":
		return true
	}
	return false
}

func idlCSSPropertyName(key string) string {
	if key == "cssFloat" {
		return "float"
	}
	return cssNameFromJS(key)
}

func cssNameFromJS(name string) string {
	if name == "" {
		return ""
	}
	if strings.HasPrefix(name, "--") || strings.ContainsRune(name, '-') {
		return normalizeInlineProperty(name)
	}
	var b strings.Builder
	for _, r := range name {
		if unicode.IsUpper(r) {
			b.WriteByte('-')
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return normalizeInlineProperty(b.String())
}

type ruleStyleDeclaration struct {
	runtime     *Runtime
	ruleWrapper *goja.Object
}

func (s *ruleStyleDeclaration) declarations() []css.Declaration {
	if s == nil || s.runtime == nil {
		return nil
	}
	info, ok := s.runtime.cssRuleWrappers[s.ruleWrapper]
	if !ok {
		return nil
	}
	rule, ok := info.rule()
	if !ok {
		return nil
	}
	return rule.Declarations
}

func (s *ruleStyleDeclaration) store(decls []css.Declaration) {
	if s == nil || s.runtime == nil {
		return
	}
	info, ok := s.runtime.cssRuleWrappers[s.ruleWrapper]
	if !ok {
		return
	}
	rule, ok := info.rule()
	if !ok {
		return
	}
	replacement := cssRuleSelectorText(rule) + " { " + cssRuleDeclarationText(decls) + " }"
	text, ok := mutateCSSOMRuleText(info.view.effective, info.index, replacement, false)
	if !ok {
		return
	}
	s.runtime.admitCSSOMText(text)
	info.view.effective = text
	info.view.parsed[info.index].Declarations = decls
	s.runtime.notifyCSSOMChange(info.view)
}

func ruleDeclarationListFromText(text string) []css.Declaration {
	parsed := css.Parse("s{" + text + "}")
	if len(parsed.Rules) == 0 {
		return nil
	}
	return parsed.Rules[0].Declarations
}

func ruleStyleArgumentText(value goja.Value) string {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return ""
	}
	return value.String()
}

func (s *ruleStyleDeclaration) mutateSet(rawName, value, priority string) {
	name := cssNameFromJS(rawName)
	if name == "" {
		return
	}
	value = strings.TrimSpace(value)
	important := strings.EqualFold(strings.TrimSpace(priority), "important")
	if i := strings.LastIndex(value, "!"); i >= 0 && strings.EqualFold(strings.TrimSpace(value[i:]), "!important") {
		value = strings.TrimSpace(value[:i])
		important = true
	}
	if value == "" {
		s.mutateRemove(name)
		return
	}
	decls := s.declarations()
	out := make([]css.Declaration, 0, len(decls)+1)
	replaced := false
	for _, declaration := range decls {
		if sameInlineProperty(declaration.Property, name) {
			if !replaced {
				out = append(out, css.Declaration{Property: name, Value: value, Important: important})
				replaced = true
			}
			continue
		}
		out = append(out, declaration)
	}
	if !replaced {
		out = append(out, css.Declaration{Property: name, Value: value, Important: important})
	}
	s.store(out)
}

func (s *ruleStyleDeclaration) mutateRemove(rawName string) string {
	name := cssNameFromJS(rawName)
	if name == "" {
		return ""
	}
	decls := s.declarations()
	previous := ""
	out := make([]css.Declaration, 0, len(decls))
	removed := false
	for _, declaration := range decls {
		if sameInlineProperty(declaration.Property, name) {
			previous = serializeDeclarationValue(declaration.Property, declaration.Value)
			removed = true
			continue
		}
		out = append(out, declaration)
	}
	if removed {
		s.store(out)
	}
	return previous
}

func ruleDeclarationValue(decls []css.Declaration, name string) (css.Declaration, bool) {
	name = normalizeInlineProperty(name)
	for i := len(decls) - 1; i >= 0; i-- {
		if sameInlineProperty(decls[i].Property, name) {
			return decls[i], true
		}
	}
	return css.Declaration{}, false
}

func (s *ruleStyleDeclaration) Get(key string) goja.Value {
	if s == nil || s.runtime == nil || s.runtime.vm == nil {
		return nil
	}
	decls := s.declarations()
	switch key {
	case "cssText":
		return s.runtime.vm.ToValue(cssRuleDeclarationText(decls))
	case "length":
		return s.runtime.vm.ToValue(len(decls))
	case "parentRule":
		if s.ruleWrapper != nil {
			return s.ruleWrapper
		}
		return goja.Null()
	case "item":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			i, err := strconv.Atoi(call.Arguments[0].String())
			if err != nil || i < 0 || i >= len(decls) {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue(decls[i].Property)
		})
	case "getPropertyValue":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			decl, ok := ruleDeclarationValue(decls, call.Arguments[0].String())
			if !ok {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue(serializeDeclarationValue(decl.Property, decl.Value))
		})
	case "getPropertyPriority":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			decl, ok := ruleDeclarationValue(decls, call.Arguments[0].String())
			if !ok || !decl.Important {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue("important")
		})
	case "setProperty":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 2 {
				return goja.Undefined()
			}
			priority := ""
			if len(call.Arguments) > 2 {
				priority = ruleStyleArgumentText(call.Arguments[2])
			}
			s.mutateSet(ruleStyleArgumentText(call.Arguments[0]), ruleStyleArgumentText(call.Arguments[1]), priority)
			return goja.Undefined()
		})
	case "removeProperty":
		return s.runtime.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return s.runtime.vm.ToValue("")
			}
			return s.runtime.vm.ToValue(s.mutateRemove(ruleStyleArgumentText(call.Arguments[0])))
		})
	}
	if i, err := strconv.Atoi(key); err == nil {
		if i >= 0 && i < len(decls) {
			return s.runtime.vm.ToValue(decls[i].Property)
		}
		return nil
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return nil
	}
	decl, ok := ruleDeclarationValue(decls, name)
	if !ok {
		return nil
	}
	return s.runtime.vm.ToValue(serializeDeclarationValue(decl.Property, decl.Value))
}

func (s *ruleStyleDeclaration) Set(key string, value goja.Value) bool {
	if s == nil || s.runtime == nil || value == nil {
		return false
	}
	switch key {
	case "length", "item", "getPropertyValue", "getPropertyPriority", "setProperty", "removeProperty", "parentRule":
		return false
	}
	text := value.String()
	if key == "cssText" {
		s.store(ruleDeclarationListFromText(text))
		return true
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return false
	}
	s.mutateSet(name, text, "")
	return true
}

func (s *ruleStyleDeclaration) Has(key string) bool {
	switch key {
	case "cssText", "length", "item", "getPropertyValue", "getPropertyPriority", "setProperty", "removeProperty", "parentRule":
		return true
	}
	if i, err := strconv.Atoi(key); err == nil {
		return i >= 0 && i < len(s.declarations())
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return false
	}
	_, ok := ruleDeclarationValue(s.declarations(), name)
	return ok
}

func (s *ruleStyleDeclaration) Delete(key string) bool {
	if key == "cssText" || key == "length" {
		return false
	}
	if i, err := strconv.Atoi(key); err == nil {
		decls := s.declarations()
		if i < 0 || i >= len(decls) {
			return false
		}
		out := make([]css.Declaration, 0, len(decls)-1)
		out = append(out, decls[:i]...)
		out = append(out, decls[i+1:]...)
		s.store(out)
		return true
	}
	name := idlCSSPropertyName(key)
	if name == "" {
		return false
	}
	before := len(s.declarations())
	s.mutateRemove(name)
	return len(s.declarations()) < before
}

func (s *ruleStyleDeclaration) Keys() []string {
	decls := s.declarations()
	keys := make([]string, len(decls))
	for i := range decls {
		keys[i] = strconv.Itoa(i)
	}
	return keys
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
