package engine

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func lexModule(source string) ([]moduleToken, error) {
	lexer := moduleLexer{source: source, line: 1}
	tokens, err := lexer.scanCode(false)
	if err != nil {
		return nil, err
	}
	return tokens, nil
}

type moduleLexer struct {
	source string
	index  int
	line   int
}

func (l *moduleLexer) scanCode(stopTemplateExpression bool) ([]moduleToken, error) {
	var tokens []moduleToken
	depth := 0
	for l.index < len(l.source) {
		ch := l.source[l.index]
		if stopTemplateExpression && ch == '}' && depth == 0 {
			return tokens, nil
		}
		if moduleSpace(ch) {
			l.advance(1)
			continue
		}
		if ch == '/' && l.index+1 < len(l.source) && l.source[l.index+1] == '/' {
			l.advance(2)
			for l.index < len(l.source) && l.source[l.index] != '\n' {
				l.advance(1)
			}
			continue
		}
		if ch == '/' && l.index+1 < len(l.source) && l.source[l.index+1] == '*' {
			startLine := l.line
			l.advance(2)
			closed := false
			for l.index < len(l.source) {
				if l.source[l.index] == '*' && l.index+1 < len(l.source) && l.source[l.index+1] == '/' {
					l.advance(2)
					closed = true
					break
				}
				l.advance(1)
			}
			if !closed {
				return nil, fmt.Errorf("line %d: unterminated comment", startLine)
			}
			continue
		}
		start, line := l.index, l.line
		if ch == '\'' || ch == '"' {
			value, err := l.scanString()
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, moduleToken{kind: moduleTokenString, start: start, end: l.index, line: line, value: value})
			continue
		}
		if ch == '`' {
			templateTokens, err := l.scanTemplate()
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, templateTokens...)
			continue
		}
		if ch == '/' && moduleRegexStarts(tokens) && !(l.index+1 < len(l.source) && (l.source[l.index+1] == '/' || l.source[l.index+1] == '*')) {
			if err := l.scanRegex(); err != nil {
				return nil, err
			}
			tokens = append(tokens, moduleToken{kind: moduleTokenRegex, start: start, end: l.index, line: line})
			continue
		}
		r, size := utf8.DecodeRuneInString(l.source[l.index:])
		if r == utf8.RuneError && size == 1 {
			return nil, fmt.Errorf("line %d: invalid UTF-8", line)
		}
		if unicode.IsLetter(r) || r == '_' || r == '$' {
			l.advance(size)
			for l.index < len(l.source) {
				r, size = utf8.DecodeRuneInString(l.source[l.index:])
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '$' {
					break
				}
				l.advance(size)
			}
			tokens = append(tokens, moduleToken{kind: moduleTokenIdentifier, start: start, end: l.index, line: line, value: l.source[start:l.index]})
			continue
		}
		if unicode.IsDigit(r) {
			l.advance(size)
			for l.index < len(l.source) {
				ch := l.source[l.index]
				if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f' || ch >= 'A' && ch <= 'F' || ch == '.' || ch == '_' || ch == 'x' || ch == 'X' || ch == 'o' || ch == 'O' || ch == 'b' || ch == 'B' || ch == 'n' || ch == 'N' || ch == 'e' || ch == 'E' || ch == '+' || ch == '-') {
					break
				}
				l.advance(1)
			}
			tokens = append(tokens, moduleToken{kind: moduleTokenNumber, start: start, end: l.index, line: line})
			continue
		}
		value := l.source[l.index : l.index+1]
		if strings.HasPrefix(l.source[l.index:], "${") {
			value = "${"
		} else {
			for _, punct := range []string{">>>=", "===", "!==", "**=", "&&=", "||=", "??=", "<<=", ">>=", ">>>", "...", "=>", "==", "!=", "<=", ">=", "++", "--", "&&", "||", "??", "?.", "**", "<<", ">>", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^="} {
				if strings.HasPrefix(l.source[l.index:], punct) {
					value = punct
					break
				}
			}
		}
		l.advance(len(value))
		switch value {
		case "(", "[", "{", "${":
			depth++
		case ")", "]", "}":
			depth--
		}
		tokens = append(tokens, moduleToken{kind: moduleTokenPunct, start: start, end: l.index, line: line, value: value})
	}
	if stopTemplateExpression {
		return nil, errors.New("unterminated template expression")
	}
	return tokens, nil
}

