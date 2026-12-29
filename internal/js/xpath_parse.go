package js

import (
	"strconv"
	"strings"
)

func parseXPathExpression(src string, resolve func(string) (string, bool)) (expr *xpathExpr, nsErr bool, ok bool) {
	p := &xpathParser{s: src, resolve: resolve, cache: make(map[string]string), missing: make(map[string]bool)}
	defer func() {
		if rec := recover(); rec != nil {
			if failure, isFailure := rec.(xpathParseFailure); isFailure {
				expr, nsErr, ok = nil, failure.namespace, false
			} else {
				panic(rec)
			}
		}
	}()
	expr = p.parseOr()
	p.skipWS()
	if p.pos < len(p.s) {
		p.fail()
	}
	return expr, false, true
}

func (p *xpathParser) fail() {
	panic(xpathParseFailure{})
}

func (p *xpathParser) failNamespace() {
	panic(xpathParseFailure{namespace: true})
}

func (p *xpathParser) skipWS() {
	for p.pos < len(p.s) && (p.s[p.pos] == ' ' || p.s[p.pos] == '\t' || p.s[p.pos] == '\n' || p.s[p.pos] == '\r') {
		p.pos++
	}
}

func (p *xpathParser) peek() byte {
	if p.pos >= len(p.s) {
		return 0
	}
	return p.s[p.pos]
}

func isXPathNameStart(c byte) bool {
	return c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= 0x80
}

func isXPathNameChar(c byte) bool {
	return isXPathNameStart(c) || c >= '0' && c <= '9' || c == '-' || c == '.'
}

func (p *xpathParser) readName() string {
	start := p.pos
	if p.pos >= len(p.s) || !isXPathNameStart(p.s[p.pos]) {
		p.fail()
	}
	p.pos++
	for p.pos < len(p.s) && isXPathNameChar(p.s[p.pos]) {
		p.pos++
	}
	return p.s[start:p.pos]
}

func (p *xpathParser) peekWord(word string) bool {
	p.skipWS()
	if p.pos+len(word) > len(p.s) || p.s[p.pos:p.pos+len(word)] != word {
		return false
	}
	next := p.pos + len(word)
	if next < len(p.s) && isXPathNameChar(p.s[next]) {
		return false
	}
	return true
}

func (p *xpathParser) consumeWord(word string) {
	p.pos += len(word)
}

func (p *xpathParser) resolvePrefix(prefix string) string {
	if prefix == "xml" {
		return "http://www.w3.org/XML/1998/namespace"
	}
	if prefix == "xmlns" {
		return "http://www.w3.org/2000/xmlns/"
	}
	if uri, ok := p.cache[prefix]; ok {
		return uri
	}
	if p.missing[prefix] {
		p.failNamespace()
	}
	if p.resolve == nil {
		p.missing[prefix] = true
		p.failNamespace()
	}
	uri, ok := p.resolve(prefix)
	if !ok || uri == "" {
		p.missing[prefix] = true
		p.failNamespace()
	}
	p.cache[prefix] = uri
	return uri
}

func (p *xpathParser) parseOr() *xpathExpr {
	p.depth++
	if p.depth > 256 {
		p.fail()
	}
	defer func() { p.depth-- }()
	left := p.parseAnd()
	for p.peekWord("or") {
		p.consumeWord("or")
		right := p.parseAnd()
		left = &xpathExpr{kind: xpathExprBinary, str: "or", left: left, right: right}
	}
	return left
}

func (p *xpathParser) parseAnd() *xpathExpr {
	left := p.parseEquality()
	for p.peekWord("and") {
		p.consumeWord("and")
		right := p.parseEquality()
		left = &xpathExpr{kind: xpathExprBinary, str: "and", left: left, right: right}
	}
	return left
}

func (p *xpathParser) parseEquality() *xpathExpr {
	left := p.parseRelational()
	for {
		p.skipWS()
		var op string
		if p.pos+1 < len(p.s) && p.s[p.pos] == '!' && p.s[p.pos+1] == '=' {
			op = "!="
			p.pos += 2
		} else if p.peek() == '=' {
			op = "="
			p.pos++
		} else {
			break
		}
		right := p.parseRelational()
		left = &xpathExpr{kind: xpathExprBinary, str: op, left: left, right: right}
	}
	return left
}

func (p *xpathParser) parseRelational() *xpathExpr {
	left := p.parseUnion()
	for {
		p.skipWS()
		var op string
		if p.pos+1 < len(p.s) && p.s[p.pos:p.pos+2] == "<=" {
			op = "<="
			p.pos += 2
		} else if p.pos+1 < len(p.s) && p.s[p.pos:p.pos+2] == ">=" {
			op = ">="
			p.pos += 2
		} else if p.peek() == '<' {
			op = "<"
			p.pos++
		} else if p.peek() == '>' {
			op = ">"
			p.pos++
		} else {
			break
		}
		right := p.parseUnion()
		left = &xpathExpr{kind: xpathExprBinary, str: op, left: left, right: right}
	}
	return left
}

