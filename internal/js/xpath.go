package js

import "github.com/vyquocvu/goosie/internal/dom"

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
