package js

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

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