func (p *xpathParser) parseUnion() *xpathExpr {
	left := p.parseOperand()
	for {
		p.skipWS()
		if p.peek() != '|' {
			break
		}
		if left.kind != xpathExprPath {
			p.fail()
		}
		p.pos++
		right := p.parseOperand()
		if right.kind != xpathExprPath {
			p.fail()
		}
		left.paths = append(left.paths, right.paths...)
	}
	return left
}

var xpathScalarFuncs = map[string]bool{
	"count": true, "string": true, "boolean": true, "number": true, "not": true,
	"true": true, "false": true, "name": true, "local-name": true, "namespace-uri": true,
	"position": true, "last": true, "contains": true, "starts-with": true,
	"normalize-space": true, "string-length": true, "concat": true,
}

func (p *xpathParser) parseOperand() *xpathExpr {
	p.nodes++
	if p.nodes > 4096 {
		p.fail()
	}
	p.skipWS()
	if p.pos >= len(p.s) {
		p.fail()
	}
	c := p.peek()
	if c == '\'' || c == '"' {
		return &xpathExpr{kind: xpathExprLiteralString, str: p.parseLiteral()}
	}
	if c >= '0' && c <= '9' || c == '.' && p.pos+1 < len(p.s) && p.s[p.pos+1] >= '0' && p.s[p.pos+1] <= '9' {
		return &xpathExpr{kind: xpathExprLiteralNumber, num: p.parseNumber()}
	}
	if c == '(' {
		p.pos++
		inner := p.parseOr()
		p.skipWS()
		if p.peek() != ')' {
			p.fail()
		}
		p.pos++
		return inner
	}
	if c == '$' {
		p.fail()
	}
	if isXPathNameStart(c) {
		save := p.pos
		name := p.readName()
		p.skipWS()
		if p.peek() == '(' && xpathScalarFuncs[name] {
			return p.parseFuncCall(name)
		}
		p.pos = save
	}
	if c == '*' || c == '@' || c == '/' || c == '.' || isXPathNameStart(c) {
		return &xpathExpr{kind: xpathExprPath, paths: []*xpathPath{p.parsePath()}}
	}
	p.fail()
	return nil
}

func (p *xpathParser) parseLiteral() string {
	quote := p.s[p.pos]
	p.pos++
	start := p.pos
	for p.pos < len(p.s) && p.s[p.pos] != quote {
		p.pos++
	}
	if p.pos >= len(p.s) {
		p.fail()
	}
	value := p.s[start:p.pos]
	p.pos++
	return value
}

func (p *xpathParser) parseNumber() float64 {
	start := p.pos
	for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
		p.pos++
	}
	if p.pos < len(p.s) && p.s[p.pos] == '.' {
		p.pos++
		for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
			p.pos++
		}
	}
	value, err := strconv.ParseFloat(p.s[start:p.pos], 64)
	if err != nil {
		p.fail()
	}
	return value
}

func (p *xpathParser) parseFuncCall(name string) *xpathExpr {
	p.pos++
	var args []*xpathExpr
	p.skipWS()
	if p.peek() != ')' {
		for {
			args = append(args, p.parseOr())
			p.skipWS()
			if p.peek() == ',' {
				p.pos++
				continue
			}
			break
		}
	}
	p.skipWS()
	if p.peek() != ')' {
		p.fail()
	}
	p.pos++
	switch name {
	case "count", "not", "boolean":
		if len(args) != 1 {
			p.fail()
		}
	case "contains", "starts-with":
		if len(args) != 2 {
			p.fail()
		}
	case "true", "false", "position", "last":
		if len(args) != 0 {
			p.fail()
		}
	case "concat":
		if len(args) == 0 {
			p.fail()
		}
	default:
		if len(args) > 1 {
			p.fail()
		}
	}
	return &xpathExpr{kind: xpathExprFunc, str: name, args: args}
}

func (p *xpathParser) parsePath() *xpathPath {
	p.skipWS()
	path := &xpathPath{}
	if p.peek() == '/' {
		path.absolute = true
		p.pos++
		descendant := false
		if p.peek() == '/' {
			descendant = true
			p.pos++
		}
		p.skipWS()
		if p.pos >= len(p.s) || strings.IndexByte("]),=<>!|", p.peek()) >= 0 {
			if descendant {
				p.fail()
			}
			path.rootOnly = true
			return path
		}
		path.steps = append(path.steps, p.parseStep(descendant))
	} else {
		path.steps = append(path.steps, p.parseStep(false))
	}
	for {
		p.skipWS()
		if p.peek() != '/' {
			break
		}
		p.pos++
		descendant := false
		if p.peek() == '/' {
			descendant = true
			p.pos++
		}
		path.steps = append(path.steps, p.parseStep(descendant))
	}
	return path
}

func (p *xpathParser) makeNameTest(prefix, local string) xpathNameTest {
	if prefix == "*" {
		return xpathNameTest{kind: xpathTestName, prefix: prefix, local: local, hasPrefix: true}
	}
	return xpathNameTest{kind: xpathTestName, prefix: prefix, local: local, uri: p.resolvePrefix(prefix), hasPrefix: true}
}

