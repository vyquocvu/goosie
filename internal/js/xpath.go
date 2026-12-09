package js

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

const (
	xpathResultAnyType               = 0
	xpathResultNumberType            = 1
	xpathResultStringType            = 2
	xpathResultBooleanType           = 3
	xpathResultUnorderedIteratorType = 4
	xpathResultOrderedIteratorType   = 5
	xpathResultUnorderedSnapshotType = 6
	xpathResultOrderedSnapshotType   = 7
	xpathResultAnyUnorderedNodeType  = 8
	xpathResultFirstOrderedNodeType  = 9
	xpathValueNodeset                = iota
	xpathValueNumber
	xpathValueString
	xpathValueBoolean
	xpathExprPath
	xpathExprLiteralString
	xpathExprLiteralNumber
	xpathExprFunc
	xpathExprBinary
	xpathAxisChild
	xpathAxisAttribute
	xpathAxisSelf
	xpathAxisParent
	xpathTestName
	xpathTestWildcard
	xpathTestText
	xpathTestNode
	xpathTestComment
)

type xpathRef struct {
	node      *dom.Node
	isAttr    bool
	attrName  string
	attrNS    string
	attrValue string
	attrIndex int
}

type xpathValue struct {
	kind    int
	nodes   []xpathRef
	num     float64
	str     string
	boolean bool
}

type xpathNameTest struct {
	kind      int
	prefix    string
	local     string
	uri       string
	hasPrefix bool
}

type xpathStep struct {
	axis       int
	descendant bool
	test       xpathNameTest
	preds      []*xpathExpr
}

type xpathPath struct {
	absolute bool
	rootOnly bool
	steps    []xpathStep
}

type xpathExpr struct {
	kind  int
	str   string
	num   float64
	args  []*xpathExpr
	left  *xpathExpr
	right *xpathExpr
	paths []*xpathPath
}

type xpathCompiled struct {
	expr *xpathExpr
	src  string
}

type xpathResultState struct {
	resultType int
	nodes      []xpathRef
	num        float64
	str        string
	boolean    bool
	single     xpathRef
	hasSingle  bool
	iterIndex  int
}

type xpathParseFailure struct {
	namespace bool
}

type xpathParser struct {
	s       string
	pos     int
	depth   int
	nodes   int
	resolve func(string) (string, bool)
	cache   map[string]string
	missing map[string]bool
}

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

type xpathEvalCtx struct {
	current xpathRef
	pos     int
	size    int
}

func (v xpathValue) toBool() bool {
	switch v.kind {
	case xpathValueNodeset:
		return len(v.nodes) > 0
	case xpathValueNumber:
		return v.num != 0 && !math.IsNaN(v.num)
	case xpathValueString:
		return v.str != ""
	default:
		return v.boolean
	}
}

func xpathNumberToString(num float64) string {
	if math.IsNaN(num) {
		return "NaN"
	}
	if math.IsInf(num, 1) {
		return "Infinity"
	}
	if math.IsInf(num, -1) {
		return "-Infinity"
	}
	if num == math.Trunc(num) && math.Abs(num) < 1e15 {
		return strconv.FormatInt(int64(num), 10)
	}
	return strconv.FormatFloat(num, 'f', -1, 64)
}

func xpathStringToNumber(s string) float64 {
	s = strings.Trim(s, " \t\r\n")
	if s == "" {
		return math.NaN()
	}
	num, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.NaN()
	}
	return num
}

func xpathRefStringValue(ref xpathRef) string {
	if ref.isAttr {
		if ref.node != nil {
			for _, attr := range ref.node.Attr {
				if attr.Name == ref.attrName && attr.NamespaceURI == ref.attrNS {
					return attr.Value
				}
			}
		}
		return ref.attrValue
	}
	node := ref.node
	if node == nil {
		return ""
	}
	switch node.Type {
	case dom.NodeText, dom.NodeCDATASection, dom.NodeComment, dom.NodeProcessingInstruction:
		if units := characterDataCodeUnits(node); len(units) > 0 {
			return goja.StringFromUTF16(units).String()
		}
		return node.DataContent
	default:
		return node.TextContent()
	}
}

func (v xpathValue) toString() string {
	switch v.kind {
	case xpathValueNodeset:
		if len(v.nodes) == 0 {
			return ""
		}
		return xpathRefStringValue(v.nodes[0])
	case xpathValueNumber:
		return xpathNumberToString(v.num)
	case xpathValueString:
		return v.str
	default:
		if v.boolean {
			return "true"
		}
		return "false"
	}
}

func (v xpathValue) toNumber() float64 {
	switch v.kind {
	case xpathValueNodeset:
		return xpathStringToNumber(v.toString())
	case xpathValueNumber:
		return v.num
	case xpathValueString:
		return xpathStringToNumber(v.str)
	default:
		if v.boolean {
			return 1
		}
		return 0
	}
}

