// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package parser

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

const (
	charIDStart = 1 << iota
	charIDPart
	charDigit
	// charBlank is an ASCII white space that is not a line terminator.
	charBlank
	// charLine is an ASCII line terminator.
	charLine
	// charMaybeSkip is a byte that can start a comment or a non-ASCII white space or line terminator.
	charMaybeSkip
	// charQuote is a quote or a backslash.
	charQuote

	charSkip = charBlank | charLine | charMaybeSkip
	// charStringStop is a byte that ends a run of plain characters of a string literal.
	charStringStop = charLine | charQuote
)

var charClass = func() (t [256]uint8) {
	for c := 'a'; c <= 'z'; c++ {
		t[c] = charIDStart | charIDPart
		t[c-'a'+'A'] = charIDStart | charIDPart
	}
	t['$'] = charIDStart | charIDPart
	t['_'] = charIDStart | charIDPart
	for c := '0'; c <= '9'; c++ {
		t[c] = charIDPart | charDigit
	}
	for _, c := range " \t\v\f" {
		t[c] = charBlank
	}
	t['\n'] = charLine
	t['\r'] = charLine
	for _, c := range "/<-" {
		t[c] = charMaybeSkip
	}
	for c := utf8.RuneSelf; c < len(t); c++ {
		t[c] = charMaybeSkip
	}
	for _, c := range "\"'\\" {
		t[c] = charQuote
	}
	return
}()

func isIDStartRune(r rune) bool {
	if r < utf8.RuneSelf {
		return charClass[r]&charIDStart != 0
	}
	return regexp.IsIDStart(r)
}

func isIDPartRune(r rune) bool {
	if r < utf8.RuneSelf {
		return charClass[r]&charIDPart != 0
	}
	if r == 0x200c || r == 0x200d {
		return true
	}
	return regexp.IsIDContinue(r)
}

func isIdentifierName(s string, opts *Options) bool {
	if s == "" {
		return false
	}
	var poller poll.Poller
	if opts != nil {
		poller = opts.Poll
	}
	var lastPoll int
	for i, r := range s {
		if poller != nil && i-lastPoll >= pollBytes {
			poller.Poll()
			lastPoll = i
		}
		if i == 0 && !isIDStartRune(r) || i > 0 && !isIDPartRune(r) {
			return false
		}
	}
	return true
}

func isSpaceRune(r rune) bool {
	return r == 0xa0 || r == 0x1680 || r >= 0x2000 && r <= 0x200a || r == 0x202f || r == 0x205f || r == 0x3000 || r == 0xfeff
}

func hexValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// appendWTF8 appends the code point or surrogate code unit r to buf in WTF-8,
// combining a low surrogate with a high surrogate that ends buf.
func appendWTF8(buf []byte, r rune) []byte {
	if r < 0xd800 || r > 0xdfff {
		return utf8.AppendRune(buf, r)
	}
	if n := len(buf); r >= 0xdc00 && n >= 3 && buf[n-3] == 0xed && buf[n-2] >= 0xa0 && buf[n-2] <= 0xaf {
		hi := 0xd000 | rune(buf[n-2]&0x3f)<<6 | rune(buf[n-1]&0x3f)
		return utf8.AppendRune(buf[:n-3], 0x10000+(hi-0xd800)<<10+(r-0xdc00))
	}
	return append(buf, 0xed, 0x80|byte(r>>6)&0x3f, 0x80|byte(r)&0x3f)
}

// hasLoneSurrogate reports whether the WTF-8 string s contains a surrogate.
func (p *parser) hasLoneSurrogate(s string) bool {
	lastPoll := 0
	for i := 0; i+1 < len(s); i++ {
		if i-lastPoll >= pollBytes {
			p.poll()
			lastPoll = i
		}
		if s[i] == 0xed && s[i+1] >= 0xa0 {
			return true
		}
	}
	return false
}

// next advances to the next token.
func (p *parser) next() {
	p.prevEnd = p.t.end
	p.tokens++
	if p.tokens >= pollTokens {
		p.tokens = 0
		if p.opts.Poll != nil {
			p.opts.Poll.Poll()
		}
	}
	p.scan()
}

// skipLine returns the offset of the first line terminator at or after pos.
func (p *parser) skipLine(pos int) int {
	src := p.src
	lastPoll := pos
	for pos < len(src) {
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		c := src[pos]
		if c == '\n' || c == '\r' {
			break
		}
		if c == 0xe2 && pos+2 < len(src) && src[pos+1] == 0x80 && (src[pos+2] == 0xa8 || src[pos+2] == 0xa9) {
			break
		}
		pos++
	}
	return pos
}

