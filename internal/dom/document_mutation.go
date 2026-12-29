package dom

import "strings"

func insideHTMLTemplate(n *Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.IsHTMLTemplate() {
			return true
		}
	}
	return false
}

func compareDocumentOrder(a, b *Node) int {
	if a == b {
		return 0
	}
	var bufA, bufB [32]*Node
	ancA, ancB := bufA[:0], bufB[:0]
	for p := a; p != nil; p = p.Parent {
		ancA = append(ancA, p)
	}
	for p := b; p != nil; p = p.Parent {
		ancB = append(ancB, p)
	}
	// Reverse in place so index 0 is root.
	for i, j := 0, len(ancA)-1; i < j; i, j = i+1, j-1 {
		ancA[i], ancA[j] = ancA[j], ancA[i]
	}
	for i, j := 0, len(ancB)-1; i < j; i, j = i+1, j-1 {
		ancB[i], ancB[j] = ancB[j], ancB[i]
	}
	limit := len(ancA)
	if len(ancB) < limit {
		limit = len(ancB)
	}
	i := 0
	for i < limit && ancA[i] == ancB[i] {
		i++
	}
	if i == len(ancA) {
		return -1
	}
	if i == len(ancB) {
		return 1
	}
	sibA, sibB := ancA[i], ancB[i]
	for cur := sibA.NextSibling; cur != nil; cur = cur.NextSibling {
		if cur == sibB {
			return -1
		}
	}
	return 1
}

func (d *Document) noteSubtreeMutation(parent, child *Node) {
	if d == nil {
		return
	}
	d.treeSeq.Add(1)
	hitBase := false
	hitIframe := false
	hitSheet := parent != nil && parent.Element() && parent.Data == "style"
	if child != nil {
		for cur := child; cur != nil; {
			if cur.Element() {
				switch cur.Data {
				case "base":
					hitBase = true
				case "iframe":
					hitIframe = true
				case "style", "link":
					hitSheet = true
					if d.sheetCandidatesInit && cur.Namespace == NSHTML && parent != nil {
						if d.sheetCandidateSet == nil {
							d.sheetCandidateSet = make(map[*Node]struct{})
						}
						if _, ok := d.sheetCandidateSet[cur]; !ok {
							d.sheetCandidateSet[cur] = struct{}{}
							d.sheetCandidates = append(d.sheetCandidates, cur)
						}
						d.sheetCandidatesSorted = false
					}
				}
				if hitBase && hitSheet && hitIframe && !d.sheetCandidatesInit {
					break
				}
			}
			if cur.FirstChild != nil {
				cur = cur.FirstChild
				continue
			}
			for cur != nil && cur != child {
				if cur.NextSibling != nil {
					cur = cur.NextSibling
					break
				}
				cur = cur.Parent
			}
			if cur == child {
				break
			}
		}
	}
	if hitBase {
		d.baseSeq.Add(1)
	}
	if hitSheet {
		d.sheetSeq.Add(1)
	}
	if hitIframe {
		d.iframeSeq.Add(1)
	}
}

func (n *Node) MarkStyleDirty() {
	if n == nil {
		return
	}
	if n.Doc != nil && (n == &n.Doc.Node || n.Data == "html" || n.Data == "head" || n.Data == "body") {
		n.Doc.FullStyleDirty = true
		return
	}
	n.StyleDirty = true
	for p := n.Parent; p != nil; p = p.Parent {
		if p.ChildStyleDirty {
			break
		}
		p.ChildStyleDirty = true
	}
}

func (n *Node) MarkSiblingsAndSelfStyleDirty() {
	if n == nil {
		return
	}
	n.MarkStyleDirty()
	if n.Parent == nil {
		return
	}
	for prev := n.PrevSibling; prev != nil; prev = prev.PrevSibling {
		if prev.Element() {
			prev.MarkStyleDirty()
			break
		}
	}
	for next := n.NextSibling; next != nil; next = next.NextSibling {
		if next.Element() {
			next.MarkStyleDirty()
		}
	}
}