func xpathRefName(ref xpathRef) string {
	if ref.isAttr {
		return ref.attrName
	}
	node := ref.node
	if node == nil {
		return ""
	}
	switch node.Type {
	case dom.NodeElement:
		if node.Prefix != "" && !strings.Contains(node.Data, ":") {
			return node.Prefix + ":" + node.Data
		}
		return node.Data
	case dom.NodeDocument:
		return "#document"
	case dom.NodeText:
		return "#text"
	case dom.NodeCDATASection:
		return "#cdata-section"
	case dom.NodeComment:
		return "#comment"
	case dom.NodeProcessingInstruction:
		return node.Data
	case dom.NodeDocumentFragment:
		return "#document-fragment"
	case dom.NodeDoctype:
		if node.DoctypeName != "" {
			return node.DoctypeName
		}
		return node.Data
	default:
		return node.Data
	}
}

func xpathLocalName(name string) string {
	if idx := strings.LastIndexByte(name, ':'); idx >= 0 {
		return name[idx+1:]
	}
	return name
}

func xpathRefNamespaceURI(ref xpathRef) string {
	if ref.isAttr {
		return ref.attrNS
	}
	if ref.node != nil && ref.node.Element() {
		return elementNamespaceURI(ref.node)
	}
	return ""
}

func xpathTopmost(node *dom.Node) *dom.Node {
	if node == nil {
		return nil
	}
	for node.Parent != nil {
		node = node.Parent
	}
	return node
}

func xpathRootRef(ref xpathRef) xpathRef {
	node := ref.node
	if node == nil {
		return ref
	}
	if node.Type == dom.NodeDocument {
		return ref
	}
	if node.Doc != nil {
		return xpathRef{node: &node.Doc.Node}
	}
	if top := xpathTopmost(node); top != nil {
		return xpathRef{node: top}
	}
	return ref
}

func xpathNameEqual(node *dom.Node, local, want string) bool {
	if node != nil && node.Namespace == dom.NSHTML && (node.Doc == nil || !node.Doc.IsXML) {
		return strings.EqualFold(local, want)
	}
	return local == want
}

func xpathMatchElementTest(node *dom.Node, test xpathNameTest) bool {
	if node == nil || !node.Element() {
		return false
	}
	switch test.kind {
	case xpathTestWildcard:
		return true
	case xpathTestName:
		if test.hasPrefix && test.prefix != "*" && elementNamespaceURI(node) != test.uri {
			return false
		}
		if test.local == "*" {
			return true
		}
		return xpathNameEqual(node, xpathLocalName(node.Data), test.local)
	case xpathTestNode:
		return true
	default:
		return false
	}
}

func xpathMatchRefTest(ref xpathRef, test xpathNameTest) bool {
	if ref.isAttr {
		return test.kind == xpathTestNode
	}
	switch test.kind {
	case xpathTestNode:
		return ref.node != nil
	case xpathTestText:
		return ref.node != nil && (ref.node.Type == dom.NodeText || ref.node.Type == dom.NodeCDATASection)
	case xpathTestComment:
		return ref.node != nil && ref.node.Type == dom.NodeComment
	default:
		return xpathMatchElementTest(ref.node, test)
	}
}

func xpathMatchAttrTest(owner *dom.Node, attr dom.Attribute, test xpathNameTest) bool {
	switch test.kind {
	case xpathTestWildcard:
		return true
	case xpathTestName:
		if test.hasPrefix {
			if test.prefix != "*" && attr.NamespaceURI != test.uri {
				return false
			}
			if test.local == "*" {
				return true
			}
			return xpathNameEqual(owner, xpathLocalName(attr.Name), test.local)
		}
		if owner != nil && owner.Namespace == dom.NSHTML && (owner.Doc == nil || !owner.Doc.IsXML) {
			return strings.EqualFold(attr.Name, test.local)
		}
		return attr.Name == test.local
	default:
		return false
	}
}

func xpathStepCandidates(ctx xpathRef, step xpathStep) []xpathRef {
	var out []xpathRef
	switch step.axis {
	case xpathAxisAttribute:
		if ctx.isAttr || ctx.node == nil || !ctx.node.Element() {
			return nil
		}
		for i, attr := range ctx.node.Attr {
			if xpathMatchAttrTest(ctx.node, attr, step.test) {
				out = append(out, xpathRef{node: ctx.node, isAttr: true, attrName: attr.Name, attrNS: attr.NamespaceURI, attrValue: attr.Value, attrIndex: i})
			}
		}
		return out
	case xpathAxisSelf:
		if xpathMatchRefTest(ctx, step.test) {
			out = append(out, ctx)
		}
		return out
	case xpathAxisParent:
		var parent xpathRef
		if ctx.isAttr {
			if ctx.node == nil {
				return nil
			}
			parent = xpathRef{node: ctx.node}
		} else {
			if ctx.node == nil || ctx.node.Parent == nil {
				return nil
			}
			parent = xpathRef{node: ctx.node.Parent}
		}
		if xpathMatchRefTest(parent, step.test) {
			out = append(out, parent)
		}
		return out
	default:
		if ctx.isAttr || ctx.node == nil {
			return nil
		}
		for child := ctx.node.FirstChild; child != nil; child = child.NextSibling {
			ref := xpathRef{node: child}
			switch step.test.kind {
			case xpathTestWildcard, xpathTestName:
				if xpathMatchElementTest(child, step.test) {
					out = append(out, ref)
				}
			case xpathTestText:
				if child.Type == dom.NodeText || child.Type == dom.NodeCDATASection {
					out = append(out, ref)
				}
			case xpathTestNode:
				out = append(out, ref)
			case xpathTestComment:
				if child.Type == dom.NodeComment {
					out = append(out, ref)
				}
			}
		}
		return out
	}
}

