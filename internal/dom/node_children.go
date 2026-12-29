package dom

func (n *Node) AppendChild(c *Node) {
	if c.Parent != nil {
		if root := c.Parent.ShadowRoot; root == nil || !root.RemoveChild(c) {
			c.Parent.RemoveChild(c)
		}
	}
	c.Parent = n
	oldDoc := c.Doc
	if n.Doc != nil && (oldDoc != n.Doc || c.ID == 0) {
		c.adopt(n.Doc)
	} else {
		c.Doc = n.Doc
	}
	if n.LastChild != nil {
		n.LastChild.NextSibling = c
		c.PrevSibling = n.LastChild
		n.LastChild = c
	} else {
		n.FirstChild = c
		n.LastChild = c
	}
	if n.Doc != nil {
		n.Doc.MarkQueryDirty()
		n.Doc.noteSubtreeMutation(n, c)
	}
	c.MarkSiblingsAndSelfStyleDirty()
	n.MarkAutoDirectionAncestorsDirty()
	if oldDoc != nil && oldDoc != n.Doc {
		oldDoc.MarkQueryDirty()
		oldDoc.noteSubtreeMutation(nil, c)
	}
	if n.Data == "textarea" && !n.InputValueDirty {
		n.SyncInputControlValueFromAttribute()
	}
	owner := NearestSelect(n)
	if n.Data == "select" {
		owner = n
	}
	normalizeSelectsAfterTreeMutation(c, owner)
}

func (n *Node) RemoveChild(c *Node) {
	if c.Parent != n {
		return
	}
	if n.Doc != nil {
		n.Doc.runBeforeNodeRemoval(n, c)
	}
	owner := NearestSelect(c)
	if c.Data == "select" {
		owner = c
	}
	prevSib, nextSib := c.PrevSibling, c.NextSibling
	if c.PrevSibling != nil {
		c.PrevSibling.NextSibling = c.NextSibling
	} else {
		n.FirstChild = c.NextSibling
	}
	if c.NextSibling != nil {
		c.NextSibling.PrevSibling = c.PrevSibling
	} else {
		n.LastChild = c.PrevSibling
	}
	c.Parent = nil
	c.PrevSibling = nil
	c.NextSibling = nil
	if c.Element() && c.Data == "dialog" {
		c.IsModal = false
	}
	for p := prevSib; p != nil; p = p.PrevSibling {
		if p.Element() {
			p.MarkStyleDirty()
			break
		}
	}
	for nx := nextSib; nx != nil; nx = nx.NextSibling {
		if nx.Element() {
			nx.MarkStyleDirty()
		}
	}
	if prevSib == nil && nextSib == nil && n.Element() {
		n.MarkStyleDirty()
	}
	n.MarkAutoDirectionAncestorsDirty()
	if n.Doc != nil {
		n.Doc.MarkQueryDirty()
		n.Doc.noteSubtreeMutation(n, c)
	}
	if n.Data == "textarea" && !n.InputValueDirty {
		n.SyncInputControlValueFromAttribute()
	}
	normalizeSelectsAfterTreeMutation(nil, owner)
}

func (n *Node) InsertBefore(newChild, refChild *Node) {
	if refChild == nil {
		n.AppendChild(newChild)
		return
	}
	if newChild == refChild {
		return
	}
	if newChild.Parent != nil {
		if root := newChild.Parent.ShadowRoot; root == nil || !root.RemoveChild(newChild) {
			newChild.Parent.RemoveChild(newChild)
		}
	}
	newChild.Parent = n
	oldDoc := newChild.Doc
	if n.Doc != nil && (oldDoc != n.Doc || newChild.ID == 0) {
		newChild.adopt(n.Doc)
	} else {
		newChild.Doc = n.Doc
	}
	newChild.NextSibling = refChild
	newChild.PrevSibling = refChild.PrevSibling
	if refChild.PrevSibling != nil {
		refChild.PrevSibling.NextSibling = newChild
	} else {
		n.FirstChild = newChild
	}
	refChild.PrevSibling = newChild
	if n.Doc != nil {
		n.Doc.MarkQueryDirty()
		n.Doc.noteSubtreeMutation(n, newChild)
	}
	newChild.MarkSiblingsAndSelfStyleDirty()
	n.MarkAutoDirectionAncestorsDirty()
	if oldDoc != nil && oldDoc != n.Doc {
		oldDoc.MarkQueryDirty()
		oldDoc.noteSubtreeMutation(nil, newChild)
	}
	if n.Data == "textarea" && !n.InputValueDirty {
		n.SyncInputControlValueFromAttribute()
	}
	owner := NearestSelect(n)
	if n.Data == "select" {
		owner = n
	}
	normalizeSelectsAfterTreeMutation(newChild, owner)
}

func (n *Node) InsertNode(newChild, refChild *Node) {
	if newChild == nil {
		return
	}
	if newChild.DocumentFragment() {
		var kids []*Node
		for c := newChild.FirstChild; c != nil; c = c.NextSibling {
			kids = append(kids, c)
		}
		for _, c := range kids {
			n.InsertBefore(c, refChild)
		}
		return
	}
	n.InsertBefore(newChild, refChild)
}