func (n *Node) MarkAutoDirectionAncestorsDirty() {
	for p := n; p != nil; p = p.Parent {
		if !p.Element() {
			continue
		}
		dir := strings.ToLower(strings.TrimSpace(p.GetAttribute("dir")))
		if dir == "auto" || (p.Data == "bdi" && dir == "") {
			p.MarkStyleDirty()
		}
	}
}

func (n *Node) ClearStyleDirty() {
	if n == nil || (!n.StyleDirty && !n.ChildStyleDirty) {
		return
	}
	n.StyleDirty = false
	n.ChildStyleDirty = false
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.StyleDirty || c.ChildStyleDirty {
			c.ClearStyleDirty()
		}
	}
}

func (n *Node) InvalidateClassCache() {
	if n != nil {
		n.classValid = false
		n.classNames = nil
		n.MarkStyleDirty()
	}
}

func (n *Node) noteAttrMutation() {
	if n == nil {
		return
	}
	n.classValid = false
	n.MarkStyleDirty()
	if !n.Element() || n.Doc == nil {
		return
	}
	switch n.Data {
	case "base":
		n.Doc.baseSeq.Add(1)
	case "style", "link":
		n.Doc.sheetSeq.Add(1)
	}
}

func (d *Document) RegisterBeforeNodeRemovalCallback(callback func(parent, child *Node)) func() {
	if d == nil || callback == nil {
		return func() {}
	}
	d.removalCallbacksMu.Lock()
	if d.beforeNodeRemoval == nil {
		d.beforeNodeRemoval = make(map[uint64]func(parent, child *Node))
	}
	d.nextRemovalCallbackID++
	id := d.nextRemovalCallbackID
	d.beforeNodeRemoval[id] = callback
	d.removalCallbacksMu.Unlock()
	return func() {
		d.removalCallbacksMu.Lock()
		delete(d.beforeNodeRemoval, id)
		d.removalCallbacksMu.Unlock()
	}
}

func (d *Document) BeginAtomicMove() {
	if d != nil {
		d.atomicMoveSeq.Add(1)
	}
}

func (d *Document) EndAtomicMove() {
	if d != nil {
		d.atomicMoveSeq.Add(-1)
	}
}

func (d *Document) InAtomicMove() bool {
	return d != nil && d.atomicMoveSeq.Load() > 0
}

func (d *Document) runBeforeNodeRemoval(parent, child *Node) {
	if d == nil {
		return
	}
	d.removalCallbacksMu.RLock()
	callbacks := make([]func(parent, child *Node), 0, len(d.beforeNodeRemoval))
	for _, callback := range d.beforeNodeRemoval {
		callbacks = append(callbacks, callback)
	}
	d.removalCallbacksMu.RUnlock()
	for _, callback := range callbacks {
		callback(parent, child)
	}
}

func (d *Document) MarkQueryDirty() {
	d.qValid = false
}

func (d *Document) rebuildQueryIndex() {
	idm := make(map[string]*Node)
	tm := make(map[Atom][]*Node)
	sm := make(map[string][]*Node)
	cm := make(map[string][]*Node)
	var walk func(n *Node)
	walk = func(n *Node) {
		if n.Element() {
			if v := n.GetAttribute("id"); v != "" {
				if _, ok := idm[v]; !ok {
					idm[v] = n
				}
			}
			if n.DataAtom != AtomUnknown {
				tm[n.DataAtom] = append(tm[n.DataAtom], n)
			} else {
				sm[n.Data] = append(sm[n.Data], n)
			}
			if classes := n.ClassList(); len(classes) > 0 {
				if len(classes) == 1 {
					cm[classes[0]] = append(cm[classes[0]], n)
				} else {
					var prevBuf [8]string
					prev := prevBuf[:0]
					for _, c := range classes {
						dup := false
						for _, p := range prev {
							if p == c {
								dup = true
								break
							}
						}
						if !dup {
							prev = append(prev, c)
							cm[c] = append(cm[c], n)
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(&d.Node)
	d.idIdx = idm
	d.tagIdx = tm
	d.tagStrIdx = sm
	d.classIdx = cm
	d.qValid = true
}

func (d *Document) queryIntact() bool {
	return d.Node.Doc == d
}

func (d *Document) ensureQueryIndex() {
	if !d.qValid {
		d.rebuildQueryIndex()
	}
}