func (p *parser) scanBlockComment(start int, nl bool) (int, bool) {
	src := p.src
	if p.opts.Poll == nil || len(src)-(start+2) <= pollBytes {
		end := strings.Index(src[start+2:], "*/")
		if end < 0 {
			p.fail(start, "unterminated comment")
		}
		body := src[start+2 : start+2+end]
		if !nl && (strings.ContainsAny(body, "\n\r") || strings.Contains(body, "\u2028") || strings.Contains(body, "\u2029")) {
			nl = true
		}
		return start + end + 4, nl
	}
	i := start + 2
	for i < len(src) {
		if i > start+2 {
			p.poll()
		}
		end := i + min(pollBytes, len(src)-i)
		// Include 1 extra byte so a "*/" straddling the chunk boundary is found.
		searchEnd := min(end+1, len(src))
		if j := strings.Index(src[i:searchEnd], "*/"); j >= 0 {
			if !nl {
				body := src[i : i+j]
				if strings.ContainsAny(body, "\n\r") || strings.Contains(body, "\u2028") || strings.Contains(body, "\u2029") {
					nl = true
				}
			}
			return i + j + 2, nl
		}
		if !nl {
			// Include 2 extra bytes so U+2028 or U+2029 straddling the boundary is found.
			chunk := src[i : end+min(2, len(src)-end)]
			if strings.ContainsAny(chunk, "\n\r") || strings.Contains(chunk, "\u2028") || strings.Contains(chunk, "\u2029") {
				nl = true
			}
		}
		i = end
	}
	p.fail(start, "unterminated comment")
	return 0, false
}

func (p *parser) appendString(buf []byte, s string) []byte {
	if p.opts.Poll == nil || len(s) <= pollBytes {
		return append(buf, s...)
	}
	for i := 0; i < len(s); {
		if i > 0 {
			p.poll()
		}
		end := i + min(pollBytes, len(s)-i)
		buf = append(buf, s[i:end]...)
		i = end
	}
	return buf
}