func (p *xpathParser) parseLocalOrStar() string {
	p.skipWS()
	if p.peek() == '*' {
		p.pos++
		return "*"
	}
	return p.readName()
}

func (p *xpathParser) parseNameTest() xpathNameTest {
	p.skipWS()
	if p.peek() == '*' {
		p.pos++
		if p.peek() == ':' && !(p.pos+1 < len(p.s) && p.s[p.pos+1] == ':') {
			p.pos++
			local := p.parseLocalOrStar()
			return xpathNameTest{kind: xpathTestName, prefix: "*", local: local, hasPrefix: true}
		}
		return xpathNameTest{kind: xpathTestWildcard}
	}
	if p.pos < len(p.s) && isXPathNameStart(p.peek()) {
		first := p.readName()
		if p.peek() == ':' {
			if p.pos+1 < len(p.s) && p.s[p.pos+1] == ':' {
				p.fail()
			}
			p.pos++
			local := p.parseLocalOrStar()
			return p.makeNameTest(first, local)
		}
		return xpathNameTest{kind: xpathTestName, local: first}
	}
	p.fail()
	return xpathNameTest{}
}

func (p *xpathParser) parseNodeTestName(name string) xpathNameTest {
	switch name {
	case "text":
		return xpathNameTest{kind: xpathTestText}
	case "node":
		return xpathNameTest{kind: xpathTestNode}
	case "comment":
		return xpathNameTest{kind: xpathTestComment}
	}
	p.fail()
	return xpathNameTest{}
}

func (p *xpathParser) parsePredicates(step *xpathStep) {
	for {
		p.skipWS()
		if p.peek() != '[' {
			break
		}
		p.pos++
		pred := p.parseOr()
		p.skipWS()
		if p.peek() != ']' {
			p.fail()
		}
		p.pos++
		step.preds = append(step.preds, pred)
	}
}

func (p *xpathParser) parseStep(descendant bool) xpathStep {
	p.skipWS()
	if p.pos >= len(p.s) {
		p.fail()
	}
	step := xpathStep{axis: xpathAxisChild, descendant: descendant}
	c := p.peek()
	if c == '.' {
		if p.pos+1 < len(p.s) && p.s[p.pos+1] == '.' {
			after := p.pos + 2
			if after < len(p.s) && isXPathNameChar(p.s[after]) {
				p.fail()
			}
			p.pos += 2
			step.axis = xpathAxisParent
			step.test = xpathNameTest{kind: xpathTestNode}
			p.parsePredicates(&step)
			return step
		}
		after := p.pos + 1
		if after < len(p.s) && isXPathNameChar(p.s[after]) {
			p.fail()
		}
		p.pos++
		step.axis = xpathAxisSelf
		step.test = xpathNameTest{kind: xpathTestNode}
		p.parsePredicates(&step)
		return step
	}
	if c == '@' {
		p.pos++
		step.axis = xpathAxisAttribute
		step.test = p.parseNameTest()
		p.parsePredicates(&step)
		return step
	}
	if c == '*' {
		step.test = p.parseNameTest()
		p.parsePredicates(&step)
		return step
	}
	if isXPathNameStart(c) {
		name := p.readName()
		p.skipWS()
		if p.pos+1 < len(p.s) && p.s[p.pos] == ':' && p.s[p.pos+1] == ':' {
			p.pos += 2
			switch name {
			case "child":
				step.axis = xpathAxisChild
			case "attribute":
				step.axis = xpathAxisAttribute
			case "self":
				step.axis = xpathAxisSelf
			case "parent":
				step.axis = xpathAxisParent
			default:
				p.fail()
			}
			p.skipWS()
			if p.peek() == '*' {
				step.test = p.parseNameTest()
			} else if p.pos < len(p.s) && isXPathNameStart(p.peek()) {
				inner := p.readName()
				p.skipWS()
				if p.peek() == '(' {
					p.pos++
					p.skipWS()
					if p.peek() != ')' {
						p.fail()
					}
					p.pos++
					step.test = p.parseNodeTestName(inner)
				} else if p.peek() == ':' && !(p.pos+1 < len(p.s) && p.s[p.pos+1] == ':') {
					p.pos++
					local := p.parseLocalOrStar()
					step.test = p.makeNameTest(inner, local)
				} else {
					step.test = xpathNameTest{kind: xpathTestName, local: inner}
				}
			} else {
				p.fail()
			}
			p.parsePredicates(&step)
			return step
		}
		if p.peek() == '(' {
			if name == "text" || name == "node" || name == "comment" {
				p.pos++
				p.skipWS()
				if p.peek() != ')' {
					p.fail()
				}
				p.pos++
				step.test = p.parseNodeTestName(name)
				p.parsePredicates(&step)
				return step
			}
			p.fail()
		}
		if p.peek() == ':' {
			p.pos++
			local := p.parseLocalOrStar()
			step.test = p.makeNameTest(name, local)
			p.parsePredicates(&step)
			return step
		}
		step.test = xpathNameTest{kind: xpathTestName, local: name}
		p.parsePredicates(&step)
		return step
	}
	p.fail()
	return step
}