func xpathSelfAndDescendants(ref xpathRef) []xpathRef {
	if ref.isAttr || ref.node == nil {
		return []xpathRef{ref}
	}
	var out []xpathRef
	ref.node.Walk(func(node *dom.Node) bool {
		out = append(out, xpathRef{node: node})
		return true
	})
	return out
}

func xpathRefKey(ref xpathRef) string {
	if ref.isAttr {
		name := ""
		if ref.node != nil {
			name = strconv.Itoa(int(ref.node.ID))
		}
		return "a\x00" + name + "\x00" + ref.attrNS + "\x00" + ref.attrName
	}
	if ref.node == nil {
		return "n\x00"
	}
	return "n\x00" + strconv.Itoa(int(ref.node.ID))
}

func xpathSortDedup(refs []xpathRef) []xpathRef {
	seen := make(map[string]bool)
	unique := refs[:0]
	for _, ref := range refs {
		key := xpathRefKey(ref)
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, ref)
	}
	orders := make(map[*dom.Node]map[*dom.Node]int)
	orderFor := func(root *dom.Node) map[*dom.Node]int {
		if existing, ok := orders[root]; ok {
			return existing
		}
		index := make(map[*dom.Node]int)
		next := 0
		root.Walk(func(node *dom.Node) bool {
			index[node] = next
			next++
			return true
		})
		orders[root] = index
		return index
	}
	rank := func(ref xpathRef) int {
		if ref.isAttr {
			return ref.attrIndex + 1
		}
		return 0
	}
	sort.SliceStable(unique, func(i, j int) bool {
		a, b := unique[i], unique[j]
		nodeA, nodeB := a.node, b.node
		if a.isAttr {
			nodeA = a.node
		}
		if b.isAttr {
			nodeB = b.node
		}
		if nodeA == nil || nodeB == nil {
			return false
		}
		rootA := xpathTopmost(nodeA)
		rootB := xpathTopmost(nodeB)
		if rootA != rootB {
			if nodeA.Doc != nil && nodeB.Doc != nil && nodeA.Doc == nodeB.Doc {
				rootA = &nodeA.Doc.Node
				rootB = rootA
			} else {
				return false
			}
		}
		order := orderFor(rootA)
		ia, oka := order[nodeA]
		ib, okb := order[nodeB]
		if !oka || !okb {
			return false
		}
		if ia != ib {
			return ia < ib
		}
		return rank(a) < rank(b)
	})
	return unique
}

func (r *Runtime) evalXPathPath(path *xpathPath, ctx xpathEvalCtx) []xpathRef {
	if path.rootOnly {
		return []xpathRef{xpathRootRef(ctx.current)}
	}
	var inputs []xpathRef
	if path.absolute {
		inputs = []xpathRef{xpathRootRef(ctx.current)}
	} else {
		inputs = []xpathRef{ctx.current}
	}
	for _, step := range path.steps {
		var out []xpathRef
		for _, input := range inputs {
			contexts := []xpathRef{input}
			if step.descendant {
				contexts = xpathSelfAndDescendants(input)
			}
			for _, context := range contexts {
				group := xpathStepCandidates(context, step)
				group = r.xpathApplyPredicates(group, step.preds)
				out = append(out, group...)
			}
		}
		inputs = xpathSortDedup(out)
	}
	return inputs
}

func (r *Runtime) xpathApplyPredicates(group []xpathRef, preds []*xpathExpr) []xpathRef {
	for _, pred := range preds {
		var filtered []xpathRef
		for i, ref := range group {
			value := r.evalXPathExpr(pred, xpathEvalCtx{current: ref, pos: i + 1, size: len(group)})
			if value.kind == xpathValueNumber {
				if float64(i+1) == value.num {
					filtered = append(filtered, ref)
				}
			} else if value.toBool() {
				filtered = append(filtered, ref)
			}
		}
		group = filtered
	}
	return group
}

func xpathCompareNumber(op string, left, right float64) bool {
	switch op {
	case "=":
		return left == right
	case "!=":
		return left != right
	case "<":
		return left < right
	case "<=":
		return left <= right
	case ">":
		return left > right
	case ">=":
		return left >= right
	}
	return false
}

