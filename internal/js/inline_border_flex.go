package js

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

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
	wrapSeen := ""
	balance := false
	for _, field := range splitInlineStyleTokens(strings.ToLower(strings.TrimSpace(value))) {
		switch field {
		case "row", "row-reverse", "column", "column-reverse":
			direction = field
		case "nowrap", "wrap", "wrap-reverse":
			wrapSeen = field
		case "balance":
			balance = true
		}
	}
	if balance {
		if wrapSeen == "wrap-reverse" {
			wrap = "wrap-reverse balance"
		} else {
			wrap = "balance"
		}
	} else if wrapSeen != "" {
		wrap = wrapSeen
	}
	return
}

func derivedFlexValue(node *dom.Node, name string) (string, bool) {
	if inlineProperty(node, name).value != "" {
		return "", false
	}
	if name == "flex-flow" {
		dir := inlineProperty(node, "flex-direction")
		wrap := inlineProperty(node, "flex-wrap")
		if dir.value != "" && wrap.value != "" && dir.priority == wrap.priority && !isCSSWideKeyword(dir.value) && !isCSSWideKeyword(wrap.value) {
			return strings.TrimSpace(dir.value) + " " + strings.TrimSpace(wrap.value), true
		}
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