func (l *moduleLexer) scanTemplate() ([]moduleToken, error) {
	var tokens []moduleToken
	l.advance(1)
	for {
		start, line := l.index, l.line
		for l.index < len(l.source) {
			ch := l.source[l.index]
			if ch == '\\' {
				l.advance(1)
				if l.index < len(l.source) {
					l.advance(1)
				}
				continue
			}
			if ch == '`' {
				tokens = append(tokens, moduleToken{kind: moduleTokenTemplate, start: start, end: l.index, line: line})
				l.advance(1)
				return tokens, nil
			}
			if ch == '$' && l.index+1 < len(l.source) && l.source[l.index+1] == '{' {
				tokens = append(tokens, moduleToken{kind: moduleTokenTemplate, start: start, end: l.index, line: line})
				l.advance(2)
				tokens = append(tokens, moduleToken{kind: moduleTokenPunct, start: l.index - 2, end: l.index, line: line, value: "${"})
				expression, err := l.scanCode(true)
				if err != nil {
					return nil, err
				}
				if l.index >= len(l.source) || l.source[l.index] != '}' {
					return nil, errors.New("unterminated template expression")
				}
				tokens = append(tokens, expression...)
				closeStart := l.index
				l.advance(1)
				tokens = append(tokens, moduleToken{kind: moduleTokenPunct, start: closeStart, end: l.index, line: l.line, value: "}"})
				break
			}
			l.advance(1)
		}
		if l.index >= len(l.source) && (len(tokens) == 0 || tokens[len(tokens)-1].value != "`") {
			return nil, fmt.Errorf("line %d: unterminated template literal", line)
		}
	}
}

func (l *moduleLexer) scanString() (string, error) {
	startLine := l.line
	quote := l.source[l.index]
	l.advance(1)
	var value strings.Builder
	for l.index < len(l.source) {
		ch := l.source[l.index]
		l.advance(1)
		if ch == quote {
			return value.String(), nil
		}
		if ch == '\n' || ch == '\r' {
			return "", fmt.Errorf("line %d: unterminated string literal", startLine)
		}
		if ch != '\\' {
			value.WriteByte(ch)
			continue
		}
		if l.index >= len(l.source) {
			break
		}
		escaped := l.source[l.index]
		l.advance(1)
		switch escaped {
		case '\n':
		case '\r':
			if l.index < len(l.source) && l.source[l.index] == '\n' {
				l.advance(1)
			}
		case 'n':
			value.WriteByte('\n')
		case 'r':
			value.WriteByte('\r')
		case 't':
			value.WriteByte('\t')
		case 'b':
			value.WriteByte('\b')
		case 'f':
			value.WriteByte('\f')
		case 'v':
			value.WriteByte('\v')
		case '0':
			value.WriteByte(0)
		case 'x':
			r, err := l.scanHex(2)
			if err != nil {
				return "", err
			}
			value.WriteRune(r)
		case 'u':
			if l.index < len(l.source) && l.source[l.index] == '{' {
				l.advance(1)
				start := l.index
				for l.index < len(l.source) && l.source[l.index] != '}' {
					l.advance(1)
				}
				if l.index >= len(l.source) {
					return "", errors.New("unterminated Unicode escape")
				}
				number, err := strconv.ParseUint(l.source[start:l.index], 16, 32)
				if err != nil {
					return "", err
				}
				l.advance(1)
				value.WriteRune(rune(number))
			} else {
				r, err := l.scanHex(4)
				if err != nil {
					return "", err
				}
				value.WriteRune(r)
			}
		default:
			value.WriteByte(escaped)
		}
	}
	return "", fmt.Errorf("line %d: unterminated string literal", startLine)
}

func (l *moduleLexer) scanHex(count int) (rune, error) {
	if l.index+count > len(l.source) {
		return 0, errors.New("incomplete hexadecimal escape")
	}
	number, err := strconv.ParseUint(l.source[l.index:l.index+count], 16, 32)
	if err != nil {
		return 0, err
	}
	l.advance(count)
	return rune(number), nil
}

func (l *moduleLexer) scanRegex() error {
	l.advance(1)
	inClass := false
	for l.index < len(l.source) {
		ch := l.source[l.index]
		l.advance(1)
		if ch == '\\' {
			if l.index < len(l.source) {
				l.advance(1)
			}
			continue
		}
		if ch == '[' {
			inClass = true
			continue
		}
		if ch == ']' {
			inClass = false
			continue
		}
		if ch == '/' && !inClass {
			for l.index < len(l.source) {
				r, size := utf8.DecodeRuneInString(l.source[l.index:])
				if !unicode.IsLetter(r) {
					break
				}
				l.advance(size)
			}
			return nil
		}
		if ch == '\n' || ch == '\r' {
			return errors.New("unterminated regular expression")
		}
	}
	return errors.New("unterminated regular expression")
}

func moduleRegexStarts(tokens []moduleToken) bool {
	if len(tokens) == 0 {
		return true
	}
	previous := tokens[len(tokens)-1]
	if previous.kind == moduleTokenIdentifier {
		switch previous.value {
		case "return", "throw", "case", "delete", "void", "typeof", "new", "in", "of", "instanceof", "yield", "await", "else", "do":
			return true
		}
		return false
	}
	if previous.kind == moduleTokenString || previous.kind == moduleTokenNumber || previous.kind == moduleTokenTemplate || previous.kind == moduleTokenRegex {
		return false
	}
	switch previous.value {
	case ")", "]", "}", "++", "--":
		return false
	}
	return true
}

func moduleSpace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' || ch == '\v'
}

func (l *moduleLexer) advance(count int) {
	for i := 0; i < count && l.index < len(l.source); i++ {
		if l.source[l.index] == '\n' {
			l.line++
		}
		l.index++
	}
}