func xpathValuesEqual(a, b xpathValue) bool {
	if a.kind == xpathValueNodeset && b.kind == xpathValueNodeset {
		for _, left := range a.nodes {
			for _, right := range b.nodes {
				if xpathRefStringValue(left) == xpathRefStringValue(right) {
					return true
				}
			}
		}
		return false
	}
	if a.kind == xpathValueNodeset || b.kind == xpathValueNodeset {
		nodeset, other := a, b
		if b.kind == xpathValueNodeset {
			nodeset, other = b, a
		}
		if other.kind == xpathValueBoolean {
			return nodeset.toBool() == other.boolean
		}
		if other.kind == xpathValueNumber {
			for _, ref := range nodeset.nodes {
				if xpathStringToNumber(xpathRefStringValue(ref)) == other.num {
					return true
				}
			}
			return false
		}
		for _, ref := range nodeset.nodes {
			if xpathRefStringValue(ref) == other.toString() {
				return true
			}
		}
		return false
	}
	if a.kind == xpathValueBoolean || b.kind == xpathValueBoolean {
		return a.toBool() == b.toBool()
	}
	if a.kind == xpathValueNumber || b.kind == xpathValueNumber {
		return a.toNumber() == b.toNumber()
	}
	return a.toString() == b.toString()
}

func xpathValuesNotEqual(a, b xpathValue) bool {
	if a.kind == xpathValueNodeset && b.kind == xpathValueNodeset {
		for _, left := range a.nodes {
			for _, right := range b.nodes {
				if xpathRefStringValue(left) != xpathRefStringValue(right) {
					return true
				}
			}
		}
		return false
	}
	if a.kind == xpathValueNodeset || b.kind == xpathValueNodeset {
		nodeset, other := a, b
		if b.kind == xpathValueNodeset {
			nodeset, other = b, a
		}
		if other.kind == xpathValueBoolean {
			return nodeset.toBool() != other.boolean
		}
		if other.kind == xpathValueNumber {
			for _, ref := range nodeset.nodes {
				if xpathStringToNumber(xpathRefStringValue(ref)) != other.num {
					return true
				}
			}
			return false
		}
		for _, ref := range nodeset.nodes {
			if xpathRefStringValue(ref) != other.toString() {
				return true
			}
		}
		return false
	}
	return !xpathValuesEqual(a, b)
}

func xpathValuesRelational(op string, a, b xpathValue) bool {
	if a.kind == xpathValueNodeset && b.kind == xpathValueNodeset {
		for _, left := range a.nodes {
			for _, right := range b.nodes {
				if xpathCompareNumber(op, xpathStringToNumber(xpathRefStringValue(left)), xpathStringToNumber(xpathRefStringValue(right))) {
					return true
				}
			}
		}
		return false
	}
	if a.kind == xpathValueNodeset || b.kind == xpathValueNodeset {
		nodeset, other := a, b
		if b.kind == xpathValueNodeset {
			nodeset, other = b, a
			for _, ref := range nodeset.nodes {
				if xpathCompareNumber(op, other.toNumber(), xpathStringToNumber(xpathRefStringValue(ref))) {
					return true
				}
			}
			return false
		}
		for _, ref := range nodeset.nodes {
			if xpathCompareNumber(op, xpathStringToNumber(xpathRefStringValue(ref)), other.toNumber()) {
				return true
			}
		}
		return false
	}
	return xpathCompareNumber(op, a.toNumber(), b.toNumber())
}

