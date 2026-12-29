package style

import (
	"reflect"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func parseInlineDeclaration(s string) css.Declaration {
	colonIdx := strings.Index(s, ":")
	if colonIdx < 0 {
		return css.Declaration{}
	}
	prop := strings.TrimSpace(s[:colonIdx])
	val := strings.TrimSpace(s[colonIdx+1:])
	important := false
	if strings.Contains(val, "!") {
		if idx := strings.Index(strings.ToLower(val), "!important"); idx >= 0 {
			important = true
			val = strings.TrimSpace(val[:idx])
		}
	}
	if !strings.HasPrefix(prop, "--") {
		prop = strings.ToLower(prop)
	}
	return css.Declaration{
		Property:  prop,
		Value:     val,
		Parsed:    css.ParseValue(val),
		Important: important,
	}
}

func parseInlineDeclarations(s string) []css.Declaration {
	var decls []css.Declaration
	for _, part := range css.SplitDeclarations(s) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		decls = append(decls, parseInlineDeclaration(css.StripComments(part)))
	}
	return decls
}

type specificity struct {
	a, b, c int
	inline  bool
}

func resolveSignLengthExpression(token string, fontSize float32) (float32, bool) {
	lower := strings.ToLower(token)
	si := strings.Index(lower, "+ (sign(")
	if si < 0 {
		return 0, false
	}
	left := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token[:si]), "calc("))
	condStart := si + len("+ (sign(")
	condEnd := strings.Index(lower[condStart:], ")")
	if condEnd < 0 {
		return 0, false
	}
	cond := strings.ReplaceAll(token[condStart:condStart+condEnd], "cqw", "px")
	rest := token[condStart+condEnd+1:]
	star := strings.Index(rest, "*")
	if star < 0 {
		return 0, false
	}
	mult := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(rest[star+1:]), ")"))
	parse := func(v string) (float32, bool) {
		v = strings.TrimSpace(strings.ToLower(v))
		v = strings.TrimSuffix(v, "px")
		f, err := strconv.ParseFloat(v, 32)
		return float32(f), err == nil
	}
	a, okA := parse(left)
	b, okB := parse(mult)
	cv, okC := css.EvalCalc("calc("+cond+")", fontSize, 0, 0)
	if !okA || !okB || !okC {
		return 0, false
	}
	if cv < 0 {
		return a - b, true
	}
	return a + b, true
}
func computedHasLengthUnitOutsideSign(token string) bool {
	lower := strings.ToLower(token)
	var b strings.Builder
	for i := 0; i < len(lower); {
		idx := strings.Index(lower[i:], "sign(")
		if idx < 0 {
			b.WriteString(lower[i:])
			break
		}
		idx += i
		b.WriteString(lower[i:idx])
		depth := 0
		j := idx + len("sign(")
		for j < len(lower) {
			if lower[j] == '(' {
				depth++
			} else if lower[j] == ')' {
				if depth == 0 {
					j++
					break
				}
				depth--
			}
			j++
		}
		i = j
	}
	return computedHasLengthUnit(b.String())
}

func computedHasLengthUnit(token string) bool {
	lower := strings.ToLower(token)
	for _, unit := range []string{"px", "em", "rem", "ch", "ex", "vw", "vh", "vmin", "vmax", "cm", "mm", "in", "pt", "pc", "cqw", "cqh", "cqi", "cqb"} {
		if strings.Contains(lower, unit) {
			return true
		}
	}
	return false
}

func resolveComputedCalcTokens(value string, fontSize float32, asLength bool) string {
	value = strings.TrimSpace(strings.TrimRight(value, ";"))
	var tokensBuf [8]string
	tokens := splitTopLevelSpaceBuf(value, tokensBuf[:0])
	for i, token := range tokens {
		token = strings.TrimSpace(strings.TrimRight(token, ";"))
		tokens[i] = token
		if !strings.HasPrefix(strings.ToLower(token), "calc(") {
			continue
		}
		evalToken := token
		if asLength && strings.Contains(token, "%") && computedHasLengthUnitOutsideSign(token) {
			continue
		}
		percentMode := strings.Contains(token, "%")
		if percentMode {
			evalToken = strings.ReplaceAll(token, "%", "")
		}
		resolved, ok := resolveSignLengthExpression(token, fontSize)
		if !ok {
			resolved, ok = css.EvalCalc(evalToken, fontSize, 0, 0)
		}
		if !ok {
			continue
		}
		if resolved < 0 {
			resolved = 0
		}
		text := strconv.FormatFloat(float64(resolved), 'f', -1, 32)
		switch {
		case percentMode:
			tokens[i] = text + "%"
		case asLength && computedHasLengthUnitOutsideSign(token):
			tokens[i] = text + "px"
		default:
			tokens[i] = text
		}
	}
	return strings.Join(tokens, " ")
}

func acceptedFirstLineFontSize(v css.Value) bool {
	switch v.Type {
	case css.ValueKeyword:
		switch v.Str {
		case "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "smaller", "larger":
			return true
		}
	case css.ValueLength, css.ValuePercentage, css.ValueFunc:
		return v.Num >= 0
	case css.ValueNumber:
		return v.Num == 0
	}
	return false
}

func acceptedFirstLineFontWeight(v css.Value) bool {
	if v.Type == css.ValueNumber {
		return v.Num >= 1 && v.Num <= 1000
	}
	if v.Type != css.ValueKeyword {
		return false
	}
	switch v.Str {
	case "normal", "bold", "bolder", "lighter":
		return true
	}
	return false
}

func acceptedFirstLineFontStyle(v css.Value) bool {
	if v.Type != css.ValueKeyword {
		return false
	}
	switch v.Str {
	case "normal", "italic", "oblique":
		return true
	}
	return false
}

func acceptedFirstLineLineHeight(v css.Value) bool {
	switch v.Type {
	case css.ValueLength, css.ValuePercentage, css.ValueNumber, css.ValueFunc:
		return true
	case css.ValueKeyword:
		return v.Str == "normal"
	}
	return false
}

func acceptedFirstLineSpacing(v css.Value) bool {
	switch v.Type {
	case css.ValueLength, css.ValuePercentage, css.ValueFunc:
		return true
	case css.ValueNumber:
		return v.Num == 0
	case css.ValueKeyword:
		return v.Str == "normal"
	}
	return false
}

func DeclarationChanges(prop, value string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	value = strings.TrimSpace(value)
	if prop == "" || value == "" {
		return false
	}
	base := DefaultStyle()
	test := DefaultStyle()
	applyProperty(&test, prop, value, css.ParseValue(value), base.FontSize, &CustomFonts{})
	return !computedStyleEqual(&base, &test)
}

func computedStyleEqual(a, b *ComputedStyle) bool {
	left := *a
	right := *b
	left.Custom = nil
	right.Custom = nil
	left.Starting = nil
	right.Starting = nil
	var lr, rr RareStyle
	if left.Rare != nil {
		lr = *left.Rare
		left.Rare = nil
	}
	if right.Rare != nil {
		rr = *right.Rare
		right.Rare = nil
	}
	if !reflect.DeepEqual(lr, rr) {
		return false
	}
	return reflect.DeepEqual(left, right)
}