func (p *parser) stripUnderscores(s string) string {
	if p.opts.Poll == nil || len(s) <= pollBytes {
		return strings.ReplaceAll(s, "_", "")
	}
	var b strings.Builder
	b.Grow(pollBytes)
	start := 0
	var lastPoll int
	for i := 0; i < len(s); i++ {
		if i-lastPoll >= pollBytes {
			p.poll()
			if i > start {
				b.WriteString(s[start:i])
				start = i
			}
			lastPoll = i
		}
		if s[i] == '_' {
			if i > start {
				b.WriteString(s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		b.WriteString(s[start:])
	}
	return b.String()
}

func (p *parser) scan() {
	src := p.src
	pos := p.pos
	nl := p.t.end == 0
	t := &p.t
	lastPoll := pos

skip:
	for pos < len(src) {
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		c := src[pos]
		class := charClass[c]
		if class&charSkip == 0 {
			break
		}
		if class&charBlank != 0 {
			pos++
			continue
		}
		if class&charLine != 0 {
			nl = true
			pos++
			continue
		}
		switch c {
		case '/':
			if pos+1 >= len(src) {
				break skip
			}
			switch src[pos+1] {
			case '/':
				pos = p.skipLine(pos + 2)
				lastPoll = pos
			case '*':
				pos, nl = p.scanBlockComment(pos, nl)
				lastPoll = pos
			default:
				break skip
			}
		case '<':
			if p.propertyNameOnly && strings.HasPrefix(src[pos:], "<!--") {
				p.fail(pos, "HTML comment in property name")
			}
			if p.module || !strings.HasPrefix(src[pos:], "<!--") {
				break skip
			}
			pos = p.skipLine(pos + 4)
			lastPoll = pos
		case '-':
			if p.propertyNameOnly && nl && strings.HasPrefix(src[pos:], "-->") {
				p.fail(pos, "HTML comment in property name")
			}
			if p.module || !nl || !strings.HasPrefix(src[pos:], "-->") {
				break skip
			}
			pos = p.skipLine(pos + 3)
			lastPoll = pos
		default:
			r, size := utf8.DecodeRuneInString(src[pos:])
			switch {
			case r == 0x2028 || r == 0x2029:
				nl = true
			case isSpaceRune(r):
			default:
				break skip
			}
			pos += size
		}
	}

	t.nl = nl
	t.esc = false
	t.octal = false
	t.start = int32(pos)
	if pos >= len(src) {
		t.kind = tEOF
		t.end = int32(pos)
		p.pos = pos
		return
	}

	c := src[pos]
	if charClass[c]&charIDStart != 0 {
		end := pos + 1
		idLastPoll := pos
		for end < len(src) && charClass[src[end]]&charIDPart != 0 {
			if end-idLastPoll >= pollBytes {
				p.poll()
				if end-pos > maxTokenBytes {
					p.fail(pos, "identifier is too long")
				}
				idLastPoll = end
			}
			end++
		}
		if end-pos > maxTokenBytes {
			p.fail(pos, "identifier is too long")
		}
		if end >= len(src) || src[end] != '\\' && src[end] < utf8.RuneSelf {
			name := src[pos:end]
			t.str = name
			t.end = int32(end)
			p.pos = end
			t.kind = tIdent
			if len(name) >= 2 && len(name) <= 10 {
				t.kind = keywordKind(name)
			}
			return
		}
	}
	var c1, c2 byte
	if pos+1 < len(src) {
		c1 = src[pos+1]
	}
	if pos+2 < len(src) {
		c2 = src[pos+2]
	}
	kind := tEOF
	n := 1
	switch c {
	case '{':
		kind = tLBrace
	case '}':
		kind = tRBrace
	case '(':
		kind = tLParen
	case ')':
		kind = tRParen
	case '[':
		kind = tLBrack
	case ']':
		kind = tRBrack
	case ';':
		kind = tSemi
	case ',':
		kind = tComma
	case ':':
		kind = tColon
	case '~':
		kind = tTilde
	case '@':
		kind = tAt
	case '.':
		switch {
		case c1 >= '0' && c1 <= '9':
			p.scanNumber(pos)
			return
		case c1 == '.' && c2 == '.':
			kind, n = tEllipsis, 3
		default:
			kind = tDot
		}
	case '?':
		switch {
		case c1 == '?' && c2 == '=':
			kind, n = tCoalesceAssign, 3
		case c1 == '?':
			kind, n = tCoalesce, 2
		case c1 == '.' && !(c2 >= '0' && c2 <= '9'):
			kind, n = tQuestionDot, 2
		default:
			kind = tQuestion
		}
	case '=':
		switch {
		case c1 == '=' && c2 == '=':
			kind, n = tStrictEq, 3
		case c1 == '=':
			kind, n = tEq, 2
		case c1 == '>':
			kind, n = tArrow, 2
		default:
			kind = tAssign
		}
	case '!':
		switch {
		case c1 == '=' && c2 == '=':
			kind, n = tStrictNe, 3
		case c1 == '=':
			kind, n = tNe, 2
		default:
			kind = tNot
		}
	case '+':
		switch c1 {
		case '+':
			kind, n = tInc, 2
		case '=':
			kind, n = tAddAssign, 2
		default:
			kind = tAdd
		}
	case '-':
		switch c1 {
		case '-':
			kind, n = tDec, 2
		case '=':
			kind, n = tSubAssign, 2
		default:
			kind = tSub
		}
	case '*':
		switch {
		case c1 == '*' && c2 == '=':
			kind, n = tExpAssign, 3
		case c1 == '*':
			kind, n = tExp, 2
		case c1 == '=':
			kind, n = tMulAssign, 2
		default:
			kind = tMul
		}
	case '/':
		if c1 == '=' {
			kind, n = tDivAssign, 2
		} else {
			kind = tDiv
		}
	case '%':
		if c1 == '=' {
			kind, n = tModAssign, 2
		} else {
			kind = tMod
		}
	case '<':
		switch {
		case c1 == '<' && c2 == '=':
			kind, n = tShlAssign, 3
		case c1 == '<':
			kind, n = tShl, 2
		case c1 == '=':
			kind, n = tLe, 2
		default:
			kind = tLt
		}
	case '>':
		switch {
		case c1 == '>' && c2 == '>':
			if len(src)-pos > 3 && src[pos+3] == '=' {
				kind, n = tUShrAssign, 4
			} else {
				kind, n = tUShr, 3
			}
		case c1 == '>' && c2 == '=':
			kind, n = tShrAssign, 3
		case c1 == '>':
			kind, n = tShr, 2
		case c1 == '=':
			kind, n = tGe, 2
		default:
			kind = tGt
		}
	case '&':
		switch {
		case c1 == '&' && c2 == '=':
			kind, n = tAndAssign, 3
		case c1 == '&':
			kind, n = tAnd, 2
		case c1 == '=':
			kind, n = tBitAndAssign, 2
		default:
			kind = tBitAnd
		}
	case '|':
		switch {
		case c1 == '|' && c2 == '=':
			kind, n = tOrAssign, 3
		case c1 == '|':
			kind, n = tOr, 2
		case c1 == '=':
			kind, n = tBitOrAssign, 2
		default:
			kind = tBitOr
		}
	case '^':
		if c1 == '=' {
			kind, n = tBitXorAssign, 2
		} else {
			kind = tBitXor
		}
	case '"', '\'':
		p.scanString(pos, c)
		return
	case '`':
		p.pos = pos + 1
		p.scanTemplate(pos)
		return
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		p.scanNumber(pos)
		return
	case '#':
		if pos+1 >= len(src) {
			p.fail(pos, "unexpected character '#'")
		}
		if r, _ := utf8.DecodeRuneInString(src[pos+1:]); !isIDStartRune(r) && r != '\\' {
			p.fail(pos, "unexpected character '#'")
		}
		name, _ := p.scanIdentName(pos + 1)
		if len(name) > maxTokenBytes-1 {
			p.fail(pos, "identifier is too long")
		}
		t.kind = tPrivateName
		t.str = name
		t.end = int32(p.pos)
		return
	default:
		if c >= utf8.RuneSelf {
			if r, _ := utf8.DecodeRuneInString(src[pos:]); !isIDStartRune(r) {
				p.fail(pos, "unexpected character "+strconv.QuoteRune(r))
			}
		} else if charClass[c]&charIDStart == 0 && c != '\\' {
			p.fail(pos, "unexpected character "+strconv.QuoteRune(rune(c)))
		}
		name, esc := p.scanIdentName(pos)
		t.str = name
		t.esc = esc
		t.end = int32(p.pos)
		t.kind = tIdent
		if len(name) >= 2 && len(name) <= 10 {
			if k := keywordKind(name); k != tIdent {
				if esc {
					k = tEscKeyword
				}
				t.kind = k
			}
		}
		return
	}
	t.kind = kind
	p.pos = pos + n
	t.end = int32(p.pos)
}

// maxTokenBytes is the maximum byte length of a decoded string literal,
// template span, or identifier name. Overridden in tests.
var maxTokenBytes = limits.MaxStringLength

// scanIdentName scans an IdentifierName starting at start, whose first character is
// known to be an identifier start or a backslash, and sets p.pos to its end.
func (p *parser) scanIdentName(start int) (name string, esc bool) {
	src := p.src
	pos := start
	lastPoll := pos
	for pos < len(src) && charClass[src[pos]]&charIDPart != 0 {
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		pos++
		if pos-start > maxTokenBytes {
			p.fail(start, "identifier is too long")
		}
	}
	if pos >= len(src) || (src[pos] != '\\' && src[pos] < utf8.RuneSelf) {
		p.pos = pos
		return src[start:pos], false
	}

	var buf []byte
	for pos < len(src) {
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		c := src[pos]
		if c < utf8.RuneSelf {
			if charClass[c]&charIDPart != 0 {
				if esc {
					buf = append(buf, c)
					if len(buf) > maxTokenBytes {
						p.fail(start, "identifier is too long")
					}
				} else if pos+1-start > maxTokenBytes {
					p.fail(start, "identifier is too long")
				}
				pos++
				continue
			}
			if c != '\\' {
				break
			}
			if !esc {
				esc = true
				if pos-start <= pollBytes {
					buf = append(make([]byte, 0, pos-start+16), src[start:pos]...)
				} else {
					buf = p.appendString(nil, src[start:pos])
				}
			}
			escStart := pos
			if pos+1 >= len(src) || src[pos+1] != 'u' {
				p.fail(pos, "invalid Unicode escape in identifier")
			}
			p.pos = pos + 2
			r, ok := p.scanUnicodeEscape()
			if !ok {
				p.fail(escStart, "invalid Unicode escape in identifier")
			}
			if len(buf) == 0 && !isIDStartRune(r) || len(buf) > 0 && !isIDPartRune(r) {
				p.fail(escStart, "invalid Unicode escape in identifier")
			}
			buf = utf8.AppendRune(buf, r)
			if len(buf) > maxTokenBytes {
				p.fail(start, "identifier is too long")
			}
			pos = p.pos
			continue
		}
		r, size := utf8.DecodeRuneInString(src[pos:])
		if pos == start {
			if !isIDStartRune(r) {
				break
			}
		} else if !isIDPartRune(r) {
			break
		}
		if esc {
			buf = append(buf, src[pos:pos+size]...)
			if len(buf) > maxTokenBytes {
				p.fail(start, "identifier is too long")
			}
		} else if pos+size-start > maxTokenBytes {
			p.fail(start, "identifier is too long")
		}
		pos += size
	}
	p.pos = pos
	if esc {
		if len(buf) > pollBytes {
			p.poll()
		}
		return string(buf), true
	}
	return src[start:pos], false
}

// scanUnicodeEscape scans the part of a Unicode escape after "\u" at p.pos.
// On failure p.pos is unchanged.
func (p *parser) scanUnicodeEscape() (rune, bool) {
	src := p.src
	pos := p.pos
	if pos < len(src) && src[pos] == '{' {
		pos++
		var r rune
		digits := 0
		for pos < len(src) {
			if digits > 0 && digits%pollBytes == 0 {
				p.poll()
			}
			v := hexValue(src[pos])
			if v < 0 {
				break
			}
			r = r<<4 | rune(v)
			if r > 0x10ffff {
				return 0, false
			}
			digits++
			pos++
		}
		if digits == 0 || pos >= len(src) || src[pos] != '}' {
			return 0, false
		}
		p.pos = pos + 1
		return r, true
	}
	if len(src)-pos < 4 {
		return 0, false
	}
	var r rune
	for i := range 4 {
		v := hexValue(src[pos+i])
		if v < 0 {
			return 0, false
		}
		r = r<<4 | rune(v)
	}
	p.pos = pos + 4
	return r, true
}

// scanDigits scans decimal digits with numeric separators and returns the end offset.
func (p *parser) scanDigits(pos int, sep *bool) int {
	src := p.src
	begin := pos
	lastPoll := pos
	for pos < len(src) {
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		c := src[pos]
		if c >= '0' && c <= '9' {
			pos++
			continue
		}
		if c != '_' {
			break
		}
		if pos == begin || src[pos-1] == '_' || pos+1 >= len(src) || charClass[src[pos+1]]&charDigit == 0 {
			p.fail(pos, "numeric separator is not allowed here")
		}
		*sep = true
		pos++
	}
	return pos
}

func (p *parser) finishNumber(pos int) {
	src := p.src
	if pos < len(src) {
		c := src[pos]
		bad := c == '\\' || charClass[c]&charIDPart != 0
		if c >= utf8.RuneSelf {
			r, _ := utf8.DecodeRuneInString(src[pos:])
			bad = isIDStartRune(r)
		}
		if bad {
			p.fail(pos, "identifier starts immediately after numeric literal")
		}
	}
	p.pos = pos
	p.t.end = int32(pos)
}

func (p *parser) scanNumber(start int) {
	src := p.src
	t := &p.t
	t.kind = tNumber
	pos := start
	var sep bool
	var float bool

	if src[pos] == '0' && pos+1 < len(src) {
		switch c := src[pos+1]; {
		case c == 'x' || c == 'X':
			p.scanRadix(start, 16)
			return
		case c == 'o' || c == 'O':
			p.scanRadix(start, 8)
			return
		case c == 'b' || c == 'B':
			p.scanRadix(start, 2)
			return
		case c == '_':
			p.fail(pos+1, "numeric separator is not allowed here")
		case c >= '0' && c <= '9':
			t.octal = true
			octal := true
			lastPoll := pos
			for pos < len(src) && charClass[src[pos]]&charDigit != 0 {
				if pos-lastPoll >= pollBytes {
					p.poll()
					lastPoll = pos
				}
				if src[pos] >= '8' {
					octal = false
				}
				pos++
			}
			if octal {
				t.num, _ = numconv.ParseRadixDigits(p.opts.Poll, src[start:pos], 8)
				p.finishNumber(pos)
				return
			}
			if pos < len(src) && src[pos] == '_' {
				p.fail(pos, "numeric separator is not allowed here")
			}
		}
	}

	if pos >= len(src) || src[pos] != '.' {
		pos = p.scanDigits(pos, &sep)
	}
	if !t.octal && pos < len(src) && src[pos] == 'n' {
		t.kind = tBigInt
		digits := src[start:pos]
		if sep {
			digits = p.stripUnderscores(digits)
		}
		if numconv.BigIntDigitsTooLarge(p.opts.Poll, digits, 10) {
			p.fail(start, "maximum BigInt size exceeded")
		}
		t.str = digits
		t.radix = 10
		p.finishNumber(pos + 1)
		return
	}
	if pos < len(src) && src[pos] == '.' {
		float = true
		pos++
		if pos < len(src) && src[pos] == '_' {
			p.fail(pos, "numeric separator is not allowed here")
		}
		pos = p.scanDigits(pos, &sep)
	}
	if pos < len(src) && (src[pos] == 'e' || src[pos] == 'E') {
		float = true
		pos++
		if pos < len(src) && (src[pos] == '+' || src[pos] == '-') {
			pos++
		}
		if pos >= len(src) || charClass[src[pos]]&charDigit == 0 {
			p.fail(pos, "invalid numeric literal")
		}
		pos = p.scanDigits(pos, &sep)
	}

	text := src[start:pos]
	if !float && !sep && len(text) <= 15 {
		var v uint64
		for i := 0; i < len(text); i++ {
			v = v*10 + uint64(text[i]-'0')
		}
		t.num = float64(v)
	} else {
		if sep {
			text = p.stripUnderscores(text)
		}
		t.num = numconv.ParseDecimal(p.opts.Poll, text)
	}
	p.finishNumber(pos)
}

func (p *parser) scanRadix(start int, base int) {
	src := p.src
	t := &p.t
	pos := start + 2
	begin := pos
	var sep bool
	lastPoll := pos
	for pos < len(src) {
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		c := src[pos]
		if v := hexValue(c); v >= 0 && v < base {
			pos++
			continue
		}
		if c != '_' {
			break
		}
		if pos == begin || src[pos-1] == '_' || pos+1 >= len(src) {
			p.fail(pos, "numeric separator is not allowed here")
		}
		if v := hexValue(src[pos+1]); v < 0 || v >= base {
			p.fail(pos, "numeric separator is not allowed here")
		}
		sep = true
		pos++
	}
	if pos == begin {
		p.fail(pos, "invalid numeric literal")
	}
	digits := src[begin:pos]
	if sep {
		digits = p.stripUnderscores(digits)
	}
	if pos < len(src) && src[pos] == 'n' {
		if numconv.BigIntDigitsTooLarge(p.opts.Poll, digits, base) {
			p.fail(start, "maximum BigInt size exceeded")
		}
		t.kind = tBigInt
		t.str = digits
		t.radix = uint8(base)
		p.finishNumber(pos + 1)
		return
	}
	bits := 4
	switch base {
	case 8:
		bits = 3
	case 2:
		bits = 1
	}
	if len(digits) <= 64/bits {
		var v uint64
		for i := 0; i < len(digits); i++ {
			v = v<<bits | uint64(hexValue(digits[i]))
		}
		t.num = float64(v)
	} else {
		t.num, _ = numconv.ParseRadixDigits(p.opts.Poll, digits, base)
	}
	p.finishNumber(pos)
}

func literalText(s string) string {
	if len(s) == 0 {
		return ""
	}
	return s
}

func (p *parser) scanString(start int, quote byte) {
	src := p.src
	t := &p.t
	t.kind = tString
	pos := start + 1
	lastPoll := pos
	for pos < len(src) {
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		c := src[pos]
		if charClass[c]&charStringStop == 0 {
			pos++
			continue
		}
		if c == quote {
			if pos-(start+1) > maxTokenBytes {
				p.fail(start, "string literal is too long")
			}
			t.str = literalText(src[start+1 : pos])
			p.pos = pos + 1
			t.end = int32(p.pos)
			return
		}
		if c != '"' && c != '\'' {
			break
		}
		pos++
		if pos-(start+1) > maxTokenBytes+2 {
			p.fail(start, "string literal is too long")
		}
	}

	if pos-(start+1) > maxTokenBytes+2 {
		p.fail(start, "string literal is too long")
	}
	buf := p.appendString(p.stringBuf[:0], src[start+1:pos])
	lastPoll = pos
	for {
		if pos >= len(src) {
			p.fail(start, "unterminated string literal")
		}
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		c := src[pos]
		switch c {
		case quote:
			if len(buf) > maxTokenBytes {
				p.fail(start, "string literal is too long")
			}
			if len(buf) > pollBytes {
				p.poll()
			}
			t.str = string(buf)
			p.stringBuf = buf[:0]
			p.pos = pos + 1
			t.end = int32(p.pos)
			return
		case '\\':
			p.pos = pos + 1
			var st escStatus
			buf, st = p.scanEscape(buf, false)
			if st == escOctal {
				t.octal = true
			}
			pos = p.pos
		case '\n', '\r':
			p.fail(start, "unterminated string literal")
		case 0xed:
			buf, pos = appendSourceByte(buf, src, pos)
		default:
			limit := lastPoll + min(pollBytes, len(src)-lastPoll)
			end := pos + 1
			for end < limit && charClass[src[end]]&charStringStop == 0 && src[end] != 0xed {
				end++
			}
			buf = append(buf, src[pos:end]...)
			pos = end
		}
		if len(buf) > maxTokenBytes+2 {
			p.fail(start, "string literal is too long")
		}
	}
}

// appendSourceByte appends the source byte at pos to buf and returns the offset of the next byte.
// A lone low surrogate in the source is combined with a high surrogate that ends buf.
func appendSourceByte(buf []byte, src string, pos int) ([]byte, int) {
	if src[pos] == 0xed && src[pos+1] >= 0xb0 {
		r, size := wtf8.DecodeRune(wtf8.String(src[pos:]))
		return appendWTF8(buf, r), pos + size
	}
	return append(buf, src[pos]), pos + 1
}

type escStatus uint8

const (
	escOK escStatus = iota
	// escOctal is a legacy octal escape or \8 or \9.
	escOctal
	// escInvalid is an escape that is invalid, which only a template reports this way.
	escInvalid
)

// scanEscape scans an escape sequence whose backslash precedes p.pos and appends its value to buf.
// An invalid escape is an error unless template is set.
func (p *parser) scanEscape(buf []byte, template bool) ([]byte, escStatus) {
	src := p.src
	pos := p.pos
	if pos >= len(src) {
		p.fail(pos, "unterminated string literal")
	}
	c := src[pos]
	p.pos = pos + 1
	switch c {
	case 'n':
		return append(buf, '\n'), escOK
	case 't':
		return append(buf, '\t'), escOK
	case 'r':
		return append(buf, '\r'), escOK
	case 'b':
		return append(buf, '\b'), escOK
	case 'v':
		return append(buf, '\v'), escOK
	case 'f':
		return append(buf, '\f'), escOK
	case '\r':
		if p.pos < len(src) && src[p.pos] == '\n' {
			p.pos++
		}
		return buf, escOK
	case '\n':
		return buf, escOK
	case 'x':
		if pos+2 < len(src) {
			h, l := hexValue(src[pos+1]), hexValue(src[pos+2])
			if h >= 0 && l >= 0 {
				p.pos = pos + 3
				return utf8.AppendRune(buf, rune(h<<4|l)), escOK
			}
		}
		if template {
			return buf, escInvalid
		}
		p.fail(pos-1, "invalid hexadecimal escape sequence")
	case 'u':
		r, ok := p.scanUnicodeEscape()
		if ok {
			return appendWTF8(buf, r), escOK
		}
		if template {
			return buf, escInvalid
		}
		p.fail(pos-1, "invalid Unicode escape sequence")
	case '0', '1', '2', '3', '4', '5', '6', '7':
		var next byte
		if pos+1 < len(src) {
			next = src[pos+1]
		}
		if c == '0' && (next < '0' || next > '9') {
			return append(buf, 0), escOK
		}
		if template {
			return buf, escInvalid
		}
		v := rune(c - '0')
		for i := 0; i < 2 && (c < '4' || i < 1) && p.pos < len(src) && src[p.pos] >= '0' && src[p.pos] <= '7'; i++ {
			v = v*8 + rune(src[p.pos]-'0')
			p.pos++
		}
		return utf8.AppendRune(buf, v), escOctal
	case '8', '9':
		if template {
			return buf, escInvalid
		}
		return append(buf, c), escOctal
	}
	if c < utf8.RuneSelf {
		return append(buf, c), escOK
	}
	r, size := wtf8.DecodeRune(wtf8.String(src[pos:]))
	p.pos = pos + size
	if r == 0x2028 || r == 0x2029 {
		return buf, escOK
	}
	return appendWTF8(buf, r), escOK
}

// scanTemplate scans template characters from p.pos up to the end of the template or the next substitution.
// tokStart is the offset of the token, which is a backquote or a closing brace.
func (p *parser) scanTemplate(tokStart int) {
	src := p.src
	t := &p.t
	t.kind = tTemplate
	t.start = int32(tokStart)
	t.cooked = true
	t.tail = false
	contentStart := p.pos
	pos := contentStart
	var contentEnd int

	// plain reports that the content so far is its own cooked and raw value.
	plain := true
	var buf []byte
	var hasCR bool
	lastPoll := pos
	for {
		if pos >= len(src) {
			p.fail(tokStart, "unterminated template literal")
		}
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		c := src[pos]
		if c == '`' {
			t.tail = true
			contentEnd = pos
			pos++
			break
		}
		if c == '$' && pos+1 < len(src) && src[pos+1] == '{' {
			contentEnd = pos
			pos += 2
			break
		}
		if c != '\\' && c != '\r' {
			if plain {
				pos++
				if pos-contentStart > maxTokenBytes {
					p.fail(tokStart, "template literal is too long")
				}
			} else {
				if t.cooked {
					buf, pos = appendSourceByte(buf, src, pos)
					if len(buf) > maxTokenBytes+2 {
						p.fail(tokStart, "template literal is too long")
					}
				} else {
					pos++
				}
			}
			continue
		}
		if plain {
			plain = false
			if pos-contentStart <= pollBytes {
				buf = append(make([]byte, 0, pos-contentStart+16), src[contentStart:pos]...)
			} else {
				buf = p.appendString(nil, src[contentStart:pos])
			}
		}
		if c == '\r' {
			hasCR = true
			if t.cooked {
				buf = append(buf, '\n')
				if len(buf) > maxTokenBytes+2 {
					p.fail(tokStart, "template literal is too long")
				}
			}
			pos++
			if pos < len(src) && src[pos] == '\n' {
				pos++
			}
			continue
		}
		p.pos = pos + 1
		if p.pos >= len(src) {
			p.fail(tokStart, "unterminated template literal")
		}
		if src[p.pos] == '\r' {
			hasCR = true
		}
		var st escStatus
		if t.cooked {
			buf, st = p.scanEscape(buf, true)
			if st != escOK {
				t.cooked = false
			} else if len(buf) > maxTokenBytes+2 {
				p.fail(tokStart, "template literal is too long")
			}
		} else {
			_, _ = p.scanEscape(nil, true)
		}
		pos = p.pos
	}

	raw := literalText(src[contentStart:contentEnd])
	if hasCR {
		raw = p.normalizeTemplateRaw(tokStart, raw)
	} else if len(raw) > maxTokenBytes {
		p.fail(tokStart, "template literal is too long")
	}
	t.raw = raw
	switch {
	case plain:
		t.str = raw
	case t.cooked:
		if len(buf) > maxTokenBytes {
			p.fail(tokStart, "template literal is too long")
		}
		if len(buf) > pollBytes {
			p.poll()
		}
		t.str = string(buf)
	default:
		t.str = ""
	}
	p.pos = pos
	t.end = int32(pos)
}

func (p *parser) normalizeTemplateRaw(tokStart int, s string) string {
	var b strings.Builder
	b.Grow(min(len(s), pollBytes))
	start := 0
	var lastPoll int
	for i := 0; i < len(s); i++ {
		if i-lastPoll >= pollBytes {
			p.poll()
			if i > start {
				b.WriteString(s[start:i])
				start = i
			}
			if b.Len() > maxTokenBytes {
				p.fail(tokStart, "template literal is too long")
			}
			lastPoll = i
		}
		if s[i] == '\r' {
			if i > start {
				b.WriteString(s[start:i])
			}
			b.WriteByte('\n')
			if b.Len() > maxTokenBytes {
				p.fail(tokStart, "template literal is too long")
			}
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			start = i + 1
		}
	}
	if start < len(s) {
		b.WriteString(s[start:])
	}
	if b.Len() > maxTokenBytes {
		p.fail(tokStart, "template literal is too long")
	}
	return b.String()
}

// rescanTemplateContinuation replaces the current '}' token with the template token that starts there.
func (p *parser) rescanTemplateContinuation() {
	p.pos = int(p.t.start) + 1
	p.scanTemplate(int(p.t.start))
}

// rescanRegExp replaces the current '/' or '/=' token with the regular expression literal that starts there.
func (p *parser) rescanRegExp() {
	src := p.src
	start := int(p.t.start)
	pos := start + 1
	var inClass bool
	lastPoll := pos
	for {
		if pos >= len(src) {
			p.fail(start, "unterminated regular expression literal")
		}
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		c := src[pos]
		if c == '\\' {
			pos++
			if pos >= len(src) {
				p.fail(start, "unterminated regular expression literal")
			}
			c = src[pos]
		} else if c == '[' {
			inClass = true
		} else if c == ']' {
			inClass = false
		} else if c == '/' && !inClass {
			break
		}
		if c == '\n' || c == '\r' || c == 0xe2 && pos+2 < len(src) && src[pos+1] == 0x80 && (src[pos+2] == 0xa8 || src[pos+2] == 0xa9) {
			p.fail(start, "unterminated regular expression literal")
		}
		pos++
	}
	t := &p.t
	t.kind = tRegExp
	t.str = literalText(src[start+1 : pos])
	pos++
	flagStart := pos
	lastPoll = pos
	for pos < len(src) {
		if pos-lastPoll >= pollBytes {
			p.poll()
			lastPoll = pos
		}
		c := src[pos]
		if c == '\\' {
			p.fail(pos, "invalid regular expression flags")
		}
		if c < utf8.RuneSelf {
			if charClass[c]&charIDPart == 0 {
				break
			}
			pos++
			continue
		}
		r, size := utf8.DecodeRuneInString(src[pos:])
		if !isIDPartRune(r) {
			break
		}
		pos += size
	}
	t.raw = literalText(src[flagStart:pos])
	p.pos = pos
	t.end = int32(pos)
}