func (r *Runtime) evalXPathFunc(expr *xpathExpr, ctx xpathEvalCtx) xpathValue {
	args := make([]xpathValue, len(expr.args))
	for i, arg := range expr.args {
		args[i] = r.evalXPathExpr(arg, ctx)
	}
	stringArg := func(index int) string {
		if index < len(args) {
			return args[index].toString()
		}
		return xpathRefStringValue(ctx.current)
	}
	refArg := func() (xpathRef, bool) {
		if len(args) == 0 {
			return ctx.current, true
		}
		if args[0].kind == xpathValueNodeset && len(args[0].nodes) > 0 {
			return args[0].nodes[0], true
		}
		return xpathRef{}, false
	}
	switch expr.str {
	case "true":
		return xpathValue{kind: xpathValueBoolean, boolean: true}
	case "false":
		return xpathValue{kind: xpathValueBoolean}
	case "count":
		count := 0
		if len(args) > 0 && args[0].kind == xpathValueNodeset {
			count = len(args[0].nodes)
		}
		return xpathValue{kind: xpathValueNumber, num: float64(count)}
	case "string":
		return xpathValue{kind: xpathValueString, str: stringArg(0)}
	case "boolean":
		return xpathValue{kind: xpathValueBoolean, boolean: args[0].toBool()}
	case "number":
		if len(args) == 0 {
			return xpathValue{kind: xpathValueNumber, num: xpathStringToNumber(xpathRefStringValue(ctx.current))}
		}
		return xpathValue{kind: xpathValueNumber, num: args[0].toNumber()}
	case "not":
		return xpathValue{kind: xpathValueBoolean, boolean: !args[0].toBool()}
	case "name":
		if ref, ok := refArg(); ok {
			return xpathValue{kind: xpathValueString, str: xpathRefName(ref)}
		}
		return xpathValue{kind: xpathValueString}
	case "local-name":
		if ref, ok := refArg(); ok {
			return xpathValue{kind: xpathValueString, str: xpathLocalName(xpathRefName(ref))}
		}
		return xpathValue{kind: xpathValueString}
	case "namespace-uri":
		if ref, ok := refArg(); ok {
			return xpathValue{kind: xpathValueString, str: xpathRefNamespaceURI(ref)}
		}
		return xpathValue{kind: xpathValueString}
	case "position":
		return xpathValue{kind: xpathValueNumber, num: float64(ctx.pos)}
	case "last":
		return xpathValue{kind: xpathValueNumber, num: float64(ctx.size)}
	case "contains":
		return xpathValue{kind: xpathValueBoolean, boolean: strings.Contains(stringArg(0), args[1].toString())}
	case "starts-with":
		return xpathValue{kind: xpathValueBoolean, boolean: strings.HasPrefix(stringArg(0), args[1].toString())}
	case "normalize-space":
		return xpathValue{kind: xpathValueString, str: strings.Join(strings.Fields(stringArg(0)), " ")}
	case "string-length":
		return xpathValue{kind: xpathValueNumber, num: float64(len([]rune(stringArg(0))))}
	case "concat":
		var sb strings.Builder
		for _, arg := range args {
			sb.WriteString(arg.toString())
		}
		return xpathValue{kind: xpathValueString, str: sb.String()}
	}
	return xpathValue{kind: xpathValueNodeset}
}

func (r *Runtime) evalXPathExpr(expr *xpathExpr, ctx xpathEvalCtx) xpathValue {
	switch expr.kind {
	case xpathExprLiteralString:
		return xpathValue{kind: xpathValueString, str: expr.str}
	case xpathExprLiteralNumber:
		return xpathValue{kind: xpathValueNumber, num: expr.num}
	case xpathExprPath:
		var nodes []xpathRef
		for _, path := range expr.paths {
			nodes = append(nodes, r.evalXPathPath(path, ctx)...)
		}
		return xpathValue{kind: xpathValueNodeset, nodes: xpathSortDedup(nodes)}
	case xpathExprFunc:
		return r.evalXPathFunc(expr, ctx)
	case xpathExprBinary:
		switch expr.str {
		case "or":
			return xpathValue{kind: xpathValueBoolean, boolean: r.evalXPathExpr(expr.left, ctx).toBool() || r.evalXPathExpr(expr.right, ctx).toBool()}
		case "and":
			return xpathValue{kind: xpathValueBoolean, boolean: r.evalXPathExpr(expr.left, ctx).toBool() && r.evalXPathExpr(expr.right, ctx).toBool()}
		case "=":
			return xpathValue{kind: xpathValueBoolean, boolean: xpathValuesEqual(r.evalXPathExpr(expr.left, ctx), r.evalXPathExpr(expr.right, ctx))}
		case "!=":
			return xpathValue{kind: xpathValueBoolean, boolean: xpathValuesNotEqual(r.evalXPathExpr(expr.left, ctx), r.evalXPathExpr(expr.right, ctx))}
		default:
			return xpathValue{kind: xpathValueBoolean, boolean: xpathValuesRelational(expr.str, r.evalXPathExpr(expr.left, ctx), r.evalXPathExpr(expr.right, ctx))}
		}
	}
	return xpathValue{kind: xpathValueNodeset}
}

func (r *Runtime) xpathRefFromValue(v goja.Value) (xpathRef, bool) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return xpathRef{}, false
	}
	if obj, ok := v.(*goja.Object); ok {
		if state := r.attributeValues[obj]; state != nil {
			ref := xpathRef{isAttr: true, attrName: state.name, attrNS: state.namespace, attrValue: state.value, attrIndex: -1}
			if state.owner != nil {
				ref.node = state.owner
				ref.attrValue = state.currentValue()
				for i, attr := range state.owner.Attr {
					if attr.Name == state.name && attr.NamespaceURI == state.namespace {
						ref.attrIndex = i
						ref.attrValue = attr.Value
						break
					}
				}
			}
			return ref, true
		}
	}
	node := r.getNode(v)
	if node == nil {
		return xpathRef{}, false
	}
	return xpathRef{node: node}, true
}