func (n *Node) ReplaceNode(newChild, oldChild *Node) {
	if newChild == nil || oldChild == nil {
		return
	}
	if newChild == oldChild {
		return
	}
	if newChild.DocumentFragment() {
		var kids []*Node
		for c := newChild.FirstChild; c != nil; c = c.NextSibling {
			kids = append(kids, c)
		}
		if len(kids) == 0 {
			n.RemoveChild(oldChild)
			return
		}
		ref := oldChild.NextSibling
		for _, c := range kids {
			n.InsertBefore(c, ref)
		}
		n.RemoveChild(oldChild)
		return
	}
	if oldChild.Parent != n {
		return
	}
	next := oldChild.NextSibling
	n.InsertBefore(newChild, next)
	n.RemoveChild(oldChild)
}

func (n *Node) ChildNodes() []*Node {
	var out []*Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, c)
	}
	return out
}

func (n *Node) Contains(other *Node) bool {
	if n == nil || other == nil {
		return false
	}
	seen := make(map[*Node]struct{})
	for o := other; o != nil; o = o.Parent {
		if o == n {
			return true
		}
		if _, exists := seen[o]; exists {
			return false
		}
		seen[o] = struct{}{}
	}
	return false
}

func (n *Node) IsConnected() bool {
	if n == nil {
		return false
	}
	slow := n
	fast := n
	for fast != nil {
		if fast.Type == NodeDocument {
			return true
		}
		fast = fast.Parent
		if fast == nil {
			return false
		}
		if fast.Type == NodeDocument {
			return true
		}
		fast = fast.Parent
		slow = slow.Parent
		if fast == slow {
			return false
		}
	}
	return false
}

func (sr *ShadowRoot) AppendChild(c *Node) {
	if sr != nil && sr.Host != nil && sr.Host.Doc != nil {
		sr.Host.Doc.FullStyleDirty = true
	}
	if c.Parent != nil {
		c.Parent.RemoveChild(c)
	}
	c.Parent = sr.Host
	oldDoc := c.Doc
	if sr.Host != nil && sr.Host.Doc != nil && (oldDoc != sr.Host.Doc || c.ID == 0) {
		c.adopt(sr.Host.Doc)
	} else if sr.Host != nil {
		c.Doc = sr.Host.Doc
	}
	if sr.LastChild != nil {
		sr.LastChild.NextSibling = c
		c.PrevSibling = sr.LastChild
		sr.LastChild = c
	} else {
		sr.FirstChild = c
		sr.LastChild = c
	}
	if sr.Host != nil && sr.Host.Doc != nil {
		sr.Host.Doc.MarkQueryDirty()
	}
	if oldDoc != nil && (sr.Host == nil || oldDoc != sr.Host.Doc) {
		oldDoc.MarkQueryDirty()
	}
}

func (sr *ShadowRoot) InsertBefore(c, ref *Node) {
	if sr != nil && sr.Host != nil && sr.Host.Doc != nil {
		sr.Host.Doc.FullStyleDirty = true
	}
	if sr == nil || c == nil || c == ref {
		return
	}
	if c.Parent != nil {
		if c.Parent == sr.Host {
			if !sr.RemoveChild(c) {
				c.Parent.RemoveChild(c)
			}
		} else {
			c.Parent.RemoveChild(c)
		}
	}
	c.Parent = sr.Host
	if sr.Host != nil && sr.Host.Doc != nil {
		c.adopt(sr.Host.Doc)
		sr.Host.Doc.MarkQueryDirty()
	}
	if ref == nil {
		if sr.LastChild != nil {
			sr.LastChild.NextSibling = c
			c.PrevSibling = sr.LastChild
			sr.LastChild = c
		} else {
			sr.FirstChild = c
			sr.LastChild = c
		}
		return
	}
	c.NextSibling = ref
	c.PrevSibling = ref.PrevSibling
	if ref.PrevSibling != nil {
		ref.PrevSibling.NextSibling = c
	} else {
		sr.FirstChild = c
	}
	ref.PrevSibling = c
}

func (sr *ShadowRoot) RemoveChild(c *Node) bool {
	if sr != nil && sr.Host != nil && sr.Host.Doc != nil {
		sr.Host.Doc.FullStyleDirty = true
	}
	if sr == nil || c == nil || sr.Host == nil || c.Parent != sr.Host {
		return false
	}
	found := false
	for child := sr.FirstChild; child != nil; child = child.NextSibling {
		if child == c {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	if sr.Host.Doc != nil {
		sr.Host.Doc.runBeforeNodeRemoval(sr.Host, c)
	}
	if c.PrevSibling != nil {
		c.PrevSibling.NextSibling = c.NextSibling
	} else {
		sr.FirstChild = c.NextSibling
	}
	if c.NextSibling != nil {
		c.NextSibling.PrevSibling = c.PrevSibling
	} else {
		sr.LastChild = c.PrevSibling
	}
	c.Parent, c.PrevSibling, c.NextSibling = nil, nil, nil
	if sr.Host.Doc != nil {
		sr.Host.Doc.MarkQueryDirty()
	}
	return true
}
