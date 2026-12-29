package css

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

type SiblingIndex struct {
	lists       map[*dom.Node]*siblingList
	shadow      map[*dom.ShadowRoot]*dom.Node
	filt        map[filterKey]*filteredSibs
	hasDesc     map[descCacheKey]bool
	hasCache    map[hasCacheKey]bool
	shadowStyle bool
}

func (ix *SiblingIndex) SetShadowStyle(v bool) {
	if ix != nil {
		ix.shadowStyle = v
	}
}

func (ix *SiblingIndex) InShadowStyle() bool {
	return ix != nil && ix.shadowStyle
}

type elemTypeKey struct {
	ns    string
	local string
}

type siblingList struct {
	elems    []*dom.Node
	pos      map[*dom.Node]int
	tagRank  map[*dom.Node]int
	tagTotal map[elemTypeKey]int
}

type descCacheKey struct {
	parent *dom.Node
	sel    string
}

type hasCacheKey struct {
	anchor   *dom.Node
	compiled *pseudoCompiled
	arg      int32
	shadow   bool
}

type filterKey struct {
	parent *dom.Node
	cond   any
}

type filteredSibs struct {
	rank  []int
	total int
}

func NewSiblingIndex() *SiblingIndex {
	return &SiblingIndex{
		lists:    make(map[*dom.Node]*siblingList),
		shadow:   make(map[*dom.ShadowRoot]*dom.Node),
		filt:     make(map[filterKey]*filteredSibs),
		hasDesc:  make(map[descCacheKey]bool),
		hasCache: make(map[hasCacheKey]bool),
	}
}

func (ix *SiblingIndex) listOf(parent *dom.Node) *siblingList {
	if l, ok := ix.lists[parent]; ok {
		return l
	}
	l := &siblingList{}
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Element() {
			l.elems = append(l.elems, c)
		}
	}
	if len(l.elems) > 8 {
		l.pos = make(map[*dom.Node]int, len(l.elems))
		for i, c := range l.elems {
			l.pos[c] = i + 1
		}
	}
	ix.lists[parent] = l
	return l
}

func (l *siblingList) posOf(n *dom.Node) int {
	if l.pos != nil {
		return l.pos[n]
	}
	for i, c := range l.elems {
		if c == n {
			return i + 1
		}
	}
	return 0
}

func (l *siblingList) tagRankOf(n *dom.Node) (int, int) {
	if len(l.elems) <= 1 {
		return 1, len(l.elems)
	}
	if l.tagRank == nil {
		l.tagRank = make(map[*dom.Node]int, len(l.elems))
		l.tagTotal = make(map[elemTypeKey]int, len(l.elems))
		for _, c := range l.elems {
			key := elementTypeKey(c)
			l.tagTotal[key]++
			l.tagRank[c] = l.tagTotal[key]
		}
	}
	return l.tagRank[n], l.tagTotal[elementTypeKey(n)]
}

func elementTypeKey(n *dom.Node) elemTypeKey {
	namespace := n.NamespaceURI
	if n.Namespace == dom.NSHTML {
		namespace = "http://www.w3.org/1999/xhtml"
	}
	local := n.Data
	if n.Prefix != "" && strings.HasPrefix(local, n.Prefix+":") {
		local = local[len(n.Prefix)+1:]
	}
	return elemTypeKey{ns: namespace, local: local}
}

func (ix *SiblingIndex) filteredOf(parent *dom.Node, key any, filters []Selector) *filteredSibs {
	if key != nil {
		k := filterKey{parent: parent, cond: key}
		if f, ok := ix.filt[k]; ok {
			return f
		}
		f := buildFiltered(ix.listOf(parent), filters, ix)
		ix.filt[k] = f
		return f
	}
	return buildFiltered(ix.listOf(parent), filters, ix)
}