func (r *Runtime) xpathWrapRef(ref xpathRef) goja.Value {
	if ref.isAttr {
		if ref.node != nil {
			for _, attr := range ref.node.Attr {
				if attr.Name == ref.attrName && attr.NamespaceURI == ref.attrNS {
					return r.jsAttributeForNode(ref.node, attr)
				}
			}
		}
		value := r.newJSAttribute(ref.attrName, ref.attrNS)
		if obj, ok := value.(*goja.Object); ok {
			if state := r.attributeValues[obj]; state != nil {
				state.owner = ref.node
				state.value = ref.attrValue
				if ref.node != nil && ref.node.Doc != nil {
					state.document = ref.node.Doc
				}
			}
		}
		return value
	}
	return r.wrapNode(ref.node)
}

func (r *Runtime) xpathResolverFunc(v goja.Value) func(string) (string, bool) {
	none := func(string) (string, bool) { return "", false }
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return none
	}
	callResolver := func(fn goja.Callable, this goja.Value, prefix string) (string, bool) {
		result, err := fn(this, r.vm.ToValue(prefix))
		if err != nil {
			var exception *goja.Exception
			if errors.As(err, &exception) {
				panic(exception.Value())
			}
			panic(r.vm.NewGoError(err))
		}
		if result == nil || goja.IsUndefined(result) || goja.IsNull(result) {
			return "", false
		}
		value := result.String()
		if value == "" {
			return "", false
		}
		return value, true
	}
	if fn, ok := goja.AssertFunction(v); ok {
		return func(prefix string) (string, bool) { return callResolver(fn, v, prefix) }
	}
	obj, ok := v.(*goja.Object)
	if !ok {
		return none
	}
	fn, ok := goja.AssertFunction(obj.Get("lookupNamespaceURI"))
	if !ok {
		return none
	}
	return func(prefix string) (string, bool) { return callResolver(fn, obj, prefix) }
}

func (r *Runtime) xpathCompile(src string, resolver goja.Value) (*xpathExpr, bool) {
	expr, nsErr, ok := parseXPathExpression(src, r.xpathResolverFunc(resolver))
	if nsErr {
		return nil, true
	}
	if !ok {
		return nil, false
	}
	return expr, false
}

func (r *Runtime) xpathResultStateFor(this goja.Value) *xpathResultState {
	obj, ok := this.(*goja.Object)
	if !ok || r.xpathResults == nil {
		return nil
	}
	return r.xpathResults[obj]
}

func (r *Runtime) newXPathResult(value xpathValue, typ int) *goja.Object {
	state := &xpathResultState{}
	switch typ {
	case xpathResultNumberType:
		state.resultType = typ
		state.num = value.toNumber()
	case xpathResultStringType:
		state.resultType = typ
		state.str = value.toString()
	case xpathResultBooleanType:
		state.resultType = typ
		state.boolean = value.toBool()
	case xpathResultUnorderedIteratorType, xpathResultOrderedIteratorType, xpathResultUnorderedSnapshotType, xpathResultOrderedSnapshotType:
		state.resultType = typ
		if value.kind == xpathValueNodeset {
			state.nodes = value.nodes
		}
	case xpathResultAnyUnorderedNodeType, xpathResultFirstOrderedNodeType:
		state.resultType = typ
		if value.kind == xpathValueNodeset && len(value.nodes) > 0 {
			state.single = value.nodes[0]
			state.hasSingle = true
			state.nodes = value.nodes
		}
	default:
		switch value.kind {
		case xpathValueNumber:
			state.resultType = xpathResultNumberType
			state.num = value.num
		case xpathValueString:
			state.resultType = xpathResultStringType
			state.str = value.str
		case xpathValueBoolean:
			state.resultType = xpathResultBooleanType
			state.boolean = value.boolean
		default:
			state.resultType = xpathResultUnorderedIteratorType
			state.nodes = value.nodes
		}
	}
	obj := r.vm.NewObject()
	if r.xpathResultProto != nil {
		_ = obj.SetPrototype(r.xpathResultProto)
	}
	if r.xpathResults == nil {
		r.xpathResults = make(map[*goja.Object]*xpathResultState)
	}
	r.xpathResults[obj] = state
	return obj
}

func (r *Runtime) xpathEvaluateCompiled(expr *xpathExpr, context xpathRef, typ int) *goja.Object {
	value := r.evalXPathExpr(expr, xpathEvalCtx{current: context, pos: 1, size: 1})
	return r.newXPathResult(value, typ)
}