func buildFiltered(l *siblingList, filters []Selector, ix *SiblingIndex) *filteredSibs {
	f := &filteredSibs{rank: make([]int, len(l.elems))}
	for i, c := range l.elems {
		for _, s := range filters {
			if s.MatchesIndexed(c, ix) {
				f.total++
				f.rank[i] = f.total
				break
			}
		}
	}
	return f
}

func nthIndex(n *dom.Node, ofType bool) (index, total int) {
	return nthIndexFiltered(n, ofType, nil)
}

func nthIndexFiltered(n *dom.Node, ofType bool, of []string) (index, total int) {
	var filters []Selector
	for _, selStr := range of {
		filters = append(filters, ParseSelector(selStr))
	}
	return nthIndexFilteredSel(n, ofType, filters, nil, nil)
}

func nthIndexFilteredSel(n *dom.Node, ofType bool, filters []Selector, ix *SiblingIndex, fkey any) (index, total int) {
	if n.Parent == nil {
		if len(filters) == 0 {
			return 1, 1
		}
		for _, f := range filters {
			if f.MatchesIndexed(n, ix) {
				return 1, 1
			}
		}
		return 0, 0
	}
	if ix == nil {
		return nthIndexLive(n, ofType, filters)
	}
	scope := ix.siblingScope(n)
	if scope == nil {
		return 0, 0
	}
	l := ix.listOf(scope)
	if len(filters) == 0 {
		if ofType {
			return l.tagRankOf(n)
		}
		return l.posOf(n), len(l.elems)
	}
	f := ix.filteredOf(scope, fkey, filters)
	p := l.posOf(n)
	if p < 1 || p > len(f.rank) {
		return 0, f.total
	}
	return f.rank[p-1], f.total
}

func shadowSubtreeContains(root, target *dom.Node) bool {
	for node := root; node != nil; node = node.NextSibling {
		if node == target || shadowSubtreeContains(node.FirstChild, target) {
			return true
		}
	}
	return false
}

func shadowRootContaining(n *dom.Node) *dom.ShadowRoot {
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.ShadowRoot != nil && shadowSubtreeContains(parent.ShadowRoot.FirstChild, n) {
			return parent.ShadowRoot
		}
	}
	return nil
}

func siblingScope(n *dom.Node) *dom.Node {
	if n == nil {
		return nil
	}
	if sr := shadowRootContaining(n); sr != nil {
		return &dom.Node{Type: dom.NodeDocumentFragment, Doc: n.Doc, FirstChild: sr.FirstChild, LastChild: sr.LastChild}
	}
	return n.Parent
}

func (ix *SiblingIndex) siblingScope(n *dom.Node) *dom.Node {
	if n == nil {
		return nil
	}
	if sr := shadowRootContaining(n); sr != nil {
		if scope := ix.shadow[sr]; scope != nil {
			return scope
		}
		scope := &dom.Node{Type: dom.NodeDocumentFragment, Doc: n.Doc, FirstChild: sr.FirstChild, LastChild: sr.LastChild}
		if ix.shadow == nil {
			ix.shadow = make(map[*dom.ShadowRoot]*dom.Node)
		}
		ix.shadow[sr] = scope
		return scope
	}
	return n.Parent
}

func nthIndexLive(n *dom.Node, ofType bool, filters []Selector) (index, total int) {
	counts := func(c *dom.Node) bool {
		if !c.Element() || (ofType && elementTypeKey(c) != elementTypeKey(n)) {
			return false
		}
		if len(filters) == 0 {
			return true
		}
		for _, f := range filters {
			if f.Matches(c) {
				return true
			}
		}
		return false
	}
	scope := siblingScope(n)
	if scope == nil {
		if !counts(n) {
			return 0, 0
		}
		return 1, 1
	}
	for c := scope.FirstChild; c != nil; c = c.NextSibling {
		if !counts(c) {
			continue
		}
		total++
		if c == n {
			index = total
		}
	}
	return index, total
}