func (r *Runtime) setupXPath() {
	if r.ifaceCtors == nil {
		r.ifaceCtors = make(map[string]*goja.Object)
	}
	if r.xpathExpressions == nil {
		r.xpathExpressions = make(map[*goja.Object]*xpathCompiled)
	}
	if r.xpathResults == nil {
		r.xpathResults = make(map[*goja.Object]*xpathResultState)
	}
	evaluatorProto := r.vm.NewObject()
	expressionProto := r.vm.NewObject()
	resultProto := r.vm.NewObject()
	r.xpathEvaluatorProto = evaluatorProto
	r.xpathExpressionProto = expressionProto
	r.xpathResultProto = resultProto

	_ = evaluatorProto.Set("createExpression", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'createExpression' on 'XPathEvaluator': 1 argument required, but only 0 present."))
		}
		src := call.Argument(0).String()
		var resolver goja.Value = goja.Undefined()
		if len(call.Arguments) > 1 {
			resolver = call.Arguments[1]
		}
		expr, nsErr := r.xpathCompile(src, resolver)
		if expr == nil {
			if nsErr {
				panic(r.domError("NamespaceError", "Failed to execute 'createExpression' on 'XPathEvaluator': The string '"+src+"' contains unresolvable namespaces."))
			}
			panic(r.domError("SyntaxError", "Failed to execute 'createExpression' on 'XPathEvaluator': The string '"+src+"' is not a valid XPath expression."))
		}
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(expressionProto)
		r.xpathExpressions[obj] = &xpathCompiled{expr: expr, src: src}
		return obj
	})
	_ = expressionProto.Set("evaluate", func(call goja.FunctionCall) goja.Value {
		obj, ok := call.This.(*goja.Object)
		compiled := (*xpathCompiled)(nil)
		if ok && r.xpathExpressions != nil {
			compiled = r.xpathExpressions[obj]
		}
		if compiled == nil {
			panic(r.vm.NewTypeError("Failed to execute 'evaluate' on 'XPathExpression': Illegal invocation"))
		}
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'evaluate' on 'XPathExpression': 1 argument required, but only 0 present."))
		}
		context, ok := r.xpathRefFromValue(call.Arguments[0])
		if !ok {
			panic(r.vm.NewTypeError("Failed to execute 'evaluate' on 'XPathExpression': parameter 1 is not of type 'Node'."))
		}
		typ := xpathResultAnyType
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			typ = int(call.Argument(1).ToInteger())
		}
		return r.xpathEvaluateCompiled(compiled.expr, context, typ)
	})
	_ = resultProto.Set("iterateNext", func(call goja.FunctionCall) goja.Value {
		state := r.xpathResultStateFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if state.resultType != xpathResultUnorderedIteratorType && state.resultType != xpathResultOrderedIteratorType {
			panic(r.vm.NewTypeError("Failed to execute 'iterateNext' on 'XPathResult': The result type is not an iterator."))
		}
		if state.iterIndex >= len(state.nodes) {
			return goja.Null()
		}
		ref := state.nodes[state.iterIndex]
		state.iterIndex++
		return r.xpathWrapRef(ref)
	})
	_ = resultProto.Set("snapshotItem", func(call goja.FunctionCall) goja.Value {
		state := r.xpathResultStateFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if state.resultType != xpathResultUnorderedSnapshotType && state.resultType != xpathResultOrderedSnapshotType {
			panic(r.vm.NewTypeError("Failed to execute 'snapshotItem' on 'XPathResult': The result type is not a snapshot."))
		}
		index := 0
		if len(call.Arguments) > 0 {
			index = int(call.Argument(0).ToInteger())
		}
		if index < 0 || index >= len(state.nodes) {
			return goja.Null()
		}
		return r.xpathWrapRef(state.nodes[index])
	})
	getter := func(read func(*xpathResultState) goja.Value) goja.Value {
		return r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			state := r.xpathResultStateFor(call.This)
			if state == nil {
				panic(r.vm.NewTypeError("Illegal invocation"))
			}
			return read(state)
		})
	}
	_ = resultProto.DefineAccessorProperty("resultType", getter(func(state *xpathResultState) goja.Value {
		return r.vm.ToValue(state.resultType)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("numberValue", getter(func(state *xpathResultState) goja.Value {
		if state.resultType != xpathResultNumberType {
			panic(r.vm.NewTypeError("Failed to read the 'numberValue' property from 'XPathResult': The result type is not a number."))
		}
		return r.vm.ToValue(state.num)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("stringValue", getter(func(state *xpathResultState) goja.Value {
		if state.resultType != xpathResultStringType {
			panic(r.vm.NewTypeError("Failed to read the 'stringValue' property from 'XPathResult': The result type is not a string."))
		}
		return r.vm.ToValue(state.str)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("booleanValue", getter(func(state *xpathResultState) goja.Value {
		if state.resultType != xpathResultBooleanType {
			panic(r.vm.NewTypeError("Failed to read the 'booleanValue' property from 'XPathResult': The result type is not a boolean."))
		}
		return r.vm.ToValue(state.boolean)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("singleNodeValue", getter(func(state *xpathResultState) goja.Value {
		if state.resultType != xpathResultAnyUnorderedNodeType && state.resultType != xpathResultFirstOrderedNodeType {
			panic(r.vm.NewTypeError("Failed to read the 'singleNodeValue' property from 'XPathResult': The result type is not a single node."))
		}
		if !state.hasSingle {
			return goja.Null()
		}
		return r.xpathWrapRef(state.single)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("invalidIteratorState", getter(func(state *xpathResultState) goja.Value {
		return r.vm.ToValue(false)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = resultProto.DefineAccessorProperty("snapshotLength", getter(func(state *xpathResultState) goja.Value {
		if state.resultType != xpathResultUnorderedSnapshotType && state.resultType != xpathResultOrderedSnapshotType {
			panic(r.vm.NewTypeError("Failed to read the 'snapshotLength' property from 'XPathResult': The result type is not a snapshot."))
		}
		return r.vm.ToValue(len(state.nodes))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	r.defineConstructibleNodeConstructor("XPathEvaluator", evaluatorProto, func(goja.FunctionCall) goja.Value {
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(evaluatorProto)
		return obj
	})
	r.defineConstructor("XPathExpression", expressionProto)
	resultCtor := r.defineConstructor("XPathResult", resultProto)
	for _, constant := range []struct {
		name  string
		value int
	}{
		{"ANY_TYPE", xpathResultAnyType},
		{"NUMBER_TYPE", xpathResultNumberType},
		{"STRING_TYPE", xpathResultStringType},
		{"BOOLEAN_TYPE", xpathResultBooleanType},
		{"UNORDERED_NODE_ITERATOR_TYPE", xpathResultUnorderedIteratorType},
		{"ORDERED_NODE_ITERATOR_TYPE", xpathResultOrderedIteratorType},
		{"UNORDERED_NODE_SNAPSHOT_TYPE", xpathResultUnorderedSnapshotType},
		{"ORDERED_NODE_SNAPSHOT_TYPE", xpathResultOrderedSnapshotType},
		{"ANY_UNORDERED_NODE_TYPE", xpathResultAnyUnorderedNodeType},
		{"FIRST_ORDERED_NODE_TYPE", xpathResultFirstOrderedNodeType},
	} {
		_ = resultProto.Set(constant.name, r.vm.ToValue(constant.value))
		if resultCtor != nil {
			_ = resultCtor.Set(constant.name, r.vm.ToValue(constant.value))
		}
	}
	if r.documentProto != nil {
		_ = r.documentProto.Set("evaluate", func(call goja.FunctionCall) goja.Value {
			return r.jsXPathDocumentEvaluate(call)
		})
		_ = r.documentProto.Set("createNSResolver", func(call goja.FunctionCall) goja.Value {
			return r.jsXPathCreateNSResolver(call)
		})
	}
}

func (r *Runtime) jsXPathDocumentEvaluate(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'evaluate' on 'Document': 2 arguments required, but only " + strconv.Itoa(len(call.Arguments)) + " present."))
	}
	src := call.Arguments[0].String()
	context, ok := r.xpathRefFromValue(call.Arguments[1])
	if !ok {
		panic(r.vm.NewTypeError("Failed to execute 'evaluate' on 'Document': parameter 2 is not of type 'Node'."))
	}
	var resolver goja.Value = goja.Undefined()
	if len(call.Arguments) > 2 {
		resolver = call.Arguments[2]
	}
	typ := xpathResultAnyType
	if len(call.Arguments) > 3 && !goja.IsUndefined(call.Arguments[3]) && !goja.IsNull(call.Arguments[3]) {
		typ = int(call.Argument(3).ToInteger())
	}
	expr, nsErr := r.xpathCompile(src, resolver)
	if expr == nil {
		if nsErr {
			panic(r.domError("NamespaceError", "Failed to execute 'evaluate' on 'Document': The string '"+src+"' contains unresolvable namespaces."))
		}
		panic(r.domError("SyntaxError", "Failed to execute 'evaluate' on 'Document': The string '"+src+"' is not a valid XPath expression."))
	}
	return r.xpathEvaluateCompiled(expr, context, typ)
}

func (r *Runtime) jsXPathCreateNSResolver(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'createNSResolver' on 'Document': 1 argument required, but only 0 present."))
	}
	ref, ok := r.xpathRefFromValue(call.Arguments[0])
	if !ok {
		panic(r.vm.NewTypeError("Failed to execute 'createNSResolver' on 'Document': parameter 1 is not of type 'Node'."))
	}
	obj := r.vm.NewObject()
	_ = obj.Set("lookupNamespaceURI", func(call goja.FunctionCall) goja.Value {
		prefix := ""
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			prefix = call.Arguments[0].String()
		}
		if prefix == "xml" {
			return r.vm.ToValue("http://www.w3.org/XML/1998/namespace")
		}
		if prefix == "xmlns" {
			return r.vm.ToValue("http://www.w3.org/2000/xmlns/")
		}
		node := ref.node
		if ref.isAttr {
			node = ref.node
		}
		for current := node; current != nil; current = current.Parent {
			if !current.Element() {
				continue
			}
			want := "xmlns"
			if prefix != "" {
				want = "xmlns:" + prefix
			}
			if current.HasAttribute(want) {
				return r.vm.ToValue(current.GetAttribute(want))
			}
		}
		return goja.Null()
	})
	return obj
}
